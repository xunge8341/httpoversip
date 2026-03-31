package transport

import (
	"context"
	"fmt"
	"log/slog"
	"strings"
	"sync"
	"time"

	"httpoversip/transport/channel"
	transportcodec "httpoversip/transport/codec"
)

type Engine struct {
	mu       sync.RWMutex
	filters  []Filter
	handlers []Handler
	sink     MetricsSink
	logger   *slog.Logger

	registry *transportcodec.Registry
	resolver *CodecResolver
	mapper   *PacketEnvelopeMapper
	ingress  *channel.IngressController
	egress   *channel.EgressController
}

func NewEngine() *Engine {
	channelOptions := channel.DefaultOptions()
	registry := NewDefaultCodecRegistry()
	return &Engine{filters: make([]Filter, 0, 8), handlers: make([]Handler, 0, 8), registry: registry, resolver: NewCodecResolver(registry), mapper: NewPacketEnvelopeMapper(), ingress: channel.NewIngressController(channelOptions), egress: channel.NewEgressController(channelOptions), logger: ensureLogger(nil)}
}

func (e *Engine) SetLogger(logger *slog.Logger) {
	if e == nil {
		return
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	e.logger = ensureLogger(logger)
}

func (e *Engine) SetMetricsSink(sink MetricsSink) {
	if e == nil {
		return
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	e.sink = sink
}

func (e *Engine) SetCodecRegistry(registry *transportcodec.Registry) {
	if e == nil || registry == nil {
		return
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	e.registry = registry
	e.resolver = NewCodecResolver(registry)
}

func (e *Engine) RegisterCodec(codec transportcodec.Codec) error {
	if e == nil {
		return fmt.Errorf("nil transport engine")
	}
	e.mu.RLock()
	registry := e.registry
	e.mu.RUnlock()
	if registry == nil {
		return fmt.Errorf("nil codec registry")
	}
	return registry.Register(codec)
}

func (e *Engine) SetChannelOptions(opts channel.Options) {
	if e == nil {
		return
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	e.ingress = channel.NewIngressController(opts)
	e.egress = channel.NewEgressController(opts)
}

func (e *Engine) ChannelOptions() channel.Options {
	if e == nil {
		return channel.DefaultOptions()
	}
	e.mu.RLock()
	defer e.mu.RUnlock()
	if e.ingress == nil {
		return channel.DefaultOptions()
	}
	return e.ingress.Options()
}

func (e *Engine) UseFilter(f Filter) {
	if e == nil || f == nil {
		return
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	e.filters = append(e.filters, f)
}

func (e *Engine) UseHandler(h Handler) {
	if e == nil || h == nil {
		return
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	e.handlers = append(e.handlers, h)
}

func (e *Engine) Filters() []Filter {
	if e == nil {
		return nil
	}
	e.mu.RLock()
	defer e.mu.RUnlock()
	out := make([]Filter, len(e.filters))
	copy(out, e.filters)
	return out
}

func (e *Engine) Handlers() []Handler {
	if e == nil {
		return nil
	}
	e.mu.RLock()
	defer e.mu.RUnlock()
	out := make([]Handler, len(e.handlers))
	copy(out, e.handlers)
	return out
}

func (e *Engine) Process(packet *Packet) error { return e.ProcessContext(context.Background(), packet) }

func (e *Engine) AckEgress(seq uint64) {
	e.AckEgressBatch([]uint64{seq})
}

func (e *Engine) AckEgressBatch(seqs []uint64) {
	if e == nil || len(seqs) == 0 {
		return
	}
	e.mu.RLock()
	egress := e.egress
	e.mu.RUnlock()
	if egress == nil {
		return
	}
	for _, seq := range seqs {
		if seq == 0 {
			continue
		}
		egress.Ack(seq)
	}
}

func (e *Engine) ProcessContext(parent context.Context, packet *Packet) error {
	if e == nil {
		return nil
	}
	if packet == nil {
		return WrapStageError("ingress", "packet", ErrDrop)
	}
	packet.EnsureInitialized()
	if packet.Direction == "" {
		packet.Direction = DirectionIngress
	}
	return e.runPacket(parent, packet)
}

func (e *Engine) AcceptIngressFrame(parent context.Context, frame *channel.Frame) ([]*Packet, error) {
	if e == nil {
		return nil, nil
	}
	if frame == nil {
		return nil, WrapStageError("channel", "ingress", ErrDrop)
	}
	e.mu.RLock()
	ingress := e.ingress
	logger := e.logger
	e.mu.RUnlock()
	if ingress == nil {
		return nil, fmt.Errorf("transport ingress controller is nil")
	}
	readyFrames := ingress.Push(frame)
	packets := make([]*Packet, 0, len(readyFrames))
	for _, ready := range readyFrames {
		packet := packetFromFrame(ready)
		if err := e.decodePacket(packet); err != nil {
			logger.Warn("transport ingress decode failed", "codec", packet.Codec, "protocol", packet.Protocol, "peer", packet.PeerAddr, "preview", ingressPreview(packet.RawFrame), "error", err)
			return packets, WrapStageError("decode", string(packet.Codec), err)
		}
		if packet.Protocol == ProtocolSIP {
			logger.Info("transport ingress sip decoded", "peer", packet.PeerAddr, "codec", packet.Codec, "profile", packet.Profile, "message_type", AttrString(packet.Attrs, AttrMessageType), "method", firstNonEmptyIngress(AttrString(packet.Attrs, AttrMethod), sipMethodFromCSeq(packet.Header("CSeq"))), "request_uri", AttrString(packet.Attrs, AttrRequestURI), "preview", ingressPreview(packet.RawFrame))
		}
		if err := e.runPacket(parent, packet); err != nil {
			logger.Warn("transport ingress processing failed", "codec", packet.Codec, "protocol", packet.Protocol, "error", err)
			return packets, err
		}
		packets = append(packets, packet)
	}
	return packets, nil
}

func (e *Engine) EmitEgressFrames(parent context.Context, packet *Packet, limit int) ([]*channel.Frame, error) {
	if e == nil {
		return nil, nil
	}
	if packet == nil {
		return nil, WrapStageError("egress", "packet", ErrDrop)
	}
	packet = packet.Clone()
	packet.Direction = DirectionEgress
	packet.EnsureInitialized()
	if err := e.runPacket(parent, packet); err != nil {
		return nil, err
	}
	if err := e.encodePacket(packet); err != nil {
		return nil, WrapStageError("encode", string(packet.Codec), err)
	}
	if err := e.enforceEgressWireBudget(packet); err != nil {
		return nil, err
	}
	frame := frameFromPacket(packet)
	e.mu.RLock()
	egress := e.egress
	sink := e.sink
	e.mu.RUnlock()
	if egress == nil {
		return nil, fmt.Errorf("transport egress controller is nil")
	}
	egress.Submit(frame)
	ready := egress.PollReady(limit, e.ChannelOptions().MaxBurstBytes)
	if sink != nil {
		sink.SetQueueDepth(len(ready))
	}
	return ready, nil
}

func (e *Engine) runPacket(parent context.Context, packet *Packet) error {
	ctx := &Context{BeginAt: time.Now()}
	ctx.EnsureInitialized()
	for _, f := range e.Filters() {
		select {
		case <-parent.Done():
			return parent.Err()
		default:
		}
		if err := f.Apply(ctx, packet); err != nil {
			if e.sink != nil {
				e.sink.CountDrop(f.Name())
			}
			return WrapStageError("filter", f.Name(), err)
		}
		if ctx.Aborted {
			return WrapStageError("filter", f.Name(), ErrAbort)
		}
	}
	for _, h := range e.Handlers() {
		select {
		case <-parent.Done():
			return parent.Err()
		default:
		}
		if err := h.Handle(ctx, packet); err != nil {
			return WrapStageError("handler", h.Name(), err)
		}
		if ctx.Aborted {
			return WrapStageError("handler", h.Name(), ErrAbort)
		}
	}
	if e.sink != nil {
		e.sink.ObserveMessage(fmt.Sprintf("%s:%s", packet.Direction, packet.Protocol), len(packet.Payload), time.Since(ctx.BeginAt))
	}
	return nil
}

func (e *Engine) decodePacket(packet *Packet) error {
	packet.EnsureInitialized()
	if len(packet.RawFrame) == 0 {
		return nil
	}
	e.mu.RLock()
	resolver := e.resolver
	mapper := e.mapper
	e.mu.RUnlock()
	codec, err := resolver.Resolve(packet)
	if err != nil {
		return err
	}
	env, err := codec.Decode(packet.RawFrame)
	if err != nil {
		return err
	}
	mapper.MergeEnvelope(packet, env)
	return nil
}

func (e *Engine) encodePacket(packet *Packet) error {
	packet.EnsureInitialized()
	e.mu.RLock()
	resolver := e.resolver
	mapper := e.mapper
	e.mu.RUnlock()
	codec, err := resolver.Resolve(packet)
	if err != nil {
		return err
	}
	frame, err := codec.Encode(mapper.ToEnvelope(packet))
	if err != nil {
		return err
	}
	packet.RawFrame = frame
	return nil
}

func frameFromPacket(packet *Packet) *channel.Frame {
	packet.EnsureInitialized()
	qos := DeriveQoS(packet)
	frame := &channel.Frame{Sequence: packet.Sequence, Priority: qos.Priority, CreatedAt: time.Now(), Deadline: packet.Deadline, Reliable: qos.Reliable, Payload: append([]byte{}, packet.RawFrame...), Protocol: string(packet.Protocol), Codec: string(packet.Codec), ContentType: packet.ContentType, TraceID: packet.TraceID, SessionID: packet.SessionID, ResourceCode: packet.ResourceCode, MappingID: packet.MappingID, LocalAddr: packet.LocalAddr, PeerAddr: packet.PeerAddr, Transport: packet.Transport, Attrs: CloneAttrs(packet.Attrs)}
	if packet.Profile != ProfileNone {
		frame.Attrs[AttrProfile] = string(packet.Profile)
	}
	if len(frame.Payload) == 0 {
		frame.Payload = append([]byte{}, packet.Payload...)
	}
	return frame
}

func packetFromFrame(frame *channel.Frame) *Packet {
	packet := &Packet{Protocol: Protocol(frame.Protocol), Codec: CanonicalCodecName(frame.Codec), Profile: CanonicalProfileName(AttrString(frame.Attrs, AttrProfile)), Direction: DirectionIngress, ContentType: frame.ContentType, TraceID: frame.TraceID, SessionID: frame.SessionID, ResourceCode: frame.ResourceCode, MappingID: frame.MappingID, Sequence: frame.Sequence, RawFrame: append([]byte{}, frame.Payload...), LocalAddr: frame.LocalAddr, PeerAddr: frame.PeerAddr, Transport: frame.Transport, Attrs: CloneAttrs(frame.Attrs)}
	packet.EnsureInitialized()
	return packet
}

func ingressPreview(raw []byte) string {
	if len(raw) == 0 {
		return ""
	}
	text := string(raw)
	text = strings.ReplaceAll(text, "\r", " ")
	text = strings.ReplaceAll(text, "\n", " ")
	text = strings.TrimSpace(text)
	if len(text) > 160 {
		return text[:160]
	}
	return text
}

func sipMethodFromCSeq(value string) string {
	parts := strings.Fields(strings.TrimSpace(value))
	if len(parts) < 2 {
		return ""
	}
	return strings.ToUpper(strings.TrimSpace(parts[1]))
}

func firstNonEmptyIngress(values ...string) string {
	for _, value := range values {
		if strings.TrimSpace(value) != "" {
			return strings.TrimSpace(value)
		}
	}
	return ""
}

const udpWireOverheadBytes = 28

func (e *Engine) enforceEgressWireBudget(packet *Packet) error {
	if e == nil || packet == nil {
		return nil
	}
	opts := e.ChannelOptions()
	budget := egressWireBudget(opts, packet)
	if budget <= 0 {
		return nil
	}
	size := len(packet.RawFrame)
	if size <= budget {
		return nil
	}
	e.mu.RLock()
	sink := e.sink
	e.mu.RUnlock()
	if sink != nil {
		sink.CountDrop("egress_mtu_budget")
	}
	return WrapStageError("egress", "mtu_budget", fmt.Errorf("encoded frame exceeds udp payload budget: size=%d budget=%d mtu=%d reserve=%d", size, budget, opts.MTU, maxInt(0, opts.BoundaryAppendReserveBytes)))
}

func egressWireBudget(opts channel.Options, packet *Packet) int {
	if opts.MTU <= udpWireOverheadBytes || packet == nil {
		return 0
	}
	network := strings.ToLower(strings.TrimSpace(opts.Network))
	transportName := strings.ToLower(strings.TrimSpace(packet.Transport))
	protocol := strings.ToLower(strings.TrimSpace(string(packet.Protocol)))
	if network == "udp" || transportName == "udp" || protocol == "rtp" {
		budget := opts.MTU - udpWireOverheadBytes - maxInt(0, opts.BoundaryAppendReserveBytes)
		if budget < 0 {
			return 0
		}
		return budget
	}
	return 0
}

func maxInt(a, b int) int {
	if a > b {
		return a
	}
	return b
}
