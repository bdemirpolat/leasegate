package api

import (
	"fmt"
	"html/template"
	"net/http"
	"time"

	"github.com/bdemirpolat/leasegate/internal/service"
	"github.com/bdemirpolat/leasegate/internal/telemetry"
)

// NewMonitorHandler serves the monitoring port: a status page on / and the
// metrics for Prometheus on /metrics, each with the password of the settings
// page (design 8.2). It only reads.
func NewMonitorHandler(svc *service.Service) http.Handler {
	metrics := svc.Telemetry().Handler()
	mux := http.NewServeMux()
	serve := func(pattern string, on func(page, metrics bool) bool, next http.HandlerFunc) {
		mux.HandleFunc(pattern, func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Cache-Control", "no-store")
			w.Header().Set("X-Content-Type-Options", "nosniff")
			_, password, _ := r.BasicAuth()
			page, scrape, right := svc.MonitorAccess(password)
			switch {
			case !on(page, scrape):
				http.NotFound(w, r)
			case !right:
				w.Header().Set("WWW-Authenticate", `Basic realm="leasegate monitoring - user name: admin", charset="UTF-8"`)
				http.Error(w, "User name: admin. The password is shown once, when it is made on the Settings page of leasegate.", http.StatusUnauthorized)
			default:
				next(w, r)
			}
		})
	}
	serve("GET /metrics", func(_, metrics bool) bool { return metrics }, metrics.ServeHTTP)
	serve("GET /{$}", func(page, _ bool) bool { return page }, func(w http.ResponseWriter, r *http.Request) {
		snapshot, err := svc.Telemetry().Snapshot(r.Context())
		if err != nil {
			http.Error(w, "The numbers could not be read.", http.StatusInternalServerError)
			return
		}
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.Header().Set("Content-Security-Policy", "default-src 'none'; style-src 'unsafe-inline'")
		// Best effort: the reader may be gone.
		_ = monitorPage.Execute(w, statusPage{Snapshot: snapshot, DatabaseUp: svc.Ping(r.Context()) == nil, Now: time.Now().In(svc.Zone())})
	})
	return mux
}

type statusPage struct {
	telemetry.Snapshot
	DatabaseUp bool
	Now        time.Time
}

// Number is a gauge as text, or "unknown" when it could not be read.
func (p statusPage) Number(name string) string {
	if v, ok := p.Gauges[name]; ok {
		return fmt.Sprint(v)
	}
	return "unknown"
}

func (p statusPage) Uptime() string {
	return (time.Duration(p.Gauges["leasegate.uptime"]) * time.Second).String()
}

// PerSecond is the average since the start.
func (p statusPage) PerSecond(count uint64) string {
	return fmt.Sprintf("%.3f", float64(count)/max(1, float64(p.Gauges["leasegate.uptime"])))
}

func (p statusPage) Memory() string {
	return fmt.Sprintf("%.0f MB", float64(p.Gauges["leasegate.memory"])/(1<<20))
}

func (p statusPage) LastRevoke() string {
	at, ok := p.Gauges["leasegate.revoke.last_success"]
	if !ok {
		return "not yet"
	}
	return p.Now.Sub(time.Unix(at, 0)).Round(time.Second).String() + " ago"
}

var monitorPage = template.Must(template.New("monitor").Parse(`<!doctype html>
<html lang="en">
<head>
<meta charset="utf-8">
<meta name="viewport" content="width=device-width, initial-scale=1">
<meta http-equiv="refresh" content="10">
<title>leasegate monitoring</title>
<style>
:root { color-scheme: light dark; }
body { font: 14px/1.5 system-ui, sans-serif; margin: 24px auto; max-width: 880px; padding: 0 16px; }
h2 { margin-top: 32px; font-size: 16px; }
table { width: 100%; border-collapse: collapse; }
th, td { text-align: left; padding: 6px 12px 6px 0; border-bottom: 1px solid #8884; vertical-align: top; }
td { overflow-wrap: anywhere; }
.facts th { width: 45%; }
.bad { color: #d33; font-weight: 600; }
.wrap { overflow-x: auto; }
</style>
</head>
<body>
<h1>leasegate monitoring</h1>
<p>This server only, since it started. Refreshes every 10 seconds. {{.Now.Format "2006-01-02 15:04:05 -07:00"}}</p>

<h2>Health</h2>
<table class="facts">
<tr><th>Metadata database</th><td>{{if .DatabaseUp}}reachable{{else}}<span class="bad">not reachable</span>{{end}}</td></tr>
<tr><th>Last revoke run that worked</th><td>{{.LastRevoke}}</td></tr>
<tr><th>Temporary users past their end</th><td{{if index .Gauges "leasegate.grants.overdue"}} class="bad"{{end}}>{{.Number "leasegate.grants.overdue"}}</td></tr>
<tr><th>Temporary users in use</th><td>{{.Number "leasegate.grants.active"}}</td></tr>
<tr><th>Requests waiting for approval</th><td>{{.Number "leasegate.requests.pending"}}</td></tr>
</table>

<h2>Process</h2>
<table class="facts">
<tr><th>Version</th><td>{{.Version}}</td></tr>
<tr><th>Uptime</th><td>{{.Uptime}}</td></tr>
<tr><th>CPU time</th><td>{{.CPU}}</td></tr>
<tr><th>Memory</th><td>{{.Memory}}</td></tr>
<tr><th>Goroutines (running tasks)</th><td>{{.Number "leasegate.goroutines"}}</td></tr>
<tr><th>Log lines</th><td>{{range $level, $n := .Logs}}{{$level}}: {{$n}} &nbsp; {{end}}</td></tr>
</table>

<h2>Incoming requests</h2>
<div class="wrap"><table>
<tr><th>Route</th><th>Count</th><th>Per second</th><th>Errors (5xx)</th><th>Slow (over 1 s)</th></tr>
{{range .Routes}}<tr><td>{{.Route}}</td><td>{{.Count}}</td><td>{{$.PerSecond .Count}}</td><td{{if .Errors}} class="bad"{{end}}>{{.Errors}}</td><td>{{.Slow}}</td></tr>
{{else}}<tr><td colspan="5">None yet.</td></tr>
{{end}}</table></div>

<h2>Calls to other systems</h2>
<div class="wrap"><table>
<tr><th>What</th><th>Which</th><th>Count</th><th>Errors</th><th>Average time</th></tr>
{{range .Outgoing}}<tr><td>{{.Kind}}</td><td>{{.Target}}</td><td>{{.Count}}</td><td{{if .Errors}} class="bad"{{end}}>{{.Errors}}</td><td>{{.Average}}</td></tr>
{{else}}<tr><td colspan="5">None yet.</td></tr>
{{end}}</table></div>
</body>
</html>
`))
