package serow

// vcs_mergeops_ui_test.go covers A5's UI verbs: merge / rebase from the
// branch picker, cherry-pick / revert from commit rows, dirty-tree stash
// confirmation, detached-HEAD refusal and conflict landing on the banner.

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
)

// mergeOpsRepo builds main with main.txt and a diverged feature branch
// with feature.txt; conflict makes both edit a.txt's same line.
func mergeOpsRepo(t *testing.T, conflict bool) string {
	t.Helper()
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git not installed")
	}
	dir := t.TempDir()
	gitRun(t, dir, "init", "-q", "--initial-branch=main")
	gitRun(t, dir, "config", "user.name", "Tester")
	gitRun(t, dir, "config", "user.email", "tester@example.com")
	gitRun(t, dir, "config", "commit.gpgsign", "false")
	if err := writeWorktreeFile(dir+"/a.txt", "base\n"); err != nil {
		t.Fatal(err)
	}
	gitRun(t, dir, "add", ".")
	gitRun(t, dir, "commit", "-q", "-m", "base")
	gitRun(t, dir, "checkout", "-qb", "feature")
	if conflict {
		if err := writeWorktreeFile(dir+"/a.txt", "feature\n"); err != nil {
			t.Fatal(err)
		}
	} else if err := writeWorktreeFile(dir+"/feature.txt", "feature\n"); err != nil {
		t.Fatal(err)
	}
	gitRun(t, dir, "add", ".")
	gitRun(t, dir, "commit", "-q", "-m", "feature commit")
	gitRun(t, dir, "checkout", "-q", "main")
	if conflict {
		if err := writeWorktreeFile(dir+"/a.txt", "main\n"); err != nil {
			t.Fatal(err)
		}
	} else if err := writeWorktreeFile(dir+"/main.txt", "main\n"); err != nil {
		t.Fatal(err)
	}
	gitRun(t, dir, "add", ".")
	gitRun(t, dir, "commit", "-q", "-m", "main commit")
	return dir
}

func openMergeOps(t *testing.T, dir string) (*ui.Tester, *workspaceTab) {
	t.Helper()
	resetAppState()
	t.Cleanup(resetAppState)
	if err := app.openTab(dir); err != nil {
		t.Fatalf("open: %v", err)
	}
	tr := ui.NewTester(app.view, float32(1100), float32(720))
	tr.SetDark(true)
	pump(tr, 12)
	return tr, app.tab()
}

// openBranchMenu opens the branch picker and right-clicks a branch row.
func openBranchMenu(t *testing.T, tr *ui.Tester, branch string) {
	t.Helper()
	if err := tr.Click("Current branch main; switch branch"); err != nil {
		t.Fatalf("branch chip: %v", err)
	}
	deadline := time.Now().Add(slowWait(6 * time.Second))
	for time.Now().Before(deadline) {
		_, open := tr.Find("Branch picker")
		if open && tr.HasExactText(branch) {
			break
		}
		pump(tr, 1)
		time.Sleep(20 * time.Millisecond)
	}
	pump(tr, 2)
	deadline = time.Now().Add(slowWait(6 * time.Second))
	var lastErr error
	for time.Now().Before(deadline) {
		if menuShows(tr, "Merge into Current Branch") {
			return
		}
		lastErr = tr.RightClick(branch)
		pump(tr, 1)
	}
	if lastErr != nil {
		t.Fatalf("branch %q right-click: %v", branch, lastErr)
	}
	t.Fatalf("branch %q menu never showed: %v", branch, tr.Texts())
}

func waitMergeFile(t *testing.T, tr *ui.Tester, path, want string) {
	t.Helper()
	deadline := time.Now().Add(slowWait(8 * time.Second))
	for time.Now().Before(deadline) {
		if body, err := os.ReadFile(path); err == nil && string(body) == want {
			pump(tr, 2)
			return
		}
		pump(tr, 1)
		time.Sleep(20 * time.Millisecond)
	}
	body, _ := os.ReadFile(path)
	t.Fatalf("%s = %q, want %q", path, body, want)
}

