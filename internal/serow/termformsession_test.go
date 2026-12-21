package serow

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
)

// useTempSession redirects session.json (and its terminal-session.json
// sibling) into a temp dir for one test.
func useTempSession(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	old := sessionFile
	sessionFile = func() (string, error) { return filepath.Join(dir, "session.json"), nil }
	t.Cleanup(func() { sessionFile = old })
	return dir
}

// TestTerminalFormRememberSessions pins the --terminal session memory:
// with the preference on, tabs, split layouts, the active tab and each
// pane's display survive a restart; the floating card folds back into
// the tiled tree and the workbench session file stays untouched.
func TestTerminalFormRememberSessions(t *testing.T) {
	resetAppState()
	t.Cleanup(resetAppState)
	dir := useTempSession(t)
	base := t.TempDir()
	app.termRememberSessions = true
	if err := app.boot(bootPlan{form: surfaceTerminal, path: base}); err != nil {
		t.Fatalf("boot: %v", err)
	}
	tr := ui.NewTester(app.view, 1000, 700)
	pump(tr, 10)
	// Tab 1: split, then float the focused pane and leave a marker in
	// the floating shell's display.
	app.splitFocusedPane(termAxisCols)
	pump(tr, 8)
	app.floatFocusedPane()
	tr.Advance(300 * time.Millisecond)
	marker := app.focusedTermPane().tv
	marker.SendText("printf 'form-marker\\n'\r")
	waitTermText(t, marker, "form-marker")
	if len(app.termFloats) != 1 {
		t.Fatalf("tab 1 floats = %d, want 1", len(app.termFloats))
	}
	// Tab 2: its own stacked split.
	app.newTermTab()
	pump(tr, 10)
	app.splitFocusedPane(termAxisRows)
	pump(tr, 8)
	// Leave tab 1 active for the restart check.
	app.activateTermTab(0)
	pump(tr, 8)
	if app.termTabActive != 0 || len(app.termTabSet) != 2 {
		t.Fatalf("setup tabs = %d active = %d", len(app.termTabSet), app.termTabActive)
	}
	app.flushSession()
	file, err := termFormSessionPath()
	if err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(file); err != nil {
		t.Fatalf("terminal-session.json missing: %v", err)
	}
	if _, err := os.Stat(filepath.Join(dir, "session.json")); err == nil {
		t.Errorf("the terminal form wrote the workbench session file")
	}

	// Restart: rebuild app state from the saved file.
	resetAppState()
	t.Cleanup(resetAppState)
	app.termRememberSessions = true
	if err := app.boot(bootPlan{form: surfaceTerminal, path: base}); err != nil {
		t.Fatalf("reboot: %v", err)
	}
	if len(app.termTabSet) != 2 {
		t.Fatalf("restored tabs = %d, want 2", len(app.termTabSet))
	}
	if app.termTabActive != 0 {
		t.Errorf("restored active = %d, want 0", app.termTabActive)
	}
	if len(app.termFloats) != 0 {
		t.Errorf("restored floats = %d, want the card folded back into the tree", len(app.termFloats))
	}
	tr2 := ui.NewTester(app.view, 1000, 700)
	pump(tr2, 10)
	leaves := termLeaves(app.termRoot)
	if len(leaves) != 2 {
		t.Fatalf("tab 1 restored leaves = %d, want 2", len(leaves))
	}
	// Check display replay on any restored leaf.
	found := false
	deadline := time.Now().Add(slowWait(8 * time.Second))
	for time.Now().Before(deadline) && !found {
		for _, p := range termLeaves(app.termRoot) {
			if p.tv != nil && strings.Contains(p.tv.GridText(), "form-marker") {
				found = true
			}
		}
		if !found {
			time.Sleep(100 * time.Millisecond)
		}
	}
	if !found {
		t.Errorf("the restored tab lost the saved pane display")
	}
	// Tab 2 kept its rows split.
	app.activateTermTab(1)
	pump(tr2, 10)
	if got := len(termLeaves(app.termRoot)); got != 2 {
		t.Errorf("tab 2 restored leaves = %d, want 2", got)
	}
	if app.termRoot == nil || app.termRoot.axis != termAxisRows {
		t.Errorf("tab 2 axis = %v, want rows", app.termRoot)
	}
}

