package proxy

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"strings"
	"time"
)

type byteRange struct{ start, end int64 }

func (r byteRange) len() int64 {
	if r.end < r.start {
		return 0
	}
	return r.end - r.start + 1
}

func (s *Service) shouldStreamLargeObject(prepared *PreparedRequest) bool {
	if s == nil || prepared == nil {
		return false
	}
	if !strings.EqualFold(strings.TrimSpace(prepared.Method), http.MethodGet) || prepared.HasBody() || strings.TrimSpace(prepared.Headers.Get(InternalRangeFetchHeader)) != "" {
		return false
	}
	mode := strings.ToLower(strings.TrimSpace(prepared.Mapping.ResponseMode))
	if mode == "rtp" || mode == "none" {
		return false
	}
	if isPlaybackPreparedRequest(prepared) {
		return true
	}
	inlineBudget := int64(recommendedInlineBudgetBytes(s.options))
	if prepared.MaxResponseBodyBytes > 0 && prepared.MaxResponseBodyBytes > inlineBudget {
		return true
	}
	return strings.EqualFold(strings.TrimSpace(prepared.DeliveryDecision.ResponseControlMode), "fragmented")
}

func (s *Service) executeLargeObjectRangeStream(ctx context.Context, prepared *PreparedRequest) (*http.Response, error) {
	streamCtx, cancel := context.WithCancel(ctx)
	windowBytes := s.resolveTransferWindowBytes(prepared)
	remote, err := s.openRemoteTransferSession(streamCtx, prepared, windowBytes)
	if err != nil {
		cancel()
		return nil, err
	}
	rng, partial, err := parseRequestedRange(prepared.Headers.Get("Range"), remote.TotalLength)
	if err != nil {
		s.closeRemoteTransferSessionBestEffort(prepared, remote.ID)
		cancel()
		return invalidRangeResponse(objectProbe{totalLength: remote.TotalLength}, err.Error()), nil
	}
	if partial && !shouldHonorIfRange(prepared.Headers.Get("If-Range"), remote.Headers) {
		partial = false
	}
	if !partial {
		rng = byteRange{start: 0, end: remote.TotalLength - 1}
	}
	headers := make(http.Header)
	copyResponseHeaders(headers, remote.Headers)
	headers.Set("Accept-Ranges", "bytes")
	headers.Del("Content-Length")
	headers.Del("Content-Range")
	headers.Set("Content-Length", strconv.FormatInt(rng.len(), 10))
	transferID := firstString(prepared.Headers.Get(DownloadTransferIDHeader), remote.ID, buildRequestID(prepared))
	headers.Set(DownloadTransferIDHeader, transferID)
	statusCode := http.StatusOK
	if partial {
		statusCode = http.StatusPartialContent
		headers.Set("Content-Range", fmt.Sprintf("bytes %d-%d/%d", rng.start, rng.end, remote.TotalLength))
	}
	deviceWindowBytes := s.resolveDeviceWindowBytes(prepared)
	chunkSizeBytes := s.resolveRangeStreamChunkBytes(prepared, rng.len())
	session := TransferSession{
		ID:                transferID,
		MappingID:         strings.TrimSpace(prepared.MappingID),
		DeviceID:          strings.TrimSpace(prepared.Mapping.DeviceID),
		Category:          transferCategoryFromPrepared(prepared),
		Method:            strings.TrimSpace(prepared.Method),
		RangeStart:        rng.start,
		RangeEnd:          rng.end,
		TotalLength:       remote.TotalLength,
		ChunkSizeBytes:    chunkSizeBytes,
		WindowBytes:       windowBytes,
		DeviceWindowBytes: deviceWindowBytes,
	}
	if s.transfers != nil {
		session.ID = s.transfers.begin(session, cancel)
		s.transfers.updateWindows(session.ID, windowBytes, deviceWindowBytes)
		s.transfers.observeRange(session.ID, partial, partial && rng.start > 0)
		headers.Set(DownloadTransferIDHeader, session.ID)
	}
	pr, pw := io.Pipe()
	streamID := headers.Get(DownloadTransferIDHeader)
	go func() {
		err := s.streamRemoteTransferChunks(streamCtx, pw, prepared, remote, rng, streamID, chunkSizeBytes)
		s.closeRemoteTransferSessionBestEffort(prepared, remote.ID)
		_ = pw.CloseWithError(err)
		if s.transfers != nil {
			s.transfers.finish(streamID, err)
		}
	}()
	body := newAbortableReadCloser(pr, func() {
		if s.transfers != nil {
			s.transfers.abort(streamID, "client_cancel")
		} else {
			cancel()
		}
	})
	return &http.Response{StatusCode: statusCode, Status: fmt.Sprintf("%d %s", statusCode, http.StatusText(statusCode)), Header: headers, Body: body, ContentLength: rng.len()}, nil
}

