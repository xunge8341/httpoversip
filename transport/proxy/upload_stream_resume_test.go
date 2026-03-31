package proxy

import (
	"context"
	"encoding/base64"
	"fmt"
	"io"
	"net/http"
	"os"
	"strconv"
	"strings"
	"testing"
)

type scriptedUploadTunnelExecutor struct {
	handlerTunnelExecutor
	offsets []int64
	lengths []int
}

func (e *scriptedUploadTunnelExecutor) ExecuteIntent(ctx context.Context, prepared *PreparedRequest) (*http.Response, error) {
	return nil, fmt.Errorf("unexpected ExecuteIntent call")
}

func (e *scriptedUploadTunnelExecutor) ExecutePlan(ctx context.Context, plan TunnelExecutionPlan) (*http.Response, error) {
	control := plan.Prepared.TunnelControl
	if control.TunnelStage == tunnelStageRequestUploadTransferOpen {
		return &http.Response{
			StatusCode: http.StatusOK,
			Status:     "200 OK",
			Header: http.Header{
				transferSessionIDHeader:    {"upload-session-1"},
				transferDirectionHeader:    {transferDirectionUpload},
				transferAckOffsetHeader:    {"0"},
				transferResumeOffsetHeader: {"5"},
				transferWindowBytesHeader:  {"3"},
				transferTotalLengthHeader:  {strconv.FormatInt(plan.Prepared.BodyContentLength, 10)},
				"Content-Type":             {"application/json"},
			},
			Body: io.NopCloser(strings.NewReader(`{"opened":true}`)),
		}, nil
	}
	if control.TunnelStage == tunnelStageRequestUploadTransferChunk {
		var offset int64
		for _, item := range control.RequestMetadata {
			switch strings.TrimSpace(item.Key) {
			case transferOffsetHeader:
				offset, _ = strconv.ParseInt(strings.TrimSpace(item.Value), 10, 64)
			}
		}
		body, _ := base64.StdEncoding.DecodeString(strings.TrimSpace(control.BodyBase64))
		e.offsets = append(e.offsets, offset)
		e.lengths = append(e.lengths, len(body))
		resume := offset + int64(len(body))
		window := 3
		if len(e.offsets) == 1 {
			resume = 8
			window = 2
		}
		return &http.Response{
			StatusCode: http.StatusOK,
			Status:     "200 OK",
			Header: http.Header{
				transferSessionIDHeader:    {"upload-session-1"},
				transferDirectionHeader:    {transferDirectionUpload},
				transferAckOffsetHeader:    {strconv.FormatInt(offset+int64(len(body)), 10)},
				transferResumeOffsetHeader: {strconv.FormatInt(resume, 10)},
				transferWindowBytesHeader:  {strconv.Itoa(window)},
				"Content-Type":             {"application/json"},
			},
			Body: io.NopCloser(strings.NewReader(`{"accepted":true}`)),
		}, nil
	}
	if control.TunnelStage == tunnelStageRequestUploadTransferClose {
		return &http.Response{StatusCode: http.StatusCreated, Status: "201 Created", Header: http.Header{"Content-Type": {"application/json"}}, Body: io.NopCloser(strings.NewReader(`{"closed":true}`))}, nil
	}
	return e.handlerTunnelExecutor.ExecutePlan(ctx, plan)
}

