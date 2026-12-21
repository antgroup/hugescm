package serow

import (
	"context"
	"os/exec"
	"strings"
	"testing"

	"github.com/antgroup/hugescm/internal/serow/files"
	"github.com/antgroup/hugescm/internal/serow/git"
	"github.com/antgroup/hugescm/pkg/zeta"
)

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
	app.invalidate()
	pump(tr, 2)
	tab.viewSel = viewFiles
	app.invalidate()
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
	app.invalidate()
	pump(tr, 2)
	doc := waitReaderDoc(t, tr, tab, "big.log")
	if !doc.Truncated || doc.Binary || len(doc.Lines) != 0 {
		t.Fatalf("over-cap doc = %+v, want truncated with no lines", doc)
	}
	if doc.Size <= git.MaxReaderBytes {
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
	app.invalidate()
	pump(tr, 2)
	doc = waitReaderDoc(t, tr, tab, "assets/logo.bin")
	if !doc.Binary || doc.Lines != nil || doc.Media != files.MediaHex {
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
	app.invalidate()
	pump(tr, 2)
	doc = waitReaderDoc(t, tr, tab, "assets/pixel.png")
	if doc.Media != files.MediaImage || doc.Img == nil || doc.ImgW != 8 || doc.ImgH != 6 {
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
	app.invalidate()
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
	app.invalidate()
	waitReaderDoc(t, tr, tab, "top.go")
	pump(tr, 2)
	if st := tab.readerEditor; st == nil || !strings.Contains(st.Buffer.String(), "root known line") {
		t.Errorf("the reader took the guards personally: editor state %v", st != nil)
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
	b, err := git.OpenGitBackend(dir)
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	defer b.Close()
	filesBackendMatrix(t, b, func() string { return dir }, func() {
		gitRun(t, dir, "add", "-A")
		gitRun(t, dir, "commit", "-q", "-m", "the big one")
	})
}

func TestFilesVerbsZeta(t *testing.T) {
	t.Setenv(zeta.ENV_ZETA_AUTHOR_NAME, "Tester")
	t.Setenv(zeta.ENV_ZETA_AUTHOR_EMAIL, "tes***@example.com")
	dir := newTestRepo(t)
	commitFilesFixture(t, dir, func(msg string) {
		commitFilesZeta(t, dir, msg)
	})
	b, err := git.OpenZetaBackend(dir)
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
		b, err := git.OpenGitBackend(dir)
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
		if _, err := b.ReadBlob(context.Background(), "x.txt", git.MaxReaderBytes); err == nil {
			t.Errorf("git unborn ReadBlob: want error")
		}
	}
	// zeta side: the same unborn shape.
	t.Setenv(zeta.ENV_ZETA_AUTHOR_NAME, "Tester")
	t.Setenv(zeta.ENV_ZETA_AUTHOR_EMAIL, "tes***@example.com")
	dir := newTestRepo(t)
	b, err := git.OpenZetaBackend(dir)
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
	if _, err := b.ReadBlob(context.Background(), "x.txt", git.MaxReaderBytes); err == nil {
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
	b, err := git.OpenZetaBackend(dir)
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
	b2, err := git.OpenZetaBackend(dir)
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
	if git.PathIsBinary([]byte("plain text\n")) {
		t.Errorf("plain text read binary")
	}
	if !git.PathIsBinary(bytesWithNUL()) {
		t.Errorf("NUL-carrying content not detected binary")
	}
}
