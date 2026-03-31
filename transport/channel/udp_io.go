package channel

import (
	"context"
	"fmt"
	"log/slog"
	"net"
	"sync"
	"time"

	"httpoversip/transport/buffer"
)

type UDPAdapter struct {
	opts          Options
	allocator     buffer.Allocator
	logger        *slog.Logger
	mu            sync.Mutex
	conn          net.PacketConn
	remote        net.Addr
	writeSequence uint64
	readSequence  uint64
}

func NewUDPAdapter(opts Options, allocator buffer.Allocator, logger *slog.Logger) *UDPAdapter {
	if allocator == nil {
		allocator = buffer.NewPoolAllocator()
	}
	return &UDPAdapter{
		opts:      opts,
		allocator: allocator,
		logger:    logger,
	}
}

func (a *UDPAdapter) Name() string {
	return "udp-adapter"
}

func (a *UDPAdapter) Network() string {
	return "udp"
}

func (a *UDPAdapter) Open(ctx context.Context) error {
	a.mu.Lock()
	defer a.mu.Unlock()

	if a.conn != nil {
		return nil
	}

	listenAddr := a.opts.ListenAddress
	if listenAddr == "" {
		listenAddr = ":0"
	}

	conn, err := (&net.ListenConfig{}).ListenPacket(ctx, "udp", listenAddr)
	if err != nil {
		return fmt.Errorf("open udp packet conn: %w", err)
	}

	if udpConn, ok := conn.(*net.UDPConn); ok {
		_ = udpConn.SetReadBuffer(a.opts.ReadBufferSize)
		_ = udpConn.SetWriteBuffer(a.opts.WriteBufferSize)
	}

	a.conn = conn
	if a.opts.RemoteAddress != "" {
		remote, err := net.ResolveUDPAddr("udp", a.opts.RemoteAddress)
		if err != nil {
			_ = conn.Close()
			a.conn = nil
			return fmt.Errorf("resolve udp remote address: %w", err)
		}
		a.remote = remote
	}

	if a.logger != nil {
		a.logger.Info(
			"udp channel opened",
			"listen", listenAddr,
			"remote", a.opts.RemoteAddress,
			"mtu", a.opts.MTU,
			"recv_batch", a.opts.ReceiveBatchSize,
			"send_batch", a.opts.SendBatchSize,
		)
	}

	return nil
}

func (a *UDPAdapter) ReadFrame(ctx context.Context) (*Frame, error) {
	frames, err := a.ReadFrames(ctx, 1)
	if err != nil {
		return nil, err
	}
	if len(frames) == 0 {
		return nil, fmt.Errorf("udp read returned no frame")
	}
	return frames[0], nil
}

func (a *UDPAdapter) ReadFrames(ctx context.Context, maxCount int) ([]*Frame, error) {
	conn, err := a.packetConn()
	if err != nil {
		return nil, err
	}
	if maxCount <= 0 {
		maxCount = a.opts.ReceiveBatchSize
	}
	if maxCount <= 0 {
		maxCount = 1
	}

	frames := make([]*Frame, 0, maxCount)
	for index := 0; index < maxCount; index++ {
		deadline := time.Time{}
		if value, ok := ctx.Deadline(); ok {
			deadline = value
		} else if index > 0 {
			deadline = time.Now()
		}
		_ = conn.SetReadDeadline(deadline)

		raw := make([]byte, a.readSize())
		n, addr, readErr := conn.ReadFrom(raw)
		if readErr != nil {
			if len(frames) > 0 && isTimeout(readErr) {
				break
			}
			return nil, readErr
		}

		frame, buildErr := a.buildFrame(conn, addr, raw[:n])
		if buildErr != nil {
			return nil, buildErr
		}
		frames = append(frames, frame)
	}

	return frames, nil
}

func (a *UDPAdapter) WriteFrame(ctx context.Context, frame *Frame) error {
	return a.WriteFrames(ctx, []*Frame{frame})
}

