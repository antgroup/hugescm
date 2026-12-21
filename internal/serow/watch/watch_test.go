package watch

// watch_test.go pins the fsnotify bridge: worktree and git-metadata
// batches, ignored directories skipped, debounce folded.

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"
)

// waitEvent takes an event matching pred within d.
func waitEvent(t *testing.T, ch <-chan Event, d time.Duration, pred func(Event) bool) Event {
	t.Helper()
	deadline := time.After(d)
	for {
		select {
		case ev := <-ch:
			if pred(ev) {
				return ev
			}
		case <-deadline:
			t.Fatalf("no matching watch event within %v", d)
		}
	}
}

// start runs a watcher over root with skip and returns its events.
func start(t *testing.T, root string, skip func(string) bool) <-chan Event {
	t.Helper()
	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)
	ch := make(chan Event, 16)
	go Run(ctx, root, skip, func(ev Event) {
		select {
		case ch <- ev:
		default:
		}
	})
	// Let the initial watches attach before the test writes.
	time.Sleep(150 * time.Millisecond)
	return ch
}

func TestRunReportsWorktreeChanges(t *testing.T) {
	root := t.TempDir()
	if err := os.MkdirAll(filepath.Join(root, "sub"), 0o755); err != nil {
		t.Fatal(err)
	}
	ch := start(t, root, nil)
	if err := os.WriteFile(filepath.Join(root, "a.txt"), []byte("one\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	waitEvent(t, ch, 3*time.Second, func(ev Event) bool { return ev.Worktree })
	// A directory created after the watch joins it: a file inside it counts.
	if err := os.MkdirAll(filepath.Join(root, "new", "deep"), 0o755); err != nil {
		t.Fatal(err)
	}
	time.Sleep(400 * time.Millisecond) // the Create event adds the watch
	if err := os.WriteFile(filepath.Join(root, "new/deep/b.txt"), []byte("two\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	waitEvent(t, ch, 3*time.Second, func(ev Event) bool { return ev.Worktree })
}

// TestRunReportsChangedPaths: a worktree batch carries the touched
// root-relative paths so status can stay path-scoped.
func TestRunReportsChangedPaths(t *testing.T) {
	root := t.TempDir()
	ch := start(t, root, nil)
	if err := os.WriteFile(filepath.Join(root, "a.txt"), []byte("one\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	ev := waitEvent(t, ch, 3*time.Second, func(ev Event) bool {
		return ev.Worktree && len(ev.Changed) > 0
	})
	if ev.Overflow {
		t.Fatal("one file must not overflow the path list")
	}
	found := false
	for _, p := range ev.Changed {
		if p == "a.txt" {
			found = true
		}
	}
	if !found {
		t.Fatalf("changed paths = %v, want a.txt", ev.Changed)
	}
}

func TestRunReportsGitMeta(t *testing.T) {
	root := t.TempDir()
	git := filepath.Join(root, ".git")
	if err := os.MkdirAll(git, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(git, "HEAD"), []byte("ref: refs/heads/main\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	ch := start(t, root, nil)
	if err := os.WriteFile(filepath.Join(git, "HEAD"), []byte("ref: refs/heads/other\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	waitEvent(t, ch, 3*time.Second, func(ev Event) bool { return ev.GitMeta })
}

// TestRunIgnoresGitLocks keeps a status refresh from waking the watcher:
// git takes .git/index.lock to refresh the index, even when nothing
// changed, and removes it again.
func TestRunIgnoresGitLocks(t *testing.T) {
	root := t.TempDir()
	gitDir := filepath.Join(root, ".git")
	if err := os.MkdirAll(gitDir, 0o755); err != nil {
		t.Fatal(err)
	}
	ch := start(t, root, nil)
	lock := filepath.Join(gitDir, "index.lock")
	for range 3 {
		if err := os.WriteFile(lock, nil, 0o644); err != nil {
			t.Fatal(err)
		}
		if err := os.Remove(lock); err != nil {
			t.Fatal(err)
		}
	}
	select {
	case ev := <-ch:
		t.Fatalf("a git lock file woke the watcher: %+v", ev)
	case <-time.After(900 * time.Millisecond):
	}
	// A real metadata write still wakes it.
	if err := os.WriteFile(filepath.Join(gitDir, "HEAD"), []byte("ref: refs/heads/main\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	waitEvent(t, ch, 3*time.Second, func(ev Event) bool { return ev.GitMeta })
}

func TestRunSkipsIgnoredDirs(t *testing.T) {
	root := t.TempDir()
	if err := os.MkdirAll(filepath.Join(root, "node_modules"), 0o755); err != nil {
		t.Fatal(err)
	}
	ch := start(t, root, func(rel string) bool { return rel == "node_modules" })
	if err := os.WriteFile(filepath.Join(root, "node_modules/dep.js"), []byte("x\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	select {
	case ev := <-ch:
		t.Fatalf("an ignored directory woke the watcher: %+v", ev)
	case <-time.After(900 * time.Millisecond):
	}
}

func TestGitDirsResolvesLinkedWorktree(t *testing.T) {
	root := t.TempDir()
	resolved := filepath.Join(t.TempDir(), "gitdir")
	if err := os.MkdirAll(resolved, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, ".git"), []byte("gitdir: "+resolved+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	gitDir, commonDir := gitDirs(root)
	if gitDir != resolved || commonDir != resolved {
		t.Fatalf("gitDirs = %q, %q, want %q twice", gitDir, commonDir, resolved)
	}
	if err := os.WriteFile(filepath.Join(resolved, "commondir"), []byte("../common\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, commonDir = gitDirs(root); commonDir != filepath.Join(filepath.Dir(resolved), "common") {
		t.Fatalf("common dir = %q", commonDir)
	}
}

// TestGitChmodDoesNotWake pins the loop fix: reading .git/index updates its
// atime and fsnotify reports a CHMOD; that must not count as a repository
// change, or a status read would wake the watcher forever.
func TestGitChmodDoesNotWake(t *testing.T) {
	dir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(dir, ".git", "refs", "heads"), 0o755); err != nil {
		t.Fatal(err)
	}
	index := filepath.Join(dir, ".git", "index")
	if err := os.WriteFile(index, []byte("idx"), 0o644); err != nil {
		t.Fatal(err)
	}
	ctx := t.Context()
	events := make(chan Event, 8)
	go Run(ctx, dir, nil, func(ev Event) { events <- ev })
	// Give the watcher a beat to install its inotify/kqueue watches.
	time.Sleep(150 * time.Millisecond)

	if err := os.Chmod(index, 0o600); err != nil {
		t.Fatal(err)
	}
	select {
	case ev := <-events:
		t.Fatalf("an index CHMOD woke the watcher: %+v", ev)
	case <-time.After(900 * time.Millisecond):
	}

	// A real git metadata write still wakes it as GitMeta.
	if err := os.WriteFile(filepath.Join(dir, ".git", "HEAD"), []byte("ref: refs/heads/main\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	select {
	case ev := <-events:
		if !ev.GitMeta {
			t.Fatalf("HEAD write = %+v, want GitMeta", ev)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("a HEAD write never woke the watcher")
	}
}

// TestWorktreeChmodDoesNotWake pins the same loop fix on the worktree:
// reading a directory updates its access time and kqueue reports a CHMOD;
// that must not count as a content change. A real write still wakes it.
func TestWorktreeChmodDoesNotWake(t *testing.T) {
	root := t.TempDir()
	sub := filepath.Join(root, "sub")
	if err := os.MkdirAll(sub, 0o755); err != nil {
		t.Fatal(err)
	}
	file := filepath.Join(root, "a.txt")
	if err := os.WriteFile(file, []byte("a\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	ch := start(t, root, nil)
	if err := os.Chmod(sub, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(file, 0o600); err != nil {
		t.Fatal(err)
	}
	select {
	case ev := <-ch:
		t.Fatalf("a worktree CHMOD woke the watcher: %+v", ev)
	case <-time.After(900 * time.Millisecond):
	}
	if err := os.WriteFile(file, []byte("b\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	ev := waitEvent(t, ch, 3*time.Second, func(ev Event) bool { return ev.Worktree })
	if len(ev.Changed) == 0 || ev.Changed[0] != "a.txt" {
		t.Fatalf("write event changed = %v, want a.txt", ev.Changed)
	}
}
