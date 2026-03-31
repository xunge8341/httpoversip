package transport

import (
	"context"
	"io"
	"log/slog"
	"testing"
	"time"

	"httpoversip/transport/channel"
)

type requestScopeSoftDropIO struct{ frames int }

func (r *requestScopeSoftDropIO) Name() string                   { return "request-scope-soft-drop" }
func (r *requestScopeSoftDropIO) Network() string                { return "udp" }
func (r *requestScopeSoftDropIO) Open(ctx context.Context) error { return nil }
func (r *requestScopeSoftDropIO) ReadFrame(ctx context.Context) (*channel.Frame, error) {
	return nil, io.EOF
}
func (r *requestScopeSoftDropIO) WriteFrame(ctx context.Context, frame *channel.Frame) error {
	r.frames++
	return nil
}
func (r *requestScopeSoftDropIO) Close() error { return nil }

func TestSendBatchTreatsMTUBudgetDropAsRequestScopedFailure(t *testing.T) {
	eng := NewEngine()
	opts := eng.ChannelOptions()
	opts.Network = "udp"
	opts.MTU = 160
	opts.BoundaryAppendReserveBytes = 32
	opts.SendBatchSize = 2
	eng.SetChannelOptions(opts)
	io := &requestScopeSoftDropIO{}
	rt := NewIORuntime(eng, io, slog.Default())
	rt.ctx = context.Background()
	rt.sendCh = make(chan outboundPacket, 1)
	rt.errCh = make(chan error, 1)
	oversized := outboundPacket{ctx: context.Background(), packet: &Packet{Protocol: ProtocolRTP, Transport: "udp", Payload: make([]byte, 512), Deadline: time.Now().Add(time.Second)}}
	good := outboundPacket{ctx: context.Background(), packet: &Packet{Protocol: ProtocolRTP, Transport: "udp", Payload: []byte{0x01, 0x02, 0x03}, Deadline: time.Now().Add(time.Second)}}
	rt.sendCh <- good
	if err := rt.sendBatch(0, oversized); err != nil {
		t.Fatalf("sendBatch() error = %v", err)
	}
	if io.frames != 1 {
		t.Fatalf("frames written = %d, want 1 surviving request", io.frames)
	}
	select {
	case err := <-rt.errCh:
		t.Fatalf("unexpected runtime error report: %v", err)
	default:
	}
}
