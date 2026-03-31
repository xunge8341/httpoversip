package proxy

import (
	"net/http"
	"strconv"
	"strings"

	gb28181profile "httpoversip/transport/codec-sip/gb28181"
)

const (
	sessionControlVersionHeader           = "X-HOS-Session-Control-Version"
	sessionControlTypeHeader              = "X-HOS-Session-Control-Type"
	sessionControlStatusHeader            = "X-HOS-Session-Control-Status"
	sessionControlRequestIDHeader         = "X-HOS-Session-Request-ID"
	sessionControlSessionIDHeader         = "X-HOS-Session-ID"
	sessionControlImplicitEstablishHeader = "X-HOS-Session-Implicit-Establish"
	sessionControlTotalLengthModeHeader   = "X-HOS-Session-Total-Length-Mode"

	sessionControlVersionV1    = "v1"
	sessionControlTypeOpen     = "SessionOpen"
	sessionControlTypeOpenAck  = "SessionOpenAck"
	sessionControlTypeOpenNack = "SessionOpenNack"
	sessionControlTypeClose    = "SessionClose"
	sessionControlTypeCloseAck = "SessionCloseAck"

	sessionControlStatusAccepted = "accepted"
	sessionControlStatusRejected = "rejected"

	sessionTotalLengthModeKnown   = "known"
	sessionTotalLengthModeUnknown = "unknown"
)

type sessionControlMessage struct {
	Version           string
	Type              string
	Status            string
	RequestID         string
	SessionID         string
	ImplicitEstablish bool
	TotalLengthMode   string
	TotalLength       int64
}

func derivedReliableSessionID(requestID string) string {
	trimmed := strings.TrimSpace(requestID)
	if trimmed == "" {
		return ""
	}
	return compactTransferSessionID(trimmed + "|session")
}

func buildSessionOpenRequest(controlRequestID string, totalLength int64) sessionControlMessage {
	mode := sessionTotalLengthModeUnknown
	if totalLength > 0 {
		mode = sessionTotalLengthModeKnown
	}
	return sessionControlMessage{Version: sessionControlVersionV1, Type: sessionControlTypeOpen, RequestID: strings.TrimSpace(controlRequestID), SessionID: derivedReliableSessionID(controlRequestID), ImplicitEstablish: true, TotalLengthMode: mode, TotalLength: totalLength}
}

func buildSessionOpenAck(requestID, sessionID string, totalLength int64) sessionControlMessage {
	mode := sessionTotalLengthModeUnknown
	if totalLength > 0 {
		mode = sessionTotalLengthModeKnown
	}
	return sessionControlMessage{Version: sessionControlVersionV1, Type: sessionControlTypeOpenAck, Status: sessionControlStatusAccepted, RequestID: strings.TrimSpace(requestID), SessionID: firstNonEmpty(strings.TrimSpace(sessionID), derivedReliableSessionID(requestID)), ImplicitEstablish: true, TotalLengthMode: mode, TotalLength: totalLength}
}

func buildSessionCloseRequest(controlRequestID, sessionID string) sessionControlMessage {
	return sessionControlMessage{Version: sessionControlVersionV1, Type: sessionControlTypeClose, RequestID: strings.TrimSpace(controlRequestID), SessionID: firstNonEmpty(strings.TrimSpace(sessionID), derivedReliableSessionID(controlRequestID))}
}

func buildSessionCloseAck(requestID, sessionID string) sessionControlMessage {
	return sessionControlMessage{Version: sessionControlVersionV1, Type: sessionControlTypeCloseAck, Status: sessionControlStatusAccepted, RequestID: strings.TrimSpace(requestID), SessionID: firstNonEmpty(strings.TrimSpace(sessionID), derivedReliableSessionID(requestID))}
}

