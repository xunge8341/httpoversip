package budget

import (
	"context"
	"fmt"
	"sort"
	"strings"
	"sync"
	"time"

	"httpoversip/gateway/domain"
)

type Category string

const (
	CategoryDownload Category = "download"
	CategoryPlayback Category = "playback"
)

type ReservationSpec struct {
	Category            Category
	DeviceID, MappingID string
	BitrateBPS          int64
	Segments            int
	Owner               string
}

type WindowSpec struct {
	Category   Category
	DeviceID   string
	TransferID string
	Bytes      int64
}

type Reservation struct {
	ID        string    `json:"id"`
	Category  Category  `json:"category"`
	DeviceID  string    `json:"device_id,omitempty"`
	MappingID string    `json:"mapping_id,omitempty"`
	Bitrate   int64     `json:"bitrate_bps"`
	Segments  int       `json:"segments"`
	Owner     string    `json:"owner,omitempty"`
	CreatedAt time.Time `json:"created_at"`
}

type Snapshot struct {
	DownloadTotalBitrateBPS         int64         `json:"download_total_bitrate_bps"`
	DownloadSingleBitrateBPS        int64         `json:"download_single_bitrate_bps"`
	DownloadMaxParallelPerDevice    int           `json:"download_max_parallel_per_device"`
	DownloadMaxSegmentParallel      int           `json:"download_max_segment_parallel"`
	DownloadPerTransferWindowBytes  int64         `json:"download_per_transfer_window_bytes"`
	DownloadPerDeviceWindowBytes    int64         `json:"download_per_device_window_bytes"`
	DownloadRateShapeBPS            int64         `json:"download_rate_shape_bps"`
	PlaybackTotalBitrateBPS         int64         `json:"playback_total_bitrate_bps"`
	PlaybackSingleBitrateBPS        int64         `json:"playback_single_bitrate_bps"`
	PlaybackMaxParallelPerDevice    int           `json:"playback_max_parallel_per_device"`
	PlaybackPerTransferWindowBytes  int64         `json:"playback_per_transfer_window_bytes"`
	PlaybackPerDeviceWindowBytes    int64         `json:"playback_per_device_window_bytes"`
	PlaybackRateShapeBPS            int64         `json:"playback_rate_shape_bps"`
	ActiveDownloadBitrateBPS        int64         `json:"active_download_bitrate_bps"`
	ActivePlaybackBitrateBPS        int64         `json:"active_playback_bitrate_bps"`
	ActivePlaybackCount             int           `json:"active_playback_count"`
	ActiveDownloadWindowBytes       int64         `json:"active_download_window_bytes"`
	ActivePlaybackWindowBytes       int64         `json:"active_playback_window_bytes"`
	ActiveDownloadDeviceWindowBytes int64         `json:"active_download_device_window_bytes"`
	ActivePlaybackDeviceWindowBytes int64         `json:"active_playback_device_window_bytes"`
	DownloadReservations            []Reservation `json:"download_reservations"`
	PlaybackReservations            []Reservation `json:"playback_reservations"`
}

type Manager struct {
	mu                 sync.Mutex
	limits             domain.Transport
	nextID             uint64
	reservations       map[string]Reservation
	totalBitrate       map[Category]int64
	deviceReservations map[string]int
	transferInflight   map[string]int64
	deviceInflight     map[string]int64
	categoryNextAllow  map[Category]time.Time
	windowSignal       chan struct{}
}

func NewManager(limits domain.Transport) *Manager {
	m := &Manager{
		reservations:       map[string]Reservation{},
		totalBitrate:       map[Category]int64{},
		deviceReservations: map[string]int{},
		transferInflight:   map[string]int64{},
		deviceInflight:     map[string]int64{},
		categoryNextAllow:  map[Category]time.Time{},
		windowSignal:       make(chan struct{}, 1),
	}
	m.UpdateLimits(limits)
	return m
}

