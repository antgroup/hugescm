package serow

// repolifecycle_ui_test.go covers V5: the welcome and repo-menu
// lifecycle entries, Initialize repository for git and zeta, Clone
// repository over a local bare remote, inline error paths, capability
// hiding and the enclosing-root model for subdirectory opens.

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
)

// waitTabRoot pumps until the active tab sits at root.
func waitTabRoot(t *testing.T, tr *ui.Tester, root string) *workspaceTab {
	t.Helper()
	deadline := time.Now().Add(slowWait(10 * time.Second))
	for time.Now().Before(deadline) {
		pump(tr, 1)
		if wt := app.tab(); wt != nil && sameRepoPath(wt.root, root) {
			pump(tr, 3)
			return wt
		}
		time.Sleep(20 * time.Millisecond)
	}
	wt := app.tab()
	got := "<nil>"
	if wt != nil {
		got = wt.root
	}
	t.Fatalf("tab root = %s, want %s (err=%q, dialog=%v)", got, root, app.errMsg(), app.repoDialog.open.Peek())
	return nil
}

// TestRepoLifecycleWelcomeEntries pins the welcome CTAs and the repo
// menu entries, plus the capability-hiding seam.
func TestRepoLifecycleWelcomeEntries(t *testing.T) {
	dir := scratchGitRepo(t, map[string]string{"a.txt": "a\n"})
	resetAppState()
	t.Cleanup(resetAppState)
	tr := ui.NewTester(app.view, float32(1100), float32(720))
	tr.SetDark(true)
	pump(tr, 6)
	for _, label := range []string{"Open repository", "Initialize repository…", "Clone repository…"} {
		if !tr.HasText(label) {
			t.Errorf("welcome lost %q: %v", label, tr.Texts())
		}
	}
	writePNG(t, "vcs-repo-welcome", tr)
	// The repo menu carries the same entries.
	if err := app.openTab(dir); err != nil {
		t.Fatalf("open: %v", err)
	}
	pump(tr, 8)
	if err := tr.Click("Switch repository"); err != nil {
		t.Fatalf("repo chip: %v", err)
	}
	pump(tr, 6)
	for _, label := range []string{"Choose directory…", "Initialize repository…", "Clone repository…"} {
		if !tr.HasText(label) {
			t.Errorf("repo menu lost %q: %v", label, tr.Texts())
		}
	}

	// Without any capable kind the entries disappear from both places.
	oldInit, oldClone := initKindsFn, cloneKindsFn
	t.Cleanup(func() { initKindsFn, cloneKindsFn = oldInit, oldClone })
	initKindsFn = func() []string { return nil }
	cloneKindsFn = func() []string { return nil }
	resetAppState()
	tr = ui.NewTester(app.view, float32(1100), float32(720))
	pump(tr, 6)
	for _, label := range []string{"Initialize repository…", "Clone repository…"} {
		if tr.HasText(label) {
			t.Errorf("welcome offered %q with no capable kind", label)
		}
	}
	if err := app.openTab(dir); err != nil {
		t.Fatalf("open 2: %v", err)
	}
	pump(tr, 8)
	if err := tr.Click("Switch repository"); err != nil {
		t.Fatalf("repo chip 2: %v", err)
	}
	pump(tr, 6)
	for _, label := range []string{"Initialize repository…", "Clone repository…"} {
		if tr.HasText(label) {
			t.Errorf("repo menu offered %q with no capable kind", label)
		}
	}
}

// TestInitRepositoryDialog drives Initialize repository for both kinds:
// inline empty validation, git default, zeta toggle, and the unborn
// repository opening in the workbench.
func TestInitRepositoryDialog(t *testing.T) {
	resetAppState()
	t.Cleanup(resetAppState)
	tr := ui.NewTester(app.view, float32(1100), float32(720))
	tr.SetDark(true)
	pump(tr, 6)

	// Git (the default kind).
	if err := tr.Click("Initialize repository…"); err != nil {
		t.Fatalf("welcome init: %v", err)
	}
	waitFrameText(t, tr, "Create a new repository in a folder.")
	for _, kind := range []string{"Repository type Git", "Repository type zeta"} {
		if _, ok := tr.Find(kind); !ok {
			t.Fatalf("kind toggle lost %q: %v", kind, tr.Texts())
		}
	}
	if app.repoDialog.kind.Peek() != 0 || len(app.repoDialog.kinds) != 2 {
		t.Fatalf("init kinds = %v selected %d", app.repoDialog.kinds, app.repoDialog.kind.Peek())
	}
	if err := tr.Click("Initialize"); err != nil {
		t.Fatalf("empty submit: %v", err)
	}
	pump(tr, 3)
	if !tr.HasText("A repository folder is required.") || !app.repoDialog.open.Peek() {
		t.Fatalf("empty folder not refused inline: %v", tr.Texts())
	}
	gitDir := filepath.Join(t.TempDir(), "newgit")
	clickText(t, tr, "Repository folder…")
	tr.Type(gitDir)
	pump(tr, 2)
	if err := tr.Click("Initialize"); err != nil {
		t.Fatalf("initialize git: %v", err)
	}
	wt := waitTabRoot(t, tr, gitDir)
	if wt.backend.Kind() != "git" {
		t.Errorf("backend kind = %q, want git", wt.backend.Kind())
	}
	if got := wt.branchName(); got != "unborn HEAD" {
		t.Errorf("branch = %q, want unborn HEAD", got)
	}

	// Zeta via the kind toggle.
	app.closeTab(app.activeIndex())
	pump(tr, 6)
	if err := tr.Click("Initialize repository…"); err != nil {
		t.Fatalf("welcome init 2: %v", err)
	}
	waitFrameText(t, tr, "Create a new repository in a folder.")
	if err := tr.Click("Repository type zeta"); err != nil {
		t.Fatalf("zeta toggle: %v", err)
	}
	pump(tr, 3)
	if app.repoDialog.kind.Peek() != 1 {
		t.Fatalf("zeta kind not selected: %d", app.repoDialog.kind.Peek())
	}
	zetaDir := filepath.Join(t.TempDir(), "newzeta")
	tr.Type(zetaDir)
	pump(tr, 2)
	writePNG(t, "vcs-repo-init", tr)
	if err := tr.Click("Initialize"); err != nil {
		t.Fatalf("initialize zeta: %v", err)
	}
	wt = waitTabRoot(t, tr, zetaDir)
	if wt.backend.Kind() != "zeta" {
		t.Errorf("backend kind = %q, want zeta", wt.backend.Kind())
	}
	if got := wt.branchName(); got != "unborn HEAD" {
		t.Errorf("zeta branch = %q, want unborn HEAD", got)
	}
	if _, err := os.Stat(filepath.Join(zetaDir, ".zeta")); err != nil {
		t.Errorf("zeta marker missing: %v", err)
	}
}

