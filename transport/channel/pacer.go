package channel

import (
	"fmt"
	"sync"
	"time"
)

const (
	defaultPacerQuantum = 1200
	attrRTPSSRC         = "rtp_ssrc"
	attrFlowKey         = "flow_key"
)

type pacerItem struct {
	frame   *Frame
	readyAt time.Time
	bytes   int
}

type pacerFlow struct {
	key     string
	weight  int
	deficit int
	queue   []*pacerItem
}

// Pacer 负责发送整形与公平调度。
//
// 设计目标：
//   - 保留优先级语义，但不允许单个流长期独占发送面。
//   - 在多路 RTP/代理并发场景下，避免“大流霸占、小流饿死”。
//   - 以 DRR（Deficit Round Robin）为基础，降低不同包长对公平性的破坏。
//
// 说明：
//   - 优先级通过 weight 转换为更大的发送量子，而不是绝对抢占。
//   - bytesBudget 在调度阶段内生生效，不再先取一批再粗暴截断。
//   - flow key 优先使用业务显式指定，其次退化到 mapping / session / RTP SSRC。
type Pacer struct {
	mu          sync.Mutex
	interval    time.Duration
	baseQuantum int
	flows       map[string]*pacerFlow
	order       []string
	nextIndex   int
}

func NewPacer(interval time.Duration) *Pacer {
	if interval <= 0 {
		interval = 2 * time.Millisecond
	}
	return &Pacer{
		interval:    interval,
		baseQuantum: defaultPacerQuantum,
		flows:       make(map[string]*pacerFlow, 64),
		order:       make([]string, 0, 64),
	}
}

func (p *Pacer) Enqueue(frame *Frame) {
	p.enqueue(frame, false)
}

// EnqueueImmediate 用于立即排入可发送队列，典型场景是超时重传或恢复序列连续性的控制帧。
func (p *Pacer) EnqueueImmediate(frame *Frame) {
	p.enqueue(frame, true)
}

func (p *Pacer) enqueue(frame *Frame, immediate bool) {
	if p == nil || frame == nil {
		return
	}

	readyAt := time.Now()
	if !immediate && frame.Deadline.IsZero() {
		readyAt = readyAt.Add(p.interval)
	}

	p.mu.Lock()
	defer p.mu.Unlock()

	key := frameFlowKey(frame)
	flow := p.flows[key]
	if flow == nil {
		flow = &pacerFlow{
			key:    key,
			weight: frameWeight(frame),
			queue:  make([]*pacerItem, 0, 16),
		}
		p.flows[key] = flow
		p.order = append(p.order, key)
	}
	if weight := frameWeight(frame); weight > flow.weight {
		flow.weight = weight
	}
	flow.queue = append(flow.queue, &pacerItem{
		frame:   cloneFrame(frame),
		readyAt: readyAt,
		bytes:   frameBytes(frame),
	})
}

// PollReady 按公平调度策略提取本轮可发送帧。
func (p *Pacer) PollReady(limit int, bytesBudget int) []*Frame {
	if p == nil {
		return nil
	}
	if limit <= 0 {
		limit = 1
	}
	if bytesBudget <= 0 {
		bytesBudget = int(^uint(0) >> 1)
	}

	p.mu.Lock()
	defer p.mu.Unlock()

	now := time.Now()
	out := make([]*Frame, 0, limit)
	totalBytes := 0
	scanned := 0
	progressInCycle := false

	for len(out) < limit && len(p.order) > 0 {
		if p.nextIndex >= len(p.order) {
			p.nextIndex = 0
		}

		key := p.order[p.nextIndex]
		p.nextIndex++
		flow := p.flows[key]
		if flow == nil || len(flow.queue) == 0 {
			p.removeFlow(key)
			if len(p.order) == 0 {
				break
			}
			continue
		}

		scanned++
		item := flow.queue[0]
		if item.readyAt.After(now) {
			if scanned >= len(p.order) {
				if !progressInCycle {
					break
				}
				scanned = 0
				progressInCycle = false
			}
			continue
		}

		quantum := p.baseQuantum * flow.weight
		if item.bytes > quantum {
			quantum = item.bytes
		}
		flow.deficit += quantum
		if item.bytes > flow.deficit {
			if scanned >= len(p.order) {
				if !progressInCycle {
					break
				}
				scanned = 0
				progressInCycle = false
			}
			continue
		}

		nextTotal := totalBytes + item.bytes
		if nextTotal > bytesBudget {
			if scanned >= len(p.order) {
				if !progressInCycle {
					break
				}
				scanned = 0
				progressInCycle = false
			}
			continue
		}

		flow.queue = flow.queue[1:]
		flow.deficit -= item.bytes
		totalBytes = nextTotal
		out = append(out, item.frame)
		progressInCycle = true
		scanned = 0

		if len(flow.queue) == 0 {
			p.removeFlow(key)
			continue
		}
		flow.weight = frameWeight(flow.queue[0].frame)
	}

	return out
}

func (p *Pacer) removeFlow(key string) {
	delete(p.flows, key)
	for index, item := range p.order {
		if item != key {
			continue
		}
		p.order = append(p.order[:index], p.order[index+1:]...)
		if index < p.nextIndex {
			p.nextIndex--
		}
		if p.nextIndex < 0 {
			p.nextIndex = 0
		}
		if p.nextIndex > len(p.order) {
			p.nextIndex = len(p.order)
		}
		return
	}
}

func frameFlowKey(frame *Frame) string {
	if frame == nil {
		return "unknown"
	}
	if frame.Attrs != nil {
		if value, ok := frame.Attrs[attrFlowKey].(string); ok && value != "" {
			return value
		}
	}
	if frame.MappingID != "" {
		return "mapping:" + frame.MappingID
	}
	if frame.SessionID != "" {
		return "session:" + frame.SessionID
	}
	if frame.Attrs != nil {
		switch value := frame.Attrs[attrRTPSSRC].(type) {
		case uint32:
			return fmt.Sprintf("rtp:%s:%d", frame.PeerAddr, value)
		case int:
			return fmt.Sprintf("rtp:%s:%d", frame.PeerAddr, value)
		case float64:
			return fmt.Sprintf("rtp:%s:%d", frame.PeerAddr, int(value))
		}
	}
	if frame.ResourceCode != "" {
		return "resource:" + frame.ResourceCode
	}
	if frame.TraceID != "" {
		return "trace:" + frame.TraceID
	}
	return fmt.Sprintf("peer:%s|codec:%s|protocol:%s", frame.PeerAddr, frame.Codec, frame.Protocol)
}

func frameWeight(frame *Frame) int {
	if frame == nil {
		return 1
	}
	switch {
	case frame.Priority <= 2:
		return 4
	case frame.Priority <= 4:
		return 3
	case frame.Priority <= 8:
		return 2
	default:
		return 1
	}
}

func frameBytes(frame *Frame) int {
	if frame == nil || len(frame.Payload) == 0 {
		return defaultPacerQuantum
	}
	return len(frame.Payload)
}

func cloneFrame(frame *Frame) *Frame {
	if frame == nil {
		return nil
	}
	out := *frame
	out.Payload = append([]byte{}, frame.Payload...)
	out.Attrs = cloneFrameAttrs(frame.Attrs)
	return &out
}

func cloneFrameAttrs(in map[string]any) map[string]any {
	if len(in) == 0 {
		return map[string]any{}
	}
	out := make(map[string]any, len(in))
	for key, value := range in {
		out[key] = value
	}
	return out
}
