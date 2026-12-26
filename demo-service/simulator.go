package main

import (
	"context"
	"fmt"
	"math/rand/v2"
	"net/http"
	"sync"
	"time"

	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/codes"
	sdktrace "go.opentelemetry.io/otel/sdk/trace"
	"go.opentelemetry.io/otel/trace"
)

// operation is one step of a simulated request. Its children run one after
// another and a failing child fails its parent, as in a real call chain.
type operation struct {
	service  string
	name     string
	ms       int
	failure  string
	children []operation
}

func query(service, name string, ms int) operation {
	return operation{service: service, name: name, ms: ms, failure: "pq: remaining connection slots are reserved"}
}

var (
	validateToken = operation{service: "auth-service", name: "ValidateToken", ms: 12, failure: "token store timeout: redis pool exhausted"}
	getUser       = operation{service: "user-service", name: "GetUser", ms: 10, failure: "user lookup failed: context deadline exceeded",
		children: []operation{query("user-service", "SELECT users", 15)}}
	processPayment = operation{service: "payment-service", name: "ProcessPayment", ms: 60, failure: "payment provider timeout after 1500ms",
		children: []operation{query("payment-service", "INSERT payments", 20)}}
)

func gateway(name string, children ...operation) operation {
	return operation{service: "api-gateway", name: name, ms: 6, failure: "upstream request failed", children: children}
}

var scenarios = []operation{
	gateway("POST /login", validateToken, getUser),
	gateway("GET /profile", validateToken, getUser),
	gateway("POST /checkout", validateToken, getUser, processPayment),
	gateway("GET /payments", validateToken, query("payment-service", "SELECT payments", 30)),
}

var services = []string{"api-gateway", "auth-service", "payment-service", "user-service"}

const (
	normalFailure = 0.002
	spikeFailure  = 0.85
	rateWindow    = 20 * time.Second
)

type outcome struct {
	at     time.Time
	failed bool
	ms     float64
}

type simulator struct {
	tracers map[string]*sdktrace.TracerProvider
	client  *collectorClient

	mu       sync.Mutex
	spikes   map[string]time.Time // service -> end of its spike
	outcomes map[string][]outcome
	logs     []logEntry
}

func newSimulator(tracers map[string]*sdktrace.TracerProvider, client *collectorClient) *simulator {
	return &simulator{tracers: tracers, client: client, spikes: map[string]time.Time{}, outcomes: map[string][]outcome{}}
}

func (s *simulator) spike(service string, d time.Duration) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.spikes[service] = time.Now().Add(d)
}

func (s *simulator) spiking(service string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return time.Now().Before(s.spikes[service])
}

// request simulates one request without sleeping: timings are computed, and
// the spans are recorded with explicit timestamps that end now.
func (s *simulator) request(ctx context.Context, op operation, now time.Time) {
	plan := s.plan(op)
	s.record(ctx, plan, now.Add(-plan.total))
}

type planned struct {
	operation
	own      time.Duration
	total    time.Duration
	failed   bool
	message  string
	children []planned
}

func (s *simulator) plan(op operation) planned {
	spiking := s.spiking(op.service)
	chance := normalFailure
	if spiking {
		chance = spikeFailure
	}
	p := planned{operation: op, own: time.Duration(float64(op.ms) * (0.6 + rand.Float64()) * float64(time.Millisecond))}
	if rand.Float64() < chance {
		p.failed, p.message = true, op.failure
		if spiking {
			p.own += time.Duration(700+rand.IntN(800)) * time.Millisecond
		}
	}
	p.total = p.own
	if p.failed {
		return p
	}
	for _, child := range op.children {
		c := s.plan(child)
		p.children = append(p.children, c)
		p.total += c.total
		if c.failed {
			p.failed, p.message = true, c.service+": "+c.message
			break
		}
	}
	return p
}

func (s *simulator) record(ctx context.Context, p planned, start time.Time) {
	kind := trace.WithSpanKind(trace.SpanKindServer)
	if len(p.operation.children) == 0 {
		kind = trace.WithSpanKind(trace.SpanKindClient)
	}
	ctx, span := s.tracers[p.service].Tracer("konduit-demo").Start(ctx, p.name, trace.WithTimestamp(start), kind)
	cursor := start.Add(p.own / 2)
	for _, c := range p.children {
		s.record(ctx, c, cursor)
		cursor = cursor.Add(c.total)
	}
	end := start.Add(p.total)

	severity, message := "INFO", fmt.Sprintf("%s completed in %dms", p.name, p.total.Milliseconds())
	if p.failed {
		severity, message = "ERROR", fmt.Sprintf("%s failed: %s", p.name, p.message)
		span.SetStatus(codes.Error, p.message)
	}
	if p.service == "api-gateway" {
		status := http.StatusOK
		if p.failed {
			status = http.StatusBadGateway
		}
		span.SetAttributes(attribute.Int("http.response.status_code", status))
	}
	span.End(trace.WithTimestamp(end))

	sc := span.SpanContext()
	s.mu.Lock()
	defer s.mu.Unlock()
	s.outcomes[p.service] = append(s.outcomes[p.service], outcome{end, p.failed, float64(p.total) / float64(time.Millisecond)})
	s.logs = append(s.logs, logEntry{
		TraceID: sc.TraceID().String(), SpanID: sc.SpanID().String(), ServiceName: p.service,
		Severity: severity, Message: message, Timestamp: end, Attributes: map[string]string{"operation": p.name},
	})
}

// drain returns the logs since the last call and the metrics of the rate window.
func (s *simulator) drain(now time.Time) ([]logEntry, []metric) {
	s.mu.Lock()
	defer s.mu.Unlock()
	logs := s.logs
	s.logs = nil
	var metrics []metric
	for service, all := range s.outcomes {
		var recent []outcome
		var failed, ms float64
		for _, o := range all {
			if now.Sub(o.at) <= rateWindow {
				recent = append(recent, o)
				ms += o.ms
				if o.failed {
					failed++
				}
			}
		}
		s.outcomes[service] = recent
		if len(recent) == 0 {
			continue
		}
		n := float64(len(recent))
		labels := map[string]string{"env": "demo"}
		metrics = append(metrics,
			metric{service, "error_rate", failed / n, now, labels},
			metric{service, "avg_latency_ms", ms / n, now, labels})
	}
	return logs, metrics
}
