package domain

type Transport struct {
	DefaultResponseMode            ResponseMode `json:"default_response_mode"`
	DownloadTotalBitrateBPS        int64        `json:"download_total_bitrate_bps"`
	DownloadSingleBitrateBPS       int64        `json:"download_single_bitrate_bps"`
	DownloadMaxParallelPerDevice   int          `json:"download_max_parallel_per_device"`
	DownloadMaxSegmentParallel     int          `json:"download_max_segment_parallel"`
	DownloadPerTransferWindowBytes int64        `json:"download_per_transfer_window_bytes,omitempty"`
	DownloadPerDeviceWindowBytes   int64        `json:"download_per_device_window_bytes,omitempty"`
	DownloadRateShapeBPS           int64        `json:"download_rate_shape_bps,omitempty"`
	PlaybackTotalBitrateBPS        int64        `json:"playback_total_bitrate_bps,omitempty"`
	PlaybackSingleBitrateBPS       int64        `json:"playback_single_bitrate_bps,omitempty"`
	PlaybackMaxParallelPerDevice   int          `json:"playback_max_parallel_per_device"`
	PlaybackPerTransferWindowBytes int64        `json:"playback_per_transfer_window_bytes,omitempty"`
	PlaybackPerDeviceWindowBytes   int64        `json:"playback_per_device_window_bytes,omitempty"`
	PlaybackRateShapeBPS           int64        `json:"playback_rate_shape_bps,omitempty"`
	PlaybackJitterBufferMS         int          `json:"playback_jitter_buffer_ms"`
	PlaybackGapTimeoutMS           int          `json:"playback_gap_timeout_ms"`
	PlaybackReorderWindow          int          `json:"playback_reorder_window"`
	SecureBoundary                 bool         `json:"secure_boundary"`
	BoundaryAppendReserveBytes     int          `json:"boundary_append_reserve_bytes,omitempty"`
	IgnoreLoopbackPlaceholder      bool         `json:"ignore_loopback_placeholder"`
}
