package api

import (
	"container/list"
	"fmt"
	"math"
	"net"
	"net/http"
	"net/netip"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/bdemirpolat/leasegate/internal/service"
)

const maxLimitEntries = 10_000

type rateLimiter struct {
	mu         sync.Mutex
	limit      int
	window     time.Duration
	rate       float64 // tokens per second
	maxEntries int
	now        func() time.Time
	entries    map[string]*list.Element
	order      *list.List // front = most recent, back = oldest
}

type limitEntry struct {
	key    string
	tokens float64
	last   time.Time
}

func newRateLimiter(limit int, window time.Duration) *rateLimiter {
	return &rateLimiter{
		limit:      limit,
		window:     window,
		rate:       float64(limit) / window.Seconds(),
		maxEntries: maxLimitEntries,
		now:        time.Now,
		entries:    make(map[string]*list.Element),
		order:      list.New(),
	}
}

func (l *rateLimiter) allow(key string) (bool, time.Duration) {
	l.mu.Lock()
	defer l.mu.Unlock()

	now := l.now()
	for back := l.order.Back(); back != nil; back = l.order.Back() {
		entry := back.Value.(*limitEntry)
		if now.Sub(entry.last) < l.window {
			break
		}
		l.order.Remove(back)
		delete(l.entries, entry.key)
	}

	if el, ok := l.entries[key]; ok {
		entry := el.Value.(*limitEntry)
		if elapsed := now.Sub(entry.last).Seconds(); elapsed > 0 {
			entry.tokens = min(float64(l.limit), entry.tokens+elapsed*l.rate)
		}
		entry.last = now
		l.order.MoveToFront(el)
		if entry.tokens >= 1 {
			entry.tokens--
			return true, 0
		}
		secs := max(1, int(math.Ceil((1-entry.tokens)/l.rate)))
		return false, time.Duration(secs) * time.Second
	}

	for len(l.entries) >= l.maxEntries {
		back := l.order.Back()
		if back == nil {
			break
		}
		entry := back.Value.(*limitEntry)
		l.order.Remove(back)
		delete(l.entries, entry.key)
	}

	entry := &limitEntry{key: key, tokens: float64(l.limit - 1), last: now}
	l.entries[key] = l.order.PushFront(entry)
	return true, 0
}

// clientIP returns the caller's IP address. X-Forwarded-For is read from right
// to left only when the direct connection comes from a configured trusted proxy.
func clientIP(r *http.Request, trusted []netip.Prefix) string {
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		host = strings.Trim(r.RemoteAddr, "[]")
	}
	peer, err := netip.ParseAddr(host)
	if err != nil {
		return r.RemoteAddr
	}
	peer = peer.Unmap()
	if !isTrustedProxy(peer, trusted) {
		return peer.String()
	}

	var parts []string
	for _, header := range r.Header.Values("X-Forwarded-For") {
		parts = append(parts, strings.Split(header, ",")...)
	}
	lastValid := peer.String()
	for i := len(parts) - 1; i >= 0; i-- {
		ip, err := netip.ParseAddr(strings.TrimSpace(parts[i]))
		if err != nil {
			return lastValid
		}
		ip = ip.Unmap()
		lastValid = ip.String()
		if !isTrustedProxy(ip, trusted) {
			return ip.String()
		}
	}
	return lastValid
}

func isTrustedProxy(ip netip.Addr, trusted []netip.Prefix) bool {
	for _, p := range trusted {
		if p.Contains(ip) {
			return true
		}
	}
	return false
}

func (h *Handler) writeRateLimited(w http.ResponseWriter, r *http.Request, wait time.Duration) {
	secs := max(1, int(math.Ceil(wait.Seconds())))
	w.Header().Set("Retry-After", strconv.Itoa(secs))
	h.writeError(w, r, rateLimited(wait))
}

func rateLimited(wait time.Duration) *service.Error {
	return &service.Error{
		Status:  http.StatusTooManyRequests,
		Code:    "rate_limited",
		Message: "Too many requests. Try again in " + formatWait(max(1, int(math.Ceil(wait.Seconds())))) + ".",
	}
}

func formatWait(secs int) string {
	if secs < 60 {
		if secs == 1 {
			return "1 second"
		}
		return fmt.Sprintf("%d seconds", secs)
	}
	mins := (secs + 59) / 60
	if mins == 1 {
		return "1 minute"
	}
	return fmt.Sprintf("%d minutes", mins)
}

func (h *Handler) limitBy(lim *rateLimiter, key func(*http.Request) string, next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if ok, wait := lim.allow(key(r)); !ok {
			h.writeRateLimited(w, r, wait)
			return
		}
		next(w, r)
	}
}
