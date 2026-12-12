//go:build integration

package service

import (
	"bytes"
	"log/slog"
	"strings"
	"testing"
	"time"
)

func TestDebugMode(t *testing.T) {
	c := newCompany(t)
	ctx := t.Context()
	var logs bytes.Buffer
	level := new(LogLevel)
	c.UseLogLevel(level)
	c.log = slog.New(slog.NewJSONHandler(&logs, &slog.HandlerOptions{Level: level}))
	c.clock = time.Now()

	_, err := c.GetSystemSettings(ctx, c.dev)
	c.want(err, errForbidden)
	c.want(c.SetDebug(ctx, c.dev, SetDebugInput{Hours: 1}), errForbidden)

	c.want(c.SetDebug(ctx, c.admin, SetDebugInput{Hours: 8}), nil)
	got, err := c.GetSystemSettings(ctx, c.admin)
	c.want(err, nil)
	if level.Level() != slog.LevelDebug || got.DebugUntil == nil || got.LogLevelEnv != "" {
		t.Fatalf("after on: level %v, settings %+v", level.Level(), got)
	}
	for _, want := range []string{`"msg":"debug mode is on"`, `"action":"debug_changed","actor":"` + c.admin.ID.Hex()} {
		if !strings.Contains(logs.String(), want) {
			t.Errorf("log has no %s: %s", want, logs.String())
		}
	}

	// Another server learns about it from the database.
	other := new(LogLevel)
	c.UseLogLevel(other)
	c.want(c.readSettings(ctx), nil)
	if other.Level() != slog.LevelDebug {
		t.Fatal("a second server did not turn debug on")
	}

	c.want(c.SetDebug(ctx, c.admin, SetDebugInput{}), nil)
	if other.Level() != slog.LevelInfo || !strings.Contains(logs.String(), `"msg":"debug mode is off"`) {
		t.Fatalf("after off: level %v", other.Level())
	}

	// It ends by itself: an end in the past means info.
	c.clock = time.Now().Add(-2 * time.Hour)
	c.want(c.SetDebug(ctx, c.admin, SetDebugInput{Hours: 1}), nil)
	got, err = c.GetSystemSettings(ctx, c.admin)
	c.want(err, nil)
	if other.Level() != slog.LevelInfo {
		t.Fatalf("level after the end = %v", other.Level())
	}

	// LEASEGATE_LOG_LEVEL wins.
	c.clock = time.Now()
	info := slog.LevelInfo
	other.Force(&info)
	c.want(c.SetDebug(ctx, c.admin, SetDebugInput{Hours: 1}), nil)
	got, err = c.GetSystemSettings(ctx, c.admin)
	c.want(err, nil)
	if other.Level() != slog.LevelInfo || got.LogLevelEnv != "info" {
		t.Fatalf("with the env variable: level %v, settings %+v", other.Level(), got)
	}
}
