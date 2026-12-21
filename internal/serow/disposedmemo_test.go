package serow

import (
	"testing"

	"github.com/egoist/mygo/ui"
)

// TestSurfacesLeaveNoDisposedMemos guards mygo 1.0's memo lifetime rule:
// a memo made in a view goes with that view, and reads after it went keep
// the last value for good. mygo reports each such read; serow's only memos
// are per row and per command center open, so none may be read after its
// component's teardown.
func TestSurfacesLeaveNoDisposedMemos(t *testing.T) {
	dir := scratchGitRepo(t, map[string]string{
		"main.go":        "package main\nfunc main() {}\n",
		"notes.txt":      "notes\n",
		"docs/readme.md": "# readme\n",
	})
	resetAppState()
	if err := app.openTab(dir); err != nil {
		t.Fatalf("open: %v", err)
	}
	tr := ui.NewTester(app.view, float32(1100), float32(720))
	pump(tr, 6)

	// The command center makes its rows memo per open; closing it
	// disposes that component. Two open/close cycles.
	for range 2 {
		tr.Key(ui.Ctrl, ui.KeyP)
		pump(tr, 4)
		tr.Key(ui.Modifiers(0), ui.KeyEscape)
		pump(tr, 4)
	}

	// The file tree's per-row memos across selection and rebuilds.
	if wt := app.tab(); wt != nil {
		wt.mu.Lock()
		wt.viewSel = viewFiles
		wt.treeOpenDirs = map[string]bool{"": true, "docs": true}
		wt.selPath = "main.go"
		wt.mu.Unlock()
		app.invalidate()
		pump(tr, 6)
	}

	if got := tr.DisposedMemos(); len(got) > 0 {
		t.Errorf("surfaces used a memo after its component went: %v", got)
	}
}
