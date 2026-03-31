package filetransfer

import (
	"bytes"
	"context"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"
)

func TestSenderReceiverPacketObservers(t *testing.T) {
	pool := NewMemoryRTPPortPool(33200, 33210)
	receiver, err := NewReceiver("127.0.0.1", pool, "xfer-obs", 2*time.Second, 2*time.Second)
	if err != nil {
		t.Fatalf("NewReceiver: %v", err)
	}
	defer receiver.Close()

	payload := []byte(strings.Repeat("observer-payload-", 64))
	var out bytes.Buffer
	var mu sync.Mutex
	var sent, received int
	receiver.SetPacketObserver(func(event PacketReceiveEvent) {
		mu.Lock()
		defer mu.Unlock()
		received++
		if event.PayloadLength < 0 {
			t.Fatalf("invalid payload length: %d", event.PayloadLength)
		}
	})
	done := make(chan error, 1)
	go func() {
		_, err := receiver.CopyToWriter(context.Background(), &out)
		done <- err
	}()
	sender := NewSender(256)
	sender.SetPacketObserver(func(event PacketSendEvent) {
		mu.Lock()
		defer mu.Unlock()
		sent++
		if event.WireBytes <= 0 {
			t.Fatalf("invalid wire bytes: %d", event.WireBytes)
		}
	})
	if _, _, err := sender.Send(context.Background(), "127.0.0.1:"+strconv.Itoa(receiver.Port()), "sess-1", "xfer-obs", bytes.NewReader(payload)); err != nil {
		t.Fatalf("Send: %v", err)
	}
	if err := <-done; err != nil {
		t.Fatalf("CopyToWriter: %v", err)
	}
	if !bytes.Equal(out.Bytes(), payload) {
		t.Fatalf("payload mismatch: got=%d want=%d", out.Len(), len(payload))
	}
	mu.Lock()
	defer mu.Unlock()
	if sent == 0 || received == 0 {
		t.Fatalf("expected packet observer callbacks, got sent=%d received=%d", sent, received)
	}
}
