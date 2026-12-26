package analysis

import (
	"context"
	"errors"
	"log/slog"
	"slices"
	"sync"
	"sync/atomic"
	"time"

	"github.com/google/uuid"

	"github.com/MuaazTasawar/konduit/collector/ai"
	"github.com/MuaazTasawar/konduit/collector/config"
	"github.com/MuaazTasawar/konduit/collector/models"
)

// Repository is the part of the store the engine needs.
type Repository interface {
	SaveAnomaly(context.Context, models.Anomaly) error
	UnfinishedAnomalies(context.Context) ([]models.Anomaly, error)
	ListMetrics(context.Context, models.MetricFilter) ([]models.Metric, error)
	TopFailures(ctx context.Context, service string, since time.Time) ([]models.FailureGroup, error)
}

// Generator writes a hypothesis for a prompt.
type Generator interface {
	Generate(ctx context.Context, system, prompt string) (string, error)
	Model() string
}

const (
	dbTimeout = 10 * time.Second
	// silentAfter ends an incident whose service stopped reporting.
	silentAfter = 10 * time.Minute
)

type key struct{ service, metric string }

type tracked struct {
	series
	anomalyID string
	lastSeen  time.Time
}

type record struct {
	models.Anomaly
	unsaved bool
}

// Engine turns metric samples into anomalies. One goroutine owns the detection
// state; a second one runs the slow root cause analysis.
//
// The state is in memory, so exactly one collector should run per database.
type Engine struct {
	cfg  config.Anomaly
	repo Repository
	gen  Generator

	samples chan models.Metric
	jobs    chan string
	dropped atomic.Uint64

	// evidenceDelay lets buffered spans and logs reach the store first.
	evidenceDelay time.Duration

	tracked map[key]*tracked

	mu      sync.Mutex
	records map[string]*record // anomalies still open, unanalysed or unsaved
}

func NewEngine(cfg config.Anomaly, repo Repository, gen Generator) *Engine {
	return &Engine{
		cfg: cfg, repo: repo, gen: gen,
		samples: make(chan models.Metric, 4096), jobs: make(chan string, 256),
		evidenceDelay: 5 * time.Second,
		tracked:       map[key]*tracked{}, records: map[string]*record{},
	}
}

// Observe queues a sample without blocking ingestion.
func (e *Engine) Observe(m models.Metric) {
	if m.MetricName != ErrorRateMetric {
		return
	}
	select {
	case e.samples <- m:
	default:
		e.dropped.Add(1)
	}
}

// Dropped counts samples skipped because the engine was too far behind.
func (e *Engine) Dropped() uint64 { return e.dropped.Load() }

// Run blocks until ctx ends.
func (e *Engine) Run(ctx context.Context) {
	e.restore(ctx)
	var wg sync.WaitGroup
	wg.Go(func() { e.analyse(ctx) })
	defer wg.Wait()

	housekeeping := time.NewTicker(time.Minute)
	defer housekeeping.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case m := <-e.samples:
			e.handle(ctx, m)
		case now := <-housekeeping.C:
			e.housekeep(ctx, now)
		}
	}
}

// restore picks up anomalies that were open or unanalysed at the last shutdown.
func (e *Engine) restore(ctx context.Context) {
	dbCtx, cancel := context.WithTimeout(ctx, dbTimeout)
	defer cancel()
	open, err := e.repo.UnfinishedAnomalies(dbCtx)
	if err != nil {
		slog.Error("could not restore open anomalies", "error", err)
		return
	}
	for _, a := range open {
		e.records[a.AnomalyID] = &record{Anomaly: a}
		if a.HypothesisStatus == models.HypothesisPending {
			e.enqueue(a.AnomalyID)
		}
		if a.ResolvedAt != nil {
			continue
		}
		k := key{a.ServiceName, a.MetricName}
		if older := e.tracked[k]; older != nil {
			e.resolve(ctx, older.anomalyID, time.Now().UTC())
		}
		t := e.load(ctx, k, "")
		t.active, t.anomalyID, t.lastSeen = true, a.AnomalyID, time.Now()
		e.tracked[k] = t
	}
}

// load rebuilds a baseline by replaying the last hour of stored samples.
func (e *Engine) load(ctx context.Context, k key, skipID string) *tracked {
	t := &tracked{}
	dbCtx, cancel := context.WithTimeout(ctx, dbTimeout)
	defer cancel()
	history, err := e.repo.ListMetrics(dbCtx, models.MetricFilter{
		Service: k.service, Name: k.metric, Since: time.Now().Add(-time.Hour), Limit: e.cfg.WindowSize + 1,
	})
	if err != nil {
		slog.Warn("no history for baseline", "service", k.service, "error", err)
		return t
	}
	for _, m := range slices.Backward(history) {
		if m.MetricID != skipID {
			t.step(m.Value, m.Timestamp, e.cfg)
		}
	}
	// A replay can end mid-incident. Without a stored anomaly to continue,
	// treat it as not yet detected so the next sample opens one.
	t.active, t.calm, t.activeSamples = false, 0, 0
	return t
}

