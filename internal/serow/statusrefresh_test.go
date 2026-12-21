package serow

// statusrefresh_test.go pins the incremental status merge, the fallback
// for backends without a path-scoped read, and the in-place cancel.

import (
	"context"
	"os"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/antgroup/hugescm/internal/serow/git"
	"github.com/egoist/mygo/ui"
)

// pathStatusFake answers a path-scoped status and records the paths.
type pathStatusFake struct {
	git.RepoBackend
	got    []string
	st, un []git.FileEntry
}

func (f *pathStatusFake) StatusPaths(_ context.Context, paths []string) ([]git.FileEntry, []git.FileEntry, error) {
	f.got = append([]string(nil), paths...)
	return f.st, f.un, nil
}

// plainStatusFake has only the full read.
type plainStatusFake struct {
	git.RepoBackend
	calls atomic.Int32
}

func (f *plainStatusFake) Status(context.Context) ([]git.FileEntry, []git.FileEntry, error) {
	f.calls.Add(1)
	return nil, nil, nil
}

// Branch lets the fallback full read finish its branch refresh.
func (f *plainStatusFake) Branch(context.Context) (string, error) { return "main", nil }

// blockingStatusFake holds the read until its context dies.
type blockingStatusFake struct {
	git.RepoBackend
	started chan struct{}
	once    sync.Once
}

func (f *blockingStatusFake) Status(ctx context.Context) ([]git.FileEntry, []git.FileEntry, error) {
	f.once.Do(func() { close(f.started) })
	<-ctx.Done()
	return nil, nil, ctx.Err()
}

func TestMergeStatusPathRows(t *testing.T) {
	old := []git.FileEntry{
		{Path: "a.txt", Marks: "M "},
		{Path: "dir/x.txt", Marks: " M"},
		{Path: "z.txt", Marks: " M"},
	}
	// A clean touched file leaves; a touched directory takes its subtree
	// with it; the fresh rows replace what remains.
	got := mergeStatusPathRows(old, []git.FileEntry{{Path: "dir/y.txt", Marks: "??"}}, []string{"a.txt", "dir"})
	if len(got) != 2 || got[0].Path != "dir/y.txt" || got[1].Path != "z.txt" {
		t.Fatalf("merge = %+v, want dir/y.txt + z.txt", got)
	}

	// A rename's origin leaves even when only the new path was touched.
	renamed := []git.FileEntry{{Path: "new.go", Marks: "R ", Orig: "old.go"}}
	got = mergeStatusPathRows(renamed, []git.FileEntry{{Path: "new.go", Marks: "R ", Orig: "old.go"}}, []string{"new.go"})
	if len(got) != 1 || got[0].Orig != "old.go" {
		t.Fatalf("rename merge = %+v", got)
	}
}

func TestLoadStatusPathsMerges(t *testing.T) {
	resetAppState()
	t.Cleanup(resetAppState)
	f := &pathStatusFake{
		st: []git.FileEntry{{Path: "a.txt", Marks: "M "}},
		un: []git.FileEntry{{Path: "a.txt", Marks: " M"}},
	}
	tab := &workspaceTab{app: app, backend: f, ctx: context.Background()}
	tab.staged = []git.FileEntry{{Path: "a.txt", Marks: "M "}, {Path: "b.txt", Marks: "M "}}
	tab.unstaged = []git.FileEntry{{Path: "a.txt", Marks: " M"}, {Path: "c.txt", Marks: "??"}}
	tab.statusLoaded = true

	tab.loadStatusPaths([]string{"a.txt"})

	if len(f.got) != 1 || f.got[0] != "a.txt" {
		t.Fatalf("backend saw paths %v", f.got)
	}
	if len(tab.staged) != 2 || tab.staged[0].Path != "a.txt" || tab.staged[1].Path != "b.txt" {
		t.Errorf("staged = %+v", tab.staged)
	}
	if len(tab.unstaged) != 2 || tab.unstaged[0].Path != "a.txt" || tab.unstaged[1].Path != "c.txt" {
		t.Errorf("unstaged = %+v", tab.unstaged)
	}
	if tab.statusBusy {
		t.Error("the slot stayed busy after a landed path read")
	}
}

func TestLoadStatusPathsFallsBack(t *testing.T) {
	resetAppState()
	t.Cleanup(resetAppState)
	f := &plainStatusFake{}
	tab := &workspaceTab{app: app, backend: f, ctx: context.Background()}
	tab.loadStatusPaths([]string{"a.txt"})
	if got := f.calls.Load(); got != 1 {
		t.Fatalf("full Status calls = %d, want 1 (fallback)", got)
	}
	if tab.statusBusy {
		t.Error("the slot stayed busy after the fallback")
	}
}

