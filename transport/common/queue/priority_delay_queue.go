package queue

import (
	"container/heap"
	"sync"
	"time"
)

// Item 表示进入 QoS 队列的一个元素。
type Item struct {
	// Value 是业务载荷。
	Value any

	// Priority 越小表示优先级越高。
	Priority int

	// ReadyAt 表示该元素最早可出队时间。
	ReadyAt time.Time

	// Sequence 用于在同优先级同时间时提供稳定顺序。
	Sequence uint64

	index int
}

type itemHeap []*Item

func (h itemHeap) Len() int { return len(h) }
func (h itemHeap) Less(i, j int) bool {
	if h[i].ReadyAt.Before(h[j].ReadyAt) {
		return true
	}
	if h[j].ReadyAt.Before(h[i].ReadyAt) {
		return false
	}
	if h[i].Priority != h[j].Priority {
		return h[i].Priority < h[j].Priority
	}
	return h[i].Sequence < h[j].Sequence
}
func (h itemHeap) Swap(i, j int) {
	h[i], h[j] = h[j], h[i]
	h[i].index = i
	h[j].index = j
}
func (h *itemHeap) Push(x any) {
	item := x.(*Item)
	item.index = len(*h)
	*h = append(*h, item)
}
func (h *itemHeap) Pop() any {
	old := *h
	n := len(old)
	item := old[n-1]
	item.index = -1
	*h = old[:n-1]
	return item
}

// PriorityDelayQueue 是线程安全的优先级 + 延迟队列。
// 它适用于：
// - 大帧平滑发送
// - 重传包插队
// - 控制消息高优先级抢占
type PriorityDelayQueue struct {
	mu   sync.Mutex
	seq  uint64
	data itemHeap
}

// NewPriorityDelayQueue 创建队列。
func NewPriorityDelayQueue() *PriorityDelayQueue {
	q := &PriorityDelayQueue{data: make(itemHeap, 0, 128)}
	heap.Init(&q.data)
	return q
}

// Push 插入元素。
func (q *PriorityDelayQueue) Push(value any, priority int, readyAt time.Time) {
	q.mu.Lock()
	defer q.mu.Unlock()
	q.seq++
	heap.Push(&q.data, &Item{
		Value:    value,
		Priority: priority,
		ReadyAt:  readyAt,
		Sequence: q.seq,
	})
}

// PopReady 弹出所有已经到期的元素。
func (q *PriorityDelayQueue) PopReady(now time.Time, limit int) []*Item {
	q.mu.Lock()
	defer q.mu.Unlock()

	if limit <= 0 {
		limit = 1
	}

	out := make([]*Item, 0, limit)
	for len(out) < limit && q.data.Len() > 0 {
		item := q.data[0]
		if item.ReadyAt.After(now) {
			break
		}
		out = append(out, heap.Pop(&q.data).(*Item))
	}
	return out
}

// Len 返回队列长度。
func (q *PriorityDelayQueue) Len() int {
	q.mu.Lock()
	defer q.mu.Unlock()
	return q.data.Len()
}
