package buffer

import (
	"sync/atomic"
)

// ByteBlock 表示一个可复用的字节块。
// 设计重点：
// 1. 由内存池分配，避免高并发场景频繁 GC。
// 2. 通过引用计数支持“零拷贝风格”切片共享。
// 3. 由调用方在生命周期结束后显式 Release。
type ByteBlock struct {
	// buf 是底层原始内存。
	buf []byte

	// used 表示当前有效数据长度。
	used int

	// refs 是引用计数。
	refs atomic.Int32

	// owner 指回所属池，用于归还。
	owner *BucketPool
}

// Bytes 返回有效数据。
func (b *ByteBlock) Bytes() []byte {
	return b.buf[:b.used]
}

// Cap 返回块总容量。
func (b *ByteBlock) Cap() int {
	return cap(b.buf)
}

// Reset 重置状态。
func (b *ByteBlock) Reset() {
	b.used = 0
}

// Resize 调整有效长度。
// 若 n 超出容量则返回 false。
func (b *ByteBlock) Resize(n int) bool {
	if n < 0 || n > cap(b.buf) {
		return false
	}
	b.used = n
	return true
}

// Retain 增加引用计数。
func (b *ByteBlock) Retain() {
	b.refs.Add(1)
}

// Release 释放一个引用。
// 当引用计数归零时，内存块自动归还到池中。
func (b *ByteBlock) Release() {
	if b == nil {
		return
	}
	if b.refs.Add(-1) == 0 && b.owner != nil {
		b.Reset()
		b.owner.putBlock(b)
	}
}

// Slice 创建一个不复制底层数据的只读视图。
func (b *ByteBlock) Slice(start, end int) []byte {
	if start < 0 {
		start = 0
	}
	if end > b.used {
		end = b.used
	}
	if start > end {
		start = end
	}
	return b.buf[start:end]
}
