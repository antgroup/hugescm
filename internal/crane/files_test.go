package crane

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

	"github.com/antgroup/hugescm/modules/zeta/config"
	"github.com/antgroup/hugescm/pkg/zeta"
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
	big := strings.Repeat("over the reader's cap line\n", int(maxReaderBytes)/27+2)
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
	repoBackend
	mu       sync.Mutex
	treeDirs int
	blobs    int
}

func (c *countBackend) TreeDir(ctx context.Context, dir string) ([]treeEntry, error) {
	c.mu.Lock()
	c.treeDirs++
	c.mu.Unlock()
	return c.repoBackend.TreeDir(ctx, dir)
}

func (c *countBackend) ReadBlob(ctx context.Context, path string, maxBytes int64) ([]byte, bool, bool, int64, error) {
	c.mu.Lock()
	c.blobs++
	c.mu.Unlock()
	return c.repoBackend.ReadBlob(ctx, path, maxBytes)
}

func (c *countBackend) ReadBlobAt(ctx context.Context, rev, path string, maxBytes int64) ([]byte, bool, bool, bool, int64, error) {
	c.mu.Lock()
	c.blobs++
	c.mu.Unlock()
	return c.repoBackend.ReadBlobAt(ctx, rev, path, maxBytes)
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
	tr = ui.NewTester(app.view, 1100, 720)
	tr.SetDark(true)
	if err := app.openTab(dir); err != nil {
		t.Fatalf("open: %v", err)
	}
	tab = app.tab()
	// The wrap happens before any Files load, so every verb counts —
	// under mu, the same lock the loaders read t.backend through (the
	// openTab loaders are already running at this point).
	tab.mu.Lock()
	counted = &countBackend{repoBackend: tab.backend}
	tab.backend = counted
	tab.mu.Unlock()
	// The fixture lives in a t.TempDir; close the tab's backend before
	// that removal runs, or the backend's late writes race the cleanup.
	t.Cleanup(resetAppState)
	tab.viewSel = viewFiles
	pump(tr, 6)
	return tr, tab, counted, dir
}

