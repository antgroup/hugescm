package serow

// frame_rebuild_test.go pins the background landing seams that must wake
// a frame without remaking the page: editor typing past the dirty mark,
// the idle draft write, and the terminal's per-prompt OSC markers.

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
)

// waitInitialLoads pumps until a freshly opened repository's first reads
// (status and history) have landed and the frame has settled, so a test
// counting later page rebuilds does not catch an opening landing.
func waitInitialLoads(t *testing.T, tr *ui.Tester, wt *workspaceTab) {
	t.Helper()
	deadline := time.Now().Add(slowWait(8 * time.Second))
	for time.Now().Before(deadline) {
		pump(tr, 2)
		loaded, has := wt.historyStates()
		if loaded && has && wt.statusLoadedNow() {
			break
		}
	}
	pump(tr, 6)
}

// TestEditorTypingOnlyRebuildsOnDirtyChange pins the dirty-dot contract:
// the page shows the mark when the buffer turns dirty, but further
// keystrokes paint the same mark and must not remount the editor.
func TestEditorTypingOnlyRebuildsOnDirtyChange(t *testing.T) {
	resetAppState()
	t.Cleanup(resetAppState)
	dir := scratchGitRepo(t, map[string]string{"a.txt": "one\n"})
	if err := app.openRepo(dir); err != nil {
		t.Fatalf("open: %v", err)
	}
	tr := ui.NewTester(app.view, float32(1100), float32(720))
	tr.SetDark(true)
	pump(tr, 6)
	tab := app.tab()
	if tab == nil {
		t.Fatal("no repository tab")
	}
	app.openCodeTab(tab, "a.txt")
	var ft *fileTab
	deadline := time.Now().Add(slowWait(8 * time.Second))
	for time.Now().Before(deadline) {
		pump(tr, 2)
		ft = tab.activeFileTab()
		if ft != nil && ft.ed != nil {
			break
		}
	}
	if ft == nil || ft.ed == nil {
		t.Fatalf("the editor never landed: %+v", ft)
	}
	waitInitialLoads(t, tr, tab)
	tr.Press(ui.Point{X: 550, Y: 200}, 0)
	tr.Release(ui.Point{X: 550, Y: 200})
	pump(tr, 3)
	ver := app.ver.Peek()

	tr.Type("A")
	pump(tr, 4)
	if !ft.dirty() {
		t.Fatal("the first edit did not dirty the buffer")
	}
	verDirty := app.ver.Peek()
	if verDirty == ver {
		t.Fatal("the clean-to-dirty transition did not rebuild the page")
	}
	// Further keystrokes keep the dirty mark; the page must stand.
	tr.Type("B")
	pump(tr, 3)
	tr.Type("C")
	pump(tr, 3)
	if got := app.ver.Peek(); got != verDirty {
		t.Fatalf("typing past the dirty mark rebuilt the page (ver %d -> %d)", verDirty, got)
	}
	if !ft.dirty() {
		t.Fatal("the buffer stopped reading dirty")
	}
}

// TestDraftWriteDoesNotRebuildPage pins the idle draft writer: its save
// changes nothing on screen, so the completion wakes a frame at most and
// never remakes the page.
func TestDraftWriteDoesNotRebuildPage(t *testing.T) {
	tr, tab, _ := dirtyCodeTab(t)
	waitInitialLoads(t, tr, tab)
	ver := app.ver.Peek()
	// Force one draft flush now; OnFrame runs the snapshot and the
	// goroutine writes off-frame.
	app.mu.Lock()
	app.draftDue = true
	app.mu.Unlock()
	deadline := time.Now().Add(slowWait(6 * time.Second))
	for time.Now().Before(deadline) {
		pump(tr, 1)
		app.mu.Lock()
		writing, due := app.draftWriting, app.draftDue
		app.mu.Unlock()
		if !writing && !due {
			break
		}
		time.Sleep(5 * time.Millisecond)
	}
	pump(tr, 4)
	if got := app.ver.Peek(); got != ver {
		t.Fatalf("a draft write rebuilt the page (ver %d -> %d)", ver, got)
	}
}

// TestTerminalPromptMarkersDoNotRebuildPage pins the OSC 7 / 133;D seam:
// repeated prompts reporting the same cwd and a clean exit leave the page
// standing, while a changed exit code still asks for its rebuild.
func TestTerminalPromptMarkersDoNotRebuildPage(t *testing.T) {
	if _, err := exec.LookPath("sh"); err != nil {
		t.Skip("no POSIX sh on this machine")
	}
	resetAppState()
	t.Cleanup(resetAppState)
	withConfigFile(t, t.TempDir())
	oldArgs, oldProfiles := app.cfg.Terminal.Args, app.cfg.Terminal.Profiles
	t.Cleanup(func() {
		app.cfg.Terminal.Args, app.cfg.Terminal.Profiles = oldArgs, oldProfiles
	})
	dir := t.TempDir()
	gates := t.TempDir()
	gate1, gate2 := filepath.Join(gates, "phase1"), filepath.Join(gates, "phase2")
	script := fmt.Sprintf(`d=$PWD; `+
		`printf '\033]7;file://%%s%%s\007' "$(hostname)" "$d"; `+
		`printf '\033]133;D;0\007'; `+
		`while [ ! -f %q ]; do sleep 0.05; done; `+
		`i=0; while [ $i -lt 5 ]; do `+
		`printf '\033]7;file://%%s%%s\007' "$(hostname)" "$d"; `+
		`printf '\033]133;D;0\007'; i=$((i+1)); done; `+
		`while [ ! -f %q ]; do sleep 0.05; done; `+
		`printf '\033]133;D;3\007'; sleep 2`, gate1, gate2)
	app.termShellOverride = "/bin/sh"
	app.cfg.Terminal.Args = []string{"-c", script}

	tr := ui.NewTester(app.view, float32(1100), float32(720))
	pump(tr, 2) // capture the window services
	tv := app.newTermView(dir, nil)
	t.Cleanup(func() { tv.Close() })

	deadline := time.Now().Add(slowWait(8 * time.Second))
	for time.Now().Before(deadline) {
		pump(tr, 1)
		if tv.CWD() != "" {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	if tv.CWD() == "" {
		t.Fatal("the initial OSC 7 never landed")
	}
	pump(tr, 4)
	ver := app.ver.Peek()

	// The repeated same-cwd / clean-exit prompt markers land through
	// ApplyCWD and ApplyCommandExit; the page must stand.
	if err := os.WriteFile(gate1, []byte("go"), 0o644); err != nil {
		t.Fatal(err)
	}
	time.Sleep(350 * time.Millisecond)
	pump(tr, 5)
	if got := app.ver.Peek(); got != ver {
		t.Fatalf("prompt markers rebuilt the page (ver %d -> %d)", ver, got)
	}

	// A failed command moves the painted exit voice, so it rebuilds once.
	if err := os.WriteFile(gate2, []byte("go"), 0o644); err != nil {
		t.Fatal(err)
	}
	deadline = time.Now().Add(slowWait(8 * time.Second))
	for time.Now().Before(deadline) && tv.ExitMark() != 3 {
		pump(tr, 1)
		time.Sleep(10 * time.Millisecond)
	}
	if tv.ExitMark() != 3 {
		t.Fatal("the failed exit marker never landed")
	}
	pump(tr, 4)
	if got := app.ver.Peek(); got <= ver {
		t.Fatalf("a nonzero exit did not rebuild the page (ver %d -> %d)", ver, got)
	}
}
