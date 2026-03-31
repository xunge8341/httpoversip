package proxy

import (
	"fmt"
	"net/http"
	"net/url"
	"strings"

	gb28181profile "httpoversip/transport/codec-sip/gb28181"
)

func prepareInboundSkeleton(mapping Mapping, control gb28181profile.DeviceControl) (*PreparedRequest, error) {
	mapping.Normalize()
	if err := mapping.Validate(); err != nil {
		return nil, err
	}
	baseURL, err := url.Parse(strings.TrimSpace(mapping.TargetBaseURL))
	if err != nil {
		return nil, fmt.Errorf("parse target_base_url: %w", err)
	}
	resolved := *baseURL
	requestPath := strings.TrimSpace(control.RequestPath)
	if requestPath == "" {
		requestPath = "/"
	}
	if requestPath != "/" {
		requestPath = strings.TrimPrefix(requestPath, "/")
		resolved.Path = strings.TrimRight(baseURL.Path, "/") + "/" + requestPath
	}
	resolved.RawQuery = strings.TrimSpace(control.RawQuery)
	headers := expandHeaders(control.Headers)
	method := firstNonEmpty(strings.TrimSpace(control.Method), http.MethodPost)
	return &PreparedRequest{
		RequestID:        strings.TrimSpace(control.RequestID),
		TraceID:          strings.TrimSpace(control.IntentID),
		MappingID:        mapping.MappingID,
		Mapping:          mapping,
		Method:           method,
		TargetURL:        &resolved,
		Headers:          headers,
		CompactedHeaders: headers.Clone(),
		PendingWindow:    durationFromMilliseconds(int64(control.PendingWindowMS)),
	}, nil
}
