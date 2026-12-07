package crane

// termhistory_test.go covers the terminal display's side file and the
// restart that replays it.

import (
	"os"
	"os/exec"
	"strings"
	"testing"
	"time"

	"github.com/antgroup/hugescm/internal/crane/term"
	"github.com/egoist/mygo/ui"
)

func TestTermHistoryFileRoundTrip(t *testing.T) {
	resetAppState()
	h := &term.History{Cols: 96, Rows: 30, Cwd: "/tmp", Shell: "/bin/bash", Text: "one\ntwo"}
	if err := writeTermHistory(h); err != nil {
		t.Fatalf("write: %v", err)
	}
	got := readTermHistory()
	if got == nil {
		t.Fatal("the record never read back")
	}
	if got.Cols != 96 || got.Rows != 30 || got.Cwd != "/tmp" ||
		got.Shell != "/bin/bash" || got.Text != "one\ntwo" {
		t.Errorf("round trip = %+v", got)
	}

	// A broken or versionless file is a fresh terminal, not a failure.
	path, err := termHistoryFile()
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte("{ not json"), 0o600); err != nil {
		t.Fatal(err)
	}
	if readTermHistory() != nil {
		t.Error("a broken file was restored")
	}
	if err := os.WriteFile(path, []byte(`{"version":99,"cols":80,"rows":24,"history":"x"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if readTermHistory() != nil {
		t.Error("a future version was restored")
	}
}

// TestTerminalHistoryRestoresOnNextRun feeds a marker, saves the display
// as the quit would, and builds the next run's shell from the same file.
func TestTerminalHistoryRestoresOnNextRun(t *testing.T) {
	if _, err := exec.LookPath("bash"); err != nil {
		t.Skip("no shell on this machine")
	}
	resetAppState()
	dir := newTestRepo(t)
	if err := app.openRepo(dir); err != nil {
		t.Fatalf("open: %v", err)
	}
	app.termOpen = true
	tv := app.ensureTermView()
	t.Cleanup(func() { tv.Close() })
	tv.SendText("printf 'restore-marker\\n'\r")
	waitTermText(t, tv, "restore-marker")

	// The quit's synchronous save.
	app.flushTermHistoryNow()
	saved := readTermHistory()
	if saved == nil || !strings.Contains(saved.Text, "restore-marker") {
		t.Fatalf("the display never reached the file: %+v", saved)
	}
	if saved.Cwd != dir && saved.Cwd != "" {
		t.Errorf("saved cwd = %q, want %q or empty", saved.Cwd, dir)
	}

	// A new run: the next shell replays the saved display.
	tv.Close()
	app.termView = nil
	app.termTabs = nil
	app.termRoot = nil
	app.termFocus = nil
	app.pendingTermHistories = readTermHistories()
	if len(app.pendingTermHistories) == 0 {
		t.Fatal("the next run loaded no display")
	}
	app.termOpen = true
	next := app.ensureTermView()
	t.Cleanup(next.Close)
	waitTermText(t, next, "restore-marker")
	if app.pendingTermHistories != nil {
		t.Errorf("the replay record was not spent")
	}
}

// TestTerminalHistoryPNGCapture writes the restored terminal — saved
// scrollback above, the fresh shell below — for the lead's pixel read.
func TestTerminalHistoryPNGCapture(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git not installed")
	}
	if _, err := exec.LookPath("bash"); err != nil {
		t.Skip("no shell on this machine")
	}
	resetAppState()
	dir := dumpGitRepo(t)
	tr := ui.NewTester(app.view, 1100, 720)
	tr.SetDark(true)
	if err := app.openTab(dir); err != nil {
		t.Fatalf("open: %v", err)
	}
	app.termOpen = true
	pump(tr, 8)
	tv := app.ensureTermView()
	tv.SendText("printf 'restored scrollback line one\\nrestored scrollback line two\\n'\r")
	waitTermText(t, tv, "restored scrollback line two")
	app.flushTermHistoryNow()

	// The next run replays the saved display under a fresh shell.
	tv.Close()
	app.termView = nil
	app.termTabs = nil
	app.termRoot = nil
	app.termFocus = nil
	app.pendingTermHistories = readTermHistories()
	app.termOpen = true
	pump(tr, 10)
	waitTermText(t, app.ensureTermView(), "restored scrollback line one")
	writeShot(t, "../../bin/crane/terminal-restored.png", tr)
}

// TestTerminalHistoryRestartThroughSession pins the real relaunch path:
// the quit flush writes session.json and the side file, and loadSession
// pairs them into a shell whose saved scrollback is back on screen.
func TestTerminalHistoryRestartThroughSession(t *testing.T) {
	if _, err := exec.LookPath("bash"); err != nil {
		t.Skip("no shell on this machine")
	}
	resetAppState()
	dir := newTestRepo(t)
	if err := app.openRepo(dir); err != nil {
		t.Fatalf("open: %v", err)
	}
	app.termOpen = true
	first := ui.NewTester(app.view, 1100, 720)
	pump(first, 8) // the pane lays out, so the saved geometry is the live one
	tv := app.ensureTermView()
	t.Cleanup(tv.Close)
	tv.SendText("printf 'relaunch-marker\\n'\r")
	waitTermText(t, tv, "relaunch-marker")
	app.flushSession()

	sf, err := sessionFile()
	if err != nil {
		t.Fatal(err)
	}
	sb, err := os.ReadFile(sf)
	if err != nil {
		t.Fatalf("the quit left no session: %v", err)
	}
	hf, err := termHistoryFile()
	if err != nil {
		t.Fatal(err)
	}
	hb, err := os.ReadFile(hf)
	if err != nil {
		t.Fatalf("the quit left no display: %v", err)
	}

	// Relaunch: clear the memory, keep the two files.
	resetAppState()
	if err := os.WriteFile(sf, sb, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(hf, hb, 0o600); err != nil {
		t.Fatal(err)
	}
	app.loadSession()
	tr := ui.NewTester(app.view, 1100, 720)
	pump(tr, 10)
	next := app.ensureTermView()
	t.Cleanup(next.Close)
	waitTermText(t, next, "relaunch-marker")
}

// TestTerminalHistoryRestoresWithoutASession pins the side file's
// independence: a crashed run can leave session.json missing while the
// debounced display write has already landed, and the next launch must
// still replay the scrollback.
func TestTerminalHistoryRestoresWithoutASession(t *testing.T) {
	if _, err := exec.LookPath("bash"); err != nil {
		t.Skip("no shell on this machine")
	}
	resetAppState()
	if err := writeTermHistories([]*term.History{{Cols: 80, Rows: 24, Text: "orphan-marker"}}); err != nil {
		t.Fatalf("write the display: %v", err)
	}
	if p, err := sessionFile(); err == nil {
		if err := os.Remove(p); err != nil && !os.IsNotExist(err) {
			t.Fatalf("drop the session: %v", err)
		}
	}
	app.loadSession()
	if len(app.pendingTermHistories) != 1 {
		t.Fatalf("the display did not load without a session: %d", len(app.pendingTermHistories))
	}
	dir := newTestRepo(t)
	if err := app.openRepo(dir); err != nil {
		t.Fatalf("open: %v", err)
	}
	app.termOpen = true
	tv := app.ensureTermView()
	t.Cleanup(tv.Close)
	waitTermText(t, tv, "orphan-marker")
}

// TestTerminalHistorySavesOnQuietOutput checks the debounced side-file
// write: a burst schedules one, and the frame writes it after the beat.
func TestTerminalHistorySavesOnQuietOutput(t *testing.T) {
	if _, err := exec.LookPath("bash"); err != nil {
		t.Skip("no shell on this machine")
	}
	resetAppState()
	dir := newTestRepo(t)
	if err := app.openRepo(dir); err != nil {
		t.Fatalf("open: %v", err)
	}
	app.termOpen = true
	tv := app.ensureTermView()
	t.Cleanup(tv.Close)
	tv.SendText("printf 'quiet-marker\\n'\r")
	waitTermText(t, tv, "quiet-marker")

	deadline := time.Now().Add(slowWait(4 * time.Second))
	for time.Now().Before(deadline) {
		app.persistTick()
		if h := readTermHistory(); h != nil && strings.Contains(h.Text, "quiet-marker") {
			return
		}
		time.Sleep(50 * time.Millisecond)
	}
	t.Fatal("the quiet save never landed")
}

// TestTermHistoryMultiPaneRoundTrip keeps each pane's display in tree
// order.
func TestTermHistoryMultiPaneRoundTrip(t *testing.T) {
	resetAppState()
	hs := []*term.History{
		{Cols: 80, Rows: 24, Cwd: "/one", Shell: "/bin/bash", Text: "one"},
		{Cols: 100, Rows: 30, Cwd: "/two", Shell: "/bin/zsh", Text: "two", Styled: true},
	}
	if err := writeTermHistories(hs); err != nil {
		t.Fatalf("write: %v", err)
	}
	got := readTermHistories()
	if len(got) != 2 {
		t.Fatalf("read %d panes, want 2: %+v", len(got), got)
	}
	if got[0].Text != "one" || got[0].Cwd != "/one" || got[0].Cols != 80 {
		t.Errorf("pane 0 = %+v", got[0])
	}
	if got[1].Text != "two" || got[1].Cwd != "/two" || got[1].Cols != 100 || !got[1].Styled {
		t.Errorf("pane 1 = %+v", got[1])
	}
}

// TestTermHistoryKeepsEmptyPanePlaceholder pins the tree-order pairing: a
// pane with no output still occupies its slot.
func TestTermHistoryKeepsEmptyPanePlaceholder(t *testing.T) {
	resetAppState()
	hs := []*term.History{
		{Cols: 80, Rows: 24},
		{Cols: 90, Rows: 30, Cwd: "/two", Text: "two"},
	}
	if err := writeTermHistories(hs); err != nil {
		t.Fatalf("write: %v", err)
	}
	got := readTermHistories()
	if len(got) != 2 {
		t.Fatalf("read %d panes, want 2", len(got))
	}
	if got[0].Text != "" || got[0].Cwd != "" || got[0].Cols != 80 {
		t.Errorf("placeholder pane = %+v", got[0])
	}
	if got[1].Text != "two" || got[1].Cwd != "/two" {
		t.Errorf("second pane = %+v", got[1])
	}
}