func TestServiceExecuteUploadObjectTransferHonorsResumeOffsetAndWindow(t *testing.T) {
	svc := NewService(DefaultOptions(), passthroughRelay{}, nil, nil)
	exec := &scriptedUploadTunnelExecutor{}
	svc.tunnelExecutor = exec

	bodyPath := t.TempDir() + "/resume-window.bin"
	payload := []byte("0123456789AB")
	if err := os.WriteFile(bodyPath, payload, 0o600); err != nil {
		t.Fatalf("write body: %v", err)
	}
	prepared := &PreparedRequest{RequestID: "req-upload-resume", TraceID: "trace-upload-resume", MappingID: "map-up", Mapping: Mapping{MappingID: "map-up", DeviceID: "34020000001320000001", Enabled: true, TargetBaseURL: "http://local.service/upload", ResponseMode: "auto"}, Method: http.MethodPost, Headers: http.Header{"Content-Type": {"application/octet-stream"}}, CompactedHeaders: http.Header{"Content-Type": {"application/octet-stream"}}, BodyTempFile: bodyPath, BodyContentLength: int64(len(payload))}
	resp, err := svc.executeUploadObjectTransfer(context.Background(), prepared)
	if err != nil {
		t.Fatalf("executeUploadObjectTransfer: %v", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("expected 201 created, got %d", resp.StatusCode)
	}
	gotOffsets := fmt.Sprint(exec.offsets)
	wantOffsets := fmt.Sprint([]int64{5, 8, 10})
	if gotOffsets != wantOffsets {
		t.Fatalf("chunk offsets = %s, want %s", gotOffsets, wantOffsets)
	}
	gotLens := fmt.Sprint(exec.lengths)
	wantLens := fmt.Sprint([]int{3, 2, 2})
	if gotLens != wantLens {
		t.Fatalf("chunk lengths = %s, want %s", gotLens, wantLens)
	}
}

type partialAckUploadTunnelExecutor struct {
	offsets []int64
	lengths []int
}

func (e *partialAckUploadTunnelExecutor) ExecuteIntent(ctx context.Context, prepared *PreparedRequest) (*http.Response, error) {
	return nil, fmt.Errorf("unexpected ExecuteIntent call")
}

func (e *partialAckUploadTunnelExecutor) ExecutePlan(ctx context.Context, plan TunnelExecutionPlan) (*http.Response, error) {
	_ = ctx
	control := plan.Prepared.TunnelControl
	switch control.TunnelStage {
	case tunnelStageRequestUploadTransferOpen:
		return &http.Response{StatusCode: http.StatusOK, Status: "200 OK", Header: http.Header{
			transferSessionIDHeader:    {"upload-session-partial"},
			transferDirectionHeader:    {transferDirectionUpload},
			transferAckOffsetHeader:    {"0"},
			transferResumeOffsetHeader: {"0"},
			transferWindowBytesHeader:  {"4"},
			transferTotalLengthHeader:  {strconv.FormatInt(plan.Prepared.BodyContentLength, 10)},
			"Content-Type":             {"application/json"},
		}, Body: io.NopCloser(strings.NewReader(`{"opened":true}`))}, nil
	case tunnelStageRequestUploadTransferChunk:
		var offset int64
		for _, item := range control.RequestMetadata {
			if strings.TrimSpace(item.Key) == transferOffsetHeader {
				offset, _ = strconv.ParseInt(strings.TrimSpace(item.Value), 10, 64)
			}
		}
		body, _ := base64.StdEncoding.DecodeString(strings.TrimSpace(control.BodyBase64))
		e.offsets = append(e.offsets, offset)
		e.lengths = append(e.lengths, len(body))
		ack := offset + int64(len(body))
		if len(e.offsets) == 1 {
			ack = 2
		}
		return &http.Response{StatusCode: http.StatusOK, Status: "200 OK", Header: http.Header{
			transferSessionIDHeader:    {"upload-session-partial"},
			transferDirectionHeader:    {transferDirectionUpload},
			transferAckOffsetHeader:    {strconv.FormatInt(ack, 10)},
			transferResumeOffsetHeader: {strconv.FormatInt(ack, 10)},
			transferWindowBytesHeader:  {"4"},
			"Content-Type":             {"application/json"},
		}, Body: io.NopCloser(strings.NewReader(`{"accepted":true}`))}, nil
	case tunnelStageRequestUploadTransferClose:
		return &http.Response{StatusCode: http.StatusCreated, Status: "201 Created", Header: http.Header{"Content-Type": {"application/json"}}, Body: io.NopCloser(strings.NewReader(`{"closed":true}`))}, nil
	default:
		return nil, fmt.Errorf("unexpected stage %s", control.TunnelStage)
	}
}

func TestServiceExecuteUploadObjectTransferRewindsOnPartialAck(t *testing.T) {
	svc := NewService(DefaultOptions(), passthroughRelay{}, nil, nil)
	exec := &partialAckUploadTunnelExecutor{}
	svc.tunnelExecutor = exec

	bodyPath := t.TempDir() + "/partial-ack.bin"
	payload := []byte("ABCDEFGH")
	if err := os.WriteFile(bodyPath, payload, 0o600); err != nil {
		t.Fatalf("write body: %v", err)
	}
	prepared := &PreparedRequest{RequestID: "req-upload-partial", TraceID: "trace-upload-partial", MappingID: "map-up", Mapping: Mapping{MappingID: "map-up", DeviceID: "34020000001320000001", Enabled: true, TargetBaseURL: "http://local.service/upload", ResponseMode: "auto"}, Method: http.MethodPost, Headers: http.Header{"Content-Type": {"application/octet-stream"}}, CompactedHeaders: http.Header{"Content-Type": {"application/octet-stream"}}, BodyTempFile: bodyPath, BodyContentLength: int64(len(payload))}
	resp, err := svc.executeUploadObjectTransfer(context.Background(), prepared)
	if err != nil {
		t.Fatalf("executeUploadObjectTransfer: %v", err)
	}
	defer resp.Body.Close()
	gotOffsets := fmt.Sprint(exec.offsets)
	wantOffsets := fmt.Sprint([]int64{0, 2, 6})
	if gotOffsets != wantOffsets {
		t.Fatalf("chunk offsets = %s, want %s", gotOffsets, wantOffsets)
	}
	gotLens := fmt.Sprint(exec.lengths)
	wantLens := fmt.Sprint([]int{4, 4, 2})
	if gotLens != wantLens {
		t.Fatalf("chunk lengths = %s, want %s", gotLens, wantLens)
	}
}
