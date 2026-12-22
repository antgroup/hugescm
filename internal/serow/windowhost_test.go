package serow

import (
	"path/filepath"
	"testing"

	"github.com/egoist/mygo/ui"
)

// TestHostNewWindowStateSharesHostNotRepo pins the single-process
// multi-window split: sibling windows share Host settings/windows but own
// separate repository tabs and session flags.
func TestHostNewWindowStateSharesHostNotRepo(t *testing.T) {
	resetAppState()
	t.Cleanup(resetAppState)
	withConfigFile(t, t.TempDir())
	dirA := newTestRepo(t)
	dirB := newTestRepo(t)
	if err := app.openTab(dirA); err != nil {
		t.Fatalf("open primary: %v", err)
	}
	b, err := app.newWindowState(bootPlan{form: surfaceFull, path: dirB, newWindow: true})
	if err != nil {
		t.Fatalf("new window state: %v", err)
	}
	if b.Host != app.Host {
		t.Fatal("secondary window does not share the host")
	}
	if got := app.tab().root; got != dirA {
		t.Errorf("primary repo = %q, want %q", got, dirA)
	}
	if got := b.tab().root; got != dirB {
		t.Errorf("secondary repo = %q, want %q", got, dirB)
	}
	if !b.newWindow {
		t.Error("secondary window was not marked secondary")
	}
	if n := len(app.hostWindows()); n != 2 {
		t.Fatalf("host windows = %d, want 2", n)
	}

	// Shared terminal/appearance preferences are one Host field.
	app.setSettingTheme("nord")
	if b.termTheme != "nord" {
		t.Errorf("secondary window did not see shared theme: %q", b.termTheme)
	}

	// A settings change invalidates every window's view services.
	invA, invB := 0, 0
	app.svcMu.Lock()
	app.svc.invalidate = func() { invA++ }
	app.svcMu.Unlock()
	b.svcMu.Lock()
	b.svc.invalidate = func() { invB++ }
	b.svcMu.Unlock()
	app.setSettingMinimap(true)
	if invA == 0 || invB == 0 {
		t.Errorf("setting broadcast invalidates = primary %d, secondary %d; want both", invA, invB)
	}
}

// TestSecondInstanceNewWindowOpensInProcess pins CLI handoff: a later
// launch with --new-window opens another window on the running Host
// instead of touching the primary window or spawning a process.
func TestSecondInstanceNewWindowOpensInProcess(t *testing.T) {
	resetAppState()
	t.Cleanup(resetAppState)
	withConfigFile(t, t.TempDir())
	got := stubWindowPresent(t)
	dirA := newTestRepo(t)
	dirB := newTestRepo(t)
	if err := app.openTab(dirA); err != nil {
		t.Fatalf("open primary: %v", err)
	}
	// A plain relaunch (Finder, Dock) carries no path and a non-repo cwd:
	// it must only focus the running window, not try to open that dir.
	app.secondInstance(nil, t.TempDir())
	if len(*got) != 0 {
		t.Fatalf("plain relaunch opened a window: %d", len(*got))
	}
	if app.repoRoot() != dirA {
		t.Errorf("plain relaunch changed the primary repo to %q", app.repoRoot())
	}
	app.mu.Lock()
	busy, landing := app.openBusy, app.openLanding
	app.mu.Unlock()
	if busy || landing != nil {
		t.Errorf("plain relaunch started an open probe")
	}
	app.secondInstance([]string{"--new-window", dirB}, "/")
	if len(*got) != 1 {
		t.Fatalf("new-window launches = %d, want 1", len(*got))
	}
	w := (*got)[0]
	if w.surface != surfaceFull || w.repoRoot() != dirB || !w.newWindow {
		t.Errorf("new window = surface %v root %q secondary %v", w.surface, w.repoRoot(), w.newWindow)
	}
	if app.repoRoot() != dirA {
		t.Errorf("primary repo changed to %q, want %q", app.repoRoot(), dirA)
	}
	if len(app.hostWindows()) != 2 {
		t.Errorf("host windows = %d, want 2", len(app.hostWindows()))
	}

	// --diagnostics --new-window opens an independent diagnostics window.
	app.secondInstance([]string{"--diagnostics", "--new-window", dirB}, "/")
	if len(*got) != 2 {
		t.Fatalf("diagnostics-window launches = %d, want 2", len(*got))
	}
	dw := (*got)[1]
	if dw.surface != surfaceDiagnostics || dw.repoRoot() != dirB {
		t.Errorf("diagnostics window = surface %v root %q", dw.surface, dw.repoRoot())
	}
	// The plain --diagnostics handoff still switches the existing window
	// rather than opening another window.
	app.secondInstance([]string{"--diagnostics", dirB}, "/")
	if len(*got) != 2 {
		t.Errorf("plain diagnostics handoff opened a new window: %d", len(*got))
	}

	// Editor and terminal CLI launches open their windows in-process too.
	file := filepath.Join(dirA, "note.go")
	if err := writeWorktreeFile(file, "package main\n"); err != nil {
		t.Fatal(err)
	}
	app.secondInstance([]string{"--editor", file}, "/")
	if len(*got) != 3 || (*got)[2].surface != surfaceEditor || (*got)[2].surfaceDir != file {
		t.Fatalf("editor launch = %d %+v", len(*got), (*got)[len(*got)-1])
	}
	termDir := t.TempDir()
	app.secondInstance([]string{"--terminal", termDir}, "/")
	if len(*got) != 4 || (*got)[3].surface != surfaceTerminal || (*got)[3].surfaceDir != termDir {
		t.Fatalf("terminal launch = %d %+v", len(*got), (*got)[len(*got)-1])
	}
}

// TestMultiWindowViewsRenderIndependently builds two testers on sibling
// contexts in one process and checks both surfaces draw their own repo.
func TestMultiWindowViewsRenderIndependently(t *testing.T) {
	resetAppState()
	t.Cleanup(resetAppState)
	withConfigFile(t, t.TempDir())
	dirA := newTestRepo(t)
	dirB := newTestRepo(t)
	if err := app.openTab(dirA); err != nil {
		t.Fatalf("open primary: %v", err)
	}
	b, err := app.newWindowState(bootPlan{form: surfaceFull, path: dirB, newWindow: true})
	if err != nil {
		t.Fatalf("new window state: %v", err)
	}
	trA := ui.NewTester(app.view, float32(1100), float32(720))
	trB := ui.NewTester(b.view, float32(1100), float32(720))
	pump(trA, 6)
	pump(trB, 6)
	if !trA.HasText("Changes") || !trB.HasText("Changes") {
		t.Fatalf("one window never rendered: A=%v B=%v", trA.Texts(), trB.Texts())
	}
	if len(trA.Untracked()) > 0 || len(trB.Untracked()) > 0 {
		t.Errorf("multi-window views have untracked reads: A=%v B=%v", trA.Untracked(), trB.Untracked())
	}
}
