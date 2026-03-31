package channel

import "testing"

func TestControlAckMarshalRoundTrip(t *testing.T) {
	frame := &Frame{AckOnly: true, AckFor: 42}
	payload, ok := marshalControlFrame(frame)
	if !ok {
		t.Fatalf("marshalControlFrame returned ok=false")
	}
	decoded, ok, err := unmarshalControlFrame(payload)
	if err != nil {
		t.Fatalf("unmarshalControlFrame error: %v", err)
	}
	if !ok {
		t.Fatalf("unmarshalControlFrame returned ok=false")
	}
	if !decoded.AckOnly || decoded.AckFor != 42 {
		t.Fatalf("decoded frame mismatch: %+v", decoded)
	}
}

func TestControlAckBatchMarshalRoundTrip(t *testing.T) {
	frame := &Frame{AckOnly: true, AckSeqs: []uint64{11, 12, 13}}
	payload, ok := marshalControlFrame(frame)
	if !ok {
		t.Fatalf("marshalControlFrame returned ok=false")
	}
	decoded, ok, err := unmarshalControlFrame(payload)
	if err != nil {
		t.Fatalf("unmarshalControlFrame error: %v", err)
	}
	if !ok {
		t.Fatalf("unmarshalControlFrame returned ok=false")
	}
	if !decoded.AckOnly || len(decoded.AckSeqs) != 3 {
		t.Fatalf("decoded ack batch mismatch: %+v", decoded)
	}
	for index, seq := range []uint64{11, 12, 13} {
		if decoded.AckSeqs[index] != seq {
			t.Fatalf("decoded ack batch[%d]=%d, want %d", index, decoded.AckSeqs[index], seq)
		}
	}
}