func (s *Service) openRemoteTransferSession(ctx context.Context, prepared *PreparedRequest, windowBytes int64) (remoteTransferSession, error) {
	resp, err := executePreparedTransferControl(ctx, s, prepared, buildTransferOpenControl(prepared, windowBytes))
	if err != nil {
		return remoteTransferSession{}, err
	}
	defer resp.Body.Close()
	_, _ = io.Copy(io.Discard, resp.Body)
	return parseTransferSessionResponse(resp)
}

func (s *Service) closeRemoteTransferSession(ctx context.Context, prepared *PreparedRequest, sessionID string) error {
	if strings.TrimSpace(sessionID) == "" {
		return nil
	}
	resp, err := executePreparedTransferControl(ctx, s, prepared, buildTransferCloseControl(prepared, sessionID))
	if resp != nil && resp.Body != nil {
		defer resp.Body.Close()
		_, _ = io.Copy(io.Discard, resp.Body)
	}
	return err
}

func (s *Service) streamRemoteTransferChunks(ctx context.Context, dst *io.PipeWriter, prepared *PreparedRequest, remote remoteTransferSession, rng byteRange, transferID string, chunkSize int64) error {
	if chunkSize <= 0 {
		chunkSize = s.resolveRangeStreamChunkBytes(prepared, rng.len())
	}
	ackOffset := rng.start
	category := classifyBudgetCategory(prepared)
	for start := rng.start; start <= rng.end; start += chunkSize {
		end := start + chunkSize - 1
		if end > rng.end {
			end = rng.end
		}
		length := end - start + 1
		if err := s.shapeTransfer(ctx, category, length); err != nil {
			return err
		}
		releaseWindow, err := s.reserveTransferWindow(ctx, category, strings.TrimSpace(prepared.Mapping.DeviceID), strings.TrimSpace(transferID), length)
		if err != nil {
			return err
		}
		if s.transfers != nil && transferID != "" {
			s.transfers.reserveBacklog(transferID, length)
		}
		chunkStartedAt := time.Now().UTC()
		resp, err := executePreparedTransferControl(ctx, s, prepared, buildTransferChunkControl(prepared, remote.ID, byteRange{start: start, end: end}, ackOffset, chunkSize))
		if err != nil {
			releaseWindow()
			if s.transfers != nil && transferID != "" {
				s.transfers.releaseBacklog(transferID, length)
			}
			return err
		}
		func() {
			defer resp.Body.Close()
			var copied int64
			buffer := getTransferCopyBuffer(minPositiveInt64(length, defaultTransferCopyBufferBytes))
			defer putTransferCopyBuffer(buffer)
			copied, err = io.CopyBuffer(dst, resp.Body, buffer)
			if copied > 0 {
				if s.transfers != nil && transferID != "" {
					s.transfers.observeFirstByte(transferID)
					s.transfers.observeBytes(transferID, copied)
					s.transfers.observeChunk(transferID, time.Since(chunkStartedAt))
				}
				ackOffset += copied
			}
		}()
		releaseWindow()
		if s.transfers != nil && transferID != "" {
			s.transfers.releaseBacklog(transferID, length)
		}
		if err != nil {
			return err
		}
	}
	return nil
}

type objectProbe struct{ totalLength int64 }

