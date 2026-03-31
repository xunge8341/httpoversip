package channel

import (
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net"
	"strings"
	"sync"
	"time"

	"httpoversip/transport/buffer"
)

type TCPAdapter struct {
	opts          Options
	allocator     buffer.Allocator
	logger        *slog.Logger
	mu            sync.RWMutex
	listener      net.Listener
	conn          net.Conn
	connCh        chan net.Conn
	closed        chan struct{}
	writeSequence uint64
	readSequence  uint64
}

func NewTCPAdapter(opts Options, allocator buffer.Allocator, logger *slog.Logger) *TCPAdapter {
	if allocator == nil {
		allocator = buffer.NewPoolAllocator()
	}
	return &TCPAdapter{
		opts:      opts,
		allocator: allocator,
		logger:    logger,
		connCh:    make(chan net.Conn, 1),
		closed:    make(chan struct{}),
	}
}

func (a *TCPAdapter) Name() string    { return "tcp-adapter" }
func (a *TCPAdapter) Network() string { return "tcp" }

func (a *TCPAdapter) Open(ctx context.Context) error {
	a.mu.Lock()
	defer a.mu.Unlock()

	if a.conn != nil || a.listener != nil {
		return nil
	}

	if a.opts.RemoteAddress != "" {
		dialer := &net.Dialer{KeepAlive: 30 * time.Second}
		conn, err := dialer.DialContext(ctx, "tcp", a.opts.RemoteAddress)
		if err != nil {
			return fmt.Errorf("dial tcp remote: %w", err)
		}
		a.configureConn(conn)
		a.conn = conn
		if a.logger != nil {
			a.logger.Info("tcp channel connected", "remote", a.opts.RemoteAddress)
		}
		return nil
	}

	listenAddr := a.opts.ListenAddress
	if listenAddr == "" {
		listenAddr = ":0"
	}
	listener, err := (&net.ListenConfig{}).Listen(ctx, "tcp", listenAddr)
	if err != nil {
		return fmt.Errorf("listen tcp: %w", err)
	}
	if tcpListener, ok := listener.(*net.TCPListener); ok {
		_ = tcpListener.SetDeadline(time.Time{})
	}
	a.listener = listener
	go a.acceptLoop(listener)
	if a.logger != nil {
		a.logger.Info("tcp channel listening", "listen", listenAddr)
	}
	return nil
}

func (a *TCPAdapter) ReadFrame(ctx context.Context) (*Frame, error) {
	frames, err := a.ReadFrames(ctx, 1)
	if err != nil {
		return nil, err
	}
	if len(frames) == 0 {
		return nil, fmt.Errorf("tcp read returned no frame")
	}
	return frames[0], nil
}

func (a *TCPAdapter) ReadFrames(ctx context.Context, maxCount int) ([]*Frame, error) {
	conn, err := a.getConn(ctx)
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
		if deadline, ok := ctx.Deadline(); ok {
			_ = conn.SetReadDeadline(deadline)
		} else if index > 0 {
			_ = conn.SetReadDeadline(time.Now())
		} else {
			_ = conn.SetReadDeadline(time.Time{})
		}

		frame, readErr := a.readOneFrame(conn)
		if readErr != nil {
			a.invalidateConn(conn)
			if len(frames) > 0 && isTimeout(readErr) {
				break
			}
			return nil, readErr
		}
		frames = append(frames, frame)
	}
	return frames, nil
}

func (a *TCPAdapter) WriteFrame(ctx context.Context, frame *Frame) error {
	return a.WriteFrames(ctx, []*Frame{frame})
}

