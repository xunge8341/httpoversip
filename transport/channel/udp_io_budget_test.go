package channel

import "testing"

func TestUDPWritePayloadBudgetReservesBoundaryAppendBytes(t *testing.T) {
	adapter := NewUDPAdapter(Options{MTU: 1500, BoundaryAppendReserveBytes: 256}, nil, nil)
	if got, want := adapter.writePayloadBudget(), 1216; got != want {
		t.Fatalf("writePayloadBudget() = %d, want %d", got, want)
	}
}
