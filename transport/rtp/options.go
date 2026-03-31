package rtp

import "time"

// Options 是 RTP 链路的唯一运行时配置真源。
//
// 目标：
//   - 让 RTP 乱序、抖动、流装配、空闲回收的预算集中管理。
//   - 不再把相关阈值散落在 codec、runtime、ops 多处。
type Options struct {
	ClockRate            uint32
	ReorderWindow        int
	JitterBuffer         time.Duration
	GapTimeout           time.Duration
	IdleStreamTimeout    time.Duration
	MaxUnitsPerStream    int
	MaxPacketsPerPoll    int
	MaxParallelPerSource int
}

func DefaultOptions() Options {
	return Options{
		ClockRate:            90000,
		ReorderWindow:        256,
		JitterBuffer:         100 * time.Millisecond,
		GapTimeout:           200 * time.Millisecond,
		IdleStreamTimeout:    30 * time.Second,
		MaxUnitsPerStream:    256,
		MaxPacketsPerPoll:    64,
		MaxParallelPerSource: 2,
	}
}

func NormalizeOptions(options Options) Options {
	defaults := DefaultOptions()
	if options.ClockRate == 0 {
		options.ClockRate = defaults.ClockRate
	}
	if options.ReorderWindow <= 0 {
		options.ReorderWindow = defaults.ReorderWindow
	}
	if options.JitterBuffer <= 0 {
		options.JitterBuffer = defaults.JitterBuffer
	}
	if options.GapTimeout <= 0 {
		options.GapTimeout = defaults.GapTimeout
	}
	if options.IdleStreamTimeout <= 0 {
		options.IdleStreamTimeout = defaults.IdleStreamTimeout
	}
	if options.MaxUnitsPerStream <= 0 {
		options.MaxUnitsPerStream = defaults.MaxUnitsPerStream
	}
	if options.MaxPacketsPerPoll <= 0 {
		options.MaxPacketsPerPoll = defaults.MaxPacketsPerPoll
	}
	if options.MaxParallelPerSource <= 0 {
		options.MaxParallelPerSource = defaults.MaxParallelPerSource
	}
	return options
}
