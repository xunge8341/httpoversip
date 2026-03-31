package buffer

import "sync"

// RingBuffer 是固定容量环形缓冲区。
// 该结构适合：
// - 最近 N 个包缓存
// - 重传窗口的只读快照
// - 探针保留最近样本
type RingBuffer struct {
	mu       sync.RWMutex
	capacity int
	head     int
	count    int
	data     []*ByteBlock
}

// NewRingBuffer 创建环形缓冲。
func NewRingBuffer(capacity int) *RingBuffer {
	if capacity <= 0 {
		capacity = 1024
	}
	return &RingBuffer{
		capacity: capacity,
		data:     make([]*ByteBlock, capacity),
	}
}

// Push 推入一个块。
// 若缓冲已满，则覆盖最旧元素。
func (r *RingBuffer) Push(block *ByteBlock) {
	r.mu.Lock()
	defer r.mu.Unlock()

	if old := r.data[r.head]; old != nil {
		old.Release()
	}
	if block != nil {
		block.Retain()
	}
	r.data[r.head] = block
	r.head = (r.head + 1) % r.capacity
	if r.count < r.capacity {
		r.count++
	}
}

// Snapshot 返回一个稳定快照。
func (r *RingBuffer) Snapshot() []*ByteBlock {
	r.mu.RLock()
	defer r.mu.RUnlock()

	out := make([]*ByteBlock, 0, r.count)
	start := (r.head - r.count + r.capacity) % r.capacity
	for i := 0; i < r.count; i++ {
		idx := (start + i) % r.capacity
		if r.data[idx] != nil {
			r.data[idx].Retain()
			out = append(out, r.data[idx])
		}
	}
	return out
}
