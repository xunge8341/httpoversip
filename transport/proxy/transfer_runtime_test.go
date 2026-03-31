package proxy

import (
	"context"
	"errors"
	"net/http"
	"net/url"
	"os"
	"strconv"
	"testing"
	"time"

	gb28181profile "httpoversip/transport/codec-sip/gb28181"
)

func TestInboundUploadTransferRuntimePruneExpiredRemovesTempFile(t *testing.T) {
	rt := newInboundUploadTransferRuntime()
	path, err := createUploadBodyTempFile()
	if err != nil {
		t.Fatalf("create temp file: %v", err)
	}
	rt.sessions["upload-1"] = &inboundUploadTransferSession{ID: "upload-1", BodyPath: path, LastAccessAt: time.Now().UTC().Add(-10 * time.Minute)}
	if removed := rt.pruneExpired(time.Now().UTC(), time.Minute); removed != 1 {
		t.Fatalf("expected one removed upload session, got %d", removed)
	}
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Fatalf("expected temp file removed, err=%v", err)
	}
}

func TestOriginTransferRuntimePruneExpiredRemovesIdleSession(t *testing.T) {
	rt := newOriginTransferRuntime()
	rt.sessions["download-1"] = &originTransferSession{ID: "download-1", LastAccessAt: time.Now().UTC().Add(-10 * time.Minute)}
	if removed := rt.pruneExpired(time.Now().UTC(), time.Minute); removed != 1 {
		t.Fatalf("expected one removed session, got %d", removed)
	}
	if _, ok := rt.sessions["download-1"]; ok {
		t.Fatalf("expected session removed")
	}
}

func TestServiceDefaultOptionsIncludeTransferSessionIdleTimeout(t *testing.T) {
	options := DefaultOptions()
	if options.TransferSessionIdleTimeout <= 0 {
		t.Fatalf("expected positive transfer session idle timeout")
	}
}

func TestInboundTunnelRequestHandlerUsesConfiguredTransferRuntimeOptions(t *testing.T) {
	options := DefaultOptions()
	options.RangeFetchChunkBytes = 96 * 1024
	options.TransferSessionIdleTimeout = 25 * time.Millisecond
	handler := NewInboundTunnelRequestHandler(fakeMappingLookup{mapping: Mapping{MappingID: "map-up", DeviceID: "34020000001320000001", Enabled: true, TargetBaseURL: "http://local.service/upload"}}, fakeExecutor{}, passthroughRelay{}, options, nil)
	handler.transfers.sessions["expired-download"] = &originTransferSession{ID: "expired-download", LastAccessAt: time.Now().UTC().Add(-time.Minute)}
	path, err := createUploadBodyTempFile()
	if err != nil {
		t.Fatalf("create temp file: %v", err)
	}
	handler.uploads.sessions["expired-upload"] = &inboundUploadTransferSession{ID: "expired-upload", BodyPath: path, LastAccessAt: time.Now().UTC().Add(-time.Minute)}
	controls, err := handler.HandleTunnelRequest(context.Background(), gb28181profile.DeviceControl{RequestID: "req-up-open", RelatedCode: "map-up", Method: http.MethodPost, TunnelStage: tunnelStageRequestUploadTransferOpen, RequestPath: "/videos/ingest", BodyContentType: "application/octet-stream", RequestMetadata: []gb28181profile.HeaderKV{{Key: transferTotalLengthHeader, Value: "11"}}})
	if err != nil {
		t.Fatalf("HandleTunnelRequest: %v", err)
	}
	if _, ok := handler.transfers.sessions["expired-download"]; ok {
		t.Fatalf("expected stale download transfer pruned using configured idle timeout")
	}
	if _, ok := handler.uploads.sessions["expired-upload"]; ok {
		t.Fatalf("expected stale upload transfer pruned using configured idle timeout")
	}
	last := controls[len(controls)-1]
	if got, want := findControlHeader(last, transferWindowBytesHeader), strconv.FormatInt(normalizedRangeFetchChunkSize(options.RangeFetchChunkBytes), 10); got != want {
		t.Fatalf("transfer window = %s, want %s", got, want)
	}
}

func TestUploadTransferOpenUsesConfiguredWindowBytes(t *testing.T) {
	options := DefaultOptions()
	options.RangeFetchChunkBytes = 80 * 1024
	handler := NewInboundTunnelRequestHandler(fakeMappingLookup{mapping: Mapping{MappingID: "map-up", DeviceID: "34020000001320000001", Enabled: true, TargetBaseURL: "http://local.service/upload"}}, fakeExecutor{}, passthroughRelay{}, options, nil)
	controls, err := handler.HandleTunnelRequest(context.Background(), gb28181profile.DeviceControl{RequestID: "req-up-open", RelatedCode: "map-up", Method: http.MethodPost, TunnelStage: tunnelStageRequestUploadTransferOpen, RequestPath: "/videos/ingest", BodyContentType: "application/octet-stream", RequestMetadata: []gb28181profile.HeaderKV{{Key: transferTotalLengthHeader, Value: "10"}}})
	if err != nil {
		t.Fatalf("HandleTunnelRequest: %v", err)
	}
	last := controls[len(controls)-1]
	if got, want := findControlHeader(last, transferWindowBytesHeader), strconv.FormatInt(normalizedRangeFetchChunkSize(options.RangeFetchChunkBytes), 10); got != want {
		t.Fatalf("transfer window = %s, want %s", got, want)
	}
}

