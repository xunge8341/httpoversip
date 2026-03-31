package codecrtp

type ReorderBuffer struct {
	window   int
	started  bool
	expected uint16
	pending  map[uint16]*Packet
}

func NewReorderBuffer(window int) *ReorderBuffer {
	if window <= 0 {
		window = 64
	}
	return &ReorderBuffer{window: window, pending: map[uint16]*Packet{}}
}

func (b *ReorderBuffer) Push(packet *Packet) (ready []*Packet, dropped []uint16) {
	if b == nil || packet == nil {
		return nil, nil
	}
	if !b.started {
		b.started = true
		b.expected = packet.SequenceNumber
	}
	delta := SequenceDistance(b.expected, packet.SequenceNumber)
	if delta < -b.window {
		return nil, nil
	}
	b.pending[packet.SequenceNumber] = packet
	for len(b.pending) > b.window {
		delete(b.pending, b.expected)
		dropped = append(dropped, b.expected)
		b.expected++
	}
	for {
		packet, ok := b.pending[b.expected]
		if !ok {
			break
		}
		ready = append(ready, packet)
		delete(b.pending, b.expected)
		b.expected++
	}
	return ready, dropped
}

func (b *ReorderBuffer) Pending() int {
	if b == nil {
		return 0
	}
	return len(b.pending)
}