func TestBranchPickerMergeAndRebase(t *testing.T) {
	for _, op := range []string{"merge", "rebase"} {
		t.Run(op, func(t *testing.T) {
			dir := mergeOpsRepo(t, false)
			tr, _ := openMergeOps(t, dir)
			openBranchMenu(t, tr, "feature")
			for _, label := range []string{"Merge into Current Branch", "Rebase Current Branch onto This"} {
				if !menuShows(tr, label) {
					t.Fatalf("branch menu lost %q: %v", label, tr.Texts())
				}
			}
			if op == "merge" {
				writePNG(t, "vcs-branch-merge-menu", tr)
			}
			label := "Merge into Current Branch"
			if op == "rebase" {
				label = "Rebase Current Branch onto This"
			}
			if err := chooseMenu(tr, label); err != nil {
				t.Fatalf("choose %q: %v", label, err)
			}
			waitMergeFile(t, tr, filepath.Join(dir, "feature.txt"), "feature\n")
			done := "Merge completed"
			if op == "rebase" {
				done = "Rebase completed"
			}
			waitFrameText(t, tr, done)
			if op == "rebase" {
				// The replayed commit sits on main with one parent.
				out := gitRun(t, dir, "rev-list", "--parents", "-n1", "HEAD")
				if len(strings.Fields(out)) != 2 {
					t.Errorf("rebase head parents = %q, want one parent", out)
				}
			} else {
				out := gitRun(t, dir, "rev-list", "--parents", "-n1", "HEAD")
				if len(strings.Fields(out)) != 3 {
					t.Errorf("merge head parents = %q, want two parents", out)
				}
			}
		})
	}
}

func TestMergeOpsConflictLandsOnBanner(t *testing.T) {
	dir := mergeOpsRepo(t, true)
	tr, wt := openMergeOps(t, dir)
	openBranchMenu(t, tr, "feature")
	if err := chooseMenu(tr, "Merge into Current Branch"); err != nil {
		t.Fatalf("merge item: %v", err)
	}
	waitFrameText(t, tr, "MERGE IN PROGRESS")
	deadline := time.Now().Add(slowWait(8 * time.Second))
	for time.Now().Before(deadline) && wt.mergeSnapshot().Unresolved() == 0 {
		pump(tr, 1)
		time.Sleep(20 * time.Millisecond)
	}
	if st := wt.mergeSnapshot(); st.Kind != "merge" || len(st.Files) != 1 {
		t.Fatalf("merge state = %+v", st)
	}
	// A second start is refused while the merge is active.
	app.startMergeOp(wt, "merge", "feature", "feature")
	pump(tr, 2)
	waitFrameText(t, tr, "Finish the current operation first")
	// Abort through the banner confirm.
	if err := tr.Click("Abort Merge"); err != nil {
		t.Fatalf("abort button: %v", err)
	}
	pump(tr, 3)
	if err := tr.Click("Yes, abort"); err != nil {
		t.Fatalf("confirm abort: %v", err)
	}
	deadline = time.Now().Add(slowWait(8 * time.Second))
	for time.Now().Before(deadline) && wt.mergeSnapshot().Active() {
		pump(tr, 1)
		time.Sleep(20 * time.Millisecond)
	}
	if st := wt.mergeSnapshot(); st.Active() {
		t.Fatalf("merge still active after abort: %+v", st)
	}
}

