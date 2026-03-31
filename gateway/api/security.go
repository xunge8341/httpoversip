package api

import (
	"crypto/subtle"
	"log/slog"
	"net/http"
	"strings"
	"time"
)

type SecurityOptions struct {
	BearerToken string
	Scope       string
	Logger      *slog.Logger
	PublicPaths []string
}

func WrapHandler(next http.Handler, options SecurityOptions) http.Handler {
	if next == nil {
		return http.NewServeMux()
	}
	logger := options.Logger
	if logger == nil {
		logger = slog.Default()
	}
	public := map[string]struct{}{}
	for _, path := range options.PublicPaths {
		if trimmed := strings.TrimSpace(path); trimmed != "" {
			public[trimmed] = struct{}{}
		}
	}
	token := strings.TrimSpace(options.BearerToken)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		started := time.Now()
		rec := &statusRecorder{ResponseWriter: w, statusCode: http.StatusOK}
		subject := "public"
		if _, ok := public[r.URL.Path]; !ok && token != "" {
			auth := strings.TrimSpace(r.Header.Get("Authorization"))
			allowed := false
			if len(auth) >= 7 && strings.EqualFold(auth[:7], "Bearer ") {
				presented := strings.TrimSpace(auth[7:])
				allowed = subtle.ConstantTimeCompare([]byte(presented), []byte(token)) == 1
			}
			if !allowed {
				rec.Header().Set("WWW-Authenticate", `Bearer realm="httpoversip"`)
				http.Error(rec, "unauthorized", http.StatusUnauthorized)
				audit(logger, r, options.Scope, "anonymous", rec.statusCode, time.Since(started))
				return
			}
			subject = firstNonEmptySecurity(options.Scope, "token")
		}
		rec.Header().Set("X-HOS-Authorized-Scope", firstNonEmptySecurity(options.Scope, subject))
		next.ServeHTTP(rec, r)
		audit(logger, r, options.Scope, subject, rec.statusCode, time.Since(started))
	})
}

type statusRecorder struct {
	http.ResponseWriter
	statusCode int
}

func (r *statusRecorder) WriteHeader(code int) {
	r.statusCode = code
	r.ResponseWriter.WriteHeader(code)
}

func audit(logger *slog.Logger, r *http.Request, scope string, subject string, statusCode int, elapsed time.Duration) {
	if logger == nil || r == nil {
		return
	}
	logger.Info("http audit", "scope", strings.TrimSpace(scope), "subject", strings.TrimSpace(subject), "method", r.Method, "path", r.URL.Path, "remote", r.RemoteAddr, "status", statusCode, "latency_ms", elapsed.Milliseconds())
}

func firstNonEmptySecurity(values ...string) string {
	for _, value := range values {
		if trimmed := strings.TrimSpace(value); trimmed != "" {
			return trimmed
		}
	}
	return "unknown"
}
