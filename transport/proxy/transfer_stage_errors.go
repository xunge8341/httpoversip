package proxy

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"
)

var (
	ErrTransferOpenTimeout     = errors.New("open_timeout")
	ErrTransferBodyCopyTimeout = errors.New("body_copy_timeout")
)

func wrapOpenStageError(err error) error {
	if err == nil {
		return nil
	}
	if errors.Is(err, context.DeadlineExceeded) {
		return fmt.Errorf("%w: %v", ErrTransferOpenTimeout, err)
	}
	return err
}

func classifyTransferFailedStage(err error, fallback string) string {
	if err == nil {
		return fallback
	}
	msg := strings.ToLower(strings.TrimSpace(err.Error()))
	switch {
	case strings.Contains(msg, "open_timeout"):
		return "open_timeout"
	case strings.Contains(msg, "first_data_timeout"):
		return "first_data_timeout"
	case strings.Contains(msg, "idle_timeout"):
		return "inter_packet_idle_timeout"
	case strings.Contains(msg, "body_copy_timeout"):
		return "body_copy_timeout"
	case strings.Contains(msg, "packet_decode_failed"):
		return "rtp_packet_decode_failed"
	case strings.Contains(msg, "close_ack_failed"):
		return "close_ack_failed"
	default:
		return fallback
	}
}

func resolveRTPOpenTimeout(prepared *PreparedRequest) time.Duration {
	if prepared == nil {
		return 8 * time.Second
	}
	base := minPositiveDuration(prepared.PendingWindow, prepared.RequestTimeout)
	if base <= 0 || base > 8*time.Second {
		return 8 * time.Second
	}
	return base
}

func resolveRTPBodyCopyTimeout(prepared *PreparedRequest, idle time.Duration) time.Duration {
	base := 30 * time.Second
	if idle > 0 && idle*2 > base {
		base = idle * 2
	}
	if prepared == nil {
		return base
	}
	cap := minPositiveDuration(prepared.PendingWindow, prepared.RequestTimeout)
	if cap > 0 && cap < base {
		return cap
	}
	return base
}
