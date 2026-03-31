package proxy

import (
	"context"
	"io"
	"strings"
	"sync"
	"time"

	"httpoversip/transport/budget"
)

const defaultTransferCopyBufferBytes = 64 * 1024

var transferCopyBufferPool = sync.Pool{New: func() any { return make([]byte, defaultTransferCopyBufferBytes) }}

type abortableReadCloser struct {
	body  io.ReadCloser
	once  sync.Once
	onAbr func()
}

func newAbortableReadCloser(body io.ReadCloser, onAbort func()) io.ReadCloser {
	if body == nil {
		return nil
	}
	return &abortableReadCloser{body: body, onAbr: onAbort}
}

func (r *abortableReadCloser) Read(p []byte) (int, error) {
	if r == nil || r.body == nil {
		return 0, io.EOF
	}
	return r.body.Read(p)
}

func (r *abortableReadCloser) Close() error {
	if r == nil || r.body == nil {
		return nil
	}
	r.once.Do(func() {
		if r.onAbr != nil {
			r.onAbr()
		}
	})
	return r.body.Close()
}

func (s *Service) resolveTransferWindowBytes(prepared *PreparedRequest) int64 {
	window := int64(0)
	if s != nil && s.budgets != nil {
		window = s.budgets.TransferWindowBytes(classifyBudgetCategory(prepared))
	}
	minimum := normalizedRangeFetchChunkSize(s.options.RangeFetchChunkBytes)
	if window <= 0 {
		window = minimum
	}
	if window < minimum {
		window = minimum
	}
	return normalizedRangeFetchChunkSize(window)
}

func (s *Service) resolveDeviceWindowBytes(prepared *PreparedRequest) int64 {
	if s == nil || s.budgets == nil {
		return 0
	}
	return s.budgets.DeviceWindowBytes(classifyBudgetCategory(prepared))
}

func (s *Service) shapeTransfer(ctx context.Context, category budget.Category, bytes int64) error {
	if s == nil || s.budgets == nil {
		return nil
	}
	return s.budgets.ShapeTransfer(ctx, category, bytes)
}

func (s *Service) reserveTransferWindow(ctx context.Context, category budget.Category, deviceID, transferID string, bytes int64) (func(), error) {
	if s == nil || s.budgets == nil {
		return func() {}, nil
	}
	return s.budgets.ReserveTransferWindow(ctx, budget.WindowSpec{Category: category, DeviceID: strings.TrimSpace(deviceID), TransferID: strings.TrimSpace(transferID), Bytes: bytes})
}

func (s *Service) closeRemoteTransferSessionBestEffort(prepared *PreparedRequest, sessionID string) {
	_ = s.closeRemoteTransferSessionWithTimeout(prepared, sessionID, 2*time.Second)
}

func (s *Service) closeRemoteTransferSessionWithTimeout(prepared *PreparedRequest, sessionID string, timeout time.Duration) error {
	if s == nil || strings.TrimSpace(sessionID) == "" {
		return nil
	}
	if timeout <= 0 {
		timeout = 2 * time.Second
	}
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()
	return s.closeRemoteTransferSession(ctx, prepared, sessionID)
}

func bindPreparedContext(parent context.Context, prepared *PreparedRequest) (context.Context, context.CancelFunc) {
	if parent == nil {
		parent = context.Background()
	}
	if prepared == nil || prepared.RequestTimeout <= 0 {
		return context.WithCancel(parent)
	}
	return context.WithTimeout(parent, prepared.RequestTimeout)
}

func minPositiveInt64(values ...int64) int64 {
	result := int64(0)
	for _, value := range values {
		if value <= 0 {
			continue
		}
		if result <= 0 || value < result {
			result = value
		}
	}
	return result
}

func getTransferCopyBuffer(preferred int64) []byte {
	if preferred <= 0 || preferred > defaultTransferCopyBufferBytes {
		preferred = defaultTransferCopyBufferBytes
	}
	buf, _ := transferCopyBufferPool.Get().([]byte)
	if int64(cap(buf)) < preferred {
		return make([]byte, preferred)
	}
	return buf[:preferred]
}

func putTransferCopyBuffer(buf []byte) {
	if cap(buf) < defaultTransferCopyBufferBytes {
		return
	}
	transferCopyBufferPool.Put(buf[:defaultTransferCopyBufferBytes])
}

func adaptiveTransferChunkCap(prepared *PreparedRequest) int64 {
	if isPlaybackPreparedRequest(prepared) {
		return 96 * 1024
	}
	return 128 * 1024
}

func (s *Service) resolveRangeStreamChunkBytes(prepared *PreparedRequest, remaining int64) int64 {
	chunk := normalizedRangeFetchChunkSize(s.options.RangeFetchChunkBytes)
	if window := s.resolveTransferWindowBytes(prepared); window > chunk {
		capBytes := adaptiveTransferChunkCap(prepared)
		if capBytes > 0 && window > capBytes {
			window = capBytes
		}
		if window > chunk {
			chunk = window
		}
	}
	if remaining > 0 && remaining < chunk {
		chunk = remaining
	}
	return normalizedRangeFetchChunkSize(chunk)
}
