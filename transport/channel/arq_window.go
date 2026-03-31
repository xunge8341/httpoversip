package channel

import (
	"sync"
	"time"
)

type ARQEntry struct {
	Frame   *Frame
	SentAt  time.Time
	Retries int
	Acked   bool
	RTO     time.Duration
}

type ARQWindow struct {
	mu               sync.Mutex
	size             int
	baseTimeout      time.Duration
	minTimeout       time.Duration
	maxTimeout       time.Duration
	maxInflightBytes int
	maxRetries       int
	items            map[uint64]*ARQEntry
	inflightBytes    int
	srtt             time.Duration
	rttvar           time.Duration
	breakerUntil     time.Time
}

func NewARQWindow(size int, timeout time.Duration, maxInflightBytes int) *ARQWindow {
	if size <= 0 {
		size = 1024
	}
	if timeout <= 0 {
		timeout = 80 * time.Millisecond
	}
	minTimeout := timeout / 4
	if minTimeout < 10*time.Millisecond {
		minTimeout = 10 * time.Millisecond
	}
	maxTimeout := timeout * 16
	if maxTimeout < time.Second {
		maxTimeout = time.Second
	}
	return &ARQWindow{size: size, baseTimeout: timeout, minTimeout: minTimeout, maxTimeout: maxTimeout, maxInflightBytes: maxInflightBytes, maxRetries: 6, items: make(map[uint64]*ARQEntry)}
}

func (w *ARQWindow) Remember(frame *Frame) bool {
	if w == nil || frame == nil {
		return false
	}
	w.mu.Lock()
	defer w.mu.Unlock()
	if len(w.items) >= w.size {
		return false
	}
	cost := frameCost(frame)
	if w.maxInflightBytes > 0 && w.inflightBytes+cost > w.maxInflightBytes {
		return false
	}
	if existing, ok := w.items[frame.Sequence]; ok && existing != nil {
		w.inflightBytes -= frameCost(existing.Frame)
		if w.inflightBytes < 0 {
			w.inflightBytes = 0
		}
	}
	w.items[frame.Sequence] = &ARQEntry{Frame: cloneFrame(frame), RTO: w.currentTimeoutLocked()}
	w.inflightBytes += cost
	return true
}

func (w *ARQWindow) MarkSent(seq uint64, now time.Time) {
	if w == nil || seq == 0 {
		return
	}
	w.mu.Lock()
	defer w.mu.Unlock()
	item, ok := w.items[seq]
	if !ok || item == nil || item.Acked {
		return
	}
	item.SentAt = now
	if item.RTO <= 0 {
		item.RTO = w.currentTimeoutLocked()
	}
}

func (w *ARQWindow) Ack(seq uint64) { w.AckMany([]uint64{seq}) }

func (w *ARQWindow) AckMany(seqs []uint64) {
	if w == nil || len(seqs) == 0 {
		return
	}
	now := time.Now()
	w.mu.Lock()
	defer w.mu.Unlock()
	for _, seq := range seqs {
		if seq == 0 {
			continue
		}
		if item, ok := w.items[seq]; ok {
			if item != nil && !item.SentAt.IsZero() {
				w.observeRTTLocked(now.Sub(item.SentAt))
			}
			if item != nil {
				item.Acked = true
				w.inflightBytes -= frameCost(item.Frame)
				if w.inflightBytes < 0 {
					w.inflightBytes = 0
				}
			}
			delete(w.items, seq)
		}
	}
}

func (w *ARQWindow) DueRetransmit(now time.Time, limit int) []*Frame {
	if w == nil {
		return nil
	}
	if limit <= 0 {
		limit = 1
	}
	w.mu.Lock()
	defer w.mu.Unlock()
	if !w.breakerUntil.IsZero() && now.Before(w.breakerUntil) {
		return nil
	}
	out := make([]*Frame, 0, limit)
	dropped := 0
	for seq, item := range w.items {
		if item == nil || item.Acked || item.SentAt.IsZero() {
			continue
		}
		timeout := item.RTO
		if timeout <= 0 {
			timeout = w.currentTimeoutLocked()
		}
		if now.Sub(item.SentAt) < timeout {
			continue
		}
		if item.Retries >= w.maxRetries {
			w.inflightBytes -= frameCost(item.Frame)
			if w.inflightBytes < 0 {
				w.inflightBytes = 0
			}
			delete(w.items, seq)
			dropped++
			continue
		}
		item.Retries++
		item.SentAt = now
		item.RTO = clampDuration(timeout*2, w.minTimeout, w.maxTimeout)
		out = append(out, cloneFrame(item.Frame))
		if len(out) >= limit {
			break
		}
	}
	if len(out) >= limit && len(w.items) > limit {
		w.breakerUntil = now.Add(clampDuration(w.currentTimeoutLocked()/2, 10*time.Millisecond, 250*time.Millisecond))
	} else if dropped == 0 {
		w.breakerUntil = time.Time{}
	}
	return out
}

func (w *ARQWindow) EffectiveTimeout() time.Duration {
	if w == nil {
		return 0
	}
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.currentTimeoutLocked()
}

func (w *ARQWindow) observeRTTLocked(sample time.Duration) {
	if sample <= 0 {
		return
	}
	if w.srtt <= 0 {
		w.srtt = sample
		w.rttvar = sample / 2
		return
	}
	delta := w.srtt - sample
	if delta < 0 {
		delta = -delta
	}
	w.rttvar = (3*w.rttvar + delta) / 4
	w.srtt = (7*w.srtt + sample) / 8
}

func (w *ARQWindow) currentTimeoutLocked() time.Duration {
	if w.srtt <= 0 {
		return clampDuration(w.baseTimeout, w.minTimeout, w.maxTimeout)
	}
	return clampDuration(w.srtt+4*w.rttvar, w.minTimeout, w.maxTimeout)
}

func frameCost(frame *Frame) int {
	if frame == nil {
		return 0
	}
	return frameBytes(frame)
}

func clampDuration(value, minValue, maxValue time.Duration) time.Duration {
	if value <= 0 {
		value = minValue
	}
	if minValue > 0 && value < minValue {
		return minValue
	}
	if maxValue > 0 && value > maxValue {
		return maxValue
	}
	return value
}
