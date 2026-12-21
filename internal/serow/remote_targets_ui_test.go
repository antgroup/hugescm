package serow

// remote_targets_ui_test.go covers A3's UI: Publish Branch from the
// sync menu, Sync (pull then push, conflict stops), the remotes dialog's
// row Fetch / Edit URL actions and Set Upstream from the branch picker.

import (
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"github.com/antgroup/hugescm/internal/serow/git"
)

// publishRepo builds a repository with origin but a fresh local branch
// that has no upstream yet.
func publishRepo(t *testing.T) (dir, origin, branch string) {
	t.Helper()
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git not installed")
	}
	dir = t.TempDir()
	origin = filepath.Join(t.TempDir(), "origin.git")
	gitRun(t, dir, "init", "-q", "--bare", "--initial-branch=main", origin)
	gitRun(t, dir, "init", "-q", "--initial-branch=main")
	gitRun(t, dir, "config", "user.name", "Tester")
	gitRun(t, dir, "config", "user.email", "tester@example.com")
	gitRun(t, dir, "config", "commit.gpgsign", "false")
	if err := writeWorktreeFile(dir+"/a.txt", "a\n"); err != nil {
		t.Fatal(err)
	}
	gitRun(t, dir, "add", ".")
	gitRun(t, dir, "commit", "-q", "-m", "first")
	gitRun(t, dir, "remote", "add", "origin", origin)
	branch = "work"
	gitRun(t, dir, "checkout", "-qb", branch)
	return dir, origin, branch
}

// TestSyncMenuPublishesBranch pins the no-upstream Push wording and
// behavior: the menu offers Publish Branch and the push tracks origin.
func TestSyncMenuPublishesBranch(t *testing.T) {
	dir, origin, branch := publishRepo(t)
	resetAppState()
	t.Cleanup(resetAppState)
	if err := app.openTab(dir); err != nil {
		t.Fatalf("open: %v", err)
	}
	tr := ui.NewTester(app.view, float32(1100), float32(720))
	pump(tr, 12)
	if err := tr.Click("Sync; fetch, pull or push"); err != nil {
		t.Fatalf("sync chip: %v", err)
	}
	pump(tr, 4)
	if !menuShows(tr, "Publish Branch") {
		t.Fatalf("the unpublished branch lost Publish Branch: %v", tr.Texts())
	}
	if tr.HasExactText("Push") {
		t.Errorf("the unpublished branch still offered Push: %v", tr.Texts())
	}
	if err := chooseMenu(tr, "Publish Branch"); err != nil {
		t.Fatalf("publish branch item: %v", err)
	}
	waitFrameText(t, tr, "Branch published")
	if got := gitRun(t, dir, "config", "branch."+branch+".remote"); got != "origin" {
		t.Errorf("branch remote = %q, want origin", got)
	}
	if got := gitRun(t, dir, "config", "branch."+branch+".merge"); got != "refs/heads/"+branch {
		t.Errorf("branch merge = %q, want refs/heads/%s", got, branch)
	}
	local := gitRun(t, dir, "rev-parse", "HEAD")
	if remote := gitRun(t, origin, "rev-parse", branch); remote != local {
		t.Errorf("published remote tip = %q, want %q", remote, local)
	}
}

// conflictSyncRepo builds a diverged repository whose pull conflicts.
func conflictSyncRepo(t *testing.T) (dir, origin, localHead, remoteHead string) {
	t.Helper()
	dir = t.TempDir()
	origin = filepath.Join(t.TempDir(), "origin.git")
	gitRun(t, dir, "init", "-q", "--bare", "--initial-branch=main", origin)
	gitRun(t, dir, "init", "-q", "--initial-branch=main")
	gitRun(t, dir, "config", "user.name", "Tester")
	gitRun(t, dir, "config", "user.email", "tester@example.com")
	gitRun(t, dir, "config", "commit.gpgsign", "false")
	if err := writeWorktreeFile(dir+"/a.txt", "base\n"); err != nil {
		t.Fatal(err)
	}
	gitRun(t, dir, "add", ".")
	gitRun(t, dir, "commit", "-q", "-m", "base")
	gitRun(t, dir, "remote", "add", "origin", origin)
	gitRun(t, dir, "push", "-q", "-u", "origin", "main")
	sibling := filepath.Join(t.TempDir(), "sibling")
	gitRun(t, dir, "clone", "-q", origin, sibling)
	gitRun(t, sibling, "config", "user.name", "Other")
	gitRun(t, sibling, "config", "user.email", "other@example.com")
	if err := writeWorktreeFile(sibling+"/a.txt", "remote\n"); err != nil {
		t.Fatal(err)
	}
	gitRun(t, sibling, "add", ".")
	gitRun(t, sibling, "commit", "-q", "-m", "remote side")
	gitRun(t, sibling, "push", "-q", "origin", "main")
	remoteHead = gitRun(t, sibling, "rev-parse", "HEAD")
	if err := writeWorktreeFile(dir+"/a.txt", "local\n"); err != nil {
		t.Fatal(err)
	}
	gitRun(t, dir, "add", ".")
	gitRun(t, dir, "commit", "-q", "-m", "local side")
	localHead = gitRun(t, dir, "rev-parse", "HEAD")
	return dir, origin, localHead, remoteHead
}

