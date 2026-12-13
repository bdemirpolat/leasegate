package service

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"runtime/debug"
	"sync/atomic"
	"time"

	"go.mongodb.org/mongo-driver/v2/bson"
	"go.mongodb.org/mongo-driver/v2/mongo/options"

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
	res := SystemSettings{Version: "unknown", PublicURL: s.publicURL, Listen: s.listen}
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
	err := s.inTx(ctx, func(ctx context.Context) error {
		_, err := s.db.Collection(model.SettingsCollection).ReplaceOne(ctx, bson.D{{Key: "_id", Value: model.DebugID}}, doc,
			options.Replace().SetUpsert(true))
		if err != nil {
			return fmt.Errorf("save debug mode: %w", err)
		}
		return s.audit(ctx, event)
	})
	if err != nil {
		return err
	}
	s.applyDebug(ctx, doc.Until) // the other servers read it soon
	return nil
}

// readSettings takes over changes that another server saved. When the database
// does not answer, the last values stay.
func (s *Service) readSettings(ctx context.Context) error {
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
	doc, err := findOne[model.Debug](ctx, s.db.Collection(model.SettingsCollection), model.DebugID)
	if errors.Is(err, errNotFound) {
		return model.Debug{}, nil
	}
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
		s.log.InfoContext(ctx, "debug mode is on", "until", until.UTC())
	} else {
		s.log.InfoContext(ctx, "debug mode is off")
	}
}