func invalidRangeResponse(probe objectProbe, reason string) *http.Response {
	headers := make(http.Header)
	headers.Set("Accept-Ranges", "bytes")
	if probe.totalLength > 0 {
		headers.Set("Content-Range", fmt.Sprintf("bytes */%d", probe.totalLength))
	}
	payload := []byte(reason + "\n")
	headers.Set("Content-Type", "text/plain; charset=utf-8")
	headers.Set("Content-Length", strconv.Itoa(len(payload)))
	return &http.Response{StatusCode: http.StatusRequestedRangeNotSatisfiable, Status: fmt.Sprintf("%d %s", http.StatusRequestedRangeNotSatisfiable, http.StatusText(http.StatusRequestedRangeNotSatisfiable)), Header: headers, Body: io.NopCloser(strings.NewReader(string(payload))), ContentLength: int64(len(payload))}
}

func shouldHonorIfRange(value string, headers http.Header) bool {
	trimmed := strings.TrimSpace(value)
	if trimmed == "" {
		return true
	}
	if lastModified := strings.TrimSpace(headerValueFold(headers, "Last-Modified")); lastModified != "" && trimmed == lastModified {
		return true
	}
	if etag := strings.TrimSpace(headerValueFold(headers, "ETag")); etag != "" {
		return trimmed == etag
	}
	if lastModified := strings.TrimSpace(headerValueFold(headers, "Last-Modified")); lastModified != "" {
		return trimmed == lastModified
	}
	return false
}

func headerValueFold(headers http.Header, key string) string {
	if headers == nil {
		return ""
	}
	for k, values := range headers {
		if !strings.EqualFold(strings.TrimSpace(k), strings.TrimSpace(key)) || len(values) == 0 {
			continue
		}
		return strings.TrimSpace(values[0])
	}
	return ""
}

func parseRequestedRange(header string, total int64) (byteRange, bool, error) {
	header = strings.TrimSpace(header)
	if header == "" {
		return byteRange{}, false, nil
	}
	if !strings.HasPrefix(strings.ToLower(header), "bytes=") {
		return byteRange{}, false, fmt.Errorf("unsupported range header %q", header)
	}
	items := strings.Split(strings.TrimSpace(header[len("bytes="):]), ",")
	if len(items) != 1 {
		return byteRange{}, false, fmt.Errorf("multi-range requests are not supported")
	}
	part := strings.TrimSpace(items[0])
	i := strings.IndexByte(part, '-')
	if i < 0 {
		return byteRange{}, false, fmt.Errorf("invalid range header %q", header)
	}
	left, right := strings.TrimSpace(part[:i]), strings.TrimSpace(part[i+1:])
	if left == "" {
		suffix, err := strconv.ParseInt(right, 10, 64)
		if err != nil || suffix <= 0 || suffix > total {
			return byteRange{}, false, fmt.Errorf("invalid suffix range %q", header)
		}
		return byteRange{start: total - suffix, end: total - 1}, true, nil
	}
	start, err := strconv.ParseInt(left, 10, 64)
	if err != nil || start < 0 || start >= total {
		return byteRange{}, false, fmt.Errorf("invalid range start %q", header)
	}
	if right == "" {
		return byteRange{start: start, end: total - 1}, true, nil
	}
	end, err := strconv.ParseInt(right, 10, 64)
	if err != nil || end < start {
		return byteRange{}, false, fmt.Errorf("invalid range end %q", header)
	}
	if end >= total {
		end = total - 1
	}
	return byteRange{start: start, end: end}, true, nil
}

func parseContentLength(value string) int64 {
	value = strings.TrimSpace(value)
	if value == "" {
		return 0
	}
	n, _ := strconv.ParseInt(value, 10, 64)
	return n
}

func parseContentRangeTotal(value string) (int64, bool) {
	trimmed := strings.TrimSpace(value)
	if trimmed == "" {
		return 0, false
	}
	i := strings.LastIndexByte(trimmed, '/')
	if i < 0 || i == len(trimmed)-1 {
		return 0, false
	}
	total, err := strconv.ParseInt(strings.TrimSpace(trimmed[i+1:]), 10, 64)
	if err != nil || total <= 0 {
		return 0, false
	}
	return total, true
}

func transferCategoryFromPrepared(prepared *PreparedRequest) TransferCategory {
	if isPlaybackPreparedRequest(prepared) {
		return TransferCategoryPlayback
	}
	return TransferCategoryDownload
}

func maxInt64(a, b int64) int64 {
	if a > b {
		return a
	}
	return b
}
