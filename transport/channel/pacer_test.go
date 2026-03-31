package channel

import "testing"

func TestPacerFairlySchedulesFlows(t *testing.T) {
	pacer := NewPacer(0)
	for index := 0; index < 6; index++ {
		pacer.EnqueueImmediate(&Frame{Priority: 10, Payload: make([]byte, 1200), Attrs: map[string]any{"flow_key": "flow-a"}})
	}
	pacer.EnqueueImmediate(&Frame{Priority: 10, Payload: make([]byte, 1200), Attrs: map[string]any{"flow_key": "flow-b"}})
	frames := pacer.PollReady(2, 4096)
	if len(frames) != 2 {
		t.Fatalf("len(frames) = %d, want 2", len(frames))
	}
	if got := frames[0].Attrs["flow_key"]; got != "flow-a" {
		t.Fatalf("frames[0] flow = %v, want flow-a", got)
	}
	if got := frames[1].Attrs["flow_key"]; got != "flow-b" {
		t.Fatalf("frames[1] flow = %v, want flow-b", got)
	}
}

func TestPacerSkipsOversizedFrameAndFindsSmallerPeer(t *testing.T) {
	pacer := NewPacer(0)
	pacer.EnqueueImmediate(&Frame{Priority: 10, Payload: make([]byte, 4000), Attrs: map[string]any{"flow_key": "large-flow"}})
	pacer.EnqueueImmediate(&Frame{Priority: 10, Payload: make([]byte, 1000), Attrs: map[string]any{"flow_key": "small-flow"}})
	frames := pacer.PollReady(2, 2000)
	if len(frames) != 1 {
		t.Fatalf("len(frames) = %d, want 1", len(frames))
	}
	if got := frames[0].Attrs["flow_key"]; got != "small-flow" {
		t.Fatalf("flow = %v, want small-flow", got)
	}
}
