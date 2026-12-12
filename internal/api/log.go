package api

import (
	"context"
	"crypto/rand"
	"log/slog"
	"net/http"
	"time"
)

type logInfoKey struct{}

// logInfo is what log lines of one request share. It is a pointer in the
// context, so requireUser can tell logRequests who the user is.
type logInfo struct{ requestID, userID string }

// NewLogHandler adds the request ID to every line that is logged with the
// context of a request.
func NewLogHandler(next slog.Handler) slog.Handler { return logHandler{next} }

type logHandler struct{ slog.Handler }

func (h logHandler) Handle(ctx context.Context, rec slog.Record) error {
	if info, ok := ctx.Value(logInfoKey{}).(*logInfo); ok {
		rec.AddAttrs(slog.String("request_id", info.requestID))
	}
	return h.Handler.Handle(ctx, rec)
}

func (h logHandler) WithAttrs(attrs []slog.Attr) slog.Handler {
	return logHandler{h.Handler.WithAttrs(attrs)}
}

func (h logHandler) WithGroup(name string) slog.Handler {
	return logHandler{h.Handler.WithGroup(name)}
}

func setLogUser(ctx context.Context, userID string) {
	if info, ok := ctx.Value(logInfoKey{}).(*logInfo); ok {
		info.userID = userID
	}
}

// statusRecorder remembers the status of a response.
type statusRecorder struct {
	http.ResponseWriter
	status int
}

func (s *statusRecorder) WriteHeader(status int) {
	s.status = status
	s.ResponseWriter.WriteHeader(status)
}

func (s *statusRecorder) Unwrap() http.ResponseWriter { return s.ResponseWriter }

// logRequests gives each request an ID and logs it at debug level. It logs the
// route pattern, never the path or query: they can hold codes.
func (h *Handler) logRequests(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		info := &logInfo{requestID: rand.Text()}
		r = r.WithContext(context.WithValue(r.Context(), logInfoKey{}, info))
		rec := &statusRecorder{ResponseWriter: w, status: http.StatusOK}
		start := time.Now()
		next.ServeHTTP(rec, r)
		if isHealthCheck(r.URL.Path) {
			return
		}
		h.log.DebugContext(r.Context(), "request", "method", r.Method, "route", r.Pattern,
			"status", rec.status, "duration_ms", time.Since(start).Milliseconds(), "user_id", info.userID)
	})
}
