package filter

import (
	"fmt"

	"httpoversip/transport"
)

type LimitFilter struct {
	maxBytes int
	sink     transport.MetricsSink
}

func NewLimitFilter(maxBytes int) *LimitFilter {
	if maxBytes <= 0 {
		maxBytes = 2 * 1024 * 1024
	}
	return &LimitFilter{maxBytes: maxBytes}
}

func (f *LimitFilter) Name() string { return "limit_filter" }

func (f *LimitFilter) Apply(ctx *transport.Context, packet *transport.Packet) error {
	if len(packet.Payload) > f.maxBytes {
		if f.sink != nil {
			f.sink.CountDrop("packet_too_large")
		}
		ctx.Abort("packet too large")
		return fmt.Errorf("%w: packet exceeds %d bytes", transport.ErrAbort, f.maxBytes)
	}
	return nil
}
