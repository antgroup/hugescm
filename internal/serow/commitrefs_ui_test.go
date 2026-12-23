package serow

// commitrefs_ui_test.go covers V3's commit-row actions: copy verbs,
// detached checkout with the dirty gate, creating branches/tags at a
// commit, and the optional checkout on branch creation.

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"github.com/antgroup/hugescm/internal/serow/git"
	"github.com/egoist/mygo/ui"
)

// commitActionsRepo builds a clean two-commit repository whose base
// commit carries a body line.
func commitActionsRepo(t *testing.T) (dir, base, tip string) {
	t.Helper()
	dir = t.TempDir()
	gitRun(t, dir, "init", "-q", "--initial-branch=main")
	gitRun(t, dir, "config", "user.name", "Tester")
	gitRun(t, dir, "config", "user.email", "tester@example.com")
	gitRun(t, dir, "config", "commit.gpgsign", "false")
	if err := writeWorktreeFile(dir+"/f.txt", "base\n"); err != nil {
		t.Fatal(err)
	}
	gitRun(t, dir, "add", ".")
	gitRun(t, dir, "commit", "-q", "-m", "base commit", "-m", "body of base")
	base = gitRun(t, dir, "rev-parse", "HEAD")
	if err := writeWorktreeFile(dir+"/f.txt", "tip\n"); err != nil {
		t.Fatal(err)
	}
	gitRun(t, dir, "add", ".")
	gitRun(t, dir, "commit", "-q", "-m", "tip commit")
	tip = gitRun(t, dir, "rev-parse", "HEAD")
	return dir, base, tip
}

// openCommitActions opens the fixture in History view.
func openCommitActions(t *testing.T, dir string) (*ui.Tester, *workspaceTab) {
	t.Helper()
	resetAppState()
	t.Cleanup(resetAppState)
	if err := app.openTab(dir); err != nil {
		t.Fatalf("open: %v", err)
	}
	tr := ui.NewTester(app.view, float32(1100), float32(720))
	tr.SetDark(true)
	pump(tr, 10)
	wt := app.tab()
	wt.viewSel = viewHistory
	app.invalidate()
	pump(tr, 6)
	waitFrameText(t, tr, "base commit")
	return tr, wt
}

// openCommitMenu right-clicks the base commit row.
func openCommitMenu(t *testing.T, tr *ui.Tester) {
	t.Helper()
	deadline := time.Now().Add(slowWait(8 * time.Second))
	var lastErr error
	for time.Now().Before(deadline) {
		if menuShows(tr, "Copy commit hash") {
			return
		}
		lastErr = tr.RightClick("base commit")
		pump(tr, 1)
	}
	if lastErr != nil {
		t.Fatalf("commit row right-click: %v; %v", lastErr, tr.Texts())
	}
	t.Fatalf("the commit menu never showed: %v", tr.Texts())
}

// waitBranchName polls the tab's branch readout.
func waitBranchName(t *testing.T, tr *ui.Tester, wt *workspaceTab, want func(string) bool, what string) string {
	t.Helper()
	deadline := time.Now().Add(slowWait(8 * time.Second))
	for time.Now().Before(deadline) {
		if got := wt.branchName(); want(got) {
			pump(tr, 2)
			return got
		}
		pump(tr, 1)
		time.Sleep(20 * time.Millisecond)
	}
	t.Fatalf("%s: branch = %q", what, wt.branchName())
	return ""
}

// waitBranchListed polls the picker's branch listing.
func waitBranchListed(t *testing.T, tr *ui.Tester, wt *workspaceTab, name string) {
	t.Helper()
	deadline := time.Now().Add(slowWait(8 * time.Second))
	for time.Now().Before(deadline) {
		if slices.Contains(wt.branchesNow(), name) {
			pump(tr, 2)
			return
		}
		wt.loadBranches()
		pump(tr, 1)
		time.Sleep(20 * time.Millisecond)
	}
	t.Fatalf("branch %q never listed: %v", name, wt.branchesNow())
}

