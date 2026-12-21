package serow

// remote_ui_test.go covers the status bar's sync chip: fetch, pull,
// push, the dirty-set stash gate and cancel.

import (
	"context"
	"os/exec"
	"path/filepath"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"github.com/antgroup/hugescm/internal/serow/files"
	"github.com/antgroup/hugescm/internal/serow/git"
)

// aheadGitRepo builds a repository one commit ahead of its bare remote.
func aheadGitRepo(t *testing.T) string {
	t.Helper()
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git not installed")
	}
	dir := t.TempDir()
	origin := filepath.Join(t.TempDir(), "origin.git")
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
	gitRun(t, dir, "push", "-q", "-u", "origin", "main")
	gitRun(t, dir, "commit", "-q", "--allow-empty", "-m", "local one")
	return dir
}

// waitFrameText pumps until the text appears or the deadline passes.
func waitFrameText(t *testing.T, tr *ui.Tester, text string) {
	t.Helper()
	deadline := time.Now().Add(slowWait(8 * time.Second))
	for time.Now().Before(deadline) {
		if tr.HasText(text) {
			return
		}
		pump(tr, 1)
		time.Sleep(20 * time.Millisecond)
	}
	t.Fatalf("%q never appeared: %v", text, tr.Texts())
}

// TestSyncChipFetches drives the chip's Fetch verb over a local remote.
func TestSyncChipFetches(t *testing.T) {
	dir := syncGitRepo(t)
	resetAppState()
	if err := app.openTab(dir); err != nil {
		t.Fatalf("open: %v", err)
	}
	tr := ui.NewTester(app.view, float32(1100), float32(720))
	pump(tr, 12)
	label := "origin/main, 1 ahead, 1 behind; fetch, pull or push"
	if err := tr.Click(label); err != nil {
		t.Fatalf("sync chip click: %v", err)
	}
	pump(tr, 4)
	if err := chooseMenu(tr, "Fetch"); err != nil {
		t.Fatalf("fetch item: %v", err)
	}
	waitFrameText(t, tr, "Remote fetched")
}

// TestSyncChipPullsDiverged integrates the fetched remote branch. The
// fixture's two sides are empty commits, so the merge is clean.
func TestSyncChipPullsDiverged(t *testing.T) {
	dir := syncGitRepo(t)
	resetAppState()
	if err := app.openTab(dir); err != nil {
		t.Fatalf("open: %v", err)
	}
	tr := ui.NewTester(app.view, float32(1100), float32(720))
	pump(tr, 12)
	wt := app.tab()
	wt.pullRemote()
	waitFrameText(t, tr, "Pulled")
	wt.mu.Lock()
	up := wt.sync
	wt.mu.Unlock()
	if up.Behind != 0 {
		t.Fatalf("behind after pull = %d", up.Behind)
	}
}

// TestSyncChipPushesAhead publishes the local commit.
func TestSyncChipPushesAhead(t *testing.T) {
	dir := aheadGitRepo(t)
	resetAppState()
	if err := app.openTab(dir); err != nil {
		t.Fatalf("open: %v", err)
	}
	tr := ui.NewTester(app.view, float32(1100), float32(720))
	pump(tr, 12)
	if err := tr.Click("origin/main, 1 ahead, 0 behind; fetch, pull or push"); err != nil {
		t.Fatalf("sync chip click: %v", err)
	}
	pump(tr, 4)
	if err := chooseMenu(tr, "Push"); err != nil {
		t.Fatalf("push item: %v", err)
	}
	waitFrameText(t, tr, "Pushed")
	wt := app.tab()
	wt.mu.Lock()
	up := wt.sync
	wt.mu.Unlock()
	if up.Ahead != 0 {
		t.Fatalf("ahead after push = %d", up.Ahead)
	}
}

// TestPullDirtyAsksForStash pins the stash gate and the stash it keeps.
func TestPullDirtyAsksForStash(t *testing.T) {
	dir := syncGitRepo(t)
	resetAppState()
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
		if n := len(files.MergeChanges(wt.stagedSnapshot(), wt.unstagedSnapshot())); n > 0 {
			break
		}
		pump(tr, 1)
		time.Sleep(20 * time.Millisecond)
	}
	wt.pullRemote()
	waitFrameText(t, tr, "Stash them and pull?")
	if err := tr.Click("Stash and pull"); err != nil {
		t.Fatalf("stash and pull: %v", err)
	}
	waitFrameText(t, tr, "Pulled")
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
	t.Fatal("the pre-pull stash never landed")
}

// blockingRemoteFake holds a fetch open until its context is canceled.
type blockingRemoteFake struct {
	git.RepoBackend
	started chan struct{}
}

func (f *blockingRemoteFake) Fetch(ctx context.Context) error {
	close(f.started)
	<-ctx.Done()
	return ctx.Err()
}

func (f *blockingRemoteFake) Pull(context.Context) error { return nil }
func (f *blockingRemoteFake) Push(context.Context) error { return nil }

// TestSyncChipCancelStopsQuietly pins the busy face and a cancel that
// raises no banner.
func TestSyncChipCancelStopsQuietly(t *testing.T) {
	dir := syncGitRepo(t)
	resetAppState()
	if err := app.openTab(dir); err != nil {
		t.Fatalf("open: %v", err)
	}
	tr := ui.NewTester(app.view, float32(1100), float32(720))
	pump(tr, 12)
	wt := app.tab()
	wt.mu.Lock()
	old := wt.backend
	wt.mu.Unlock()
	fake := &blockingRemoteFake{RepoBackend: old, started: make(chan struct{})}
	wt.mu.Lock()
	wt.backend = fake
	wt.mu.Unlock()
	t.Cleanup(func() {
		wt.mu.Lock()
		wt.backend = old
		wt.mu.Unlock()
	})
	go wt.fetchRemote()
	select {
	case <-fake.started:
	case <-time.After(slowWait(5 * time.Second)):
		t.Fatal("the fake fetch never started")
	}
	waitFrameText(t, tr, "Fetch in progress")
	if err := tr.Click("Cancel Fetch"); err != nil {
		t.Fatalf("cancel click: %v", err)
	}
	deadline := time.Now().Add(slowWait(5 * time.Second))
	for time.Now().Before(deadline) {
		wt.mu.Lock()
		busy := wt.remoteBusy
		wt.mu.Unlock()
		if busy == "" {
			if msg := app.errMsg(); msg != "" {
				t.Fatalf("cancel raised a banner: %q", msg)
			}
			return
		}
		pump(tr, 1)
		time.Sleep(20 * time.Millisecond)
	}
	t.Fatal("the canceled fetch never cleared its slot")
}
