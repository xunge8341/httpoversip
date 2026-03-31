package filetransfer

import (
	"context"
	"fmt"
	"io"
	"net"
	"sync"
	"time"

	"httpoversip/transport/rtpfile"
)

type PacketReceiveEvent struct {
	SequenceNo     uint32
	Offset         uint64
	PayloadLength  int
	Flags          uint8
	ExpectedOffset uint64
	PendingDepth   int
}

// PacketReceiveObserver is called synchronously after a packet is decoded and buffered.
type PacketReceiveObserver func(PacketReceiveEvent)

type Receiver struct {
	conn             *net.UDPConn
	listenIP         string
	port             int
	pool             *MemoryRTPPortPool
	expectedOffset   uint64
	pending          map[uint64]rtpfile.Packet
	firstDataTimeout time.Duration
	idleTimeout      time.Duration
	firstDataOnce    sync.Once
	onFirstData      func()
	onEnd            func()
	onPacketReceived PacketReceiveObserver
}

func NewReceiver(listenIP string, pool *MemoryRTPPortPool, transferID string, firstDataTimeout, idleTimeout time.Duration) (*Receiver, error) {
	if pool == nil {
		return nil, fmt.Errorf("nil rtp port pool")
	}
	port, err := pool.Acquire()
	if err != nil {
		return nil, err
	}
	addr, err := net.ResolveUDPAddr("udp", net.JoinHostPort(listenIP, fmt.Sprintf("%d", port)))
	if err != nil {
		pool.Release(port)
		return nil, err
	}
	conn, err := net.ListenUDP("udp", addr)
	if err != nil {
		pool.Release(port)
		return nil, err
	}
	return &Receiver{conn: conn, listenIP: listenIP, port: port, pool: pool, pending: map[uint64]rtpfile.Packet{}, firstDataTimeout: firstDataTimeout, idleTimeout: idleTimeout}, nil
}

func (r *Receiver) ListenIP() string                           { return r.listenIP }
func (r *Receiver) Port() int                                  { return r.port }
func (r *Receiver) SetFirstDataCallback(fn func())             { r.onFirstData = fn }
func (r *Receiver) SetEndCallback(fn func())                   { r.onEnd = fn }
func (r *Receiver) SetPacketObserver(fn PacketReceiveObserver) { r.onPacketReceived = fn }

func (r *Receiver) Close() error {
	if r == nil {
		return nil
	}
	if r.pool != nil && r.port > 0 {
		r.pool.Release(r.port)
	}
	if r.conn != nil {
		return r.conn.Close()
	}
	return nil
}

func (r *Receiver) CopyToWriter(ctx context.Context, dst io.Writer) (int64, error) {
	if r == nil || r.conn == nil {
		return 0, fmt.Errorf("nil receiver")
	}
	var total int64
	buf := make([]byte, 64*1024)
	seenFirst := false

	for {
		if err := ctx.Err(); err != nil {
			return total, err
		}
		deadline := r.firstDataTimeout
		if seenFirst {
			deadline = r.idleTimeout
		}
		if deadline > 0 {
			_ = r.conn.SetReadDeadline(time.Now().Add(deadline))
		}
		n, _, err := r.conn.ReadFromUDP(buf)
		if err != nil {
			if ne, ok := err.(net.Error); ok && ne.Timeout() {
				if !seenFirst {
					return total, fmt.Errorf("first_data_timeout")
				}
				return total, fmt.Errorf("rtp_idle_timeout")
			}
			return total, err
		}
		packet, err := rtpfile.UnmarshalPacket(buf[:n])
		if err != nil {
			return total, fmt.Errorf("rtp_packet_decode_failed: %w", err)
		}
		if !seenFirst {
			seenFirst = true
			r.firstDataOnce.Do(func() {
				if r.onFirstData != nil {
					r.onFirstData()
				}
			})
		}
		r.pending[packet.Offset] = packet
		if r.onPacketReceived != nil {
			r.onPacketReceived(PacketReceiveEvent{SequenceNo: packet.SequenceNo, Offset: packet.Offset, PayloadLength: len(packet.Payload), Flags: packet.Flags, ExpectedOffset: r.expectedOffset, PendingDepth: len(r.pending)})
		}
		for {
			next, ok := r.pending[r.expectedOffset]
			if !ok {
				break
			}
			delete(r.pending, r.expectedOffset)
			if len(next.Payload) > 0 {
				written, err := dst.Write(next.Payload)
				total += int64(written)
				if err != nil {
					return total, err
				}
				r.expectedOffset += uint64(len(next.Payload))
			}
			if next.Flags&rtpfile.FlagEnd != 0 {
				if r.onEnd != nil {
					r.onEnd()
				}
				return total, nil
			}
		}
	}
}
