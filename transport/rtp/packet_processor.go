package rtp

import (
	"context"
	"fmt"
	"log/slog"

	"httpoversip/transport"
)

// PacketProcessor 负责把 RTP 入站报文收口到统一运行态。
type PacketProcessor struct {
	service *Service
	logger  *slog.Logger
}

func NewPacketProcessor(service *Service, logger *slog.Logger) *PacketProcessor {
	return &PacketProcessor{service: service, logger: transportLogger(logger)}
}

func (p *PacketProcessor) Name() string { return "rtp-packet-processor" }

func (p *PacketProcessor) Match(packet *transport.Packet) bool {
	return packet != nil && packet.Protocol == transport.ProtocolRTP
}

func (p *PacketProcessor) Handle(ctx context.Context, packet *transport.Packet) ([]*transport.Packet, error) {
	if p == nil || p.service == nil {
		return nil, fmt.Errorf("rtp service is nil")
	}
	if err := p.service.HandlePacket(packet); err != nil {
		if p.logger != nil {
			p.logger.Warn("rtp packet processor handle failed", "error", err)
		}
		return nil, err
	}
	_ = ctx
	return nil, nil
}