// waitTreeListing pumps until one directory's listing lands.
func waitTreeListing(t *testing.T, tr *ui.Tester, tab *workspaceTab, dir string) []treeEntry {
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
func waitReaderDoc(t *testing.T, tr *ui.Tester, tab *workspaceTab, path string) *readerDoc {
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

// TestCommitClearsFilesCaches checks a commit drops the Files caches.
func TestCommitClearsFilesCaches(t *testing.T) {
	tr, tab, _, dir := openFilesFlow(t)
	waitTreeListing(t, tr, tab, "")

	// The reader lands on top.go at the old head.
	tab.mu.Lock()
	tab.selPath = "top.go"
	tab.mu.Unlock()
	oldDoc := waitReaderDoc(t, tr, tab, "top.go")
	tab.mu.Lock()
	oldHead := tab.treeHead
	tab.mu.Unlock()
	if oldDoc == nil || oldHead == "" {
		t.Fatalf("the old reader doc / head never landed")
	}
	if got := strings.Join(oldDoc.Lines, ""); !strings.Contains(got, "// root known line") {
		t.Fatalf("the old doc's first read is wrong: %q", got)
	}

	// Edit the same file, stage it, commit from the app: HEAD moves.
	if err := writeWorktreeFile(dir+"/top.go", "package top\n\n// the committed line\n"); err != nil {
		t.Fatalf("write top.go: %v", err)
	}
	var b repoBackend
	tab.mu.Lock()
	b = tab.backend
	tab.mu.Unlock()
	if err := b.Stage(context.Background(), "top.go"); err != nil {
		t.Fatalf("stage: %v", err)
	}
	tab.commitStaged("the cache clear one")

	// The refresh re-aims: the caches clear, the head probe re-lands on
	// the new commit, and the reader's doc re-reads to the new text.
	tab.mu.Lock()
	hadLanded := tab.treeIndex != nil
	tab.mu.Unlock()
	if hadLanded {
		t.Fatal("after commit: the tree index stood — the caches did not clear")
	}
	// The old head stays while the re-probe runs so the editor face does
	// not blink; the probe must land the new commit next.
	deadline := time.Now().Add(slowWait(8 * time.Second))
	for {
		tab.mu.Lock()
		head, ix := tab.treeHead, tab.treeIndex
		tab.mu.Unlock()
		var n int
		if ix != nil {
			if rows, ok := ix.Entries(""); ok {
				n = len(rows)
			}
		}
		if head != "" && head != oldHead && n > 0 {
			break
		}
		pump(tr, 2)
		if time.Now().After(deadline) {
			t.Fatalf("the root listing never re-landed at the new head")
		}
	}
	doc := waitReaderDoc(t, tr, tab, "top.go")
	if got := strings.Join(doc.Lines, ""); strings.Contains(got, "// root known line") {
		t.Errorf("the reader re-served the pre-commit text: %q", got)
	}
	if !strings.Contains(strings.Join(doc.Lines, ""), "// the committed line") {
		t.Errorf("the reader's doc is not the committed content: %q", strings.Join(doc.Lines, ""))
	}
}

// TestFilesTreeFlow walks the tree with real clicks and lazy loads.
func TestFilesTreeFlow(t *testing.T) {
	tr, tab, counted, _ := openFilesFlow(t)

	if !tr.HasText("top.go") {
		t.Fatalf("the tree never listed the root: %v", tr.Texts())
	}
	// The depth-3 walk through real clicks.
	if err := tr.Click("src"); err != nil {
		t.Fatalf("src row click: %v (texts %v)", err, tr.Texts())
	}
	waitTreeListing(t, tr, tab, "src")
	if !tr.HasText("one.go") {
		t.Fatalf("the src listing never showed: %v", tr.Texts())
	}
	if err := tr.Click("inner"); err != nil {
		t.Fatalf("inner row click: %v (texts %v)", err, tr.Texts())
	}
	waitTreeListing(t, tr, tab, "src/inner")
	if err := tr.Click("two.md"); err != nil {
		t.Fatalf("file row click: %v (texts %v)", err, tr.Texts())
	}
	if doc := waitReaderDoc(t, tr, tab, "src/inner/two.md"); doc == nil ||
		len(doc.Lines) != 3 || doc.Lines[0] != "# deep file" {
		t.Fatalf("reader doc = %+v", doc)
	}
	pump(tr, 2)
	// A markdown file opens a source and preview pair.
	if ft := tab.activeFileTab(); ft == nil || ft.kind != fileCode || ft.ed == nil ||
		!strings.Contains(ft.ed.Buffer.String(), "body of it") {
		t.Errorf("the source tab never held the file's text: %v", ft)
	}
	// The working-tree index answers every opening from one disk walk:
	// no backend TreeDir call is needed.
	dirs, blobs := counted.counts()
	if dirs != 0 {
		t.Errorf("the worktree tree rode %d TreeDir calls, want 0", dirs)
	}
	// The worktree-first read costs two reads: worktree and HEAD.
	if blobs != 2 {
		t.Errorf("the file read rode %d ReadBlob calls, want 2 (worktree + HEAD sides)", blobs)
	}
	// The chevron rides the row as an ICON now (the text arrow retired
	// with the icon roundup — invisible to a text scan), so the open
	// state's observable is its consequence: the child surfaced.
	if !tr.HasText("two.md") {
		t.Errorf("no child surfaced under the open dir: %v", tr.Texts())
	}
	// A repeat click of the same file is a cache hit — nothing re-reads.
	if err := tr.Click("two.md"); err != nil {
		t.Fatalf("second pick click: %v", err)
	}
	pump(tr, 4)
	_, blobs2 := counted.counts()
	if blobs2 != 2 {
		t.Errorf("a repeat pick re-read the blob (%d calls)", blobs2)
	}

	// The reader's pick survived a view switch; switching back shows it.
	tab.viewSel = viewChanges
	pump(tr, 2)
	tab.viewSel = viewFiles
	pump(tr, 2)
	if tab.selPath != "src/inner/two.md" {
		t.Errorf("the pick did not survive the round trip: %q", tab.selPath)
	}
	if ft := tab.activeFileTab(); ft == nil || ft.ed == nil ||
		!strings.Contains(ft.ed.Buffer.String(), "body of it") {
		t.Errorf("switching back lost the source tab's text: %v", ft)
	}

	// refreshAll clears caches but keeps the user's spot.
	tab.refreshAll()
	tab.mu.Lock()
	cleared := tab.treeIndex == nil && tab.treeDocs == nil && tab.readerDoc == nil
	tab.mu.Unlock()
	if !cleared {
		t.Errorf("refreshAll left the Files caches standing")
	}
	if tab.selPath == "" {
		t.Errorf("refreshAll dropped the pick")
	}
	pump(tr, 8)
	waitTreeListing(t, tr, tab, "")
	waitReaderDoc(t, tr, tab, "src/inner/two.md")
	if tab.selPath != "src/inner/two.md" {
		t.Errorf("the pick moved under the refresh: %q", tab.selPath)
	}
}

// TestFilesReaderGuards walks the three cover states through real
// picks: the over-cap blob (nil content + banner), the binary blob,
// and the empty file.
func TestFilesReaderGuards(t *testing.T) {
	tr, tab, _, _ := openFilesFlow(t)

	// Over the cap only the banner lands, never a tail.
	tab.mu.Lock()
	tab.selPath = "big.log"
	tab.mu.Unlock()
	pump(tr, 2)
	doc := waitReaderDoc(t, tr, tab, "big.log")
	if !doc.Truncated || doc.Binary || len(doc.Lines) != 0 {
		t.Fatalf("over-cap doc = %+v, want truncated with no lines", doc)
	}
	if doc.Size <= maxReaderBytes {
		t.Errorf("over-cap doc's size = %d, want > cap", doc.Size)
	}
	pump(tr, 2)
	if !tr.HasText("too large to display") || !tr.HasText("Showing files up to 10 MB") {
		t.Errorf("the truncation banner never showed: %v", tr.Texts())
	}

	// A binary shows the hex face instead of the banner.
	tab.mu.Lock()
	tab.selPath = "assets/logo.bin"
	tab.mu.Unlock()
	pump(tr, 2)
	doc = waitReaderDoc(t, tr, tab, "assets/logo.bin")
	if !doc.Binary || doc.Lines != nil || doc.Media != mediaHex {
		t.Errorf("binary doc = %+v", doc)
	}
	if !strings.HasPrefix(doc.HexText, "00000000  50 4e 47 00 01 02 70 61  79 6c 6f 61 64") {
		t.Errorf("binary dump = %q", doc.HexText)
	}
	pump(tr, 2)
	// The dump lives in the editor buffer (the editor paints its own
	// text; HasText cannot see it), and the old banner is gone.
	tab.mu.Lock()
	ed := tab.readerEditor
	tab.mu.Unlock()
	if ed == nil || !strings.HasPrefix(ed.Buffer.String(), "00000000") {
		t.Errorf("the hex editor never built the dump: %+v", ed)
	}
	if tr.HasText("Binary file") {
		t.Errorf("the binary banner survived the hex face: %v", tr.Texts())
	}

	// An image shows the decoded bitmap, not a text body.
	tab.mu.Lock()
	tab.selPath = "assets/pixel.png"
	tab.mu.Unlock()
	pump(tr, 2)
	doc = waitReaderDoc(t, tr, tab, "assets/pixel.png")
	if doc.Media != mediaImage || doc.Img == nil || doc.ImgW != 8 || doc.ImgH != 6 {
		t.Fatalf("image doc = media %d img %v %dx%d", doc.Media, doc.Img != nil, doc.ImgW, doc.ImgH)
	}
	if doc.HexText != "" || doc.Note != "" {
		t.Errorf("image kept a fallback: text %q note %q", doc.HexText, doc.Note)
	}
	pump(tr, 2)

	// Empty file: no lines, the faint dash row.
	tab.mu.Lock()
	tab.selPath = "empty.txt"
	tab.mu.Unlock()
	pump(tr, 2)
	doc = waitReaderDoc(t, tr, tab, "empty.txt")
	if doc.Binary || doc.Truncated || doc.Size != 0 || len(doc.Lines) != 0 {
		t.Errorf("empty doc = %+v", doc)
	}
	pump(tr, 4)
	// The editable face gives an empty file a real editor.
	if !tr.HasText("Code editor") {
		t.Errorf("the empty file's editable face never showed: %v", tr.Texts())
	}

	// A text file after the guards still opens in the editor.
	tab.mu.Lock()
	tab.selPath = "top.go"
	tab.mu.Unlock()
	waitReaderDoc(t, tr, tab, "top.go")
	pump(tr, 2)
	if st := tab.readerEditor; st == nil || !strings.Contains(st.Buffer.String(), "root known line") {
		t.Errorf("the reader took the guards personally: editor state %v", st != nil)
	}
}

// TestMidPathUndo pins the header path's mid-trim: long paths keep
// their first and last segments (acceptance 2), short ones pass whole.
func TestMidPathUndo(t *testing.T) {
	long := "src/日本語 dir/deep/a/b/nihon-file-with-a-very-long-name.go"
	got := midPath(long, 30)
	if !strings.HasPrefix(got, "src/") || !strings.HasSuffix(got, "name.go") ||
		!strings.Contains(got, "…") {
		t.Errorf("midPath = %q, want first+last segments around an ellipsis", got)
	}
	if short := midPath("src/main.go", 200); short != "src/main.go" {
		t.Errorf("midPath of a short path = %q", short)
	}
	// Two-segment paths fold without losing either side.
	if got := midPath("a/b.go", 4); got != "a/…/b.go" {
		t.Errorf("midPath two-seg = %q", got)
	}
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
func filesBackendMatrix(t *testing.T, b repoBackend, dir func() string, commitBig func()) {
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
		content, binary, truncated, fullSize, err := b.ReadBlob(context.Background(), name, maxReaderBytes)
		if err != nil || binary || truncated {
			t.Fatalf("ReadBlob %s = %v/%v/%v, %v", name, binary, truncated, fullSize, err)
		}
		if string(content) != body {
			t.Errorf("ReadBlob %s = %q, want %q", name, content, body)
		}
		if fullSize != int64(len(body)) {
			t.Errorf("ReadBlob %s size = %d, want %d", name, fullSize, len(body))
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
	content, binary, truncated, fullSize, err := b.ReadBlob(context.Background(), "assets/assets.bin", maxReaderBytes)
	if err != nil || !binary || truncated {
		t.Fatalf("ReadBlob binary = %v/%v/%v, %v", content != nil, binary, truncated, err)
	}
	if content != nil {
		t.Errorf("a binary blob must not carry content (%d bytes)", len(content))
	}
	if fullSize != int64(len("text\x00suffix")) {
		t.Errorf("binary size = %d, want %d", fullSize, len("text\x00suffix"))
	}

	// Exactly at the cap: whole content, no truncation.
	content, _, truncated, fullSize, err = b.ReadBlob(context.Background(), "top.go", int64(len(topGo)))
	if err != nil || truncated || fullSize != int64(len(content)) || content == nil {
		t.Errorf("ReadBlob at-cap = truncated %v, %v", truncated, err)
	}
	// One byte under: nil content, truncated true, the real size.
	over := int64(len(topGo)) - 1
	content, _, truncated, fullSize, err = b.ReadBlob(context.Background(), "top.go", over)
	if err != nil || !truncated || content != nil || fullSize != int64(len(topGo)) {
		t.Errorf("ReadBlob over-cap = %d bytes, truncated %v, size %d, %v",
			len(content), truncated, fullSize, err)
	}

	// Unknown dir, file-as-dir, unknown file, and the directory read.
	if rows, err := b.TreeDir(context.Background(), "nosuchdir"); err == nil {
		t.Errorf("TreeDir unknown dir = %+v, want error", rows)
	}
	if rows, err := b.TreeDir(context.Background(), "top.go"); err == nil {
		t.Errorf("TreeDir file-as-dir = %+v, want error", rows)
	}
	if content, _, _, _, err := b.ReadBlob(context.Background(), "nosuchfile.txt", maxReaderBytes); err == nil || content != nil {
		t.Errorf("ReadBlob unknown path = %v, %v; want error", content != nil, err)
	}
	if content, _, _, _, err := b.ReadBlob(context.Background(), "src", maxReaderBytes); err == nil || content != nil {
		t.Errorf("ReadBlob of a dir = %v, %v; want error", content != nil, err)
	}

	// A big blob lands truncated with ZERO content and the true size —
	// the second commit puts it where HEAD's tree names it.
	big := make([]byte, maxReaderBytes+1024)
	for i := range big {
		big[i] = byte('a' + i%26)
	}
	if err := writeWorktreeFile(dir()+"/big.log", string(big)); err != nil {
		t.Fatalf("write big file: %v", err)
	}
	commitBig()
	content, _, truncated, fullSize, err = b.ReadBlob(context.Background(), "big.log", maxReaderBytes)
	if err != nil || !truncated || content != nil || fullSize != int64(len(big)) {
		t.Errorf("ReadBlob big = %d bytes, truncated %v, size %d, %v",
			len(content), truncated, fullSize, err)
	}
}

func TestFilesVerbsGit(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git not installed")
	}
	dir := t.TempDir()
	gitRun(t, dir, "init", "-q", "--initial-branch=main")
	gitRun(t, dir, "config", "user.name", "Tester")
	gitRun(t, dir, "config", "user.email", "tes***@example.com")
	commitFilesFixture(t, dir, func(msg string) {
		gitRun(t, dir, "add", "-A")
		gitRun(t, dir, "commit", "-q", "-m", msg)
	})
	b, err := openGitBackend(dir)
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	defer b.Close()
	filesBackendMatrix(t, b, func() string { return dir }, func() {
		gitRun(t, dir, "add", "-A")
		gitRun(t, dir, "commit", "-q", "-m", "the big one")
	})
}

// commitFilesZeta stages every fixture path explicitly (CommitAll's
// All:true only sweeps TRACKED modifications; the fixture's files are
// all additions) and commits the index.
func commitFilesZeta(t *testing.T, dir, msg string) {
	t.Helper()
	b, err := openZetaBackend(dir)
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
	b, err := openZetaBackend(dir)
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

func TestFilesVerbsZeta(t *testing.T) {
	t.Setenv(zeta.ENV_ZETA_AUTHOR_NAME, "Tester")
	t.Setenv(zeta.ENV_ZETA_AUTHOR_EMAIL, "tes***@example.com")
	dir := newTestRepo(t)
	commitFilesFixture(t, dir, func(msg string) {
		commitFilesZeta(t, dir, msg)
	})
	b, err := openZetaBackend(dir)
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	defer b.Close()
	filesBackendMatrix(t, b, func() string { return dir }, func() {
		commitZetaPath(t, dir, "big.log")
	})
}

func TestFilesVerbsUnborn(t *testing.T) {
	// git side: an init'd repo with no commit.
	if _, err := exec.LookPath("git"); err == nil {
		dir := t.TempDir()
		gitRun(t, dir, "init", "-q", "--initial-branch=main")
		b, err := openGitBackend(dir)
		if err != nil {
			t.Fatalf("open: %v", err)
		}
		defer b.Close()
		rows, err := b.TreeDir(context.Background(), "")
		if err != nil || len(rows) != 0 {
			t.Errorf("git unborn TreeDir = %d rows, %v; want empty, nil", len(rows), err)
		}
		if head, err := b.TreeHead(context.Background()); err == nil || head != "" {
			t.Errorf("git unborn TreeHead = %q, %v; want error", head, err)
		}
		if _, _, _, _, err := b.ReadBlob(context.Background(), "x.txt", maxReaderBytes); err == nil {
			t.Errorf("git unborn ReadBlob: want error")
		}
	}
	// zeta side: the same unborn shape.
	t.Setenv(zeta.ENV_ZETA_AUTHOR_NAME, "Tester")
	t.Setenv(zeta.ENV_ZETA_AUTHOR_EMAIL, "tes***@example.com")
	dir := newTestRepo(t)
	b, err := openZetaBackend(dir)
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	defer b.Close()
	rows, err := b.TreeDir(context.Background(), "")
	if err != nil || len(rows) != 0 {
		t.Errorf("zeta unborn TreeDir = %d rows, %v; want empty, nil", len(rows), err)
	}
	if head, err := b.TreeHead(context.Background()); err == nil || head != "" {
		t.Errorf("zeta unborn TreeHead = %q, %v; want error", head, err)
	}
	if _, _, _, _, err := b.ReadBlob(context.Background(), "x.txt", maxReaderBytes); err == nil {
		t.Errorf("zeta unborn ReadBlob: want error")
	}
}

// TestFilesVerbsSparse pins the zeta sparse mark only (the git backend
// documents Sparse as its capability gap): a SparseDirs-carrying repo
// marks the kept dirs' rows normal and everything outside it sparse —
// with the two boundary shapes the matcher parity demands: a kept
// "src" does NOT swallow a "src-tauri/" sibling, and a kept nested
// "docs/deep" keeps its ancestor "docs" and that ancestor's direct
// files (isSparseMatch walks the parent, slash-boundaried).
func TestFilesVerbsSparse(t *testing.T) {
	t.Setenv(zeta.ENV_ZETA_AUTHOR_NAME, "Tester")
	t.Setenv(zeta.ENV_ZETA_AUTHOR_EMAIL, "tes***@example.com")
	dir := newTestRepo(t)
	commitFilesFixture(t, dir, func(msg string) {
		commitFilesZeta(t, dir, msg)
	})
	// The boundary shapes land in the HEAD tree first: a prefix-colliding
	// sibling dir, and a second file directly inside the deep-kept dir's
	// ancestor.
	if err := writeWorktreeFile(dir+"/src-tauri/lib.rs", "fn boundary() {}\n"); err != nil {
		t.Fatalf("write src-tauri/lib.rs: %v", err)
	}
	if err := writeWorktreeFile(dir+"/docs/top.txt", "top of docs\n"); err != nil {
		t.Fatalf("write docs/top.txt: %v", err)
	}
	commitZetaPath(t, dir, "src-tauri/lib.rs")
	commitZetaPath(t, dir, "docs/top.txt")
	// The sparse marker rides the on-disk core config (`sparse`,
	// modules/zeta/config's Core.SparseDirs) — write it and reopen.
	appendZetaSparse(t, dir, []string{"src", "docs"})
	b, err := openZetaBackend(dir)
	if err != nil {
		t.Fatalf("reopen: %v", err)
	}
	root, err := b.TreeDir(context.Background(), "")
	if err != nil {
		t.Fatalf("TreeDir: %v", err)
	}
	sparse, kept := 0, 0
	for _, e := range root {
		switch e.Name {
		case "src", "docs":
			if e.Sparse {
				t.Errorf("kept dir %q marked sparse", e.Name)
			}
			kept++
		case "assets", "dir with space", "日本語", "src-tauri":
			if !e.Sparse {
				t.Errorf("excluded dir %q not marked sparse (prefix sweep)", e.Name)
			}
			sparse++
		}
	}
	if kept != 2 || sparse != 4 {
		t.Errorf("sparse marks: kept %d (want 2), sparse %d (want 4): %+v", kept, sparse, root)
	}
	// Paths deeper than the kept dir keep their include.
	src, err := b.TreeDir(context.Background(), "src")
	if err != nil {
		t.Fatalf("TreeDir src: %v", err)
	}
	for _, e := range src {
		if e.Sparse {
			t.Errorf("row under the kept dir marked sparse: %+v", e)
		}
	}
	// The nested-prefix case: "docs/deep" kept alone — the ancestor
	// "docs" (clean at the root), that ancestor's direct files, and the
	// kept dir's own row stay unmarked, while "src-tauri"'s file under
	// its OWN name marks sparse ("src" the kept dir does not reach it).
	appendZetaSparse(t, dir, []string{"src", "docs/deep"})
	b2, err := openZetaBackend(dir)
	if err != nil {
		t.Fatalf("reopen nested: %v", err)
	}
	defer b2.Close()
	root2, err := b2.TreeDir(context.Background(), "")
	if err != nil {
		t.Fatalf("TreeDir nested root: %v", err)
	}
	for _, e := range root2 {
		if e.Name == "docs" && e.Sparse {
			t.Errorf("ancestor of the kept dir marked sparse: %+v", e)
		}
	}
	docs, err := b2.TreeDir(context.Background(), "docs")
	if err != nil {
		t.Fatalf("TreeDir docs: %v", err)
	}
	for _, e := range docs {
		if e.Sparse {
			t.Errorf("sibling of the nested kept dir marked sparse: %+v", e)
		}
	}
	tauri, err := b2.TreeDir(context.Background(), "src-tauri")
	if err != nil {
		t.Fatalf("TreeDir src-tauri: %v", err)
	}
	for _, e := range tauri {
		if !e.Sparse {
			t.Errorf("file outside every kept dir not marked sparse: %+v", e)
		}
	}
	// PathIsBinary unit: text never trips the NUL sniff.
	if pathIsBinary([]byte("plain text\n")) {
		t.Errorf("plain text read binary")
	}
	if !pathIsBinary(bytesWithNUL()) {
		t.Errorf("NUL-carrying content not detected binary")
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
	tr := ui.NewTester(app.view, 1100, 720)
	tr.SetDark(true)
	if err := app.openTab(dir); err != nil {
		t.Fatalf("open: %v", err)
	}
	tab := app.tab()
	t.Cleanup(resetAppState)
	tab.viewSel = viewFiles
	pump(tr, 6)
	return tr, tab, dir
}

// TestFileTabOpenActivateIsolate checks open, activation and isolation.
func TestFileTabOpenActivateIsolate(t *testing.T) {
	tr, tab, _ := openTabFlow(t)

	// First file: a real tree row click opens a code tab on it.
	if !tr.HasText("top.go") {
		t.Fatalf("the tree never listed the root: %v", tr.Texts())
	}
	// The label repeats in the tab strip once opened; keep the row's seat.
	topRow, ok := tr.Find("top.go")
	if !ok {
		t.Fatalf("top.go row never showed: %v", tr.Texts())
	}
	rowX, rowY := topRow.X+topRow.W/2, topRow.Y+topRow.H/2
	// First file: a real tree row click opens a code tab on it.
	tr.ClickAt(rowX, rowY)
	waitReaderDoc(t, tr, tab, "top.go")
	pump(tr, 2)
	if tab.activeFile != 0 || len(tab.openFiles) != 1 || tab.openFiles[0].path != "top.go" {
		t.Fatalf("the first open wrote %d tabs, active %d, path %q",
			len(tab.openFiles), tab.activeFile, tab.openFiles[0].path)
	}

	// Second file: another click opens a second tab and activates it — but
	// the tree browses in one preview seat, so pin the first tab first.
	tr.ClickAt(rowX, rowY)
	pump(tr, 2)
	if tab.openFiles[0].preview {
		t.Fatalf("the double click did not pin top.go")
	}
	if err := tr.Click("src"); err != nil {
		t.Fatalf("src row click: %v", err)
	}
	waitTreeListing(t, tr, tab, "src")
	if err := tr.Click("one.go"); err != nil {
		t.Fatalf("one.go row click: %v (texts %v)", err, tr.Texts())
	}
	waitReaderDoc(t, tr, tab, "src/one.go")
	pump(tr, 2)
	if len(tab.openFiles) != 2 || tab.activeFile != 1 {
		t.Fatalf("the second open left %d tabs, active %d", len(tab.openFiles), tab.activeFile)
	}

	// The isolation: state per tab, key per tab, texts where they
	// belong — and the tab-level single instance untouched.
	ft0, ft1 := &tab.openFiles[0], &tab.openFiles[1]
	if ft0.ed == nil || ft1.ed == nil || ft0.ed == ft1.ed {
		t.Fatalf("the two tabs did not own their editor states: %v/%v", ft0.ed, ft1.ed)
	}
	if !strings.Contains(ft0.ed.Buffer.String(), "root known line") {
		t.Errorf("the first tab's editor lost top.go's text: %q", ft0.ed.Buffer.String())
	}
	if !strings.Contains(ft1.ed.Buffer.String(), "the flow's known line") {
		t.Errorf("the second tab's editor lost one.go's text: %q", ft1.ed.Buffer.String())
	}
	for i, ft := range []*fileTab{ft0, ft1} {
		if ft.edKey != tab.treeHead+"\x00"+ft.path {
			t.Errorf("tab %d's key %q does not pin its doc", i, ft.edKey)
		}
	}
	if tab.readerEditor != nil {
		t.Errorf("the tab-level editor state woke up: %v", tab.readerEditor)
	}

	// Re-click the first file: 开已开 = 激活，不重复.
	if err := tr.Click("top.go"); err != nil {
		t.Fatalf("repeat click: %v", err)
	}
	pump(tr, 2)
	if len(tab.openFiles) != 2 || tab.activeFile != 0 {
		t.Fatalf("the repeat click re-opened instead of activating: %d tabs, active %d",
			len(tab.openFiles), tab.activeFile)
	}
	// The switch back rebuilt nothing: the same state, the same buffer.
	if tab.openFiles[0].ed != ft0.ed {
		t.Errorf("the switch back rebuilt the first tab's editor")
	}

	// The main area is the tab's, the panel switch does not touch it:
	// over to Changes and the reader face stands (no diff placeholder).
	tab.viewSel = viewChanges
	pump(tr, 3)
	if !tr.HasText("History") {
		t.Errorf("the reader face left with the panel switch: %v", tr.Texts())
	}
	if tr.HasText("Select a file on the left") {
		t.Errorf("the fallback placeholder bled through an active tab")
	}
}

// TestFileTabCloseSemantics checks neighbor activation on close.
func TestFileTabCloseSemantics(t *testing.T) {
	tr, tab, _ := openTabFlow(t)

	for _, path := range []string{"top.go", "src/one.go", "notes.blueprint"} {
		app.openCodeTab(tab, path)
	}
	if len(tab.openFiles) != 3 || tab.activeFile != 2 {
		t.Fatalf("the set never filled: %d tabs, active %d", len(tab.openFiles), tab.activeFile)
	}

	// Close the active (last): no right neighbor — the strip's new
	// last seat (the left neighbor) takes the face, the repository
	// stands.
	app.closeFileTab(tab, 2)
	if tab.activeFile != 1 || tab.openFiles[1].path != "src/one.go" || len(tab.openFiles) != 2 {
		t.Fatalf("the last close left active %d over %d tabs (rest %v)", tab.activeFile, len(tab.openFiles), tab.openFiles)
	}
	if tab.backend == nil {
		t.Errorf("closing a file tab closed the repository")
	}

	// Close the active first of two: the right neighbor slides into
	// the slot and holds the face.
	app.activateFileTab(tab, 0)
	app.closeFileTab(tab, 0)
	if tab.activeFile != 0 || tab.openFiles[0].path != "src/one.go" {
		t.Fatalf("closing the active skipped the right neighbor: active %d, rest %v",
			tab.activeFile, tab.openFiles)
	}

	// Close a tab LEFT of the active: the active index follows the
	// move (it is the same tab, one slot down).
	app.openCodeTab(tab, "top.go")
	app.activateFileTab(tab, 1) // top.go second of two (one.go, top.go)
	app.closeFileTab(tab, 0)
	if tab.activeFile != 0 || tab.openFiles[0].path != "top.go" {
		t.Fatalf("a left-of-active close moved the selection: active %d, rest %v",
			tab.activeFile, tab.openFiles)
	}

	// The × control's 20px hit: a real click on the tab row's close
	// control closes — a NON-active tab here, the active's face staying
	// put.
	app.openCodeTab(tab, "notes.blueprint")
	app.activateFileTab(tab, 1)
	pump(tr, 3)
	if err := tr.Click("Close top.go"); err != nil {
		t.Fatalf("× click: %v (texts %v)", err, tr.Texts())
	}
	pump(tr, 2)
	if len(tab.openFiles) != 1 || tab.openFiles[0].path != "notes.blueprint" || tab.activeFile != 0 {
		t.Fatalf("the × click left %v, active %d", tab.openFiles, tab.activeFile)
	}
}

// TestChangesRowOpensDiffTab checks the diff tab's landing side.
func TestChangesRowOpensDiffTab(t *testing.T) {
	tr, tab, dir := openDiffFlow(t)

	// The included click's tab: the key pins the staged side, the
	// landed pair is that side's.
	if len(tab.openFiles) != 1 || tab.openFiles[0].path != diffKey("code.go", true) {
		t.Fatalf("the included click opened %v", tab.openFiles)
	}
	if tab.selFile != "code.go" || tab.selStaged != "code.go" {
		t.Fatalf("the click dropped the selection semantics: %q/%q", tab.selFile, tab.selStaged)
	}
	d := waitDiffKey(t, tr, tab, diffKey("code.go", true))
	if d.Old != codeGoHead {
		t.Errorf("the staged tab's old side is not HEAD's blob: %q", d.Old[:32])
	}

	// A worktree-only row: the untracked file's click opens and
	// activates its own diff tab on the W: side.
	if !tr.HasText("untracked.txt") {
		t.Fatalf("the untracked row never showed: %v", tr.Texts())
	}
	if err := tr.Click("untracked.txt"); err != nil {
		t.Fatalf("untracked row click: %v (texts %v)", err, tr.Texts())
	}
	if len(tab.openFiles) != 2 || tab.activeFile != 1 || tab.openFiles[1].path != diffKey("untracked.txt", false) {
		t.Fatalf("the untracked click wrote %v, active %d", tab.openFiles, tab.activeFile)
	}
	waitDiffKey(t, tr, tab, diffKey("untracked.txt", false))

	// Re-clicking the staged row re-activates its tab (开已开 = 激活).
	if err := tr.Click("code.go"); err != nil {
		t.Fatalf("repeat row click: %v", err)
	}
	pump(tr, 2)
	if tab.activeFile != 0 || len(tab.openFiles) != 2 {
		t.Fatalf("the repeat click re-opened instead of activating: %v, active %d",
			tab.openFiles, tab.activeFile)
	}
	_ = dir
}

// TestNoTabFallbackPanes pins the fallback half of the 主区解耦: with
// the file tab set empty, every view's main face is the dispatch as it
// stood — the Changes empty note, the Files reader over the pick —
// and no strip furniture pretends otherwise ("activeFile 时条不空"
// counts the tabs, the panes do not leak into the strip).
func TestNoTabFallbackPanes(t *testing.T) {
	tr, tab, _ := openTabFlow(t)

	if len(tab.openFiles) != 0 || tab.activeFile != -1 {
		t.Fatalf("a fresh workspace carried tabs: %v", tab.openFiles)
	}
	// Changes' face is the dispatch's own empty voice.
	tab.viewSel = viewChanges
	pump(tr, 3)
	if !tr.HasText("No file selected") &&
		!tr.HasText("No changes") {
		t.Errorf("the Changes fallback never showed: %v", tr.Texts())
	}
	// Files' face: the direct pick's reader, the fallback's cache.
	tab.mu.Lock()
	tab.selPath = "top.go"
	tab.mu.Unlock()
	tab.viewSel = viewFiles
	waitReaderDoc(t, tr, tab, "top.go")
	pump(tr, 2)
	if st := tab.readerEditor; st == nil || !strings.Contains(st.Buffer.String(), "root known line") {
		t.Errorf("the fallback reader lost its editor face: %v", st != nil)
	}
}

// TestLastTabCloseClearsThePick pins the close: the last file tab takes
// the Files pick with it, so the face returns to its empty state rather
// than the closed file's reader.
func TestLastTabCloseClearsThePick(t *testing.T) {
	tr, tab, _ := openTabFlow(t)
	tab.viewSel = viewFiles
	app.openCodeTab(tab, "top.go")
	pump(tr, 8)
	if len(tab.openFiles) != 1 || tab.selPath != "top.go" {
		t.Fatalf("the open never landed: %v, pick %q", tab.openFiles, tab.selPath)
	}
	app.closeFileTab(tab, 0)
	pump(tr, 4)
	if len(tab.openFiles) != 0 {
		t.Fatalf("the last close left %v", tab.openFiles)
	}
	if tab.selPath != "" {
		t.Errorf("the closed tab left its pick behind: %q", tab.selPath)
	}
	if !tr.HasText("No file selected") {
		t.Errorf("the empty face never showed after the last close: %v", tr.Texts())
	}
}

// TestStashGraphPickUnderTab checks stash and graph scalar picks.
func TestStashGraphPickUnderTab(t *testing.T) {
	dir := dumpGitRepo(t)
	resetAppState()
	tr := ui.NewTester(app.view, 1100, 720)
	tr.SetDark(true)
	if err := app.openTab(dir); err != nil {
		t.Fatalf("open: %v", err)
	}
	tab := app.tab()
	t.Cleanup(resetAppState)
	pump(tr, 12)

	// The stashes panel: its rows are the sidebar's, landed by the
	// loaders the open spawned.
	tab.viewSel = viewStashes
	deadline := time.Now().Add(slowWait(8 * time.Second))
	for time.Now().Before(deadline) && len(tab.stashesSnapshot()) == 0 {
		pump(tr, 2)
	}
	if len(tab.stashesSnapshot()) == 0 {
		t.Fatalf("the stash rows never landed: %v", tr.Texts())
	}
	pump(tr, 2)
	if !tr.HasText("STASHES") {
		t.Errorf("the stash face never opened on its panel head: %v", tr.Texts())
	}

	// The pick's diff answers in the main area — the full-width VCS
	// face's stashPane, whose header carries the stash's author (the
	// 300px row cannot afford it; pane-only text). No tab exists; the
	// face is the scalars' own.
	if err := tr.Click("stash@{0}"); err != nil {
		t.Fatalf("stash row click: %v (texts %v)", err, tr.Texts())
	}
	waitStashKey(t, tr, "stash@{0}")
	pump(tr, 4)
	if !tr.HasText("Charlie") {
		t.Errorf("the stash pane never rose: %v", tr.Texts())
	}
	msg := tab.stashesSnapshot()[0].Message

	// An editor tab opens beneath the VCS view. The fold keeps it
	// hidden: the tab row stays away (no strip furniture in the VCS
	// domain), the stash face keeps answering the pick, and the set
	// itself is untouched.
	app.openCodeTab(tab, "code.go")
	pump(tr, 2)
	if tab.activeFile != 0 || len(tab.openFiles) != 1 || tab.openFiles[0].kind != fileCode {
		t.Fatalf("the code tab never landed in the set: %v, active %d", tab.openFiles, tab.activeFile)
	}
	if tr.HasText("Close code.go") {
		t.Errorf("the VCS domain grew tab-row furniture: %v", tr.Texts())
	}
	if !tr.HasText("Charlie") {
		t.Errorf("the stash pane lost the face to a hidden tab: %v", tr.Texts())
	}
	if err := tr.Click(msg); err != nil {
		t.Fatalf("stash row click under the hidden tab: %v (texts %v)", err, tr.Texts())
	}
	pump(tr, 4)
	if tab.pickedStash() != 0 {
		t.Errorf("the row click stopped writing the pick: %d", tab.pickedStash())
	}

	// The tab row returns with the tab still active, hidden not closed.
	tab.viewSel = viewChanges
	waitReaderDoc(t, tr, tab, "code.go")
	pump(tr, 2)
	if !tr.HasText("Close code.go") {
		t.Errorf("the hidden tab did not come back mounted: %v", tr.Texts())
	}

	// The graph rows, the same pure scalar History's rows are now (W3):
	// the click writes the pick and the commit card rises in place on
	// the full-width face — not one tab opened or moved. This is the
	// pick semantics (TestHistoryDetail's hash); the card rides the
	// scalars.
	tab.viewSel = viewGraph
	deadline = time.Now().Add(slowWait(8 * time.Second))
	for time.Now().Before(deadline) && len(tab.commitsSnapshot()) == 0 {
		pump(tr, 2)
	}
	pump(tr, 3) // a frame over the panel switch: the walk may have landed earlier
	if len(tab.commitsSnapshot()) == 0 {
		t.Fatalf("the walk never landed: %v", tr.Texts())
	}
	if err := tr.Click("merge feature/lane into main"); err != nil {
		t.Fatalf("graph row click: %v (texts %v)", err, tr.Texts())
	}
	pump(tr, 4)
	want := gitRun(t, dir, "rev-parse", "HEAD")
	if tab.selCommit != want {
		t.Errorf("the graph pick = %q, want the tip %q", tab.selCommit, want)
	}
	tab.mu.Lock()
	n, active := len(tab.openFiles), tab.activeFile
	tab.mu.Unlock()
	if n != 1 || active != 0 || tab.openFiles[0].path != "code.go" {
		t.Errorf("the row click touched the tab set: %d tabs, active %d (%v)", n, active, tab.openFiles)
	}
	if !tr.HasText("Charlie") || !tr.HasText("Copy hash") {
		t.Errorf("the commit card never rose on the VCS face: %v", tr.Texts())
	}
	if tr.HasText("Close code.go") {
		t.Errorf("the graph domain grew tab-row furniture: %v", tr.Texts())
	}

	// A second row's click moves the pick: the card answers the new
	// commit in place — 开已开 is no more, there is nothing to
	// reactivate; the set stands untouched.
	other := tab.commitsSnapshot()
	subj, hash := "", ""
	for _, cm := range other {
		if cm.Hash != want {
			subj, hash = cm.Message, cm.Hash
			break
		}
	}
	if subj == "" {
		t.Fatalf("the walk carried only the tip")
	}
	if err := tr.Click(subj); err != nil {
		t.Fatalf("second graph row click: %v (texts %v)", err, tr.Texts())
	}
	pump(tr, 4)
	if tab.selCommit != hash {
		t.Errorf("the second row click wrote pick %q, want %q", tab.selCommit, hash)
	}
	if !tr.HasText("Copy hash") || !tr.HasText(subj) {
		t.Errorf("the card never followed the moved pick: %v", tr.Texts())
	}
}

func TestFileTabSessionRestore(t *testing.T) {
	dir := filesFixtureRepo(t)

	// The set: two code tabs and the diff tab, the second code tab
	// holding the face.
	if err := writeSessionData(sessionData{
		View: viewNames[viewFiles],
		Tabs: []tabRecord{{
			Path: dir, View: viewNames[viewFiles], FilesSel: "top.go",
			OpenFiles: []sessOpenFile{
				{Kind: "code", Path: "top.go"},
				{Kind: "code", Path: "src/one.go"},
				{Kind: "diff", Path: diffKey("code.go", true)},
			},
			ActiveFile: 1,
		}},
		Active: 0,
	}); err != nil {
		t.Fatalf("write session: %v", err)
	}
	resetAppState()
	app.loadSession()
	tab := app.tab()
	if tab == nil {
		t.Fatalf("the session never opened a tab")
	}
	t.Cleanup(resetAppState)
	if len(tab.openFiles) != 3 || tab.activeFile != 1 {
		t.Fatalf("the restore wrote %v, active %d", tab.openFiles, tab.activeFile)
	}
	if tab.openFiles[0].path != "top.go" || tab.openFiles[1].path != "src/one.go" ||
		tab.openFiles[2].kind != fileDiff || tab.openFiles[2].path != diffKey("code.go", true) {
		t.Errorf("the restore lost the set's identity: %v", tab.openFiles)
	}
	for i, ft := range tab.openFiles {
		if ft.ed != nil || ft.diff != nil {
			t.Errorf("tab %d carried an editor state out of the session", i)
		}
	}

	tr := ui.NewTester(app.view, 1100, 720)
	tr.SetDark(true)
	pump(tr, 6)
	waitReaderDoc(t, tr, tab, "src/one.go")
	pump(tr, 2)
	// The tab row is the restored set's (N2 re-earned the slots the
	// strip carried): every slot carries its close control.
	if !tr.HasText("Close top.go") || !tr.HasText("Close one.go") || !tr.HasText("Close M code.go") {
		t.Errorf("the tab row lost its slots: %v", tr.Texts())
	}
	if st := tab.openFiles[1].ed; st == nil || !strings.Contains(st.Buffer.String(), "the flow's known line") {
		t.Errorf("the active tab's reader never woke: %v", st != nil)
	}

	// 开已开 = 激活 after the restore: the first tab comes back by its
	// tree click, no fourth slot appears.
	if err := tr.Click("top.go"); err != nil {
		t.Fatalf("top.go row click: %v (texts %v)", err, tr.Texts())
	}
	pump(tr, 2)
	if len(tab.openFiles) != 3 || tab.activeFile != 0 {
		t.Errorf("the repeat click re-opened instead of activating: %v, active %d", tab.openFiles, tab.activeFile)
	}

	// A new file still opens its own tab: the root's own blueprint file —
	// the set grows to four, the new tab takes the face.
	if err := tr.Click("notes.blueprint"); err != nil {
		t.Fatalf("notes.blueprint row click: %v (texts %v)", err, tr.Texts())
	}
	waitReaderDoc(t, tr, tab, "notes.blueprint")
	pump(tr, 2)
	if len(tab.openFiles) != 4 || tab.activeFile != 3 {
		t.Fatalf("the new open wrote %v, active %d", tab.openFiles, tab.activeFile)
	}

	// Closing still works, the repository stays: the rightmost close
	// hands the face to the strip's new last seat (the left neighbor —
	// the README.md ruling) — the × click on the tab row's own control
	// carries the last tab away.
	if err := tr.Click("Close notes.blueprint"); err != nil {
		t.Fatalf("× click: %v (texts %v)", err, tr.Texts())
	}
	pump(tr, 2)
	if len(tab.openFiles) != 3 || tab.activeFile != 2 || tab.backend == nil {
		t.Fatalf("the × click left %v, active %d, backend %v", tab.openFiles, tab.activeFile, tab.backend)
	}
	waitTabQuiesce(t, tab)

	// A fresh session (no openFiles key): the tab row stays away, the
	// fallback face holds the main area — and the first open works
	// from that clean state.
	if err := writeSessionData(sessionData{
		View:   viewNames[viewFiles],
		Tabs:   []tabRecord{{Path: dir, View: viewNames[viewFiles], FilesSel: "top.go"}},
		Active: 0,
	}); err != nil {
		t.Fatalf("write fresh session: %v", err)
	}
	resetAppState()
	app.loadSession()
	tab = app.tab()
	waitTabQuiesce(t, tab)
	if len(tab.openFiles) != 0 || tab.activeFile != -1 {
		t.Fatalf("the fresh session wrote %v, active %d", tab.openFiles, tab.activeFile)
	}
	tr = ui.NewTester(app.view, 1100, 720)
	tr.SetDark(true)
	pump(tr, 6)
	waitReaderDoc(t, tr, tab, "top.go") // the fallback reader over the pick
	pump(tr, 2)
	if len(tab.openFiles) != 0 || tab.activeFile != -1 {
		t.Errorf("the fresh session grew a tab: %v active %d", tab.openFiles, tab.activeFile)
	}
	if err := tr.Click("top.go"); err != nil {
		t.Fatalf("the clean state's first open: %v (texts %v)", err, tr.Texts())
	}
	waitReaderDoc(t, tr, tab, "top.go")
	pump(tr, 2)
	if len(tab.openFiles) != 1 || tab.activeFile != 0 {
		t.Errorf("the clean state's first open wrote %v, active %d", tab.openFiles, tab.activeFile)
	}
}

// TestCommitTabSessionRestore checks retired commit tabs drop on restore.
func TestCommitTabSessionRestore(t *testing.T) {
	dir := filesFixtureRepo(t)
	if err := writeSessionData(sessionData{
		View: viewNames[viewFiles],
		Tabs: []tabRecord{{
			Path: dir, View: viewNames[viewFiles],
			OpenFiles: []sessOpenFile{
				{Kind: "commit", Path: "deadhash01"},
				{Kind: "diff", Path: "top.go", Rev: "deadhash02"},
				{Kind: "code", Path: "top.go"},
			},
			ActiveFile: 1,
		}},
		Active: 0,
	}); err != nil {
		t.Fatalf("write session: %v", err)
	}
	resetAppState()
	app.loadSession()
	tab := app.tab()
	if tab == nil {
		t.Fatalf("the session never opened a tab")
	}
	t.Cleanup(resetAppState)
	tab.mu.Lock()
	n, active := len(tab.openFiles), tab.activeFile
	var paths []string
	for _, ft := range tab.openFiles {
		paths = append(paths, ft.path)
	}
	tab.mu.Unlock()
	// The drop re-aims the active index honestly: the dropped row held
	// it, so no tab holds the face after the restore (the clamp's -1).
	if n != 1 || active != -1 || len(paths) != 1 || paths[0] != "top.go" {
		t.Fatalf("the restore kept %v (active %d), want only the surviving code tab", paths, active)
	}
	if tab.selCommit != "" {
		t.Errorf("the dropped commit tab leaked its pick: %q", tab.selCommit)
	}
	// The restore never touches the view: a full frame cycle over the
	// restored face runs clean (tr.Fatal on panic would fail the test).
	tr := ui.NewTester(app.view, 1100, 720)
	tr.SetDark(true)
	pump(tr, 8)
	// The surviving editor tab still works: 开已开 = 激活 after the
	// restore, and the new open still lands its tab.
	if err := tr.Click("top.go"); err != nil {
		t.Fatalf("top.go row click: %v (texts %v)", err, tr.Texts())
	}
	waitReaderDoc(t, tr, tab, "top.go")
	pump(tr, 2)
	tab.mu.Lock()
	n, active = len(tab.openFiles), tab.activeFile
	tab.mu.Unlock()
	if n != 1 || active != 0 {
		t.Errorf("the repeat click re-opened instead of activating: %v, active %d", tab.openFiles, tab.activeFile)
	}
	deadline := time.Now().Add(slowWait(8 * time.Second))
	for {
		tab.mu.Lock()
		wake := tab.openFiles[0].ed != nil &&
			strings.Contains(tab.openFiles[0].ed.Buffer.String(), "root known line")
		tab.mu.Unlock()
		if wake {
			break
		}
		pump(tr, 2)
		if time.Now().After(deadline) {
			t.Fatalf("the surviving tab's reader never woke: %v", tr.Texts())
		}
	}
}

// TestTabKeyboardLane drives the tab row's keyboard floor (Ctrl+W close,
// Ctrl+Tab and Ctrl+Shift+Tab walk the ring) and the middle-click close:
// the editor conventions the window shortcuts owe the code editor's
// front door. The TestNoRepositoryDefaults lesson holds — the chords
// are window-scope, so each press lands wherever the keyboard is.
func TestTabKeyboardLane(t *testing.T) {
	tr, tab, _ := openTabFlow(t)
	// Pin top.go so the second file opens beside it rather than reusing
	// the tree's single preview seat.
	pinTreeRow(t, tr, "top.go")
	waitReaderDoc(t, tr, tab, "top.go")
	if tab.openFiles[0].preview {
		t.Fatalf("the double click did not pin top.go")
	}
	if err := tr.Click("src"); err != nil {
		t.Fatalf("src row click: %v", err)
	}
	waitTreeListing(t, tr, tab, "src")
	if err := tr.Click("one.go"); err != nil {
		t.Fatalf("one.go row click: %v", err)
	}
	waitReaderDoc(t, tr, tab, "src/one.go")
	pump(tr, 2)
	if len(tab.openFiles) != 2 || tab.activeFile != 1 {
		t.Fatalf("the set before the keys: %d tabs, active %d", len(tab.openFiles), tab.activeFile)
	}

	// Ctrl+W closes the active tab — src/one.go, just opened.
	tr.Key(ui.Ctrl, ui.KeyW)
	pump(tr, 4)
	if len(tab.openFiles) != 1 || tab.openFiles[0].path != "top.go" {
		t.Fatalf("Ctrl+W left %v, active %d", tab.openFiles, tab.activeFile)

	}
	// Ctrl+Tab walks the ring: forward from the lone tab returns to it.
	tr.Key(ui.Ctrl, ui.KeyTab)
	pump(tr, 2)
	if len(tab.openFiles) != 1 || tab.activeFile != 0 {
		t.Fatalf("Ctrl+W's neighbor rule broke: %d tabs, active %d", len(tab.openFiles), tab.activeFile)
	}

	// Two tabs again; forward walks top.go→one.go, backward walks back.
	if err := tr.Click("one.go"); err != nil {
		t.Fatalf("one.go row click: %v", err)
	}
	waitReaderDoc(t, tr, tab, "src/one.go")
	pump(tr, 2)
	if len(tab.openFiles) != 2 || tab.activeFile != 1 {
		t.Fatalf("the reopened set: %d tabs, active %d", len(tab.openFiles), tab.activeFile)
	}
	tr.Key(ui.Ctrl, ui.KeyTab)
	pump(tr, 2)
	if tab.activeFile != 0 {
		t.Fatalf("Ctrl+Tab did not walk forward: active %d", tab.activeFile)
	}
	tr.Key(ui.Ctrl|ui.Shift, ui.KeyTab)
	pump(tr, 2)
	if tab.activeFile != 1 {
		t.Fatalf("Ctrl+Shift+Tab did not walk back: active %d", tab.activeFile)
	}

	// The middle click closes: the raw pointer (button 2) on the chip —
	// probed at the ×'s left (the hit is the chip's trailing 22px, so
	// 24px left of its button lands inside the chip clear of the ×).
	// The chip's rect comes off its close control (the tree row shares
	// the file's name, the × label does not).
	xr, ok := tr.Find("Close one.go")
	if !ok {
		t.Fatalf("the chip's close control never showed: %v", tr.Texts())
	}
	tr.PressButton(2, xr.X-24, xr.Y+xr.H/2)
	tr.ReleaseButton(2, xr.X-24, xr.Y+xr.H/2)
	pump(tr, 4)
	if len(tab.openFiles) != 1 || tab.openFiles[0].path != "top.go" {
		t.Fatalf("the middle click left %v", tab.openFiles)
	}
}

func TestTerminalFileDropFallbackPastes(t *testing.T) {
	if _, err := exec.LookPath("bash"); err != nil {
		t.Skip("no shell on this machine")
	}
	tr, tv := termOverlayShell(t)
	// A plain shell never registered: the drop lands as the classic
	// paste — quoted paths, one trailing space, at the prompt.
	if !tr.DropFiles(700, 600, "/tmp/a b.txt", "/tmp/c.txt") {
		t.Fatalf("the terminal never took the drop")
	}
	band := "/tmp/a b.txt" // the shell echoes the typed command back
	deadline := time.Now().Add(slowWait(8 * time.Second))
	shown := false
	for time.Now().Before(deadline) {
		if strings.Contains(tv.GridText(), band) {
			shown = true
			break
		}
		pump(tr, 2)
	}
	if !shown {
		t.Fatalf("the fallback paste never reached the shell grid:\n%s", tv.GridText())
	}
	// Quoting: the spaced path kept its quotes (the raw grid reads the
	// shell's own echo).
	if !strings.Contains(tv.GridText(), "'") {
		t.Errorf("the spaced path lost its quoting")
	}
}

func TestTerminalDnDRegistrationFlipsTheLane(t *testing.T) {
	if _, err := exec.LookPath("bash"); err != nil {
		t.Skip("no shell on this machine")
	}
	tr, tv := termOverlayShell(t)
	// The shell app announces itself: t=a with its mime list spawns the
	// machine (the KittyDndEventAction fans out; handleDrop's registered
	// arm reads it next drop).
	tv.Surf.Inject([]byte("\x1b]72;t=a;text/uri-list text/plain\x1b\\"))
	waitForTerm(t, tv, "$", 2*time.Second)
	pump(tr, 4)
	// The machine takes the drop: the fallback's grid read must NOT
	// show the paths (the client serves them only over t=r reads).
	if !tr.DropFiles(700, 600, "/tmp/protocol-lane.txt") {
		t.Fatalf("the terminal never took the drop on the registered lane")
	}
	pump(tr, 6)
	time.Sleep(200 * time.Millisecond)
	if strings.Contains(tv.GridText(), "protocol-lane") {
		t.Errorf("the registered lane leaked the fallback paste into the shell")
	}
	// Unregistering returns the classic lane.
	tv.Surf.Inject([]byte("\x1b]72;t=A\x1b\\"))
	pump(tr, 4)
	if !tr.DropFiles(700, 600, "/tmp/back-to-paste.txt") {
		t.Fatalf("the terminal never took the post-unregister drop")
	}
	deadline := time.Now().Add(slowWait(8 * time.Second))
	for time.Now().Before(deadline) {
		if strings.Contains(tv.GridText(), "back-to-paste") {
			return
		}
		pump(tr, 2)
	}
	t.Fatalf("the unregistered shell never got the paste back:\n%s", tv.GridText())
}

func TestAccessibilityShell(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git not installed")
	}
	dir := dumpGitRepo(t)
	// A staged edit, so the diff header is up with its stateful labels.
	gitRun(t, dir, "add", "code.go")
	resetAppState()
	tr := ui.NewTester(app.view, 1100, 720)
	tr.SetDark(true)
	if err := app.openTab(dir); err != nil {
		t.Fatalf("open: %v", err)
	}
	pump(tr, 10)
	tr.UseScreenReader() // the bridge's build path joins the frames
	pump(tr, 2)

	must := func(name string) {
		t.Helper()
		if _, ok := tr.Find(name); !ok {
			t.Errorf("a11y: %q missing from the names: %v", name, tr.Texts())
		}
	}
	gone := func(name string) {
		t.Helper()
		if _, ok := tr.Find(name); ok {
			t.Errorf("a11y: %q still in the names: %v", name, tr.Texts())
		}
	}

	// The rail: four named views, one per rail slot.
	for _, name := range []string{"Changes view", "History view", "Stashes view", "Graph view"} {
		must(name)
	}
	// The rail's terminal toggle and the bar's switch control sit in
	// every state of the window (open or closed).
	must("Terminal panel")
	must("Switch repository")
	// The column header's named pair.
	must("Select all")
	must("Refresh")

	// The diff header's switch, with the included side showing. The
	// pick keeps the same shape a row click gives it.
	tab := app.tab()
	tab.selFile, tab.pickedFile = "code.go", "code.go"
	tab.selStaged, tab.pickedStaged = "code.go", "code.go"
	pump(tr, 6)
	must("Unstage file")
	gone("Stage file")

	// The menu unchecks the row; the header follows the side.
	tr.RightClick("code.go")
	tr.Frame()
	if err := tr.ChooseMenuItem("Unstage"); err != nil {
		t.Fatalf("unstage: %v (menu %v)", err, tr.Menu())
	}
	pump(tr, 8)
	must("Stage file")
	gone("Unstage file")
	// ... and the header's own button drives it back by its name --
	// Click finds labels, the same layer assistive technology names
	// elements from.
	clickRevealed(t, tr, "Stage file")
	pump(tr, 8)
	must("Unstage file")
	gone("Stage file")

	// The terminal panel's title-row pair: the zoom's name is the
	// RESULT it promises, and flips with the panel's fill.
	app.termOpen = true
	pump(tr, 6)
	must("Maximize panel")
	must("Close terminal panel")
	app.termZoom = true
	pump(tr, 2)
	must("Restore panel")
	gone("Maximize panel")
	app.termZoom = false
	pump(tr, 2)
	must("Maximize panel")
}

// TestAccessibilityA11yTreeBuild pins the tree's stabler half: with the
// screen reader on, every frame rebuilds the accessibility tree. The
// dump tests' pixel pins keep running over the same frames, so a real
// regression here shows there too.
func TestAccessibilityA11yTreeBuild(t *testing.T) {
	dir := dumpGitRepo(t)
	resetAppState()
	tr := ui.NewTester(app.view, 800, 600)
	if err := app.openTab(dir); err != nil {
		t.Fatalf("open: %v", err)
	}
	pump(tr, 8)
	tr.UseScreenReader()
	for range 6 {
		tr.Frame()
	}
}

// TestUnbornRepoOpensWorktreeFile pins the first-commit repository: the
// Files tree lists the worktree, and those files must open and render.
func TestUnbornRepoOpensWorktreeFile(t *testing.T) {
	dir := t.TempDir()
	gitRun(t, dir, "init", "-q", "--initial-branch=main")
	gitRun(t, dir, "config", "user.name", "Tester")
	gitRun(t, dir, "config", "user.email", "t@example.com")
	if err := writeWorktreeFile(dir+"/first.txt", "unborn line\n"); err != nil {
		t.Fatal(err)
	}
	resetAppState()
	if err := app.openTab(dir); err != nil {
		t.Fatalf("open: %v", err)
	}
	tr := ui.NewTester(app.view, 1100, 720)
	pump(tr, 8)
	wt := app.tab()
	wt.viewSel = viewFiles
	app.openCodeTab(wt, "first.txt")
	deadline := time.Now().Add(slowWait(8 * time.Second))
	for time.Now().Before(deadline) {
		ft := wt.activeFileTab()
		if ft != nil && ft.ed != nil && strings.Contains(ft.ed.Buffer.String(), "unborn line") {
			if !tr.HasText("Code editor") {
				t.Fatalf("the editor never mounted: %v", tr.Texts())
			}
			return
		}
		pump(tr, 2)
	}
	t.Fatalf("an unborn repo could not open its worktree file: %+v", wt.activeFileTab())
}
