package serow

// files_test.go covers the file tree, tabs, backend verbs and drops.

import (
	"context"
	"os/exec"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/editor"

	"github.com/antgroup/hugescm/internal/serow/files"
	"github.com/antgroup/hugescm/internal/serow/git"
	"github.com/antgroup/hugescm/modules/zeta/config"
)

// filesFixtureRepo builds the git fixture the flow tests walk: two
// expanding levels to a depth-3 file, known first lines, the empty
// file, the binary blob and the over-cap blob.
func filesFixtureRepo(t *testing.T) string {
	t.Helper()
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git not installed")
	}
	dir := t.TempDir()
	gitRun(t, dir, "init", "-q", "--initial-branch=main")
	gitRun(t, dir, "config", "user.name", "Tester")
	gitRun(t, dir, "config", "user.email", "tes***@example.com")
	files := map[string]string{
		"top.go":               "package top\n\n// root known line\n",
		"src/one.go":           "package one\n\n// the flow's known line\n",
		"src/inner/two.md":     "# deep file\n\nbody of it\n",
		"docs/book.md":         "# the docs tree\nline two\nline three\n",
		"empty.txt":            "",
		"assets/logo.bin":      "PNG\x00\x01\x02payload",
		"dir with space/s.txt": "spaced\n",
		// An extension with no lexer lands as plain lines with nil spans.
		"notes.blueprint": "opaque := {\n  odd, content\n}\n",
	}
	for name, body := range files {
		if err := writeWorktreeFile(dir+"/"+name, body); err != nil {
			t.Fatalf("write %s: %v", name, err)
		}
	}
	// The raster fixture is a real PNG the media loader decodes.
	if err := writeWorktreeFile(dir+"/assets/pixel.png", string(testPNG(t, 8, 6))); err != nil {
		t.Fatalf("write pixel.png: %v", err)
	}
	gitRun(t, dir, "add", "-A")
	gitRun(t, dir, "commit", "-q", "-m", "fixture")
	big := strings.Repeat("over the reader's cap line\n", int(git.MaxReaderBytes)/27+2)
	if err := writeWorktreeFile(dir+"/big.log", big); err != nil {
		t.Fatalf("write big: %v", err)
	}
	gitRun(t, dir, "add", "-A")
	gitRun(t, dir, "commit", "-q", "-m", "the over-cap one")
	return dir
}

// countBackend wraps a repoBackend and tallies the Files verbs, so the
// lazy contract (one call per opened directory) is measured, not
// assumed. Loader goroutines call through it — every counter atomic.
type countBackend struct {
	git.RepoBackend
	mu       sync.Mutex
	treeDirs int
	blobs    int
}

func (c *countBackend) TreeDir(ctx context.Context, dir string) ([]git.TreeEntry, error) {
	c.mu.Lock()
	c.treeDirs++
	c.mu.Unlock()
	return c.RepoBackend.TreeDir(ctx, dir)
}

func (c *countBackend) ReadBlob(ctx context.Context, path string, maxBytes int64) (git.Blob, error) {
	c.mu.Lock()
	c.blobs++
	c.mu.Unlock()
	return c.RepoBackend.ReadBlob(ctx, path, maxBytes)
}

func (c *countBackend) ReadBlobAt(ctx context.Context, rev, path string, maxBytes int64) (git.Blob, error) {
	c.mu.Lock()
	c.blobs++
	c.mu.Unlock()
	return c.RepoBackend.ReadBlobAt(ctx, rev, path, maxBytes)
}

func (c *countBackend) counts() (treeDirs, blobs int) {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.treeDirs, c.blobs
}

// openFilesFlow boots the fixture with the Files view showing, through
// the same boots the dump uses.
func openFilesFlow(t *testing.T) (tr *ui.Tester, tab *workspaceTab, counted *countBackend, dir string) {
	t.Helper()
	dir = filesFixtureRepo(t)
	resetAppState()
	tr = ui.NewTester(app.view, float32(1100), float32(720))
	tr.SetDark(true)
	if err := app.openTab(dir); err != nil {
		t.Fatalf("open: %v", err)
	}
	tab = app.tab()
	// The wrap happens before any Files load, so every verb counts —
	// under mu, the same lock the loaders read t.backend through (the
	// openTab loaders are already running at this point).
	tab.mu.Lock()
	counted = &countBackend{RepoBackend: tab.backend}
	tab.backend = counted
	tab.mu.Unlock()
	// The fixture lives in a t.TempDir; close the tab's backend before
	// that removal runs, or the backend's late writes race the cleanup.
	t.Cleanup(resetAppState)
	tab.viewSel = viewFiles
	app.invalidate()
	pump(tr, 6)
	return tr, tab, counted, dir
}

