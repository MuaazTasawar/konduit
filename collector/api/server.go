// Package api is the collector's HTTP interface.
package api

import (
	"context"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/gin-gonic/gin"

	"github.com/MuaazTasawar/konduit/collector/config"
	"github.com/MuaazTasawar/konduit/collector/ingest"
	"github.com/MuaazTasawar/konduit/collector/models"
	"github.com/MuaazTasawar/konduit/collector/store"
)

// Reader is the query side of the store.
type Reader interface {
	Ping(context.Context) error
	ListTraces(context.Context, models.TraceFilter) ([]models.TraceSummary, error)
	GetTrace(context.Context, string) ([]models.Trace, error)
	ListLogs(context.Context, models.LogFilter) ([]models.Log, error)
	ListMetrics(context.Context, models.MetricFilter) ([]models.Metric, error)
	MetricCatalog(context.Context, time.Time) ([]models.MetricSeries, error)
	ListAnomalies(context.Context, models.AnomalyFilter) ([]models.Anomaly, error)
	Overview(ctx context.Context, since, until time.Time) (models.Overview, error)
}

type Ingester interface {
	AddTraces([]models.Trace) (ingest.Rejected, error)
	AddLogs([]models.Log) (ingest.Rejected, error)
	AddMetrics([]models.Metric) (ingest.Rejected, error)
	Stats() []store.BatcherStats
}

type Server struct {
	cfg     config.Config
	reader  Reader
	ingest  Ingester
	dropped func() uint64
}

// NewRouter wires all routes. dropped reports samples skipped by detection.
func NewRouter(cfg config.Config, reader Reader, ingester Ingester, dropped func() uint64) (http.Handler, error) {
	s := &Server{cfg: cfg, reader: reader, ingest: ingester, dropped: dropped}
	gin.SetMode(gin.ReleaseMode)
	r := gin.New()
	// Client addresses are only logged, so never trust forwarded headers.
	if err := r.SetTrustedProxies(nil); err != nil {
		return nil, err
	}
	r.Use(requestLog(), recovery(), cors(cfg.CORSOrigins))
	r.NoRoute(func(c *gin.Context) { fail(c, http.StatusNotFound, "not found") })

	r.GET("/health", func(c *gin.Context) {
		c.JSON(http.StatusOK, gin.H{"status": "ok", "service": "konduit-collector"})
	})
	r.GET("/ready", s.ready)

	write := r.Group("", requireKey(cfg.IngestAPIKey))
	write.POST("/api/v1/traces", s.ingestTraces)
	write.POST("/api/v1/logs", s.ingestLogs)
	write.POST("/api/v1/metrics", s.ingestMetrics)
	write.POST("/v1/traces", s.otlpTraces)
	write.POST("/v1/logs", s.otlpLogs)
	write.POST("/v1/metrics", s.otlpMetrics)

	read := r.Group("", requireKey(cfg.ReadAPIKey))
	read.GET("/metrics", s.selfMetrics)
	read.GET("/api/v1/overview", s.overview)
	read.GET("/api/v1/traces", s.listTraces)
	read.GET("/api/v1/traces/:trace_id", s.getTrace)
	read.GET("/api/v1/logs", s.listLogs)
	read.GET("/api/v1/metrics", s.listMetrics)
	read.GET("/api/v1/metrics/catalog", s.metricCatalog)
	read.GET("/api/v1/anomalies", s.listAnomalies)
	return r, nil
}

func fail(c *gin.Context, status int, message string) {
	c.AbortWithStatusJSON(status, gin.H{"error": message})
}

func (s *Server) ready(c *gin.Context) {
	ctx, cancel := context.WithTimeout(c.Request.Context(), 3*time.Second)
	defer cancel()
	if err := s.reader.Ping(ctx); err != nil {
		_ = c.Error(err)
		fail(c, http.StatusServiceUnavailable, "database is not reachable")
		return
	}
	c.JSON(http.StatusOK, gin.H{"status": "ready"})
}

// selfMetrics reports the collector's own health in the Prometheus text format.
func (s *Server) selfMetrics(c *gin.Context) {
	stats := s.ingest.Stats()
	var sb strings.Builder
	series := func(name, kind, help string, value func(store.BatcherStats) uint64) {
		fmt.Fprintf(&sb, "# HELP %s %s\n# TYPE %s %s\n", name, help, name, kind)
		for _, st := range stats {
			fmt.Fprintf(&sb, "%s{table=%q} %d\n", name, st.Name, value(st))
		}
	}
	series("konduit_rows_buffered", "gauge", "Rows waiting to be written.",
		func(b store.BatcherStats) uint64 { return uint64(b.Buffered) })
	series("konduit_rows_written_total", "counter", "Rows written to ClickHouse.",
		func(b store.BatcherStats) uint64 { return b.Written })
	series("konduit_rows_rejected_total", "counter", "Rows refused because the buffer was full.",
		func(b store.BatcherStats) uint64 { return b.Rejected })
	series("konduit_flush_failures_total", "counter", "Failed batch inserts (retried).",
		func(b store.BatcherStats) uint64 { return b.Failures })
	fmt.Fprintf(&sb, "# HELP konduit_detector_dropped_total Samples skipped by anomaly detection.\n"+
		"# TYPE konduit_detector_dropped_total counter\nkonduit_detector_dropped_total %d\n", s.dropped())
	c.Data(http.StatusOK, "text/plain; version=0.0.4; charset=utf-8", []byte(sb.String()))
}
