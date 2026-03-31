package timer

import (
	"sync"
	"time"
)

// Task 表示时间轮中的一个任务。
type Task struct {
	// ExpireAt 是触发时间。
	ExpireAt time.Time

	// Callback 是到期时执行的回调。
	Callback func()
}

// Wheel 是一个轻量级时间轮。
// 本实现偏工程骨架，强调接口与职责；后续可进一步优化成 lock-free 或分层时间轮。
type Wheel struct {
	mu      sync.Mutex
	tick    time.Duration
	slots   [][]Task
	cursor  int
	started bool
	stopCh  chan struct{}
}

// NewWheel 创建时间轮。
func NewWheel(slotNum int, tick time.Duration) *Wheel {
	if slotNum <= 0 {
		slotNum = 256
	}
	if tick <= 0 {
		tick = time.Millisecond
	}
	return &Wheel{
		tick:   tick,
		slots:  make([][]Task, slotNum),
		stopCh: make(chan struct{}),
	}
}

// Add 增加定时任务。
func (w *Wheel) Add(task Task) {
	w.mu.Lock()
	defer w.mu.Unlock()

	delay := time.Until(task.ExpireAt)
	if delay < 0 {
		delay = 0
	}
	steps := int(delay / w.tick)
	idx := (w.cursor + steps) % len(w.slots)
	w.slots[idx] = append(w.slots[idx], task)
}

// Start 启动时间轮。
func (w *Wheel) Start() {
	w.mu.Lock()
	if w.started {
		w.mu.Unlock()
		return
	}
	w.started = true
	w.mu.Unlock()

	go func() {
		ticker := time.NewTicker(w.tick)
		defer ticker.Stop()

		for {
			select {
			case <-ticker.C:
				w.advance()
			case <-w.stopCh:
				return
			}
		}
	}()
}

// Stop 停止时间轮。
func (w *Wheel) Stop() {
	close(w.stopCh)
}

func (w *Wheel) advance() {
	w.mu.Lock()
	w.cursor = (w.cursor + 1) % len(w.slots)
	tasks := w.slots[w.cursor]
	w.slots[w.cursor] = nil
	w.mu.Unlock()

	now := time.Now()
	for _, task := range tasks {
		if !task.ExpireAt.After(now) && task.Callback != nil {
			task.Callback()
		} else if task.ExpireAt.After(now) {
			w.Add(task)
		}
	}
}
