package channel

import "context"

// TransportIO 是 channel 层的统一真实 IO 适配接口。
//
// 约束：
//   - UDP/TCP 都必须实现同一套行为语义。
//   - 调用方只依赖接口，不分叉到具体实现。
type TransportIO interface {
	Name() string
	Network() string
	Open(ctx context.Context) error
	ReadFrame(ctx context.Context) (*Frame, error)
	WriteFrame(ctx context.Context, frame *Frame) error
	Close() error
}

// BatchTransportIO 提供批量收发能力。
//
// channel 主链与 io_runtime 会优先探测这一能力，
// 在高并发和高吞吐场景下降低调度与系统调用开销。
type BatchTransportIO interface {
	TransportIO
	ReadFrames(ctx context.Context, maxCount int) ([]*Frame, error)
	WriteFrames(ctx context.Context, frames []*Frame) error
}