// waitTreeListing pumps until one directory's listing lands.
func waitTreeListing(t *testing.T, tr *ui.Tester, tab *workspaceTab, dir string) []git.TreeEntry {
	t.Helper()
	deadline := time.Now().Add(slowWait(8 * time.Second))
	for time.Now().Before(deadline) {
		rows, loaded, _, failed := tab.treeListing(dir)
		if failed {
			t.Fatalf("TreeDir %q failed: the banner carries the reason", dir)
		}
		if loaded {
			pump(tr, 2)
			return rows
		}
		pump(tr, 2)
	}
	t.Fatalf("TreeDir %q never landed", dir)
	return nil
}

// waitReaderDoc pumps until the reader's doc lands for path.
func waitReaderDoc(t *testing.T, tr *ui.Tester, tab *workspaceTab, path string) *files.Doc {
	t.Helper()
	deadline := time.Now().Add(slowWait(8 * time.Second))
	for time.Now().Before(deadline) {
		tab.mu.Lock()
		doc, key := tab.readerDoc, tab.readerKey
		tab.mu.Unlock()
		if doc != nil && doc.Path == path && strings.HasSuffix(key, "\x00"+path) {
			pump(tr, 2)
			return doc
		}
		pump(tr, 2)
	}
	t.Fatalf("the reader never landed %q", path)
	return nil
}

// commitFilesFixture lays the matrix's committed shape down and commits
// it: two nested dirs, a CJK-with-space subdir, an empty file, a
// NUL-carrying binary blob, and a known first line. git fixtures go
// through the CLI, zeta ones through the in-process worktree — the
// caller owns the commit closure.
func commitFilesFixture(t *testing.T, dir string, commit func(msg string)) map[string]string {
	t.Helper()
	files := map[string]string{
		"top.go":                "package top\n\n// first known line\nfunc top() {}\n",
		"src/main.go":           "package main\n\n// the tree body's known line\nfunc main() {}\n",
		"docs/book.md":          "# the spec\n",
		"docs/deep/nested.txt":  "nested content\n",
		"src/日本語 dir/nihon.txt": "にほんご\n",
		"dir with space/s.txt":  "spaced\n",
		"empty.txt":             "",
		"assets/assets.bin":     "text\x00suffix", // the NUL marks it binary
		"日本語/seen.md":           "cjk at the root\n",
	}
	for name, body := range files {
		if err := writeWorktreeFile(dir+"/"+name, body); err != nil {
			t.Fatalf("write %s: %v", name, err)
		}
	}
	commit("fixture commit")
	return files
}

