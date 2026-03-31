package codec

import (
	"fmt"
	"sort"
	"strings"
	"sync"
)

type Envelope struct {
	Protocol    string
	Codec       string
	Profile     string
	ContentType string
	Header      map[string][]string
	Payload     []byte
	Meta        map[string]any
}

type Codec interface {
	Name() string
	Aliases() []string
	ContentTypes() []string
	Decode(raw []byte) (*Envelope, error)
	Encode(*Envelope) ([]byte, error)
}

type Registry struct {
	mu            sync.RWMutex
	byName        map[string]Codec
	byAlias       map[string]Codec
	byContentType map[string]Codec
}

func NewRegistry() *Registry {
	return &Registry{byName: map[string]Codec{}, byAlias: map[string]Codec{}, byContentType: map[string]Codec{}}
}
func (r *Registry) Register(c Codec) error {
	if r == nil {
		return fmt.Errorf("nil codec registry")
	}
	if c == nil {
		return fmt.Errorf("nil codec")
	}
	name := canonical(c.Name())
	if name == "" {
		return fmt.Errorf("codec name is empty")
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if _, exists := r.byName[name]; exists {
		return fmt.Errorf("codec %q already registered", name)
	}
	r.byName[name] = c
	for _, alias := range c.Aliases() {
		if key := canonical(alias); key != "" {
			r.byAlias[key] = c
		}
	}
	for _, ct := range c.ContentTypes() {
		if key := canonical(ct); key != "" {
			r.byContentType[key] = c
		}
	}
	return nil
}
func (r *Registry) Lookup(name string) (Codec, bool) {
	if r == nil {
		return nil, false
	}
	key := canonical(name)
	r.mu.RLock()
	defer r.mu.RUnlock()
	if c, ok := r.byName[key]; ok {
		return c, true
	}
	c, ok := r.byAlias[key]
	return c, ok
}
func (r *Registry) LookupByContentType(contentType string) (Codec, bool) {
	if r == nil {
		return nil, false
	}
	key := canonical(contentType)
	r.mu.RLock()
	defer r.mu.RUnlock()
	c, ok := r.byContentType[key]
	return c, ok
}
func (r *Registry) List() []string {
	if r == nil {
		return nil
	}
	r.mu.RLock()
	defer r.mu.RUnlock()
	out := make([]string, 0, len(r.byName))
	for name := range r.byName {
		out = append(out, name)
	}
	sort.Strings(out)
	return out
}
func canonical(s string) string {
	if idx := strings.IndexByte(s, ';'); idx >= 0 {
		s = s[:idx]
	}
	return strings.TrimSpace(strings.ToLower(s))
}
