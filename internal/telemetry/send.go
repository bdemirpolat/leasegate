package telemetry

// Sending to an OpenTelemetry collector with OTLP over HTTP. It can be turned
// on, off and changed without a restart.

import (
	"context"
	"errors"
	"log/slog"
	"maps"
	"net/http"
	"strings"
	"sync/atomic"
	"time"

	"go.opentelemetry.io/otel/exporters/otlp/otlpmetric/otlpmetrichttp"
	"go.opentelemetry.io/otel/exporters/otlp/otlptrace/otlptracehttp"
	sdkmetric "go.opentelemetry.io/otel/sdk/metric"
	"go.opentelemetry.io/otel/sdk/metric/metricdata"
	sdktrace "go.opentelemetry.io/otel/sdk/trace"
	"go.opentelemetry.io/otel/trace"
)

const sendTimeout = 10 * time.Second

// Config says where to send. The zero value sends nothing.
type Config struct {
	Endpoint string // base URL, for example https://collector:4318
	Headers  map[string]string
	Metrics  bool
	Traces   bool
	Ratio    float64 // share of the requests that are traced
}

func (c Config) same(o Config) bool {
	return c.Endpoint == o.Endpoint && c.Metrics == o.Metrics && c.Traces == o.Traces && c.Ratio == o.Ratio &&
		maps.Equal(c.Headers, o.Headers)
}

// output is what Apply can change while the providers stay.
type output struct {
	log     *slog.Logger
	current atomic.Pointer[Config]
	metrics metricOut
	spans   spanOut
	sampler sampler
	failing atomic.Bool
}

// report logs one warning when sending stops working, and one line when it
// works again. The data of a failed send is thrown away.
func (o *output) report(ctx context.Context, err error) {
	switch failed := err != nil; {
	case o.failing.Swap(failed) == failed:
	case failed:
		o.log.WarnContext(ctx, "sending to the OpenTelemetry collector failed, data is dropped", "error", err)
	default:
		o.log.InfoContext(ctx, "sending to the OpenTelemetry collector works again")
	}
}

// client never follows a redirect: the headers can hold an API key.
var client = &http.Client{Timeout: sendTimeout, CheckRedirect: func(*http.Request, []*http.Request) error {
	return http.ErrUseLastResponse
}}

func newMetricExporter(ctx context.Context, cfg Config) (sdkmetric.Exporter, error) {
	return otlpmetrichttp.New(ctx, otlpmetrichttp.WithEndpointURL(strings.TrimSuffix(cfg.Endpoint, "/")+"/v1/metrics"),
		otlpmetrichttp.WithHeaders(cfg.Headers), otlpmetrichttp.WithHTTPClient(client),
		otlpmetrichttp.WithRetry(otlpmetrichttp.RetryConfig{}))
}

func newSpanExporter(ctx context.Context, cfg Config) (sdktrace.SpanExporter, error) {
	return otlptracehttp.New(ctx, otlptracehttp.WithEndpointURL(strings.TrimSuffix(cfg.Endpoint, "/")+"/v1/traces"),
		otlptracehttp.WithHeaders(cfg.Headers), otlptracehttp.WithHTTPClient(client),
		otlptracehttp.WithRetry(otlptracehttp.RetryConfig{}))
}

// Apply uses the settings. Calling it again with the same ones does nothing.
func (t *Telemetry) Apply(ctx context.Context, cfg Config) error {
	o := &t.out
	o.metrics.out, o.spans.out = o, o
	if old := o.current.Load(); old != nil && old.same(cfg) {
		return nil
	}
	var metrics sdkmetric.Exporter
	var spans sdktrace.SpanExporter
	var err error
	if cfg.Endpoint != "" && cfg.Metrics {
		if metrics, err = newMetricExporter(ctx, cfg); err != nil {
			return err
		}
	}
	ratio := 0.0
	if cfg.Endpoint != "" && cfg.Traces {
		if spans, err = newSpanExporter(ctx, cfg); err != nil {
			return err
		}
		ratio = cfg.Ratio
	}
	o.metrics.next.Store(&metrics)
	o.spans.next.Store(&spans)
	o.sampler.use(ratio)
	o.current.Store(&cfg)
	o.failing.Store(false)
	return nil
}

