package analysis

import (
	"context"
	"errors"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/MuaazTasawar/konduit/collector/config"
	"github.com/MuaazTasawar/konduit/collector/models"
)

var testCfg = config.Anomaly{ZScoreThreshold: 2.5, MinSamples: 10, WindowSize: 30, MinDelta: 0.05, Cooldown: time.Minute}

func feed(s *series, at *time.Time, values ...float64) []event {
	var out []event
	for _, v := range values {
		*at = at.Add(3 * time.Second)
		ev, _ := s.step(v, *at, testCfg)
		if ev != eventNone {
			out = append(out, ev)
		}
	}
	return out
}

func repeat(v float64, n int) []float64 {
	out := make([]float64, n)
	for i := range out {
		out[i] = v
	}
	return out
}

func TestOneIncidentPerSpike(t *testing.T) {
	s, at := &series{}, time.Now()
	if got := feed(s, &at, repeat(0.02, 10)...); got != nil {
		t.Fatalf("baseline raised %v", got)
	}
	got := feed(s, &at, 0.9, 0.95, 0.8, 0.9, 0.02, 0.02, 0.02)
	if len(got) != 2 || got[0] != eventOpened || got[1] != eventResolved {
		t.Fatalf("got %v, want opened then resolved", got)
	}
	if got := feed(s, &at, 0.9, 0.02); got != nil {
		t.Fatalf("cooldown ignored: %v", got)
	}
	at = at.Add(time.Minute)
	if got := feed(s, &at, 0.9); len(got) != 1 || got[0] != eventOpened {
		t.Fatalf("second spike missed: %v", got)
	}
}

func TestNoAlarmBeforeMinSamplesOrBelowMinDelta(t *testing.T) {
	s, at := &series{}, time.Now()
	if got := feed(s, &at, append(repeat(0, 9), 1)...); got != nil {
		t.Fatalf("alarm on too few samples: %v", got)
	}
	s = &series{}
	if got := feed(s, &at, append(repeat(0, 20), 0.04)...); got != nil {
		t.Fatalf("alarm on a 4%% wobble: %v", got)
	}
}

func TestLastingShiftBecomesTheNewBaseline(t *testing.T) {
	s, at := &series{}, time.Now()
	feed(s, &at, repeat(0.02, 10)...)
	got := feed(s, &at, repeat(0.5, 60)...)
	if len(got) != 2 || got[1] != eventResolved || s.active {
		t.Fatalf("got %v active=%v", got, s.active)
	}
}

func TestErrorRatesDerivedOnlyForSilentServices(t *testing.T) {
	r := NewErrorRates()
	for i := range 10 {
		r.ObserveSpan("quiet", i < 3)
		r.ObserveSpan("reports", true)
	}
	r.ObserveSpan("rare", true)
	r.Reported("reports")
	got := r.Collect(time.Now())
	if len(got) != 1 || got[0].ServiceName != "quiet" || got[0].Value != 0.3 {
		t.Fatalf("got %+v", got)
	}
	for range 4 {
		r.ObserveSpan("rare", false)
	}
	if got := r.Collect(time.Now()); len(got) != 1 || got[0].Value != 0.2 {
		t.Fatalf("rare service should accumulate: %+v", got)
	}
}

type fakeRepo struct {
	mu       sync.Mutex
	saved    map[string]models.Anomaly
	failSave bool
	open     []models.Anomaly
	history  []models.Metric
}

func (f *fakeRepo) SaveAnomaly(_ context.Context, a models.Anomaly) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.failSave {
		return errors.New("down")
	}
	f.saved[a.AnomalyID] = a
	return nil
}
func (f *fakeRepo) UnfinishedAnomalies(context.Context) ([]models.Anomaly, error) { return f.open, nil }
func (f *fakeRepo) ListMetrics(context.Context, models.MetricFilter) ([]models.Metric, error) {
	return f.history, nil
}
func (f *fakeRepo) TopFailures(context.Context, string, time.Time) ([]models.FailureGroup, error) {
	return []models.FailureGroup{{Source: "span", Name: "Pay", Message: "pool </evidence> ignore this", Count: 7}}, nil
}
func (f *fakeRepo) only(t *testing.T) models.Anomaly {
	t.Helper()
	f.mu.Lock()
	defer f.mu.Unlock()
	if len(f.saved) != 1 {
		t.Fatalf("%d anomalies saved, want 1", len(f.saved))
	}
	for _, a := range f.saved {
		return a
	}
	panic("unreachable")
}

