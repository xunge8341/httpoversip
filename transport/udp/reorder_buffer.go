package udp

import (
	"sync"
	"time"
)

// slot 表示乱序窗口中的一个缓存槽。
type slot struct {
	value   any
	arrived time.Time
}

// ReorderBuffer 负责 UDP 乱序重组。
// 设计目标：
// 1. 有限窗口，防止攻击或异常链路导致无限缓存。
// 2. 支持“按序交付 + 超时跳洞”。
// 3. 不绑定具体协议，可被 RTP 或自定义可靠 UDP 共同复用。
type ReorderBuffer struct {
	mu sync.Mutex

	// window 是允许缓存的最大乱序跨度。
	window uint64

	// wait 是在缺口前等待的最大时间。
	wait time.Duration

	// next 是下一个期望交付序号。
	next uint64

	// init 表示 next 是否已初始化。
	init bool

	// items 保存乱序缓存。
	items map[uint64]slot
}

// NewReorderBuffer 创建乱序缓冲。
func NewReorderBuffer(window uint64, wait time.Duration) *ReorderBuffer {
	if window == 0 {
		window = 2048
	}
	if wait <= 0 {
		wait = 30 * time.Millisecond
	}
	return &ReorderBuffer{
		window: window,
		wait:   wait,
		items:  make(map[uint64]slot),
	}
}

// Push 放入一个乱序项。
// 若超出窗口太远，则直接丢弃。
func (r *ReorderBuffer) Push(seq uint64, value any) bool {
	if r == nil {
		return false
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.pushLocked(seq, value, time.Now())
}

// PopReady 返回当前可以按序交付的项。
// 若遇到缺口，但缺口等待超时，则跳过缺口继续向前推进。
func (r *ReorderBuffer) PopReady(now time.Time) []any {
	if r == nil {
		return nil
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.popReadyLocked(now)
}

func (r *ReorderBuffer) Accept(seq uint64, value any, now time.Time) []any {
	if r == nil {
		return nil
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if !r.pushLocked(seq, value, now) {
		return nil
	}
	return r.popReadyLocked(now)
}

func (r *ReorderBuffer) pushLocked(seq uint64, value any, now time.Time) bool {
	if !r.init {
		r.init = true
		r.next = seq
	}
	if seq+1 < r.next {
		return false
	}
	if seq > r.next+r.window {
		return false
	}
	if _, exists := r.items[seq]; exists {
		return false
	}
	r.items[seq] = slot{value: value, arrived: now}
	return true
}

func (r *ReorderBuffer) popReadyLocked(now time.Time) []any {
	out := make([]any, 0, 16)
	if !r.init {
		return out
	}
	for {
		if item, ok := r.items[r.next]; ok {
			out = append(out, item.value)
			delete(r.items, r.next)
			r.next++
			continue
		}
		shouldSkip := false
		for seq, item := range r.items {
			if seq > r.next && now.Sub(item.arrived) >= r.wait {
				shouldSkip = true
				break
			}
		}
		if shouldSkip {
			r.next++
			continue
		}
		break
	}
	return out
}
