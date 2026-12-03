package crane

// termhistory_test.go covers the terminal display's side file and the
// restart that replays it.

import (
	"os"
	"os/exec"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
)

func TestTermHistoryFileRoundTrip(t *testing.T) {
	resetAppState()
	h := &History{Cols: 96, Rows: 30, Cwd: "/tmp", Shell: "/bin/bash", Text: "one\ntwo"}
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
	app.pendingTermHistory = readTermHistory()
	if app.pendingTermHistory == nil {
		t.Fatal("the next run loaded no display")
	}
	app.termOpen = true
	next := app.ensureTermView()
	t.Cleanup(next.Close)
	waitTermText(t, next, "restore-marker")
	if app.pendingTermHistory != nil {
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
	app.pendingTermHistory = readTermHistory()
	app.termOpen = true
	pump(tr, 10)
	waitTermText(t, app.ensureTermView(), "restored scrollback line one")
	writeShot(t, "../../bin/crane/terminal-restored.png", tr)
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
