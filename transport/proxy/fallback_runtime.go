package proxy

import (
	"strings"
	"sync"
)

type requestFallbackRuntime struct {
	mu     sync.Mutex
	counts map[string]int
}

func newRequestFallbackRuntime() *requestFallbackRuntime {
	return &requestFallbackRuntime{counts: map[string]int{}}
}

func (r *requestFallbackRuntime) consume(requestID string) bool {
	if r == nil || strings.TrimSpace(requestID) == "" {
		return true
	}
	id := strings.TrimSpace(requestID)
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.counts[id] >= 1 {
		return false
	}
	r.counts[id]++
	return true
}

func (r *requestFallbackRuntime) release(requestID string) {
	if r == nil || strings.TrimSpace(requestID) == "" {
		return
	}
	r.mu.Lock()
	delete(r.counts, strings.TrimSpace(requestID))
	r.mu.Unlock()
}

func (s *Service) allowAutomaticFallback(prepared *PreparedRequest) bool {
	if s == nil || s.fallbacks == nil || prepared == nil {
		return true
	}
	return s.fallbacks.consume(strings.TrimSpace(prepared.RequestID))
}
