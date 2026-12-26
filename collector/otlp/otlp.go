// Package otlp converts OpenTelemetry export requests to Konduit's models.
package otlp

import (
	"bytes"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"strconv"
	"time"

	logspb "go.opentelemetry.io/proto/slim/otlp/collector/logs/v1"
	metricspb "go.opentelemetry.io/proto/slim/otlp/collector/metrics/v1"
	tracepb "go.opentelemetry.io/proto/slim/otlp/collector/trace/v1"
	commonpb "go.opentelemetry.io/proto/slim/otlp/common/v1"
	logdata "go.opentelemetry.io/proto/slim/otlp/logs/v1"
	metricdata "go.opentelemetry.io/proto/slim/otlp/metrics/v1"
	resourcepb "go.opentelemetry.io/proto/slim/otlp/resource/v1"
	"google.golang.org/protobuf/encoding/protojson"
	"google.golang.org/protobuf/proto"

	"github.com/MuaazTasawar/konduit/collector/models"
)

func Traces(body []byte, isJSON bool) ([]models.Trace, error) {
	var req tracepb.ExportTraceServiceRequest
	if err := decode(body, isJSON, &req); err != nil {
		return nil, err
	}
	var out []models.Trace
	for _, rs := range req.ResourceSpans {
		service, resource := resourceInfo(rs.Resource)
		for _, ss := range rs.ScopeSpans {
			for _, span := range ss.Spans {
				attrs := merge(resource, span.Attributes)
				if span.Kind > 1 { // skip unspecified and internal
					attrs["span.kind"] = span.Kind.String()[len("SPAN_KIND_"):]
				}
				message := span.GetStatus().GetMessage()
				for _, ev := range span.Events {
					if ev.Name != "exception" {
						continue
					}
					for _, kv := range ev.Attributes {
						attrs[kv.Key] = text(kv.Value)
					}
					if message == "" {
						message = attrs["exception.message"]
					}
				}
				out = append(out, models.Trace{
					TraceID: hex.EncodeToString(span.TraceId), SpanID: hex.EncodeToString(span.SpanId),
					ParentSpanID: hex.EncodeToString(span.ParentSpanId), ServiceName: service,
					OperationName: span.Name, StartTime: nanos(span.StartTimeUnixNano), EndTime: nanos(span.EndTimeUnixNano),
					StatusCode: uint8(span.GetStatus().GetCode()), StatusMessage: message, Attributes: attrs,
				})
			}
		}
	}
	return out, nil
}

func Logs(body []byte, isJSON bool) ([]models.Log, error) {
	var req logspb.ExportLogsServiceRequest
	if err := decode(body, isJSON, &req); err != nil {
		return nil, err
	}
	var out []models.Log
	for _, rl := range req.ResourceLogs {
		service, resource := resourceInfo(rl.Resource)
		for _, sl := range rl.ScopeLogs {
			for _, rec := range sl.LogRecords {
				at := rec.TimeUnixNano
				if at == 0 {
					at = rec.ObservedTimeUnixNano
				}
				message := text(rec.Body)
				if message == "" {
					message = rec.EventName
				}
				out = append(out, models.Log{
					TraceID: hex.EncodeToString(rec.TraceId), SpanID: hex.EncodeToString(rec.SpanId),
					ServiceName: service, Severity: severity(rec), Message: message,
					Timestamp: nanos(at), Attributes: merge(resource, rec.Attributes),
				})
			}
		}
	}
	return out, nil
}

// Metrics keeps gauges and sums as they are. A histogram becomes two series,
// "<name>.avg" and "<name>.count", since buckets are not stored.
func Metrics(body []byte, isJSON bool) ([]models.Metric, error) {
	var req metricspb.ExportMetricsServiceRequest
	if err := decode(body, isJSON, &req); err != nil {
		return nil, err
	}
	var out []models.Metric
	for _, rm := range req.ResourceMetrics {
		service, _ := resourceInfo(rm.Resource)
		add := func(name string, value float64, at uint64, attrs []*commonpb.KeyValue) {
			out = append(out, models.Metric{ServiceName: service, MetricName: name, Value: value,
				Timestamp: nanos(at), Labels: merge(nil, attrs)})
		}
		distribution := func(name string, sum float64, count, at uint64, attrs []*commonpb.KeyValue) {
			if count > 0 {
				add(name+".avg", sum/float64(count), at, attrs)
			}
			add(name+".count", float64(count), at, attrs)
		}
		for _, sm := range rm.ScopeMetrics {
			for _, m := range sm.Metrics {
				for _, p := range append(m.GetGauge().GetDataPoints(), m.GetSum().GetDataPoints()...) {
					add(m.Name, number(p), p.TimeUnixNano, p.Attributes)
				}
				for _, p := range m.GetHistogram().GetDataPoints() {
					distribution(m.Name, p.GetSum(), p.Count, p.TimeUnixNano, p.Attributes)
				}
				for _, p := range m.GetExponentialHistogram().GetDataPoints() {
					distribution(m.Name, p.GetSum(), p.Count, p.TimeUnixNano, p.Attributes)
				}
				for _, p := range m.GetSummary().GetDataPoints() {
					distribution(m.Name, p.Sum, p.Count, p.TimeUnixNano, p.Attributes)
				}
			}
		}
	}
	return out, nil
}

