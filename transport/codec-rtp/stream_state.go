package codecrtp

import "time"

type StreamState struct {
	SSRC            uint32
	Started         bool
	BaseSequence    uint16
	MaxSequence     uint16
	Cycles          uint32
	PacketsReceived uint64
	OutOfOrder      uint64
	Duplicates      uint64
	LastTransit     int64
	Jitter          float64
}

func (s *StreamState) Observe(packet *Packet, arrival time.Time, clockRate uint32) {
	if s == nil || packet == nil {
		return
	}
	if !s.Started {
		s.Started = true
		s.SSRC = packet.SSRC
		s.BaseSequence = packet.SequenceNumber
		s.MaxSequence = packet.SequenceNumber
	}
	delta := SequenceDistance(s.MaxSequence, packet.SequenceNumber)
	switch {
	case delta > 0:
		s.MaxSequence = packet.SequenceNumber
	case delta == 0:
		s.Duplicates++
	default:
		s.OutOfOrder++
	}
	if packet.SequenceNumber < s.MaxSequence && delta > 30000 {
		s.Cycles += 1 << 16
	}
	s.PacketsReceived++
	if clockRate > 0 {
		transit := arrival.UnixNano()/1e9*int64(clockRate) + (arrival.UnixNano()%1e9)*int64(clockRate)/1e9 - int64(packet.Timestamp)
		if s.LastTransit != 0 {
			d := transit - s.LastTransit
			if d < 0 {
				d = -d
			}
			s.Jitter += (float64(d) - s.Jitter) / 16
		}
		s.LastTransit = transit
	}
}

func (s *StreamState) ExtendedMaxSequence() uint32 {
	if s == nil {
		return 0
	}
	return s.Cycles + uint32(s.MaxSequence)
}
