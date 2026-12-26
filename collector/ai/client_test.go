package ai

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/MuaazTasawar/konduit/collector/config"
)

func testClient(t *testing.T, handler http.HandlerFunc) *Client {
	srv := httptest.NewServer(handler)
	t.Cleanup(srv.Close)
	c := NewClient(config.Gemini{APIKey: "secret-key", Model: "m", Timeout: time.Second})
	c.baseURL, c.backoff = srv.URL, time.Millisecond
	return c
}

func TestGenerateRetriesAndSkipsThoughts(t *testing.T) {
	calls := 0
	c := testClient(t, func(w http.ResponseWriter, r *http.Request) {
		calls++
		if r.Header.Get("x-goog-api-key") != "secret-key" || r.URL.RawQuery != "" {
			t.Errorf("key must be sent as a header only, got query %q", r.URL.RawQuery)
		}
		if calls == 1 {
			w.WriteHeader(http.StatusTooManyRequests)
			return
		}
		_, _ = w.Write([]byte(`{"candidates":[{"content":{"parts":[{"text":"hmm","thought":true},{"text":" Pool "},{"text":"exhausted. "}]}}]}`))
	})
	got, err := c.Generate(context.Background(), "s", "p")
	if err != nil || got != "Pool exhausted." || calls != 2 {
		t.Fatalf("got %q, %v after %d calls", got, err, calls)
	}
}

func TestGenerateDoesNotRetryBadRequest(t *testing.T) {
	calls := 0
	c := testClient(t, func(w http.ResponseWriter, _ *http.Request) {
		calls++
		w.WriteHeader(http.StatusBadRequest)
		_, _ = w.Write([]byte(`{"error":{"message":"API key not valid"}}`))
	})
	_, err := c.Generate(context.Background(), "s", "p")
	if err == nil || calls != 1 || !strings.Contains(err.Error(), "API key not valid") {
		t.Fatalf("calls=%d err=%v", calls, err)
	}
}

func TestDisabledWithoutKey(t *testing.T) {
	if _, err := NewClient(config.Gemini{}).Generate(context.Background(), "s", "p"); !errors.Is(err, ErrDisabled) {
		t.Fatal(err)
	}
}
