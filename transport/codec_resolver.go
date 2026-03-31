package transport

import (
	"bytes"
	"fmt"
	"strings"

	transportcodec "httpoversip/transport/codec"
)

type CodecResolver struct {
	registry *transportcodec.Registry
}

func NewCodecResolver(registry *transportcodec.Registry) *CodecResolver {
	return &CodecResolver{registry: registry}
}

func (r *CodecResolver) Resolve(packet *Packet) (transportcodec.Codec, error) {
	if r == nil || r.registry == nil {
		return nil, fmt.Errorf("%w: codec registry unavailable", ErrUnsupportedCodec)
	}
	if packet == nil {
		return nil, fmt.Errorf("%w: nil packet", ErrUnsupportedCodec)
	}
	packet.EnsureInitialized()
	if codec, ok := r.lookupByExplicitCodec(packet.Codec); ok {
		return codec, nil
	}
	if codec, ok := r.lookupByContentType(packet.ContentType); ok {
		return codec, nil
	}
	if codec, ok := r.lookupByProtocol(packet.Protocol); ok {
		return codec, nil
	}
	if codec, ok := r.lookupByRawFrame(packet); ok {
		return codec, nil
	}
	return nil, fmt.Errorf("%w: codec=%q protocol=%q content_type=%q", ErrUnsupportedCodec, packet.Codec, packet.Protocol, packet.ContentType)
}

func (r *CodecResolver) lookupByExplicitCodec(name CodecName) (transportcodec.Codec, bool) {
	if name == "" || name == CodecUnknown {
		return nil, false
	}
	return r.registry.Lookup(string(name))
}

func (r *CodecResolver) lookupByContentType(contentType string) (transportcodec.Codec, bool) {
	if strings.TrimSpace(contentType) == "" {
		return nil, false
	}
	return r.registry.LookupByContentType(contentType)
}

func (r *CodecResolver) lookupByProtocol(protocol Protocol) (transportcodec.Codec, bool) {
	name := DefaultCodecForProtocol(protocol)
	if name == "" || name == CodecUnknown {
		return nil, false
	}
	return r.registry.Lookup(string(name))
}

func (r *CodecResolver) lookupByRawFrame(packet *Packet) (transportcodec.Codec, bool) {
	if packet == nil {
		return nil, false
	}
	raw := packet.RawFrame
	if len(raw) == 0 {
		raw = packet.Payload
	}
	if len(raw) == 0 {
		return nil, false
	}
	if looksLikeSIPMessage(raw) {
		packet.Protocol = ProtocolSIP
		packet.Codec = CodecSIP
		return r.registry.Lookup(string(CodecSIP))
	}
	return nil, false
}

func looksLikeSIPMessage(raw []byte) bool {
	line := strings.TrimSpace(firstLine(raw))
	if line == "" {
		return false
	}
	upper := strings.ToUpper(line)
	return strings.HasPrefix(upper, "REGISTER SIP:") ||
		strings.HasPrefix(upper, "MESSAGE SIP:") ||
		strings.HasPrefix(upper, "SUBSCRIBE SIP:") ||
		strings.HasPrefix(upper, "NOTIFY SIP:") ||
		strings.HasPrefix(upper, "ACK SIP:") ||
		strings.HasPrefix(upper, "INVITE SIP:") ||
		strings.HasPrefix(upper, "BYE SIP:") ||
		strings.HasPrefix(upper, "SIP/2.0")
}

func firstLine(raw []byte) string {
	line, _, _ := bytes.Cut(raw, []byte("\n"))
	return strings.TrimRight(string(line), "\r")
}
