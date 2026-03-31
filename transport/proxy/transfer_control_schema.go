package proxy

import (
	"fmt"
	"net/http"
	"strings"

	gb28181profile "httpoversip/transport/codec-sip/gb28181"
	gb28181service "httpoversip/transport/gb28181"
)

func validateTransferControlSchema(control gb28181profile.DeviceControl) error {
	stage := strings.TrimSpace(control.TunnelStage)
	switch stage {
	case tunnelStageRequestTransferOpen,
		tunnelStageRequestTransferClose,
		tunnelStageRequestUploadTransferOpen,
		tunnelStageRequestUploadTransferClose,
		gb28181service.TunnelStageResponseStart,
		gb28181service.TunnelStageResponseEnd:
	default:
		return nil
	}
	if strings.TrimSpace(control.RequestID) == "" {
		return fmt.Errorf("missing request_id")
	}
	if isTransferControlWithBody(control) {
		return fmt.Errorf("control frame must not carry body")
	}
	headers := responseHeadersToHTTP(control.Headers)
	if stage == gb28181service.TunnelStageResponseStart {
		if isSuccessfulControlStatus(control.StatusCode) && strings.TrimSpace(headerValueFold(headers, transferSessionIDHeader)) == "" {
			return fmt.Errorf("response_start missing transfer_session_id")
		}
	}
	deliveryFamily := strings.TrimSpace(headerValueFold(headers, transferDeliveryFamilyHeader))
	if deliveryFamily == "" {
		deliveryFamily = strings.TrimSpace(requestMetadataValue(control, transferDeliveryFamilyHeader))
	}
	if strings.EqualFold(deliveryFamily, "rtp") {
		if strings.TrimSpace(firstNonEmpty(headerValueFold(headers, transferRTPTransferIDHeader), requestMetadataValue(control, transferRTPTransferIDHeader))) == "" {
			return fmt.Errorf("rtp delivery missing rtp_transfer_id")
		}
		if parseContentLength(firstNonEmpty(headerValueFold(headers, transferRTPPayloadBytesHeader), requestMetadataValue(control, transferRTPPayloadBytesHeader))) <= 0 {
			return fmt.Errorf("rtp delivery missing rtp_payload_bytes")
		}
		if strings.TrimSpace(firstNonEmpty(headerValueFold(headers, transferRTPProfileHeader), requestMetadataValue(control, transferRTPProfileHeader))) == "" {
			return fmt.Errorf("rtp delivery missing rtp_profile")
		}
	}
	return nil
}

func isSuccessfulControlStatus(statusCode int) bool {
	if statusCode == 0 {
		statusCode = http.StatusOK
	}
	return statusCode >= 200 && statusCode < 300
}

func isTransferControlWithBody(control gb28181profile.DeviceControl) bool {
	if strings.TrimSpace(control.BodyBase64) != "" {
		return true
	}
	return control.ContentLength > 0 || control.BodyLength > 0
}
