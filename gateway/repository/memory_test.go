package repository

import (
	"context"
	"testing"
	"time"

	"httpoversip/gateway/domain"
)

func TestMemoryRuntimeConfigRepositoryReplaceRuntimeConfig(t *testing.T) {
	repo := NewMemoryRuntimeConfigRepository(domain.RuntimeConfig{Resources: []domain.Resource{{ResourceCode: "R1"}}, Transport: domain.Transport{DefaultResponseMode: domain.ResponseAuto}}, RuntimeConfigMetadata{SourceFiles: []string{"a.json"}, Fingerprint: "rev-1", Reason: "startup", LoadedAt: time.Unix(10, 0)})
	state, err := repo.ReplaceRuntimeConfig(context.Background(), domain.RuntimeConfig{Resources: []domain.Resource{{ResourceCode: "R2"}}, Transport: domain.Transport{DefaultResponseMode: domain.ResponseAuto}}, RuntimeConfigMetadata{SourceFiles: []string{"b.json"}, Fingerprint: "rev-2", Reason: "hot-reloaded", LoadedAt: time.Unix(20, 0)})
	if err != nil {
		t.Fatalf("replace runtime config: %v", err)
	}
	if state.Revision != 2 {
		t.Fatalf("unexpected revision: %d", state.Revision)
	}
	if state.LastReloadStatus != "hot-reloaded" {
		t.Fatalf("unexpected reload status: %s", state.LastReloadStatus)
	}
	if got := state.Config.Resources[0].ResourceCode; got != "R2" {
		t.Fatalf("unexpected resource code: %s", got)
	}
}
