// Package telemetry measures the server once, with the OpenTelemetry SDK, and
// gives the numbers to the monitoring page, to Prometheus and to a collector
// (design 8.2 and 8.4).
//
// Labels and attributes hold only short fixed lists: route pattern, method,
// status, database or IdP id. Never a user, an email, a URL, a query, a secret
// or the host of a managed cluster.
package telemetry

import (
	"context"
	"log/slog"
	"net/http"
	"runtime"
	"sync/atomic"
	"syscall"
	"time"

	"github.com/prometheus/client_golang/prometheus"
	"github.com/prometheus/client_golang/prometheus/promhttp"
	"go.mongodb.org/mongo-driver/v2/event"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/codes"
	otelprom "go.opentelemetry.io/otel/exporters/prometheus"
	"go.opentelemetry.io/otel/metric"
	sdkmetric "go.opentelemetry.io/otel/sdk/metric"
	"go.opentelemetry.io/otel/sdk/resource"
	sdktrace "go.opentelemetry.io/otel/sdk/trace"
	"go.opentelemetry.io/otel/trace"
)

const sendEvery = 30 * time.Second

// Names of the metrics, as the monitoring page reads them.
const (
	metricRequests = "http.server.request.duration"
	metricOutgoing = "leasegate.outgoing.duration"
	metricJobs     = "leasegate.job.duration"
	metricLogs     = "leasegate.log.lines"
)

// Buckets of all durations, in seconds. 1 is the limit of a "slow" one.
var buckets = []float64{0.005, 0.01, 0.025, 0.05, 0.1, 0.25, 0.5, 1, 2.5, 5, 10}

// State are numbers that only the metadata database knows.
type State struct {
	PendingRequests int64
	ActiveGrants    int64
	OverdueGrants   int64 // past their end, and the user is not removed yet
}

// Telemetry holds the instruments. Make it with New.
type Telemetry struct {
	version string
	started time.Time
	log     *slog.Logger

	registry *prometheus.Registry
	page     *sdkmetric.ManualReader // the monitoring page reads here
	meters   *sdkmetric.MeterProvider
	tracers  *sdktrace.TracerProvider
	tracer   trace.Tracer

	requests, outgoing, jobs metric.Float64Histogram
	logs                     metric.Int64Counter

	out        output
	lastRevoke atomic.Int64 // unix seconds of the last revoke run that worked
	state      atomic.Pointer[func(context.Context) (State, error)]
}

// New makes the instruments. Nothing leaves the server until Apply.
func New(version string) (*Telemetry, error) {
	t := &Telemetry{version: version, started: time.Now(), log: slog.New(slog.DiscardHandler),
		registry: prometheus.NewRegistry(), page: sdkmetric.NewManualReader()}
	prom, err := otelprom.New(otelprom.WithRegisterer(t.registry), otelprom.WithoutScopeInfo())
	if err != nil {
		return nil, err
	}
	res := resource.NewSchemaless(attribute.String("service.name", "leasegate"), attribute.String("service.version", version))
	t.meters = sdkmetric.NewMeterProvider(sdkmetric.WithResource(res), sdkmetric.WithReader(prom), sdkmetric.WithReader(t.page),
		sdkmetric.WithReader(sdkmetric.NewPeriodicReader(&t.out.metrics, sdkmetric.WithInterval(sendEvery))))
	t.tracers = sdktrace.NewTracerProvider(sdktrace.WithResource(res), sdktrace.WithSampler(&t.out.sampler),
		sdktrace.WithBatcher(&t.out.spans)) // a bounded queue: a slow collector loses data, never slows us
	t.tracer = t.tracers.Tracer("leasegate")
	return t, t.instruments()
}

// UseLogger sets where problems of sending are written.
func (t *Telemetry) UseLogger(log *slog.Logger) { t.log, t.out.log = log, log }

// Shutdown sends what is waiting and stops.
func (t *Telemetry) Shutdown(ctx context.Context) {
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	// Errors of sending are already logged by the exporters.
	_ = t.tracers.Shutdown(ctx)
	_ = t.meters.Shutdown(ctx)
}