// TestCloneRepositoryDialog clones a local bare remote through the
// dialog, keeps input errors inline and hides the kind selector (only
// git can clone).
func TestCloneRepositoryDialog(t *testing.T) {
	src := syncGitRepo(t)
	origin := gitRun(t, src, "remote", "get-url", "origin")
	resetAppState()
	t.Cleanup(resetAppState)
	tr := ui.NewTester(app.view, float32(1100), float32(720))
	tr.SetDark(true)
	pump(tr, 6)

	if err := tr.Click("Clone repository…"); err != nil {
		t.Fatalf("welcome clone: %v", err)
	}
	waitFrameText(t, tr, "Clone a repository from a URL into a folder.")
	if !tr.HasText("Repository type") {
		t.Fatalf("clone lost the kind selector: %v", tr.Texts())
	}
	if len(app.repoDialog.kinds) != 2 || app.repoDialog.kinds[0] != "git" || app.repoDialog.kinds[1] != "zeta" {
		t.Fatalf("clone kinds = %v", app.repoDialog.kinds)
	}
	if err := tr.Click("Clone"); err != nil {
		t.Fatalf("empty clone submit: %v", err)
	}
	pump(tr, 3)
	if !tr.HasText("A repository URL is required.") {
		t.Fatalf("empty URL not refused inline: %v", tr.Texts())
	}

	// URL errors stay inline after the backend refusal.
	badDest := filepath.Join(t.TempDir(), "badclone")
	tr.Type(filepath.Join(t.TempDir(), "missing-origin.git"))
	pump(tr, 2)
	clickText(t, tr, "Destination folder…")
	tr.Type(badDest)
	pump(tr, 2)
	if err := tr.Click("Clone"); err != nil {
		t.Fatalf("bad clone: %v", err)
	}
	deadline := time.Now().Add(slowWait(10 * time.Second))
	for time.Now().Before(deadline) && app.repoDialog.busy {
		pump(tr, 2)
	}
	if !app.repoDialog.open.Peek() || app.repoDialog.err == "" || !strings.Contains(app.repoDialog.err, "git clone") {
		t.Fatalf("bad clone error = %q open=%v", app.repoDialog.err, app.repoDialog.open.Peek())
	}
	if tr.HasText("A repository URL is required.") {
		t.Fatalf("stale inline error: %v", tr.Texts())
	}
	if err := tr.Click("Cancel"); err != nil {
		t.Fatalf("cancel dialog: %v", err)
	}
	pump(tr, 4)
	if app.repoDialog.open.Peek() {
		t.Fatal("cancel left the dialog open")
	}

	// The real clone opens the repository.
	if err := tr.Click("Clone repository…"); err != nil {
		t.Fatalf("welcome clone 2: %v", err)
	}
	waitFrameText(t, tr, "Clone a repository from a URL into a folder.")
	dest := filepath.Join(t.TempDir(), "cloned")
	tr.Type(origin)
	pump(tr, 2)
	clickText(t, tr, "Destination folder…")
	tr.Type(dest)
	pump(tr, 2)
	writePNG(t, "vcs-repo-clone", tr)
	if err := tr.Click("Clone"); err != nil {
		t.Fatalf("clone submit: %v", err)
	}
	wt := waitTabRoot(t, tr, dest)
	if got := wt.branchName(); got != "main" {
		t.Errorf("cloned branch = %q, want main", got)
	}
	if app.repoDialog.open.Peek() {
		t.Error("dialog stayed open after a successful clone")
	}
}

// TestOpenSubdirectoryKeepsEnclosingRoot pins the existing model: a
// subdirectory path opens the repository around it and recents store
// the root, not the subdirectory.
func TestOpenSubdirectoryKeepsEnclosingRoot(t *testing.T) {
	dir := scratchGitRepo(t, map[string]string{"a.txt": "a\n"})
	sub := filepath.Join(dir, "nested", "deep")
	if err := os.MkdirAll(sub, 0o755); err != nil {
		t.Fatal(err)
	}
	resetAppState()
	t.Cleanup(resetAppState)
	if err := app.openTab(sub); err != nil {
		t.Fatalf("open subdir: %v", err)
	}
	wt := app.tab()
	if wt == nil || !sameRepoPath(wt.root, dir) {
		t.Fatalf("tab root = %+v, want %s", wt, dir)
	}
	found := false
	for _, root := range app.recentsSnapshot() {
		if sameRepoPath(root, dir) {
			found = true
		}
		if sameRepoPath(root, sub) {
			t.Errorf("recents stored the subdirectory %q", root)
		}
	}
	if !found {
		t.Errorf("recents never stored the repository root: %v", app.recentsSnapshot())
	}
}
