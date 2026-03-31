package rtp

import (
	"context"
	"fmt"
	"log/slog"
	"sort"
	"sync"
	"time"

	"httpoversip/transport"
	"httpoversip/transport/budget"
	codecrtp "httpoversip/transport/codec-rtp"
)

type streamKey struct {
	MappingID string
	PeerAddr  string
	SSRC      uint32
}
type streamRuntime struct {
	key            streamKey
	state          codecrtp.StreamState
	assembler      codecrtp.StreamAssembler
	reorder        *codecrtp.ReorderBuffer
	startedAt      time.Time
	lastSeen       time.Time
	lastAccessUnit time.Time
	packets        uint64
	bytes          uint64
	units          uint64
	dropped        uint64
	budgetDenied   uint64
	pending        int
	lastUnitBytes  int
	budgetRelease  func()
	admitted       bool
}

type AccessUnit struct {
	MappingID  string    `json:"mapping_id,omitempty"`
	PeerAddr   string    `json:"peer_addr,omitempty"`
	SSRC       uint32    `json:"ssrc"`
	Timestamp  uint32    `json:"timestamp"`
	Bytes      int       `json:"bytes"`
	ReceivedAt time.Time `json:"received_at"`
}

type StreamSnapshot struct {
	MappingID        string    `json:"mapping_id,omitempty"`
	PeerAddr         string    `json:"peer_addr,omitempty"`
	SSRC             uint32    `json:"ssrc"`
	StartedAt        time.Time `json:"started_at"`
	LastSeen         time.Time `json:"last_seen"`
	Packets          uint64    `json:"packets"`
	Bytes            uint64    `json:"bytes"`
	AccessUnits      uint64    `json:"access_units"`
	Dropped          uint64    `json:"dropped"`
	BudgetDenied     uint64    `json:"budget_denied"`
	Pending          int       `json:"pending"`
	JitterMillis     float64   `json:"jitter_ms"`
	OutOfOrder       uint64    `json:"out_of_order"`
	Duplicates       uint64    `json:"duplicates"`
	BaseSequence     uint16    `json:"base_sequence"`
	MaxSequence      uint16    `json:"max_sequence"`
	ExtendedSequence uint32    `json:"extended_max_sequence"`
	LastAccessUnitAt time.Time `json:"last_access_unit_at,omitempty"`
	LastAccessBytes  int       `json:"last_access_bytes"`
	Admitted         bool      `json:"admitted"`
}
type Snapshot struct {
	StreamCount uint64           `json:"stream_count"`
	Packets     uint64           `json:"packets"`
	Bytes       uint64           `json:"bytes"`
	Dropped     uint64           `json:"dropped"`
	Units       uint64           `json:"access_units"`
	Streams     []StreamSnapshot `json:"streams"`
}
type subscriber struct {
	id uint64
	ch chan AccessUnit
}

type Service struct {
	mu          sync.RWMutex
	options     Options
	logger      *slog.Logger
	streams     map[streamKey]*streamRuntime
	totals      Snapshot
	budgets     *budget.Manager
	sessions    *SessionService
	subscribers map[uint64]subscriber
	nextSubID   uint64
}