func (a *TCPAdapter) WriteFrames(ctx context.Context, frames []*Frame) error {
	conn, err := a.getConn(ctx)
	if err != nil {
		return err
	}

	for _, frame := range frames {
		if frame == nil {
			continue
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

		lengthBuf := make([]byte, 4)
		binary.BigEndian.PutUint32(lengthBuf, uint32(len(payload)))
		if _, err := conn.Write(lengthBuf); err != nil {
			a.invalidateConn(conn)
			return fmt.Errorf("write tcp frame length: %w", err)
		}
		if _, err := conn.Write(payload); err != nil {
			a.invalidateConn(conn)
			return fmt.Errorf("write tcp frame payload: %w", err)
		}
	}
	return nil
}

func (a *TCPAdapter) Close() error {
	a.mu.Lock()
	defer a.mu.Unlock()

	select {
	case <-a.closed:
	default:
		close(a.closed)
	}

	var errs []error
	if a.conn != nil {
		if err := a.conn.Close(); err != nil {
			errs = append(errs, err)
		}
		a.conn = nil
	}
	if a.listener != nil {
		if err := a.listener.Close(); err != nil {
			errs = append(errs, err)
		}
		a.listener = nil
	}
	return errors.Join(errs...)
}

func (a *TCPAdapter) acceptLoop(listener net.Listener) {
	for {
		conn, err := listener.Accept()
		if err != nil {
			select {
			case <-a.closed:
				return
			default:
			}
			if a.logger != nil {
				a.logger.Warn("tcp accept failed", "error", err)
			}
			return
		}

		a.mu.Lock()
		if a.conn != nil {
			_ = a.conn.Close()
		}
		a.configureConn(conn)
		a.conn = conn
		a.mu.Unlock()

		select {
		case a.connCh <- conn:
		default:
		}

		if a.logger != nil {
			a.logger.Info("tcp channel accepted connection", "remote", conn.RemoteAddr().String())
		}
	}
}

func (a *TCPAdapter) getConn(ctx context.Context) (net.Conn, error) {
	a.mu.RLock()
	conn := a.conn
	connCh := a.connCh
	closed := a.closed
	remote := a.opts.RemoteAddress
	a.mu.RUnlock()

	if conn != nil {
		return conn, nil
	}
	if strings.TrimSpace(remote) != "" {
		dialer := &net.Dialer{KeepAlive: 30 * time.Second}
		conn, err := dialer.DialContext(ctx, "tcp", remote)
		if err != nil {
			return nil, fmt.Errorf("redial tcp remote: %w", err)
		}
		a.configureConn(conn)
		a.mu.Lock()
		a.conn = conn
		a.mu.Unlock()
		return conn, nil
	}

	select {
	case conn = <-connCh:
		return conn, nil
	case <-closed:
		return nil, fmt.Errorf("tcp adapter is closed")
	case <-ctx.Done():
		return nil, ctx.Err()
	}
}

func (a *TCPAdapter) readOneFrame(conn net.Conn) (*Frame, error) {
	lengthBuf := make([]byte, 4)
	if _, err := io.ReadFull(conn, lengthBuf); err != nil {
		return nil, err
	}
	length := int(binary.BigEndian.Uint32(lengthBuf))
	if length < 0 || length > a.readSize() {
		return nil, fmt.Errorf("tcp frame length %d exceeds limit %d", length, a.readSize())
	}

	buf := a.allocator.Allocate(length)
	defer buf.Release()
	payload := make([]byte, length)
	if _, err := io.ReadFull(conn, payload); err != nil {
		return nil, err
	}
	_, _ = buf.Write(payload)

	payloadCopy := append([]byte{}, buf.Bytes()...)
	sequence := a.nextReadSequence()
	if control, ok, err := unmarshalControlFrame(payloadCopy); ok {
		if err != nil {
			return nil, err
		}
		control.Sequence = sequence
		control.CreatedAt = time.Now()
		control.Transport = "tcp"
		if control.Attrs == nil {
			control.Attrs = map[string]any{}
		}
		if local := conn.LocalAddr(); local != nil {
			control.LocalAddr = local.String()
		}
		if remote := conn.RemoteAddr(); remote != nil {
			control.PeerAddr = remote.String()
		}
		return control, nil
	}

	frame := &Frame{
		Sequence:  sequence,
		CreatedAt: time.Now(),
		Payload:   payloadCopy,
		Transport: "tcp",
		Attrs:     map[string]any{},
	}
	if local := conn.LocalAddr(); local != nil {
		frame.LocalAddr = local.String()
	}
	if remote := conn.RemoteAddr(); remote != nil {
		frame.PeerAddr = remote.String()
	}
	return frame, nil
}

func (a *TCPAdapter) configureConn(conn net.Conn) {
	if conn == nil {
		return
	}
	if tcpConn, ok := conn.(*net.TCPConn); ok {
		_ = tcpConn.SetKeepAlive(true)
		_ = tcpConn.SetKeepAlivePeriod(30 * time.Second)
	}
}

func (a *TCPAdapter) invalidateConn(conn net.Conn) {
	if conn == nil {
		return
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.conn == conn {
		_ = a.conn.Close()
		a.conn = nil
	}
}

func (a *TCPAdapter) nextWriteSequence() uint64 {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.writeSequence++
	return a.writeSequence
}

func (a *TCPAdapter) nextReadSequence() uint64 {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.readSequence++
	return a.readSequence
}

func (a *TCPAdapter) readSize() int {
	if a.opts.ReadBufferSize > 0 {
		return a.opts.ReadBufferSize
	}
	if a.opts.MTU > 0 {
		return a.opts.MTU * 4
	}
	return 64 * 1024
}
