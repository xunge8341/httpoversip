package codecsip

import (
	"bytes"
	"fmt"
	"strconv"
	"strings"
)

type StreamDecoder struct {
	buffer          []byte
	MaxMessageBytes int
	MaxHeaderBytes  int
}

func NewStreamDecoder(maxMessageBytes, maxHeaderBytes int) *StreamDecoder {
	if maxMessageBytes <= 0 {
		maxMessageBytes = 4 << 20
	}
	if maxHeaderBytes <= 0 {
		maxHeaderBytes = 64 << 10
	}
	return &StreamDecoder{MaxMessageBytes: maxMessageBytes, MaxHeaderBytes: maxHeaderBytes}
}

func (d *StreamDecoder) Push(chunk []byte) ([]*Message, error) {
	if d == nil {
		return nil, fmt.Errorf("nil sip stream decoder")
	}
	if len(chunk) > 0 {
		d.buffer = append(d.buffer, chunk...)
	}
	if len(d.buffer) > d.MaxMessageBytes {
		return nil, fmt.Errorf("sip stream buffer exceeded %d bytes", d.MaxMessageBytes)
	}
	messages := make([]*Message, 0, 2)
	for {
		frameLen, complete, err := nextFrameLength(d.buffer, d.MaxHeaderBytes)
		if err != nil {
			return nil, err
		}
		if !complete {
			return messages, nil
		}
		msg, err := Decode(d.buffer[:frameLen])
		if err != nil {
			return nil, err
		}
		messages = append(messages, msg)
		d.buffer = append([]byte{}, d.buffer[frameLen:]...)
	}
}

func (d *StreamDecoder) BufferedLen() int {
	if d == nil {
		return 0
	}
	return len(d.buffer)
}

func (d *StreamDecoder) Reset() {
	if d != nil {
		d.buffer = nil
	}
}

func nextFrameLength(buf []byte, maxHeaderBytes int) (int, bool, error) {
	headerEnd := bytes.Index(buf, headerDelimiter)
	if headerEnd < 0 {
		if len(buf) > maxHeaderBytes {
			return 0, false, fmt.Errorf("sip header block exceeds %d bytes", maxHeaderBytes)
		}
		return 0, false, nil
	}
	if headerEnd > maxHeaderBytes {
		return 0, false, fmt.Errorf("sip header block exceeds %d bytes", maxHeaderBytes)
	}
	bodyLen := 0
	headerLines := strings.Split(string(buf[:headerEnd]), "\r\n")
	for _, line := range headerLines[1:] {
		parts := strings.SplitN(line, ":", 2)
		if len(parts) != 2 {
			continue
		}
		if strings.EqualFold(strings.TrimSpace(parts[0]), "Content-Length") {
			n, err := strconv.Atoi(strings.TrimSpace(parts[1]))
			if err != nil || n < 0 {
				return 0, false, fmt.Errorf("invalid Content-Length %q", parts[1])
			}
			bodyLen = n
			break
		}
	}
	frameLen := headerEnd + len(headerDelimiter) + bodyLen
	if len(buf) < frameLen {
		return 0, false, nil
	}
	return frameLen, true, nil
}
