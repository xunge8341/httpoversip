package proxy

import "testing"

type assertErr string
func (e assertErr) Error() string { return string(e) }

func TestIsRangeStreamMetadataFallbackError(t *testing.T) {
	cases := []struct { err error; want bool }{
		{err:nil, want:false},
		{err:assertErr("transfer open response missing positive total length request_id=req-1-xfer-open"), want:true},
		{err:assertErr("missing positive transfer total length"), want:true},
		{err:assertErr("missing transfer session id"), want:false},
	}
	for _, tc := range cases {
		if got := isRangeStreamMetadataFallbackError(tc.err); got != tc.want {
			t.Fatalf("got %v want %v", got, tc.want)
		}
	}
}