func decode(body []byte, isJSON bool, msg proto.Message) error {
	if !isJSON {
		if err := proto.Unmarshal(body, msg); err != nil {
			return fmt.Errorf("invalid OTLP protobuf: %w", err)
		}
		return nil
	}
	// OTLP/JSON writes IDs as hex, while standard protobuf JSON expects base64.
	dec := json.NewDecoder(bytes.NewReader(body))
	dec.UseNumber()
	var tree any
	if err := dec.Decode(&tree); err != nil {
		return fmt.Errorf("invalid JSON: %w", err)
	}
	if err := hexIDsToBase64(tree); err != nil {
		return err
	}
	fixed, err := json.Marshal(tree)
	if err != nil {
		return err
	}
	if err := (protojson.UnmarshalOptions{DiscardUnknown: true}).Unmarshal(fixed, msg); err != nil {
		return fmt.Errorf("invalid OTLP JSON: %w", err)
	}
	return nil
}

func hexIDsToBase64(node any) error {
	switch v := node.(type) {
	case []any:
		for _, item := range v {
			if err := hexIDsToBase64(item); err != nil {
				return err
			}
		}
	case map[string]any:
		for k, item := range v {
			switch k {
			case "traceId", "spanId", "parentSpanId", "trace_id", "span_id", "parent_span_id":
				if s, ok := item.(string); ok {
					raw, err := hex.DecodeString(s)
					if err != nil {
						return fmt.Errorf("%s is not hexadecimal", k)
					}
					v[k] = base64.StdEncoding.EncodeToString(raw)
				}
			default:
				if err := hexIDsToBase64(item); err != nil {
					return err
				}
			}
		}
	}
	return nil
}

func resourceInfo(r *resourcepb.Resource) (service string, attrs map[string]string) {
	attrs = merge(nil, r.GetAttributes())
	service = attrs["service.name"]
	delete(attrs, "service.name")
	if service == "" {
		service = "unknown_service"
	}
	return service, attrs
}

func merge(base map[string]string, kvs []*commonpb.KeyValue) map[string]string {
	out := make(map[string]string, len(base)+len(kvs))
	for k, v := range base {
		out[k] = v
	}
	for _, kv := range kvs {
		out[kv.Key] = text(kv.Value)
	}
	return out
}

func text(v *commonpb.AnyValue) string {
	switch x := v.GetValue().(type) {
	case nil:
		return ""
	case *commonpb.AnyValue_StringValue:
		return x.StringValue
	case *commonpb.AnyValue_BoolValue:
		return strconv.FormatBool(x.BoolValue)
	case *commonpb.AnyValue_IntValue:
		return strconv.FormatInt(x.IntValue, 10)
	case *commonpb.AnyValue_DoubleValue:
		return strconv.FormatFloat(x.DoubleValue, 'g', -1, 64)
	case *commonpb.AnyValue_BytesValue:
		return base64.StdEncoding.EncodeToString(x.BytesValue)
	default:
		raw, _ := json.Marshal(plain(v))
		return string(raw)
	}
}

// plain converts nested values to ordinary JSON types.
func plain(v *commonpb.AnyValue) any {
	switch x := v.GetValue().(type) {
	case *commonpb.AnyValue_ArrayValue:
		list := []any{}
		for _, item := range x.ArrayValue.GetValues() {
			list = append(list, plain(item))
		}
		return list
	case *commonpb.AnyValue_KvlistValue:
		m := map[string]any{}
		for _, kv := range x.KvlistValue.GetValues() {
			m[kv.Key] = plain(kv.Value)
		}
		return m
	case *commonpb.AnyValue_BoolValue:
		return x.BoolValue
	case *commonpb.AnyValue_IntValue:
		return x.IntValue
	default:
		return text(v)
	}
}

func number(p *metricdata.NumberDataPoint) float64 {
	if v, ok := p.Value.(*metricdata.NumberDataPoint_AsInt); ok {
		return float64(v.AsInt)
	}
	return p.GetAsDouble()
}

// severity prefers the number, which is standardised in steps of four per level.
func severity(rec *logdata.LogRecord) string {
	if n := int(rec.SeverityNumber); n >= 1 && n <= 24 {
		return []string{"TRACE", "DEBUG", "INFO", "WARN", "ERROR", "FATAL"}[(n-1)/4]
	}
	return rec.SeverityText
}

func nanos(n uint64) time.Time {
	if n == 0 || n > 1<<63-1 {
		return time.Time{}
	}
	return time.Unix(0, int64(n)).UTC()
}