func TestServiceSnapshotTransfersIncludesUploadSessionsAndOptions(t *testing.T) {
	options := DefaultOptions()
	options.RangeFetchChunkBytes = 64 * 1024
	options.TransferSessionIdleTimeout = 75 * time.Second
	svc := NewService(options, nil, nil, nil)
	path, err := createUploadBodyTempFile()
	if err != nil {
		t.Fatalf("create temp file: %v", err)
	}
	defer os.Remove(path)
	svc.inboundUploads.sessions["upload-1"] = &inboundUploadTransferSession{
		ID:            "upload-1",
		Prepared:      &PreparedRequest{MappingID: "map-1", Method: http.MethodPost, TargetURL: mustParseURL(t, "http://example.invalid/upload")},
		BodyPath:      path,
		BytesReceived: 1234,
		AckOffset:     1024,
		TotalLength:   2048,
		WindowBytes:   64 * 1024,
		ContentType:   "application/octet-stream",
		CreatedAt:     time.Now().UTC(),
		LastAccessAt:  time.Now().UTC(),
	}
	snap := svc.SnapshotTransfers()
	if got, want := snap.RangeFetchChunkBytes, int64(64*1024); got != want {
		t.Fatalf("RangeFetchChunkBytes = %d, want %d", got, want)
	}
	if got, want := snap.TransferSessionIdleTimeoutMS, int64((75 * time.Second).Milliseconds()); got != want {
		t.Fatalf("TransferSessionIdleTimeoutMS = %d, want %d", got, want)
	}
	if got, want := snap.ActiveUploadCount, 1; got != want {
		t.Fatalf("ActiveUploadCount = %d, want %d", got, want)
	}
	if got, want := snap.ActiveUploadBytesReceived, int64(1234); got != want {
		t.Fatalf("ActiveUploadBytesReceived = %d, want %d", got, want)
	}
	if len(snap.ActiveUploadSessions) != 1 || snap.ActiveUploadSessions[0].MappingID != "map-1" {
		t.Fatalf("unexpected upload sessions snapshot: %+v", snap.ActiveUploadSessions)
	}
}

func mustParseURL(t *testing.T, raw string) *url.URL {
	t.Helper()
	u, err := url.Parse(raw)
	if err != nil {
		t.Fatalf("parse url: %v", err)
	}
	return u
}

func TestTransferRuntimeTracksAbortAndVideoMetrics(t *testing.T) {
	rt := newTransferRuntime()
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	id := rt.begin(TransferSession{
		ID:          "playback-1",
		MappingID:   "map-1",
		DeviceID:    "device-1",
		Category:    TransferCategoryPlayback,
		Method:      http.MethodGet,
		RangeStart:  10,
		RangeEnd:    20,
		TotalLength: 100,
		StartedAt:   time.Now().UTC().Add(-50 * time.Millisecond),
	}, cancel)

	rt.updateWindows(id, 64, 96)
	rt.observeRange(id, true, true)
	rt.reserveBacklog(id, 32)
	rt.observeFirstByte(id)
	rt.observeBytes(id, 16)
	rt.observeChunk(id, time.Second)
	rt.releaseBacklog(id, 32)
	rt.abort(id, "client_cancel")
	select {
	case <-ctx.Done():
	default:
		t.Fatalf("expected abort to cancel transfer context")
	}
	rt.finish(id, context.Canceled)

	snapshot := rt.snapshot()
	if got, want := snapshot.TransferAbortTotal, uint64(1); got != want {
		t.Fatalf("TransferAbortTotal = %d, want %d", got, want)
	}
	if got, want := snapshot.Range206Total, uint64(1); got != want {
		t.Fatalf("Range206Total = %d, want %d", got, want)
	}
	if got, want := snapshot.RangeSeekTotal, uint64(1); got != want {
		t.Fatalf("RangeSeekTotal = %d, want %d", got, want)
	}
	if got, want := snapshot.PlaybackStallTotal, uint64(1); got != want {
		t.Fatalf("PlaybackStallTotal = %d, want %d", got, want)
	}
	if got := snapshot.FirstByteLatencyMS; got <= 0 {
		t.Fatalf("expected FirstByteLatencyMS > 0, got %d", got)
	}
	if got := snapshot.SeekLatencyMS; got <= 0 {
		t.Fatalf("expected SeekLatencyMS > 0, got %d", got)
	}
	if got, want := snapshot.AbortedBytesTotal, int64(16); got != want {
		t.Fatalf("AbortedBytesTotal = %d, want %d", got, want)
	}
	if got, want := snapshot.AbortReasons["client_cancel"], uint64(1); got != want {
		t.Fatalf("AbortReasons[client_cancel] = %d, want %d", got, want)
	}
	if got := snapshot.ActiveCount; got != 0 {
		t.Fatalf("expected no active sessions after finish, got %d", got)
	}
	if got := classifyTransferAbortReason(errors.New("write: broken pipe")); got != "downstream_disconnect" {
		t.Fatalf("classifyTransferAbortReason() = %q, want downstream_disconnect", got)
	}
}
