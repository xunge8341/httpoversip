package proxy

import (
	"encoding/xml"
	"fmt"
	"net/http"
	"strings"

	"httpoversip/transport"
	gb28181profile "httpoversip/transport/codec-sip/gb28181"
)

const (
	defaultTransferControlMTU           = 1500
	defaultTransferControlReserve       = 256
	defaultTransferControlCodecOverhead = 28
)

var ErrTransferBudgetRejected = fmt.Errorf("transfer_control_budget_rejected")

type transferControlBudgetResult struct {
	EncodedSize     int
	Budget          int
	Allowed         bool
	MaxPayloadBytes int
	RejectReason    string
}

func compileTransferControlBudget(control gb28181profile.DeviceControl, mtu, reserve, codecOverhead int) transferControlBudgetResult {
	if mtu <= 0 {
		mtu = defaultTransferControlMTU
	}
	if reserve < 0 {
		reserve = defaultTransferControlReserve
	}
	if codecOverhead < 0 {
		codecOverhead = defaultTransferControlCodecOverhead
	}
	budget := mtu - reserve - codecOverhead
	if budget < 0 {
		budget = 0
	}
	raw, err := xml.Marshal(control)
	if err != nil {
		return transferControlBudgetResult{Budget: budget, Allowed: false, RejectReason: fmt.Sprintf("marshal_control_failed:%v", err)}
	}
	encodedSize := len(raw)
	bodyBytes := 0
	if strings.TrimSpace(control.BodyBase64) != "" {
		bodyBytes = len(strings.TrimSpace(control.BodyBase64))
	}
	result := transferControlBudgetResult{EncodedSize: encodedSize, Budget: budget, Allowed: encodedSize <= budget}
	fixedOverhead := encodedSize - bodyBytes
	result.MaxPayloadBytes = budget - fixedOverhead
	if result.MaxPayloadBytes < 0 {
		result.MaxPayloadBytes = 0
	}
	if !result.Allowed {
		result.RejectReason = fmt.Sprintf("mtu_budget_exceeded:%d>%d", encodedSize, budget)
	}
	return result
}

func (s *Service) enforceTransferControlBudget(prepared *PreparedRequest, control gb28181profile.DeviceControl) error {
	if s == nil || !s.options.SecureBoundaryBudgetEnforced {
		return nil
	}
	result := compileTransferControlBudget(control, defaultTransferControlMTU, defaultTransferControlReserve, defaultTransferControlCodecOverhead)
	if result.Allowed {
		return nil
	}
	transport.LogBusinessEvent(s.logger, "budget_rejected",
		"request_id", strings.TrimSpace(control.RequestID),
		"mapping_id", mappingIDFromPrepared(prepared),
		"device_id", deviceIDFromPrepared(prepared),
		"stage", strings.TrimSpace(control.TunnelStage),
		"encoded_size", result.EncodedSize,
		"budget", result.Budget,
		"reject_reason", result.RejectReason,
	)
	return fmt.Errorf("%w stage=%s request_id=%s encoded_size=%d budget=%d reject_reason=%s", ErrTransferBudgetRejected, strings.TrimSpace(control.TunnelStage), strings.TrimSpace(control.RequestID), result.EncodedSize, result.Budget, result.RejectReason)
}

func mappingIDFromPrepared(prepared *PreparedRequest) string {
	if prepared == nil {
		return ""
	}
	return strings.TrimSpace(prepared.MappingID)
}

func deviceIDFromPrepared(prepared *PreparedRequest) string {
	if prepared == nil {
		return ""
	}
	return strings.TrimSpace(prepared.Mapping.DeviceID)
}

func responseHeadersToHTTP(items []gb28181profile.HeaderKV) http.Header {
	headers := make(http.Header)
	for _, item := range items {
		if strings.TrimSpace(item.Key) == "" {
			continue
		}
		headers.Add(strings.TrimSpace(item.Key), item.Value)
	}
	return headers
}
