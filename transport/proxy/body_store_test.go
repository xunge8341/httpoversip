package proxy

import (
	"bytes"
	"io"
	"os"
	"testing"
)

func TestCapturePreparedBodySpoolsLargeRequestToTempFile(t *testing.T) {
	payload := bytes.Repeat([]byte("a"), 8192)
	body, tempFile, bodyLen, err := capturePreparedBody(io.NopCloser(bytes.NewReader(payload)), int64(len(payload)), int64(len(payload))+1024, 1024)
	if err != nil {
		t.Fatalf("capturePreparedBody() error = %v", err)
	}
	if len(body) != 0 {
		t.Fatalf("expected body to be spooled to file, got %d inline bytes", len(body))
	}
	if tempFile == "" {
		t.Fatalf("expected temp file path")
	}
	defer os.Remove(tempFile)
	if bodyLen != int64(len(payload)) {
		t.Fatalf("unexpected body length %d", bodyLen)
	}
	stored, err := os.ReadFile(tempFile)
	if err != nil {
		t.Fatalf("ReadFile(%s) error = %v", tempFile, err)
	}
	if !bytes.Equal(stored, payload) {
		t.Fatalf("spooled body mismatch")
	}
}