// UseState connects the numbers from the metadata database.
func (t *Telemetry) UseState(read func(context.Context) (State, error)) { t.state.Store(&read) }

func (t *Telemetry) instruments() error {
	m := t.meters.Meter("leasegate")
	var err error
	duration := func(name, description string) metric.Float64Histogram {
		h, e := m.Float64Histogram(name, metric.WithDescription(description), metric.WithUnit("s"),
			metric.WithExplicitBucketBoundaries(buckets...))
		if err == nil {
			err = e
		}
		return h
	}
	t.requests = duration(metricRequests, "Incoming requests")
	t.outgoing = duration(metricOutgoing, "Calls to the metadata database, managed databases, identity providers and the mail server")
	t.jobs = duration(metricJobs, "Runs of background jobs")
	if err != nil {
		return err
	}
	if t.logs, err = m.Int64Counter(metricLogs, metric.WithDescription("Log lines per level")); err != nil {
		return err
	}
	return t.gauges(m)
}

func (t *Telemetry) gauges(m metric.Meter) error {
	var err error
	gauge := func(name, description, unit string) metric.Int64ObservableGauge {
		g, e := m.Int64ObservableGauge(name, metric.WithDescription(description), metric.WithUnit(unit))
		if err == nil {
			err = e
		}
		return g
	}
	uptime := gauge("leasegate.uptime", "Time since the start", "s")
	goroutines := gauge("leasegate.goroutines", "Running tasks in Go", "")
	memory := gauge("leasegate.memory", "Memory the process holds", "By")
	pending := gauge("leasegate.requests.pending", "Requests waiting for approval", "")
	active := gauge("leasegate.grants.active", "Temporary users that are in use", "")
	overdue := gauge("leasegate.grants.overdue", "Temporary users past their end that still exist", "")
	lastRevoke := gauge("leasegate.revoke.last_success", "Unix time of the last revoke run that worked", "s")
	if err != nil {
		return err
	}
	cpu, err := m.Float64ObservableCounter("leasegate.cpu.time", metric.WithDescription("CPU time of the process"), metric.WithUnit("s"))
	if err != nil {
		return err
	}
	_, err = m.RegisterCallback(func(ctx context.Context, o metric.Observer) error {
		o.ObserveInt64(uptime, int64(time.Since(t.started).Seconds()))
		o.ObserveInt64(goroutines, int64(runtime.NumGoroutine()))
		var mem runtime.MemStats
		runtime.ReadMemStats(&mem)
		o.ObserveInt64(memory, int64(mem.Sys-mem.HeapReleased)) //nolint:gosec // far below the int64 limit
		var usage syscall.Rusage
		if syscall.Getrusage(syscall.RUSAGE_SELF, &usage) == nil {
			o.ObserveFloat64(cpu, seconds(usage.Utime)+seconds(usage.Stime))
		}
		if at := t.lastRevoke.Load(); at != 0 {
			o.ObserveInt64(lastRevoke, at)
		}
		if read := t.state.Load(); read != nil {
			ctx, cancel := context.WithTimeout(ctx, 2*time.Second)
			defer cancel()
			// Without the database these are left out: the page must still work.
			if state, err := (*read)(ctx); err == nil {
				o.ObserveInt64(pending, state.PendingRequests)
				o.ObserveInt64(active, state.ActiveGrants)
				o.ObserveInt64(overdue, state.OverdueGrants)
			}
		}
		return nil
	}, uptime, goroutines, memory, pending, active, overdue, lastRevoke, cpu)
	return err
}

func seconds(v syscall.Timeval) float64 { return float64(v.Sec) + float64(v.Usec)/1e6 }

// Handler answers GET /metrics for Prometheus.
func (t *Telemetry) Handler() http.Handler {
	return promhttp.HandlerFor(t.registry, promhttp.HandlerOpts{})
}

