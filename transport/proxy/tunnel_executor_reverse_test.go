package proxy

import (
	"context"
	"net/http"
	"strings"
	"testing"
	"time"

	"httpoversip/transport"
	gb28181service "httpoversip/transport/gb28181"
)

func TestGB28181TunnelExecutorStoresPendingReverseRequest(t *testing.T) {
	svc := gb28181service.NewService(gb28181service.DefaultServiceConfig(), nil)
	svc.SetLocalNode(gb28181service.LocalNode{NodeID: "downstream", DeviceID: "34020000001320000001", SIPIP: "10.0.0.20", SIPPort: 5060, Transport: "udp", ContactHost: "10.0.0.20", ContactPort: 5060, PreferredTag: "down"})
	svc.HandleRegister("34020000002000000001", "10.0.0.1:5060", "10.0.0.1:5060", "udp", time.Hour)
	execSender := &packetSenderAdapter{}
	executor := NewGB28181TunnelExecutor(svc, execSender, nil)
	proxySvc := NewService(DefaultOptions(), nil, nil, nil)
	req, err := http.NewRequest(http.MethodPost, "http://proxy.local/proxy/rev/upload?channel=1", strings.NewReader("{\"a\":1}"))
	if err != nil {
		t.Fatalf("new request: %v", err)
	}
	req.Header.Set("Content-Type", "application/json")
	prepared, err := proxySvc.PrepareForward(Mapping{MappingID: "map-rev", DeviceID: "34020000002000000001", ResourceCode: "RES001", Enabled: true, AllowedMethods: []string{http.MethodPost}, RequestStrategy: "reverse_notify"}, req)
	if err != nil {
		t.Fatalf("PrepareForward() error = %v", err)
	}
	if _, err := executor.ExecuteIntent(context.Background(), prepared); err != nil {
		t.Fatalf("ExecuteIntent() error = %v", err)
	}
	pending, ok := svc.FindPendingReverseRequest(strings.TrimSpace(prepared.TraceID), strings.TrimSpace(prepared.RequestID))
	if !ok {
		t.Fatalf("expected pending reverse request")
	}
	if pending.ResourceCode != "RES001" {
		t.Fatalf("pending resource_code = %q", pending.ResourceCode)
	}
	if pending.ControlCount == 0 || len(pending.Controls) == 0 {
		t.Fatalf("expected stored controls, got %+v", pending)
	}
	if pending.Controls[0].RelatedCode != "resource.RES001" {
		t.Fatalf("stored related_code = %q", pending.Controls[0].RelatedCode)
	}
}

type packetSenderAdapter struct{}

func (s *packetSenderAdapter) EnqueueSend(_ context.Context, packet *transport.Packet) error {
	return nil
}
