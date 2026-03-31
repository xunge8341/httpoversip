package channel

import (
	"sync"
	"testing"
	"time"
)

func TestARQWindowDoesNotRetransmitBeforeFirstSend(t *testing.T) {
	window := NewARQWindow(8, 10*time.Millisecond, 0)
	frame := &Frame{Sequence: 1, Reliable: true, Payload: []byte{0x01}}
	window.Remember(frame)
	if due := window.DueRetransmit(time.Now().Add(20*time.Millisecond), 1); len(due) != 0 {
		t.Fatalf("len(due) = %d, want 0 before MarkSent", len(due))
	}
	window.MarkSent(1, time.Now())
	if due := window.DueRetransmit(time.Now().Add(20*time.Millisecond), 1); len(due) != 1 {
		t.Fatalf("len(due) = %d, want 1 after MarkSent", len(due))
	}
}

func TestARQWindowConcurrentAccessDoesNotPanic(t *testing.T) {
	window := NewARQWindow(4096, 10*time.Millisecond, 0)
	now := time.Now()
	var wg sync.WaitGroup
	for worker := 0; worker < 8; worker++ {
		wg.Add(1)
		go func(id int) {
			defer wg.Done()
			for i := 0; i < 256; i++ {
				seq := uint64(id*1000 + i + 1)
				frame := &Frame{Sequence: seq, Reliable: true, Payload: []byte{0x01, 0x02, 0x03}}
				if !window.Remember(frame) {
					continue
				}
				window.MarkSent(seq, now)
				_ = window.DueRetransmit(now.Add(20*time.Millisecond), 4)
				window.Ack(seq)
			}
		}(worker)
	}
	wg.Wait()
}