// TestSyncStopsOnPullConflict pins Sync stopping at the pull conflict:
// the conflict reaches the existing banner/merge flow and no push runs.
func TestSyncStopsOnPullConflict(t *testing.T) {
	dir, origin, localHead, remoteHead := conflictSyncRepo(t)
	resetAppState()
	t.Cleanup(resetAppState)
	if err := app.openTab(dir); err != nil {
		t.Fatalf("open: %v", err)
	}
	tr := ui.NewTester(app.view, float32(1100), float32(720))
	pump(tr, 12)
	if err := tr.Click("origin/main, 1 ahead, 0 behind; fetch, pull or push"); err != nil {
		t.Fatalf("sync chip: %v", err)
	}
	pump(tr, 4)
	if err := chooseMenu(tr, "Sync"); err != nil {
		t.Fatalf("sync item: %v", err)
	}
	waitFrameText(t, tr, "pull stopped with conflicts")
	wt := app.tab()
	deadline := time.Now().Add(slowWait(8 * time.Second))
	for time.Now().Before(deadline) && wt.mergeSnapshot().Unresolved() == 0 {
		pump(tr, 2)
		time.Sleep(20 * time.Millisecond)
	}
	if got := wt.mergeSnapshot().Unresolved(); got == 0 {
		t.Fatalf("sync conflict left no unresolved paths: %v", tr.Texts())
	}
	if remote := gitRun(t, origin, "rev-parse", "main"); remote != remoteHead {
		t.Errorf("push ran after a conflicting pull: remote = %s, want untouched %s", remote, remoteHead)
	}
	if local := gitRun(t, dir, "rev-parse", "HEAD"); local != localHead {
		t.Errorf("local HEAD moved on conflict: %s, want %s", local, localHead)
	}
}

// TestSyncMenuPullThenPush drives Sync on a clean diverged pair.
func TestSyncMenuPullThenPush(t *testing.T) {
	dir := syncGitRepo(t)
	resetAppState()
	t.Cleanup(resetAppState)
	if err := app.openTab(dir); err != nil {
		t.Fatalf("open: %v", err)
	}
	tr := ui.NewTester(app.view, float32(1100), float32(720))
	pump(tr, 12)
	if err := tr.Click("origin/main, 1 ahead, 1 behind; fetch, pull or push"); err != nil {
		t.Fatalf("sync chip: %v", err)
	}
	pump(tr, 4)
	if err := chooseMenu(tr, "Sync"); err != nil {
		t.Fatalf("sync item: %v", err)
	}
	waitFrameText(t, tr, "Synced")
	head := gitRun(t, dir, "rev-parse", "HEAD")
	origin := gitRun(t, dir, "remote", "get-url", "origin")
	if remote := gitRun(t, origin, "rev-parse", "main"); remote != head {
		t.Fatalf("origin main = %s, want synced local %s", remote, head)
	}
	wt := app.tab()
	wt.mu.Lock()
	st := wt.sync
	wt.mu.Unlock()
	if !st.Configured() || st.Ahead != 0 || st.Behind != 0 {
		t.Fatalf("sync state after sync = %+v", st)
	}
}

