package service

import (
	"context"
	"fmt"
	"log/slog"
	"runtime/debug"
	"sync/atomic"
	"time"

	"github.com/bdemirpolat/leasegate/internal/model"
)

// settingsEvery is how often each server reads the settings again, so a change
// reaches all servers without a restart.
const settingsEvery = 15 * time.Second

// LogLevel is the level of the server log, for slog. Admins turn debug on for
// some time in the web app; LEASEGATE_LOG_LEVEL wins over that. The zero value
// is info.
type LogLevel struct {
	env   atomic.Pointer[slog.Level]
	until atomic.Int64 // unix nanoseconds: debug before this time
	debug atomic.Bool  // what the log last said about debug mode
	zone  atomic.Pointer[time.Location]
}

// Zone is the time zone the server writes dates in. The zero value is UTC.
func (l *LogLevel) Zone() *time.Location {
	if zone := l.zone.Load(); zone != nil {
		return zone
	}
	return time.UTC
}

// Force sets the level of LEASEGATE_LOG_LEVEL. nil means it is not set.
func (l *LogLevel) Force(level *slog.Level) { l.env.Store(level) }

// Level implements slog.Leveler.
func (l *LogLevel) Level() slog.Level {
	if env := l.env.Load(); env != nil {
		return *env
	}
	if time.Now().UnixNano() < l.until.Load() {
		return slog.LevelDebug
	}
	return slog.LevelInfo
}

// UseLogLevel connects the level of the server log to the debug setting.
func (s *Service) UseLogLevel(level *LogLevel) { s.level = level }

// SystemSettings is what the Logs and About parts of the settings page show.
type SystemSettings struct {
	Version   string `json:"version"`
	PublicURL string `json:"public_url"`
	Listen    string `json:"listen"`
	// DebugUntil is set while debug mode, turned on in the web app, lasts.
	DebugUntil *time.Time `json:"debug_until"`
	// LogLevelEnv is LEASEGATE_LOG_LEVEL, or "". When set it wins.
	LogLevelEnv string `json:"log_level_env"`
	// TimeZone is the zone the server writes dates in.
	TimeZone string `json:"time_zone"`
}

// GetSystemSettings returns the read-only values and the debug mode.
func (s *Service) GetSystemSettings(ctx context.Context, actor model.User) (SystemSettings, error) {
	if !actor.IsAdmin {
		return SystemSettings{}, errForbidden
	}
	doc, err := s.debugSetting(ctx)
	if err != nil {
		return SystemSettings{}, err
	}
	zone, err := s.timeZone(ctx)
	if err != nil {
		return SystemSettings{}, err
	}
	res := SystemSettings{Version: "unknown", PublicURL: s.publicURL, Listen: s.listen, TimeZone: zone}
	if info, ok := debug.ReadBuildInfo(); ok {
		res.Version = info.Main.Version
	}
	if doc.Until.After(s.now()) {
		res.DebugUntil = &doc.Until
	}
	if env := s.level.env.Load(); env != nil {
		res.LogLevelEnv = map[slog.Level]string{slog.LevelInfo: "info", slog.LevelDebug: "debug"}[*env]
	}
	return res, nil
}

// SetDebugInput is the body of PUT /api/settings/debug. 0 hours turns it off.
type SetDebugInput struct {
	Hours int `json:"hours" validate:"oneof=0 1 8 24"`
}

// SetDebug turns debug mode on for some hours, or off.
func (s *Service) SetDebug(ctx context.Context, actor model.User, in SetDebugInput) error {
	if !actor.IsAdmin {
		return errForbidden
	}
	doc := model.Debug{ID: model.DebugID}
	event := byUser(actor, model.ActionDebugChanged)
	event.Details = "off"
	if in.Hours > 0 {
		doc.Until = s.now().Add(time.Duration(in.Hours) * time.Hour)
		event.Details = fmt.Sprintf("on for %d hours", in.Hours)
	}
	if err := s.saveSetting(ctx, model.DebugID, doc, event); err != nil {
		return err
	}
	s.applyDebug(ctx, doc.Until) // the other servers read it soon
	return nil
}

// SaveTimeZoneInput is the body of PUT /api/settings/time-zone.
type SaveTimeZoneInput struct {
	TimeZone string `json:"time_zone" validate:"required,max=64"`
}

// SaveTimeZone changes the zone the server writes dates in: logs, the
// monitoring page and dates inside texts. Data is stored in UTC, and the web
// app shows each user the zone of their browser.
func (s *Service) SaveTimeZone(ctx context.Context, actor model.User, in SaveTimeZoneInput) error {
	if !actor.IsAdmin {
		return errForbidden
	}
	// "Local" loads, but means the zone of the server.
	if _, err := time.LoadLocation(in.TimeZone); err != nil || in.TimeZone == "Local" {
		return errTimeZone
	}
	event := byUser(actor, model.ActionTimeZone)
	event.Details = in.TimeZone
	if err := s.saveSetting(ctx, model.TimeZoneID, model.TimeZone{ID: model.TimeZoneID, Name: in.TimeZone}, event); err != nil {
		return err
	}
	return s.applyTimeZone(ctx) // the other servers read it soon
}

func (s *Service) timeZone(ctx context.Context) (string, error) {
	doc, found, err := readSetting[model.TimeZone](ctx, s, model.TimeZoneID)
	if err != nil || !found {
		return "UTC", err
	}
	return doc.Name, nil
}

// Zone is the time zone the server writes dates in.
func (s *Service) Zone() *time.Location { return s.level.Zone() }

func (s *Service) applyTimeZone(ctx context.Context) error {
	name, err := s.timeZone(ctx)
	if err != nil {
		return err
	}
	zone, err := time.LoadLocation(name)
	if err != nil {
		return fmt.Errorf("load time zone %s: %w", name, err)
	}
	s.level.zone.Store(zone)
	return nil
}

// readSettings takes over changes that another server saved. When the database
// does not answer, the last values stay.
func (s *Service) readSettings(ctx context.Context) error {
	if err := s.applyTimeZone(ctx); err != nil {
		return err
	}
	doc, err := s.debugSetting(ctx)
	if err != nil {
		return err
	}
	s.applyDebug(ctx, doc.Until)
	monitoring, err := s.monitoring(ctx)
	if err != nil {
		return err
	}
	return s.applyMonitoring(ctx, monitoring)
}

func (s *Service) debugSetting(ctx context.Context) (model.Debug, error) {
	doc, _, err := readSetting[model.Debug](ctx, s, model.DebugID) // never saved: off
	return doc, err
}

// applyDebug uses the saved end time and says when debug mode starts or ends.
func (s *Service) applyDebug(ctx context.Context, until time.Time) {
	nanos := int64(0)
	if !until.IsZero() {
		nanos = until.UnixNano()
	}
	s.level.until.Store(nanos)
	on := s.level.env.Load() == nil && s.level.Level() == slog.LevelDebug
	if s.level.debug.Swap(on) == on {
		return
	}
	if on {
		s.log.InfoContext(ctx, "debug mode is on", "until", until)
	} else {
		s.log.InfoContext(ctx, "debug mode is off")
	}
}
