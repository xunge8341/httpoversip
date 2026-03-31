package codecrtp

import (
	"fmt"

	transportcodec "httpoversip/transport/codec"
)

type Codec struct{}

func NewCodec() *Codec                  { return &Codec{} }
func (c *Codec) Name() string           { return "codec-rtp" }
func (c *Codec) Aliases() []string      { return []string{"rtp"} }
func (c *Codec) ContentTypes() []string { return []string{"application/rtp"} }

func (c *Codec) Decode(raw []byte) (*transportcodec.Envelope, error) {
	packet, err := Decode(raw)
	if err != nil {
		return nil, err
	}

	return &transportcodec.Envelope{
		Protocol:    "rtp",
		Codec:       c.Name(),
		ContentType: "application/rtp",
		Payload:     append([]byte{}, packet.Payload...),
		Meta: map[string]any{
			MetaVersion:          packet.Version,
			MetaPadding:          packet.Padding,
			MetaExtension:        packet.Extension,
			MetaMarker:           packet.Marker,
			MetaPayloadType:      packet.PayloadType,
			MetaSequenceNumber:   packet.SequenceNumber,
			MetaTimestamp:        packet.Timestamp,
			MetaSSRC:             packet.SSRC,
			MetaCSRC:             append([]uint32{}, packet.CSRC...),
			MetaExtensionProfile: packet.ExtensionProfile,
			MetaExtensionData:    append([]byte{}, packet.ExtensionData...),
		},
	}, nil
}

func (c *Codec) Encode(env *transportcodec.Envelope) ([]byte, error) {
	if env == nil {
		return nil, fmt.Errorf("nil rtp envelope")
	}

	packet := &Packet{
		Version:        uint8Value(env.Meta[MetaVersion], 2),
		Padding:        boolValue(env.Meta[MetaPadding]),
		Extension:      boolValue(env.Meta[MetaExtension]),
		Marker:         boolValue(env.Meta[MetaMarker]),
		PayloadType:    uint8Value(env.Meta[MetaPayloadType], 96),
		SequenceNumber: uint16Value(env.Meta[MetaSequenceNumber], 0),
		Timestamp:      uint32Value(env.Meta[MetaTimestamp], 0),
		SSRC:           uint32Value(env.Meta[MetaSSRC], 0),
		CSRC:           uint32SliceValue(env.Meta[MetaCSRC]),
		Payload:        append([]byte{}, env.Payload...),
	}
	if packet.Extension {
		packet.ExtensionProfile = uint16Value(env.Meta[MetaExtensionProfile], 0)
		packet.ExtensionData = byteSliceValue(env.Meta[MetaExtensionData])
	}
	if packet.Padding {
		packet.PaddingSize = uint8Value(env.Meta[MetaPaddingSize], 4)
	}
	return packet.Marshal()
}

func boolValue(v any) bool {
	b, _ := v.(bool)
	return b
}

func uint8Value(v any, fallback uint8) uint8 {
	switch n := v.(type) {
	case uint8:
		return n
	case uint16:
		return uint8(n)
	case uint32:
		return uint8(n)
	case int:
		return uint8(n)
	case int32:
		return uint8(n)
	case int64:
		return uint8(n)
	case float64:
		return uint8(n)
	default:
		return fallback
	}
}

func uint16Value(v any, fallback uint16) uint16 {
	switch n := v.(type) {
	case uint8:
		return uint16(n)
	case uint16:
		return n
	case uint32:
		return uint16(n)
	case int:
		return uint16(n)
	case int32:
		return uint16(n)
	case int64:
		return uint16(n)
	case float64:
		return uint16(n)
	default:
		return fallback
	}
}

func uint32Value(v any, fallback uint32) uint32 {
	switch n := v.(type) {
	case uint8:
		return uint32(n)
	case uint16:
		return uint32(n)
	case uint32:
		return n
	case int:
		return uint32(n)
	case int32:
		return uint32(n)
	case int64:
		return uint32(n)
	case float64:
		return uint32(n)
	default:
		return fallback
	}
}

func uint32SliceValue(v any) []uint32 {
	switch xs := v.(type) {
	case []uint32:
		return append([]uint32{}, xs...)
	case []any:
		out := make([]uint32, 0, len(xs))
		for _, item := range xs {
			out = append(out, uint32Value(item, 0))
		}
		return out
	default:
		return nil
	}
}

func byteSliceValue(v any) []byte {
	switch xs := v.(type) {
	case []byte:
		return append([]byte{}, xs...)
	default:
		return nil
	}
}
