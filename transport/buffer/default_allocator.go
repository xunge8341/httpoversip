package buffer

type PoolAllocator struct{ pool *BucketPool }

func NewPoolAllocator(bucketSizes ...int) *PoolAllocator {
	if len(bucketSizes) == 0 {
		bucketSizes = []int{256, 512, 1024, 1500, 2048, 4096, 8192, 65536}
	}
	return &PoolAllocator{pool: NewBucketPool(bucketSizes...)}
}

func (a *PoolAllocator) Allocate(capacity int) ByteBuf {
	if a == nil || a.pool == nil {
		return NewHeapAllocator().Allocate(capacity)
	}
	return NewByteBufFromBlock(a.pool.Acquire(capacity))
}

type HeapAllocator struct{}

func NewHeapAllocator() *HeapAllocator { return &HeapAllocator{} }
func (a *HeapAllocator) Allocate(capacity int) ByteBuf {
	if capacity < 0 {
		capacity = 0
	}
	block := &ByteBlock{buf: make([]byte, capacity), used: 0}
	block.refs.Store(1)
	return NewByteBufFromBlock(block)
}
