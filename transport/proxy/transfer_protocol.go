package proxy

import (
	"context"
	"encoding/base64"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"strings"

	gb28181profile "httpoversip/transport/codec-sip/gb28181"
)

const (
	tunnelStageRequestTransferOpen        = "RequestTransferOpen"
	tunnelStageRequestTransferChunk       = "RequestTransferChunk"
	tunnelStageRequestTransferClose       = "RequestTransferClose"
	tunnelStageRequestUploadTransferOpen  = "RequestUploadTransferOpen"
	tunnelStageRequestUploadTransferChunk = "RequestUploadTransferChunk"
	tunnelStageRequestUploadTransferClose = "RequestUploadTransferClose"

	transferProtocolVersionHeader = "X-HOS-Transfer-Protocol"
	transferSessionIDHeader       = "X-HOS-Transfer-Session-ID"
	transferOffsetHeader          = "X-HOS-Transfer-Offset"
	transferLengthHeader          = "X-HOS-Transfer-Length"
	transferTotalLengthHeader     = "X-HOS-Transfer-Total-Length"
	transferDirectionHeader       = "X-HOS-Transfer-Direction"
	transferAckOffsetHeader       = "X-HOS-Transfer-Ack-Offset"
	transferResumeOffsetHeader    = "X-HOS-Transfer-Resume-Offset"
	transferWindowBytesHeader     = "X-HOS-Transfer-Window-Bytes"
	transferDeliveryFamilyHeader  = "X-HOS-Transfer-Delivery-Family"
	transferRTPListenIPHeader     = "X-HOS-RTP-Listen-IP"
	transferRTPListenPortHeader   = "X-HOS-RTP-Listen-Port"
	transferRTPTransferIDHeader   = "X-HOS-RTP-Transfer-ID"
	transferRTPPayloadBytesHeader = "X-HOS-RTP-Payload-Bytes"
	transferRTPProfileHeader      = "X-HOS-RTP-Profile"
)

const (
	transferDirectionDownload = "download"
	transferDirectionUpload   = "upload"
)

type remoteTransferSession struct {
	ID              string
	TotalLength     int64
	ContentType     string
	ETag            string
	LastModified    string
	AcceptRanges    bool
	AckOffset       int64
	ResumeOffset    int64
	WindowBytes     int64
	Direction       string
	DeliveryFamily  string
	RTPTransferID   string
	RTPPayloadBytes int
	RTPProfile      string
	Headers         http.Header
}

type rtpOpenAdvert struct {
	ListenIP     string
	ListenPort   int
	TransferID   string
	PayloadBytes int
	Profile      string
}

func buildTransferOpenControl(prepared *PreparedRequest, windowBytes int64) gb28181profile.DeviceControl {
	control := gb28181profile.DeviceControl{CmdType: "DeviceControl", TunnelStage: tunnelStageRequestTransferOpen, RequestID: buildRequestID(prepared) + "-xfer-open", RelatedCode: preparedTunnelRelatedCode(prepared), Method: http.MethodGet, RequestPath: safePath(prepared), RawQuery: safeRawQuery(prepared)}
	control.RequestMetadata = append(control.RequestMetadata,
		gb28181profile.HeaderKV{Key: transferProtocolVersionHeader, Value: "v1"},
		gb28181profile.HeaderKV{Key: transferDirectionHeader, Value: transferDirectionDownload},
		gb28181profile.HeaderKV{Key: transferWindowBytesHeader, Value: strconv.FormatInt(normalizedRangeFetchChunkSize(windowBytes), 10)},
	)
	return control
}