func (e *Engine) handle(ctx context.Context, m models.Metric) {
	k := key{m.ServiceName, m.MetricName}
	t := e.tracked[k]
	if t == nil {
		if len(e.tracked) >= maxServices {
			e.dropped.Add(1)
			return
		}
		t = e.load(ctx, k, m.MetricID)
		e.tracked[k] = t
	}
	t.lastSeen = time.Now()

	switch ev, sc := t.step(m.Value, m.Timestamp, e.cfg); ev {
	case eventOpened:
		a := models.Anomaly{
			AnomalyID: uuid.NewString(), ServiceName: m.ServiceName, MetricName: m.MetricName,
			DetectedAt: m.Timestamp, CurrentValue: m.Value, BaselineMean: sc.mean,
			BaselineStddev: sc.stddev, ZScore: sc.z, HypothesisStatus: models.HypothesisPending,
		}
		t.anomalyID = a.AnomalyID
		slog.Warn("anomaly detected", "service", a.ServiceName, "value", a.CurrentValue, "z_score", a.ZScore)
		e.mu.Lock()
		e.records[a.AnomalyID] = &record{Anomaly: a}
		e.mu.Unlock()
		e.update(ctx, a.AnomalyID, func(*models.Anomaly) {})
		e.enqueue(a.AnomalyID)
	case eventResolved:
		slog.Info("anomaly resolved", "service", m.ServiceName)
		e.resolve(ctx, t.anomalyID, m.Timestamp)
		t.anomalyID = ""
	}
}

func (e *Engine) housekeep(ctx context.Context, now time.Time) {
	for k, t := range e.tracked {
		if now.Sub(t.lastSeen) < silentAfter {
			continue
		}
		if t.active {
			slog.Info("anomaly closed, service stopped reporting", "service", k.service)
			e.resolve(ctx, t.anomalyID, now.UTC())
		}
		delete(e.tracked, k) // reloaded from the store if the service returns
	}
	e.mu.Lock()
	var unsaved []string
	for id, r := range e.records {
		if r.unsaved {
			unsaved = append(unsaved, id)
		}
	}
	e.mu.Unlock()
	for _, id := range unsaved {
		e.update(ctx, id, func(*models.Anomaly) {})
	}
}

func (e *Engine) resolve(ctx context.Context, id string, at time.Time) {
	e.update(ctx, id, func(a *models.Anomaly) { a.ResolvedAt = &at })
}

// update is the only way an anomaly changes. The lock keeps the detection and
// analysis goroutines from overwriting each other's fields.
func (e *Engine) update(ctx context.Context, id string, change func(*models.Anomaly)) {
	e.mu.Lock()
	defer e.mu.Unlock()
	r := e.records[id]
	if r == nil {
		return
	}
	change(&r.Anomaly)
	dbCtx, cancel := context.WithTimeout(ctx, dbTimeout)
	defer cancel()
	if err := e.repo.SaveAnomaly(dbCtx, r.Anomaly); err != nil {
		slog.Error("could not save anomaly, will retry", "anomaly_id", id, "error", err)
		r.unsaved = true
		return
	}
	r.unsaved = false
	if r.ResolvedAt != nil && r.HypothesisStatus != models.HypothesisPending {
		delete(e.records, id)
	}
}

func (e *Engine) enqueue(id string) {
	select {
	case e.jobs <- id:
	default:
		slog.Error("analysis queue is full; anomaly stays pending until restart", "anomaly_id", id)
	}
}

func (e *Engine) analyse(ctx context.Context) {
	for {
		select {
		case <-ctx.Done():
			return
		case id := <-e.jobs:
			select {
			case <-ctx.Done():
				return
			case <-time.After(e.evidenceDelay):
			}
			e.explain(ctx, id)
		}
	}
}

func (e *Engine) explain(ctx context.Context, id string) {
	e.mu.Lock()
	r := e.records[id]
	if r == nil {
		e.mu.Unlock()
		return
	}
	a := r.Anomaly
	e.mu.Unlock()

	dbCtx, cancel := context.WithTimeout(ctx, dbTimeout)
	defer cancel()
	recent, err := e.repo.ListMetrics(dbCtx, models.MetricFilter{
		Service: a.ServiceName, Name: a.MetricName, Until: a.DetectedAt.Add(time.Minute), Limit: 20,
	})
	if err != nil {
		slog.Warn("analysis without recent samples", "error", err)
	}
	failures, err := e.repo.TopFailures(dbCtx, a.ServiceName, a.DetectedAt.Add(-2*time.Minute))
	if err != nil {
		slog.Warn("analysis without failure evidence", "error", err)
	}

	text, err := e.gen.Generate(ctx, systemInstruction, buildPrompt(a, recent, failures))
	if ctx.Err() != nil {
		return // shutting down: stays pending and is retried at the next start
	}
	status, model := models.HypothesisReady, e.gen.Model()
	if err != nil {
		if !errors.Is(err, ai.ErrDisabled) {
			slog.Error("AI analysis failed, using rule-based summary", "anomaly_id", id, "error", err)
		}
		text, status, model = fallbackHypothesis(a, failures), models.HypothesisFallback, ""
	}
	e.update(ctx, id, func(a *models.Anomaly) {
		a.Hypothesis, a.HypothesisStatus, a.Model = text, status, model
	})
}
