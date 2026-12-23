package serow

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"github.com/egoist/mygo/ui"
)

func stubWindowPresent(t *testing.T) *[]*App {
	t.Helper()
	got := &[]*App{}
	old := presentWindow
	presentWindow = func(a *App) {
		*got = append(*got, a)
	}
	t.Cleanup(func() { presentWindow = old })
	return got
}

// TestWindowFormArgsRoundTrip pins each standalone-window argv through
// the real CLI parser.
func TestWindowFormArgsRoundTrip(t *testing.T) {
	diagDir := t.TempDir()
	diag, err := parseCLI([]string{"--diagnostics", "--new-window", diagDir})
	if err != nil {
		t.Fatalf("diagnostics args: %v", err)
	}
	if !diag.Diagnostics || !diag.NewWindow || diag.Path != diagDir {
		t.Errorf("diagnostics CLI = %+v", diag)
	}
	plan, err := resolveBoot(diag, "/")
	if err != nil {
		t.Fatalf("resolve diagnostics: %v", err)
	}
	if plan.form != surfaceDiagnostics || !plan.newWindow || plan.path != diagDir {
		t.Errorf("diagnostics plan = %+v", plan)
	}

	ed, err := parseCLI([]string{"--editor", "/tmp/a.go"})
	if err != nil {
		t.Fatalf("editor args: %v", err)
	}
	if !ed.Editor || ed.Path != "/tmp/a.go" {
		t.Errorf("editor CLI = %+v", ed)
	}
	vcsDir := t.TempDir()
	vcs, err := parseCLI([]string{"--new-window", vcsDir})
	if err != nil {
		t.Fatalf("vcs args: %v", err)
	}
	if !vcs.NewWindow || vcs.Path != vcsDir || vcs.Terminal || vcs.Editor || vcs.Diagnostics {
		t.Errorf("vcs CLI = %+v", vcs)
	}
	plan, err = resolveBoot(vcs, "/")
	if err != nil {
		t.Fatalf("resolve vcs: %v", err)
	}
	if plan.form != surfaceFull || !plan.newWindow || plan.path != vcsDir {
		t.Errorf("vcs plan = %+v", plan)
	}
	term, err := parseCLI([]string{"--terminal", "--profile", "Work", "/tmp/term"})
	if err != nil || !term.Terminal || term.Profile != "Work" {
		t.Errorf("terminal CLI = %+v err %v", term, err)
	}
}