// TestCommitRowMenuCopy pins the menu verbs and both copy actions.
func TestCommitRowMenuCopy(t *testing.T) {
	dir, base, _ := commitActionsRepo(t)
	tr, _ := openCommitActions(t, dir)

	openCommitMenu(t, tr)
	for _, item := range []string{
		"Checkout commit", "Create branch here…", "Create tag here…",
		"Copy commit hash", "Copy commit message",
	} {
		if !menuShows(tr, item) {
			t.Errorf("commit menu lost %q: %v", item, tr.Texts())
		}
	}
	if err := chooseMenu(tr, "Copy commit hash"); err != nil {
		t.Fatalf("copy hash: %v", err)
	}
	tr.Frame()
	if got := tr.Clipboard(); got != base {
		t.Errorf("copied hash = %q, want %q", got, base)
	}
	openCommitMenu(t, tr)
	if err := chooseMenu(tr, "Copy commit message"); err != nil {
		t.Fatalf("copy message: %v", err)
	}
	tr.Frame()
	if got := tr.Clipboard(); got != "base commit\n\nbody of base" {
		t.Errorf("copied message = %q", got)
	}
}

// TestCommitCheckoutDetached checks the clean detached checkout, the
// status card's short hash and switching back to the main branch.
func TestCommitCheckoutDetached(t *testing.T) {
	dir, base, tip := commitActionsRepo(t)
	tr, wt := openCommitActions(t, dir)

	openCommitMenu(t, tr)
	if err := chooseMenu(tr, "Checkout commit"); err != nil {
		t.Fatalf("checkout commit: %v", err)
	}
	short := base[:7]
	got := waitBranchName(t, tr, wt, func(s string) bool { return s == "detached "+short }, "detached checkout")
	if got != "detached "+short {
		t.Fatalf("branch = %q, want detached %s", got, short)
	}
	waitFrameText(t, tr, "Current branch detached "+short+"; switch branch")
	if body, err := os.ReadFile(filepath.Join(dir, "f.txt")); err != nil || string(body) != "base\n" {
		t.Fatalf("detached worktree = %q (%v), want base", body, err)
	}
	writePNG(t, "vcs-commit-detached", tr)

	// Switch back to main through the status bar's branch picker.
	if err := tr.Click("Current branch detached " + short + "; switch branch"); err != nil {
		t.Fatalf("branch chip: %v", err)
	}
	pump(tr, 4)
	waitBranchListed(t, tr, wt, "main")
	if err := tr.Click("main"); err != nil {
		t.Fatalf("pick main: %v", err)
	}
	waitBranchName(t, tr, wt, func(s string) bool { return s == "main" }, "switch back to main")
	if rows, err := wt.backend.Commits(context.Background(), git.CommitQuery{Limit: 1}); err != nil || len(rows) != 1 || rows[0].Hash != tip {
		t.Fatalf("tip after returning = %+v (%v), want %s", rows, err, tip)
	}
}

// TestCommitCheckoutDirtyGate pins the stash confirm: Cancel leaves the
// tree alone; Stash and switch stashes and detaches.
func TestCommitCheckoutDirtyGate(t *testing.T) {
	dir, base, _ := commitActionsRepo(t)
	tr, wt := openCommitActions(t, dir)
	if err := writeWorktreeFile(dir+"/f.txt", "dirty\n"); err != nil {
		t.Fatal(err)
	}
	waitStatus(t, tr, wt, func() bool { return hasPath(wt.unstagedSnapshot(), "f.txt") })

	openCommitMenu(t, tr)
	if err := chooseMenu(tr, "Checkout commit"); err != nil {
		t.Fatalf("checkout commit: %v", err)
	}
	pump(tr, 3)
	short := base[:7]
	waitFrameText(t, tr, "Stash them and switch to "+short+"?")
	if err := tr.Click("Cancel"); err != nil {
		t.Fatalf("cancel click: %v", err)
	}
	pump(tr, 3)
	if got := wt.branchName(); got != "main" {
		t.Fatalf("cancel switched the branch to %q", got)
	}
	if body, err := os.ReadFile(filepath.Join(dir, "f.txt")); err != nil || string(body) != "dirty\n" {
		t.Fatalf("cancel touched the worktree: %q (%v)", body, err)
	}

	openCommitMenu(t, tr)
	if err := chooseMenu(tr, "Checkout commit"); err != nil {
		t.Fatalf("checkout commit 2: %v", err)
	}
	pump(tr, 3)
	if err := tr.Click("Stash and switch"); err != nil {
		t.Fatalf("stash and switch: %v", err)
	}
	waitBranchName(t, tr, wt, func(s string) bool { return s == "detached "+short }, "dirty detached checkout")
	if body, err := os.ReadFile(filepath.Join(dir, "f.txt")); err != nil || string(body) != "base\n" {
		t.Fatalf("after stash+checkout = %q (%v), want base", body, err)
	}
	deadline := time.Now().Add(slowWait(6 * time.Second))
	for time.Now().Before(deadline) && len(wt.stashesSnapshot()) == 0 {
		pump(tr, 2)
	}
	if len(wt.stashesSnapshot()) == 0 {
		t.Errorf("the stash never listed after the dirty switch")
	}
}

