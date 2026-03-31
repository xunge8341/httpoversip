package filetransfer

import (
	"fmt"
	"sync"
)

type MemoryRTPPortPool struct {
	mu   sync.Mutex
	free []int
	used map[int]struct{}
}

func NewMemoryRTPPortPool(start, end int) (*MemoryRTPPortPool, error) {
	if start <= 0 || end < start {
		return nil, fmt.Errorf("invalid port range %d-%d", start, end)
	}
	free := make([]int, 0, end-start+1)
	for port := start; port <= end; port++ {
		free = append(free, port)
	}
	return &MemoryRTPPortPool{free: free, used: map[int]struct{}{}}, nil
}

func (p *MemoryRTPPortPool) Acquire() (int, error) {
	if p == nil {
		return 0, fmt.Errorf("nil port pool")
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	if len(p.free) == 0 {
		return 0, fmt.Errorf("rtp port pool exhausted")
	}
	port := p.free[0]
	p.free = p.free[1:]
	p.used[port] = struct{}{}
	return port, nil
}

func (p *MemoryRTPPortPool) Release(port int) {
	if p == nil || port <= 0 {
		return
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	if _, ok := p.used[port]; !ok {
		return
	}
	delete(p.used, port)
	p.free = append(p.free, port)
}
