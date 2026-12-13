package service

import (
	"context"
	"errors"
	"log/slog"
	"time"

	"github.com/bdemirpolat/leasegate/internal/model"
	"github.com/bdemirpolat/leasegate/internal/secret"
	"github.com/bdemirpolat/leasegate/internal/target"
)

// logEvent writes the log line of an audit event. It has no names and no
// details: the audit log has those.
func (s *Service) logEvent(ctx context.Context, e model.AuditEvent) {
	level := slog.LevelInfo
	switch e.Action {
	case model.ActionSetupTokenRejected, model.ActionRepairRejected, model.ActionCodeLocked:
		level = slog.LevelWarn // can mean an attack
	}
	s.log.LogAttrs(ctx, level, "event", slog.String("action", e.Action), slog.String("actor", e.Actor),
		slog.String("target", e.Target), slog.String("cluster", e.ClusterID))
}

// logCall writes the debug line of a call to another system. The error itself
// is logged by whoever handles it.
func (s *Service) logCall(ctx context.Context, to string, start time.Time, err error, args ...any) {
	id := "" // the database or IdP, the only value that goes into metrics
	if len(args) == 2 {
		id, _ = args[1].(string)
	}
	s.tel.Call(ctx, to, id, start, err)
	s.log.DebugContext(ctx, "outgoing call", append([]any{"to", to, "duration_ms", time.Since(start).Milliseconds(), "ok", err == nil}, args...)...)
}

// retryLevel is the level of a failure that is tried again: a warning, unless
// trying again cannot help and a person must act.
func retryLevel(err error) slog.Level {
	if errors.Is(err, secret.ErrInvalid) || errors.Is(err, target.ErrAuth) || errors.Is(err, target.ErrRights) {
		return slog.LevelError
	}
	return slog.LevelWarn
}
