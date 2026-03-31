package proxy

import (
	"fmt"
	"io"
	"net/http"
	"os"
)

const defaultRequestBodySpoolThreshold = 256 * 1024

func capturePreparedBody(body io.ReadCloser, bodyLength int64, maxBody int64, spoolThreshold int64) ([]byte, string, int64, error) {
	if body == nil || body == http.NoBody {
		return nil, "", 0, nil
	}
	defer body.Close()
	if maxBody <= 0 {
		maxBody = defaultMaxRequestBody
	}
	if spoolThreshold <= 0 {
		spoolThreshold = defaultRequestBodySpoolThreshold
	}
	if bodyLength >= 0 && bodyLength <= spoolThreshold {
		payload, err := io.ReadAll(io.LimitReader(body, maxBody+1))
		if err != nil {
			return nil, "", 0, fmt.Errorf("read request body: %w", err)
		}
		if int64(len(payload)) > maxBody {
			return nil, "", 0, fmt.Errorf("request body exceeds max_request_body_bytes=%d", maxBody)
		}
		return payload, "", int64(len(payload)), nil
	}
	file, err := os.CreateTemp("", "httpoversip-proxy-body-*.bin")
	if err != nil {
		return nil, "", 0, fmt.Errorf("create temp body file: %w", err)
	}
	defer file.Close()
	path := file.Name()
	written, err := io.Copy(file, io.LimitReader(body, maxBody+1))
	if err != nil {
		_ = os.Remove(path)
		return nil, "", 0, fmt.Errorf("stream request body: %w", err)
	}
	if written > maxBody {
		_ = os.Remove(path)
		return nil, "", 0, fmt.Errorf("request body exceeds max_request_body_bytes=%d", maxBody)
	}
	return nil, path, written, nil
}