func (a *UDPAdapter) WriteFrames(ctx context.Context, frames []*Frame) error {
	conn, err := a.packetConn()
	if err != nil {
		return err
	}

	for _, frame := range frames {
		if frame == nil {
			continue
		}

		addr, resolveErr := a.resolveWriteAddr(frame)
		if resolveErr != nil {
			return resolveErr
		}
		if addr == nil {
			return fmt.Errorf("udp adapter has no remote address")
		}

		if deadline, ok := ctx.Deadline(); ok {
			_ = conn.SetWriteDeadline(deadline)
		} else {
			_ = conn.SetWriteDeadline(time.Time{})
		}

		if frame.Sequence == 0 {
			frame.Sequence = a.nextWriteSequence()
		}

		payload := frame.Payload
		if encoded, ok := marshalControlFrame(frame); ok {
			payload = encoded
		}

		if budget := a.writePayloadBudget(); budget > 0 && len(payload) > budget {
			return fmt.Errorf("udp payload exceeds mtu budget: size=%d budget=%d mtu=%d reserve=%d", len(payload), budget, a.opts.MTU, maxIntUDP(a.opts.BoundaryAppendReserveBytes, 0))
		}
		if _, writeErr := conn.WriteTo(payload, addr); writeErr != nil {
			return fmt.Errorf("udp write frame: %w", writeErr)
		}
	}

	return nil
}

func (a *UDPAdapter) Close() error {
	a.mu.Lock()
	defer a.mu.Unlock()

	if a.conn == nil {
		return nil
	}

	err := a.conn.Close()
	a.conn = nil
	a.remote = nil
	return err
}

func (a *UDPAdapter) packetConn() (net.PacketConn, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.conn == nil {
		return nil, fmt.Errorf("udp adapter is not open")
	}
	return a.conn, nil
}

func (a *UDPAdapter) buildFrame(conn net.PacketConn, addr net.Addr, payload []byte) (*Frame, error) {
	sequence := a.nextReadSequence()
	if control, ok, err := unmarshalControlFrame(payload); ok {
		if err != nil {
			return nil, err
		}
		control.Sequence = sequence
		control.CreatedAt = time.Now()
		control.Transport = "udp"
		if control.Attrs == nil {
			control.Attrs = map[string]any{}
		}
		if addr != nil {
			control.PeerAddr = addr.String()
		}
		if local := conn.LocalAddr(); local != nil {
			control.LocalAddr = local.String()
		}
		return control, nil
	}

	frame := &Frame{
		Sequence:  sequence,
		CreatedAt: time.Now(),
		Payload:   append([]byte{}, payload...),
		Transport: "udp",
		Attrs:     map[string]any{},
	}
	if addr != nil {
		frame.PeerAddr = addr.String()
	}
	if local := conn.LocalAddr(); local != nil {
		frame.LocalAddr = local.String()
	}
	return frame, nil
}

func (a *UDPAdapter) resolveWriteAddr(frame *Frame) (net.Addr, error) {
	a.mu.Lock()
	remote := a.remote
	a.mu.Unlock()

	if frame != nil && frame.PeerAddr != "" {
		resolved, err := net.ResolveUDPAddr("udp", frame.PeerAddr)
		if err != nil {
			return nil, fmt.Errorf("resolve frame peer addr: %w", err)
		}
		return resolved, nil
	}
	return remote, nil
}

func (a *UDPAdapter) nextWriteSequence() uint64 {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.writeSequence++
	return a.writeSequence
}

func (a *UDPAdapter) nextReadSequence() uint64 {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.readSequence++
	return a.readSequence
}

func (a *UDPAdapter) readSize() int {
	if a.opts.MTU > 0 {
		return a.opts.MTU
	}
	return 1500
}

func (a *UDPAdapter) writePayloadBudget() int {
	if a.opts.MTU <= 28 {
		return 0
	}
	budget := a.opts.MTU - 28
	if a.opts.BoundaryAppendReserveBytes > 0 {
		budget -= a.opts.BoundaryAppendReserveBytes
	}
	if budget < 0 {
		return 0
	}
	return budget
}

func maxIntUDP(a, b int) int {
	if a > b {
		return a
	}
	return b
}

func isTimeout(err error) bool {
	timeout, ok := err.(interface{ Timeout() bool })
	return ok && timeout.Timeout()
}
