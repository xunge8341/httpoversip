package channel

import (
	"testing"
	"time"
)

func TestIngressControllerBlocksOnOutOfOrderThenDrainsInOrder(t *testing.T) {
	opts := DefaultOptions()
	opts.ReorderWait = 10 * time.Millisecond
	opts.ReorderWindowSize = 16
	ingress := NewIngressController(opts)

	got := ingress.Push(&Frame{Sequence: 1, Payload: []byte("one")})
	if len(got) != 1 || got[0].Sequence != 1 {
		t.Fatalf("expected first frame to establish base sequence, got %#v", got)
	}
	if got := ingress.Push(&Frame{Sequence: 3, Payload: []byte("three")}); len(got) != 0 {
		t.Fatalf("expected missing predecessor to block delivery, got %d", len(got))
	}
	if got := ingress.Push(&Frame{Sequence: 3, Payload: []byte("three-dup")}); len(got) != 0 {
		t.Fatalf("expected duplicate out-of-order frame to stay suppressed, got %d", len(got))
	}
	got = ingress.Push(&Frame{Sequence: 2, Payload: []byte("two")})
	if len(got) != 2 {
		t.Fatalf("expected in-order drain of two buffered frames, got %d", len(got))
	}
	if got[0].Sequence != 2 || got[1].Sequence != 3 {
		t.Fatalf("unexpected delivery order: [%d,%d]", got[0].Sequence, got[1].Sequence)
	}

	if got := ingress.Push(&Frame{Sequence: 3, Payload: []byte("late-dup")}); len(got) != 0 {
		t.Fatalf("expected late duplicate to be ignored, got %d", len(got))
	}
}

func TestIngressControllerSkipsDroppedGapAfterWaitAndContinues(t *testing.T) {
	opts := DefaultOptions()
	opts.ReorderWait = 8 * time.Millisecond
	opts.ReorderWindowSize = 16
	ingress := NewIngressController(opts)

	got := ingress.Push(&Frame{Sequence: 10, Payload: []byte("ten")})
	if len(got) != 1 || got[0].Sequence != 10 {
		t.Fatalf("expected first frame to establish base sequence, got %#v", got)
	}
	if got := ingress.Push(&Frame{Sequence: 12, Payload: []byte("twelve")}); len(got) != 0 {
		t.Fatalf("expected gap at 11 to block delivery, got %d", len(got))
	}
	time.Sleep(12 * time.Millisecond)
	got = ingress.Push(&Frame{Sequence: 13, Payload: []byte("thirteen")})
	if len(got) != 2 {
		t.Fatalf("expected gap skip to release buffered frames, got %d", len(got))
	}
	if got[0].Sequence != 12 || got[1].Sequence != 13 {
		t.Fatalf("unexpected gap recovery order: [%d,%d]", got[0].Sequence, got[1].Sequence)
	}
}

func TestARQWindowLossInjectionRetransmitsAndEventuallyDrops(t *testing.T) {
	window := NewARQWindow(8, 5*time.Millisecond, 0)
	window.maxRetries = 2
	frame := &Frame{Sequence: 7, Reliable: true, Payload: []byte("lossy")}
	if !window.Remember(frame) {
		t.Fatal("expected frame to be remembered")
	}

	start := time.Now()
	window.MarkSent(7, start)

	due := window.DueRetransmit(start.Add(20*time.Millisecond), 1)
	if len(due) != 1 || due[0].Sequence != 7 {
		t.Fatalf("expected first retransmit for seq=7, got %#v", due)
	}
	due = window.DueRetransmit(start.Add(50*time.Millisecond), 1)
	if len(due) != 1 || due[0].Sequence != 7 {
		t.Fatalf("expected second retransmit for seq=7, got %#v", due)
	}
	due = window.DueRetransmit(start.Add(200*time.Millisecond), 1)
	if len(due) != 0 {
		t.Fatalf("expected frame to be dropped after retry budget, got %#v", due)
	}
	if _, ok := window.items[7]; ok {
		t.Fatal("expected dropped frame to be removed from inflight window")
	}
}
