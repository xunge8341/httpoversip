package channel

import (
	"fmt"
	"log/slog"
	"strings"

	"httpoversip/transport/buffer"
)

func NewTransportIO(opts Options, allocator buffer.Allocator, logger *slog.Logger) (TransportIO, error) {
	switch strings.ToLower(strings.TrimSpace(opts.Network)) {
	case "", "udp", "udp4", "udp6":
		return NewUDPAdapter(opts, allocator, logger), nil
	case "tcp", "tcp4", "tcp6":
		return NewTCPAdapter(opts, allocator, logger), nil
	default:
		return nil, fmt.Errorf("unsupported channel network %q", opts.Network)
	}
}
