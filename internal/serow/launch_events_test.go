package serow

import (
	"os"
	"path/filepath"
	"testing"
)

// TestSecondInstancePathOpensNewWindow pins the VS Code default: a
// launch with an explicit repository opens a new window beside the
// running workbench, while --reuse-window hands it to the active one.
func TestSecondInstancePathOpensNewWindow(t *testing.T) {
	resetAppState()
	withConfigFile(t, t.TempDir())
	got := stubWindowPresent(t)
	dirA := newTestRepo(t)
	dirB := newTestRepo(t)
	// Cleanups run LIFO: register the reset after the repos' TempDirs so
	// the backends and watchers stop before those directories are removed.
	t.Cleanup(resetAppState)
	if err := app.openTab(dirA); err != nil {
		t.Fatalf("open primary: %v", err)
	}

	app.secondInstance([]string{dirB}, "/")
	if len(*got) != 1 {
		t.Fatalf("path launch windows = %d, want 1", len(*got))
	}
	w := (*got)[0]
	if w.surface != surfaceFull || w.repoRoot() != dirB || !w.newWindow {
		t.Errorf("new window = surface %v root %q secondary %v", w.surface, w.repoRoot(), w.newWindow)
	}
	if len(app.hostWindows()) != 2 {
		t.Errorf("host windows = %d, want 2", len(app.hostWindows()))
	}

	app.secondInstance([]string{"--reuse-window", dirB}, "/")
	if len(*got) != 1 {
		t.Fatalf("reuse-window opened a window: %d", len(*got))
	}
	if app.repoRoot() != dirA {
		t.Errorf("reuse-window changed the primary repo to %q", app.repoRoot())
	}
	app.mu.Lock()
	busy := app.openBusy
	app.mu.Unlock()
	if !busy {
		t.Error("reuse-window did not probe the active workbench")
	}
}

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