// filesBackendMatrix walks the verb contract. dir() re-reads the
// worktree path for the second commit's big blob; commitBig() lands it.
func filesBackendMatrix(t *testing.T, b git.RepoBackend, dir func() string, commitBig func()) {
	t.Helper()

	// TreeHead: the hash name, stable across calls.
	head, err := b.TreeHead(context.Background())
	if err != nil || len(head) < 7 {
		t.Fatalf("TreeHead = %q, %v", head, err)
	}
	head2, err := b.TreeHead(context.Background())
	if err != nil || head2 != head {
		t.Errorf("TreeHead unstable: %q vs %q (%v)", head, head2, err)
	}

	right := func(name, body string) {
		t.Helper()
		blob, err := b.ReadBlob(context.Background(), name, git.MaxReaderBytes)
		if err != nil || blob.Binary || blob.Truncated {
			t.Fatalf("ReadBlob %s = %v/%v/%v, %v", name, blob.Binary, blob.Truncated, blob.Size, err)
		}
		if string(blob.Content) != body {
			t.Errorf("ReadBlob %s = %q, want %q", name, blob.Content, body)
		}
		if blob.Size != int64(len(body)) {
			t.Errorf("ReadBlob %s size = %d, want %d", name, blob.Size, len(body))
		}
	}
	topGo := "package top\n\n// first known line\nfunc top() {}\n"
	right("top.go", topGo)
	right("src/main.go", "package main\n\n// the tree body's known line\nfunc main() {}\n")
	right("src/日本語 dir/nihon.txt", "にほんご\n")
	right("dir with space/s.txt", "spaced\n")
	// The empty file: zero bytes, zero size, neither binary nor cut.
	right("empty.txt", "")

	// Root listing: dirs first, then name-sorted files.
	root, err := b.TreeDir(context.Background(), "")
	if err != nil {
		t.Fatalf("TreeDir root: %v", err)
	}
	if len(root) != 7 {
		t.Fatalf("root = %d rows, want 7: %+v", len(root), root)
	}
	wantDirs := []string{"assets", "dir with space", "docs", "src", "日本語"}
	for i, w := range wantDirs {
		if !root[i].Dir || root[i].Name != w {
			t.Errorf("root dir row %d = %+v, want dir %q", i, root[i], w)
		}
	}
	if root[5].Dir || root[5].Name != "empty.txt" || root[6].Name != "top.go" {
		t.Errorf("root file rows = %+v / %+v, want empty.txt then top.go", root[5], root[6])
	}

	// One level down: the CJK-with-space subdir's own name survives.
	// Dirs lead: 日本語 dir, then the file.
	src, err := b.TreeDir(context.Background(), "src")
	if err != nil || len(src) != 2 || src[0].Name != "日本語 dir" || !src[0].Dir ||
		src[1].Name != "main.go" || src[1].Dir {
		t.Fatalf("TreeDir src = %+v, %v (want 日本語 dir then main.go)", src, err)
	}
	deep, err := b.TreeDir(context.Background(), "docs/deep")
	if err != nil || len(deep) != 1 || deep[0].Name != "nested.txt" {
		t.Fatalf("TreeDir docs/deep = %+v, %v", deep, err)
	}

	// Lazy: a per-dir call answers one directory, never a recurrence —
	// root, then the dirs one level down, all answered independently.
	root2, err := b.TreeDir(context.Background(), "")
	if err != nil || len(root2) != len(root) {
		t.Fatalf("TreeDir root again = %d rows, %v", len(root2), err)
	}
	subs := 0
	for _, e := range root2 {
		if !e.Dir {
			continue
		}
		rows, err := b.TreeDir(context.Background(), e.Name)
		if err != nil {
			t.Errorf("TreeDir %s: %v", e.Name, err)
			continue
		}
		subs += len(rows)
	}
	if subs < 5 {
		t.Errorf("the per-dir walk found %d rows across root's dirs", subs)
	}

	// The binary blob: content nil, binary true, true size.
	blob, err := b.ReadBlob(context.Background(), "assets/assets.bin", git.MaxReaderBytes)
	if err != nil || !blob.Binary || blob.Truncated {
		t.Fatalf("ReadBlob binary = %v/%v/%v, %v", blob.Content != nil, blob.Binary, blob.Truncated, err)
	}
	if blob.Content != nil {
		t.Errorf("a binary blob must not carry content (%d bytes)", len(blob.Content))
	}
	if blob.Size != int64(len("text\x00suffix")) {
		t.Errorf("binary size = %d, want %d", blob.Size, len("text\x00suffix"))
	}

	// Exactly at the cap: whole content, no truncation.
	blob, err = b.ReadBlob(context.Background(), "top.go", int64(len(topGo)))
	if err != nil || blob.Truncated || blob.Size != int64(len(blob.Content)) || blob.Content == nil {
		t.Errorf("ReadBlob at-cap = truncated %v, %v", blob.Truncated, err)
	}
	// One byte under: nil content, truncated true, the real size.
	over := int64(len(topGo)) - 1
	blob, err = b.ReadBlob(context.Background(), "top.go", over)
	if err != nil || !blob.Truncated || blob.Content != nil || blob.Size != int64(len(topGo)) {
		t.Errorf("ReadBlob over-cap = %d bytes, truncated %v, size %d, %v",
			len(blob.Content), blob.Truncated, blob.Size, err)
	}

	// Unknown dir, file-as-dir, unknown file, and the directory read.
	if rows, err := b.TreeDir(context.Background(), "nosuchdir"); err == nil {
		t.Errorf("TreeDir unknown dir = %+v, want error", rows)
	}
	if rows, err := b.TreeDir(context.Background(), "top.go"); err == nil {
		t.Errorf("TreeDir file-as-dir = %+v, want error", rows)
	}
	if blob, err := b.ReadBlob(context.Background(), "nosuchfile.txt", git.MaxReaderBytes); err == nil || blob.Content != nil {
		t.Errorf("ReadBlob unknown path = %v, %v; want error", blob.Content != nil, err)
	}
	if blob, err := b.ReadBlob(context.Background(), "src", git.MaxReaderBytes); err == nil || blob.Content != nil {
		t.Errorf("ReadBlob of a dir = %v, %v; want error", blob.Content != nil, err)
	}

	// A big blob lands truncated with ZERO content and the true size —
	// the second commit puts it where HEAD's tree names it.
	big := make([]byte, git.MaxReaderBytes+1024)
	for i := range big {
		big[i] = byte('a' + i%26)
	}
	if err := writeWorktreeFile(dir()+"/big.log", string(big)); err != nil {
		t.Fatalf("write big file: %v", err)
	}
	commitBig()
	blob, err = b.ReadBlob(context.Background(), "big.log", git.MaxReaderBytes)
	if err != nil || !blob.Truncated || blob.Content != nil || blob.Size != int64(len(big)) {
		t.Errorf("ReadBlob big = %d bytes, truncated %v, size %d, %v",
			len(blob.Content), blob.Truncated, blob.Size, err)
	}
}