func NewService(options Options, logger *slog.Logger) *Service {
	return &Service{options: NormalizeOptions(options), logger: transportLogger(logger), streams: make(map[streamKey]*streamRuntime, 64), subscribers: make(map[uint64]subscriber, 8)}
}
func (s *Service) WithBudgetManager(manager *budget.Manager) *Service {
	if s == nil {
		return nil
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.budgets = manager
	return s
}

func (s *Service) WithSessionService(service *SessionService) *Service {
	if s == nil {
		return nil
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.sessions = service
	return s
}
func (s *Service) Subscribe(bufferSize int) (<-chan AccessUnit, func()) {
	if s == nil {
		ch := make(chan AccessUnit)
		close(ch)
		return ch, func() {}
	}
	if bufferSize <= 0 {
		bufferSize = 32
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.nextSubID++
	id := s.nextSubID
	ch := make(chan AccessUnit, bufferSize)
	s.subscribers[id] = subscriber{id: id, ch: ch}
	return ch, func() {
		s.mu.Lock()
		defer s.mu.Unlock()
		if item, ok := s.subscribers[id]; ok {
			delete(s.subscribers, id)
			close(item.ch)
		}
	}
}

func (s *Service) HandlePacket(packet *transport.Packet) error {
	if packet == nil {
		return fmt.Errorf("nil rtp packet")
	}
	rtpPacket, err := packetFromTransport(packet)
	if err != nil {
		return err
	}
	now := time.Now()
	key := streamKey{MappingID: packet.MappingID, PeerAddr: packet.PeerAddr, SSRC: rtpPacket.SSRC}
	s.mu.Lock()
	stream := s.streams[key]
	if stream == nil {
		stream = &streamRuntime{key: key, reorder: codecrtp.NewReorderBuffer(s.options.ReorderWindow), startedAt: now, lastSeen: now}
		if err := s.admitStreamLocked(packet, stream); err != nil {
			stream.budgetDenied++
			s.totals.Dropped++
			s.mu.Unlock()
			return err
		}
		s.streams[key] = stream
		s.enforceParallelismLocked(sourceLabel(packet))
	}
	stream.lastSeen = now
	stream.packets++
	stream.bytes += uint64(packetSize(packet))
	stream.state.Observe(rtpPacket, now, s.options.ClockRate)
	ready, dropped := stream.reorder.Push(rtpPacket)
	stream.dropped += uint64(len(dropped))
	stream.pending = stream.reorder.Pending()
	var published []AccessUnit
	readyUnits := uint64(0)
	for _, item := range ready {
		if item == nil {
			continue
		}
		unit, done := stream.assembler.Push(item)
		if done && unit != nil {
			stream.units++
			readyUnits++
			stream.lastAccessUnit = now
			stream.lastUnitBytes = accessUnitBytes(unit)
			published = append(published, AccessUnit{MappingID: stream.key.MappingID, PeerAddr: stream.key.PeerAddr, SSRC: unit.SSRC, Timestamp: unit.Timestamp, Bytes: stream.lastUnitBytes, ReceivedAt: now})
		}
	}
	s.totals.StreamCount = uint64(len(s.streams))
	s.totals.Packets++
	s.totals.Bytes += uint64(packetSize(packet))
	s.totals.Dropped += uint64(len(dropped))
	s.totals.Units += readyUnits
	subscribers := s.snapshotSubscribersLocked()
	sessionService := s.sessions
	s.mu.Unlock()
	if sessionService != nil {
		sessionService.ObserveRTPPacket(packet, packetSize(packet), readyUnits > 0)
	}
	s.publishUnits(subscribers, published)
	return nil
}
func (s *Service) RunMaintenanceLoop(ctx context.Context, interval time.Duration) {
	if s == nil {
		return
	}
	if interval <= 0 {
		interval = 5 * time.Second
	}
	ticker := time.NewTicker(interval)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			s.PruneIdleStreams(time.Now())
		}
	}
}
func (s *Service) PruneIdleStreams(now time.Time) {
	if s == nil {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	for key, stream := range s.streams {
		if stream == nil {
			delete(s.streams, key)
			continue
		}
		if stream.pending > 0 && now.Sub(stream.lastSeen) >= s.options.GapTimeout {
			if s.logger != nil {
				s.logger.Warn("rtp stream gap timeout reached, reset reorder state", "ssrc", stream.key.SSRC, "peer", stream.key.PeerAddr, "pending", stream.pending)
			}
			stream.dropped += uint64(stream.pending)
			s.totals.Dropped += uint64(stream.pending)
			stream.pending = 0
			stream.reorder = codecrtp.NewReorderBuffer(s.options.ReorderWindow)
			stream.assembler = codecrtp.StreamAssembler{}
		}
		if now.Sub(stream.lastSeen) < s.options.IdleStreamTimeout {
			continue
		}
		s.releaseStreamLocked(stream)
		delete(s.streams, key)
	}
	s.totals.StreamCount = uint64(len(s.streams))
}
func (s *Service) Snapshot() Snapshot {
	if s == nil {
		return Snapshot{}
	}
	s.mu.RLock()
	defer s.mu.RUnlock()
	streams := make([]StreamSnapshot, 0, len(s.streams))
	for _, stream := range s.streams {
		if stream == nil {
			continue
		}
		streams = append(streams, StreamSnapshot{MappingID: stream.key.MappingID, PeerAddr: stream.key.PeerAddr, SSRC: stream.key.SSRC, StartedAt: stream.startedAt, LastSeen: stream.lastSeen, Packets: stream.packets, Bytes: stream.bytes, AccessUnits: stream.units, Dropped: stream.dropped, BudgetDenied: stream.budgetDenied, Pending: stream.pending, JitterMillis: (stream.state.Jitter / float64(s.options.ClockRate)) * 1000, OutOfOrder: stream.state.OutOfOrder, Duplicates: stream.state.Duplicates, BaseSequence: stream.state.BaseSequence, MaxSequence: stream.state.MaxSequence, ExtendedSequence: stream.state.ExtendedMaxSequence(), LastAccessUnitAt: stream.lastAccessUnit, LastAccessBytes: stream.lastUnitBytes, Admitted: stream.admitted})
	}
	sort.Slice(streams, func(i, j int) bool {
		if streams[i].MappingID != streams[j].MappingID {
			return streams[i].MappingID < streams[j].MappingID
		}
		if streams[i].SSRC != streams[j].SSRC {
			return streams[i].SSRC < streams[j].SSRC
		}
		return streams[i].PeerAddr < streams[j].PeerAddr
	})
	out := s.totals
	out.StreamCount = uint64(len(streams))
	out.Streams = streams
	return out
}
func (s *Service) UpdateOptions(options Options) {
	if s == nil {
		return
	}
	normalized := NormalizeOptions(options)
	s.mu.Lock()
	defer s.mu.Unlock()
	s.options = normalized
}
func packetFromTransport(packet *transport.Packet) (*codecrtp.Packet, error) {
	packet.EnsureInitialized()
	ssrc, ok := attrUint32(packet.Attrs, codecrtp.MetaSSRC)
	if !ok {
		return nil, fmt.Errorf("rtp packet missing ssrc")
	}
	sequence, ok := attrUint16(packet.Attrs, codecrtp.MetaSequenceNumber)
	if !ok {
		return nil, fmt.Errorf("rtp packet missing sequence number")
	}
	timestamp, ok := attrUint32(packet.Attrs, codecrtp.MetaTimestamp)
	if !ok {
		return nil, fmt.Errorf("rtp packet missing timestamp")
	}
	payloadType, _ := attrUint8(packet.Attrs, codecrtp.MetaPayloadType)
	version, ok := attrUint8(packet.Attrs, codecrtp.MetaVersion)
	if !ok {
		version = 2
	}
	marker, _ := packet.Attrs[codecrtp.MetaMarker].(bool)
	return &codecrtp.Packet{Version: version, Marker: marker, PayloadType: payloadType, SequenceNumber: sequence, Timestamp: timestamp, SSRC: ssrc, Payload: append([]byte{}, packet.Payload...)}, nil
}
func transportLogger(logger *slog.Logger) *slog.Logger {
	if logger != nil {
		return logger
	}
	return slog.Default()
}
func attrUint8(attrs map[string]any, key string) (uint8, bool) {
	switch value := attrs[key].(type) {
	case uint8:
		return value, true
	case uint16:
		return uint8(value), true
	case uint32:
		return uint8(value), true
	case int:
		return uint8(value), true
	case float64:
		return uint8(value), true
	default:
		return 0, false
	}
}
func attrUint16(attrs map[string]any, key string) (uint16, bool) {
	switch value := attrs[key].(type) {
	case uint8:
		return uint16(value), true
	case uint16:
		return value, true
	case uint32:
		return uint16(value), true
	case int:
		return uint16(value), true
	case float64:
		return uint16(value), true
	default:
		return 0, false
	}
}
func attrUint32(attrs map[string]any, key string) (uint32, bool) {
	switch value := attrs[key].(type) {
	case uint8:
		return uint32(value), true
	case uint16:
		return uint32(value), true
	case uint32:
		return value, true
	case int:
		return uint32(value), true
	case float64:
		return uint32(value), true
	default:
		return 0, false
	}
}
func (s *Service) enforceParallelismLocked(source string) {
	if s.options.MaxParallelPerSource <= 0 || source == "" {
		return
	}
	count := 0
	var oldestKey streamKey
	var oldestAt time.Time
	for key, stream := range s.streams {
		if stream == nil || sourceForStream(stream) != source {
			continue
		}
		count++
		if oldestAt.IsZero() || stream.lastSeen.Before(oldestAt) {
			oldestAt = stream.lastSeen
			oldestKey = key
		}
	}
	for count > s.options.MaxParallelPerSource && !oldestAt.IsZero() {
		if s.logger != nil {
			s.logger.Warn("rtp source exceeds parallel stream limit, evict oldest stream", "source", source, "ssrc", oldestKey.SSRC, "peer", oldestKey.PeerAddr)
		}
		if stream := s.streams[oldestKey]; stream != nil {
			s.releaseStreamLocked(stream)
		}
		delete(s.streams, oldestKey)
		count--
		oldestAt = time.Time{}
		for key, stream := range s.streams {
			if stream == nil || sourceForStream(stream) != source {
				continue
			}
			if oldestAt.IsZero() || stream.lastSeen.Before(oldestAt) {
				oldestAt = stream.lastSeen
				oldestKey = key
			}
		}
	}
}
func packetSize(packet *transport.Packet) int {
	if packet == nil {
		return 0
	}
	if len(packet.RawFrame) > 0 {
		return len(packet.RawFrame)
	}
	return len(packet.Payload)
}
func sourceLabel(packet *transport.Packet) string {
	if packet == nil {
		return ""
	}
	if packet.MappingID != "" {
		return "mapping:" + packet.MappingID
	}
	return "peer:" + packet.PeerAddr
}
func sourceForStream(stream *streamRuntime) string {
	if stream == nil {
		return ""
	}
	if stream.key.MappingID != "" {
		return "mapping:" + stream.key.MappingID
	}
	return "peer:" + stream.key.PeerAddr
}
func accessUnitBytes(unit *codecrtp.AccessUnit) int {
	if unit == nil {
		return 0
	}
	total := 0
	for _, payload := range unit.Payloads {
		total += len(payload)
	}
	return total
}
func (s *Service) admitStreamLocked(packet *transport.Packet, stream *streamRuntime) error {
	if s.budgets == nil {
		stream.admitted = true
		return nil
	}
	release, err := s.budgets.Acquire(budget.ReservationSpec{Category: budget.CategoryPlayback, DeviceID: packet.PeerAddr, MappingID: packet.MappingID, Owner: fmt.Sprintf("rtp:%s:%d", packet.PeerAddr, stream.key.SSRC)})
	if err != nil {
		if s.logger != nil {
			s.logger.Warn("rtp playback budget denied", "peer", packet.PeerAddr, "mapping_id", packet.MappingID, "ssrc", stream.key.SSRC, "error", err)
		}
		return err
	}
	stream.budgetRelease = release
	stream.admitted = true
	return nil
}
func (s *Service) releaseStreamLocked(stream *streamRuntime) {
	if stream == nil {
		return
	}
	if stream.budgetRelease != nil {
		stream.budgetRelease()
		stream.budgetRelease = nil
	}
}
func (s *Service) snapshotSubscribersLocked() []subscriber {
	if len(s.subscribers) == 0 {
		return nil
	}
	out := make([]subscriber, 0, len(s.subscribers))
	for _, item := range s.subscribers {
		out = append(out, item)
	}
	return out
}
func (s *Service) publishUnits(subscribers []subscriber, units []AccessUnit) {
	if len(subscribers) == 0 || len(units) == 0 {
		return
	}
	for _, unit := range units {
		for _, sub := range subscribers {
			select {
			case sub.ch <- unit:
			default:
			}
		}
	}
}
