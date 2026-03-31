package gb28181

import "log/slog"

func ensureLogger(logger *slog.Logger) *slog.Logger {
	if logger != nil {
		return logger
	}
	return slog.Default()
}

func (p PeerState) LocalTransportAddr() string {
	if trimmed := firstNonEmptyString(p.CallbackAddr); trimmed != "" {
		return trimmed
	}
	return firstNonEmptyString(p.RemoteAddr)
}