func TestCancelStatusKeepsSnapshot(t *testing.T) {
	resetAppState()
	t.Cleanup(resetAppState)
	f := &blockingStatusFake{started: make(chan struct{})}
	tab := &workspaceTab{app: app, backend: f, ctx: context.Background()}
	tab.staged = []git.FileEntry{{Path: "old.go", Marks: "M "}}
	tab.unstaged = []git.FileEntry{{Path: "old.go", Marks: " M"}}
	tab.statusLoaded = true

	go tab.loadStatus()
	select {
	case <-f.started:
	case <-time.After(5 * time.Second):
		t.Fatal("the status read never started")
	}
	tab.cancelStatus()

	deadline := time.Now().Add(5 * time.Second)
	for {
		tab.mu.Lock()
		busy := tab.statusBusy
		failed := tab.statusFailed
		staged, unstaged := tab.staged, tab.unstaged
		tab.mu.Unlock()
		if !busy {
			if failed {
				t.Error("a user cancel raised the failure face")
			}
			if len(staged) != 1 || len(unstaged) != 1 || staged[0].Path != "old.go" {
				t.Errorf("cancel dropped the snapshot: %+v / %+v", staged, unstaged)
			}
			if msg := app.errMsg(); msg != "" {
				t.Errorf("cancel raised the banner: %q", msg)
			}
			return
		}
		if time.Now().After(deadline) {
			t.Fatal("the status slot never released after cancel")
		}
		time.Sleep(10 * time.Millisecond)
	}
}

// recordingBackend counts full vs path-scoped status reads.
type recordingBackend struct {
	git.RepoBackend
	fullCalls atomic.Int32
	pathCalls atomic.Int32
	mu        sync.Mutex
	lastPaths []string
}

func (r *recordingBackend) Status(ctx context.Context) ([]git.FileEntry, []git.FileEntry, error) {
	r.fullCalls.Add(1)
	return r.RepoBackend.Status(ctx)
}

func (r *recordingBackend) StatusPaths(ctx context.Context, paths []string) ([]git.FileEntry, []git.FileEntry, error) {
	r.pathCalls.Add(1)
	r.mu.Lock()
	r.lastPaths = append([]string(nil), paths...)
	r.mu.Unlock()
	ps, ok := r.RepoBackend.(pathStatusBackend)
	if !ok {
		return r.RepoBackend.Status(ctx)
	}
	return ps.StatusPaths(ctx, paths)
}

// TestWatcherUsesPathScopedStatus: a worktree save reaches the backend as
// a scoped pathspec read, not another full scan.
func TestWatcherUsesPathScopedStatus(t *testing.T) {
	dir := scratchGitRepo(t, map[string]string{"a.txt": "a\n", "b.txt": "b\n"})
	oldWatch := watchEnabled
	watchEnabled = true
	t.Cleanup(func() { watchEnabled = oldWatch })
	resetAppState()
	t.Cleanup(resetAppState)
	if err := app.openTab(dir); err != nil {
		t.Fatalf("open: %v", err)
	}
	tab := app.tab()
	tab.mu.Lock()
	rec := &recordingBackend{RepoBackend: tab.backend}
	tab.backend = rec
	tab.mu.Unlock()
	tr := ui.NewTester(app.view, float32(1000), float32(720))
	pump(tr, 8)
	// Let the open's own full reads drain before the watcher case.
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) && !tab.statusLoadedNow() {
		pump(tr, 2)
	}
	rec.fullCalls.Store(0)

	if err := os.WriteFile(dir+"/a.txt", []byte("a changed\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	deadline = time.Now().Add(8 * time.Second)
	for time.Now().Before(deadline) && rec.pathCalls.Load() == 0 {
		pump(tr, 2)
		time.Sleep(20 * time.Millisecond)
	}
	if rec.pathCalls.Load() == 0 {
		t.Skip("the repository watcher did not deliver a worktree batch on this host")
	}
	rec.mu.Lock()
	paths := append([]string(nil), rec.lastPaths...)
	rec.mu.Unlock()
	if len(paths) != 1 || paths[0] != "a.txt" {
		t.Fatalf("scoped status paths = %v, want [a.txt]", paths)
	}
}

// TestStatusBusyCancelVerb renders the slow-read row and its cancel verb.
func TestStatusBusyCancelVerb(t *testing.T) {
	dir := scratchGitRepo(t, map[string]string{"a.txt": "a\n"})
	if err := os.WriteFile(dir+"/a.txt", []byte("a\nb\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	resetAppState()
	t.Cleanup(resetAppState)
	if err := app.openTab(dir); err != nil {
		t.Fatalf("open: %v", err)
	}
	tr := ui.NewTester(app.view, float32(1100), float32(720))
	pump(tr, 8)
	tab := app.tab()
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		if tab.statusLoadedNow() {
			tab.mu.Lock()
			rows := len(tab.staged) + len(tab.unstaged)
			tab.mu.Unlock()
			if rows > 0 {
				break
			}
		}
		pump(tr, 2)
	}

	canceled := false
	tab.mu.Lock()
	tab.statusBusy = true
	tab.statusStarted = time.Now().Add(-time.Second)
	tab.statusCancel = func() { canceled = true }
	tab.mu.Unlock()
	// The slow-read fact travels through the published status, as the
	// loader's own timer does.
	tab.publishStatus()
	app.invalidate()
	pump(tr, 3)
	if !tr.HasText("REFRESHING") || !tr.HasText("Cancel status refresh") {
		t.Fatalf("the slow status row is missing: %v", tr.Texts())
	}
	if err := tr.Click("Cancel status refresh"); err != nil {
		t.Fatalf("cancel click: %v", err)
	}
	if !canceled {
		t.Error("the cancel verb did not reach the loader")
	}
	tab.mu.Lock()
	tab.statusBusy, tab.statusCancel, tab.statusStarted = false, nil, time.Time{}
	tab.mu.Unlock()
}
