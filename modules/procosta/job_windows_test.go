//go:build windows

package procosta

import (
	"testing"
	"unsafe"
)

// TestJobMessageConstants pins the JOBOBJECT message ids and the struct layout.
func TestJobMessageConstants(t *testing.T) {
	if jobMsgNewProcess != 6 || jobMsgExitProcess != 7 || jobMsgAbnormalExitProcess != 8 {
		t.Fatalf("job message ids = %d/%d/%d, want 6/7/8", jobMsgNewProcess, jobMsgExitProcess, jobMsgAbnormalExitProcess)
	}
	var assoc jobAssociateCompletionPort
	if got, want := unsafe.Sizeof(assoc), 2*unsafe.Sizeof(uintptr(0)); got != want {
		t.Fatalf("associate port size = %d, want %d", got, want)
	}
}

// TestInvalidateProcessSnapshot pins that the next processSnapshot rebuilds.
func TestInvalidateProcessSnapshot(t *testing.T) {
	procSnapMu.Lock()
	procSnap = &procSnapshot{ok: true}
	procSnapMu.Unlock()
	invalidateProcessSnapshot()
	procSnapMu.Lock()
	got := procSnap
	procSnapMu.Unlock()
	if got != nil {
		t.Fatalf("procSnap = %+v, want nil after invalidation", got)
	}
}