func applySessionControlToHTTPHeader(headers http.Header, msg sessionControlMessage) {
	if headers == nil {
		return
	}
	setSessionControlHTTPHeader(headers, sessionControlVersionHeader, firstNonEmpty(strings.TrimSpace(msg.Version), sessionControlVersionV1))
	setSessionControlHTTPHeader(headers, sessionControlTypeHeader, strings.TrimSpace(msg.Type))
	setSessionControlHTTPHeader(headers, sessionControlStatusHeader, strings.TrimSpace(msg.Status))
	setSessionControlHTTPHeader(headers, sessionControlRequestIDHeader, strings.TrimSpace(msg.RequestID))
	setSessionControlHTTPHeader(headers, sessionControlSessionIDHeader, strings.TrimSpace(msg.SessionID))
	if msg.ImplicitEstablish {
		setSessionControlHTTPHeader(headers, sessionControlImplicitEstablishHeader, "1")
	}
	if strings.TrimSpace(msg.TotalLengthMode) != "" {
		setSessionControlHTTPHeader(headers, sessionControlTotalLengthModeHeader, strings.TrimSpace(msg.TotalLengthMode))
	}
	if msg.TotalLength > 0 {
		setSessionControlHTTPHeader(headers, transferTotalLengthHeader, strconv.FormatInt(msg.TotalLength, 10))
	}
}

func appendSessionControlRequestMetadata(items []gb28181profile.HeaderKV, msg sessionControlMessage) []gb28181profile.HeaderKV {
	headers := http.Header{}
	applySessionControlToHTTPHeader(headers, msg)
	for _, key := range []string{sessionControlVersionHeader, sessionControlTypeHeader, sessionControlStatusHeader, sessionControlRequestIDHeader, sessionControlSessionIDHeader, sessionControlImplicitEstablishHeader, sessionControlTotalLengthModeHeader} {
		if value := strings.TrimSpace(headers.Get(key)); value != "" {
			items = append(items, gb28181profile.HeaderKV{Key: key, Value: value})
		}
	}
	return items
}

func sessionControlFromHTTPHeader(headers http.Header) sessionControlMessage {
	if headers == nil {
		return sessionControlMessage{}
	}
	msg := sessionControlMessage{Version: firstNonEmpty(strings.TrimSpace(headers.Get(sessionControlVersionHeader)), sessionControlVersionV1), Type: strings.TrimSpace(headers.Get(sessionControlTypeHeader)), Status: strings.TrimSpace(headers.Get(sessionControlStatusHeader)), RequestID: strings.TrimSpace(headers.Get(sessionControlRequestIDHeader)), SessionID: strings.TrimSpace(headers.Get(sessionControlSessionIDHeader)), TotalLengthMode: strings.TrimSpace(headers.Get(sessionControlTotalLengthModeHeader)), TotalLength: parseContentLength(firstNonEmpty(headers.Get(transferTotalLengthHeader), headers.Get("Content-Length")))}
	implicit := strings.ToLower(strings.TrimSpace(headers.Get(sessionControlImplicitEstablishHeader)))
	msg.ImplicitEstablish = implicit == "1" || implicit == "true" || implicit == "yes"
	if msg.TotalLength > 0 && msg.TotalLengthMode == "" {
		msg.TotalLengthMode = sessionTotalLengthModeKnown
	}
	return msg
}

func sessionControlFromRemoteResponse(resp *http.Response) sessionControlMessage {
	if resp == nil {
		return sessionControlMessage{}
	}
	return sessionControlFromHTTPHeader(resp.Header)
}


func sessionControlFromControl(control gb28181profile.DeviceControl) sessionControlMessage {
	headers := http.Header{}
	for _, item := range control.RequestMetadata {
		if strings.TrimSpace(item.Key) != "" {
			headers.Set(strings.TrimSpace(item.Key), strings.TrimSpace(item.Value))
		}
	}
	for _, item := range control.Headers {
		if strings.TrimSpace(item.Key) != "" && strings.TrimSpace(headers.Get(item.Key)) == "" {
			headers.Set(strings.TrimSpace(item.Key), strings.TrimSpace(item.Value))
		}
	}
	msg := sessionControlFromHTTPHeader(headers)
	if msg.RequestID == "" {
		msg.RequestID = strings.TrimSpace(control.RequestID)
	}
	if msg.SessionID == "" {
		msg.SessionID = derivedReliableSessionID(control.RequestID)
	}
	return msg
}

func sessionControlAcceptsImplicitData(msg sessionControlMessage) bool {
	return msg.ImplicitEstablish || strings.EqualFold(strings.TrimSpace(msg.Status), sessionControlStatusAccepted)
}

func setSessionControlHTTPHeader(headers http.Header, key, value string) {
	if headers == nil {
		return
	}
	key = strings.TrimSpace(key)
	value = strings.TrimSpace(value)
	if key == "" || value == "" {
		return
	}
	headers.Set(key, value)
}
