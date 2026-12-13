package service

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"errors"
	"fmt"
	"net"
	"net/netip"
	"net/url"
	"strings"

	"go.mongodb.org/mongo-driver/v2/bson"
	"go.mongodb.org/mongo-driver/v2/mongo/options"

	"github.com/bdemirpolat/leasegate/internal/model"
	"github.com/bdemirpolat/leasegate/internal/secret"
	"github.com/bdemirpolat/leasegate/internal/telemetry"
)

const defaultSamplePercent = 10

// MonitoringSettings is what the settings page shows. Secrets are never sent.
type MonitoringSettings struct {
	PageOn      bool         `json:"page_on"`
	MetricsOn   bool         `json:"metrics_on"`
	Listen      string       `json:"listen"` // of the monitoring port
	HasPassword bool         `json:"has_password"`
	OTel        OTelSettings `json:"otel"`
}

// OTelSettings is the collector, without its headers.
type OTelSettings struct {
	On            bool   `json:"on"`
	Endpoint      string `json:"endpoint"`
	HasHeaders    bool   `json:"has_headers"`
	Metrics       bool   `json:"metrics"`
	Traces        bool   `json:"traces"`
	SamplePercent int    `json:"sample_percent"`
}

// SaveMonitoringInput is the body of PUT /api/settings/monitoring.
type SaveMonitoringInput struct {
	PageOn    bool `json:"page_on"`
	MetricsOn bool `json:"metrics_on"`
}

// MonitorPassword is shown once. Empty: the old one still works.
type MonitorPassword struct {
	Password string `json:"password"`
}

// SaveOTelInput is the body of PUT /api/settings/otel and of the test.
type SaveOTelInput struct {
	On       bool   `json:"on"`
	Endpoint string `json:"endpoint" validate:"required_if=On true,omitempty,url,max=500"`
	// Headers are "Name: value" lines, for example an API key. Empty keeps the
	// stored ones, while the endpoint stays the same.
	Headers       string `json:"headers" validate:"max=4000"`
	RemoveHeaders bool   `json:"remove_headers"`
	Metrics       bool   `json:"metrics"`
	Traces        bool   `json:"traces"`
	SamplePercent int    `json:"sample_percent" validate:"min=1,max=100"`
}

func (s *Service) monitoring(ctx context.Context) (model.Monitoring, error) {
	doc, err := findOne[model.Monitoring](ctx, s.db.Collection(model.SettingsCollection), model.MonitoringID)
	if errors.Is(err, errNotFound) {
		return model.Monitoring{ID: model.MonitoringID, OTel: model.OTel{Metrics: true, Traces: true, SamplePercent: defaultSamplePercent}}, nil
	}
	return doc, err
}

// saveMonitoring stores the settings with their audit event.
func (s *Service) saveMonitoring(ctx context.Context, actor model.User, doc model.Monitoring, details string) error {
	event := byUser(actor, model.ActionMonitoringChanged)
	event.Details = details
	err := s.inTx(ctx, func(ctx context.Context) error {
		_, err := s.db.Collection(model.SettingsCollection).ReplaceOne(ctx, bson.D{{Key: "_id", Value: model.MonitoringID}}, doc,
			options.Replace().SetUpsert(true))
		if err != nil {
			return fmt.Errorf("save monitoring settings: %w", err)
		}
		return s.audit(ctx, event)
	})
	if err != nil {
		return err
	}
	return s.applyMonitoring(ctx, doc) // the other servers read it soon
}

// GetMonitoring returns the settings.
func (s *Service) GetMonitoring(ctx context.Context, actor model.User) (MonitoringSettings, error) {
	if !actor.IsAdmin {
		return MonitoringSettings{}, errForbidden
	}
	doc, err := s.monitoring(ctx)
	if err != nil {
		return MonitoringSettings{}, err
	}
	o := doc.OTel
	return MonitoringSettings{PageOn: doc.PageOn, MetricsOn: doc.MetricsOn, Listen: s.monitorListen, HasPassword: doc.PasswordOf != nil,
		OTel: OTelSettings{On: o.On, Endpoint: o.Endpoint, HasHeaders: o.Headers != nil,
			Metrics: o.Metrics, Traces: o.Traces, SamplePercent: o.SamplePercent}}, nil
}

