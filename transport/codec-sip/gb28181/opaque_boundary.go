package gb28181

import (
	"encoding/base64"
	"encoding/json"
)

const (
	OpaqueRequestContentType  = "application/vnd.httpoversip.tunnel-request"
	OpaqueResponseContentType = "application/vnd.httpoversip.tunnel-response"
)

type OpaqueTunnelRequest struct {
	Version         int                 `json:"version"`
	Method          string              `json:"method,omitempty"`
	RequestPath     string              `json:"request_path,omitempty"`
	RawQuery        string              `json:"raw_query,omitempty"`
	Headers         map[string][]string `json:"headers,omitempty"`
	Body            []byte              `json:"body,omitempty"`
	BodyContentType string              `json:"body_content_type,omitempty"`
}

type OpaqueTunnelResponse struct {
	Version         int                 `json:"version"`
	StatusCode      int                 `json:"status_code,omitempty"`
	Reason          string              `json:"reason,omitempty"`
	Headers         map[string][]string `json:"headers,omitempty"`
	Body            []byte              `json:"body,omitempty"`
	BodyContentType string              `json:"body_content_type,omitempty"`
}

func EncodeOpaqueEnvelope(v any) ([]byte, error) {
	body, err := json.Marshal(v)
	if err != nil {
		return nil, err
	}
	return EncodeTransportBody(body, "gzip")
}

func EncodeOpaqueBodyBase64(v any) (string, int, error) {
	encoded, err := EncodeOpaqueEnvelope(v)
	if err != nil {
		return "", 0, err
	}
	return base64.StdEncoding.EncodeToString(encoded), len(encoded), nil
}

func DecodeOpaqueRequest(control DeviceControl) (OpaqueTunnelRequest, error) {
	var envelope OpaqueTunnelRequest
	body, err := decodeOpaqueEnvelope(control)
	if err != nil {
		return envelope, err
	}
	if err := json.Unmarshal(body, &envelope); err != nil {
		return envelope, err
	}
	return envelope, nil
}

func DecodeOpaqueResponse(control DeviceControl) (OpaqueTunnelResponse, error) {
	var envelope OpaqueTunnelResponse
	body, err := decodeOpaqueEnvelope(control)
	if err != nil {
		return envelope, err
	}
	if err := json.Unmarshal(body, &envelope); err != nil {
		return envelope, err
	}
	return envelope, nil
}

func decodeOpaqueEnvelope(control DeviceControl) ([]byte, error) {
	if control.BodyBase64 == "" {
		return nil, nil
	}
	raw, err := base64.StdEncoding.DecodeString(control.BodyBase64)
	if err != nil {
		return nil, err
	}
	return DecodeTransportBody(raw, control.BodyEncoding)
}
