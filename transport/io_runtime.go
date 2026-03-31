package transport

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"strings"
	"sync"
	"time"

	"httpoversip/transport/channel"
)

type BackpressureMode string

const (
	BackpressureBlock      BackpressureMode = "block"
	BackpressureDropNewest BackpressureMode = "drop_newest"
	BackpressureDropOldest BackpressureMode = "drop_oldest"
)

type IORuntimeOptions struct {
	ReceiveQueueCapacity int
	SendQueueCapacity    int
	ReceiveWorkers       int
	SendWorkers          int
	Backpressure         BackpressureMode
	ShutdownGracePeriod  time.Duration
}

func DefaultIORuntimeOptions() IORuntimeOptions {
	return IORuntimeOptions{
		ReceiveQueueCapacity: 1024,
		SendQueueCapacity:    1024,
		ReceiveWorkers:       1,
		SendWorkers:          1,
		Backpressure:         BackpressureBlock,
		ShutdownGracePeriod:  5 * time.Second,
	}
}

type outboundPacket struct {
	ctx    context.Context
	packet *Packet
}

// IORuntime 负责把 channel IO、transport engine 与上层消费循环接成一条稳定主链。
type IORuntime struct {
	engine *Engine
	io     channel.TransportIO
	logger *slog.Logger
	opts   IORuntimeOptions

	mu      sync.RWMutex
	opened  bool
	started bool
	closing bool

	ctx    context.Context
	cancel context.CancelFunc
	wg     sync.WaitGroup

	recvCh       chan *Packet
	sendCh       chan outboundPacket
	urgentSendCh chan outboundPacket
	errCh        chan error
}

func NewIORuntime(engine *Engine, io channel.TransportIO, logger *slog.Logger) *IORuntime {
	return &IORuntime{
		engine: engine,
		io:     io,
		logger: ensureLogger(logger),
		opts:   DefaultIORuntimeOptions(),
		errCh:  make(chan error, 64),
	}
}

