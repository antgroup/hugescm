//go:build !linux && !darwin

package strengthen

import "testing"

func TestProcCwd_OtherStubsEmpty(t *testing.T) {
	if got := ProcCwd(0); got != "" {
		t.Fatalf("ProcCwd(0) = %q, want empty", got)
	}
	if got := ProcCwd(1234); got != "" {
		t.Fatalf("ProcCwd(1234) = %q, want empty (no live reader on this OS)", got)
	}
}