func buildTransferOpenControlWithRTP(prepared *PreparedRequest, windowBytes int64, advert rtpOpenAdvert, sessionID string) gb28181profile.DeviceControl {
	control := buildTransferOpenControl(prepared, windowBytes)
	// Keep RequestTransferOpen within the strict secure-boundary MTU budget.
	// The outer DeviceControl already carries RequestID/TunnelStage semantics, so
	// only carry the minimum RTP advert required to establish the data plane.
	if strings.TrimSpace(sessionID) != "" {
		control.RequestMetadata = append(control.RequestMetadata,
			gb28181profile.HeaderKV{Key: transferSessionIDHeader, Value: strings.TrimSpace(sessionID)},
		)
	}
	control.RequestMetadata = append(control.RequestMetadata,
		gb28181profile.HeaderKV{Key: transferRTPListenIPHeader, Value: strings.TrimSpace(advert.ListenIP)},
		gb28181profile.HeaderKV{Key: transferRTPListenPortHeader, Value: strconv.Itoa(advert.ListenPort)},
		gb28181profile.HeaderKV{Key: transferRTPTransferIDHeader, Value: strings.TrimSpace(advert.TransferID)},
		gb28181profile.HeaderKV{Key: transferRTPPayloadBytesHeader, Value: strconv.Itoa(advert.PayloadBytes)},
	)
	return control
}

func buildTransferChunkControl(prepared *PreparedRequest, sessionID string, rng byteRange, ackOffset int64, windowBytes int64) gb28181profile.DeviceControl {
	responseMode := preparedResponseControlMode(prepared)
	control := gb28181profile.DeviceControl{CmdType: "DeviceControl", TunnelStage: tunnelStageRequestTransferChunk, RequestID: fmt.Sprintf("%s-xfer-%d", buildRequestID(prepared), rng.start), IntentID: strings.TrimSpace(prepared.TraceID), RelatedCode: preparedTunnelRelatedCode(prepared), Method: http.MethodGet, ResponseMode: responseMode}
	control.RequestMetadata = append(control.RequestMetadata,
		gb28181profile.HeaderKV{Key: transferProtocolVersionHeader, Value: "v1"},
		gb28181profile.HeaderKV{Key: transferDirectionHeader, Value: transferDirectionDownload},
		gb28181profile.HeaderKV{Key: transferSessionIDHeader, Value: strings.TrimSpace(sessionID)},
		gb28181profile.HeaderKV{Key: transferOffsetHeader, Value: strconv.FormatInt(rng.start, 10)},
		gb28181profile.HeaderKV{Key: transferLengthHeader, Value: strconv.FormatInt(rng.len(), 10)},
		gb28181profile.HeaderKV{Key: transferAckOffsetHeader, Value: strconv.FormatInt(ackOffset, 10)},
		gb28181profile.HeaderKV{Key: transferWindowBytesHeader, Value: strconv.FormatInt(normalizedRangeFetchChunkSize(windowBytes), 10)},
	)
	return control
}

func buildTransferCloseControl(prepared *PreparedRequest, sessionID string) gb28181profile.DeviceControl {
	control := gb28181profile.DeviceControl{CmdType: "DeviceControl", TunnelStage: tunnelStageRequestTransferClose, RequestID: buildRequestID(prepared) + "-xfer-close", RelatedCode: preparedTunnelRelatedCode(prepared), Method: http.MethodDelete}
	control.RequestMetadata = appendSessionControlRequestMetadata(control.RequestMetadata, buildSessionCloseRequest(control.RequestID, sessionID))
	control.RequestMetadata = append(control.RequestMetadata,
		gb28181profile.HeaderKV{Key: transferProtocolVersionHeader, Value: "v1"},
		gb28181profile.HeaderKV{Key: transferDirectionHeader, Value: transferDirectionDownload},
		gb28181profile.HeaderKV{Key: transferSessionIDHeader, Value: strings.TrimSpace(sessionID)},
	)
	return control
}