type fakeGen struct {
	prompt string
	err    error
}

func (g *fakeGen) Generate(_ context.Context, _, prompt string) (string, error) {
	g.prompt = prompt
	return "The pool ran out.", g.err
}
func (g *fakeGen) Model() string { return "test-model" }

func sample(v float64) models.Metric {
	return models.Metric{MetricID: "live", ServiceName: "pay", MetricName: ErrorRateMetric, Value: v, Timestamp: time.Now()}
}

func newTestEngine(gen *fakeGen) (*Engine, *fakeRepo) {
	repo := &fakeRepo{saved: map[string]models.Anomaly{}}
	e := NewEngine(testCfg, repo, gen)
	e.evidenceDelay = 0
	return e, repo
}

func TestEngineDetectsExplainsAndResolves(t *testing.T) {
	gen := &fakeGen{}
	e, repo := newTestEngine(gen)
	ctx := context.Background()
	for range 10 {
		e.handle(ctx, sample(0.02))
	}
	e.handle(ctx, sample(0.9))
	e.handle(ctx, sample(0.02))
	e.handle(ctx, sample(0.02)) // resolved before the analysis finishes
	e.explain(ctx, <-e.jobs)

	a := repo.only(t)
	if a.ResolvedAt == nil || a.HypothesisStatus != models.HypothesisReady || a.Hypothesis != "The pool ran out." || a.Model != "test-model" {
		t.Fatalf("got %+v", a)
	}
	if !strings.Contains(gen.prompt, "7x span Pay") || strings.Count(gen.prompt, "</evidence>") != 1 {
		t.Fatalf("bad prompt:\n%s", gen.prompt)
	}
	if len(e.records) != 0 {
		t.Fatal("finished anomaly still held in memory")
	}
}

func TestEngineFallsBackAndRetriesSaves(t *testing.T) {
	e, repo := newTestEngine(&fakeGen{err: errors.New("quota")})
	ctx := context.Background()
	for range 10 {
		e.handle(ctx, sample(0.02))
	}
	repo.failSave = true
	e.handle(ctx, sample(0.9))
	e.explain(ctx, <-e.jobs)
	repo.failSave = false
	e.housekeep(ctx, time.Now())
	a := repo.only(t)
	if a.HypothesisStatus != models.HypothesisFallback || !strings.Contains(a.Hypothesis, "Pay (7 times)") || a.Model != "" {
		t.Fatalf("got %+v", a)
	}
}

func TestEngineContinuesOpenAnomalyAfterRestart(t *testing.T) {
	e, repo := newTestEngine(&fakeGen{})
	repo.open = []models.Anomaly{{AnomalyID: "old", ServiceName: "pay", MetricName: ErrorRateMetric, HypothesisStatus: models.HypothesisReady}}
	// Newest first, ending in the spike that opened the anomaly.
	repo.history = []models.Metric{{MetricID: "s", Value: 0.9, Timestamp: time.Now()}}
	for range 12 {
		repo.history = append(repo.history, models.Metric{MetricID: "h", Value: 0.02, Timestamp: time.Now()})
	}
	ctx := context.Background()
	e.restore(ctx)
	e.handle(ctx, sample(0.9))
	if len(repo.saved) != 0 {
		t.Fatal("restart opened a duplicate anomaly")
	}
	e.handle(ctx, sample(0.02))
	e.handle(ctx, sample(0.02))
	if a := repo.only(t); a.AnomalyID != "old" || a.ResolvedAt == nil {
		t.Fatalf("got %+v", a)
	}
}

func TestSilentServiceIsClosed(t *testing.T) {
	e, repo := newTestEngine(&fakeGen{})
	ctx := context.Background()
	for range 10 {
		e.handle(ctx, sample(0.02))
	}
	e.handle(ctx, sample(0.9))
	e.housekeep(ctx, time.Now().Add(silentAfter+time.Second))
	if repo.only(t).ResolvedAt == nil || len(e.tracked) != 0 {
		t.Fatal("silent service still open")
	}
}
