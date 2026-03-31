package hostbuilder

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"httpoversip/gateway/domain"
	"httpoversip/gateway/repository"
)

func TestLoadRuntimeConfigSourceSnapshot(t *testing.T) {
	tempDir := t.TempDir()
	mustWriteJSON(t, filepath.Join(tempDir, "topology.json"), map[string]any{"local_node_id": "n1", "nodes": []map[string]any{{"id": "n1", "name": "node-1"}}})
	mustWriteJSON(t, filepath.Join(tempDir, "resources.json"), []map[string]any{{"resource_code": "R1", "name": "resource-1", "target_url": "http://198.51.100.10:8080", "methods": []string{"GET"}, "publish_mode": "catalog"}})
	mustWriteJSON(t, filepath.Join(tempDir, "proxy_mappings.json"), []map[string]any{{"id": "map1", "enabled": true, "resource_code": "R1", "target_url": "http://198.51.100.10:8080", "methods": []string{"GET"}, "response_mode": "auto"}})
	mustWriteJSON(t, filepath.Join(tempDir, "transport.json"), map[string]any{"default_response_mode": "auto"})
	mustWriteJSON(t, filepath.Join(tempDir, "guardrails.json"), map[string]any{"allow_private_address": true})
	mustWriteJSON(t, filepath.Join(tempDir, "bootstrap.json"), map[string]any{"bootstrap": map[string]any{"base_topology": "topology.json", "base_resources": "resources.json", "base_proxy_mappings": "proxy_mappings.json", "base_transport": "transport.json", "base_guardrails": "guardrails.json", "hot_reload": map[string]any{"enabled": true, "poll_interval_ms": 1000, "failure_backoff_ms": 1000}}})
	snapshot, err := loadRuntimeConfigSourceSnapshot(filepath.Join(tempDir, "bootstrap.json"))
	if err != nil {
		t.Fatalf("load runtime config source snapshot: %v", err)
	}
	if snapshot.Fingerprint == "" {
		t.Fatalf("expected non-empty fingerprint")
	}
	if len(snapshot.SourceFiles) != 5 {
		t.Fatalf("unexpected source files: %v", snapshot.SourceFiles)
	}
}

func TestRuntimeConfigReloaderRecordFailure(t *testing.T) {
	repo := repository.NewMemoryRuntimeConfigRepository(domain.RuntimeConfig{Resources: []domain.Resource{{ResourceCode: "R1"}}, Transport: domain.Transport{DefaultResponseMode: domain.ResponseAuto}}, repository.RuntimeConfigMetadata{SourceFiles: []string{"resources.json"}, Fingerprint: "old", Reason: "startup", LoadedAt: time.Now()})
	runtime := &Runtime{Telemetry: NewTelemetry()}
	reloader := &runtimeConfigReloader{repository: repo, telemetry: runtime.Telemetry, options: RuntimeConfigReloadOptions{Enabled: true, PollInterval: time.Second, FailureBackoff: time.Second}, runtime: runtime}
	reloader.recordFailure(context.Background(), time.Now(), []string{"resources.json"}, "bad", os.ErrNotExist)
	state, err := repo.GetRuntimeConfigState(context.Background())
	if err != nil {
		t.Fatalf("get runtime config state: %v", err)
	}
	if state.LastReloadStatus != "failed" {
		t.Fatalf("unexpected reload status: %s", state.LastReloadStatus)
	}
}

func mustWriteJSON(t *testing.T, path string, value any) {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatalf("mkdir %s: %v", filepath.Dir(path), err)
	}
	t.Helper()
	body, err := json.Marshal(value)
	if err != nil {
		t.Fatalf("marshal %s: %v", path, err)
	}
	if err := os.WriteFile(path, append(body, '\n'), 0o644); err != nil {
		t.Fatalf("write %s: %v", path, err)
	}
}

func TestLoadRuntimeConfigSourceSnapshotRejectsLegacyExposureSource(t *testing.T) {
	tempDir := t.TempDir()
	mustWriteJSON(t, filepath.Join(tempDir, "topology.json"), map[string]any{"local_node_id": "n1", "nodes": []map[string]any{{"id": "n1", "name": "node-1"}}})
	mustWriteJSON(t, filepath.Join(tempDir, "resources.json"), []map[string]any{{"resource_code": "R1", "name": "resource-1", "target_url": "http://198.51.100.10:8080", "methods": []string{"GET"}, "publish_mode": "catalog"}})
	mustWriteJSON(t, filepath.Join(tempDir, "exposures.json"), []map[string]any{{"id": "exp1"}})
	mustWriteJSON(t, filepath.Join(tempDir, "transport.json"), map[string]any{"default_response_mode": "auto"})
	mustWriteJSON(t, filepath.Join(tempDir, "guardrails.json"), map[string]any{"allow_private_address": true})
	mustWriteJSON(t, filepath.Join(tempDir, "bootstrap.json"), map[string]any{"bootstrap": map[string]any{"base_topology": "topology.json", "base_resources": "resources.json", "base_exposures": "exposures.json", "base_transport": "transport.json", "base_guardrails": "guardrails.json"}})
	_, err := LoadOptionsFromPath(filepath.Join(tempDir, "bootstrap.json"))
	if err == nil || !strings.Contains(err.Error(), "base_exposures has been removed") {
		t.Fatalf("expected legacy exposure source rejection, got %v", err)
	}
}