// commitFilesZeta stages every fixture path explicitly (CommitAll's
// All:true only sweeps TRACKED modifications; the fixture's files are
// all additions) and commits the index.
func commitFilesZeta(t *testing.T, dir, msg string) {
	t.Helper()
	b, err := git.OpenZetaBackend(dir)
	if err != nil {
		t.Fatalf("open probe: %v", err)
	}
	defer b.Close()
	for _, name := range []string{
		"top.go", "src/main.go", "docs/book.md", "docs/deep/nested.txt",
		"src/日本語 dir/nihon.txt", "dir with space/s.txt", "empty.txt",
		"assets/assets.bin", "日本語/seen.md",
	} {
		if err := b.Stage(context.Background(), name); err != nil {
			t.Fatalf("stage %s: %v", name, err)
		}
	}
	if err := b.CommitStaged(context.Background(), msg); err != nil {
		t.Fatalf("commit: %v", err)
	}
}

// commitZetaPath stages one path and commits it, the second-commit
// helper the big-blob branch rides.
func commitZetaPath(t *testing.T, dir, name string) {
	t.Helper()
	b, err := git.OpenZetaBackend(dir)
	if err != nil {
		t.Fatalf("open probe: %v", err)
	}
	defer b.Close()
	if err := b.Stage(context.Background(), name); err != nil {
		t.Fatalf("stage %s: %v", name, err)
	}
	if err := b.CommitStaged(context.Background(), "the big one"); err != nil {
		t.Fatalf("commit %s: %v", name, err)
	}
}

func bytesWithNUL() []byte { return []byte("a\x00b") }

// appendZetaSparse writes the sparse dirs into the repository's zeta
// config through the module's own encoder — the same file Open reads
// Core.SparseDirs back from, so a reopen sees the marks.
func appendZetaSparse(t *testing.T, dir string, kept []string) {
	t.Helper()
	zetaDir := dir + "/.zeta"
	var cfg config.Config
	if err := config.LoadConfigFile(zetaDir+"/zeta.toml", &cfg); err != nil {
		t.Fatalf("load zeta.toml: %v", err)
	}
	cfg.Core.SparseDirs = config.StringArray(kept)
	if err := config.Encode(zetaDir, &cfg); err != nil {
		t.Fatalf("encode zeta.toml: %v", err)
	}
}

// activeReaderState is the reader editor state the main area's face
// actually binds: the active code tab's own (the per-tab states), or
// the tab-level single one when no code tab holds the face (the
// fallback). The reader faces' assertions ride it — the state moved
// with the face, L1a step 3.
func activeReaderState(tab *workspaceTab) *editor.State {
	if ft := tab.activeFileTab(); ft != nil && ft.kind == fileCode {
		return ft.ed
	}
	return tab.readerEditor
}

// openTabFlow boots the files fixture with the Files view showing.
func openTabFlow(t *testing.T) (*ui.Tester, *workspaceTab, string) {
	t.Helper()
	dir := filesFixtureRepo(t)
	resetAppState()
	tr := ui.NewTester(app.view, float32(1100), float32(720))
	tr.SetDark(true)
	if err := app.openTab(dir); err != nil {
		t.Fatalf("open: %v", err)
	}
	tab := app.tab()
	t.Cleanup(resetAppState)
	tab.viewSel = viewFiles
	app.invalidate()
	pump(tr, 6)
	return tr, tab, dir
}