// TestSyncDirtyAsksForStash pins the dirty gate and its stash-and-sync path.
func TestSyncDirtyAsksForStash(t *testing.T) {
	dir := syncGitRepo(t)
	resetAppState()
	t.Cleanup(resetAppState)
	if err := app.openTab(dir); err != nil {
		t.Fatalf("open: %v", err)
	}
	tr := ui.NewTester(app.view, float32(1100), float32(720))
	pump(tr, 12)
	if err := writeWorktreeFile(dir+"/dirty.txt", "keep me\n"); err != nil {
		t.Fatal(err)
	}
	wt := app.tab()
	wt.loadStatus()
	deadline := time.Now().Add(slowWait(5 * time.Second))
	for time.Now().Before(deadline) {
		if len(wt.statusRowsOut.Get()) > 0 || len(wt.unstagedSnapshot()) > 0 {
			break
		}
		pump(tr, 1)
		time.Sleep(20 * time.Millisecond)
	}
	pump(tr, 3)
	wt.syncRemote()
	waitFrameText(t, tr, "Stash them and sync?")
	if err := tr.Click("Stash and sync"); err != nil {
		t.Fatalf("stash and sync: %v", err)
	}
	waitFrameText(t, tr, "Synced")
	deadline = time.Now().Add(slowWait(5 * time.Second))
	for time.Now().Before(deadline) {
		wt.mu.Lock()
		n := len(wt.stashes)
		wt.mu.Unlock()
		if n > 0 {
			return
		}
		wt.loadStashes(true)
		pump(tr, 1)
		time.Sleep(20 * time.Millisecond)
	}
	t.Fatal("the pre-sync stash never landed")
}

// TestRemotesDialogRowActions drives the row Fetch and inline Edit URL
// verbs.
func TestRemotesDialogRowActions(t *testing.T) {
	dir := aheadGitRepo(t)
	mirror := filepath.Join(t.TempDir(), "mirror.git")
	gitRun(t, dir, "init", "-q", "--bare", "--initial-branch=main", mirror)
	gitRun(t, dir, "remote", "add", "mirror", mirror)
	gitRun(t, dir, "push", "-q", "mirror", "main")
	// Drop the tracking ref so only the row's Fetch can recreate it.
	_ = exec.Command("git", "-C", dir, "update-ref", "-d", "refs/remotes/mirror/main").Run()
	resetAppState()
	t.Cleanup(resetAppState)
	if err := app.openTab(dir); err != nil {
		t.Fatalf("open: %v", err)
	}
	tr := ui.NewTester(app.view, float32(1100), float32(720))
	tr.SetDark(true)
	pump(tr, 12)
	if err := tr.Click("origin/main, 1 ahead, 0 behind; fetch, pull or push"); err != nil {
		t.Fatalf("sync chip: %v", err)
	}
	pump(tr, 4)
	if err := chooseMenu(tr, "Manage remotes…"); err != nil {
		t.Fatalf("manage remotes: %v", err)
	}
	deadline := time.Now().Add(slowWait(8 * time.Second))
	for time.Now().Before(deadline) && len(app.remotes.rows) < 2 {
		pump(tr, 2)
	}
	if len(app.remotes.rows) < 2 {
		t.Fatalf("remotes dialog rows = %+v", app.remotes.rows)
	}
	if err := tr.Click("Fetch remote mirror"); err != nil {
		t.Fatalf("fetch remote mirror: %v", err)
	}
	waitFrameText(t, tr, "Remote fetched")
	if err := exec.Command("git", "-C", dir, "rev-parse", "--verify", "refs/remotes/mirror/main").Run(); err != nil {
		t.Fatalf("row fetch never updated refs/remotes/mirror/main: %v", err)
	}

	// Edit URL inline: the row turns into a field, Save rewrites git.
	if err := tr.Click("Edit remote URL mirror"); err != nil {
		t.Fatalf("edit remote url: %v", err)
	}
	pump(tr, 3)
	if app.remotes.editing != "mirror" {
		t.Fatalf("editing = %q, want mirror: %v", app.remotes.editing, tr.Texts())
	}
	newURL := "https://example.invalid/mirror-moved.git"
	clickText(t, tr, "Remote URL…")
	tr.Key(ui.Cmd, ui.KeyA)
	tr.Type(newURL)
	pump(tr, 2)
	if got := app.remotes.editURL.Peek(); got != newURL {
		t.Fatalf("edit field = %q, want %q", got, newURL)
	}
	if err := tr.Click("Save"); err != nil {
		t.Fatalf("save remote url: %v", err)
	}
	waitFrameText(t, tr, "Remote mirror updated")
	if got := gitRun(t, dir, "remote", "get-url", "mirror"); got != newURL {
		t.Errorf("mirror URL = %q, want %q", got, newURL)
	}
	writePNG(t, "vcs-remotes-actions", tr)
}

