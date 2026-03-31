package gb28181

import (
	"strconv"
	"strings"

	"httpoversip/transport"
	gb28181profile "httpoversip/transport/codec-sip/gb28181"
)

const (
	controlStageHeader        = "X-HC-S"
	controlRequestIDHeader    = "X-HC-R"
	controlStatusCodeHeader   = "X-HC-C"
	controlReasonHeader       = "X-HC-N"
	controlMethodHeader       = "X-HC-M"
	controlRequestPathHeader  = "X-HC-P"
	controlRawQueryHeader     = "X-HC-Q"
	controlRelatedCodeHeader  = "X-HC-K"
	controlIntentIDHeader     = "X-HC-I"
	controlResponseModeHeader = "X-HC-O"

	legacyControlStageHeader        = "X-HOS-Control-Tunnel-Stage"
	legacyControlRequestIDHeader    = "X-HOS-Control-Request-ID"
	legacyControlStatusCodeHeader   = "X-HOS-Control-Status-Code"
	legacyControlReasonHeader       = "X-HOS-Control-Reason"
	legacyControlMethodHeader       = "X-HOS-Control-Method"
	legacyControlRequestPathHeader  = "X-HOS-Control-Request-Path"
	legacyControlRawQueryHeader     = "X-HOS-Control-Raw-Query"
	legacyControlRelatedCodeHeader  = "X-HOS-Control-Related-Code"
	legacyControlIntentIDHeader     = "X-HOS-Control-Intent-ID"
	legacyControlResponseModeHeader = "X-HOS-Control-Response-Mode"
	controlAckMarkerHeader          = "X-HC-A"
	legacyControlAckMarkerHeader    = "X-HOS-Control-Ack"

	controlAckStageHeader      = controlStageHeader
	controlAckRequestIDHeader  = controlRequestIDHeader
	controlAckStatusCodeHeader = controlStatusCodeHeader
)

func getControlHeader(packet *transport.Packet, primary, legacy string) string {
	if packet == nil {
		return ""
	}
	if value := strings.TrimSpace(packet.Header(primary)); value != "" {
		return value
	}
	return strings.TrimSpace(packet.Header(legacy))
}

func setControlHeader(packet *transport.Packet, primary, legacy, value string) {
	if packet == nil {
		return
	}
	key := strings.TrimSpace(primary)
	legacy = strings.TrimSpace(legacy)
	value = strings.TrimSpace(value)
	if key == "" || value == "" {
		return
	}
	packet.Headers[key] = []string{value}
	if legacy != "" {
		delete(packet.Headers, legacy)
	}
}

func compactControlForWire(control gb28181profile.DeviceControl) gb28181profile.DeviceControl {
	if !isCompactControlOnlyWireControl(control) {
		return control
	}
	compact := control
	compact.IntentID = ""
	compact.RelatedCode = ""
	compact.Method = ""
	compact.RequestPath = ""
	compact.RawQuery = ""
	compact.ResponseMode = ""
	compact.DeviceID = ""
	compact.Headers = nil
	compact.RequestMetadata = nil
	compact.BodyBase64 = ""
	compact.BodyContentType = ""
	compact.ContentLength = 0
	compact.BodyLength = 0
	return compact
}

