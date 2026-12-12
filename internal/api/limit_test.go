package api

import (
	"fmt"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"strconv"
	"strings"
	"testing"
	"time"
)

func TestRateLimiterAllowAndRefill(t *testing.T) {
	now := time.Date(2026, 12, 12, 10, 0, 0, 0, time.UTC)
	lim := newRateLimiter(3, time.Minute)
	lim.now = func() time.Time { return now }

	for i := range 3 {
		if ok, wait := lim.allow("k1"); !ok || wait != 0 {
			t.Fatalf("call %d = (%v, %v), want (true, 0)", i+1, ok, wait)
		}
	}
	ok, wait := lim.allow("k1")
	if ok || wait <= 0 {
		t.Fatalf("call 4 = (%v, %v), want (false, >0)", ok, wait)
	}

	now = now.Add(wait)
	if ok, w := lim.allow("k1"); !ok || w != 0 {
		t.Fatalf("after %v: allow() = (%v, %v), want (true, 0)", wait, ok, w)
	}

	// Advancing past the full window evicts expired entries on the next call.
	now = now.Add(time.Minute)
	if ok, _ := lim.allow("k2"); !ok {
		t.Fatal("allow(k2) = false, want true")
	}
	if _, exists := lim.entries["k1"]; exists {
		t.Fatal("expired entry k1 was not pruned")
	}
}

func TestRateLimiterBoundedMemory(t *testing.T) {
	now := time.Date(2026, 12, 12, 10, 0, 0, 0, time.UTC)
	lim := newRateLimiter(60, time.Minute)
	lim.now = func() time.Time { return now }

	for i := range 25_000 {
		key := fmt.Sprintf("198.51.%d.%d", i/256, i%256)
		lim.allow(key)
		if len(lim.entries) > maxLimitEntries {
			t.Fatalf("entries = %d at step %d, exceeds %d", len(lim.entries), i, maxLimitEntries)
		}
	}
	if len(lim.entries) != maxLimitEntries {
		t.Fatalf("entries = %d, want %d", len(lim.entries), maxLimitEntries)
	}

	now = now.Add(time.Minute)
	lim.allow("fresh")
	if len(lim.entries) != 1 {
		t.Fatalf("entries after window expiry = %d, want 1", len(lim.entries))
	}
}

func TestClientIP(t *testing.T) {
	trustedOne := []netip.Prefix{netip.MustParsePrefix("10.0.0.0/8")}
	trustedChain := []netip.Prefix{
		netip.MustParsePrefix("10.0.0.0/8"),
		netip.MustParsePrefix("192.168.0.0/16"),
	}

	tests := []struct {
		name    string
		remote  string
		xff     []string
		trusted []netip.Prefix
		want    string
	}{
		{
			name:   "no trusted proxies ignores X-Forwarded-For",
			remote: "198.51.100.10:1234",
			xff:    []string{"1.2.3.4"},
			want:   "198.51.100.10",
		},
		{
			name:    "untrusted peer ignores X-Forwarded-For",
			remote:  "198.51.100.10:1234",
			xff:     []string{"1.2.3.4"},
			trusted: trustedOne,
			want:    "198.51.100.10",
		},
		{
			name:    "trusted proxy returns rightmost untrusted IP",
			remote:  "10.0.0.5:1234",
			xff:     []string{"1.1.1.1, 198.51.100.20"},
			trusted: trustedOne,
			want:    "198.51.100.20",
		},
		{
			name:    "chained trusted proxies walk right to left",
			remote:  "10.0.0.5:1234",
			xff:     []string{"1.1.1.1", "203.0.113.7, 192.168.1.2"},
			trusted: trustedChain,
			want:    "203.0.113.7",
		},
		{
			name:    "ipv4-mapped ipv6 peer matches ipv4 prefix",
			remote:  "[::ffff:10.0.0.5]:1234",
			xff:     []string{"203.0.113.9"},
			trusted: trustedOne,
			want:    "203.0.113.9",
		},
		{
			name:    "malformed X-Forwarded-For falls back safely",
			remote:  "10.0.0.5:1234",
			xff:     []string{"not-an-ip, 192.168.1.2"},
			trusted: trustedChain,
			want:    "192.168.1.2",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			req := httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/", nil)
			req.RemoteAddr = tt.remote
			for _, v := range tt.xff {
				req.Header.Add("X-Forwarded-For", v)
			}
			if got := clientIP(req, tt.trusted); got != tt.want {
				t.Fatalf("clientIP() = %q, want %q", got, tt.want)
			}
		})
	}
}

func TestLimitByWrites429AndRetryAfter(t *testing.T) {
	h := &Handler{log: slog.New(slog.DiscardHandler)}
	lim := newRateLimiter(1, time.Minute)
	handler := h.limitBy(lim, func(*http.Request) string { return "k" }, func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusNoContent)
	})

	rec1 := httptest.NewRecorder()
	handler(rec1, httptest.NewRequestWithContext(t.Context(), http.MethodPost, "/", nil))
	if rec1.Code != http.StatusNoContent {
		t.Fatalf("first status = %d, want 204", rec1.Code)
	}

	rec2 := httptest.NewRecorder()
	handler(rec2, httptest.NewRequestWithContext(t.Context(), http.MethodPost, "/", nil))
	if rec2.Code != http.StatusTooManyRequests {
		t.Fatalf("second status = %d, want 429", rec2.Code)
	}
	secs, err := strconv.Atoi(rec2.Header().Get("Retry-After"))
	if err != nil || secs < 1 {
		t.Fatalf("Retry-After = %q, want >= 1", rec2.Header().Get("Retry-After"))
	}
	body := rec2.Body.String()
	if !strings.Contains(body, `"code":"rate_limited"`) || !strings.Contains(body, "Try again in ") {
		t.Fatalf("body = %s, want rate_limited with wait time", body)
	}
}
