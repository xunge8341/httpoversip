package hostbuilder

import (
	"io"
	"log/slog"
	"os"
)

// NewLogger 创建统一的 JSON slog logger。
func NewLogger(level slog.Level) *slog.Logger {
	return NewLoggerWithWriter(level, os.Stdout)
}

// NewLoggerWithWriter 创建写入指定 writer 的统一 JSON slog logger。
func NewLoggerWithWriter(level slog.Level, writer io.Writer) *slog.Logger {
	if writer == nil {
		writer = os.Stdout
	}
	handler := slog.NewJSONHandler(writer, &slog.HandlerOptions{Level: level})
	return slog.New(handler)
}
