package serow

// refs_ui_test.go covers the picker's remote branches and tags, plus
// the branch/tag management verbs.

import (
	"context"
	"os"
	"slices"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"github.com/antgroup/hugescm/internal/serow/git"
)

// waitRefs waits for the picker's remote/tag listing to satisfy check.
func waitRefs(t *testing.T, wt *workspaceTab, tr *ui.Tester, check func([]git.RemoteBranch, []git.TagInfo) bool) {
	t.Helper()
	deadline := time.Now().Add(slowWait(5 * time.Second))
	for time.Now().Before(deadline) {
		var remotes []git.RemoteBranch
		var tags []git.TagInfo
		if wt.remotesOut != nil {
			remotes = wt.remotesOut.Get()
		}
		if wt.tagsOut != nil {
			tags = wt.tagsOut.Get()
		}
		if check(remotes, tags) {
			return
		}
		wt.loadRefs()
		pump(tr, 1)
		time.Sleep(20 * time.Millisecond)
	}
	var remotes []git.RemoteBranch
	var tags []git.TagInfo
	if wt.remotesOut != nil {
		remotes = wt.remotesOut.Get()
	}
	if wt.tagsOut != nil {
		tags = wt.tagsOut.Get()
	}
	t.Fatalf("refs never landed: remotes=%+v tags=%+v", remotes, tags)
}

// TestBranchPickerChecksOutRemoteBranch drives the remote section.
func TestBranchPickerChecksOutRemoteBranch(t *testing.T) {
	dir := aheadGitRepo(t)
	gitRun(t, dir, "branch", "feature")
	gitRun(t, dir, "push", "-q", "origin", "feature")
	gitRun(t, dir, "branch", "-D", "feature")
	gitRun(t, dir, "fetch", "-q", "origin")
	resetAppState()
	if err := app.openTab(dir); err != nil {
		t.Fatalf("open: %v", err)
	}
	tr := ui.NewTester(app.view, float32(1100), float32(720))
	pump(tr, 12)
	if err := tr.Click("Current branch main; switch branch"); err != nil {
		t.Fatalf("branch chip: %v", err)
	}
	wt := app.tab()
	waitRefs(t, wt, tr, func(remotes []git.RemoteBranch, _ []git.TagInfo) bool {
		return slices.ContainsFunc(remotes, func(r git.RemoteBranch) bool {
			return r.Remote == "origin" && r.Name == "feature"
		})
	})
	waitFrameText(t, tr, "REMOTE BRANCHES")
	if err := tr.Click("Check out remote branch origin/feature"); err != nil {
		t.Fatalf("remote row: %v", err)
	}
	deadline := time.Now().Add(slowWait(8 * time.Second))
	for time.Now().Before(deadline) {
		if wt.branchName() == "feature" {
			return
		}
		pump(tr, 1)
		time.Sleep(20 * time.Millisecond)
	}
	t.Fatalf("branch after remote checkout = %q", wt.branchName())
}

// TestBranchPickerTagCreateAndDelete drives the tag row and the confirm.
func TestBranchPickerTagCreateAndDelete(t *testing.T) {
	dir := aheadGitRepo(t)
	resetAppState()
	if err := app.openTab(dir); err != nil {
		t.Fatalf("open: %v", err)
	}
	tr := ui.NewTester(app.view, float32(1100), float32(720))
	pump(tr, 12)
	wt := app.tab()

	// Create through the picker's name mode.
	a := app
	a.promptNewTag()
	pump(tr, 2)
	a.branchPicker.query.Set("v1")
	a.branchPicker.open.Set(false)
	a.submitBranchPrompt("v1")
	waitRefs(t, wt, tr, func(_ []git.RemoteBranch, tags []git.TagInfo) bool {
		return slices.ContainsFunc(tags, func(tag git.TagInfo) bool { return tag.Name == "v1" })
	})

	// The picker lists it; the row's delete verb asks, then removes it.
	if err := tr.Click("Current branch main; switch branch"); err != nil {
		t.Fatalf("branch chip: %v", err)
	}
	waitFrameText(t, tr, "TAGS")
	if err := tr.Click("Delete tag v1"); err != nil {
		t.Fatalf("tag delete: %v", err)
	}
	waitFrameText(t, tr, "Delete tag v1?")
	if err := tr.Click("Delete"); err != nil {
		t.Fatalf("confirm: %v", err)
	}
	waitRefs(t, wt, tr, func(_ []git.RemoteBranch, tags []git.TagInfo) bool {
		return !slices.ContainsFunc(tags, func(tag git.TagInfo) bool { return tag.Name == "v1" })
	})
}

