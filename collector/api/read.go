package api

import (
	"context"
	"fmt"
	"net/http"
	"strconv"
	"time"

	"github.com/gin-gonic/gin"

	"github.com/MuaazTasawar/konduit/collector/ingest"
	"github.com/MuaazTasawar/konduit/collector/models"
)

const (
	queryTimeout = 10 * time.Second
	maxWindow    = 30 * 24 * 60 // minutes
)

// params reads query parameters and remembers the first invalid one.
type params struct {
	c   *gin.Context
	err error
}

func (p *params) number(name string, def, min, max float64) float64 {
	raw := p.c.Query(name)
	if raw == "" {
		return def
	}
	v, err := strconv.ParseFloat(raw, 64)
	if err != nil || !(v >= min && v <= max) { // also rejects NaN
		if p.err == nil {
			p.err = fmt.Errorf("%s must be a number between %g and %g", name, min, max)
		}
		return def
	}
	return v
}

func (p *params) limit(def int) int { return int(p.number("limit", float64(def), 1, 1000)) }

func (p *params) time(name string) time.Time {
	raw := p.c.Query(name)
	if raw == "" {
		return time.Time{}
	}
	t, err := time.Parse(time.RFC3339, raw)
	if err != nil && p.err == nil {
		p.err = fmt.Errorf("%s must be an RFC 3339 time", name)
	}
	return t
}

// timeRange reads since/until, or window: the last N minutes (default one day).
func (p *params) timeRange(defWindow float64) (since, until time.Time) {
	since, until = p.time("since"), p.time("until")
	if until.IsZero() {
		until = time.Now()
	}
	if since.IsZero() {
		since = until.Add(-time.Duration(p.number("window", defWindow, 1, maxWindow)) * time.Minute)
	}
	if since.After(until) && p.err == nil {
		p.err = fmt.Errorf("since must be before until")
	}
	return since, until
}

// respond runs a query unless a parameter was invalid. Database errors are
// logged, not shown, since they can contain SQL and host names.
func respond[T any](c *gin.Context, p *params, run func(context.Context) (T, error), body func(T) any) {
	if p.err != nil {
		fail(c, http.StatusBadRequest, p.err.Error())
		return
	}
	ctx, cancel := context.WithTimeout(c.Request.Context(), queryTimeout)
	defer cancel()
	result, err := run(ctx)
	if err != nil {
		_ = c.Error(err)
		fail(c, http.StatusInternalServerError, "query failed")
		return
	}
	c.JSON(http.StatusOK, body(result))
}

func list[T any](name string) func([]T) any {
	return func(items []T) any { return gin.H{name: items, "count": len(items)} }
}

const day = 24 * 60

func (s *Server) overview(c *gin.Context) {
	p := &params{c: c}
	since, until := p.timeRange(60)
	respond(c, p, func(ctx context.Context) (models.Overview, error) {
		return s.reader.Overview(ctx, since, until)
	}, func(o models.Overview) any { return o })
}

func (s *Server) listTraces(c *gin.Context) {
	p := &params{c: c}
	f := models.TraceFilter{Service: c.Query("service"), Search: c.Query("q"),
		MinDurationMs: p.number("min_duration_ms", 0, 0, 1e9), Limit: p.limit(50)}
	f.Since, f.Until = p.timeRange(day)
	switch c.Query("status") {
	case "":
	case "error":
		f.ErrorsOnly = true
	default:
		p.err = fmt.Errorf(`status must be "error" or empty`)
	}
	respond(c, p, func(ctx context.Context) ([]models.TraceSummary, error) {
		return s.reader.ListTraces(ctx, f)
	}, list[models.TraceSummary]("traces"))
}

func (s *Server) getTrace(c *gin.Context) {
	id := c.Param("trace_id")
	respond(c, &params{c: c}, func(ctx context.Context) ([]models.Trace, error) {
		return s.reader.GetTrace(ctx, id)
	}, func(spans []models.Trace) any {
		return gin.H{"trace_id": id, "spans": spans, "count": len(spans)}
	})
}

func (s *Server) listLogs(c *gin.Context) {
	p := &params{c: c}
	f := models.LogFilter{Service: c.Query("service"), Search: c.Query("q"), TraceID: c.Query("trace_id"), Limit: p.limit(100)}
	if sev := c.Query("severity"); sev != "" {
		f.Severity = ingest.Severity(sev)
	}
	f.Since, f.Until = p.timeRange(day)
	respond(c, p, func(ctx context.Context) ([]models.Log, error) {
		return s.reader.ListLogs(ctx, f)
	}, list[models.Log]("logs"))
}

func (s *Server) listMetrics(c *gin.Context) {
	p := &params{c: c}
	f := models.MetricFilter{Service: c.Query("service"), Name: c.DefaultQuery("metric", "error_rate"), Limit: p.limit(100)}
	f.Since, f.Until = p.timeRange(day)
	if f.Service == "" {
		p.err = fmt.Errorf("service is required")
	}
	respond(c, p, func(ctx context.Context) ([]models.Metric, error) {
		return s.reader.ListMetrics(ctx, f)
	}, list[models.Metric]("metrics"))
}

func (s *Server) metricCatalog(c *gin.Context) {
	p := &params{c: c}
	since, _ := p.timeRange(day)
	respond(c, p, func(ctx context.Context) ([]models.MetricSeries, error) {
		return s.reader.MetricCatalog(ctx, since)
	}, list[models.MetricSeries]("series"))
}

func (s *Server) listAnomalies(c *gin.Context) {
	p := &params{c: c}
	f := models.AnomalyFilter{Service: c.Query("service"), Limit: p.limit(50)}
	f.Since, _ = p.timeRange(7 * day)
	respond(c, p, func(ctx context.Context) ([]models.Anomaly, error) {
		return s.reader.ListAnomalies(ctx, f)
	}, list[models.Anomaly]("anomalies"))
}