// TestBootWithoutPath pins the GUI launch: no explicit path opens no
// workspace of its own; it restores the session's repository or lands on
// the welcome state.
func TestBootWithoutPath(t *testing.T) {
	resetAppState()
	t.Cleanup(resetAppState)
	withConfigFile(t, t.TempDir())

	// No session: welcome, no tab, no error.
	sessDir := t.TempDir()
	oldSession := sessionFile
	sessionFile = func() (string, error) {
		return filepath.Join(sessDir, "session.json"), nil
	}
	t.Cleanup(func() { sessionFile = oldSession })
	if err := app.boot(bootPlan{form: surfaceFull}); err != nil {
		t.Fatalf("boot without a path: %v", err)
	}
	if app.tab() != nil {
		t.Fatalf("boot without a path opened %q", app.tab().root)
	}

	// A saved session restores its repository.
	repo := newTestRepo(t)
	body := `{"version":2,"tabs":[{"path":` + quoteJSON(repo) + `}]}`
	if err := os.WriteFile(filepath.Join(sessDir, "session.json"), []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
	resetAppState()
	if err := app.boot(bootPlan{form: surfaceFull}); err != nil {
		t.Fatalf("boot with session: %v", err)
	}
	if got := app.repoRoot(); got != repo {
		t.Fatalf("restored repo = %q, want %q", got, repo)
	}

	// An explicit path that is not a repository still fails loudly.
	plain := t.TempDir()
	if err := app.boot(bootPlan{form: surfaceFull, path: plain, explicit: true}); err == nil {
		t.Fatal("explicit non-repository path booted without an error")
	}
}

// quoteJSON quotes s for a hand-built session fixture.
func quoteJSON(s string) string {
	b, _ := json.Marshal(s)
	return string(b)
}

// TestNewWindowIsolation pins the fresh secondary workbench: no session
// restore/write, its own window key, and the state guards.
func TestNewWindowIsolation(t *testing.T) {
	resetAppState()
	withConfigFile(t, t.TempDir())
	dir := newTestRepo(t)
	// The repository's TempDir was registered by newTestRepo above.
	// Register the reset afterwards so it runs first (cleanups are LIFO)
	// and closes the backend before the repository directory is removed.
	t.Cleanup(resetAppState)
	sessDir := t.TempDir()
	sessPath := filepath.Join(sessDir, "session.json")
	if err := os.WriteFile(sessPath, []byte(`{"recent":["/should/not/load"],"openFiles":[{"kind":"code","path":"ghost.go"}]}`), 0o644); err != nil {
		t.Fatal(err)
	}
	oldSession := sessionFile
	sessionFile = func() (string, error) { return sessPath, nil }
	t.Cleanup(func() { sessionFile = oldSession })

	if err := app.boot(bootPlan{form: surfaceFull, path: dir, newWindow: true}); err != nil {
		t.Fatalf("boot: %v", err)
	}
	if !app.newWindow {
		t.Fatal("boot did not mark the secondary window")
	}
	if tab := app.tab(); tab == nil || len(tab.openFiles) != 0 {
		t.Fatalf("secondary window restored a session: %+v", tab)
	}
	opts := app.windowOptions()
	if want := "main-" + repoTag(dir); opts.StateKey != want {
		t.Errorf("state key = %q, want %q", opts.StateKey, want)
	}
	before, _ := os.ReadFile(sessPath)
	app.persistTick()
	app.flushSession()
	app.writeSessionIfOpen(app.sessionSnapshotDrafts())
	after, _ := os.ReadFile(sessPath)
	if string(after) != string(before) {
		t.Errorf("secondary window wrote the primary session:\nbefore=%s\nafter=%s", before, after)
	}
	if app.resumeToken() != "" || app.resumePending() != nil {
		t.Error("secondary window touched the shared program-resume store")
	}
}

// TestWorkbenchWindowActions drives the three workbench launchers:
// editor window from a file tab, diagnostics window from the Diagnostics
// head, and a fresh VCS window from the repository popover.
func TestWorkbenchWindowActions(t *testing.T) {
	resetAppState()
	t.Cleanup(resetAppState)
	got := stubWindowPresent(t)
	dir := scratchGitRepo(t, map[string]string{"tabwin.go": "package main\n"})
	if err := app.openTab(dir); err != nil {
		t.Fatalf("open: %v", err)
	}
	app.openCodeTab(app.tab(), "tabwin.go")
	tr := ui.NewTester(app.view, float32(1100), float32(720))
	pump(tr, 8)

	if err := tr.RightClick("tabwin.go"); err != nil {
		t.Fatalf("tab right click: %v", err)
	}
	pump(tr, 4)
	if !menuShows(tr, "Open in new window") {
		t.Fatalf("file tab menu lost Open in new window: %v", tr.Texts())
	}
	if os.MkdirAll("../../bin/serow", 0o755) == nil {
		writeShot(t, "../../bin/serow/workbench-file-tab-window-menu.png", tr)
	}
	if err := chooseMenu(tr, "Open in new window"); err != nil {
		t.Fatalf("editor window verb: %v", err)
	}
	pump(tr, 3)
	if len(*got) != 1 {
		t.Fatalf("editor window launches = %d, want 1", len(*got))
	}
	{ // editor window is the same process, sharing the host
		w := (*got)[0]
		if w.surface != surfaceEditor || !sameRepoPath(w.surfaceDir, filepath.Join(dir, "tabwin.go")) {
			t.Errorf("editor window = surface %v dir %q", w.surface, w.surfaceDir)
		}
		if w.Host != app.Host {
			t.Error("editor window did not share the host")
		}
		if w.tab() == nil || !sameRepoPath(w.tab().root, dir) {
			t.Errorf("editor window repo = %+v, want %q", w.tab(), dir)
		}
	}

	if err := tr.Click("Diagnostics view"); err != nil {
		t.Fatalf("diagnostics rail: %v", err)
	}
	pump(tr, 6)
	if _, ok := tr.Find("Open diagnostics in new window"); !ok {
		t.Fatalf("Diagnostics head lost the new-window button: %v", tr.Texts())
	}
	if os.MkdirAll("../../bin/serow", 0o755) == nil {
		writeShot(t, "../../bin/serow/workbench-diagnostics-window-action.png", tr)
	}
	if err := tr.Click("Open diagnostics in new window"); err != nil {
		t.Fatalf("diagnostics window verb: %v", err)
	}
	pump(tr, 3)
	if len(*got) != 2 {
		t.Fatalf("diagnostics window launches = %d, want 2", len(*got))
	}
	if w := (*got)[1]; w.surface != surfaceDiagnostics || !sameRepoPath(w.repoRoot(), dir) {
		t.Errorf("diagnostics window = surface %v root %q", w.surface, w.repoRoot())
	}

	// The repository menu opens the current repo in a fresh workbench.
	if err := tr.Click("Switch repository"); err != nil {
		t.Fatalf("repo switcher: %v", err)
	}
	pump(tr, 4)
	if _, ok := tr.Find("Open current repository in new window"); !ok {
		t.Fatalf("recents menu lost the new-window row: %v", tr.Texts())
	}
	if err := tr.Click("Open current repository in new window"); err != nil {
		t.Fatalf("vcs window verb: %v", err)
	}
	pump(tr, 3)
	if len(*got) != 3 {
		t.Fatalf("vcs window launches = %d, want 3", len(*got))
	}
	if w := (*got)[2]; w.surface != surfaceFull || !sameRepoPath(w.repoRoot(), dir) || !w.newWindow {
		t.Errorf("vcs window = surface %v root %q secondary %v", w.surface, w.repoRoot(), w.newWindow)
	}
	if n := len(app.hostWindows()); n != 4 {
		t.Errorf("host windows = %d, want primary + 3", n)
	}
}

// TestEditorFormNewWindowMenu pins the standalone editor's own tab menu:
// it can spawn another editor window for the same file.
func TestEditorFormNewWindowMenu(t *testing.T) {
	got := stubWindowPresent(t)
	tr, _, _, path := simpleFixture(t, "hello\n")
	if err := tr.RightClick("note.txt"); err != nil {
		t.Fatalf("tab right click: %v", err)
	}
	pump(tr, 4)
	if !menuShows(tr, "Open in new window") {
		t.Fatalf("editor tab menu lost Open in new window: %v", tr.Texts())
	}
	if err := chooseMenu(tr, "Open in new window"); err != nil {
		t.Fatalf("editor window verb: %v", err)
	}
	pump(tr, 3)
	if len(*got) != 1 {
		t.Fatalf("launches = %d, want 1", len(*got))
	}
	if w := (*got)[0]; w.surface != surfaceEditor || w.surfaceDir != path {
		t.Errorf("editor window = surface %v dir %q, want %q", w.surface, w.surfaceDir, path)
	}
}
