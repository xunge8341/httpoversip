package codecsip

import "sort"

type Header map[string][]string

func (h Header) Add(key, value string) {
	if h != nil {
		h[key] = append(h[key], value)
	}
}

func (h Header) Set(key, value string) {
	if h != nil {
		h[key] = []string{value}
	}
}

func (h Header) Get(key string) string {
	for k, values := range h {
		if equalFold(k, key) && len(values) > 0 {
			return values[0]
		}
	}
	return ""
}

func (h Header) Values(key string) []string {
	for k, values := range h {
		if equalFold(k, key) {
			out := make([]string, len(values))
			copy(out, values)
			return out
		}
	}
	return nil
}

func (h Header) Clone() Header {
	out := Header{}
	for k, values := range h {
		copied := make([]string, len(values))
		copy(copied, values)
		out[k] = copied
	}
	return out
}

func (h Header) Keys() []string {
	out := make([]string, 0, len(h))
	for k := range h {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}

type StartLine struct {
	Raw        string
	IsRequest  bool
	Method     string
	RequestURI string
	Version    string
	StatusCode int
	Reason     string
}

type Message struct {
	Line    StartLine
	Headers Header
	Body    []byte
	Raw     []byte
}

func (m *Message) Clone() *Message {
	if m == nil {
		return nil
	}
	out := *m
	out.Headers = m.Headers.Clone()
	out.Body = append([]byte{}, m.Body...)
	out.Raw = append([]byte{}, m.Raw...)
	return &out
}

func (m *Message) ContentLength() int {
	if m == nil {
		return 0
	}
	return len(m.Body)
}

func (m *Message) StartLineText() string {
	if m == nil {
		return ""
	}
	return m.Line.Raw
}
