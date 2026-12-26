package main

import (
	"context"
	"net/http/httptest"
	"testing"
	"time"

	sdktrace "go.opentelemetry.io/otel/sdk/trace"
	"go.opentelemetry.io/otel/sdk/trace/tracetest"
)

func testSimulator() (*simulator, *tracetest.InMemoryExporter) {
	exporter := tracetest.NewInMemoryExporter()
	tp := sdktrace.NewTracerProvider(sdktrace.WithSyncer(exporter))
	tracers := map[string]*sdktrace.TracerProvider{}
	for _, s := range services {
		tracers[s] = tp
	}
	return newSimulator(tracers, nil), exporter
}

func TestRequestBuildsOneConnectedTrace(t *testing.T) {
	sim, exporter := testSimulator()
	now := time.Now()
	sim.request(context.Background(), scenarios[2], now)
	spans := exporter.GetSpans()
	roots := 0
	for _, s := range spans {
		if s.SpanContext.TraceID() != spans[0].SpanContext.TraceID() {
			t.Fatal("spans are in different traces")
		}
		if !s.Parent.IsValid() {
			roots++
		}
		if s.EndTime.After(now.Add(time.Millisecond)) {
			t.Errorf("%s ends in the future", s.Name)
		}
	}
	if roots != 1 {
		t.Fatalf("%d root spans", roots)
	}
}

func TestSpikeRaisesErrorRateAndCascades(t *testing.T) {
	sim, _ := testSimulator()
	sim.spike("payment-service", time.Minute)
	for range 200 {
		sim.request(context.Background(), scenarios[2], time.Now())
	}
	logs, metrics := sim.drain(time.Now())
	rates := map[string]float64{}
	for _, m := range metrics {
		if m.MetricName == "error_rate" {
			rates[m.ServiceName] = m.Value
		}
	}
	if len(logs) == 0 || rates["payment-service"] < 0.4 || rates["api-gateway"] < 0.4 || rates["auth-service"] > 0.1 {
		t.Fatalf("rates %v", rates)
	}
}

func TestSpikeRoute(t *testing.T) {
	sim, _ := testSimulator()
	for path, want := range map[string]int{"/spike/auth-service": 202, "/spike/nope": 404} {
		w := httptest.NewRecorder()
		routes(sim).ServeHTTP(w, httptest.NewRequest("POST", path, nil))
		if w.Code != want {
			t.Errorf("%s: %d", path, w.Code)
		}
	}
	if !sim.spiking("auth-service") {
		t.Error("spike not started")
	}
}
