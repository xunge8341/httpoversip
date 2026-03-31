package channel

import "time"

// EgressController 负责发送前整形。
//
// 主要职责：
//   - pacer 控速与公平调度。
//   - ARQ 重传窗口管理。
//   - 单次发送爆发量控制。
type EgressController struct {
	opts  Options
	pacer *Pacer
	arq   *ARQWindow
}

func NewEgressController(opts Options) *EgressController {
	return &EgressController{
		opts:  opts,
		pacer: NewPacer(opts.PaceInterval),
		arq:   NewARQWindow(opts.ARQWindowSize, opts.RetransmitAfter, opts.MaxInflightBytes),
	}
}

func (c *EgressController) Submit(frame *Frame) {
	if frame == nil {
		return
	}
	if frame.Reliable && !c.arq.Remember(frame) {
		return
	}
	c.pacer.Enqueue(frame)
}

func (c *EgressController) Ack(seq uint64) {
	c.arq.Ack(seq)
}

func (c *EgressController) PollReady(limit int, bytesBudget int) []*Frame {
	now := time.Now()
	retransmits := c.arq.DueRetransmit(now, limit)
	for _, frame := range retransmits {
		if frame == nil {
			continue
		}
		if frame.Priority > 2 {
			frame.Priority = 2
		}
		c.pacer.EnqueueImmediate(frame)
	}
	frames := c.pacer.PollReady(limit, bytesBudget)
	for _, frame := range frames {
		if frame == nil || !frame.Reliable {
			continue
		}
		c.arq.MarkSent(frame.Sequence, now)
	}
	return frames
}