func decorateCompactControlRequestHeaders(packet *transport.Packet, control gb28181profile.DeviceControl) {
	if packet == nil || !isCompactControlOnlyWireControl(control) {
		return
	}
	packet.EnsureInitialized()
	setControlHeader(packet, controlStageHeader, legacyControlStageHeader, control.TunnelStage)
	setControlHeader(packet, controlRequestIDHeader, legacyControlRequestIDHeader, control.RequestID)
	setControlHeader(packet, controlMethodHeader, legacyControlMethodHeader, control.Method)
	setControlHeader(packet, controlRequestPathHeader, legacyControlRequestPathHeader, control.RequestPath)
	setControlHeader(packet, controlRawQueryHeader, legacyControlRawQueryHeader, control.RawQuery)
	setControlHeader(packet, controlRelatedCodeHeader, legacyControlRelatedCodeHeader, control.RelatedCode)
	if isCompactTransferManagementResponse(control) {
		statusCode := control.StatusCode
		if statusCode <= 0 {
			statusCode = 200
		}
		setControlHeader(packet, controlStatusCodeHeader, legacyControlStatusCodeHeader, strconv.Itoa(statusCode))
		setControlHeader(packet, controlReasonHeader, legacyControlReasonHeader, control.Reason)
		for _, header := range control.Headers {
			key := strings.TrimSpace(header.Key)
			value := strings.TrimSpace(header.Value)
			if key == "" || value == "" || !isPromotedTransferHeader(key) {
				continue
			}
			packet.Headers[key] = []string{value}
		}
	}
}

func mergeCompactControlRequestHeaders(packet *transport.Packet, control *gb28181profile.DeviceControl) {
	if packet == nil || control == nil {
		return
	}
	if strings.TrimSpace(control.TunnelStage) == "" {
		control.TunnelStage = strings.TrimSpace(getControlHeader(packet, controlStageHeader, legacyControlStageHeader))
	}
	if strings.TrimSpace(control.RequestID) == "" {
		control.RequestID = firstNonEmpty(
			strings.TrimSpace(getControlHeader(packet, controlRequestIDHeader, legacyControlRequestIDHeader)),
			strings.TrimSpace(packet.Header("Call-ID")),
			transport.AttrString(packet.Attrs, transport.AttrRequestID),
			packet.SessionID,
		)
	}
	if strings.TrimSpace(control.Method) == "" {
		control.Method = strings.TrimSpace(getControlHeader(packet, controlMethodHeader, legacyControlMethodHeader))
	}
	if strings.TrimSpace(control.RequestPath) == "" {
		control.RequestPath = strings.TrimSpace(getControlHeader(packet, controlRequestPathHeader, legacyControlRequestPathHeader))
	}
	if strings.TrimSpace(control.RawQuery) == "" {
		control.RawQuery = strings.TrimSpace(getControlHeader(packet, controlRawQueryHeader, legacyControlRawQueryHeader))
	}
	if strings.TrimSpace(control.RelatedCode) == "" {
		control.RelatedCode = strings.TrimSpace(getControlHeader(packet, controlRelatedCodeHeader, legacyControlRelatedCodeHeader))
	}
	if strings.TrimSpace(control.IntentID) == "" {
		control.IntentID = strings.TrimSpace(getControlHeader(packet, controlIntentIDHeader, legacyControlIntentIDHeader))
	}
	if strings.TrimSpace(control.ResponseMode) == "" {
		control.ResponseMode = strings.TrimSpace(getControlHeader(packet, controlResponseModeHeader, legacyControlResponseModeHeader))
	}
	if control.StatusCode <= 0 {
		if statusCode, err := strconv.Atoi(strings.TrimSpace(getControlHeader(packet, controlStatusCodeHeader, legacyControlStatusCodeHeader))); err == nil && statusCode > 0 {
			control.StatusCode = statusCode
		}
	}
	if strings.TrimSpace(control.Reason) == "" {
		control.Reason = strings.TrimSpace(getControlHeader(packet, controlReasonHeader, legacyControlReasonHeader))
	}
	if strings.TrimSpace(control.CmdType) == "" {
		control.CmdType = "DeviceControl"
	}
	if strings.TrimSpace(control.DeviceID) == "" {
		control.DeviceID = firstNonEmpty(extractSIPUser(packet.Header("From")), extractSIPUser(packet.Header("To")))
	}
}

func isCompactControlOnlyWireControl(control gb28181profile.DeviceControl) bool {
	stage := strings.TrimSpace(control.TunnelStage)
	if isCompactTransferManagementResponse(control) {
		return true
	}
	if stage == TunnelStageResponseEnd || stage == TunnelStageResponseStart {
		return false
	}
	return isControlOnlyTransferStage(stage)
}

