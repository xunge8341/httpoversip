package channel

import (
	"time"

	"httpoversip/transport/udp"
)

// IngressController 负责收包治理。
// 它处理：
// - UDP 乱序缓存
// - 超时跳洞
// - 确认帧生成基础
type IngressController struct {
	opts    Options
	reorder *udp.ReorderBuffer
}

// NewIngressController 创建入口控制器。
func NewIngressController(opts Options) *IngressController {
	return &IngressController{
		opts: opts,
		reorder: udp.NewReorderBuffer(
			uint64(opts.ReorderWindowSize),
			opts.ReorderWait,
		),
	}
}

// Push 推入一个新到达帧，并返回按序可交付帧。
func (c *IngressController) Push(frame *Frame) []*Frame {
	if frame == nil {
		return nil
	}
	out := c.reorder.Accept(frame.Sequence, frame, time.Now())
	frames := make([]*Frame, 0, len(out))
	for _, item := range out {
		if f, ok := item.(*Frame); ok {
			frames = append(frames, f)
		}
	}
	return frames
}

func (c *IngressController) Options() Options {
	if c == nil {
		return DefaultOptions()
	}
	return c.opts
}