func TestLoadRuntimeConfigSourceSnapshotResolvesFieldProfileByName(t *testing.T) {
	tempDir := t.TempDir()
	mustWriteJSON(t, filepath.Join(tempDir, "topology.json"), map[string]any{"local_node_id": "n1", "nodes": []map[string]any{{"id": "n1", "name": "node-1"}}})
	mustWriteJSON(t, filepath.Join(tempDir, "resources.json"), []map[string]any{{"resource_code": "R1", "name": "resource-1", "target_url": "http://198.51.100.10:8080", "methods": []string{"GET"}, "publish_mode": "catalog"}})
	mustWriteJSON(t, filepath.Join(tempDir, "proxy_mappings.json"), []map[string]any{{"id": "map1", "enabled": true, "resource_code": "R1", "target_url": "http://198.51.100.10:8080", "methods": []string{"GET"}, "response_mode": "auto"}})
	mustWriteJSON(t, filepath.Join(tempDir, "transport.json"), map[string]any{"default_response_mode": "inline", "download_total_bitrate_bps": 1})
	mustWriteJSON(t, filepath.Join(tempDir, "guardrails.json"), map[string]any{"allow_private_address": true})
	mustWriteJSON(t, filepath.Join(tempDir, "profiles/field_capacity/transport.json"), map[string]any{"default_response_mode": "auto", "download_total_bitrate_bps": 99})
	mustWriteJSON(t, filepath.Join(tempDir, "bootstrap.json"), map[string]any{"bootstrap": map[string]any{"base_topology": "topology.json", "base_resources": "resources.json", "base_proxy_mappings": "proxy_mappings.json", "base_transport": "transport.json", "base_guardrails": "guardrails.json", "profile_name": "field_capacity"}})
	snapshot, err := loadRuntimeConfigSourceSnapshot(filepath.Join(tempDir, "bootstrap.json"))
	if err != nil {
		t.Fatalf("load runtime config source snapshot: %v", err)
	}
	if snapshot.Config.Transport.DownloadTotalBitrateBPS != 99 {
		t.Fatalf("expected profile overlay to apply, got %d", snapshot.Config.Transport.DownloadTotalBitrateBPS)
	}
}

func TestLoadOptionsFromPathLoadsTransferSessionIdleTimeout(t *testing.T) {
	tempDir := t.TempDir()
	mustWriteJSON(t, filepath.Join(tempDir, "topology.json"), map[string]any{"local_node_id": "n1", "nodes": []map[string]any{{"id": "n1", "name": "node-1"}}})
	mustWriteJSON(t, filepath.Join(tempDir, "resources.json"), []map[string]any{{"resource_code": "R1", "name": "resource-1", "target_url": "http://198.51.100.10:8080", "methods": []string{"GET"}, "publish_mode": "catalog"}})
	mustWriteJSON(t, filepath.Join(tempDir, "proxy_mappings.json"), []map[string]any{{"id": "map1", "resource_code": "R1", "enabled": true, "target_url": "http://198.51.100.10:8080", "methods": []string{"GET"}, "response_mode": "auto"}})
	mustWriteJSON(t, filepath.Join(tempDir, "transport.json"), map[string]any{"default_response_mode": "auto", "proxy": map[string]any{"transfer_session_idle_timeout_ms": 45000}})
	mustWriteJSON(t, filepath.Join(tempDir, "guardrails.json"), map[string]any{"allow_private_address": true})
	mustWriteJSON(t, filepath.Join(tempDir, "bootstrap.json"), map[string]any{"bootstrap": map[string]any{"base_topology": "topology.json", "base_resources": "resources.json", "base_proxy_mappings": "proxy_mappings.json", "base_transport": "transport.json", "base_guardrails": "guardrails.json"}})
	options, err := LoadOptionsFromPath(filepath.Join(tempDir, "bootstrap.json"))
	if err != nil {
		t.Fatalf("LoadOptionsFromPath() error = %v", err)
	}
	if got, want := options.Proxy.TransferSessionIdleTimeout, 45*time.Second; got != want {
		t.Fatalf("TransferSessionIdleTimeout = %v, want %v", got, want)
	}
}