func isCompactTransferManagementResponse(control gb28181profile.DeviceControl) bool {
	stage := strings.TrimSpace(control.TunnelStage)
	if stage != TunnelStageResponseEnd && stage != TunnelStageResponseStart {
		return false
	}
	if strings.TrimSpace(control.BodyBase64) != "" || control.BodyLength > 0 || control.ContentLength > 0 {
		return false
	}
	requestID := strings.TrimSpace(control.RequestID)
	if requestID == "" {
		return false
	}
	return isTransferManagementRequestID(requestID)
}

func isTransferManagementRequestID(requestID string) bool {
	trimmed := strings.TrimSpace(requestID)
	if trimmed == "" {
		return false
	}
	return strings.Contains(trimmed, "-xfer-open") ||
		strings.Contains(trimmed, "-xfer-close") ||
		strings.Contains(trimmed, "-upload-open") ||
		strings.Contains(trimmed, "-upload-close") ||
		strings.Contains(trimmed, "-upload-")
}

func inferCompactControlRequest(packet *transport.Packet) (gb28181profile.DeviceControl, bool) {
	if packet == nil {
		return gb28181profile.DeviceControl{}, false
	}
	stage := inferTransferManagementStage(packet)
	if stage == "" {
		return gb28181profile.DeviceControl{}, false
	}
	control := gb28181profile.DeviceControl{CmdType: "DeviceControl", TunnelStage: stage}
	mergeCompactControlRequestHeaders(packet, &control)
	if strings.TrimSpace(control.RequestID) == "" {
		return gb28181profile.DeviceControl{}, false
	}
	return control, true
}

func inferTransferManagementStage(packet *transport.Packet) string {
	if packet == nil {
		return ""
	}
	if stage := strings.TrimSpace(getControlHeader(packet, controlStageHeader, legacyControlStageHeader)); stage != "" {
		return stage
	}
	if looksLikeCompactTransferManagementResponse(packet) {
		return TunnelStageResponseEnd
	}
	callID := strings.TrimSpace(packet.Header("Call-ID"))
	switch {
	case strings.Contains(callID, "-xfer-open"):
		return "RequestTransferOpen"
	case strings.Contains(callID, "-xfer-close"):
		return "RequestTransferClose"
	case strings.Contains(callID, "-upload-open"):
		return "RequestUploadTransferOpen"
	case strings.Contains(callID, "-upload-close"):
		return "RequestUploadTransferClose"
	case strings.Contains(callID, "-upload-"):
		return "RequestUploadTransferChunk"
	case strings.Contains(callID, "-xfer-"):
		return "RequestTransferChunk"
	default:
		return ""
	}
}

func setHeaderIfNonEmpty(packet *transport.Packet, key, value string) {
	if packet == nil {
		return
	}
	key = strings.TrimSpace(key)
	value = strings.TrimSpace(value)
	if key == "" || value == "" {
		return
	}
	packet.Headers[key] = []string{value}
}

func looksLikeCompactTransferManagementResponse(packet *transport.Packet) bool {
	if packet == nil {
		return false
	}
	requestID := firstNonEmpty(
		strings.TrimSpace(getControlHeader(packet, controlRequestIDHeader, legacyControlRequestIDHeader)),
		strings.TrimSpace(packet.Header("Call-ID")),
	)
	if !isTransferManagementRequestID(requestID) {
		return false
	}
	if strings.TrimSpace(getControlHeader(packet, controlStatusCodeHeader, legacyControlStatusCodeHeader)) != "" {
		return true
	}
	if strings.TrimSpace(getControlHeader(packet, controlAckMarkerHeader, legacyControlAckMarkerHeader)) != "" {
		return true
	}
	for _, key := range []string{"X-HOS-Transfer-Session-ID", "X-HOS-Transfer-Total-Length", "X-HOS-Transfer-Ack-Offset", "X-HOS-Transfer-Resume-Offset"} {
		if strings.TrimSpace(packet.Header(key)) != "" {
			return true
		}
	}
	return false
}
