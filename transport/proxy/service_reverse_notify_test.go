package proxy

import (
	"context"
	"io"
	"net/http"
	"strings"
	"testing"
)

type reverseNotifyTunnelExecutorStub struct {
	prepared *PreparedRequest
}

func (s *reverseNotifyTunnelExecutorStub) ExecutePlan(context.Context, TunnelExecutionPlan) (*http.Response, error) {
	panic("unexpected ExecutePlan call")
}

func (s *reverseNotifyTunnelExecutorStub) ExecuteIntent(_ context.Context, prepared *PreparedRequest) (*http.Response, error) {
	s.prepared = prepared
	return acceptedReverseNotifyResponse(prepared, "created", prepared.RequestID), nil
}

func TestServiceForwardReverseNotify(t *testing.T) {
	executor := &reverseNotifyTunnelExecutorStub{}
	svc := NewService(DefaultOptions(), nil, nil, nil).WithTunnelExecutor(executor)
	req, err := http.NewRequest(http.MethodPost, "http://proxy.local/proxy/map-reverse/upload?channel=1", strings.NewReader("body"))
	if err != nil {
		t.Fatalf("new request: %v", err)
	}
	req.Header.Set("Content-Type", "application/json")
	mapping := Mapping{MappingID: "map-reverse", DeviceID: "34020000001320000001", ResourceCode: "RES001", Enabled: true, AllowedMethods: []string{http.MethodPost}, RequestStrategy: "reverse_notify"}
	result, err := svc.Forward(context.Background(), mapping, req)
	if err != nil {
		t.Fatalf("Forward() error = %v", err)
	}
	if executor.prepared == nil {
		t.Fatalf("expected reverse intent execution")
	}
	if executor.prepared.Mapping.ResourceCode != "RES001" {
		t.Fatalf("unexpected resource code: %+v", executor.prepared.Mapping)
	}
	if result.Response == nil || result.Response.StatusCode != http.StatusAccepted {
		t.Fatalf("unexpected response: %+v", result.Response)
	}
	body, _ := io.ReadAll(result.Response.Body)
	if !strings.Contains(string(body), "reverse_notify") {
		t.Fatalf("unexpected response body: %s", string(body))
	}
}