// TestCommitCreateBranchAndTag drives the branch/tag dialogs: inline
// empty-name validation, creation at a non-HEAD commit without moving
// the tree, the optional switch, and tag creation.
func TestCommitCreateBranchAndTag(t *testing.T) {
	dir, base, _ := commitActionsRepo(t)
	tr, wt := openCommitActions(t, dir)
	short := base[:7]

	openCommitMenu(t, tr)
	if err := chooseMenu(tr, "Create branch here…"); err != nil {
		t.Fatalf("create branch item: %v", err)
	}
	pump(tr, 3)
	waitFrameText(t, tr, "Create a branch at "+short+".")
	// Empty name stays in the dialog with an inline error.
	tr.Key(0, ui.KeyEnter)
	pump(tr, 3)
	if !tr.HasText("Enter a name.") || !app.refCreate.open.Peek() {
		t.Fatalf("empty name was not refused inline: open=%v texts=%v", app.refCreate.open.Peek(), tr.Texts())
	}
	tr.Type("topic")
	pump(tr, 2)
	tr.Key(0, ui.KeyEnter)
	deadline := time.Now().Add(slowWait(6 * time.Second))
	for time.Now().Before(deadline) && app.refCreate.open.Peek() {
		pump(tr, 2)
	}
	if app.refCreate.open.Peek() {
		t.Fatalf("the branch dialog never closed")
	}
	waitBranchListed(t, tr, wt, "topic")
	if got := wt.branchName(); got != "main" {
		t.Errorf("creating a branch moved HEAD to %q", got)
	}
	if body, err := os.ReadFile(filepath.Join(dir, "f.txt")); err != nil || string(body) != "tip\n" {
		t.Errorf("creating a branch moved the worktree: %q (%v)", body, err)
	}
	if got := gitRun(t, dir, "rev-parse", "topic"); got != base {
		t.Errorf("topic points at %s, want %s", got, base)
	}

	// The optional immediate switch: check the box, create topic2, and
	// land on it at the base commit.
	openCommitMenu(t, tr)
	if err := chooseMenu(tr, "Create branch here…"); err != nil {
		t.Fatalf("create branch item 2: %v", err)
	}
	pump(tr, 3)
	tr.Type("topic2")
	pump(tr, 2)
	if err := tr.Click("Switch to the new branch"); err != nil {
		t.Fatalf("switch checkbox: %v", err)
	}
	pump(tr, 2)
	if !app.refCreate.switchNew.Peek() {
		t.Fatal("the switch checkbox did not latch")
	}
	writePNG(t, "vcs-commit-refs", tr)
	if err := tr.Click("Create branch"); err != nil {
		t.Fatalf("create branch button: %v", err)
	}
	waitBranchName(t, tr, wt, func(s string) bool { return s == "topic2" }, "switch to new branch")
	if body, err := os.ReadFile(filepath.Join(dir, "f.txt")); err != nil || string(body) != "base\n" {
		t.Errorf("switched branch worktree = %q (%v), want base", body, err)
	}
	if got := gitRun(t, dir, "rev-parse", "topic2"); got != base {
		t.Errorf("topic2 points at %s, want %s", got, base)
	}

	// Tag at the base commit.
	openCommitMenu(t, tr)
	if err := chooseMenu(tr, "Create tag here…"); err != nil {
		t.Fatalf("create tag item: %v", err)
	}
	pump(tr, 3)
	waitFrameText(t, tr, "Create a tag at "+short+".")
	tr.Type("v1")
	pump(tr, 2)
	tr.Key(0, ui.KeyEnter)
	waitRefs(t, wt, tr, func(_ []git.RemoteBranch, tags []git.TagInfo) bool {
		return slices.ContainsFunc(tags, func(tag git.TagInfo) bool { return tag.Name == "v1" })
	})
	if got := gitRun(t, dir, "rev-parse", "v1"); got != base {
		t.Errorf("v1 points at %s, want %s", got, base)
	}
}