func buildUploadTransferOpenControl(prepared *PreparedRequest) gb28181profile.DeviceControl {
	control := gb28181profile.DeviceControl{CmdType: "DeviceControl", TunnelStage: tunnelStageRequestUploadTransferOpen, RequestID: buildRequestID(prepared) + "-upload-open", RelatedCode: preparedTunnelRelatedCode(prepared), Method: firstString(strings.TrimSpace(prepared.Method), http.MethodPost), RequestPath: safePath(prepared), RawQuery: safeRawQuery(prepared), BodyContentType: firstString(prepared.Headers.Get("Content-Type"), "application/octet-stream"), ContentLength: prepared.BodyContentLength, BodyLength: prepared.BodyContentLength}
	control.RequestMetadata = append(control.RequestMetadata,
		gb28181profile.HeaderKV{Key: transferProtocolVersionHeader, Value: "v1"},
		gb28181profile.HeaderKV{Key: transferDirectionHeader, Value: transferDirectionUpload},
		gb28181profile.HeaderKV{Key: transferTotalLengthHeader, Value: strconv.FormatInt(prepared.BodyContentLength, 10)},
	)
	return control
}

func buildUploadTransferChunkControl(prepared *PreparedRequest, sessionID string, offset int64, payload []byte) gb28181profile.DeviceControl {
	responseMode := preparedResponseControlMode(prepared)
	control := gb28181profile.DeviceControl{CmdType: "DeviceControl", TunnelStage: tunnelStageRequestUploadTransferChunk, RequestID: fmt.Sprintf("%s-upload-%d", buildRequestID(prepared), offset), IntentID: strings.TrimSpace(prepared.TraceID), RelatedCode: preparedTunnelRelatedCode(prepared), Method: firstString(strings.TrimSpace(prepared.Method), http.MethodPost), ResponseMode: responseMode, BodyContentType: firstString(prepared.Headers.Get("Content-Type"), "application/octet-stream"), ContentLength: int64(len(payload)), BodyLength: int64(len(payload))}
	control.RequestMetadata = append(control.RequestMetadata,
		gb28181profile.HeaderKV{Key: transferProtocolVersionHeader, Value: "v1"},
		gb28181profile.HeaderKV{Key: transferDirectionHeader, Value: transferDirectionUpload},
		gb28181profile.HeaderKV{Key: transferSessionIDHeader, Value: strings.TrimSpace(sessionID)},
		gb28181profile.HeaderKV{Key: transferOffsetHeader, Value: strconv.FormatInt(offset, 10)},
		gb28181profile.HeaderKV{Key: transferLengthHeader, Value: strconv.Itoa(len(payload))},
	)
	if len(payload) > 0 {
		control.BodyBase64 = encodeTunnelBody(payload)
	}
	return control
}

func buildUploadTransferCloseControl(prepared *PreparedRequest, sessionID string) gb28181profile.DeviceControl {
	control := gb28181profile.DeviceControl{CmdType: "DeviceControl", TunnelStage: tunnelStageRequestUploadTransferClose, RequestID: buildRequestID(prepared) + "-upload-close", RelatedCode: preparedTunnelRelatedCode(prepared), Method: firstString(strings.TrimSpace(prepared.Method), http.MethodPost)}
	control.RequestMetadata = append(control.RequestMetadata,
		gb28181profile.HeaderKV{Key: transferProtocolVersionHeader, Value: "v1"},
		gb28181profile.HeaderKV{Key: transferDirectionHeader, Value: transferDirectionUpload},
		gb28181profile.HeaderKV{Key: transferSessionIDHeader, Value: strings.TrimSpace(sessionID)},
	)
	return control
}

func requestMetadataValue(control gb28181profile.DeviceControl, key string) string {
	for _, item := range control.RequestMetadata {
		if strings.EqualFold(strings.TrimSpace(item.Key), strings.TrimSpace(key)) {
			return strings.TrimSpace(item.Value)
		}
	}
	for _, item := range control.Headers {
		if strings.EqualFold(strings.TrimSpace(item.Key), strings.TrimSpace(key)) {
			return strings.TrimSpace(item.Value)
		}
	}
	return ""
}