// Request records one incoming request.
func (t *Telemetry) Request(ctx context.Context, route, method string, status int, took time.Duration) {
	t.requests.Record(ctx, took.Seconds(), metric.WithAttributes(attribute.String("http.route", route),
		attribute.String("http.request.method", method), attribute.Int("http.response.status_code", status)))
}

// Call records one call to another system, and a step of the trace. kind is a
// fixed word, id a database or IdP id or "".
func (t *Telemetry) Call(ctx context.Context, kind, id string, start time.Time, err error) {
	t.count(ctx, kind, id, time.Since(start), err == nil)
	if !trace.SpanFromContext(ctx).IsRecording() {
		return
	}
	_, span := t.tracer.Start(ctx, kind, trace.WithTimestamp(start), trace.WithSpanKind(trace.SpanKindClient),
		trace.WithAttributes(attribute.String("leasegate.target", id)))
	if err != nil {
		span.SetStatus(codes.Error, "") // no error text: it can hold host names
	}
	span.End()
}

func (t *Telemetry) count(ctx context.Context, kind, id string, took time.Duration, ok bool) {
	t.outgoing.Record(ctx, took.Seconds(), metric.WithAttributes(attribute.String("kind", kind),
		attribute.String("target", id), attribute.Bool("ok", ok)))
}

// Job starts a run of a background job. The returned func ends it.
func (t *Telemetry) Job(ctx context.Context, name string) (context.Context, func(error)) {
	start := time.Now()
	ctx, span := t.tracer.Start(ctx, "job "+name)
	return ctx, func(err error) {
		t.jobs.Record(ctx, time.Since(start).Seconds(), metric.WithAttributes(
			attribute.String("job", name), attribute.Bool("ok", err == nil)))
		if err != nil {
			span.SetStatus(codes.Error, "")
		} else if name == "revoke" {
			t.lastRevoke.Store(time.Now().Unix())
		}
		span.End()
	}
}

// Tracer starts the spans of incoming requests.
func (t *Telemetry) Tracer() trace.Tracer { return t.tracer }

// CommandMonitor counts the commands to the metadata database. We do not use
// the ready package otelmongo, because it always sends the host and port.
func (t *Telemetry) CommandMonitor() *event.CommandMonitor {
	finished := func(ctx context.Context, e event.CommandFinishedEvent, ok bool) {
		t.count(ctx, "metadata database", "", e.Duration, ok)
		if !trace.SpanFromContext(ctx).IsRecording() {
			return
		}
		end := time.Now()
		_, span := t.tracer.Start(ctx, "metadata "+e.CommandName, trace.WithTimestamp(end.Add(-e.Duration)),
			trace.WithSpanKind(trace.SpanKindClient))
		if !ok {
			span.SetStatus(codes.Error, "")
		}
		span.End(trace.WithTimestamp(end))
	}
	return &event.CommandMonitor{
		Succeeded: func(ctx context.Context, e *event.CommandSucceededEvent) { finished(ctx, e.CommandFinishedEvent, true) },
		Failed:    func(ctx context.Context, e *event.CommandFailedEvent) { finished(ctx, e.CommandFinishedEvent, false) },
	}
}

// LogHandler counts the log lines and adds the trace ID, so a line and its
// trace can be found together.
func (t *Telemetry) LogHandler(next slog.Handler) slog.Handler { return logHandler{next, t} }

type logHandler struct {
	slog.Handler
	t *Telemetry
}

func (h logHandler) Handle(ctx context.Context, rec slog.Record) error {
	h.t.logs.Add(ctx, 1, metric.WithAttributes(attribute.String("level", rec.Level.String())))
	if sc := trace.SpanContextFromContext(ctx); sc.IsSampled() {
		rec.AddAttrs(slog.String("trace_id", sc.TraceID().String()))
	}
	return h.Handler.Handle(ctx, rec)
}

func (h logHandler) WithAttrs(attrs []slog.Attr) slog.Handler {
	return logHandler{h.Handler.WithAttrs(attrs), h.t}
}

func (h logHandler) WithGroup(name string) slog.Handler {
	return logHandler{h.Handler.WithGroup(name), h.t}
}