func (r *IORuntime) WithOptions(opts IORuntimeOptions) *IORuntime {
	if r == nil {
		return nil
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	r.opts = normalizeIORuntimeOptions(opts)
	return r
}

func normalizeIORuntimeOptions(opts IORuntimeOptions) IORuntimeOptions {
	defaults := DefaultIORuntimeOptions()
	if opts.ReceiveQueueCapacity <= 0 {
		opts.ReceiveQueueCapacity = defaults.ReceiveQueueCapacity
	}
	if opts.SendQueueCapacity <= 0 {
		opts.SendQueueCapacity = defaults.SendQueueCapacity
	}
	if opts.ReceiveWorkers <= 0 {
		opts.ReceiveWorkers = defaults.ReceiveWorkers
	}
	if opts.SendWorkers <= 0 {
		opts.SendWorkers = defaults.SendWorkers
	}
	if opts.Backpressure == "" {
		opts.Backpressure = defaults.Backpressure
	}
	if opts.ShutdownGracePeriod <= 0 {
		opts.ShutdownGracePeriod = defaults.ShutdownGracePeriod
	}
	return opts
}

func (r *IORuntime) Open(ctx context.Context) error {
	if r == nil || r.io == nil {
		return fmt.Errorf("nil io runtime")
	}

	r.mu.Lock()
	defer r.mu.Unlock()
	if r.opened {
		return nil
	}
	if err := r.io.Open(ctx); err != nil {
		return err
	}
	r.opened = true
	return nil
}

func (r *IORuntime) Start(parent context.Context) error {
	if r == nil || r.io == nil || r.engine == nil {
		return fmt.Errorf("io runtime not initialized")
	}
	if err := r.Open(parent); err != nil {
		return err
	}

	r.mu.Lock()
	defer r.mu.Unlock()
	if r.started {
		return nil
	}

	r.recvCh = make(chan *Packet, r.opts.ReceiveQueueCapacity)
	r.sendCh = make(chan outboundPacket, r.opts.SendQueueCapacity)
	urgentCap := r.opts.SendQueueCapacity / 4
	if urgentCap < 1 {
		urgentCap = 1
	}
	r.urgentSendCh = make(chan outboundPacket, urgentCap)
	r.ctx, r.cancel = context.WithCancel(parent)

	for workerID := 0; workerID < r.opts.ReceiveWorkers; workerID++ {
		r.wg.Add(1)
		go r.receiveLoop(workerID)
	}
	for workerID := 0; workerID < r.opts.SendWorkers; workerID++ {
		r.wg.Add(1)
		go r.sendLoop(workerID)
	}

	r.started = true
	r.logger.Info(
		"io runtime started",
		"network", r.io.Network(),
		"recv_queue", cap(r.recvCh),
		"send_queue", cap(r.sendCh),
		"backpressure", r.opts.Backpressure,
	)
	return nil
}

func (r *IORuntime) Close() error {
	if r == nil {
		return nil
	}
	ctx, cancel := context.WithTimeout(context.Background(), r.opts.ShutdownGracePeriod)
	defer cancel()
	return r.Shutdown(ctx)
}

func (r *IORuntime) Shutdown(ctx context.Context) error {
	if r == nil {
		return nil
	}

	r.mu.Lock()
	if r.closing {
		r.mu.Unlock()
		return nil
	}
	r.closing = true
	cancel := r.cancel
	started := r.started
	recvCh := r.recvCh
	sendCh := r.sendCh
	urgentSendCh := r.urgentSendCh
	r.mu.Unlock()

	if cancel != nil {
		cancel()
	}
	if started {
		if err := waitWithContext(ctx, &r.wg); err != nil {
			return err
		}
	}
	if sendCh != nil {
		close(sendCh)
	}
	if urgentSendCh != nil {
		close(urgentSendCh)
	}
	if recvCh != nil {
		close(recvCh)
	}
	if r.io != nil {
		if err := r.io.Close(); err != nil {
			return err
		}
	}

	r.mu.Lock()
	r.recvCh = nil
	r.sendCh = nil
	r.urgentSendCh = nil
	r.started = false
	r.opened = false
	r.closing = false
	r.ctx = nil
	r.cancel = nil
	r.mu.Unlock()

	r.logger.Info("io runtime stopped")
	return nil
}

func (r *IORuntime) Packets() <-chan *Packet {
	if r == nil {
		return nil
	}
	r.mu.RLock()
	defer r.mu.RUnlock()
	return r.recvCh
}

func (r *IORuntime) Errors() <-chan error {
	if r == nil {
		return nil
	}
	return r.errCh
}

func (r *IORuntime) ReceiveOnce(ctx context.Context) ([]*Packet, error) {
	if r == nil || r.io == nil || r.engine == nil {
		return nil, fmt.Errorf("io runtime not initialized")
	}
	batchIO, ok := r.io.(channel.BatchTransportIO)
	if ok {
		return r.receiveBatchOnce(ctx, batchIO)
	}
	frame, err := r.io.ReadFrame(ctx)
	if err != nil {
		return nil, err
	}
	return r.decodeFrames(ctx, []*channel.Frame{frame})
}

func (r *IORuntime) SendPacket(ctx context.Context, packet *Packet) error {
	if r == nil || r.io == nil || r.engine == nil {
		return fmt.Errorf("io runtime not initialized")
	}
	frames, err := r.engine.EmitEgressFrames(ctx, packet, r.engine.ChannelOptions().SendBatchSize)
	if err != nil {
		r.logger.Warn("transport egress emit failed", "network", r.io.Network(), "error", err)
		return err
	}
	if batchIO, ok := r.io.(channel.BatchTransportIO); ok {
		if err := batchIO.WriteFrames(ctx, frames); err != nil {
			r.logger.Warn("transport batch write frame failed", "network", r.io.Network(), "error", err)
			return err
		}
		return nil
	}
	for _, frame := range frames {
		if err := r.io.WriteFrame(ctx, frame); err != nil {
			r.logger.Warn("transport write frame failed", "network", r.io.Network(), "error", err)
			return err
		}
	}
	return nil
}

func (r *IORuntime) EnqueueSend(ctx context.Context, packet *Packet) error {
	if r == nil {
		return fmt.Errorf("nil io runtime")
	}
	if packet == nil {
		return errors.New("nil packet")
	}

	r.mu.RLock()
	sendCh := r.sendCh
	urgentSendCh := r.urgentSendCh
	mode := r.opts.Backpressure
	r.mu.RUnlock()
	if sendCh == nil {
		return fmt.Errorf("io runtime send queue is not started")
	}
	item := outboundPacket{ctx: ctx, packet: packet.Clone()}
	if shouldUseImmediateSendLane(item.packet) && urgentSendCh != nil {
		return enqueueOutbound(ctx, urgentSendCh, item, mode)
	}
	return enqueueOutbound(ctx, sendCh, item, mode)
}

func (r *IORuntime) receiveLoop(workerID int) {
	defer r.wg.Done()
	for {
		select {
		case <-r.ctx.Done():
			return
		default:
		}
		packets, err := r.ReceiveOnce(r.ctx)
		if err != nil {
			if r.ctx.Err() != nil {
				return
			}
			if isReceiveTimeoutError(err) {
				continue
			}
			if isSoftReceiveError(err) {
				r.logger.Warn("transport receive dropped", "worker", workerID, "error", err)
				continue
			}
			r.reportError(fmt.Errorf("receive loop %d: %w", workerID, err))
			time.Sleep(20 * time.Millisecond)
			continue
		}
		for _, packet := range packets {
			if err := r.offerPacket(packet); err != nil {
				r.reportError(fmt.Errorf("receive backpressure: %w", err))
			}
		}
	}
}

func (r *IORuntime) sendLoop(workerID int) {
	defer r.wg.Done()
	for {
		if first, ok := r.takeUrgentOutbound(); ok {
			if err := r.sendOne(workerID, first); err != nil {
				r.reportError(err)
			}
			continue
		}
		select {
		case <-r.ctx.Done():
			return
		case first, ok := <-r.urgentSendCh:
			if !ok {
				return
			}
			if err := r.sendOne(workerID, first); err != nil {
				r.reportError(err)
			}
		case first, ok := <-r.sendCh:
			if !ok {
				return
			}
			if err := r.sendBatch(workerID, first); err != nil {
				r.reportError(err)
			}
		}
	}
}

func (r *IORuntime) takeUrgentOutbound() (outboundPacket, bool) {
	if r == nil || r.urgentSendCh == nil {
		return outboundPacket{}, false
	}
	select {
	case item, ok := <-r.urgentSendCh:
		if !ok {
			return outboundPacket{}, false
		}
		return item, true
	default:
		return outboundPacket{}, false
	}
}

func (r *IORuntime) hasUrgentOutbound() bool {
	if r == nil || r.urgentSendCh == nil {
		return false
	}
	return len(r.urgentSendCh) > 0
}

func shouldUseImmediateSendLane(packet *Packet) bool {
	if packet == nil {
		return false
	}
	qos := DeriveQoS(packet)
	if qos.Priority > 1 {
		return false
	}
	stage := strings.TrimSpace(AttrString(packet.Attrs, AttrTunnelStage))
	if stage == "" {
		stage = strings.TrimSpace(packet.Header("X-HOS-Control-Tunnel-Stage"))
	}
	switch stage {
	case "RequestTransferOpen", "RequestTransferClose", "RequestUploadTransferOpen", "RequestUploadTransferClose", "ResponseEnd":
		return true
	default:
		return false
	}
}

func (r *IORuntime) sendBatch(workerID int, first outboundPacket) error {
	batch := []outboundPacket{first}
	maxBatch := r.engine.ChannelOptions().SendBatchSize
	if maxBatch <= 1 {
		return r.sendOne(workerID, first)
	}

	for len(batch) < maxBatch {
		if r.hasUrgentOutbound() {
			goto FLUSH
		}
		select {
		case item := <-r.sendCh:
			batch = append(batch, item)
		default:
			goto FLUSH
		}
	}

FLUSH:
	if batchIO, ok := r.io.(channel.BatchTransportIO); ok {
		frames := make([]*channel.Frame, 0, len(batch)*2)
		writeCtx := r.ctx
		if writeCtx == nil {
			writeCtx = context.Background()
		}
		for _, item := range batch {
			itemCtx := item.ctx
			if itemCtx == nil {
				itemCtx = r.ctx
			}
			if itemCtx != nil {
				if err := itemCtx.Err(); err != nil {
					r.logger.Warn("transport egress packet dropped", "worker", workerID, "error", err)
					continue
				}
			}
			produced, err := r.engine.EmitEgressFrames(itemCtx, item.packet, r.engine.ChannelOptions().SendBatchSize)
			if err != nil {
				if isSoftSendError(err) {
					r.logger.Warn("transport egress packet dropped", "worker", workerID, "error", err)
					continue
				}
				return fmt.Errorf("send loop %d emit: %w", workerID, err)
			}
			frames = append(frames, produced...)
		}
		if len(frames) == 0 {
			return nil
		}
		if err := batchIO.WriteFrames(writeCtx, frames); err != nil {
			if isSoftSendError(err) {
				r.logger.Warn("transport egress batch dropped", "worker", workerID, "error", err)
				return nil
			}
			return fmt.Errorf("send loop %d batch write: %w", workerID, err)
		}
		return nil
	}

	for _, item := range batch {
		if err := r.sendOne(workerID, item); err != nil {
			return err
		}
	}
	return nil
}

func (r *IORuntime) sendOne(workerID int, item outboundPacket) error {
	itemCtx := item.ctx
	if itemCtx == nil {
		itemCtx = r.ctx
	}
	if err := r.SendPacket(itemCtx, item.packet); err != nil {
		if isSoftSendError(err) {
			r.logger.Warn("transport egress packet dropped", "worker", workerID, "error", err)
			return nil
		}
		return fmt.Errorf("send loop %d: %w", workerID, err)
	}
	return nil
}

func (r *IORuntime) receiveBatchOnce(ctx context.Context, batchIO channel.BatchTransportIO) ([]*Packet, error) {
	maxCount := r.engine.ChannelOptions().ReceiveBatchSize
	frames, err := batchIO.ReadFrames(ctx, maxCount)
	if err != nil {
		return nil, err
	}
	return r.decodeFrames(ctx, frames)
}

func (r *IORuntime) decodeFrames(ctx context.Context, frames []*channel.Frame) ([]*Packet, error) {
	packets := make([]*Packet, 0, len(frames))
	ackGroups := make(map[string]*channel.Frame, len(frames))
	for _, frame := range frames {
		if frame == nil {
			continue
		}
		if frame.AckOnly {
			r.engine.AckEgressBatch(ackSeqs(frame))
			continue
		}
		decoded, err := r.engine.AcceptIngressFrame(ctx, frame)
		if err != nil {
			if isSoftIngressDecodeError(err) {
				r.logger.Warn("transport ingress decode dropped", "network", r.io.Network(), "error", err)
				continue
			}
			r.logger.Warn("transport receive failed", "network", r.io.Network(), "error", err)
			return packets, err
		}
		packets = append(packets, decoded...)
		if frame.Reliable {
			mergeAckGroup(ackGroups, frame)
		}
	}
	if err := r.flushAckFrames(ctx, ackGroupsToFrames(ackGroups)); err != nil {
		return packets, err
	}
	return packets, nil
}

func (r *IORuntime) flushAckFrames(ctx context.Context, frames []*channel.Frame) error {
	if len(frames) == 0 || r == nil || r.io == nil {
		return nil
	}
	if batchIO, ok := r.io.(channel.BatchTransportIO); ok {
		if err := batchIO.WriteFrames(ctx, frames); err != nil {
			return fmt.Errorf("flush ack frames: %w", err)
		}
		return nil
	}
	for _, frame := range frames {
		if frame == nil {
			continue
		}
		if err := r.io.WriteFrame(ctx, frame); err != nil {
			return fmt.Errorf("flush ack frame: %w", err)
		}
	}
	return nil
}

func ackSeqs(frame *channel.Frame) []uint64 {
	if frame == nil {
		return nil
	}
	if len(frame.AckSeqs) > 0 {
		out := make([]uint64, 0, len(frame.AckSeqs))
		seen := make(map[uint64]struct{}, len(frame.AckSeqs))
		for _, seq := range frame.AckSeqs {
			if seq == 0 {
				continue
			}
			if _, ok := seen[seq]; ok {
				continue
			}
			seen[seq] = struct{}{}
			out = append(out, seq)
		}
		return out
	}
	if frame.AckFor == 0 {
		return nil
	}
	return []uint64{frame.AckFor}
}

func mergeAckGroup(groups map[string]*channel.Frame, frame *channel.Frame) {
	if groups == nil || frame == nil || frame.Sequence == 0 {
		return
	}
	key := frame.Transport + "|" + frame.PeerAddr + "|" + frame.LocalAddr
	item := groups[key]
	if item == nil {
		groups[key] = &channel.Frame{AckOnly: true, AckSeqs: []uint64{frame.Sequence}, Transport: frame.Transport, PeerAddr: frame.PeerAddr, LocalAddr: frame.LocalAddr, Attrs: map[string]any{}}
		return
	}
	for _, seq := range item.AckSeqs {
		if seq == frame.Sequence {
			return
		}
	}
	item.AckSeqs = append(item.AckSeqs, frame.Sequence)
}

func ackGroupsToFrames(groups map[string]*channel.Frame) []*channel.Frame {
	if len(groups) == 0 {
		return nil
	}
	frames := make([]*channel.Frame, 0, len(groups))
	for _, frame := range groups {
		if frame == nil {
			continue
		}
		if len(frame.AckSeqs) == 1 {
			frame.AckFor = frame.AckSeqs[0]
		}
		frames = append(frames, frame)
	}
	return frames
}

func (r *IORuntime) offerPacket(packet *Packet) error {
	r.mu.RLock()
	recvCh := r.recvCh
	mode := r.opts.Backpressure
	ctx := r.ctx
	r.mu.RUnlock()
	if recvCh == nil {
		return fmt.Errorf("receive queue is not started")
	}
	return enqueuePacket(ctx, recvCh, packet.Clone(), mode)
}

func (r *IORuntime) reportError(err error) {
	if err == nil || isSoftSendError(err) {
		return
	}
	r.logger.Warn("io runtime loop error", "error", err)
	select {
	case r.errCh <- err:
	default:
	}
}

func enqueueOutbound(ctx context.Context, queue chan outboundPacket, item outboundPacket, mode BackpressureMode) error {
	if ctx == nil {
		ctx = context.Background()
	}
	switch mode {
	case BackpressureDropNewest:
		select {
		case queue <- item:
			return nil
		default:
			return fmt.Errorf("send queue is full")
		}
	case BackpressureDropOldest:
		for {
			select {
			case queue <- item:
				return nil
			default:
				select {
				case <-queue:
				default:
				}
			}
		}
	default:
		select {
		case queue <- item:
			return nil
		case <-ctx.Done():
			return ctx.Err()
		}
	}
}

func enqueuePacket(ctx context.Context, queue chan *Packet, item *Packet, mode BackpressureMode) error {
	if ctx == nil {
		ctx = context.Background()
	}
	switch mode {
	case BackpressureDropNewest:
		select {
		case queue <- item:
			return nil
		default:
			return fmt.Errorf("receive queue is full")
		}
	case BackpressureDropOldest:
		for {
			select {
			case queue <- item:
				return nil
			default:
				select {
				case <-queue:
				default:
				}
			}
		}
	default:
		select {
		case queue <- item:
			return nil
		case <-ctx.Done():
			return ctx.Err()
		}
	}
}

func waitWithContext(ctx context.Context, wg *sync.WaitGroup) error {
	if wg == nil {
		return nil
	}
	waitDone := make(chan struct{})
	go func() {
		defer close(waitDone)
		wg.Wait()
	}()
	select {
	case <-waitDone:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

func isReceiveTimeoutError(err error) bool {
	if err == nil {
		return false
	}
	var netErr net.Error
	return errors.As(err, &netErr) && netErr.Timeout()
}

func isSoftReceiveError(err error) bool {
	if err == nil {
		return false
	}
	if isSoftIngressDecodeError(err) {
		return true
	}
	return isReceiveTimeoutError(err)
}

func isSoftSendError(err error) bool {
	if err == nil {
		return false
	}
	if errors.Is(err, ErrAbort) || errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
		return true
	}
	msg := err.Error()
	return strings.Contains(msg, `context canceled`) ||
		strings.Contains(msg, `context deadline exceeded`) ||
		strings.Contains(msg, `filter stage "auth_filter" failed: transport aborted`) ||
		strings.Contains(msg, `egress stage "mtu_budget" failed`)
}

func isSoftIngressDecodeError(err error) bool {
	if err == nil {
		return false
	}
	if errors.Is(err, ErrUnsupportedCodec) || errors.Is(err, ErrAbort) {
		return true
	}
	msg := err.Error()
	return strings.Contains(msg, `transport unsupported codec`) ||
		strings.Contains(msg, `decode stage "codec-unknown"`) ||
		strings.Contains(msg, `filter stage "auth_filter" failed: transport aborted`) ||
		strings.Contains(msg, `context canceled`)
}
