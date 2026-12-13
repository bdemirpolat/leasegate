package telemetry

import (
	"cmp"
	"context"
	"slices"
	"strconv"
	"time"

	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/sdk/metric/metricdata"
)

// Route are the incoming requests of one route since the start.
type Route struct {
	Route  string
	Count  uint64
	Errors uint64 // answers with a 5xx status
	Slow   uint64 // longer than 1 second
}

// Outgoing are the calls to one other system since the start.
type Outgoing struct {
	Kind, Target  string
	Count, Errors uint64
	Seconds       float64 // together
}

// Average is the mean time of one call.
func (o Outgoing) Average() time.Duration {
	if o.Count == 0 {
		return 0
	}
	return time.Duration(o.Seconds / float64(o.Count) * float64(time.Second)).Round(time.Millisecond)
}

// Snapshot is what the monitoring page shows: the same numbers as /metrics.
type Snapshot struct {
	Version  string
	Routes   []Route
	Outgoing []Outgoing
	// Gauges by metric name. A number that could not be read is missing.
	Gauges map[string]int64
	CPU    time.Duration
	Logs   map[string]int64
}

// Snapshot reads all numbers now.
func (t *Telemetry) Snapshot(ctx context.Context) (Snapshot, error) {
	var data metricdata.ResourceMetrics
	if err := t.page.Collect(ctx, &data); err != nil {
		return Snapshot{}, err
	}
	s := Snapshot{Version: t.version, Gauges: map[string]int64{}, Logs: map[string]int64{}}
	routes := map[string]*Route{}
	outgoing := map[[2]string]*Outgoing{}
	for _, scope := range data.ScopeMetrics {
		for _, m := range scope.Metrics {
			switch d := m.Data.(type) {
			case metricdata.Gauge[int64]:
				for _, p := range d.DataPoints {
					s.Gauges[m.Name] = p.Value
				}
			case metricdata.Sum[float64]:
				for _, p := range d.DataPoints {
					s.CPU = time.Duration(p.Value * float64(time.Second)).Round(time.Millisecond)
				}
			case metricdata.Sum[int64]:
				for _, p := range d.DataPoints {
					s.Logs[label(p.Attributes, "level")] += p.Value
				}
			case metricdata.Histogram[float64]:
				for _, p := range d.DataPoints {
					switch m.Name {
					case metricRequests:
						name := label(p.Attributes, "http.route")
						r := routes[name]
						if r == nil {
							r = &Route{Route: name}
							routes[name] = r
						}
						r.Count += p.Count
						r.Slow += p.Count - atMost(p, 1)
						if status, _ := strconv.Atoi(label(p.Attributes, "http.response.status_code")); status >= 500 {
							r.Errors += p.Count
						}
					case metricOutgoing:
						key := [2]string{label(p.Attributes, "kind"), label(p.Attributes, "target")}
						o := outgoing[key]
						if o == nil {
							o = &Outgoing{Kind: key[0], Target: key[1]}
							outgoing[key] = o
						}
						o.Count += p.Count
						o.Seconds += p.Sum
						if label(p.Attributes, "ok") == "false" {
							o.Errors += p.Count
						}
					}
				}
			}
		}
	}
	for _, r := range routes {
		s.Routes = append(s.Routes, *r)
	}
	for _, o := range outgoing {
		s.Outgoing = append(s.Outgoing, *o)
	}
	slices.SortFunc(s.Routes, func(a, b Route) int { return cmp.Compare(a.Route, b.Route) })
	slices.SortFunc(s.Outgoing, func(a, b Outgoing) int { return cmp.Or(cmp.Compare(a.Kind, b.Kind), cmp.Compare(a.Target, b.Target)) })
	return s, nil
}

func label(set attribute.Set, key string) string {
	v, _ := set.Value(attribute.Key(key))
	return v.String()
}

// atMost counts the values up to one bucket limit.
func atMost(p metricdata.HistogramDataPoint[float64], limit float64) uint64 {
	var n uint64
	for i, bound := range p.Bounds {
		if bound <= limit {
			n += p.BucketCounts[i]
		}
	}
	return n
}
