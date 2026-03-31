package transport

import (
	"crypto/rand"
	"encoding/hex"
	"strings"
	"time"
)

type Protocol string
type Direction string
type CodecName string
type ProfileName string

const (
	ProtocolHTTP Protocol = "http"
	ProtocolSIP  Protocol = "sip"
	ProtocolRTP  Protocol = "rtp"

	DirectionIngress Direction = "ingress"
	DirectionEgress  Direction = "egress"

	CodecHTTP    CodecName = "codec-http"
	CodecSIP     CodecName = "codec-sip"
	CodecRTP     CodecName = "codec-rtp"
	CodecUnknown CodecName = "codec-unknown"

	ProfileNone    ProfileName = ""
	ProfileGB28181 ProfileName = "gb28181"
)

type MetricsSink interface {
	ObserveMessage(protocol string, size int, latency time.Duration)
	CountDrop(reason string)
	SetQueueDepth(depth int)
}

type Packet struct {
	ID           string
	TraceID      string
	SessionID    string
	ResourceCode string
	MappingID    string

	ChannelID string
	PeerAddr  string
	LocalAddr string
	Transport string

	Protocol    Protocol
	Codec       CodecName
	Profile     ProfileName
	Direction   Direction
	ContentType string

	Sequence  uint64
	ArrivalAt time.Time
	Deadline  time.Time

	Headers  map[string][]string
	Payload  []byte
	RawFrame []byte
	Attrs    map[string]any
}

type Message = Packet

type Context struct {
	BeginAt time.Time
	Aborted bool
	Reason  string
	Meta    map[string]any
}

func (c *Context) Abort(reason string) {
	c.Aborted = true
	c.Reason = reason
}

func (c *Context) EnsureInitialized() {
	if c == nil {
		return
	}
	if c.BeginAt.IsZero() {
		c.BeginAt = time.Now()
	}
	if c.Meta == nil {
		c.Meta = map[string]any{}
	}
}

type Filter interface {
	Name() string
	Apply(ctx *Context, packet *Packet) error
}

type Handler interface {
	Name() string
	Handle(ctx *Context, packet *Packet) error
}

func NewPacket(protocol Protocol, direction Direction, payload []byte) *Packet {
	p := &Packet{Protocol: protocol, Direction: direction, Payload: append([]byte{}, payload...)}
	p.EnsureInitialized()
	return p
}

func (p *Packet) EnsureInitialized() {
	if p == nil {
		return
	}
	if p.ID == "" {
		p.ID = newID()
	}
	if p.TraceID == "" {
		p.TraceID = p.ID
	}
	if p.ArrivalAt.IsZero() {
		p.ArrivalAt = time.Now()
	}
	if p.Headers == nil {
		p.Headers = map[string][]string{}
	}
	if p.Attrs == nil {
		p.Attrs = map[string]any{}
	}
	if p.Codec == "" {
		p.Codec = DefaultCodecForProtocol(p.Protocol)
	}
}

func (p *Packet) Clone() *Packet {
	if p == nil {
		return nil
	}
	out := *p
	out.Payload = append([]byte{}, p.Payload...)
	out.RawFrame = append([]byte{}, p.RawFrame...)
	out.Headers = cloneHeaders(p.Headers)
	out.Attrs = CloneAttrs(p.Attrs)
	return &out
}

func (p *Packet) Header(key string) string {
	if p == nil || len(p.Headers) == 0 {
		return ""
	}
	for k, values := range p.Headers {
		if strings.EqualFold(strings.TrimSpace(k), strings.TrimSpace(key)) && len(values) > 0 {
			return values[0]
		}
	}
	return ""
}

func (p *Packet) SetHeader(key, value string) {
	if p == nil {
		return
	}
	p.EnsureInitialized()
	p.Headers[key] = []string{value}
}

func DefaultCodecForProtocol(protocol Protocol) CodecName {
	switch protocol {
	case ProtocolHTTP:
		return CodecHTTP
	case ProtocolSIP:
		return CodecSIP
	case ProtocolRTP:
		return CodecRTP
	default:
		return CodecUnknown
	}
}

func ProtocolFromCodecName(name CodecName) Protocol {
	switch strings.TrimSpace(strings.ToLower(string(name))) {
	case string(CodecHTTP):
		return ProtocolHTTP
	case string(CodecSIP):
		return ProtocolSIP
	case string(CodecRTP):
		return ProtocolRTP
	default:
		return ""
	}
}

func CanonicalCodecName(name string) CodecName {
	switch strings.TrimSpace(strings.ToLower(name)) {
	case "http", "codec-http":
		return CodecHTTP
	case "sip", "codec-sip":
		return CodecSIP
	case "rtp", "codec-rtp":
		return CodecRTP
	default:
		if strings.TrimSpace(name) == "" {
			return CodecUnknown
		}
		return CodecName(strings.TrimSpace(strings.ToLower(name)))
	}
}

func CanonicalProfileName(name string) ProfileName {
	switch strings.TrimSpace(strings.ToLower(name)) {
	case "", "none":
		return ProfileNone
	case string(ProfileGB28181), "gb-28181":
		return ProfileGB28181
	default:
		return ProfileName(strings.TrimSpace(strings.ToLower(name)))
	}
}

func newID() string {
	var buf [12]byte
	if _, err := rand.Read(buf[:]); err != nil {
		return hex.EncodeToString([]byte(time.Now().Format("20060102150405.000000000")))
	}
	return hex.EncodeToString(buf[:])
}
