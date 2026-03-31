package codecrtp

type AccessUnit struct {
	SSRC          uint32
	Timestamp     uint32
	SequenceStart uint16
	SequenceEnd   uint16
	MarkerSeen    bool
	Payloads      [][]byte
}

type StreamAssembler struct {
	current *AccessUnit
}

func (a *StreamAssembler) Push(p *Packet) (unit *AccessUnit, done bool) {
	if p == nil {
		return nil, false
	}
	if a.current == nil {
		a.current = &AccessUnit{SSRC: p.SSRC, Timestamp: p.Timestamp, SequenceStart: p.SequenceNumber}
	}
	if a.current.Timestamp != p.Timestamp && len(a.current.Payloads) > 0 {
		out := a.current
		a.current = &AccessUnit{SSRC: p.SSRC, Timestamp: p.Timestamp, SequenceStart: p.SequenceNumber}
		a.current.Payloads = append(a.current.Payloads, append([]byte{}, p.Payload...))
		a.current.SequenceEnd = p.SequenceNumber
		a.current.MarkerSeen = p.Marker
		return out, true
	}
	a.current.Payloads = append(a.current.Payloads, append([]byte{}, p.Payload...))
	a.current.SequenceEnd = p.SequenceNumber
	if p.Marker {
		out := a.current
		out.MarkerSeen = true
		a.current = nil
		return out, true
	}
	return nil, false
}
