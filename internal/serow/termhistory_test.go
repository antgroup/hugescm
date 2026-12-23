package serow

// termhistory_test.go covers the terminal display's side file and the
// restart that replays it.

import (
	"os"
	"os/exec"
	"strings"
	"testing"
	"time"

	"github.com/antgroup/hugescm/internal/serow/term"
	"github.com/egoist/mygo/ui"
)

// saveRepoHistories writes one repository's displays for a round trip.
func saveRepoHistories(t *testing.T, root string, hs []*term.History) {
	t.Helper()
	if err := writeTermHistories(map[string][]*term.History{root: hs}); err != nil {
		t.Fatalf("write: %v", err)
	}
}

// repoHistories reads one repository's saved displays.
func repoHistories(root string) []*term.History {
	return readTermHistories().Repos[root]
}

// firstRepoHistory reads one repository's first saved display.
func firstRepoHistory(root string) *term.History {
	hs := repoHistories(root)
	if len(hs) == 0 {
		return nil
	}
	return hs[0]
}

func TestTermHistoryFileRoundTrip(t *testing.T) {
	resetAppState()
	const root = "/repo"
	h := &term.History{Cols: 96, Rows: 30, CWD: "/tmp", Shell: "/bin/bash", Text: "one\ntwo"}
	saveRepoHistories(t, root, []*term.History{h})
	got := firstRepoHistory(root)
	if got == nil {
		t.Fatal("the record never read back")
	}
	if got.Cols != 96 || got.Rows != 30 || got.CWD != "/tmp" ||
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
	if firstRepoHistory(root) != nil {
		t.Error("a broken file was restored")
	}
	if err := os.WriteFile(path, []byte(`{"version":99,"cols":80,"rows":24,"history":"x"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if firstRepoHistory(root) != nil {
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
	saved := firstRepoHistory(app.repoRoot())
	if saved == nil || !strings.Contains(saved.Text, "restore-marker") {
		t.Fatalf("the display never reached the file: %+v", saved)
	}
	if saved.CWD != dir && saved.CWD != "" {
		t.Errorf("saved cwd = %q, want %q or empty", saved.CWD, dir)
	}

	// A new run: the next shell replays the saved display.
	tv.Close()
	app.termView = nil
	app.invalidate()
	app.termTabs = nil
	app.invalidate()
	app.termRoot = nil
	app.invalidate()
	app.termFocus = nil
	app.invalidate()
	app.pendingTermHistories = repoHistories(app.repoRoot())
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
	tr := ui.NewTester(app.view, float32(1100), float32(720))
	tr.SetDark(true)
	if err := app.openTab(dir); err != nil {
		t.Fatalf("open: %v", err)
	}
	app.termOpen = true
	app.invalidate()
	pump(tr, 8)
	tv := app.ensureTermView()
	tv.SendText("printf 'restored scrollback line one\\nrestored scrollback line two\\n'\r")
	waitTermText(t, tv, "restored scrollback line two")
	app.flushTermHistoryNow()

	// The next run replays the saved display under a fresh shell.
	tv.Close()
	app.termView = nil
	app.invalidate()
	app.termTabs = nil
	app.invalidate()
	app.termRoot = nil
	app.invalidate()
	app.termFocus = nil
	app.invalidate()
	app.pendingTermHistories = repoHistories(app.repoRoot())
	app.invalidate()
	app.termOpen = true
	app.invalidate()
	pump(tr, 10)
	waitTermText(t, app.ensureTermView(), "restored scrollback line one")
	writeShot(t, "../../bin/serow/terminal-restored.png", tr)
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
	first := ui.NewTester(app.view, float32(1100), float32(720))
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
	tr := ui.NewTester(app.view, float32(1100), float32(720))
	pump(tr, 10)
	next := app.ensureTermView()
	t.Cleanup(next.Close)
	waitTermText(t, next, "relaunch-marker")
}

// TestTerminalReposRestartThroughSession pins the repository-scoped
// restart: every visited repository keeps its display in the side file,
// and opening either one replays its own scrollback.
func TestTerminalReposRestartThroughSession(t *testing.T) {
	if _, err := exec.LookPath("bash"); err != nil {
		t.Skip("no shell on this machine")
	}
	resetAppState()
	dirA := newTestRepo(t)
	dirB := newTestRepo(t)
	tr := ui.NewTester(app.view, float32(1100), float32(720))
	open := func(dir, marker string) {
		t.Helper()
		if err := app.openRepo(dir); err != nil {
			t.Fatalf("open %s: %v", dir, err)
		}
		app.termOpen = true
		app.invalidate()
		pump(tr, 8)
		tv := app.ensureTermView()
		t.Cleanup(tv.Close)
		tv.SendText("printf '" + marker + "\\n'\r")
		waitTermText(t, tv, marker)
	}
	open(dirA, "repo-a-marker")
	open(dirB, "repo-b-marker")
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
		t.Fatalf("the quit left no displays: %v", err)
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
	tr = ui.NewTester(app.view, float32(1100), float32(720))
	pump(tr, 10)
	if got := app.repoRoot(); !sameRepoPath(got, dirB) {
		t.Fatalf("relaunch opened %q, want %q", got, dirB)
	}
	b := app.ensureTermView()
	t.Cleanup(b.Close)
	waitTermText(t, b, "repo-b-marker")
	if got := b.StartDir(); !sameRepoPath(got, dirB) {
		t.Errorf("B's shell started in %q, want %q", got, dirB)
	}

	// Opening A restores its parked tree with A's own display.
	if err := app.openRepo(dirA); err != nil {
		t.Fatalf("open A: %v", err)
	}
	pump(tr, 8)
	a := app.ensureTermView()
	t.Cleanup(a.Close)
	waitTermText(t, a, "repo-a-marker")
	if got := a.StartDir(); !sameRepoPath(got, dirA) {
		t.Errorf("A's shell started in %q, want %q", got, dirA)
	}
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
	if err := writeTermHistories(map[string][]*term.History{"": {{Cols: 80, Rows: 24, Text: "orphan-marker"}}}); err != nil {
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
		if h := firstRepoHistory(app.repoRoot()); h != nil && strings.Contains(h.Text, "quiet-marker") {
			return
		}
		time.Sleep(50 * time.Millisecond)
	}
	t.Fatal("the quiet save never landed")
}

// TestTerminalHistorySaveDoesNotRebuild pins the quiet beat to a frame
// wake: output must never ask for a page rebuild, whose remount replays
// a resting pointer's hover wash (a visible flicker).
func TestTerminalHistorySaveDoesNotRebuild(t *testing.T) {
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
	tr := ui.NewTester(app.view, float32(1000), float32(700))
	pump(tr, 10)
	// Let the startup prompt's own quiet save land before the snapshot.
	time.Sleep(1200 * time.Millisecond)
	pump(tr, 10)
	app.rebuildDirty.Store(false)
	v := app.ver.Peek()

	tv.SendText("printf 'no-rebuild-marker\\n'\r")
	deadline := time.Now().Add(slowWait(8 * time.Second))
	for time.Now().Before(deadline) {
		tr.Frame()
		time.Sleep(50 * time.Millisecond)
		h := firstRepoHistory(app.repoRoot())
		if h == nil || !strings.Contains(h.Text, "no-rebuild-marker") {
			continue
		}
		if got := app.ver.Peek(); got != v {
			t.Fatalf("the history save rebuilt the page: ver %d -> %d", v, got)
		}
		return
	}
	t.Fatal("the quiet save never landed")
}

// TestTermHistoryMultiPaneRoundTrip keeps each pane's display in tree
// order.
func TestTermHistoryMultiPaneRoundTrip(t *testing.T) {
	resetAppState()
	const root = "/repo"
	hs := []*term.History{
		{Cols: 80, Rows: 24, CWD: "/one", Shell: "/bin/bash", Text: "one"},
		{Cols: 100, Rows: 30, CWD: "/two", Shell: "/bin/zsh", Text: "two", Styled: true},
	}
	saveRepoHistories(t, root, hs)
	got := repoHistories(root)
	if len(got) != 2 {
		t.Fatalf("read %d panes, want 2: %+v", len(got), got)
	}
	if got[0].Text != "one" || got[0].CWD != "/one" || got[0].Cols != 80 {
		t.Errorf("pane 0 = %+v", got[0])
	}
	if got[1].Text != "two" || got[1].CWD != "/two" || got[1].Cols != 100 || !got[1].Styled {
		t.Errorf("pane 1 = %+v", got[1])
	}
}

// TestTermHistoryKeepsUnspawnedParkedDisplay pins the parked save: a
// repository whose tree has not spawned yet still keeps its restored
// display across a write of the other repositories.
func TestTermHistoryKeepsUnspawnedParkedDisplay(t *testing.T) {
	resetAppState()
	app.surface = surfaceFull
	leaf := &termPane{axis: termAxisLeaf,
		history: &term.History{Cols: 80, Rows: 24, Text: "parked-marker"}}
	app.termRepos = map[string]*termRepoState{"/parked": {root: leaf, focus: leaf}}
	app.pendingTermHistories = []*term.History{{Cols: 90, Rows: 30, Text: "pending-marker"}}
	app.flushTermHistoryNow()
	if got := firstRepoHistory("/parked"); got == nil || got.Text != "parked-marker" {
		t.Fatalf("the parked display was dropped: %+v", got)
	}
	if got := firstRepoHistory(""); got == nil || got.Text != "pending-marker" {
		t.Fatalf("the pending display was dropped: %+v", got)
	}
}

// TestTermHistoryReadsLegacyFile keeps the single-tree schema readable
// after the repository-keyed version.
func TestTermHistoryReadsLegacyFile(t *testing.T) {
	resetAppState()
	path, err := termHistoryFile()
	if err != nil {
		t.Fatal(err)
	}
	body := `{"version":3,"panes":[{"cols":80,"rows":24,"cwd":"/old","history":"legacy"}]}`
	if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
	set := readTermHistories()
	if len(set.Repos) != 0 || len(set.Legacy) != 1 {
		t.Fatalf("legacy file decoded as %+v", set)
	}
	if set.Legacy[0].Text != "legacy" || set.Legacy[0].CWD != "/old" || set.Legacy[0].Cols != 80 {
		t.Fatalf("legacy pane = %+v", set.Legacy[0])
	}
}

// TestTermHistoryKeepsRepositoriesApart writes two repositories' displays
// at once and reads each back under its own key.
func TestTermHistoryKeepsRepositoriesApart(t *testing.T) {
	resetAppState()
	if err := writeTermHistories(map[string][]*term.History{
		"/a": {{Cols: 80, Rows: 24, Text: "A"}},
		"/b": {{Cols: 90, Rows: 30, Text: "B"}},
	}); err != nil {
		t.Fatalf("write: %v", err)
	}
	if got := firstRepoHistory("/a"); got == nil || got.Text != "A" {
		t.Fatalf("repo a = %+v", got)
	}
	if got := firstRepoHistory("/b"); got == nil || got.Text != "B" || got.Cols != 90 {
		t.Fatalf("repo b = %+v", got)
	}
	if got := repoHistories("/c"); len(got) != 0 {
		t.Fatalf("an unvisited repo read back %d panes", len(got))
	}
}

// TestTermHistoryKeepsEmptyPanePlaceholder pins the tree-order pairing: a
// pane with no output still occupies its slot.
func TestTermHistoryKeepsEmptyPanePlaceholder(t *testing.T) {
	resetAppState()
	const root = "/repo"
	hs := []*term.History{
		{Cols: 80, Rows: 24},
		{Cols: 90, Rows: 30, CWD: "/two", Text: "two"},
	}
	saveRepoHistories(t, root, hs)
	got := repoHistories(root)
	if len(got) != 2 {
		t.Fatalf("read %d panes, want 2", len(got))
	}
	if got[0].Text != "" || got[0].CWD != "" || got[0].Cols != 80 {
		t.Errorf("placeholder pane = %+v", got[0])
	}
	if got[1].Text != "two" || got[1].CWD != "/two" {
		t.Errorf("second pane = %+v", got[1])
	}
}
