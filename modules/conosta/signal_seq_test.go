package conosta

import (
	"bytes"
	"testing"

	"github.com/antgroup/hugescm/modules/vt/console"
)

// TestClearVT pins the PTY signal clear composition: 3J + 2J, then凭着 keep either a column-preserving CUP or a plain home.
func TestClearVT(t *testing.T) {
	if got, want := clearVT(false, 5), []byte("\x1b[3J\x1b[2J\x1b[H"); !bytes.Equal(got, want) {
		t.Errorf("clearVT(false) = %q, want %q", got, want)
	}
	got := clearVT(true, 5)
	want := append([]byte("\x1b[3J\x1b[2J"), console.CUP(5, 0)...)
	if !bytes.Equal(got, want) {
		t.Errorf("clearVT(true) = %q, want %q", got, want)
	}
	if curXAfter(true, 5) != 5 || curXAfter(false, 5) != 0 {
		t.Errorf("curXAfter keep handling wrong")
	}
}
