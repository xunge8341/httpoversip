package channel

import (
	"encoding/binary"
	"fmt"
)

var controlMagic = []byte{'H', 'O', 'S', 'C', 'T', 'R', 'L', '1'}

const (
	controlKindAck      byte = 1
	controlKindAckBatch byte = 2
)

func marshalControlFrame(frame *Frame) ([]byte, bool) {
	if frame == nil || !frame.AckOnly {
		return nil, false
	}
	seqs := ackSeqsFromFrame(frame)
	if len(seqs) == 0 {
		return nil, false
	}
	if len(seqs) == 1 {
		buf := make([]byte, len(controlMagic)+1+8)
		copy(buf, controlMagic)
		buf[len(controlMagic)] = controlKindAck
		binary.BigEndian.PutUint64(buf[len(controlMagic)+1:], seqs[0])
		return buf, true
	}
	buf := make([]byte, len(controlMagic)+1+2+len(seqs)*8)
	copy(buf, controlMagic)
	buf[len(controlMagic)] = controlKindAckBatch
	binary.BigEndian.PutUint16(buf[len(controlMagic)+1:], uint16(len(seqs)))
	offset := len(controlMagic) + 1 + 2
	for _, seq := range seqs {
		binary.BigEndian.PutUint64(buf[offset:], seq)
		offset += 8
	}
	return buf, true
}

func unmarshalControlFrame(payload []byte) (*Frame, bool, error) {
	if len(payload) < len(controlMagic)+1 {
		return nil, false, nil
	}
	for index, value := range controlMagic {
		if payload[index] != value {
			return nil, false, nil
		}
	}
	switch payload[len(controlMagic)] {
	case controlKindAck:
		if len(payload) != len(controlMagic)+1+8 {
			return nil, true, fmt.Errorf("invalid ack control frame length=%d", len(payload))
		}
		seq := binary.BigEndian.Uint64(payload[len(controlMagic)+1:])
		return &Frame{AckOnly: true, AckFor: seq, AckSeqs: []uint64{seq}, Attrs: map[string]any{}}, true, nil
	case controlKindAckBatch:
		if len(payload) < len(controlMagic)+1+2 {
			return nil, true, fmt.Errorf("invalid ack batch control frame length=%d", len(payload))
		}
		count := int(binary.BigEndian.Uint16(payload[len(controlMagic)+1:]))
		expected := len(controlMagic) + 1 + 2 + count*8
		if count <= 0 || len(payload) != expected {
			return nil, true, fmt.Errorf("invalid ack batch payload count=%d length=%d", count, len(payload))
		}
		seqs := make([]uint64, 0, count)
		offset := len(controlMagic) + 1 + 2
		for index := 0; index < count; index++ {
			seqs = append(seqs, binary.BigEndian.Uint64(payload[offset:offset+8]))
			offset += 8
		}
		frame := &Frame{AckOnly: true, AckSeqs: seqs, Attrs: map[string]any{}}
		if len(seqs) == 1 {
			frame.AckFor = seqs[0]
		}
		return frame, true, nil
	default:
		return nil, true, fmt.Errorf("unknown control frame kind=%d", payload[len(controlMagic)])
	}
}

func ackSeqsFromFrame(frame *Frame) []uint64 {
	if frame == nil || !frame.AckOnly {
		return nil
	}
	if len(frame.AckSeqs) > 0 {
		out := make([]uint64, 0, len(frame.AckSeqs))
		seen := make(map[uint64]struct{}, len(frame.AckSeqs))
		for _, seq := range frame.AckSeqs {
			if seq == 0 {
				continue
			}
			if _, ok := seen[seq]; ok {
				continue
			}
			seen[seq] = struct{}{}
			out = append(out, seq)
		}
		return out
	}
	if frame.AckFor == 0 {
		return nil
	}
	return []uint64{frame.AckFor}
}
