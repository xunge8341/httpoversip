package transport

import (
	"io"
	"log/slog"
)

func ensureLogger(logger *slog.Logger) *slog.Logger {
	if logger != nil {
		return logger
	}
	return slog.New(slog.NewTextHandler(io.Discard, &slog.HandlerOptions{}))
}

func LogBusinessEvent(logger *slog.Logger, event string, attrs ...any) {
	logger = ensureLogger(logger)
	fields := make([]any, 0, len(attrs)+2)
	fields = append(fields, "event", event)
	fields = append(fields, attrs...)
	logger.Info("business event", fields...)
}