// SaveMonitoring turns the monitoring page and /metrics on or off. The first
// time it makes their password.
func (s *Service) SaveMonitoring(ctx context.Context, actor model.User, in SaveMonitoringInput) (MonitorPassword, error) {
	var out MonitorPassword
	if !actor.IsAdmin {
		return out, errForbidden
	}
	doc, err := s.monitoring(ctx)
	if err != nil {
		return out, err
	}
	doc.PageOn, doc.MetricsOn = in.PageOn, in.MetricsOn
	if doc.PasswordOf == nil && (in.PageOn || in.MetricsOn) {
		out.Password, doc.PasswordOf = newMonitorPassword()
	}
	err = s.saveMonitoring(ctx, actor, doc, fmt.Sprintf("page: %t, metrics: %t", in.PageOn, in.MetricsOn))
	return out, err
}

// NewMonitorPassword replaces the password of the monitoring port.
func (s *Service) NewMonitorPassword(ctx context.Context, actor model.User) (MonitorPassword, error) {
	var out MonitorPassword
	if !actor.IsAdmin {
		return out, errForbidden
	}
	doc, err := s.monitoring(ctx)
	if err != nil {
		return out, err
	}
	out.Password, doc.PasswordOf = newMonitorPassword()
	return out, s.saveMonitoring(ctx, actor, doc, "new password")
}

func newMonitorPassword() (string, []byte) {
	password := rand.Text()
	hash := sha256.Sum256([]byte(password))
	return password, hash[:]
}

// SaveOTel changes where data is sent.
func (s *Service) SaveOTel(ctx context.Context, actor model.User, in SaveOTelInput) error {
	if !actor.IsAdmin {
		return errForbidden
	}
	doc, err := s.monitoring(ctx)
	if err != nil {
		return err
	}
	if doc.OTel, err = s.otelFrom(doc.OTel, in); err != nil {
		return err
	}
	details := "OpenTelemetry off"
	if in.On {
		details = fmt.Sprintf("OpenTelemetry to %s, metrics: %t, traces: %t (%d%%)", in.Endpoint, in.Metrics, in.Traces, in.SamplePercent)
	}
	return s.saveMonitoring(ctx, actor, doc, details)
}

// TestOTel sends test data with the values of the form.
func (s *Service) TestOTel(ctx context.Context, actor model.User, in SaveOTelInput) error {
	if !actor.IsAdmin {
		return errForbidden
	}
	doc, err := s.monitoring(ctx)
	if err != nil {
		return err
	}
	in.On = true
	otel, err := s.otelFrom(doc.OTel, in)
	if err != nil {
		return err
	}
	cfg, err := s.collector(otel)
	if err != nil {
		return err
	}
	if err := s.tel.Test(ctx, cfg); err != nil {
		s.log.WarnContext(ctx, "OpenTelemetry test failed", "error", err)
		return errOTelTest
	}
	return nil
}

// otelFrom checks the input and puts it over the stored values.
func (s *Service) otelFrom(old model.OTel, in SaveOTelInput) (model.OTel, error) {
	if in.Endpoint != "" && !collectorURL(in.Endpoint) {
		return old, errOTelEndpoint
	}
	if in.On && !in.Metrics && !in.Traces {
		return old, errOTelNothing
	}
	next := model.OTel{On: in.On, Endpoint: in.Endpoint, Headers: old.Headers,
		Metrics: in.Metrics, Traces: in.Traces, SamplePercent: in.SamplePercent}
	switch {
	case in.Headers != "":
		if _, err := headers(in.Headers); err != nil {
			return old, err
		}
		next.Headers = s.box.Seal([]byte(in.Headers), secret.OTelHeaders, model.MonitoringID)
	case in.RemoveHeaders:
		next.Headers = nil
	case old.Headers != nil && in.Endpoint != old.Endpoint:
		return old, errOTelHeadersAgain // an API key must not go to a new address
	}
	return next, nil
}

