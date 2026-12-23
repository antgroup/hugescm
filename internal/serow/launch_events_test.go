package serow

import (
	"os"
	"path/filepath"
	"testing"
)

// TestOpenExternalPath pins the OS file-manager handoff: a folder fills
// a welcome workbench, else opens a new workbench window.
func TestOpenExternalPath(t *testing.T) {
	resetAppState()
	t.Cleanup(resetAppState)
	withConfigFile(t, t.TempDir())
	got := stubWindowPresent(t)

	welcomeDir := newTestRepo(t)
	app.openExternalPath(welcomeDir)
	if len(*got) != 0 {
		t.Fatalf("welcome handoff opened a window: %d", len(*got))
	}
	app.mu.Lock()
	busy := app.openBusy
	app.mu.Unlock()
	if !busy {
		t.Error("welcome handoff did not probe the folder")
	}

	// With a repository already open, the folder opens beside it.
	app.mu.Lock()
	app.openBusy = false
	app.mu.Unlock()
	if err := app.openTab(welcomeDir); err != nil {
		t.Fatalf("open primary: %v", err)
	}
	other := newTestRepo(t)
	app.openExternalPath(other)
	if len(*got) != 1 {
		t.Fatalf("folder handoff windows = %d, want 1", len(*got))
	}
	if w := (*got)[0]; w.repoRoot() != other || !w.newWindow {
		t.Errorf("handoff window = root %q secondary %v", w.repoRoot(), w.newWindow)
	}
}

// TestActivateOpensWindowWhenNoneLive pins the macOS Dock-click path:
// re-activation with no window left opens a fresh workbench window.
func TestActivateOpensWindowWhenNoneLive(t *testing.T) {
	resetAppState()
	t.Cleanup(resetAppState)
	withConfigFile(t, t.TempDir())
	got := stubWindowPresent(t)
	app.Host.removeWindow(app)
	app.activateWindow()
	if len(*got) != 1 {
		t.Fatalf("activate windows = %d, want 1", len(*got))
	}
	if w := (*got)[0]; w.surface != surfaceFull {
		t.Errorf("activate window surface = %v", w.surface)
	}
	if _, err := os.Stat(filepath.Join(t.TempDir(), "missing")); err == nil {
		t.Fatal("fixture sanity")
	}
}
