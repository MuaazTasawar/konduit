package analysis

import (
	"context"
	"sync"
	"time"

	"github.com/google/uuid"

	"github.com/MuaazTasawar/konduit/collector/models"
)

const (
	ErrorRateMetric = "error_rate"

	minSpansPerSample = 5
	reportedTTL       = 5 * time.Minute
	maxServices       = 1000
)

// ErrorRates derives an error_rate metric from spans, so that services which
// only send traces still get anomaly detection. A service that reports its own
// error_rate is left alone.
type ErrorRates struct {
	mu       sync.Mutex
	counts   map[string]*spanCount
	reported map[string]time.Time
}

type spanCount struct{ total, errors int }

func NewErrorRates() *ErrorRates {
	return &ErrorRates{counts: map[string]*spanCount{}, reported: map[string]time.Time{}}
}

func (r *ErrorRates) ObserveSpan(service string, failed bool) {
	r.mu.Lock()
	defer r.mu.Unlock()
	c := r.counts[service]
	if c == nil {
		if len(r.counts) >= maxServices {
			return
		}
		c = &spanCount{}
		r.counts[service] = c
	}
	c.total++
	if failed {
		c.errors++
	}
}

// Reported notes that the service sends its own error_rate.
func (r *ErrorRates) Reported(service string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if _, known := r.reported[service]; known || len(r.reported) < maxServices {
		r.reported[service] = time.Now()
	}
}

// Collect returns one sample per service and starts a new interval. Services
// with too few spans keep accumulating, because a rate over two or three
// requests is mostly noise.
func (r *ErrorRates) Collect(now time.Time) []models.Metric {
	r.mu.Lock()
	defer r.mu.Unlock()
	for service, at := range r.reported {
		if now.Sub(at) > reportedTTL {
			delete(r.reported, service)
		}
	}
	var out []models.Metric
	for service, c := range r.counts {
		_, reports := r.reported[service]
		if !reports && c.total < minSpansPerSample {
			continue
		}
		delete(r.counts, service)
		if reports {
			continue
		}
		out = append(out, models.Metric{
			MetricID:    uuid.NewString(),
			ServiceName: service,
			MetricName:  ErrorRateMetric,
			Value:       float64(c.errors) / float64(c.total),
			Timestamp:   now,
			Labels:      map[string]string{"source": "spans"},
		})
	}
	return out
}

// Run emits samples at every interval until ctx ends.
func (r *ErrorRates) Run(ctx context.Context, interval time.Duration, emit func(models.Metric)) {
	ticker := time.NewTicker(interval)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case now := <-ticker.C:
			for _, m := range r.Collect(now.UTC()) {
				emit(m)
			}
		}
	}
}
