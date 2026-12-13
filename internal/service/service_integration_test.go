//go:build integration

package service

import (
	"log/slog"
	"strings"
	"testing"

	"github.com/bdemirpolat/leasegate/internal/config"
)

func TestNew(t *testing.T) {
	if err := newTestService(t).Ping(t.Context()); err != nil {
		t.Fatalf("Ping() error = %v", err)
	}
}

func TestNewUnreachable(t *testing.T) {
	cfg := config.Config{
		DatabaseURI:  "mongodb://127.0.0.1:1/?serverSelectionTimeoutMS=300",
		DatabaseName: "unused",
	}
	_, err := New(t.Context(), cfg, nil, slog.New(slog.DiscardHandler), nil)
	if err == nil || !strings.Contains(err.Error(), "reach metadata database") {
		t.Fatalf("New() error = %v, want a 'reach metadata database' error", err)
	}
}