// TestBranchPickerSetUpstream drives the row menu's Set Upstream…
// submenu and the capability gate that hides it when unsupported.
func TestBranchPickerSetUpstream(t *testing.T) {
	dir, _, _ := dualRemoteRepoApp(t)
	resetAppState()
	t.Cleanup(resetAppState)
	if err := app.openTab(dir); err != nil {
		t.Fatalf("open: %v", err)
	}
	tr := ui.NewTester(app.view, float32(1100), float32(720))
	tr.SetDark(true)
	pump(tr, 12)
	wt := app.tab()
	if err := tr.Click("Current branch main; switch branch"); err != nil {
		t.Fatalf("branch chip: %v", err)
	}
	waitRefs(t, wt, tr, func(remotes []git.RemoteBranch, _ []git.TagInfo) bool {
		return len(remotes) > 0
	})
	pump(tr, 4)
	if err := tr.RightClick("feature"); err != nil {
		t.Fatalf("branch row right-click: %v", err)
	}
	pump(tr, 3)
	if !menuShows(tr, "Set Upstream…") {
		t.Fatalf("branch row menu lost Set Upstream…: %v", tr.Texts())
	}
	if err := tr.Hover("Set Upstream…"); err != nil {
		t.Fatalf("hover Set Upstream: %v", err)
	}
	pump(tr, 2)
	if !menuShows(tr, "mirror/feature") {
		t.Fatalf("upstream submenu lost mirror/feature: %v", tr.Texts())
	}
	if err := tr.Click("mirror/feature"); err != nil {
		t.Fatalf("pick upstream: %v", err)
	}
	deadline := time.Now().Add(slowWait(8 * time.Second))
	got := ""
	for time.Now().Before(deadline) {
		if out, err := exec.Command("git", "-C", dir, "config", "--get", "branch.feature.remote").Output(); err == nil {
			got = strings.TrimSpace(string(out))
			if got == "mirror" {
				break
			}
		}
		pump(tr, 1)
		time.Sleep(20 * time.Millisecond)
	}
	if got != "mirror" {
		t.Fatalf("branch.feature.remote = %q, want mirror: %v", got, tr.Texts())
	}
	if got := gitRun(t, dir, "rev-parse", "--abbrev-ref", "feature@{upstream}"); got != "mirror/feature" {
		t.Fatalf("feature upstream = %q, want mirror/feature", got)
	}

	// A backend without per-branch tracking hides the verb.
	wt.mu.Lock()
	old := wt.backend
	wt.backend = noUpstreamCapsBackend{RepoBackend: old}
	wt.mu.Unlock()
	t.Cleanup(func() {
		wt.mu.Lock()
		wt.backend = old
		wt.mu.Unlock()
	})
	app.invalidate()
	pump(tr, 3)
	if err := tr.Click("Current branch main; switch branch"); err != nil {
		t.Fatalf("reopen branch chip: %v", err)
	}
	pump(tr, 4)
	if err := tr.RightClick("feature"); err != nil {
		t.Fatalf("branch row right-click 2: %v", err)
	}
	pump(tr, 2)
	if menuShows(tr, "Set Upstream…") {
		t.Errorf("an unsupported backend still offered Set Upstream…: %v", tr.Texts())
	}
}

type noUpstreamCapsBackend struct{ git.RepoBackend }

func (noUpstreamCapsBackend) CanSetUpstream() bool { return false }

// dualRemoteRepoApp builds the same fixture as the git package tests for
// the app-level branch picker test.
func dualRemoteRepoApp(t *testing.T) (dir, origin, mirror string) {
	t.Helper()
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git not installed")
	}
	dir = t.TempDir()
	origin = filepath.Join(t.TempDir(), "origin.git")
	mirror = filepath.Join(t.TempDir(), "mirror.git")
	gitRun(t, dir, "init", "-q", "--bare", "--initial-branch=main", origin)
	gitRun(t, dir, "init", "-q", "--bare", "--initial-branch=main", mirror)
	gitRun(t, dir, "init", "-q", "--initial-branch=main")
	gitRun(t, dir, "config", "user.name", "Tester")
	gitRun(t, dir, "config", "user.email", "tester@example.com")
	gitRun(t, dir, "config", "commit.gpgsign", "false")
	if err := writeWorktreeFile(dir+"/a.txt", "a\n"); err != nil {
		t.Fatal(err)
	}
	gitRun(t, dir, "add", ".")
	gitRun(t, dir, "commit", "-q", "-m", "base")
	gitRun(t, dir, "remote", "add", "origin", origin)
	gitRun(t, dir, "remote", "add", "mirror", mirror)
	gitRun(t, dir, "push", "-q", "-u", "origin", "main")
	gitRun(t, dir, "push", "-q", "mirror", "main")
	gitRun(t, dir, "checkout", "-qb", "feature")
	gitRun(t, dir, "push", "-q", "mirror", "feature")
	gitRun(t, dir, "checkout", "-q", "main")
	gitRun(t, dir, "fetch", "-q", "mirror")
	if !strings.Contains(gitRun(t, dir, "branch", "--list"), "feature") {
		t.Fatal("fixture lost the feature branch")
	}
	return dir, origin, mirror
}
