package rtpfile

import (
	"encoding/binary"
	"errors"
	"hash/crc32"
)

const (
	Magic       uint16 = 0x4853
	Version     uint8  = 1
	FlagStart   uint8  = 1 << 0
	FlagEnd     uint8  = 1 << 1
	headerBytes        = 36
)

type Packet struct {
	Flags                uint8
	TransferSessionToken uint64
	RTPTransferToken     uint64
	SequenceNo           uint32
	Offset               uint64
	Payload              []byte
}

func EncodeToken(text string) uint64 {
	return uint64(crc32.ChecksumIEEE([]byte(text)))
}

func (p Packet) MarshalBinary() ([]byte, error) {
	out := make([]byte, headerBytes+len(p.Payload))
	binary.BigEndian.PutUint16(out[0:2], Magic)
	out[2] = Version
	out[3] = p.Flags
	binary.BigEndian.PutUint64(out[4:12], p.TransferSessionToken)
	binary.BigEndian.PutUint64(out[12:20], p.RTPTransferToken)
	binary.BigEndian.PutUint32(out[20:24], p.SequenceNo)
	binary.BigEndian.PutUint64(out[24:32], p.Offset)
	binary.BigEndian.PutUint16(out[32:34], uint16(len(p.Payload)))
	copy(out[36:], p.Payload)
	checksum := crc32.ChecksumIEEE(out[:34])
	checksum = crc32.Update(checksum, crc32.IEEETable, p.Payload)
	binary.BigEndian.PutUint16(out[34:36], uint16(checksum&0xffff))
	return out, nil
}

func UnmarshalPacket(buf []byte) (Packet, error) {
	if len(buf) < headerBytes {
		return Packet{}, errors.New("packet too short")
	}
	if binary.BigEndian.Uint16(buf[0:2]) != Magic {
		return Packet{}, errors.New("bad packet magic")
	}
	if buf[2] != Version {
		return Packet{}, errors.New("bad packet version")
	}
	payloadLen := int(binary.BigEndian.Uint16(buf[32:34]))
	if len(buf) != headerBytes+payloadLen {
		return Packet{}, errors.New("packet length mismatch")
	}
	expected := uint16(crc32.Update(crc32.ChecksumIEEE(buf[:34]), crc32.IEEETable, buf[36:]) & 0xffff)
	if binary.BigEndian.Uint16(buf[34:36]) != expected {
		return Packet{}, errors.New("packet checksum mismatch")
	}
	return Packet{
		Flags:                buf[3],
		TransferSessionToken: binary.BigEndian.Uint64(buf[4:12]),
		RTPTransferToken:     binary.BigEndian.Uint64(buf[12:20]),
		SequenceNo:           binary.BigEndian.Uint32(buf[20:24]),
		Offset:               binary.BigEndian.Uint64(buf[24:32]),
		Payload:              append([]byte(nil), buf[36:]...),
	}, nil
}