func TestBranchMergeDirtyStashGate(t *testing.T) {
	dir := mergeOpsRepo(t, false)
	tr, wt := openMergeOps(t, dir)
	if err := writeWorktreeFile(filepath.Join(dir, "dirty.txt"), "dirty\n"); err != nil {
		t.Fatal(err)
	}
	waitStatus(t, tr, wt, func() bool { return hasPath(wt.unstagedSnapshot(), "dirty.txt") })
	openBranchMenu(t, tr, "feature")
	if err := chooseMenu(tr, "Merge into Current Branch"); err != nil {
		t.Fatalf("merge item: %v", err)
	}
	waitFrameText(t, tr, "Stash them and merge feature?")
	if err := tr.Click("Cancel"); err != nil {
		t.Fatalf("cancel: %v", err)
	}
	pump(tr, 3)
	if body, err := os.ReadFile(filepath.Join(dir, "dirty.txt")); err != nil || string(body) != "dirty\n" {
		t.Fatalf("cancel touched the worktree: %q (%v)", body, err)
	}
	openBranchMenu(t, tr, "feature")
	if err := chooseMenu(tr, "Merge into Current Branch"); err != nil {
		t.Fatalf("merge item 2: %v", err)
	}
	waitFrameText(t, tr, "Stash them and merge feature?")
	if err := tr.Click("Stash and merge"); err != nil {
		t.Fatalf("stash and merge: %v", err)
	}
	waitMergeFile(t, tr, filepath.Join(dir, "feature.txt"), "feature\n")
	waitFrameText(t, tr, "Merge completed")
	if _, err := os.Stat(filepath.Join(dir, "dirty.txt")); !os.IsNotExist(err) {
		t.Errorf("dirty file stayed after stash gate: %v", err)
	}
}

func TestCommitMenuCherryPickRevert(t *testing.T) {
	dir := t.TempDir()
	gitRun(t, dir, "init", "-q", "--initial-branch=main")
	gitRun(t, dir, "config", "user.name", "Tester")
	gitRun(t, dir, "config", "user.email", "tester@example.com")
	gitRun(t, dir, "config", "commit.gpgsign", "false")
	if err := writeWorktreeFile(filepath.Join(dir, "a.txt"), "v1\n"); err != nil {
		t.Fatal(err)
	}
	gitRun(t, dir, "add", ".")
	gitRun(t, dir, "commit", "-q", "-m", "first")
	if err := writeWorktreeFile(filepath.Join(dir, "a.txt"), "v2\n"); err != nil {
		t.Fatal(err)
	}
	gitRun(t, dir, "add", ".")
	gitRun(t, dir, "commit", "-q", "-m", "second")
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
	waitFrameText(t, tr, "second")
	if err := tr.RightClick("second"); err != nil {
		t.Fatalf("commit row right-click: %v", err)
	}
	pump(tr, 2)
	for _, label := range []string{"Cherry-pick commit", "Revert commit"} {
		if !menuShows(tr, label) {
			t.Fatalf("commit menu lost %q: %v", label, tr.Texts())
		}
	}
	if err := chooseMenu(tr, "Revert commit"); err != nil {
		t.Fatalf("revert item: %v", err)
	}
	waitMergeFile(t, tr, filepath.Join(dir, "a.txt"), "v1\n")
	waitFrameText(t, tr, "Revert completed")
	// The reverted commit stays in history; cherry-pick re-applies it.
	if err := tr.RightClick("second"); err != nil {
		t.Fatalf("commit row right-click 2: %v", err)
	}
	pump(tr, 2)
	if err := chooseMenu(tr, "Cherry-pick commit"); err != nil {
		t.Fatalf("cherry-pick item: %v", err)
	}
	waitMergeFile(t, tr, filepath.Join(dir, "a.txt"), "v2\n")
	waitFrameText(t, tr, "Cherry-pick completed")
}

func TestMergeOpDetachedHeadGate(t *testing.T) {
	dir := mergeOpsRepo(t, false)
	tr, wt := openMergeOps(t, dir)
	gitRun(t, dir, "checkout", "-q", "--detach", "HEAD")
	wt.refreshBranch()
	app.invalidate()
	pump(tr, 4)
	app.startMergeOp(wt, "merge", "feature", "feature")
	pump(tr, 3)
	waitFrameText(t, tr, "Check out a branch first")
}
