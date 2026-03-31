package codecrtp

import (
	"encoding/binary"
	"fmt"
)

type Packet struct {
	Version          uint8
	Padding          bool
	Extension        bool
	Marker           bool
	PayloadType      uint8
	SequenceNumber   uint16
	Timestamp        uint32
	SSRC             uint32
	CSRC             []uint32
	ExtensionProfile uint16
	ExtensionData    []byte
	Payload          []byte
	PaddingSize      uint8
	Raw              []byte
}

func Decode(raw []byte) (*Packet, error) {
	if len(raw) < 12 {
		return nil, fmt.Errorf("rtp packet too small: %d", len(raw))
	}
	p := &Packet{}
	p.Version = raw[0] >> 6
	p.Padding = raw[0]&0x20 != 0
	p.Extension = raw[0]&0x10 != 0
	csrcCount := int(raw[0] & 0x0F)
	p.Marker = raw[1]&0x80 != 0
	p.PayloadType = raw[1] & 0x7F
	p.SequenceNumber = binary.BigEndian.Uint16(raw[2:4])
	p.Timestamp = binary.BigEndian.Uint32(raw[4:8])
	p.SSRC = binary.BigEndian.Uint32(raw[8:12])
	offset := 12
	if len(raw) < offset+csrcCount*4 {
		return nil, fmt.Errorf("invalid rtp csrc section")
	}
	if csrcCount > 0 {
		p.CSRC = make([]uint32, csrcCount)
		for i := 0; i < csrcCount; i++ {
			p.CSRC[i] = binary.BigEndian.Uint32(raw[offset : offset+4])
			offset += 4
		}
	}
	if p.Extension {
		if len(raw) < offset+4 {
			return nil, fmt.Errorf("invalid rtp extension header")
		}
		p.ExtensionProfile = binary.BigEndian.Uint16(raw[offset : offset+2])
		extWords := int(binary.BigEndian.Uint16(raw[offset+2 : offset+4]))
		offset += 4
		extBytes := extWords * 4
		if len(raw) < offset+extBytes {
			return nil, fmt.Errorf("invalid rtp extension payload")
		}
		p.ExtensionData = append([]byte{}, raw[offset:offset+extBytes]...)
		offset += extBytes
	}
	end := len(raw)
	if p.Padding {
		paddingSize := int(raw[end-1])
		if paddingSize == 0 || paddingSize > len(raw)-offset {
			return nil, fmt.Errorf("invalid rtp padding size %d", paddingSize)
		}
		p.PaddingSize = uint8(paddingSize)
		end -= paddingSize
	}
	if end < offset {
		return nil, fmt.Errorf("invalid rtp payload offsets")
	}
	p.Payload = append([]byte{}, raw[offset:end]...)
	p.Raw = append([]byte{}, raw...)
	return p, p.Validate()
}

func (p *Packet) Validate() error {
	if p == nil {
		return fmt.Errorf("nil rtp packet")
	}
	if p.Version != 2 {
		return fmt.Errorf("unsupported rtp version %d", p.Version)
	}
	return nil
}

func (p *Packet) HeaderLen() int {
	if p == nil {
		return 0
	}
	n := 12 + len(p.CSRC)*4
	if p.Extension {
		n += 4 + len(p.ExtensionData)
	}
	return n
}

func (p *Packet) Marshal() ([]byte, error) {
	if err := p.Validate(); err != nil {
		return nil, err
	}
	extData := append([]byte{}, p.ExtensionData...)
	if p.Extension && len(extData)%4 != 0 {
		extData = append(extData, make([]byte, 4-(len(extData)%4))...)
	}
	headerLen := 12 + len(p.CSRC)*4
	if p.Extension {
		headerLen += 4 + len(extData)
	}
	totalLen := headerLen + len(p.Payload)
	if p.Padding {
		paddingSize := int(p.PaddingSize)
		if paddingSize <= 0 {
			paddingSize = 4
		}
		totalLen += paddingSize
	}
	out := make([]byte, totalLen)
	out[0] = (p.Version << 6) | uint8(len(p.CSRC)&0x0F)
	if p.Padding {
		out[0] |= 0x20
	}
	if p.Extension {
		out[0] |= 0x10
	}
	if p.Marker {
		out[1] |= 0x80
	}
	out[1] |= p.PayloadType & 0x7F
	binary.BigEndian.PutUint16(out[2:4], p.SequenceNumber)
	binary.BigEndian.PutUint32(out[4:8], p.Timestamp)
	binary.BigEndian.PutUint32(out[8:12], p.SSRC)
	offset := 12
	for _, csrc := range p.CSRC {
		binary.BigEndian.PutUint32(out[offset:offset+4], csrc)
		offset += 4
	}
	if p.Extension {
		binary.BigEndian.PutUint16(out[offset:offset+2], p.ExtensionProfile)
		binary.BigEndian.PutUint16(out[offset+2:offset+4], uint16(len(extData)/4))
		offset += 4
		copy(out[offset:offset+len(extData)], extData)
		offset += len(extData)
	}
	copy(out[offset:offset+len(p.Payload)], p.Payload)
	offset += len(p.Payload)
	if p.Padding {
		paddingSize := int(p.PaddingSize)
		if paddingSize <= 0 {
			paddingSize = 4
		}
		for i := 0; i < paddingSize-1; i++ {
			out[offset+i] = 0
		}
		out[offset+paddingSize-1] = byte(paddingSize)
	}
	return out, nil
}

func (p *Packet) Clone() *Packet {
	if p == nil {
		return nil
	}
	out := *p
	out.CSRC = append([]uint32{}, p.CSRC...)
	out.ExtensionData = append([]byte{}, p.ExtensionData...)
	out.Payload = append([]byte{}, p.Payload...)
	out.Raw = append([]byte{}, p.Raw...)
	return &out
}

func SequenceDistance(expected, actual uint16) int { return int(int16(actual - expected)) }
