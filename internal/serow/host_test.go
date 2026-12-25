package serow

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/egoist/mygo/ui"
)

// TestMultiWindowMainSurfaceStaysWithOwnWindow pins the per-window main
// surface binding: two windows sharing one Host must draw their own open
// file tabs, never the other window's.
func TestMultiWindowMainSurfaceStaysWithOwnWindow(t *testing.T) {
	h := newHost()
	base := t.TempDir()
	fileA := filepath.Join(base, "alpha-window.txt")
	fileB := filepath.Join(base, "beta-window.txt")
	for path, body := range map[string]string{fileA: "alpha body\n", fileB: "beta body\n"} {
		if err := os.WriteFile(path, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	open := func(file string) *App {
		a := h.newWindowApp()
		a.ensureViewSignals()
		wt := a.openDetachedWorkspaceTab()
		a.openSimpleTab(wt, file)
		t.Cleanup(func() {
			if wt.cancel != nil {
				wt.cancel()
			}
			wt.closed.Store(true)
		})
		return a
	}
	a := open(fileA)
	b := open(fileB)

	trA := ui.NewTester(a.view, 1100, 720)
	trB := ui.NewTester(b.view, 1100, 720)
	for range 3 {
		trA.Frame()
		trB.Frame()
	}
	if !trA.HasText("Code editor") || !trA.HasText("alpha-window.txt") || trA.HasText("beta-window.txt") {
		t.Errorf("primary window faces = %v, want its own alpha editor only", trA.Texts())
	}
	if !trB.HasText("Code editor") || !trB.HasText("beta-window.txt") || trB.HasText("alpha-window.txt") {
		t.Errorf("secondary window faces = %v, want its own beta editor only", trB.Texts())
	}
}

// TestLoadedHistoryFollowsItsTab pins the rail foot's lookup to the
// window's own tab instead of the process-global primary window.
func TestLoadedHistoryFollowsItsTab(t *testing.T) {
	loaded := &workspaceTab{}
	loaded.mu.Lock()
	loaded.historyLoaded = true
	loaded.mu.Unlock()
	pending := &workspaceTab{}
	if !loadedHistory(loaded) {
		t.Error("a loaded tab reported no history")
	}
	if loadedHistory(pending) {
		t.Error("a pending tab reported history loaded")
	}
}
