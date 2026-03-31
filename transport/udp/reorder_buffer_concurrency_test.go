package udp

import (
	"sync"
	"testing"
	"time"
)

func TestReorderBufferConcurrentAcceptAndPopReadyDoesNotPanic(t *testing.T) {
	r := NewReorderBuffer(2048, time.Millisecond)
	var wg sync.WaitGroup
	for worker := 0; worker < 8; worker++ {
		wg.Add(1)
		go func(worker int) {
			defer wg.Done()
			base := uint64(worker * 1000)
			for i := 0; i < 500; i++ {
				seq := base + uint64(i)
				r.Accept(seq, seq, time.Now())
				_ = r.PopReady(time.Now())
			}
		}(worker)
	}
	wg.Wait()
}
