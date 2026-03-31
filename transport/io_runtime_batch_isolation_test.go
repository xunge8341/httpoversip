package transport

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"testing"
	"time"

	"httpoversip/transport/channel"
)

type batchIsolationIO struct {
	writeCtxErr error
	frames      int
}

func (b *batchIsolationIO) Name() string                                               { return "batch-isolation" }
func (b *batchIsolationIO) Network() string                                            { return "udp" }
func (b *batchIsolationIO) Open(ctx context.Context) error                             { return nil }
func (b *batchIsolationIO) ReadFrame(ctx context.Context) (*channel.Frame, error)      { return nil, io.EOF }
func (b *batchIsolationIO) WriteFrame(ctx context.Context, frame *channel.Frame) error { return nil }
func (b *batchIsolationIO) Close() error                                               { return nil }
func (b *batchIsolationIO) ReadFrames(ctx context.Context, maxCount int) ([]*channel.Frame, error) {
	return nil, io.EOF
}
func (b *batchIsolationIO) WriteFrames(ctx context.Context, frames []*channel.Frame) error {
	b.writeCtxErr = ctx.Err()
	b.frames = len(frames)
	if b.writeCtxErr != nil {
		return b.writeCtxErr
	}
	return nil
}

func TestSendBatchDoesNotUseCanceledRequestContextForBatchWrite(t *testing.T) {
	eng := NewEngine()
	opts := eng.ChannelOptions()
	opts.Network = "udp"
	opts.SendBatchSize = 2
	eng.SetChannelOptions(opts)
	io := &batchIsolationIO{}
	rt := NewIORuntime(eng, io, slog.Default())
	rt.ctx = context.Background()
	rt.sendCh = make(chan outboundPacket, 1)

	canceled, cancel := context.WithCancel(context.Background())
	cancel()
	rt.sendCh <- outboundPacket{ctx: canceled, packet: &Packet{Protocol: ProtocolRTP, Transport: "udp", RawFrame: []byte{0x01}, Deadline: time.Now()}}

	if err := rt.sendBatch(0, outboundPacket{ctx: context.Background(), packet: &Packet{Protocol: ProtocolRTP, Transport: "udp", RawFrame: []byte{0x02}, Deadline: time.Now()}}); err != nil {
		t.Fatalf("sendBatch() error = %v", err)
	}
	if io.writeCtxErr != nil {
		t.Fatalf("WriteFrames used canceled context: %v", io.writeCtxErr)
	}
	if io.frames == 0 {
		t.Fatal("expected at least one emitted frame")
	}
}

func TestReportErrorIgnoresSoftSendErrors(t *testing.T) {
	rt := NewIORuntime(NewEngine(), &batchIsolationIO{}, slog.Default())
	rt.errCh = make(chan error, 1)
	rt.reportError(context.DeadlineExceeded)
	rt.reportError(errors.New(`filter stage "auth_filter" failed: transport aborted: invalid auth token`))
	select {
	case err := <-rt.errCh:
		t.Fatalf("expected no reported soft error, got %v", err)
	default:
	}
}
