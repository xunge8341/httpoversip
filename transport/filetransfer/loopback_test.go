package filetransfer

import (
	"bytes"
	"context"
	"strconv"
	"strings"
	"testing"
	"time"
)

func TestSenderReceiverLoopback(t *testing.T) {
	pool, err := NewMemoryRTPPortPool(32080, 32090)
	if err != nil {
		t.Fatalf("NewMemoryRTPPortPool: %v", err)
	}
	receiver, err := NewReceiver("127.0.0.1", pool, "loopback", 5*time.Second, 5*time.Second)
	if err != nil {
		t.Fatalf("NewReceiver: %v", err)
	}
	defer receiver.Close()

	payload := []byte(strings.Repeat("hello-rtp-", 2048))
	var out bytes.Buffer
	done := make(chan error, 1)
	go func() {
		_, err := receiver.CopyToWriter(context.Background(), &out)
		done <- err
	}()

	sender := NewSender(1200)
	if _, _, err := sender.Send(context.Background(), "127.0.0.1:"+strconv.Itoa(receiver.Port()), "sess-1", "rtp-1", bytes.NewReader(payload)); err != nil {
		t.Fatalf("Send: %v", err)
	}

	select {
	case err := <-done:
		if err != nil {
			t.Fatalf("CopyToWriter: %v", err)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("timeout waiting for receiver")
	}

	if !bytes.Equal(out.Bytes(), payload) {
		t.Fatalf("loopback payload mismatch: got=%d want=%d", len(out.Bytes()), len(payload))
	}
}
