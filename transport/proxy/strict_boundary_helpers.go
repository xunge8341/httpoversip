package proxy

import (
	"fmt"
	"net/http"
	"strings"

	gb28181profile "httpoversip/transport/codec-sip/gb28181"
	gb28181service "httpoversip/transport/gb28181"
)

func buildStrictBoundaryRequestControl(prepared *PreparedRequest) (gb28181profile.DeviceControl, error) {
	if prepared == nil {
		return gb28181profile.DeviceControl{}, fmt.Errorf("nil prepared request")
	}
	if prepared != nil && prepared.BodyTempFile != "" {
		return gb28181profile.DeviceControl{}, fmt.Errorf("strict-boundary tunnel request does not support spooled request bodies yet")
	}
	body, err := prepared.ReadBody()
	if err != nil {
		return gb28181profile.DeviceControl{}, err
	}
	envelope := gb28181profile.OpaqueTunnelRequest{
		Version:         1,
		Method:          strings.TrimSpace(prepared.Method),
		RequestPath:     safePath(prepared),
		RawQuery:        safeRawQuery(prepared),
		Headers:         prepared.CompactedHeaders.Clone(),
		Body:            body,
		BodyContentType: firstString(prepared.Headers.Get("Content-Type"), "application/octet-stream"),
	}
	bodyBase64, encodedLen, err := gb28181profile.EncodeOpaqueBodyBase64(envelope)
	if err != nil {
		return gb28181profile.DeviceControl{}, fmt.Errorf("encode strict-boundary request envelope: %w", err)
	}
	return gb28181profile.DeviceControl{CmdType: "DeviceControl", TunnelStage: gb28181service.TunnelStageRequest, RequestID: buildRequestID(prepared), IntentID: strings.TrimSpace(prepared.TraceID), RelatedCode: preparedTunnelRelatedCode(prepared), ResponseMode: preparedResponseControlMode(prepared), BodyContentType: gb28181profile.OpaqueRequestContentType, BodyEncoding: "gzip", ContentLength: int64(len(body)), BodyLength: int64(encodedLen), BodyBase64: bodyBase64}, nil
}

func buildStrictBoundaryResponseControl(requestControl gb28181profile.DeviceControl, prepared *PreparedRequest, response *http.Response, body []byte) (gb28181profile.DeviceControl, error) {
	if response == nil {
		return gb28181profile.DeviceControl{}, fmt.Errorf("nil response")
	}
	envelope := gb28181profile.OpaqueTunnelResponse{Version: 1, StatusCode: response.StatusCode, Reason: firstNonEmpty(strings.TrimSpace(response.Status), http.StatusText(response.StatusCode)), Headers: response.Header.Clone(), Body: append([]byte(nil), body...), BodyContentType: strings.TrimSpace(response.Header.Get("Content-Type"))}
	bodyBase64, encodedLen, err := gb28181profile.EncodeOpaqueBodyBase64(envelope)
	if err != nil {
		return gb28181profile.DeviceControl{}, fmt.Errorf("encode strict-boundary response envelope: %w", err)
	}
	return gb28181profile.DeviceControl{CmdType: "DeviceControl", TunnelStage: gb28181service.TunnelStageResponseEnd, RequestID: strings.TrimSpace(requestControl.RequestID), IntentID: strings.TrimSpace(requestControl.IntentID), RelatedCode: responseRelatedCode(requestControl, prepared), DeviceID: strings.TrimSpace(requestControl.DeviceID), ResponseMode: explicitControlResponseMode(requestControl.ResponseMode, prepared, preparedResponseControlMode(prepared)), BodyContentType: gb28181profile.OpaqueResponseContentType, BodyEncoding: "gzip", ContentLength: int64(len(body)), BodyLength: int64(encodedLen), BodyBase64: bodyBase64}, nil
}
