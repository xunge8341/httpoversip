package proxy

import (
	"context"
	"testing"
)

func TestTransferLifecycleStrictTransitions(t *testing.T) {
	rt := newTransferRuntime()
	id := rt.begin(TransferSession{ID: "rtp-1"}, func() {})
	if err := rt.markOpenSent(id); err != nil {
		t.Fatal(err)
	}
	if err := rt.markOpenAcked(id); err != nil {
		t.Fatal(err)
	}
	if err := rt.markFirstDataPending(id); err != nil {
		t.Fatal(err)
	}
	if err := rt.transitionLifecycle(id, TransferLifecycleFirstDataReady); err != nil {
		t.Fatal(err)
	}
	if err := rt.transitionLifecycle(id, TransferLifecycleStreaming); err != nil {
		t.Fatal(err)
	}
	if err := rt.transitionLifecycle(id, TransferLifecycleEOFPending); err != nil {
		t.Fatal(err)
	}
	if err := rt.transitionLifecycle(id, TransferLifecycleBodyCopyFinished); err != nil {
		t.Fatal(err)
	}
	if err := rt.transitionLifecycle(id, TransferLifecycleCloseSent); err != nil {
		t.Fatal(err)
	}
	if err := rt.transitionLifecycle(id, TransferLifecycleCloseAcked); err != nil {
		t.Fatal(err)
	}
}

func TestTransferLifecycleRejectsInvalidTransition(t *testing.T) {
	rt := newTransferRuntime()
	id := rt.begin(TransferSession{ID: "rtp-2"}, func() {})
	if err := rt.transitionLifecycle(id, TransferLifecycleCloseAcked); err == nil {
		t.Fatal("expected invalid lifecycle transition error")
	}
	rt.markFailed(id, "open_timeout", context.DeadlineExceeded)
}
