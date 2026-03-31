package rtp

import (
	"context"
	"fmt"
	"log/slog"
	"strings"

	"httpoversip/transport"
)

// SIPPacketProcessor 把 SIP 会话信令收口到 RTP session runtime。
type SIPPacketProcessor struct {
	service *SessionService
	logger  *slog.Logger
}

func NewSIPPacketProcessor(service *SessionService, logger *slog.Logger) *SIPPacketProcessor {
	if logger == nil {
		logger = slog.Default()
	}
	return &SIPPacketProcessor{service: service, logger: logger}
}

func (p *SIPPacketProcessor) Name() string {
	return "rtp-sip-session-processor"
}

func (p *SIPPacketProcessor) Match(packet *transport.Packet) bool {
	if packet == nil || packet.Protocol != transport.ProtocolSIP {
		return false
	}
	method := strings.ToUpper(strings.TrimSpace(transport.AttrString(packet.Attrs, transport.AttrMethod)))
	if method == "" {
		cseq := strings.Fields(strings.TrimSpace(packet.Header("CSeq")))
		if len(cseq) >= 2 {
			method = strings.ToUpper(strings.TrimSpace(cseq[1]))
		}
	}
	switch method {
	case "INVITE", "ACK", "BYE", "CANCEL":
		return true
	default:
		return false
	}
}

func (p *SIPPacketProcessor) Handle(ctx context.Context, packet *transport.Packet) ([]*transport.Packet, error) {
	if p == nil || p.service == nil {
		return nil, fmt.Errorf("rtp session service is nil")
	}
	if err := p.service.HandleSIPPacket(packet); err != nil {
		if p.logger != nil {
			p.logger.Warn("rtp sip session handle failed", "error", err)
		}
		return nil, err
	}
	_ = ctx
	return nil, nil
}