// TestTerminalFormRememberDisabled pins the default: no setting, no
// terminal-session.json, and the form starts fresh with one tab.
func TestTerminalFormRememberDisabled(t *testing.T) {
	resetAppState()
	t.Cleanup(resetAppState)
	useTempSession(t)
	base := t.TempDir()
	if err := app.boot(bootPlan{form: surfaceTerminal, path: base}); err != nil {
		t.Fatalf("boot: %v", err)
	}
	tr := ui.NewTester(app.view, 1000, 700)
	pump(tr, 8)
	app.splitFocusedPane(termAxisCols)
	pump(tr, 6)
	app.newTermTab()
	pump(tr, 6)
	app.flushSession()
	path, err := termFormSessionPath()
	if err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(path); err == nil {
		t.Errorf("remember off still wrote %s", path)
	}
	resetAppState()
	app.termRememberSessions = false
	if err := app.boot(bootPlan{form: surfaceTerminal, path: base}); err != nil {
		t.Fatalf("reboot: %v", err)
	}
	if len(app.termTabSet) != 1 || app.termTabActive != 0 {
		t.Errorf("fresh boot tabs = %d active = %d, want 1/0", len(app.termTabSet), app.termTabActive)
	}
}

// TestRememberSessionsSetting pins the preference round-trip through
// serow.toml and the Startup pane's switch.
func TestRememberSessionsSetting(t *testing.T) {
	dir := t.TempDir()
	withConfigFile(t, dir)
	resetAppState()
	t.Cleanup(resetAppState)
	if err := app.loadConfig(); err != nil {
		t.Fatal(err)
	}
	if app.termRememberSessions {
		t.Fatal("remember_sessions defaulted on")
	}
	app.setSettingRememberSessions(true)
	if !app.termRememberSessions {
		t.Fatal("the setter did not latch the preference")
	}
	body, err := os.ReadFile(filepath.Join(dir, "serow.toml"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(body), "remember_sessions = true") {
		t.Errorf("config did not persist remember_sessions:\n%s", body)
	}
	// Reload from disk into fresh state.
	resetAppState()
	if err := app.loadConfig(); err != nil {
		t.Fatal(err)
	}
	if !app.termRememberSessions {
		t.Error("loadConfig did not restore remember_sessions")
	}
}

// TestTerminalTabRenamePersists pins a custom session tab name through
// terminal-session.json, separate from the seat's default label.
func TestTerminalTabRenamePersists(t *testing.T) {
	resetAppState()
	t.Cleanup(resetAppState)
	useTempSession(t)
	base := t.TempDir()
	app.termRememberSessions = true
	if err := app.boot(bootPlan{form: surfaceTerminal, path: base}); err != nil {
		t.Fatalf("boot: %v", err)
	}
	tr := ui.NewTester(app.view, 1000, 700)
	pump(tr, 8)
	app.startTermTabRename(0)
	app.termTabEditText.Set("deploy")
	app.commitTermTabRename(0, "deploy")
	pump(tr, 4)
	if got := app.termTabLabel(0); got != "deploy" {
		t.Fatalf("renamed label = %q", got)
	}
	app.flushSession()
	path, err := termFormSessionPath()
	if err != nil {
		t.Fatal(err)
	}
	body, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("terminal-session.json missing: %v", err)
	}
	if !strings.Contains(string(body), `"name": "deploy"`) || !strings.Contains(string(body), `"label": "Terminal 1"`) {
		t.Errorf("session record lost the custom name or seat label:\n%s", body)
	}
	resetAppState()
	app.termRememberSessions = true
	if err := app.boot(bootPlan{form: surfaceTerminal, path: base}); err != nil {
		t.Fatalf("reboot: %v", err)
	}
	if len(app.termTabSet) != 1 {
		t.Fatalf("restored tabs = %d, want 1", len(app.termTabSet))
	}
	if app.termTabSet[0].label != "Terminal 1" || app.termTabSet[0].name != "deploy" {
		t.Errorf("restored tab label=%q name=%q", app.termTabSet[0].label, app.termTabSet[0].name)
	}
	tr2 := ui.NewTester(app.view, 1000, 700)
	pump(tr2, 8)
	if got := app.termTabLabel(0); got != "deploy" {
		t.Errorf("restored tab label = %q, want deploy", got)
	}
}
