package channel

import "time"

// Options 是 channel 链的唯一配置真源。
//
// 说明：
//   - ReceiveBatchSize / SendBatchSize 用于批量收发，优先服务高吞吐场景。
//   - MaxBurstBytes 用于约束单次 egress 爆发量，避免发送侧长期霸占调度。
type Options struct {
	PaceInterval               time.Duration
	ARQWindowSize              int
	MaxInflightBytes           int
	RetransmitAfter            time.Duration
	ReorderWindowSize          int
	ReorderWait                time.Duration
	Network                    string
	ListenAddress              string
	RemoteAddress              string
	ReadBufferSize             int
	WriteBufferSize            int
	MTU                        int
	ReceiveBatchSize           int
	SendBatchSize              int
	MaxBurstBytes              int
	BoundaryAppendReserveBytes int
}

func DefaultOptions() Options {
	return Options{
		PaceInterval:               2 * time.Millisecond,
		ARQWindowSize:              1024,
		MaxInflightBytes:           4 * 1024 * 1024,
		RetransmitAfter:            80 * time.Millisecond,
		ReorderWindowSize:          2048,
		ReorderWait:                30 * time.Millisecond,
		Network:                    "udp",
		ReadBufferSize:             2 * 1024 * 1024,
		WriteBufferSize:            2 * 1024 * 1024,
		MTU:                        1500,
		ReceiveBatchSize:           16,
		SendBatchSize:              16,
		MaxBurstBytes:              512 * 1024,
		BoundaryAppendReserveBytes: 0,
	}
}