// TestRemoteRefsPNGCapture writes the picker with its remote and tag
// sections for the lead's pixel read; opt-in with SEROW_SHOTS=1.
func TestRemoteRefsPNGCapture(t *testing.T) {
	if !shotsEnabled() {
		t.Skip("png capture")
	}
	dir := aheadGitRepo(t)
	gitRun(t, dir, "branch", "feature")
	gitRun(t, dir, "push", "-q", "origin", "feature")
	gitRun(t, dir, "branch", "-D", "feature")
	gitRun(t, dir, "fetch", "-q", "origin")
	gitRun(t, dir, "tag", "v1")
	resetAppState()
	if err := app.openTab(dir); err != nil {
		t.Fatalf("open: %v", err)
	}
	tr := ui.NewTester(app.view, float32(1100), float32(720))
	pump(tr, 12)
	if err := tr.Click("Current branch main; switch branch"); err != nil {
		t.Fatalf("branch chip: %v", err)
	}
	wt := app.tab()
	waitRefs(t, wt, tr, func(remotes []git.RemoteBranch, tags []git.TagInfo) bool {
		return len(remotes) > 0 && len(tags) > 0
	})
	pump(tr, 6)
	if err := os.MkdirAll("../../bin/serow", 0o755); err != nil {
		t.Fatal(err)
	}
	writeShot(t, "../../bin/serow/refs-picker.png", tr)
}

func TestBranchRenameAndDeleteActions(t *testing.T) {
	dir := aheadGitRepo(t)
	resetAppState()
	if err := app.openTab(dir); err != nil {
		t.Fatalf("open: %v", err)
	}
	tr := ui.NewTester(app.view, float32(1100), float32(720))
	pump(tr, 12)
	wt := app.tab()
	if err := wt.backend.CreateBranch(context.Background(), "topic"); err != nil {
		t.Fatalf("create topic: %v", err)
	}
	wt.loadBranches()
	deadline := time.Now().Add(slowWait(5 * time.Second))
	for time.Now().Before(deadline) && !slices.Contains(wt.branchesNow(), "topic") {
		pump(tr, 1)
		time.Sleep(20 * time.Millisecond)
	}
	wt.renameBranch("topic", "topic2")
	deadline = time.Now().Add(slowWait(5 * time.Second))
	for time.Now().Before(deadline) {
		if slices.Contains(wt.branchesNow(), "topic2") {
			break
		}
		pump(tr, 1)
		time.Sleep(20 * time.Millisecond)
	}
	if !slices.Contains(wt.branchesNow(), "topic2") {
		t.Fatalf("branches after rename = %v", wt.branchesNow())
	}
	if err := wt.backend.CheckoutBranch(context.Background(), "main"); err != nil {
		t.Fatalf("back to main: %v", err)
	}
	wt.deleteBranch("topic2")
	deadline = time.Now().Add(slowWait(5 * time.Second))
	for time.Now().Before(deadline) {
		if !slices.Contains(wt.branchesNow(), "topic2") {
			return
		}
		pump(tr, 1)
		time.Sleep(20 * time.Millisecond)
	}
	t.Fatalf("branches after delete = %v", wt.branchesNow())
}
