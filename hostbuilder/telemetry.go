package hostbuilder

import (
	"fmt"
	"sort"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

// ComponentState 表示组件健康与就绪状态。
type ComponentState string

const (
	ComponentStarting ComponentState = "starting"
	ComponentReady    ComponentState = "ready"
	ComponentDegraded ComponentState = "degraded"
	ComponentStopped  ComponentState = "stopped"
)

// Telemetry 是 hostbuilder / transport / gateway 共用的轻量可观测聚合器。
// 它负责把运行态指标、组件状态和最近错误收拢到一个地方，供 ops API 输出。
type Telemetry struct {
	startedAt time.Time

	ingressPackets atomic.Uint64
	egressPackets  atomic.Uint64
	droppedPackets atomic.Uint64
	totalLatencyNs atomic.Uint64
	latencySamples atomic.Uint64
	queueDepth     atomic.Int64

	proxyRequests atomic.Uint64
	proxyFailures atomic.Uint64
	lastErrorAtNs atomic.Int64

	mu         sync.RWMutex
	lastError  string
	components map[string]ComponentSnapshot
}

// ComponentSnapshot 表示单个组件当前状态快照。
type ComponentSnapshot struct {
	State     ComponentState `json:"state"`
	UpdatedAt time.Time      `json:"updated_at"`
	Detail    string         `json:"detail,omitempty"`
	LastError string         `json:"last_error,omitempty"`
	Required  bool           `json:"required"`
}

// NewTelemetry 创建新的 Telemetry 实例。
func NewTelemetry() *Telemetry {
	return &Telemetry{
		startedAt:  time.Now(),
		components: make(map[string]ComponentSnapshot),
	}
}

func (t *Telemetry) AddIngress(n uint64) { t.ingressPackets.Add(n) }
func (t *Telemetry) AddEgress(n uint64)  { t.egressPackets.Add(n) }
func (t *Telemetry) AddDrop(n uint64)    { t.droppedPackets.Add(n) }

func (t *Telemetry) ObserveLatency(d time.Duration) {
	t.totalLatencyNs.Add(uint64(d))
	t.latencySamples.Add(1)
}

func (t *Telemetry) ObserveMessage(protocol string, _ int, latency time.Duration) {
	if strings.HasPrefix(protocol, "egress:") {
		t.AddEgress(1)
	} else {
		t.AddIngress(1)
	}
	t.ObserveLatency(latency)
}

func (t *Telemetry) CountDrop(_ string)      { t.AddDrop(1) }
func (t *Telemetry) SetQueueDepth(depth int) { t.queueDepth.Store(int64(depth)) }

// ObserveProxyRequest 记录代理请求结果。
func (t *Telemetry) ObserveProxyRequest(ok bool) {
	t.proxyRequests.Add(1)
	if !ok {
		t.proxyFailures.Add(1)
	}
}

// SetComponentState 更新组件状态。
func (t *Telemetry) SetComponentState(name string, state ComponentState, required bool, detail string) {
	if t == nil || strings.TrimSpace(name) == "" {
		return
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	t.components[name] = ComponentSnapshot{
		State:     state,
		UpdatedAt: time.Now(),
		Detail:    strings.TrimSpace(detail),
		Required:  required,
		LastError: t.components[name].LastError,
	}
}

// SetComponentError 为组件记录最近错误，并标记为降级。
func (t *Telemetry) SetComponentError(name string, required bool, err error) {
	if t == nil || strings.TrimSpace(name) == "" || err == nil {
		return
	}
	t.lastErrorAtNs.Store(time.Now().UnixNano())
	t.mu.Lock()
	defer t.mu.Unlock()
	trimmedName := strings.TrimSpace(name)
	t.lastError = err.Error()
	t.components[trimmedName] = ComponentSnapshot{
		State:     ComponentDegraded,
		UpdatedAt: time.Now(),
		Required:  required,
		LastError: err.Error(),
	}
}

// ClearComponentError 清除组件上一次记录的错误信息。
func (t *Telemetry) ClearComponentError(name string) {
	if t == nil || strings.TrimSpace(name) == "" {
		return
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	trimmedName := strings.TrimSpace(name)
	item, ok := t.components[trimmedName]
	if !ok {
		return
	}
	item.LastError = ""
	t.components[trimmedName] = item
}

// Snapshot 返回完整 JSON 快照。
func (t *Telemetry) Snapshot() map[string]any {
	if t == nil {
		return map[string]any{"status": "unknown"}
	}
	components := make(map[string]ComponentSnapshot)
	t.mu.RLock()
	for key, value := range t.components {
		components[key] = value
	}
	lastError := t.lastError
	t.mu.RUnlock()
	return map[string]any{
		"status":             t.Status(),
		"ready":              t.Ready(),
		"uptime_seconds":     int(time.Since(t.startedAt).Seconds()),
		"ingress_packets":    t.ingressPackets.Load(),
		"egress_packets":     t.egressPackets.Load(),
		"dropped_packets":    t.droppedPackets.Load(),
		"queue_depth":        t.queueDepth.Load(),
		"average_latency_ms": t.AverageLatency().Milliseconds(),
		"proxy_requests":     t.proxyRequests.Load(),
		"proxy_failures":     t.proxyFailures.Load(),
		"last_error":         lastError,
		"components":         components,
	}
}

// Status 返回总体状态。
func (t *Telemetry) Status() string {
	if t == nil {
		return "unknown"
	}
	t.mu.RLock()
	defer t.mu.RUnlock()
	status := "ok"
	for _, item := range t.components {
		if item.Required && item.State == ComponentDegraded {
			return "degraded"
		}
		if item.Required && item.State != ComponentReady {
			status = "starting"
		}
	}
	return status
}

// Ready 返回是否达到就绪态。
func (t *Telemetry) Ready() bool {
	if t == nil {
		return false
	}
	t.mu.RLock()
	defer t.mu.RUnlock()
	if len(t.components) == 0 {
		return false
	}
	for _, item := range t.components {
		if item.Required && item.State != ComponentReady {
			return false
		}
	}
	return true
}

func (t *Telemetry) AverageLatency() time.Duration {
	samples := t.latencySamples.Load()
	if samples == 0 {
		return 0
	}
	return time.Duration(t.totalLatencyNs.Load() / samples)
}

// Prometheus 导出 Prometheus 文本格式指标。
func (t *Telemetry) Prometheus() string {
	if t == nil {
		return ""
	}
	var builder strings.Builder
	fmt.Fprintf(&builder, "httpoversip_transport_ingress_total %d\n", t.ingressPackets.Load())
	fmt.Fprintf(&builder, "httpoversip_transport_egress_total %d\n", t.egressPackets.Load())
	fmt.Fprintf(&builder, "httpoversip_transport_drop_total %d\n", t.droppedPackets.Load())
	fmt.Fprintf(&builder, "httpoversip_transport_queue_depth %d\n", t.queueDepth.Load())
	fmt.Fprintf(&builder, "httpoversip_transport_latency_avg_ms %d\n", t.AverageLatency().Milliseconds())
	fmt.Fprintf(&builder, "httpoversip_proxy_requests_total %d\n", t.proxyRequests.Load())
	fmt.Fprintf(&builder, "httpoversip_proxy_failures_total %d\n", t.proxyFailures.Load())
	fmt.Fprintf(&builder, "httpoversip_runtime_uptime_seconds %d\n", int(time.Since(t.startedAt).Seconds()))

	t.mu.RLock()
	keys := make([]string, 0, len(t.components))
	for key := range t.components {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	for _, key := range keys {
		item := t.components[key]
		value := 0
		if item.State == ComponentReady {
			value = 1
		}
		fmt.Fprintf(&builder, "httpoversip_component_ready{name=%q} %d\n", key, value)
	}
	t.mu.RUnlock()
	return builder.String()
}