func parseTransferSessionResponse(resp *http.Response) (remoteTransferSession, error) {
	if resp == nil {
		return remoteTransferSession{}, fmt.Errorf("nil transfer session response")
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return remoteTransferSession{}, fmt.Errorf("transfer open failed with status %d", resp.StatusCode)
	}
	item := remoteTransferSession{ID: firstNonEmpty(strings.TrimSpace(resp.Header.Get(transferSessionIDHeader)), strings.TrimSpace(headerValueFold(resp.Header, transferSessionIDHeader))), ContentType: firstNonEmpty(strings.TrimSpace(resp.Header.Get("Content-Type")), strings.TrimSpace(headerValueFold(resp.Header, "Content-Type"))), ETag: strings.TrimSpace(headerValueFold(resp.Header, "ETag")), LastModified: strings.TrimSpace(headerValueFold(resp.Header, "Last-Modified")), AcceptRanges: strings.EqualFold(strings.TrimSpace(headerValueFold(resp.Header, "Accept-Ranges")), "bytes"), AckOffset: parseContentLength(firstNonEmpty(resp.Header.Get(transferAckOffsetHeader), headerValueFold(resp.Header, transferAckOffsetHeader))), ResumeOffset: parseContentLength(firstNonEmpty(resp.Header.Get(transferResumeOffsetHeader), headerValueFold(resp.Header, transferResumeOffsetHeader))), WindowBytes: parseContentLength(firstNonEmpty(resp.Header.Get(transferWindowBytesHeader), headerValueFold(resp.Header, transferWindowBytesHeader))), Direction: firstNonEmpty(strings.TrimSpace(resp.Header.Get(transferDirectionHeader)), strings.TrimSpace(headerValueFold(resp.Header, transferDirectionHeader))), DeliveryFamily: firstNonEmpty(strings.TrimSpace(resp.Header.Get(transferDeliveryFamilyHeader)), strings.TrimSpace(headerValueFold(resp.Header, transferDeliveryFamilyHeader))), RTPTransferID: firstNonEmpty(strings.TrimSpace(resp.Header.Get(transferRTPTransferIDHeader)), strings.TrimSpace(headerValueFold(resp.Header, transferRTPTransferIDHeader))), RTPPayloadBytes: int(parseContentLength(firstNonEmpty(resp.Header.Get(transferRTPPayloadBytesHeader), headerValueFold(resp.Header, transferRTPPayloadBytesHeader)))), RTPProfile: firstNonEmpty(strings.TrimSpace(resp.Header.Get(transferRTPProfileHeader)), strings.TrimSpace(headerValueFold(resp.Header, transferRTPProfileHeader))), Headers: resp.Header.Clone()}
	if item.ID == "" {
		return remoteTransferSession{}, fmt.Errorf("missing transfer session id")
	}
	if strings.EqualFold(strings.TrimSpace(item.DeliveryFamily), "rtp") {
		if strings.TrimSpace(item.RTPTransferID) == "" {
			return remoteTransferSession{}, fmt.Errorf("rtp delivery missing rtp_transfer_id")
		}
		if item.RTPPayloadBytes <= 0 {
			return remoteTransferSession{}, fmt.Errorf("rtp delivery missing rtp_payload_bytes")
		}
		if strings.TrimSpace(item.RTPProfile) == "" {
			return remoteTransferSession{}, fmt.Errorf("rtp delivery missing rtp_profile")
		}
	}
	if total := parseContentLength(firstNonEmpty(resp.Header.Get(transferTotalLengthHeader), headerValueFold(resp.Header, transferTotalLengthHeader))); total > 0 {
		item.TotalLength = total
	} else if total := parseContentLength(resp.Header.Get("Content-Length")); total > 0 {
		item.TotalLength = total
	}
	sessionMsg := sessionControlFromRemoteResponse(resp)
	if strings.TrimSpace(item.ID) == "" {
		item.ID = firstNonEmpty(strings.TrimSpace(sessionMsg.SessionID), strings.TrimSpace(sessionMsg.RequestID), item.ID)
	}
	if item.TotalLength <= 0 && !strings.EqualFold(strings.TrimSpace(item.Direction), transferDirectionUpload) {
		if strings.EqualFold(strings.TrimSpace(sessionMsg.Type), sessionControlTypeOpenAck) && strings.EqualFold(strings.TrimSpace(sessionMsg.Status), sessionControlStatusAccepted) && (strings.TrimSpace(sessionMsg.TotalLengthMode) == sessionTotalLengthModeUnknown || sessionControlAcceptsImplicitData(sessionMsg)) {
			return item, nil
		}
		if strings.EqualFold(strings.TrimSpace(item.DeliveryFamily), "rtp") {
			return item, nil
		}
		return remoteTransferSession{}, fmt.Errorf("missing positive transfer total length")
	}
	return item, nil
}

