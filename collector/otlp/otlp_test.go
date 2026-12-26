package otlp

import (
	"testing"

	tracepb "go.opentelemetry.io/proto/slim/otlp/collector/trace/v1"
	commonpb "go.opentelemetry.io/proto/slim/otlp/common/v1"
	resourcepb "go.opentelemetry.io/proto/slim/otlp/resource/v1"
	spanpb "go.opentelemetry.io/proto/slim/otlp/trace/v1"
	"google.golang.org/protobuf/proto"
)

func str(k, v string) *commonpb.KeyValue {
	return &commonpb.KeyValue{Key: k, Value: &commonpb.AnyValue{Value: &commonpb.AnyValue_StringValue{StringValue: v}}}
}

func TestTracesProtobuf(t *testing.T) {
	body, err := proto.Marshal(&tracepb.ExportTraceServiceRequest{ResourceSpans: []*spanpb.ResourceSpans{{
		Resource: &resourcepb.Resource{Attributes: []*commonpb.KeyValue{str("service.name", "pay"), str("host.name", "h1")}},
		ScopeSpans: []*spanpb.ScopeSpans{{Spans: []*spanpb.Span{{
			TraceId: []byte{0xab, 1}, SpanId: []byte{2}, Name: "charge", Kind: spanpb.Span_SPAN_KIND_SERVER,
			StartTimeUnixNano: 1e18, EndTimeUnixNano: 1e18 + 5e6,
			Status: &spanpb.Status{Code: spanpb.Status_STATUS_CODE_ERROR},
			Events: []*spanpb.Span_Event{{Name: "exception", Attributes: []*commonpb.KeyValue{str("exception.message", "boom")}}},
		}}}},
	}}})
	if err != nil {
		t.Fatal(err)
	}
	got, err := Traces(body, false)
	if err != nil || len(got) != 1 {
		t.Fatalf("%v %+v", err, got)
	}
	s := got[0]
	if s.TraceID != "ab01" || s.ParentSpanID != "" || s.ServiceName != "pay" || s.StatusCode != 2 || s.StatusMessage != "boom" ||
		s.Attributes["host.name"] != "h1" || s.Attributes["span.kind"] != "SERVER" {
		t.Fatalf("%+v", s)
	}
}

func TestTracesJSONKeepsHexIDs(t *testing.T) {
	got, err := Traces([]byte(`{"resourceSpans":[{"scopeSpans":[{"spans":[{"traceId":"5b8efff798038103d269b633813fc60c",
		"spanId":"eee19b7ec3c1b174","name":"x","kind":2,"startTimeUnixNano":"1544712660000000000","endTimeUnixNano":"1544712661000000000",
		"attributes":[{"key":"n","value":{"intValue":"7"}},{"key":"l","value":{"arrayValue":{"values":[{"stringValue":"a"},{"intValue":"1"}]}}}],
		"futureField":1}]}]}]}`), true)
	if err != nil {
		t.Fatal(err)
	}
	s := got[0]
	if s.TraceID != "5b8efff798038103d269b633813fc60c" || s.SpanID != "eee19b7ec3c1b174" || s.ServiceName != "unknown_service" ||
		s.Attributes["n"] != "7" || s.Attributes["l"] != `["a",1]` {
		t.Fatalf("%+v", s)
	}
	if _, err := Traces([]byte(`{"resourceSpans":[{"scopeSpans":[{"spans":[{"traceId":"zz"}]}]}]}`), true); err == nil {
		t.Fatal("bad ID accepted")
	}
}

func TestLogsAndMetricsJSON(t *testing.T) {
	logs, err := Logs([]byte(`{"resourceLogs":[{"scopeLogs":[{"logRecords":[{"observedTimeUnixNano":"1544712660000000000","severityNumber":17,"body":{"stringValue":"bad"}}]}]}]}`), true)
	if err != nil || logs[0].Severity != "ERROR" || logs[0].Message != "bad" || logs[0].Timestamp.IsZero() {
		t.Fatalf("%v %+v", err, logs)
	}
	ms, err := Metrics([]byte(`{"resourceMetrics":[{"scopeMetrics":[{"metrics":[
		{"name":"g","gauge":{"dataPoints":[{"asInt":"3","timeUnixNano":"1"}]}},
		{"name":"h","histogram":{"dataPoints":[{"count":"4","sum":10,"timeUnixNano":"1"}]}}]}]}]}`), true)
	if err != nil || len(ms) != 3 || ms[0].Value != 3 || ms[1].MetricName != "h.avg" || ms[1].Value != 2.5 || ms[2].Value != 4 {
		t.Fatalf("%v %+v", err, ms)
	}
}
