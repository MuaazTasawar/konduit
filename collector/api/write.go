package api

import (
	"bytes"
	"compress/gzip"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"mime"
	"net/http"

	"github.com/gin-gonic/gin"
	logspb "go.opentelemetry.io/proto/slim/otlp/collector/logs/v1"
	metricspb "go.opentelemetry.io/proto/slim/otlp/collector/metrics/v1"
	tracepb "go.opentelemetry.io/proto/slim/otlp/collector/trace/v1"
	"google.golang.org/protobuf/encoding/protojson"
	"google.golang.org/protobuf/proto"

	"github.com/MuaazTasawar/konduit/collector/ingest"
	"github.com/MuaazTasawar/konduit/collector/models"
	"github.com/MuaazTasawar/konduit/collector/otlp"
	"github.com/MuaazTasawar/konduit/collector/store"
)

var errTooLarge = errors.New("request body is too large")

// readBody reads the body, unzipping if needed. The limit applies both before
// and after decompression, so a small zip bomb cannot exhaust memory.
func (s *Server) readBody(c *gin.Context) ([]byte, bool) {
	body, err := func() ([]byte, error) {
		limit := s.cfg.MaxBodyBytes
		var r io.Reader = http.MaxBytesReader(c.Writer, c.Request.Body, limit)
		switch enc := c.GetHeader("Content-Encoding"); enc {
		case "", "identity":
		case "gzip":
			zr, err := gzip.NewReader(r)
			if err != nil {
				return nil, fmt.Errorf("invalid gzip body: %w", err)
			}
			defer zr.Close()
			r = zr
		default:
			return nil, fmt.Errorf("unsupported content encoding %q", enc)
		}
		data, err := io.ReadAll(io.LimitReader(r, limit+1))
		var tooLarge *http.MaxBytesError
		if errors.As(err, &tooLarge) || int64(len(data)) > limit {
			return nil, errTooLarge
		}
		return data, err
	}()
	switch {
	case errors.Is(err, errTooLarge):
		fail(c, http.StatusRequestEntityTooLarge, err.Error())
	case err != nil:
		fail(c, http.StatusBadRequest, err.Error())
	}
	return body, err == nil
}

// busy answers a full buffer; OTLP exporters retry on 503 with Retry-After.
func busy(c *gin.Context, err error) {
	_ = c.Error(err)
	c.Header("Retry-After", "5")
	message := "could not accept data"
	if errors.Is(err, store.ErrBufferFull) {
		message = "collector is overloaded, retry later"
	}
	fail(c, http.StatusServiceUnavailable, message)
}

// ingestJSON accepts one JSON object or an array of them.
func ingestJSON[T any](s *Server, c *gin.Context, add func([]T) (ingest.Rejected, error)) {
	body, ok := s.readBody(c)
	if !ok {
		return
	}
	var items []T
	var err error
	if trimmed := bytes.TrimLeft(body, " \t\r\n"); len(trimmed) > 0 && trimmed[0] == '[' {
		err = json.Unmarshal(body, &items)
	} else {
		items = make([]T, 1)
		err = json.Unmarshal(body, &items[0])
	}
	if err != nil {
		fail(c, http.StatusBadRequest, "invalid JSON: "+err.Error())
		return
	}
	rej, err := add(items)
	if err != nil {
		busy(c, err)
		return
	}
	if rej.Count > 0 && rej.Count == len(items) {
		fail(c, http.StatusBadRequest, rej.Reason)
		return
	}
	out := gin.H{"accepted": len(items) - rej.Count, "rejected": rej.Count}
	if rej.Count > 0 {
		out["error"] = rej.Reason
	}
	c.JSON(http.StatusAccepted, out)
}

func (s *Server) ingestTraces(c *gin.Context) { ingestJSON[models.Trace](s, c, s.ingest.AddTraces) }
func (s *Server) ingestLogs(c *gin.Context)   { ingestJSON[models.Log](s, c, s.ingest.AddLogs) }
func (s *Server) ingestMetrics(c *gin.Context) {
	ingestJSON[models.Metric](s, c, s.ingest.AddMetrics)
}

// ingestOTLP handles the OTLP/HTTP protocol in both of its encodings.
func ingestOTLP[T any](s *Server, c *gin.Context,
	decode func([]byte, bool) ([]T, error),
	add func([]T) (ingest.Rejected, error),
	response func(ingest.Rejected) proto.Message,
) {
	contentType, _, _ := mime.ParseMediaType(c.GetHeader("Content-Type"))
	isJSON := contentType == "application/json"
	if !isJSON && contentType != "application/x-protobuf" {
		fail(c, http.StatusUnsupportedMediaType, "use application/x-protobuf or application/json")
		return
	}
	body, ok := s.readBody(c)
	if !ok {
		return
	}
	items, err := decode(body, isJSON)
	if err != nil {
		fail(c, http.StatusBadRequest, err.Error())
		return
	}
	rej, err := add(items)
	if err != nil {
		busy(c, err)
		return
	}
	marshal := proto.Marshal
	if isJSON {
		marshal = protojson.Marshal
	}
	out, err := marshal(response(rej))
	if err != nil {
		_ = c.Error(err)
		fail(c, http.StatusInternalServerError, "internal error")
		return
	}
	c.Data(http.StatusOK, contentType, out)
}

func (s *Server) otlpTraces(c *gin.Context) {
	ingestOTLP(s, c, otlp.Traces, s.ingest.AddTraces, func(r ingest.Rejected) proto.Message {
		out := &tracepb.ExportTraceServiceResponse{}
		if r.Count > 0 {
			out.PartialSuccess = &tracepb.ExportTracePartialSuccess{RejectedSpans: int64(r.Count), ErrorMessage: r.Reason}
		}
		return out
	})
}

func (s *Server) otlpLogs(c *gin.Context) {
	ingestOTLP(s, c, otlp.Logs, s.ingest.AddLogs, func(r ingest.Rejected) proto.Message {
		out := &logspb.ExportLogsServiceResponse{}
		if r.Count > 0 {
			out.PartialSuccess = &logspb.ExportLogsPartialSuccess{RejectedLogRecords: int64(r.Count), ErrorMessage: r.Reason}
		}
		return out
	})
}

func (s *Server) otlpMetrics(c *gin.Context) {
	ingestOTLP(s, c, otlp.Metrics, s.ingest.AddMetrics, func(r ingest.Rejected) proto.Message {
		out := &metricspb.ExportMetricsServiceResponse{}
		if r.Count > 0 {
			out.PartialSuccess = &metricspb.ExportMetricsPartialSuccess{RejectedDataPoints: int64(r.Count), ErrorMessage: r.Reason}
		}
		return out
	})
}