func fallbackTransferSessionSeed(requestID string, totalLength int64) string {
	basis := strings.TrimSpace(requestID)
	if basis == "" {
		return ""
	}
	if totalLength > 0 {
		basis += fmt.Sprintf("|%d", totalLength)
	}
	return basis
}

func fallbackTransferSessionID(control gb28181profile.DeviceControl, resp *http.Response) string {
	if strings.TrimSpace(control.RequestID) == "" {
		return ""
	}
	switch strings.TrimSpace(control.TunnelStage) {
	case tunnelStageRequestTransferOpen, tunnelStageRequestUploadTransferOpen:
	default:
		return ""
	}
	var total int64
	if resp != nil {
		total = parseContentLength(firstNonEmpty(resp.Header.Get(transferTotalLengthHeader), headerValueFold(resp.Header, transferTotalLengthHeader)))
	}
	return compactTransferSessionID(fallbackTransferSessionSeed(strings.TrimSpace(control.RequestID), total))
}

func executePreparedTransferControl(ctx context.Context, s *Service, prepared *PreparedRequest, control gb28181profile.DeviceControl) (*http.Response, error) {
	if s == nil || s.relay == nil || s.tunnelExecutor == nil {
		return nil, fmt.Errorf("tunnel execution is not configured")
	}
	if err := validateTransferControlSchema(control); err != nil {
		return nil, err
	}
	if err := s.enforceTransferControlBudget(prepared, control); err != nil {
		return nil, err
	}
	clone := prepared.CloneShallow()
	clone.TunnelControl = control
	plan, err := s.relay.PlanRequest(control)
	if err != nil {
		return nil, err
	}
	resp, err := s.tunnelExecutor.ExecutePlan(ctx, TunnelExecutionPlan{Prepared: clone, Plan: plan})
	if err != nil {
		return nil, err
	}
	if resp != nil && strings.TrimSpace(firstNonEmpty(resp.Header.Get(transferSessionIDHeader), headerValueFold(resp.Header, transferSessionIDHeader))) == "" {
		if fallback := fallbackTransferSessionID(control, resp); strings.TrimSpace(fallback) != "" {
			resp.Header.Set(transferSessionIDHeader, fallback)
		}
	}
	return resp, nil
}

func parseTransferProgressResponse(resp *http.Response) (remoteTransferSession, error) {
	if resp == nil {
		return remoteTransferSession{}, fmt.Errorf("nil transfer progress response")
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		body, _ := io.ReadAll(io.LimitReader(resp.Body, 4096))
		return remoteTransferSession{}, fmt.Errorf("transfer progress failed with status %d: %s", resp.StatusCode, strings.TrimSpace(string(body)))
	}
	return parseTransferSessionResponse(resp)
}

func encodeTunnelBody(payload []byte) string {
	if len(payload) == 0 {
		return ""
	}
	return base64.StdEncoding.EncodeToString(payload)
}