// collectorURL allows https anywhere and http only inside a private network.
func collectorURL(raw string) bool {
	u, err := url.Parse(raw)
	if err != nil || u.Host == "" || u.User != nil || u.RawQuery != "" || u.Fragment != "" {
		return false
	}
	return u.Scheme == "https" || u.Scheme == "http" && privateHost(u.Hostname())
}

// privateHost is true for this computer, private addresses and names that only
// a local network knows.
func privateHost(host string) bool {
	if ip, err := netip.ParseAddr(host); err == nil {
		return ip.IsLoopback() || ip.IsPrivate()
	}
	return host == "localhost" || !strings.Contains(host, ".") && net.ParseIP(host) == nil ||
		strings.HasSuffix(host, ".internal") || strings.HasSuffix(host, ".local")
}

func headers(lines string) (map[string]string, error) {
	out := map[string]string{}
	for _, line := range strings.Split(lines, "\n") {
		if strings.TrimSpace(line) == "" {
			continue
		}
		name, value, ok := strings.Cut(line, ":")
		name, value = strings.TrimSpace(name), strings.TrimSpace(value)
		if !ok || name == "" || strings.ContainsAny(name, " \t") || value == "" {
			return nil, errOTelHeaders
		}
		out[name] = value
	}
	return out, nil
}

// collector is the sending configuration of stored settings.
func (s *Service) collector(o model.OTel) (telemetry.Config, error) {
	cfg := telemetry.Config{Endpoint: o.Endpoint, Metrics: o.Metrics, Traces: o.Traces, Ratio: float64(o.SamplePercent) / 100}
	if o.Headers == nil {
		return cfg, nil
	}
	lines, err := s.box.Open(o.Headers, secret.OTelHeaders, model.MonitoringID)
	if err != nil {
		return cfg, fmt.Errorf("decrypt collector headers: %w", err)
	}
	cfg.Headers, err = headers(string(lines))
	return cfg, err
}

// applyMonitoring keeps the values for the monitoring port, which must not
// need the database, and tells telemetry where to send.
func (s *Service) applyMonitoring(ctx context.Context, doc model.Monitoring) error {
	s.monitor.Store(&doc)
	var cfg telemetry.Config
	if doc.OTel.On {
		var err error
		if cfg, err = s.collector(doc.OTel); err != nil {
			return err
		}
	}
	return s.tel.Apply(ctx, cfg)
}

// MonitorAccess reports what the monitoring port shows, and if the password is
// right. It uses the last settings that were read, so it works when the
// database does not.
func (s *Service) MonitorAccess(password string) (page, metrics, ok bool) {
	doc := s.monitor.Load()
	if doc == nil {
		return false, false, false
	}
	hash := sha256.Sum256([]byte(password))
	return doc.PageOn, doc.MetricsOn, subtle.ConstantTimeCompare(hash[:], doc.PasswordOf) == 1
}

// state are the numbers for the metrics that only the database knows.
func (s *Service) state(ctx context.Context) (telemetry.State, error) {
	var out telemetry.State
	count := func(into *int64, collection string, filter bson.D) error {
		n, err := s.db.Collection(collection).CountDocuments(ctx, filter)
		*into = n
		return err
	}
	err := errors.Join(
		count(&out.PendingRequests, model.RequestCollection, bson.D{{Key: "status", Value: model.StatusPending}}),
		count(&out.ActiveGrants, model.GrantCollection, bson.D{{Key: "removed_at", Value: nil}}),
		// The job runs every 5 seconds, so only a minute late means trouble.
		count(&out.OverdueGrants, model.GrantCollection, bson.D{{Key: "removed_at", Value: nil},
			{Key: "expires_at", Value: bson.D{{Key: "$lt", Value: s.now().Add(-overdueAfter)}}}}),
	)
	return out, err
}