// TestCommitMenuInGraph proves the Graph rows carry the same commit
// actions as History.
func TestCommitMenuInGraph(t *testing.T) {
	dir, base, _ := commitActionsRepo(t)
	tr, wt := openCommitActions(t, dir)
	wt.viewSel = viewGraph
	app.invalidate()
	pump(tr, 6)
	waitFrameText(t, tr, "base commit")
	openCommitMenu(t, tr)
	if !menuShows(tr, "Checkout commit") || !menuShows(tr, "Create branch here…") {
		t.Fatalf("Graph commit menu lost its ref actions: %v", tr.Texts())
	}
	if err := chooseMenu(tr, "Copy commit hash"); err != nil {
		t.Fatalf("graph copy hash: %v", err)
	}
	tr.Frame()
	if got := tr.Clipboard(); got != base {
		t.Errorf("graph copied hash = %q, want %q", got, base)
	}
}

// TestCreateBranchDirtySwitchGate pins the create-and-switch dirty gate:
// Cancel creates nothing; Stash and switch stashes, creates and switches.
func TestCreateBranchDirtySwitchGate(t *testing.T) {
	dir, base, _ := commitActionsRepo(t)
	tr, wt := openCommitActions(t, dir)
	if err := writeWorktreeFile(dir+"/f.txt", "dirty\n"); err != nil {
		t.Fatal(err)
	}
	waitStatus(t, tr, wt, func() bool { return hasPath(wt.unstagedSnapshot(), "f.txt") })
	start := func() {
		t.Helper()
		openCommitMenu(t, tr)
		if err := chooseMenu(tr, "Create branch here…"); err != nil {
			t.Fatalf("create branch item: %v", err)
		}
		pump(tr, 3)
		tr.Type("dirtybr")
		pump(tr, 2)
		if err := tr.Click("Switch to the new branch"); err != nil {
			t.Fatalf("switch checkbox: %v", err)
		}
		pump(tr, 2)
		if err := tr.Click("Create branch"); err != nil {
			t.Fatalf("create branch button: %v", err)
		}
		pump(tr, 3)
	}
	start()
	waitFrameText(t, tr, "Stash them and switch to dirtybr?")
	if err := tr.Click("Cancel"); err != nil {
		t.Fatalf("cancel click: %v", err)
	}
	pump(tr, 3)
	if got := wt.branchName(); got != "main" {
		t.Fatalf("cancel switched to %q", got)
	}
	rows, _ := wt.backend.BranchList(context.Background())
	if slices.Contains(rows, "dirtybr") {
		t.Fatalf("cancel still created the branch")
	}
	if body, err := os.ReadFile(filepath.Join(dir, "f.txt")); err != nil || string(body) != "dirty\n" {
		t.Fatalf("cancel touched the worktree: %q (%v)", body, err)
	}

	start()
	if err := tr.Click("Stash and switch"); err != nil {
		t.Fatalf("stash and switch: %v", err)
	}
	waitBranchName(t, tr, wt, func(s string) bool { return s == "dirtybr" }, "create dirty branch and switch")
	if body, err := os.ReadFile(filepath.Join(dir, "f.txt")); err != nil || string(body) != "base\n" {
		t.Fatalf("new branch worktree = %q (%v), want base", body, err)
	}
	if got := gitRun(t, dir, "rev-parse", "dirtybr"); got != base {
		t.Errorf("dirtybr points at %s, want %s", got, base)
	}
}
