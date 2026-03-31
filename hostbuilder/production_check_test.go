package hostbuilder

import (
	"context"
	"testing"

	"httpoversip/gateway/domain"
	"httpoversip/gateway/repository"
	"httpoversip/gateway/session"
	gb28181service "httpoversip/transport/gb28181"
)

func TestBuildProductionReadinessReport(t *testing.T) {
	cfg := domain.RuntimeConfig{
		Topology: domain.Topology{
			LocalNodeID: "upstream-node",
			Nodes: []domain.Node{
				{ID: "upstream-node", Role: domain.NodeLocal, Enabled: true, DeviceID: "34020000002000000001", SIPIP: "127.0.0.1", SIPPort: 5060, MediaIP: "127.0.0.1", MediaPortStart: 10000, MediaPortEnd: 10010},
				{ID: "downstream-node", Role: domain.NodePeer, Enabled: true, DeviceID: "34020000002000000002", SIPIP: "127.0.0.2", SIPPort: 5060, MediaIP: "127.0.0.2", MediaPortStart: 11000, MediaPortEnd: 11010},
			},
		},
		Resources: []domain.Resource{{
			ID:           "resource.CAM001",
			ResourceCode: "CAM001",
			Name:         "camera",
			Enabled:      true,
			TargetURL:    "http://127.0.0.1:8080/camera",
			Methods:      []string{"POST"},
			ResponseMode: domain.ResponseAuto,
			PublishMode:  domain.PublishModeReversePostOnly,
		}},
		ProxyMappings: []domain.ProxyMappingConfig{{
			ID:              "mapping.cam001",
			ResourceCode:    "CAM001",
			Enabled:         true,
			PeerNodeID:      "downstream-node",
			Methods:         []string{"POST"},
			ResponseMode:    domain.ResponseAuto,
			RequestStrategy: domain.ProxyRequestReverseNotify,
		}},
		Transport: domain.Transport{DefaultResponseMode: domain.ResponseAuto},
	}
	repo := repository.NewMemoryRuntimeConfigRepository(cfg, repository.RuntimeConfigMetadata{Fingerprint: "fp-1", SourceFiles: []string{"bootstrap.json"}})
	mappingRepo := repository.NewRuntimeProxyMappingRepository(repo)
	cfgSvc := gb28181service.DefaultServiceConfig()
	cfgSvc.RuntimeStatePath = t.TempDir() + "/runtime_state.json"
	service := gb28181service.NewService(cfgSvc, nil)

	report := BuildProductionReadinessReport(context.Background(), OpsDependencies{
		RuntimeConfigRepository: repo,
		ProxyMappingRepository:  mappingRepo,
		SessionRegistry:         session.NewRegistry(),
		GB28181Service:          service,
	})
	if report.OverallStatus == "critical" {
		t.Fatalf("expected non-critical production readiness report, got critical: %+v", report)
	}
	if report.MappingChain.Status == "critical" {
		t.Fatalf("expected mapping chain to be resolved, got critical")
	}
	if report.Lifecycle.Status == "critical" {
		t.Fatalf("expected lifecycle section to be wired, got critical")
	}
	if report.Performance.Name != "performance" {
		t.Fatalf("expected performance section to be present")
	}
}
