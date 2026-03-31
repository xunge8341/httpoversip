package proxy

import (
	"context"
	"io"
	"sync"
	"sync/atomic"
	"time"
)

type progressPipeWriter struct {
	dst        *io.PipeWriter
	onProgress func(int)
}

func (w *progressPipeWriter) Write(p []byte) (int, error) {
	if w == nil || w.dst == nil {
		return 0, io.ErrClosedPipe
	}
	n, err := w.dst.Write(p)
	if n > 0 && w.onProgress != nil {
		w.onProgress(n)
	}
	return n, err
}

type transferProgressWatchdog struct {
	timeout    time.Duration
	lastUnixNs atomic.Int64
	onExpire   func()
	once       sync.Once
	stopCh     chan struct{}
}

func newTransferProgressWatchdog(timeout time.Duration, onExpire func()) *transferProgressWatchdog {
	w := &transferProgressWatchdog{timeout: timeout, onExpire: onExpire, stopCh: make(chan struct{})}
	w.MarkProgress()
	return w
}

func (w *transferProgressWatchdog) MarkProgress() {
	if w == nil {
		return
	}
	w.lastUnixNs.Store(time.Now().UTC().UnixNano())
}

func (w *transferProgressWatchdog) Start(ctx context.Context) {
	if w == nil || w.timeout <= 0 {
		return
	}
	interval := w.timeout / 4
	if interval <= 0 {
		interval = 50 * time.Millisecond
	}
	go func() {
		ticker := time.NewTicker(interval)
		defer ticker.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-w.stopCh:
				return
			case <-ticker.C:
				last := w.lastUnixNs.Load()
				if last <= 0 {
					continue
				}
				if time.Since(time.Unix(0, last)) < w.timeout {
					continue
				}
				w.once.Do(func() {
					if w.onExpire != nil {
						w.onExpire()
					}
				})
				return
			}
		}
	}()
}

func (w *transferProgressWatchdog) Stop() {
	if w == nil || w.stopCh == nil {
		return
	}
	select {
	case <-w.stopCh:
	default:
		close(w.stopCh)
	}
}