// Test sends one test span or metric and returns the answer of the collector.
func (t *Telemetry) Test(ctx context.Context, cfg Config) error {
	ctx, cancel := context.WithTimeout(ctx, sendTimeout)
	defer cancel()
	if cfg.Traces {
		exporter, err := newSpanExporter(ctx, cfg)
		if err != nil {
			return err
		}
		recorder := &keep{}
		provider := sdktrace.NewTracerProvider(sdktrace.WithSyncer(recorder))
		// A new root: the request of this test is itself not traced.
		_, span := provider.Tracer("leasegate").Start(ctx, "test from leasegate", trace.WithNewRoot())
		span.End()
		if err := errors.Join(exporter.ExportSpans(ctx, recorder.spans), exporter.Shutdown(ctx)); err != nil {
			return err
		}
	}
	if cfg.Metrics {
		exporter, err := newMetricExporter(ctx, cfg)
		if err != nil {
			return err
		}
		var data metricdata.ResourceMetrics
		if err := t.page.Collect(ctx, &data); err != nil {
			return err
		}
		return errors.Join(exporter.Export(ctx, &data), exporter.Shutdown(ctx))
	}
	return nil
}

type keep struct{ spans []sdktrace.ReadOnlySpan }

func (k *keep) ExportSpans(_ context.Context, spans []sdktrace.ReadOnlySpan) error {
	k.spans = append(k.spans, spans...)
	return nil
}
func (k *keep) Shutdown(context.Context) error { return nil }

// metricOut forwards to the exporter of the current settings.
type metricOut struct {
	out  *output
	next atomic.Pointer[sdkmetric.Exporter]
}

func (m *metricOut) Temporality(k sdkmetric.InstrumentKind) metricdata.Temporality {
	return sdkmetric.DefaultTemporalitySelector(k)
}

func (m *metricOut) Aggregation(k sdkmetric.InstrumentKind) sdkmetric.Aggregation {
	return sdkmetric.DefaultAggregationSelector(k)
}

func (m *metricOut) Export(ctx context.Context, data *metricdata.ResourceMetrics) error {
	if next := m.next.Load(); next != nil && *next != nil {
		m.out.report(ctx, (*next).Export(ctx, data))
	}
	return nil
}

func (m *metricOut) ForceFlush(context.Context) error { return nil }
func (m *metricOut) Shutdown(context.Context) error   { return nil }

// spanOut is metricOut for spans.
type spanOut struct {
	out  *output
	next atomic.Pointer[sdktrace.SpanExporter]
}

func (s *spanOut) ExportSpans(ctx context.Context, spans []sdktrace.ReadOnlySpan) error {
	if next := s.next.Load(); next != nil && *next != nil {
		s.out.report(ctx, (*next).ExportSpans(ctx, spans))
	}
	return nil
}

func (s *spanOut) Shutdown(context.Context) error { return nil }

// sampler traces nothing until a ratio is set. A trace that a trusted caller
// started keeps the caller's choice.
type sampler struct {
	next atomic.Pointer[sdktrace.Sampler]
}

func (s *sampler) use(ratio float64) {
	next := sdktrace.NeverSample()
	if ratio > 0 {
		next = sdktrace.ParentBased(sdktrace.TraceIDRatioBased(ratio))
	}
	s.next.Store(&next)
}

func (s *sampler) ShouldSample(p sdktrace.SamplingParameters) sdktrace.SamplingResult {
	if next := s.next.Load(); next != nil {
		return (*next).ShouldSample(p)
	}
	return sdktrace.NeverSample().ShouldSample(p)
}

func (s *sampler) Description() string { return "leasegate settings" }
