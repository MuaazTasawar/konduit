package ai

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/MuaazTasawar/konduit/collector/config"
)

const defaultBaseURL = "https://generativelanguage.googleapis.com/v1beta"

// ErrDisabled is returned when no API key is configured.
var ErrDisabled = errors.New("AI analysis is disabled: GEMINI_API_KEY is not set")

// Client calls the Gemini generateContent endpoint.
type Client struct {
	cfg     config.Gemini
	http    *http.Client
	baseURL string
	backoff time.Duration
}

func NewClient(cfg config.Gemini) *Client {
	return &Client{cfg: cfg, http: &http.Client{Timeout: cfg.Timeout}, baseURL: defaultBaseURL, backoff: 2 * time.Second}
}

func (c *Client) Model() string { return c.cfg.Model }

type part struct {
	Text    string `json:"text"`
	Thought bool   `json:"thought,omitempty"`
}

type content struct {
	Parts []part `json:"parts"`
}

type generateRequest struct {
	SystemInstruction content   `json:"systemInstruction"`
	Contents          []content `json:"contents"`
}

type generateResponse struct {
	Candidates []struct {
		Content      content `json:"content"`
		FinishReason string  `json:"finishReason"`
	} `json:"candidates"`
	Error struct {
		Message string `json:"message"`
	} `json:"error"`
}

// Generate returns the model's text. Rate limits, server errors and network
// failures are retried twice with increasing delays.
func (c *Client) Generate(ctx context.Context, system, prompt string) (string, error) {
	if c.cfg.APIKey == "" {
		return "", ErrDisabled
	}
	body, err := json.Marshal(generateRequest{
		SystemInstruction: content{Parts: []part{{Text: system}}},
		Contents:          []content{{Parts: []part{{Text: prompt}}}},
	})
	if err != nil {
		return "", err
	}
	delay := c.backoff
	for attempt := 1; ; attempt++ {
		text, retry, err := c.call(ctx, body)
		if err == nil || !retry || attempt == 3 {
			return text, err
		}
		select {
		case <-ctx.Done():
			return "", ctx.Err()
		case <-time.After(delay):
		}
		delay *= 3
	}
}

func (c *Client) call(ctx context.Context, body []byte) (text string, retry bool, err error) {
	endpoint := fmt.Sprintf("%s/models/%s:generateContent", c.baseURL, url.PathEscape(c.cfg.Model))
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, bytes.NewReader(body))
	if err != nil {
		return "", false, err
	}
	req.Header.Set("Content-Type", "application/json")
	// Sent as a header, not a query parameter, so that it never appears in
	// the URL that net/http includes in its error messages.
	req.Header.Set("x-goog-api-key", c.cfg.APIKey)

	resp, err := c.http.Do(req)
	if err != nil {
		return "", true, fmt.Errorf("gemini request: %w", err)
	}
	defer resp.Body.Close()
	raw, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if err != nil {
		return "", true, fmt.Errorf("gemini response: %w", err)
	}
	var out generateResponse
	decodeErr := json.Unmarshal(raw, &out)
	if resp.StatusCode != http.StatusOK {
		retry := resp.StatusCode == http.StatusTooManyRequests || resp.StatusCode >= 500
		return "", retry, fmt.Errorf("gemini returned status %d: %s", resp.StatusCode, out.Error.Message)
	}
	if decodeErr != nil {
		return "", false, fmt.Errorf("gemini response: %w", decodeErr)
	}
	if len(out.Candidates) == 0 {
		return "", false, errors.New("gemini returned no candidates")
	}
	var sb strings.Builder
	for _, p := range out.Candidates[0].Content.Parts {
		if !p.Thought {
			sb.WriteString(p.Text)
		}
	}
	text = strings.TrimSpace(sb.String())
	if text == "" {
		return "", false, fmt.Errorf("gemini returned no text (finish reason %q)", out.Candidates[0].FinishReason)
	}
	return text, false, nil
}
