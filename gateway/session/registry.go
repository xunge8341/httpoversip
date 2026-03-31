package session

import (
	"sort"
	"strings"
	"sync"
)

// Binding 表示设备与传输通道之间的绑定关系。
type Binding struct {
	DeviceID    string `json:"device_id"`
	TransportID string `json:"transport_id"`
}

// Registry 维护设备与 transport 通道之间的双向索引。
//
// 设计约束：
//   - 设备维度与通道维度只保留一套真源，避免两边各自写规则。
//   - Bind/Unbind 必须同时维护双向索引，避免隐性半更新。
//   - Snapshot 返回独立副本，调用方不得持有内部 map。
type Registry struct {
	mu        sync.RWMutex
	byDevice  map[string]Binding
	byChannel map[string]Binding
}

// NewRegistry 创建空 Registry。
func NewRegistry() *Registry {
	return &Registry{
		byDevice:  make(map[string]Binding),
		byChannel: make(map[string]Binding),
	}
}

// Bind 建立 device -> channel 的双向绑定。
func (r *Registry) Bind(deviceID, transportID string) {
	if r == nil {
		return
	}

	deviceID = strings.TrimSpace(deviceID)
	transportID = strings.TrimSpace(transportID)
	if deviceID == "" || transportID == "" {
		return
	}

	binding := Binding{DeviceID: deviceID, TransportID: transportID}

	r.mu.Lock()
	defer r.mu.Unlock()

	if existing, ok := r.byDevice[deviceID]; ok {
		delete(r.byChannel, existing.TransportID)
	}
	if existing, ok := r.byChannel[transportID]; ok {
		delete(r.byDevice, existing.DeviceID)
	}

	r.byDevice[deviceID] = binding
	r.byChannel[transportID] = binding
}

// Unbind 删除指定设备的绑定关系。
func (r *Registry) Unbind(deviceID string) {
	if r == nil {
		return
	}

	deviceID = strings.TrimSpace(deviceID)
	if deviceID == "" {
		return
	}

	r.mu.Lock()
	defer r.mu.Unlock()

	binding, ok := r.byDevice[deviceID]
	if !ok {
		return
	}

	delete(r.byDevice, deviceID)
	delete(r.byChannel, binding.TransportID)
}

// FindByDevice 根据设备 ID 查询绑定。
func (r *Registry) FindByDevice(deviceID string) (Binding, bool) {
	if r == nil {
		return Binding{}, false
	}

	deviceID = strings.TrimSpace(deviceID)
	if deviceID == "" {
		return Binding{}, false
	}

	r.mu.RLock()
	defer r.mu.RUnlock()

	binding, ok := r.byDevice[deviceID]
	return binding, ok
}

// FindByChannel 根据 transport 通道 ID 查询绑定。
func (r *Registry) FindByChannel(transportID string) (Binding, bool) {
	if r == nil {
		return Binding{}, false
	}

	transportID = strings.TrimSpace(transportID)
	if transportID == "" {
		return Binding{}, false
	}

	r.mu.RLock()
	defer r.mu.RUnlock()

	binding, ok := r.byChannel[transportID]
	return binding, ok
}

// Snapshot 返回按 device_id 排序的绑定快照。
func (r *Registry) Snapshot() []Binding {
	if r == nil {
		return nil
	}

	r.mu.RLock()
	defer r.mu.RUnlock()

	bindings := make([]Binding, 0, len(r.byDevice))
	for _, binding := range r.byDevice {
		bindings = append(bindings, binding)
	}

	sort.Slice(bindings, func(i, j int) bool {
		if bindings[i].DeviceID == bindings[j].DeviceID {
			return bindings[i].TransportID < bindings[j].TransportID
		}
		return bindings[i].DeviceID < bindings[j].DeviceID
	})

	return bindings
}
