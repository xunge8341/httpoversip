package transport

import (
	"strings"

	transportcodec "httpoversip/transport/codec"
)

type PacketEnvelopeMapper struct{}

func NewPacketEnvelopeMapper() *PacketEnvelopeMapper { return &PacketEnvelopeMapper{} }

func (m *PacketEnvelopeMapper) ToEnvelope(packet *Packet) *transportcodec.Envelope {
	packet.EnsureInitialized()
	env := &transportcodec.Envelope{Protocol: string(packet.Protocol), Codec: string(packet.Codec), Profile: string(packet.Profile), ContentType: packet.ContentType, Header: cloneHeaders(packet.Headers), Payload: append([]byte{}, packet.Payload...), Meta: CloneAttrs(packet.Attrs)}
	env.Meta[AttrTraceID] = packet.TraceID
	env.Meta[AttrSessionID] = packet.SessionID
	env.Meta[AttrResourceCode] = packet.ResourceCode
	env.Meta[AttrMappingID] = packet.MappingID
	env.Meta[AttrSequence] = packet.Sequence
	env.Meta[AttrDirection] = string(packet.Direction)
	env.Meta[AttrLocalAddr] = packet.LocalAddr
	env.Meta[AttrPeerAddr] = packet.PeerAddr
	env.Meta[AttrTransport] = packet.Transport
	if packet.Profile != ProfileNone {
		env.Meta[AttrProfile] = string(packet.Profile)
	}
	return env
}

func (m *PacketEnvelopeMapper) MergeEnvelope(packet *Packet, env *transportcodec.Envelope) {
	if packet == nil || env == nil {
		return
	}
	packet.EnsureInitialized()
	if packet.Protocol == "" {
		packet.Protocol = Protocol(strings.TrimSpace(strings.ToLower(env.Protocol)))
	}
	if packet.Codec == "" || packet.Codec == CodecUnknown {
		packet.Codec = CanonicalCodecName(env.Codec)
		if packet.Codec == CodecUnknown && packet.Protocol != "" {
			packet.Codec = DefaultCodecForProtocol(packet.Protocol)
		}
	}
	if packet.Profile == ProfileNone {
		packet.Profile = CanonicalProfileName(firstNonEmpty(env.Profile, AttrString(env.Meta, AttrProfile)))
	}
	if packet.ContentType == "" {
		packet.ContentType = env.ContentType
	}
	if len(env.Header) > 0 {
		packet.Headers = cloneHeaders(env.Header)
	}
	packet.Payload = append([]byte{}, env.Payload...)
	for k, v := range env.Meta {
		packet.Attrs[k] = v
	}
	if packet.TraceID == "" {
		packet.TraceID = AttrString(env.Meta, AttrTraceID)
	}
	if packet.SessionID == "" {
		packet.SessionID = AttrString(env.Meta, AttrSessionID)
	}
	if packet.ResourceCode == "" {
		packet.ResourceCode = AttrString(env.Meta, AttrResourceCode)
	}
	if packet.MappingID == "" {
		packet.MappingID = AttrString(env.Meta, AttrMappingID)
	}
	if packet.LocalAddr == "" {
		packet.LocalAddr = AttrString(env.Meta, AttrLocalAddr)
	}
	if packet.PeerAddr == "" {
		packet.PeerAddr = AttrString(env.Meta, AttrPeerAddr)
	}
	if packet.Transport == "" {
		packet.Transport = AttrString(env.Meta, AttrTransport)
	}
	if packet.ContentType == "" {
		packet.ContentType = firstHeader(packet.Headers, "Content-Type")
	}
}

func cloneHeaders(in map[string][]string) map[string][]string {
	out := make(map[string][]string, len(in))
	for k, values := range in {
		copied := make([]string, len(values))
		copy(copied, values)
		out[k] = copied
	}
	return out
}

func firstHeader(headers map[string][]string, key string) string {
	for name, values := range headers {
		if strings.EqualFold(name, key) && len(values) > 0 {
			return values[0]
		}
	}
	return ""
}

func firstNonEmpty(values ...string) string {
	for _, value := range values {
		if strings.TrimSpace(value) != "" {
			return strings.TrimSpace(value)
		}
	}
	return ""
}
