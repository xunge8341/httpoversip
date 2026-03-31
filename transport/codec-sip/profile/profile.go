package profile

import (
	"fmt"
	"strings"
	"sync"

	transportcodec "httpoversip/transport/codec"
)

type MessageView interface {
	StartLine() string
	Header(name string) string
	Headers() map[string][]string
	BodyBytes() []byte
	IsRequest() bool
	Method() string
	RequestURI() string
	StatusCode() int
	Reason() string
}

type Profile interface {
	Name() string
	Match(MessageView) bool
	DecodeMeta(MessageView, *transportcodec.Envelope) error
	Encode(*transportcodec.Envelope) error
}

type Registry struct {
	mu       sync.RWMutex
	profiles []Profile
	byName   map[string]Profile
}

func NewRegistry() *Registry {
	return &Registry{profiles: make([]Profile, 0, 4), byName: map[string]Profile{}}
}
func (r *Registry) Register(p Profile) error {
	if r == nil {
		return fmt.Errorf("nil sip profile registry")
	}
	if p == nil {
		return fmt.Errorf("nil sip profile")
	}
	name := canonical(p.Name())
	if name == "" {
		return fmt.Errorf("sip profile name is empty")
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if _, exists := r.byName[name]; exists {
		return fmt.Errorf("sip profile %q already registered", name)
	}
	r.byName[name] = p
	r.profiles = append(r.profiles, p)
	return nil
}
func (r *Registry) Lookup(name string) (Profile, bool) {
	if r == nil {
		return nil, false
	}
	r.mu.RLock()
	defer r.mu.RUnlock()
	p, ok := r.byName[canonical(name)]
	return p, ok
}
func (r *Registry) Match(v MessageView) []Profile {
	if r == nil || v == nil {
		return nil
	}
	r.mu.RLock()
	defer r.mu.RUnlock()
	matched := make([]Profile, 0, len(r.profiles))
	for _, p := range r.profiles {
		if p != nil && p.Match(v) {
			matched = append(matched, p)
		}
	}
	return matched
}
func canonical(v string) string { return strings.TrimSpace(strings.ToLower(v)) }