func (m *Manager) UpdateLimits(limits domain.Transport) {
	if m == nil {
		return
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	m.limits = normalizeLimits(limits)
	m.notifyWindowWaitersLocked()
}

func (m *Manager) Acquire(spec ReservationSpec) (func(), error) {
	if m == nil {
		return func() {}, nil
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	spec = normalizeSpec(spec, m.limits)
	if err := m.validateLocked(spec); err != nil {
		return nil, err
	}
	m.nextID++
	id := fmt.Sprintf("%s-%d", spec.Category, m.nextID)
	m.reservations[id] = Reservation{ID: id, Category: spec.Category, DeviceID: strings.TrimSpace(spec.DeviceID), MappingID: strings.TrimSpace(spec.MappingID), Bitrate: spec.BitrateBPS, Segments: spec.Segments, Owner: strings.TrimSpace(spec.Owner), CreatedAt: time.Now().UTC()}
	m.totalBitrate[spec.Category] += spec.BitrateBPS
	if spec.DeviceID != "" {
		m.deviceReservations[deviceReservationKey(spec.Category, spec.DeviceID)]++
	}
	released := false
	return func() {
		m.mu.Lock()
		defer m.mu.Unlock()
		if released {
			return
		}
		released = true
		delete(m.reservations, id)
		if spec.BitrateBPS > 0 {
			m.totalBitrate[spec.Category] -= spec.BitrateBPS
			if m.totalBitrate[spec.Category] <= 0 {
				delete(m.totalBitrate, spec.Category)
			}
		}
		if spec.DeviceID != "" {
			key := deviceReservationKey(spec.Category, spec.DeviceID)
			m.deviceReservations[key]--
			if m.deviceReservations[key] <= 0 {
				delete(m.deviceReservations, key)
			}
		}
	}, nil
}

func (m *Manager) Snapshot() Snapshot {
	if m == nil {
		return Snapshot{}
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.snapshotLocked()
}

func (m *Manager) TransferWindowBytes(category Category) int64 {
	if m == nil {
		return 0
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.transferWindowLimitLocked(category)
}

func (m *Manager) DeviceWindowBytes(category Category) int64 {
	if m == nil {
		return 0
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.deviceWindowLimitLocked(category)
}

func (m *Manager) ShapeTransfer(ctx context.Context, category Category, bytes int64) error {
	if m == nil || bytes <= 0 {
		return nil
	}
	m.mu.Lock()
	rate := m.categoryRateLimitLocked(category)
	if rate <= 0 {
		m.mu.Unlock()
		return nil
	}
	now := time.Now().UTC()
	next := m.categoryNextAllow[category]
	if next.Before(now) {
		next = now
	}
	delay := bitrateDuration(bytes, rate)
	m.categoryNextAllow[category] = next.Add(delay)
	m.mu.Unlock()
	if wait := time.Until(next); wait > 0 {
		timer := time.NewTimer(wait)
		defer timer.Stop()
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-timer.C:
		}
	}
	return nil
}

func (m *Manager) ReserveTransferWindow(ctx context.Context, spec WindowSpec) (func(), error) {
	if m == nil {
		return func() {}, nil
	}
	spec = normalizeWindowSpec(spec)
	if spec.Bytes <= 0 {
		return func() {}, nil
	}
	for {
		m.mu.Lock()
		if err := m.validateWindowLocked(spec); err != nil {
			m.mu.Unlock()
			return nil, err
		}
		if m.canReserveWindowLocked(spec) {
			transferKey := transferWindowKey(spec)
			deviceKey := deviceWindowKey(spec.Category, spec.DeviceID)
			m.transferInflight[transferKey] += spec.Bytes
			m.deviceInflight[deviceKey] += spec.Bytes
			m.mu.Unlock()
			released := false
			return func() {
				m.mu.Lock()
				defer m.mu.Unlock()
				if released {
					return
				}
				released = true
				m.transferInflight[transferKey] -= spec.Bytes
				if m.transferInflight[transferKey] <= 0 {
					delete(m.transferInflight, transferKey)
				}
				m.deviceInflight[deviceKey] -= spec.Bytes
				if m.deviceInflight[deviceKey] <= 0 {
					delete(m.deviceInflight, deviceKey)
				}
				m.notifyWindowWaitersLocked()
			}, nil
		}
		waitCh := m.windowSignal
		m.mu.Unlock()
		timer := time.NewTimer(50 * time.Millisecond)
		select {
		case <-ctx.Done():
			timer.Stop()
			return nil, ctx.Err()
		case <-waitCh:
			if !timer.Stop() {
				<-timer.C
			}
		case <-timer.C:
		}
	}
}

func (m *Manager) validateLocked(spec ReservationSpec) error {
	switch spec.Category {
	case CategoryDownload:
		if m.limits.DownloadTotalBitrateBPS > 0 && m.totalBitrateLocked(CategoryDownload)+spec.BitrateBPS > m.limits.DownloadTotalBitrateBPS {
			return fmt.Errorf("download bitrate budget exhausted")
		}
		if m.limits.DownloadMaxParallelPerDevice > 0 && spec.DeviceID != "" && m.deviceCountLocked(CategoryDownload, spec.DeviceID) >= m.limits.DownloadMaxParallelPerDevice {
			return fmt.Errorf("download parallel budget exhausted for device=%s", spec.DeviceID)
		}
		if m.limits.DownloadMaxSegmentParallel > 0 && spec.Segments > m.limits.DownloadMaxSegmentParallel {
			return fmt.Errorf("download segment budget exceeded")
		}
	case CategoryPlayback:
		if m.limits.PlaybackTotalBitrateBPS > 0 && m.totalBitrateLocked(CategoryPlayback)+spec.BitrateBPS > m.limits.PlaybackTotalBitrateBPS {
			return fmt.Errorf("playback bitrate budget exhausted")
		}
		if m.limits.PlaybackMaxParallelPerDevice > 0 && spec.DeviceID != "" && m.deviceCountLocked(CategoryPlayback, spec.DeviceID) >= m.limits.PlaybackMaxParallelPerDevice {
			return fmt.Errorf("playback parallel budget exhausted for device=%s", spec.DeviceID)
		}
	default:
		return fmt.Errorf("unsupported budget category=%s", spec.Category)
	}
	return nil
}

func (m *Manager) validateWindowLocked(spec WindowSpec) error {
	limit := m.transferWindowLimitLocked(spec.Category)
	if limit > 0 && spec.Bytes > limit {
		return fmt.Errorf("transfer window exceeded for category=%s bytes=%d limit=%d", spec.Category, spec.Bytes, limit)
	}
	return nil
}

func (m *Manager) canReserveWindowLocked(spec WindowSpec) bool {
	transferLimit := m.transferWindowLimitLocked(spec.Category)
	if transferLimit > 0 && m.transferInflight[transferWindowKey(spec)]+spec.Bytes > transferLimit {
		return false
	}
	deviceLimit := m.deviceWindowLimitLocked(spec.Category)
	if deviceLimit > 0 && m.deviceInflight[deviceWindowKey(spec.Category, spec.DeviceID)]+spec.Bytes > deviceLimit {
		return false
	}
	return true
}

func (m *Manager) transferWindowLimitLocked(category Category) int64 {
	switch category {
	case CategoryPlayback:
		return m.limits.PlaybackPerTransferWindowBytes
	default:
		return m.limits.DownloadPerTransferWindowBytes
	}
}

func (m *Manager) deviceWindowLimitLocked(category Category) int64 {
	switch category {
	case CategoryPlayback:
		return m.limits.PlaybackPerDeviceWindowBytes
	default:
		return m.limits.DownloadPerDeviceWindowBytes
	}
}

func (m *Manager) categoryRateLimitLocked(category Category) int64 {
	switch category {
	case CategoryPlayback:
		return m.limits.PlaybackRateShapeBPS
	default:
		return m.limits.DownloadRateShapeBPS
	}
}

func (m *Manager) totalBitrateLocked(category Category) int64 {
	return m.totalBitrate[category]
}

func (m *Manager) deviceCountLocked(category Category, deviceID string) int {
	return m.deviceReservations[deviceReservationKey(category, deviceID)]
}

func (m *Manager) snapshotLocked() Snapshot {
	s := Snapshot{
		DownloadTotalBitrateBPS:        m.limits.DownloadTotalBitrateBPS,
		DownloadSingleBitrateBPS:       m.limits.DownloadSingleBitrateBPS,
		DownloadMaxParallelPerDevice:   m.limits.DownloadMaxParallelPerDevice,
		DownloadMaxSegmentParallel:     m.limits.DownloadMaxSegmentParallel,
		DownloadPerTransferWindowBytes: m.limits.DownloadPerTransferWindowBytes,
		DownloadPerDeviceWindowBytes:   m.limits.DownloadPerDeviceWindowBytes,
		DownloadRateShapeBPS:           m.limits.DownloadRateShapeBPS,
		PlaybackTotalBitrateBPS:        m.limits.PlaybackTotalBitrateBPS,
		PlaybackSingleBitrateBPS:       m.limits.PlaybackSingleBitrateBPS,
		PlaybackMaxParallelPerDevice:   m.limits.PlaybackMaxParallelPerDevice,
		PlaybackPerTransferWindowBytes: m.limits.PlaybackPerTransferWindowBytes,
		PlaybackPerDeviceWindowBytes:   m.limits.PlaybackPerDeviceWindowBytes,
		PlaybackRateShapeBPS:           m.limits.PlaybackRateShapeBPS,
		DownloadReservations:           make([]Reservation, 0, len(m.reservations)),
		PlaybackReservations:           make([]Reservation, 0, len(m.reservations)),
	}
	for _, item := range m.reservations {
		switch item.Category {
		case CategoryDownload:
			s.ActiveDownloadBitrateBPS += item.Bitrate
			s.DownloadReservations = append(s.DownloadReservations, item)
		case CategoryPlayback:
			s.ActivePlaybackCount++
			s.ActivePlaybackBitrateBPS += item.Bitrate
			s.PlaybackReservations = append(s.PlaybackReservations, item)
		}
	}
	for key, bytes := range m.deviceInflight {
		if strings.HasPrefix(key, string(CategoryPlayback)+":") {
			s.ActivePlaybackDeviceWindowBytes += bytes
		} else {
			s.ActiveDownloadDeviceWindowBytes += bytes
		}
	}
	for key, bytes := range m.transferInflight {
		if strings.HasPrefix(key, string(CategoryPlayback)+":") {
			s.ActivePlaybackWindowBytes += bytes
		} else {
			s.ActiveDownloadWindowBytes += bytes
		}
	}
	sort.Slice(s.DownloadReservations, func(i, j int) bool { return s.DownloadReservations[i].ID < s.DownloadReservations[j].ID })
	sort.Slice(s.PlaybackReservations, func(i, j int) bool { return s.PlaybackReservations[i].ID < s.PlaybackReservations[j].ID })
	return s
}

func normalizeLimits(limits domain.Transport) domain.Transport {
	if limits.DownloadSingleBitrateBPS <= 0 {
		limits.DownloadSingleBitrateBPS = 8 * 1024 * 1024
	}
	if limits.DownloadMaxParallelPerDevice <= 0 {
		limits.DownloadMaxParallelPerDevice = 4
	}
	if limits.DownloadMaxSegmentParallel <= 0 {
		limits.DownloadMaxSegmentParallel = 4
	}
	if limits.PlaybackSingleBitrateBPS <= 0 {
		limits.PlaybackSingleBitrateBPS = 8 * 1024 * 1024
	}
	if limits.PlaybackMaxParallelPerDevice <= 0 {
		limits.PlaybackMaxParallelPerDevice = 2
	}
	if limits.DownloadPerTransferWindowBytes <= 0 {
		limits.DownloadPerTransferWindowBytes = 128 * 1024
	}
	if limits.DownloadPerDeviceWindowBytes <= 0 {
		limits.DownloadPerDeviceWindowBytes = int64(limits.DownloadMaxParallelPerDevice) * limits.DownloadPerTransferWindowBytes
	}
	if limits.PlaybackPerTransferWindowBytes <= 0 {
		limits.PlaybackPerTransferWindowBytes = 96 * 1024
	}
	if limits.PlaybackPerDeviceWindowBytes <= 0 {
		limits.PlaybackPerDeviceWindowBytes = int64(limits.PlaybackMaxParallelPerDevice) * limits.PlaybackPerTransferWindowBytes
	}
	if limits.DownloadRateShapeBPS <= 0 {
		limits.DownloadRateShapeBPS = limits.DownloadTotalBitrateBPS
	}
	if limits.PlaybackRateShapeBPS <= 0 {
		limits.PlaybackRateShapeBPS = limits.PlaybackTotalBitrateBPS
	}
	return limits
}

func normalizeSpec(spec ReservationSpec, limits domain.Transport) ReservationSpec {
	spec.DeviceID = strings.TrimSpace(spec.DeviceID)
	spec.MappingID = strings.TrimSpace(spec.MappingID)
	spec.Owner = strings.TrimSpace(spec.Owner)
	if spec.Segments <= 0 {
		spec.Segments = 1
	}
	if spec.Category == CategoryDownload && spec.BitrateBPS <= 0 {
		spec.BitrateBPS = normalizeLimits(limits).DownloadSingleBitrateBPS
	}
	if spec.Category == CategoryPlayback && spec.BitrateBPS <= 0 {
		spec.BitrateBPS = normalizeLimits(limits).PlaybackSingleBitrateBPS
	}
	return spec
}

func normalizeWindowSpec(spec WindowSpec) WindowSpec {
	spec.DeviceID = strings.TrimSpace(spec.DeviceID)
	spec.TransferID = strings.TrimSpace(spec.TransferID)
	if spec.Bytes < 0 {
		spec.Bytes = 0
	}
	return spec
}

func transferWindowKey(spec WindowSpec) string {
	return fmt.Sprintf("%s:%s", spec.Category, spec.TransferID)
}

func deviceWindowKey(category Category, deviceID string) string {
	return fmt.Sprintf("%s:%s", category, strings.TrimSpace(deviceID))
}

func deviceReservationKey(category Category, deviceID string) string {
	return fmt.Sprintf("%s:%s", category, strings.TrimSpace(deviceID))
}

func (m *Manager) notifyWindowWaitersLocked() {
	if m == nil || m.windowSignal == nil {
		return
	}
	select {
	case m.windowSignal <- struct{}{}:
	default:
	}
}

func bitrateDuration(bytes int64, bitrateBPS int64) time.Duration {
	if bytes <= 0 || bitrateBPS <= 0 {
		return 0
	}
	nanos := (bytes * 8 * int64(time.Second)) / bitrateBPS
	if nanos <= 0 {
		return time.Millisecond
	}
	return time.Duration(nanos)
}
