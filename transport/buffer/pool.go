package buffer

import "sync"

// BucketPool 是一个分桶内存池。
// 工业场景中，网络包大小高度分布不均：
// - SIP 控制消息通常较小
// - RTP 负载中等
// - 某些聚合帧可能较大
// 因此使用单一固定大小池会造成大量浪费。
// 分桶设计可以在吞吐与内存利用率之间取得更好的折中。
type BucketPool struct {
	buckets []*bucket
}

type bucket struct {
	size int
	pool sync.Pool
}

// NewBucketPool 创建分桶池。
// bucketSizes 建议按 2 的幂递增，例如：
// [256, 512, 1024, 2048, 4096, 8192, 65536]
func NewBucketPool(bucketSizes ...int) *BucketPool {
	bp := &BucketPool{
		buckets: make([]*bucket, 0, len(bucketSizes)),
	}
	for _, size := range bucketSizes {
		if size <= 0 {
			continue
		}
		b := &bucket{size: size}
		sz := size
		b.pool.New = func() any {
			return &ByteBlock{
				buf:   make([]byte, sz),
				owner: bp,
			}
		}
		bp.buckets = append(bp.buckets, b)
	}
	return bp
}

// Acquire 按最接近且不小于 need 的桶申请块。
func (bp *BucketPool) Acquire(need int) *ByteBlock {
	for i := range bp.buckets {
		if bp.buckets[i].size >= need {
			block := bp.buckets[i].pool.Get().(*ByteBlock)
			block.owner = bp
			block.used = need
			block.refs.Store(1)
			return block
		}
	}
	// 超大块回退到直分配，但仍复用 ByteBlock 抽象。
	block := &ByteBlock{
		buf:   make([]byte, need),
		used:  need,
		owner: nil,
	}
	block.refs.Store(1)
	return block
}

func (bp *BucketPool) putBlock(block *ByteBlock) {
	size := cap(block.buf)
	for i := range bp.buckets {
		if bp.buckets[i].size == size {
			bp.buckets[i].pool.Put(block)
			return
		}
	}
}
