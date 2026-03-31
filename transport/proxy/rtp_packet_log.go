package proxy

import (
	"sync"

	"httpoversip/transport/filetransfer"
	"httpoversip/transport/rtpfile"
)

type packetLogSampler struct {
	mu    sync.Mutex
	count int64
}

func (s *packetLogSampler) observe(flags uint8) (int64, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.count++
	count := s.count
	return count, shouldLogPacketEvent(count, flags)
}

func shouldLogPacketEvent(count int64, flags uint8) bool {
	if count <= 3 {
		return true
	}
	if count%32 == 0 {
		return true
	}
	if flags&(rtpfile.FlagStart|rtpfile.FlagEnd) != 0 {
		return true
	}
	return false
}

func packetSendLogFields(event filetransfer.PacketSendEvent, count int64) []any {
	return []any{"packet_index", count, "sequence_no", event.SequenceNo, "offset", event.Offset, "payload_length", event.PayloadLength, "wire_bytes", event.WireBytes, "flags", packetFlagSummary(event.Flags)}
}

func packetReceiveLogFields(event filetransfer.PacketReceiveEvent, count int64) []any {
	gap := int64(0)
	if event.Offset > event.ExpectedOffset {
		gap = int64(event.Offset - event.ExpectedOffset)
	}
	return []any{"packet_index", count, "sequence_no", event.SequenceNo, "offset", event.Offset, "payload_length", event.PayloadLength, "flags", packetFlagSummary(event.Flags), "expected_offset", event.ExpectedOffset, "pending_depth", event.PendingDepth, "gap_bytes", gap}
}

func packetFlagSummary(flags uint8) string {
	switch {
	case flags&rtpfile.FlagStart != 0 && flags&rtpfile.FlagEnd != 0:
		return "start|end"
	case flags&rtpfile.FlagStart != 0:
		return "start"
	case flags&rtpfile.FlagEnd != 0:
		return "end"
	default:
		return "middle"
	}
}
