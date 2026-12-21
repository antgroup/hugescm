package term

import (
	"testing"

	"github.com/antgroup/hugescm/modules/vt"
)

// TestPromptMarkersOnlyWakeOnVisibleChange pins the page-rebuild contract:
// the page paints the head's dir line and exit voice, so a repeated OSC 7
// or a clean OSC 133;D paints the same face and must not ask for a page
// rebuild, while a real directory or exit-mark change still does.
func TestPromptMarkersOnlyWakeOnVisibleChange(t *testing.T) {
	wakes := 0
	tv := &View{OnWake: func() { wakes++ }}

	tv.applyCWD(vt.CwdChangedAction{Cwd: "/work"})
	if wakes != 1 {
		t.Fatalf("first cwd wake = %d, want 1", wakes)
	}
	// Every prompt re-reports the same cwd.
	for range 3 {
		tv.applyCWD(vt.CwdChangedAction{Cwd: "/work"})
	}
	if wakes != 1 {
		t.Fatalf("repeated same cwd woke the page (%d wakes)", wakes)
	}
	tv.applyCWD(vt.CwdChangedAction{Cwd: "/work/sub"})
	if wakes != 2 {
		t.Fatalf("a moved cwd did not wake the page (%d wakes)", wakes)
	}

	// A clean exit paints nothing, so clean-to-clean is not a change.
	tv.applyCommandExit(vt.CommandExitAction{Code: 0})
	tv.applyCommandExit(vt.CommandExitAction{Code: 0})
	if wakes != 2 {
		t.Fatalf("clean exits woke the page (%d wakes)", wakes)
	}
	tv.applyCommandExit(vt.CommandExitAction{Code: 3})
	if wakes != 3 {
		t.Fatalf("a failed exit did not wake the page (%d wakes)", wakes)
	}
	tv.applyCommandExit(vt.CommandExitAction{Code: 3})
	if wakes != 3 {
		t.Fatalf("a repeated exit code woke the page (%d wakes)", wakes)
	}
	if got := tv.ExitMark(); got != 3 {
		t.Fatalf("ExitMark = %d, want 3", got)
	}
	// Clearing the mark changes the painted voice back to none.
	tv.applyCommandExit(vt.CommandExitAction{Code: 0})
	if wakes != 4 {
		t.Fatalf("clearing the exit mark did not wake the page (%d wakes)", wakes)
	}
	if got := tv.ExitMark(); got != 0 {
		t.Fatalf("cleared ExitMark = %d, want 0", got)
	}
}
