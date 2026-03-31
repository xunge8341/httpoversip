package transport

import (
	"context"
	"fmt"
	"log/slog"
)

// PacketProcessor 负责消费 transport 主链上的入站报文，
// 并在需要时产出应答或后续下行报文。
//
// 约束：
//   - 只做一类职责明确的处理，不做大而全分发桥。
//   - Match 只做轻量判定，不做重解析。
//   - Handle 返回的报文会重新进入统一 egress 主链，而不是旁路直发。
type PacketProcessor interface {
	Name() string
	Match(packet *Packet) bool
	Handle(ctx context.Context, packet *Packet) ([]*Packet, error)
}

// PacketProcessorChain 是入站消费主链的单点真源。
// 它按注册顺序尝试处理器，不做多轨并发决策。
type PacketProcessorChain struct {
	logger     *slog.Logger
	processors []PacketProcessor
}

func NewPacketProcessorChain(logger *slog.Logger) *PacketProcessorChain {
	return &PacketProcessorChain{logger: ensureLogger(logger)}
}

func (c *PacketProcessorChain) Add(processor PacketProcessor) {
	if c == nil || processor == nil {
		return
	}
	c.processors = append(c.processors, processor)
}

func (c *PacketProcessorChain) Process(ctx context.Context, packet *Packet) ([]*Packet, error) {
	if c == nil || packet == nil {
		return nil, nil
	}
	for _, processor := range c.processors {
		if !processor.Match(packet) {
			continue
		}
		packets, err := processor.Handle(ctx, packet)
		if err != nil {
			return nil, fmt.Errorf("processor %s: %w", processor.Name(), err)
		}
		return packets, nil
	}
	return nil, nil
}

func (c *PacketProcessorChain) Names() []string {
	if c == nil {
		return nil
	}
	out := make([]string, 0, len(c.processors))
	for _, processor := range c.processors {
		if processor == nil {
			continue
		}
		out = append(out, processor.Name())
	}
	return out
}
