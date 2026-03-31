package codecsip

import (
	"bytes"
	"fmt"
	"sort"
	"strconv"
	"strings"
)

var headerDelimiter = []byte("\r\n\r\n")

func Decode(raw []byte) (*Message, error) {
	headerEnd := bytes.Index(raw, headerDelimiter)
	if headerEnd < 0 {
		return nil, fmt.Errorf("incomplete sip message header")
	}
	headerBlock := raw[:headerEnd]
	bodyBlock := raw[headerEnd+len(headerDelimiter):]
	lines := splitHeaderLines(headerBlock)
	if len(lines) == 0 {
		return nil, fmt.Errorf("empty sip message")
	}
	line, err := parseStartLine(lines[0])
	if err != nil {
		return nil, err
	}
	headers, err := parseHeaders(lines[1:])
	if err != nil {
		return nil, err
	}
	bodyLen := len(bodyBlock)
	if contentLength := headers.Get("Content-Length"); contentLength != "" {
		parsed, err := strconv.Atoi(strings.TrimSpace(contentLength))
		if err != nil || parsed < 0 {
			return nil, fmt.Errorf("invalid Content-Length %q", contentLength)
		}
		bodyLen = parsed
	}
	if len(bodyBlock) < bodyLen {
		return nil, fmt.Errorf("sip body truncated: need=%d got=%d", bodyLen, len(bodyBlock))
	}
	return &Message{Line: line, Headers: headers, Body: append([]byte{}, bodyBlock[:bodyLen]...), Raw: append([]byte{}, raw[:headerEnd+len(headerDelimiter)+bodyLen]...)}, nil
}

func Encode(msg *Message) []byte {
	if msg == nil {
		return nil
	}
	headers := msg.Headers.Clone()
	if headers == nil {
		headers = Header{}
	}
	headers.Set("Content-Length", strconv.Itoa(len(msg.Body)))
	var b bytes.Buffer
	startLine := strings.TrimSpace(msg.Line.Raw)
	if startLine == "" {
		startLine = buildStartLine(msg.Line)
	}
	b.WriteString(startLine)
	b.WriteString("\r\n")
	for _, key := range headers.Keys() {
		for _, value := range headers[key] {
			b.WriteString(key)
			b.WriteString(": ")
			b.WriteString(value)
			b.WriteString("\r\n")
		}
	}
	b.WriteString("\r\n")
	b.Write(msg.Body)
	return b.Bytes()
}

func ParseStartLine(text string) (StartLine, error) { return parseStartLine(text) }

func parseStartLine(text string) (StartLine, error) {
	raw := strings.TrimSpace(text)
	if raw == "" {
		return StartLine{}, fmt.Errorf("empty sip start line")
	}
	if strings.HasPrefix(raw, "SIP/") {
		parts := strings.SplitN(raw, " ", 3)
		if len(parts) < 2 {
			return StartLine{}, fmt.Errorf("invalid sip status line %q", raw)
		}
		statusCode, err := strconv.Atoi(parts[1])
		if err != nil {
			return StartLine{}, fmt.Errorf("invalid sip status code %q", parts[1])
		}
		reason := ""
		if len(parts) == 3 {
			reason = strings.TrimSpace(parts[2])
		}
		return StartLine{Raw: raw, Version: parts[0], StatusCode: statusCode, Reason: reason}, nil
	}
	parts := strings.SplitN(raw, " ", 3)
	if len(parts) != 3 {
		return StartLine{}, fmt.Errorf("invalid sip request line %q", raw)
	}
	return StartLine{Raw: raw, IsRequest: true, Method: parts[0], RequestURI: parts[1], Version: parts[2]}, nil
}

func parseHeaders(lines []string) (Header, error) {
	headers := Header{}
	var currentKey string
	for _, rawLine := range lines {
		if rawLine == "" {
			continue
		}
		if rawLine[0] == ' ' || rawLine[0] == '\t' {
			if currentKey == "" {
				return nil, fmt.Errorf("sip header continuation without previous header")
			}
			values := headers[currentKey]
			if len(values) == 0 {
				return nil, fmt.Errorf("sip header continuation missing base value")
			}
			values[len(values)-1] = values[len(values)-1] + " " + strings.TrimSpace(rawLine)
			headers[currentKey] = values
			continue
		}
		parts := strings.SplitN(rawLine, ":", 2)
		if len(parts) != 2 {
			return nil, fmt.Errorf("bad sip header %q", rawLine)
		}
		key := canonicalHeaderKey(parts[0])
		value := strings.TrimSpace(parts[1])
		headers.Add(key, value)
		currentKey = key
	}
	return headers, nil
}

func splitHeaderLines(headerBlock []byte) []string {
	rawLines := strings.Split(string(headerBlock), "\r\n")
	lines := make([]string, 0, len(rawLines))
	for _, line := range rawLines {
		lines = append(lines, line)
	}
	return lines
}

func buildStartLine(line StartLine) string {
	if line.IsRequest {
		return strings.TrimSpace(strings.Join([]string{line.Method, line.RequestURI, line.Version}, " "))
	}
	parts := []string{line.Version, strconv.Itoa(line.StatusCode)}
	if line.Reason != "" {
		parts = append(parts, line.Reason)
	}
	return strings.TrimSpace(strings.Join(parts, " "))
}

func canonicalHeaderKey(key string) string {
	key = strings.TrimSpace(key)
	if key == "" {
		return ""
	}
	parts := strings.Split(strings.ToLower(key), "-")
	for i, part := range parts {
		switch part {
		case "call", "cseq", "www", "mime":
			parts[i] = strings.ToUpper(part)
		default:
			if len(part) > 0 {
				parts[i] = strings.ToUpper(part[:1]) + part[1:]
			}
		}
	}
	return strings.Join(parts, "-")
}

func equalFold(a, b string) bool {
	return strings.EqualFold(strings.TrimSpace(a), strings.TrimSpace(b))
}

func SortedHeaderPairs(h Header) [][2]string {
	keys := make([]string, 0, len(h))
	for key := range h {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	out := make([][2]string, 0, len(h))
	for _, key := range keys {
		for _, value := range h[key] {
			out = append(out, [2]string{key, value})
		}
	}
	return out
}
