package proxy

import (
	"context"
	"testing"
	"time"
)

func TestTransferProgressWatchdogExpiresWithoutProgress(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	expired := make(chan struct{}, 1)
	w := newTransferProgressWatchdog(60*time.Millisecond, func() { expired <- struct{}{} })
	w.Start(ctx)
	defer w.Stop()
	select {
	case <-expired:
	case <-time.After(250 * time.Millisecond):
		t.Fatal("expected watchdog expiration")
	}
}
