package codechttp

import (
	"bufio"
	"bytes"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	transportcodec "httpoversip/transport/codec"
)

type Codec struct{}

func NewCodec() *Codec                  { return &Codec{} }
func (c *Codec) Name() string           { return "codec-http" }
func (c *Codec) Aliases() []string      { return []string{"http"} }
func (c *Codec) ContentTypes() []string { return []string{"application/http"} }

func (c *Codec) Decode(raw []byte) (*transportcodec.Envelope, error) {
	if req, err := DecodeRequest(raw); err == nil {
		contentType := req.Header.Get("Content-Type")
		return &transportcodec.Envelope{
			Protocol:    "http",
			Codec:       c.Name(),
			ContentType: contentType,
			Header:      mapFromHTTPHeader(req.Header),
			Payload:     append([]byte{}, req.Body...),
			Meta: map[string]any{
				"message_type": "request",
				"method":       req.Method,
				"path":         req.Path,
			},
		}, nil
	}
	resp, err := DecodeResponse(raw)
	if err != nil {
		return nil, err
	}
	contentType := resp.Header.Get("Content-Type")
	return &transportcodec.Envelope{
		Protocol:    "http",
		Codec:       c.Name(),
		ContentType: contentType,
		Header:      mapFromHTTPHeader(resp.Header),
		Payload:     append([]byte{}, resp.Body...),
		Meta: map[string]any{
			"message_type": "response",
			"status_code":  resp.StatusCode,
		},
	}, nil
}

func (c *Codec) Encode(env *transportcodec.Envelope) ([]byte, error) {
	if env == nil {
		return nil, fmt.Errorf("nil http envelope")
	}
	headers := httpHeaderFromMap(env.Header)
	if env.ContentType != "" && headers.Get("Content-Type") == "" {
		headers.Set("Content-Type", env.ContentType)
	}
	messageType, _ := env.Meta["message_type"].(string)
	if strings.EqualFold(messageType, "response") || env.Meta["status_code"] != nil {
		status := 200
		switch v := env.Meta["status_code"].(type) {
		case int:
			status = v
		case int32:
			status = int(v)
		case int64:
			status = int(v)
		case float64:
			status = int(v)
		}
		return EncodeResponse(status, headers, env.Payload), nil
	}
	method := http.MethodGet
	if v, ok := env.Meta["method"].(string); ok && strings.TrimSpace(v) != "" {
		method = v
	}
	path := "/"
	if v, ok := env.Meta["path"].(string); ok && strings.TrimSpace(v) != "" {
		path = v
	}
	return EncodeRequest(&Request{Method: method, Path: path, Header: headers, Body: env.Payload})
}

func DecodeRequest(raw []byte) (*Request, error) {
	req, err := http.ReadRequest(bufio.NewReader(bytes.NewReader(raw)))
	if err != nil {
		return nil, fmt.Errorf("decode http request: %w", err)
	}
	defer req.Body.Close()
	body, err := io.ReadAll(req.Body)
	if err != nil {
		return nil, fmt.Errorf("read http request body: %w", err)
	}
	return &Request{Method: req.Method, Path: req.URL.String(), Header: req.Header.Clone(), Body: body}, nil
}

func DecodeResponse(raw []byte) (*Response, error) {
	resp, err := http.ReadResponse(bufio.NewReader(bytes.NewReader(raw)), nil)
	if err != nil {
		return nil, fmt.Errorf("decode http response: %w", err)
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, fmt.Errorf("read http response body: %w", err)
	}
	return &Response{StatusCode: resp.StatusCode, Header: resp.Header.Clone(), Body: body}, nil
}

func EncodeRequest(req *Request) ([]byte, error) {
	if req == nil {
		return nil, fmt.Errorf("nil http request")
	}
	method := req.Method
	if method == "" {
		method = http.MethodGet
	}
	path := req.Path
	if path == "" {
		path = "/"
	}
	header := req.Header.Clone()
	if header == nil {
		header = make(http.Header)
	}
	header.Set("Content-Length", strconv.Itoa(len(req.Body)))
	u, err := url.Parse(path)
	if err != nil {
		return nil, fmt.Errorf("parse request path: %w", err)
	}
	var b bytes.Buffer
	fmt.Fprintf(&b, "%s %s HTTP/1.1\r\n", method, u.String())
	for key, values := range header {
		for _, value := range values {
			fmt.Fprintf(&b, "%s: %s\r\n", key, value)
		}
	}
	b.WriteString("\r\n")
	b.Write(req.Body)
	return b.Bytes(), nil
}

func EncodeResponse(status int, header http.Header, body []byte) []byte {
	if header == nil {
		header = make(http.Header)
	}
	header = header.Clone()
	header.Set("Content-Length", strconv.Itoa(len(body)))
	var b bytes.Buffer
	fmt.Fprintf(&b, "HTTP/1.1 %d %s\r\n", status, http.StatusText(status))
	for key, values := range header {
		for _, value := range values {
			fmt.Fprintf(&b, "%s: %s\r\n", key, value)
		}
	}
	b.WriteString("\r\n")
	b.Write(body)
	return b.Bytes()
}

func mapFromHTTPHeader(header http.Header) map[string][]string {
	out := map[string][]string{}
	for k, values := range header {
		copied := make([]string, len(values))
		copy(copied, values)
		out[k] = copied
	}
	return out
}

func httpHeaderFromMap(in map[string][]string) http.Header {
	out := make(http.Header)
	for k, values := range in {
		copied := make([]string, len(values))
		copy(copied, values)
		out[k] = copied
	}
	return out
}
