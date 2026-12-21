package serow

// filehist_test.go covers the file-history lane.

import (
	"context"
	"fmt"
	"image"
	"image/color"
	"os/exec"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"github.com/antgroup/hugescm/internal/diff"
	"github.com/antgroup/hugescm/internal/serow/git"
	"github.com/antgroup/hugescm/pkg/zeta"
)

// fileHistFixture lays down a linear, rename-free history.
func fileHistFixture(t *testing.T, dir string, commit func(msg string)) {
	t.Helper()
	if err := writeWorktreeFile(dir+"/top.go", "package top\n\n// root known line\n"); err != nil {
		t.Fatal(err)
	}
	if err := writeWorktreeFile(dir+"/src/main.go", "package src\n\nfunc s() {}\n"); err != nil {
		t.Fatal(err)
	}
	if err := writeWorktreeFile(dir+"/docs/book.md", "# book\n"); err != nil {
		t.Fatal(err)
	}
	if err := writeWorktreeFile(dir+"/src/日本語 nihon.txt", "にほんご\n"); err != nil {
		t.Fatal(err)
	}
	if err := writeWorktreeFile(dir+"/dir with space/s.txt", "spaced\n"); err != nil {
		t.Fatal(err)
	}
	commit("fixture") // c1: the root, touches everything above

	if err := writeWorktreeFile(dir+"/src/main.go", "package src\n\nfunc changed() {}\n"); err != nil {
		t.Fatal(err)
	}
	commit("src tweak") // c2: sibling precision — never in top.go's list

	if err := writeWorktreeFile(dir+"/top.go", "package top\n\n// the second known line\n"); err != nil {
		t.Fatal(err)
	}
	commit("top tweak") // c3

	if err := writeWorktreeFile(dir+"/docs/deep/nested.md", "# nested\n"); err != nil {
		t.Fatal(err)
	}
	commit("docs nested tweak") // c4: `docs` the directory stays exact-empty
}

// fileHistZetaSteps maps each fixture step to the paths it touches —
// zeta's CommitAll only sweeps TRACKED modifications, so additions stage
// by name (commitFilesZeta's discipline).
func fileHistZetaSteps() [][]string {
	return [][]string{
		{"top.go", "src/main.go", "docs/book.md", "src/日本語 nihon.txt", "dir with space/s.txt"},
		{"src/main.go"},
		{"top.go"},
		{"docs/deep/nested.md"},
	}
}

// zetaCommitStager returns the fixture's commit closure for a zeta
// worktree: each call stages the step's paths and commits the message.
func zetaCommitStager(t *testing.T, dir string) func(msg string) {
	t.Helper()
	var step int
	return func(msg string) {
		b, err := git.OpenZetaBackend(dir)
		if err != nil {
			t.Fatalf("zeta commit open: %v", err)
		}
		defer b.Close()
		for _, name := range fileHistZetaSteps()[step] {
			if err := b.Stage(context.Background(), name); err != nil {
				t.Fatalf("stage %s: %v", name, err)
			}
		}
		if err := b.CommitStaged(context.Background(), msg); err != nil {
			t.Fatalf("commit %q: %v", msg, err)
		}
		step++
	}
}

// fileHistMatrix drives the verb contract against one backend and
// returns the top.go rows for the cross-backend comparison.
func fileHistMatrix(t *testing.T, b git.RepoBackend, label string) []git.CommitRow {
	t.Helper()
	// Linear repository: the watch rows carry the fixtures' exact story.
	rows, err := b.FileCommits(context.Background(), "top.go", 200)
	if err != nil {
		t.Fatalf("%s FileCommits top.go: %v", label, err)
	}
	if len(rows) != 2 {
		t.Fatalf("%s FileCommits top.go = %d rows (%+v), want 2", label, len(rows), rows)
	}
	if rows[0].Message != "top tweak" || rows[1].Message != "fixture" {
		t.Errorf("%s top.go subjects: %q, %q", label, rows[0].Message, rows[1].Message)
	}
	if len(rows[1].Parents) != 0 {
		t.Errorf("%s the root's Parents = %v, want none", label, rows[1].Parents)
	}
	if len(rows[0].Parents) != 1 {
		t.Errorf("%s the tip's Parents = %v, want one", label, rows[0].Parents)
	}
	if rows[0].Parents[0] == "" {
		t.Errorf("%s the tip's first parent rides the row empty", label)
	}
	// Rows reuse commitRow wholesale: the subset of Commits' own rows
	// that touched the path, IN walk order, field for field — hash,
	// author, clocks, subject, body AND the parents. (git's walk omits
	// the --parents flag on purpose: that walk MODE rewrites a shown
	// commit's parents into the history-simplified chain, which would
	// poison firstParent; the pretty format's %P carries the true ones,
	// the zeta walk's own.)
	all, err := b.Commits(context.Background(), git.CommitQuery{Limit: 200})
	if err != nil {
		t.Fatalf("%s Commits: %v", label, err)
	}
	touches := map[string]bool{"top tweak": true, "fixture": true}
	ji := 0
	for _, cm := range all {
		if !touches[cm.Message] {
			continue
		}
		if ji >= len(rows) {
			t.Fatalf("%s FileCommits lost a Commits row %q", label, cm.Message)
		}
		w := rows[ji]
		if w.Hash != cm.Hash || w.When.Unix() != cm.When.Unix() || w.Author != cm.Author ||
			w.Message != cm.Message || w.Body != cm.Body ||
			strings.Join(w.Parents, " ") != strings.Join(cm.Parents, " ") {
			t.Errorf("%s row %d diverges from Commits: %+v vs %+v", label, ji, w, cm)
		}
		ji++
	}
	if ji != len(rows) {
		t.Errorf("%s FileCommits answered %d rows, Commits holds %d touchers", label, len(rows), ji)
	}

	// Path precision: the sibling, the same-dir other file, the new
	// nested file, and the CJK / space names count where they should.
	for path, want := range map[string]struct {
		first string
		n     int
	}{
		"src/main.go":          {"src tweak", 2},
		"docs/book.md":         {"fixture", 1},
		"docs/deep/nested.md":  {"docs nested tweak", 1},
		"src/日本語 nihon.txt":    {"fixture", 1},
		"dir with space/s.txt": {"fixture", 1},
	} {
		got, err := b.FileCommits(context.Background(), path, 200)
		if err != nil {
			t.Fatalf("%s FileCommits %s: %v", label, path, err)
		}
		if len(got) != want.n || len(got) > 0 && got[0].Message != want.first {
			t.Errorf("%s FileCommits %s = %d rows (%+v), want %d led by %q",
				label, path, len(got), got, want.n, want.first)
		}
	}

	// A directory path or a never-committed one answers an empty set.
	for _, path := range []string{"docs", "docs/", "src", "no/such.md"} {
		got, err := b.FileCommits(context.Background(), path, 200)
		if err != nil || len(got) != 0 {
			t.Errorf("%s FileCommits dir %q = %d rows, %v; want empty, nil", label, path, len(got), err)
		}
	}

	// limit caps MATCHING rows (git --max-count semantics): one cap on
	// a two-matching path keeps only the newest, a cap past the matches
	// is a no-op.
	got, err := b.FileCommits(context.Background(), "top.go", 1)
	if err != nil || len(got) != 1 || got[0].Message != "top tweak" {
		t.Errorf("%s limit 1 = %+v, %v; want just `top tweak`", label, got, err)
	}
	got, err = b.FileCommits(context.Background(), "top.go", 500)
	if err != nil || len(got) != 2 {
		t.Errorf("%s limit 500 = %d rows, %v; want both", label, len(got), err)
	}
	return rows
}

// TestFileCommitsGit builds the git side of the parity matrix.
func TestFileCommitsGit(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git not installed")
	}
	dir := t.TempDir()
	gitRun(t, dir, "init", "-q", "--initial-branch=main")
	gitRun(t, dir, "config", "user.name", "Tester")
	gitRun(t, dir, "config", "user.email", "tes***@example.com")
	fileHistFixture(t, dir, func(msg string) {
		gitRun(t, dir, "add", "-A")
		gitRun(t, dir, "commit", "-q", "-m", msg)
	})
	b, err := git.OpenGitBackend(dir)
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	defer b.Close()
	fileHistMatrix(t, b, "git")
}

// TestFileCommitsZeta runs the same matrix through the zeta backend and
// checks its walk against the git sibling's: same steps, same order —
// the subjects in the same sequence, parents none-but-the-tip. The
// hashes cannot match (two ODBs stamp their own dates); the WALK can,
// and that is the parity the row sets pin.
func TestFileCommitsZeta(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git not installed: the parity needs the git sibling")
	}
	t.Setenv(zeta.ENV_ZETA_AUTHOR_NAME, "Tester")
	t.Setenv(zeta.ENV_ZETA_AUTHOR_EMAIL, "tes***@example.com")
	dir := newTestRepo(t)
	fileHistFixture(t, dir, zetaCommitStager(t, dir))
	zb, err := git.OpenZetaBackend(dir)
	if err != nil {
		t.Fatalf("open zeta: %v", err)
	}
	defer zb.Close()

	gdir := t.TempDir()
	gitRun(t, gdir, "init", "-q", "--initial-branch=main")
	gitRun(t, gdir, "config", "user.name", "Tester")
	gitRun(t, gdir, "config", "user.email", "tes***@example.com")
	fileHistFixture(t, gdir, func(msg string) {
		gitRun(t, gdir, "add", "-A")
		gitRun(t, gdir, "commit", "-q", "-m", msg)
	})
	gb, err := git.OpenGitBackend(gdir)
	if err != nil {
		t.Fatalf("open git: %v", err)
	}
	defer gb.Close()

	zrows := fileHistMatrix(t, zb, "zeta")
	grows := fileHistMatrix(t, gb, "git")
	if len(zrows) != len(grows) {
		t.Fatalf("parity: zeta %d rows vs git %d", len(zrows), len(grows))
	}
	for i := range zrows {
		if zrows[i].Message != grows[i].Message || len(zrows[i].Parents) != len(grows[i].Parents) {
			t.Errorf("parity row %d: zeta %q/%d vs git %q/%d", i,
				zrows[i].Message, len(zrows[i].Parents), grows[i].Message, len(grows[i].Parents))
		}
	}
}

// TestFileCommitsUnborn answers nil, nil on both backends.
func TestFileCommitsUnborn(t *testing.T) {
	if _, err := exec.LookPath("git"); err == nil {
		dir := t.TempDir()
		gitRun(t, dir, "init", "-q", "--initial-branch=main")
		b, err := git.OpenGitBackend(dir)
		if err != nil {
			t.Fatalf("open: %v", err)
		}
		defer b.Close()
		rows, err := b.FileCommits(context.Background(), "top.go", 200)
		if err != nil || rows != nil {
			t.Errorf("git unborn FileCommits = %v, %v; want nil, nil", rows, err)
		}
	}
	t.Setenv(zeta.ENV_ZETA_AUTHOR_NAME, "Tester")
	t.Setenv(zeta.ENV_ZETA_AUTHOR_EMAIL, "tes***@example.com")
	dir := newTestRepo(t)
	b, err := git.OpenZetaBackend(dir)
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	defer b.Close()
	rows, err := b.FileCommits(context.Background(), "top.go", 200)
	if err != nil || rows != nil {
		t.Errorf("zeta unborn FileCommits = %v, %v; want nil, nil", rows, err)
	}
}

// ---- the lane's live flows ----

// openFileHistFlow boots the Files view over a two-commit fixture.
func openFileHistFlow(t *testing.T) (*ui.Tester, *workspaceTab, string) {
	t.Helper()
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git not installed")
	}
	dir := filesFixtureRepo(t)
	if err := writeWorktreeFile(dir+"/top.go", "package top\n\n// the second known line\n"); err != nil {
		t.Fatalf("write top.go: %v", err)
	}
	gitRun(t, dir, "add", "top.go")
	gitRun(t, dir, "commit", "-q", "-m", "the second touch")
	resetAppState()
	tr := ui.NewTester(app.view, float32(1100), float32(720))
	tr.SetDark(true)
	if err := app.openTab(dir); err != nil {
		t.Fatalf("open: %v", err)
	}
	t.Cleanup(resetAppState)
	tab := app.tab()
	tab.viewSel = viewFiles
	app.invalidate()
	pump(tr, 6)
	return tr, tab, dir
}

// waitFileHistory pumps until the walk lands for the watched path (the
// reader the binding rides is expected to have landed its head by then;
// the walk lands within the same deadline discipline the other waits
// run).
func waitFileHistory(t *testing.T, tr *ui.Tester, tab *workspaceTab, path string) []git.CommitRow {
	t.Helper()
	deadline := time.Now().Add(slowWait(8 * time.Second))
	for time.Now().Before(deadline) {
		tab.mu.Lock()
		head, bound, key, rows := tab.treeHead, tab.fileHistPath, tab.fileHistKey, tab.fileHistRows
		tab.mu.Unlock()
		if head != "" && bound == path && key == head+"\x00"+path {
			// The landing publishes through the lane's signal, so let the
			// next frames paint it before a caller reads screen text.
			pump(tr, 2)
			return rows
		}
		pump(tr, 2)
	}
	t.Fatalf("the file-history walk never landed for %q", path)
	return nil
}

// enterFileHistory drives the whole paid entrance: pick the file (the
// reader lands), click the header's History entry, wait the walk.
func enterFileHistory(t *testing.T, tr *ui.Tester, tab *workspaceTab, path string) []git.CommitRow {
	t.Helper()
	if err := tr.Click(path); err != nil {
		t.Fatalf("tree pick %s: %v (texts %v)", path, err, tr.Texts())
	}
	waitReaderDoc(t, tr, tab, path)
	if err := tr.Click("File history"); err != nil {
		t.Fatalf("the History entry never clicked: %v (texts %v)", err, tr.Texts())
	}
	rows := waitFileHistory(t, tr, tab, path)
	// Wait for the lane's rows before reading screen text.
	deadline := time.Now().Add(5 * time.Second)
	rendered := false
	for time.Now().Before(deadline) && !rendered {
		pump(tr, 2)
		_, rendered = tr.Find("filehist list card")
	}
	if !rendered {
		t.Fatalf("the lane never rendered for %q: %v", path, tr.Texts())
	}
	tab.mu.Lock()
	bound := tab.fileHistPath
	tab.mu.Unlock()
	if bound != path {
		t.Fatalf("the lane never bound: %q", bound)
	}
	return rows
}

// waitFileHistPatch pumps until the narrowed patch lands for the pick.
func waitFileHistPatch(t *testing.T, tr *ui.Tester, tab *workspaceTab, hash, path string) {
	t.Helper()
	deadline := time.Now().Add(slowWait(8 * time.Second))
	for time.Now().Before(deadline) {
		tab.mu.Lock()
		key := tab.fileHistPatchKey
		tab.mu.Unlock()
		if key == hash+"\x00"+path {
			pump(tr, 2)
			return
		}
		pump(tr, 2)
	}
	t.Fatalf("the narrowed patch never landed for %q", path)
}

// TestFileHistoryFlow walks the list, card, patch and back chain.
func TestFileHistoryFlow(t *testing.T) {
	tr, tab, _ := openFileHistFlow(t)

	// Entry: pick the file, the reader lands, History plants the lane.
	rows := enterFileHistory(t, tr, tab, "top.go")
	if len(rows) != 2 || rows[0].Message != "the second touch" || rows[1].Message != "fixture" {
		t.Fatalf("the lane listed %+v, want the two top.go commits newest first", rows)
	}
	// The rows render newest first (texts in order), with the back out.
	if !tr.HasText("Back to file") {
		t.Errorf("the lane head never showed its back: %v", tr.Texts())
	}
	texts := tr.Texts()
	iNew, iRoot := -1, -1
	for i, s := range texts {
		if s == "the second touch" && iNew < 0 {
			iNew = i
		}
		if s == "fixture" && iRoot < 0 {
			iRoot = i
		}
	}
	if iNew < 0 || iRoot < 0 || iNew > iRoot {
		t.Errorf("the lane's rows are out of walk order: the second touch@%d, fixture@%d", iNew, iRoot)
	}

	// Pick a row: the card lands through the SHARED renderer, the
	// changeset narrowed to the one watched file under its count line.
	if err := tr.Click("the second touch"); err != nil {
		t.Fatalf("row pick: %v (texts %v)", err, tr.Texts())
	}
	tab.mu.Lock()
	sel := tab.fileHistSel
	tab.mu.Unlock()
	if sel == "" {
		t.Fatalf("the row pick never landed in the lane's selection")
	}
	deadline := time.Now().Add(slowWait(8 * time.Second))
	for {
		tab.mu.Lock()
		loaded, filesFor := len(tab.commitFiles) > 0, tab.commitFilesLoadedFor
		tab.mu.Unlock()
		if loaded && filesFor == sel {
			break
		}
		pump(tr, 2)
		if time.Now().After(deadline) {
			t.Fatalf("the card's changeset never landed (filesFor %q)", filesFor)
		}
	}
	if n := func() int {
		tab.mu.Lock()
		defer tab.mu.Unlock()
		return len(tab.commitFiles)
	}(); n != 1 {
		t.Errorf("the second touch's changeset = %d files, want 1", n)
	}
	pump(tr, 3)
	if !tr.HasText("1 file changed in this commit") {
		t.Errorf("the narrowed count line never showed: %v", tr.Texts())
	}
	if tr.HasText("2 files") || tr.HasText("2 file changed") {
		t.Errorf("the lane's card leaked the count of another lane's wording: %v", tr.Texts())
	}

	// The stat row opens the narrow diff in place.
	if err := tr.Click("+1"); err != nil {
		t.Fatalf("stat row click: %v (texts %v)", err, tr.Texts())
	}
	pump(tr, 2)
	tab.mu.Lock()
	patchOpen, pathNow, selNow := tab.fileHistPatchOpen, tab.fileHistPath, tab.fileHistSel
	tab.mu.Unlock()
	if !patchOpen || pathNow != "top.go" || selNow != sel {
		t.Fatalf("the stat row's write landed wrong: open %v, path %q, sel %q", patchOpen, pathNow, selNow)
	}
	deadline = time.Now().Add(slowWait(8 * time.Second))
	var pd *diff.Pair
	for {
		pd = tab.fileHistPatchSnapshot()
		if pd != nil {
			break
		}
		pump(tr, 2)
		if time.Now().After(deadline) {
			t.Fatalf("the narrowed patch never landed for %v", sel)
		}
	}
	if pd.Binary || pd.Truncated {
		t.Fatalf("the narrowed diff never landed a text pair")
	}
	// The patch face asserts on the landed pair's texts.
	if !strings.Contains(pd.New, "// the second known line") {
		t.Errorf("the narrowed patch missed the new line: new side %q", pd.New)
	}
	if !tr.HasText("Back to commit details") {
		t.Errorf("the lane's patch face never rose: %v", tr.Texts())
	}

	// The back chain walks the scalars down: the patch back returns the
	// card, the card's back the list, the list's the reader.
	if err := tr.Click("Back to commit details"); err != nil {
		t.Fatalf("patch back: %v (texts %v)", err, tr.Texts())
	}
	pump(tr, 3)
	if !tr.HasText("1 file changed in this commit") {
		t.Errorf("the card never came back: %v", tr.Texts())
	}
	if err := tr.Click("Back to the commit list"); err != nil {
		t.Fatalf("card back: %v (texts %v)", err, tr.Texts())
	}
	pump(tr, 3)
	if !tr.HasText("the second touch") || !tr.HasText("Back to file") {
		t.Errorf("the list never came back: %v", tr.Texts())
	}
	tab.mu.Lock()
	path, selNow, patch := tab.fileHistPath, tab.fileHistSel, tab.fileHistPatchOpen
	tab.mu.Unlock()
	if path != "top.go" || selNow != "" || patch {
		t.Fatalf("the list state survived the card back wrong: %q/%q/%v", path, selNow, patch)
	}
	if err := tr.Click("Back to file"); err != nil {
		t.Fatalf("lane back: %v", err)
	}
	pump(tr, 3)
	tab.mu.Lock()
	unbound := tab.fileHistPath
	tab.mu.Unlock()
	if unbound != "" {
		t.Fatalf("the lane never unbound: %q", tab.fileHistPath)
	}
	// A tree re-pick hands the surface back to the reader.
	if err := tr.Click("top.go"); err != nil {
		t.Fatalf("re-activate the code tab: %v (texts %v)", err, tr.Texts())
	}
	waitReaderDoc(t, tr, tab, "top.go")
	pump(tr, 2)
	tab.mu.Lock()
	activeNow := tab.activeFile
	tab.mu.Unlock()
	if activeNow != 0 {
		t.Fatalf("the code tab never took the face back: active %d", activeNow)
	}
	if st := activeReaderState(tab); st == nil || !strings.Contains(st.Buffer.String(), "the second known line") {
		t.Errorf("the reader never returned: editor state %v", st != nil)
	}

	// A moved file pick unbinds the lane; a dir row only toggles.
	rows = enterFileHistory(t, tr, tab, "empty.txt")
	if len(rows) != 1 {
		t.Fatalf("empty.txt's walk = %+v, want the root commit", rows)
	}
	if err := tr.Click("top.go"); err != nil {
		t.Fatalf("file re-pick: %v", err)
	}
	pump(tr, 2)
	tab.mu.Lock()
	after := tab.fileHistPath
	tab.mu.Unlock()
	if after != "" {
		t.Fatalf("a tree re-pick kept the lane bound to %q", after)
	}
}

// TestFileHistoryCacheClears checks every HEAD-moving verb clears the
// lane.
func TestFileHistoryCacheClears(t *testing.T) {
	tr, tab, dir := openFileHistFlow(t)
	assertCleared := func(stage string) {
		t.Helper()
		tab.mu.Lock()
		bound, rows, indexOf := tab.fileHistPath, tab.fileHistRows, tab.treeIndex
		tab.mu.Unlock()
		if bound != "" || rows != nil || indexOf != nil {
			t.Fatalf("%s: the lane stuff did not clear (bound %q, rows %v)", stage, bound, rows)
		}
	}
	plant := func() []git.CommitRow {
		return enterFileHistory(t, tr, tab, "top.go")
	}

	// undoLast: the repaired tail clears with refreshAll.
	plant()
	tab.undoLast("", func(msg string) { tab.commitMsg.Set(msg) })
	assertCleared("undoLast")

	// commitStaged: a real staged change, then the in-app commit.
	plant()
	if err := writeWorktreeFile(dir+"/top.go", "package top\n\n// the third known line\n"); err != nil {
		t.Fatalf("write: %v", err)
	}
	tab.mu.Lock()
	b := tab.backend
	tab.mu.Unlock()
	if err := b.Stage(context.Background(), "top.go"); err != nil {
		t.Fatalf("stage: %v", err)
	}
	tab.commitStaged("the clear one")
	assertCleared("commitStaged")

	// amendLast: reword the tip, the caches follow the moved HEAD.
	plant()
	tab.amendLast("the reworded tip")
	assertCleared("amendLast")

	// checkout: a second branch sits waiting; the switch refreshes all.
	if err := writeWorktreeFile(dir+"/top.go", "package top\n\n// the fourth known line\n"); err != nil {
		t.Fatalf("write: %v", err)
	}
	tab.mu.Lock()
	b = tab.backend
	tab.mu.Unlock()
	if err := b.Stage(context.Background(), "top.go"); err != nil {
		t.Fatalf("stage: %v", err)
	}
	tab.commitStaged("the fourth touch")
	plant()
	gitRun(t, dir, "branch", "side")
	tab.checkoutBranch("side")
	assertCleared("checkout")
}

// TestFileHistoryAsyncSource pins the lane's async binding: the mounted
// lane holds the walk source the loader resolves into, and leaving the
// lane releases it so a stale landing cannot reach a later mount.
func TestFileHistoryAsyncSource(t *testing.T) {
	tr, tab, _ := openFileHistFlow(t)
	enterFileHistory(t, tr, tab, "top.go")
	tab.mu.Lock()
	src, key, head := tab.fileHistWalkSrc, tab.fileHistWalkSrcKey, tab.treeHead
	tab.mu.Unlock()
	if src == nil || key != head+"\x00top.go" {
		t.Fatalf("the mounted lane bound src=%v key=%q, want key %q", src, key, head+"\x00top.go")
	}
	if err := tr.Click("Back to file"); err != nil {
		t.Fatalf("back to file: %v", err)
	}
	deadline := time.Now().Add(5 * time.Second)
	for {
		tab.mu.Lock()
		released := tab.fileHistWalkSrc == nil && tab.fileHistWalkSrcKey == ""
		tab.mu.Unlock()
		if released {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("leaving the lane did not release its walk source")
		}
		pump(tr, 1)
	}
}

// TestFileHistoryEmptyWatch checks the empty watch note.
func TestFileHistoryEmptyWatch(t *testing.T) {
	tr, tab, _ := openFileHistFlow(t)
	// Pick a file so the lane's entrance is the real one, then point
	// the binding at a path that exists nowhere: an honest empty walk.
	enterFileHistory(t, tr, tab, "empty.txt")
	tab.mu.Lock()
	tab.fileHistPath, tab.fileHistSel, tab.fileHistPatchOpen = "never/committed.md", "", false
	tab.mu.Unlock()
	app.invalidate()
	rows := waitFileHistory(t, tr, tab, "never/committed.md")
	if len(rows) != 0 {
		t.Fatalf("the empty walk answered %v", rows)
	}
	pump(tr, 4)
	// The empty voice is one centered muted line.
	if !tr.HasText("No commits touch this file yet") {
		t.Errorf("the empty state never showed its honest line: %v", tr.Texts())
	}
}

// name2 builds a capture name: the ledger's index prefix, the face and
// the appearance ("26-filehist-list-light.png").
func name2(base int, face, suffix string) string {
	return fmt.Sprintf("%d-filehist-%s-%s.png", base, face, suffix)
}

// openFileHistBlockProbe boots the Files view exactly the flow test's
// own way (filehist_test.go's openFileHistFlow) but under the caller's
// appearance: the dark flag is set BEFORE any frame pumps — the PNG
// captures in this file turn the flag once per probe (W3's capture
// lesson: a missed flip poisons the pixel read).
func openFileHistBlockProbe(t *testing.T, dark bool) (*ui.Tester, *workspaceTab, string) {
	t.Helper()
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git not installed")
	}
	dir := filesFixtureRepo(t)
	if err := writeWorktreeFile(dir+"/top.go", "package top\n\n// the second known line\n"); err != nil {
		t.Fatalf("write top.go: %v", err)
	}
	gitRun(t, dir, "add", "top.go")
	gitRun(t, dir, "commit", "-q", "-m", "the second touch")
	resetAppState()
	tr := ui.NewTester(app.view, float32(1100), float32(720))
	tr.SetDark(dark)
	if err := app.openTab(dir); err != nil {
		t.Fatalf("open: %v", err)
	}
	t.Cleanup(resetAppState)
	tab := app.tab()
	tab.viewSel = viewFiles
	app.invalidate()
	pump(tr, 6)
	return tr, tab, dir
}

// waitFileHistCard pumps until the shared body's changeset lands for the
// pick — the card's narrowed count row rides the loader, not the click
// (TestFileHistoryFlow's own wait, factored for the block assertions).
func waitFileHistCard(t *testing.T, tr *ui.Tester, tab *workspaceTab, sel string) {
	t.Helper()
	deadline := time.Now().Add(slowWait(8 * time.Second))
	for {
		tab.mu.Lock()
		loaded, filesFor := len(tab.commitFiles) > 0, tab.commitFilesLoadedFor
		tab.mu.Unlock()
		if loaded && filesFor == sel {
			return
		}
		pump(tr, 2)
		if time.Now().After(deadline) {
			t.Fatalf("the card's changeset never landed (filesFor %q)", filesFor)
		}
	}
}

// TestFileHistBlockStates walks the scalar chain and pins each face's
// block shell: the list card, the shared commit card under its chromeEdge
// breathing, the patch card. Each plate answers Find by its label with a
// living rect, each neighbor face's plate stays down, and the card
// face's seams read the rim the caller laid — the discriminating
// gap the old flat face could not show (recon W2's discipline).
func TestFileHistBlockStates(t *testing.T) {
	tr, tab, _ := openFileHistBlockProbe(t, true)

	// The list: the plate with the lane's head as its own and the walk's
	// rows alive; the detail plate must stay down.
	rows := enterFileHistory(t, tr, tab, "top.go")
	if len(rows) != 2 || rows[0].Message != "the second touch" || rows[1].Message != "fixture" {
		t.Fatalf("the lane listed %+v, want the two top.go commits newest first", rows)
	}
	p, ok := tr.Find("filehist list card")
	if !ok {
		t.Fatalf("the list card's shell is missing: %v", tr.Texts())
	}
	if p.W <= 0 || p.H <= 0 {
		t.Errorf("the list card's rect is empty (%.1fx%.1f)", p.W, p.H)
	}
	// The card's right edge keeps one window rim and the plate border.
	winW := float32(tr.Image().Bounds().Dx())
	sz := sizes()
	right := p.X + p.W
	if d := winW - sz.Pad - sz.HairlineW - right; d < -1 || d > 1 {
		t.Errorf("dark: the list card's right rim is not real (card right %.1f, want window %v - rim %v - border %v; off %.1f)", right, winW, sz.WindowRim, sz.HairlineW, d)
	}
	// The card top seats at the strip's bottom, under the paper edge.
	if !within(p.Y, sz.Strip+sz.Pad+sz.HairlineW, 1) {
		t.Errorf("dark: the list card's top seam sits %.1f, want strip %v + window pad %v + paper edge %v", p.Y, sz.Strip, sz.Pad, sz.HairlineW)
	}
	// The bottom books two voices (faceBottomRim): panel up → the
	// single-sided 12 rent to the terminal card; panel down → the
	// window-edge rim above the status band (plate border included).
	winH := float32(tr.Image().Bounds().Dy())
	if tm, okm := tr.Find("Terminal card"); okm {
		if d := tm.Y - (p.Y + p.H); d < sz.ChromeEdge-1 || d > sz.ChromeEdge+1 {
			t.Errorf("dark: the bottom seam sits %.1f, want the single-sided 间隔 rent (%v±1)", d, sz.ChromeEdge)
		}
	} else if d := winH - sz.StatusH - sz.Pad - sz.ChromeEdge - sz.HairlineW - (p.Y + p.H); d < -1 || d > 1 {
		t.Errorf("dark: the closed-panel bottom rim is not real (card bottom %.1f, off %.1f)", p.Y+p.H, d)
	}
	if !tr.HasText("Back to file") {
		t.Errorf("the list head lost its way out: %v", tr.Texts())
	}
	if _, ok := tr.Find("commit card"); ok {
		t.Errorf("the detail plate showed beside the list face")
	}
	// The plate's own anatomy on the painted frame (diff_block_test.go's
	// corner pins): the blockRadius cut rounds both corner pairs and the
	// top edge is not the bare face — the hairlineStrong edge rides it.
	tk := tokens(true)
	x0, y0 := int(p.X), int(p.Y)
	y1 := int(p.Y + p.H)
	img := tr.Image()
	if got := img.RGBAAt(x0+2, y0+2); pxIs(got, tk.Surface) {
		t.Errorf("dark: the list card's corner at (2,2) reads the face — the blockRadius cut is not rounding")
	}
	// The face sample reads the shelf under the tab band.
	if got := img.RGBAAt(x0+3, y0+int(sz.TabRowH)+4); !pxIs(got, tk.Surface) {
		t.Errorf("dark: (3,band+4) misses the face (%v) — the plate's corner is not the float tier's 12", got)
	}
	if got := img.RGBAAt(x0+2, y1-2); pxIs(got, tk.Surface) {
		t.Errorf("dark: the bottom corner reads the face — the plate's rounding cuts one pair only")
	}
	if got := img.RGBAAt(x0+int(p.W)/2, y0); pxIs(got, tk.Surface) {
		t.Errorf("dark: the top edge reads the bare face — the hairlineStrong edge is not riding the plate")
	}

	// The lane head is the plate's first row, inset one hairline.
	if err := tr.Click("the second touch"); err != nil {
		t.Fatalf("row pick: %v (texts %v)", err, tr.Texts())
	}
	tab.mu.Lock()
	sel := tab.fileHistSel
	tab.mu.Unlock()
	if sel == "" {
		t.Fatalf("the row pick never landed in the lane's selection")
	}
	waitFileHistCard(t, tr, tab, sel)
	pump(tr, 3)
	if !tr.HasText("1 file changed in this commit") {
		t.Errorf("the narrowed count row never showed: %v", tr.Texts())
	}
	if _, ok := tr.Find("filehist list card"); ok {
		t.Errorf("the list plate survived the pick")
	}
	card, ok := tr.Find("commit card")
	if !ok {
		t.Fatalf("the detail plate is missing: %v", tr.Texts())
	}
	head, ok := tr.Find("card head COMMIT")
	if !ok {
		t.Fatalf("the detail card's 40px head is missing: %v", tr.Texts())
	}
	pad := sizes().HairlineW
	if d := head.X - card.X; d < 0 || d > pad+0.5 {
		t.Errorf("the head's first-row offset %.1f — want the plate's own hairline border", d)
	}
	// The detail card and lane list wear the uniform 40px head.
	if d := head.H - sizes().CardHead; d < -0.5 || d > 0.5 {
		t.Errorf("the detail head's height %.1f off the card head's %v", head.H, sizes().CardHead)
	}
	if !tr.HasText("Copy hash") {
		t.Errorf("the detail head's copy ghost is missing: %v", tr.Texts())
	}
	// The card face shares the top seam too (finding 1's same margin
	// idiom) — pin it against the seamTop family pass.
	if !within(card.Y, sz.Strip+sz.Pad+sz.HairlineW, 1) {
		t.Errorf("dark: the commit card's top seat %.1f, want strip %v + window pad %v + paper edge %v", card.Y, sz.Strip, sz.Pad, sz.HairlineW)
	}
	// The head rides one tab band below the plate's content edge.
	wantHeadOff := pad + sz.TabRowH
	if d := head.Y - card.Y; d < wantHeadOff-0.5 || d > wantHeadOff+0.5 {
		t.Errorf("the head's first-row offset %.1f — want the strip band %v + the plate's own hairline border %v", d, sz.TabRowH, pad)
	}

	// The patch: its own plate rises, the detail plate goes down, the
	// drawn hairline's seat (the head floor) speaks through its back.
	if err := tr.Click("+1"); err != nil {
		t.Fatalf("stat row click: %v (texts %v)", err, tr.Texts())
	}
	pump(tr, 2)
	tab.mu.Lock()
	patchOpen := tab.fileHistPatchOpen
	tab.mu.Unlock()
	if !patchOpen {
		t.Fatalf("the stat row's write never landed")
	}
	waitFileHistPatch(t, tr, tab, sel, "top.go")
	pp, ok := tr.Find("filehist patch card")
	if !ok {
		t.Fatalf("the patch card's shell is missing: %v", tr.Texts())
	}
	if pp.W <= 0 || pp.H <= 0 {
		t.Errorf("the patch card's rect is empty (%.1fx%.1f)", pp.W, pp.H)
	}
	if _, ok := tr.Find("commit card"); ok {
		t.Errorf("the detail plate showed under the patch face")
	}
	// The patch card seats on the same seamTop family pass (finding 1's
	// third face, one margin idiom carried through the lane).
	if !within(pp.Y, sz.Strip+sz.Pad+sz.HairlineW, 1) {
		t.Errorf("dark: the patch card's top seat %.1f, want strip %v + window pad %v + paper edge %v", pp.Y, sz.Strip, sz.Pad, sz.HairlineW)
	}
	if !tr.HasText("Back to commit details") {
		t.Errorf("the patch head lost its back: %v", tr.Texts())
	}

	// The back chain returns each face with its plate intact.
	if err := tr.Click("Back to commit details"); err != nil {
		t.Fatalf("patch back: %v (texts %v)", err, tr.Texts())
	}
	pump(tr, 3)
	if _, ok := tr.Find("commit card"); !ok {
		t.Errorf("the card face never came back: %v", tr.Texts())
	}
	if err := tr.Click("Back to the commit list"); err != nil {
		t.Fatalf("card back: %v (texts %v)", err, tr.Texts())
	}
	pump(tr, 3)
	if _, ok := tr.Find("filehist list card"); !ok {
		t.Errorf("the list face never came back: %v", tr.Texts())
	}
}

// TestFileHistBlockPNGCaptures writes the three faces' light/dark pairs
// into /tmp/diagnostics-png (26-28 light, 29-31 dark) for the lead's pixel
// read — the float read's seam+corner+cast and the scroll's round clip
// are the human eye's account; the test asserts the plate and its texts
// landed before each capture, never opening the images itself. Each
// appearance boots ITS OWN probe, the dark flag set before the first
// frame pumps (W3's capture lesson).
func TestFileHistBlockPNGCaptures(t *testing.T) {
	for _, dark := range []bool{false, true} {
		suffix := "light"
		base := 26
		if dark {
			suffix = "dark"
			base = 29
		}
		tr, tab, _ := openFileHistBlockProbe(t, dark)

		// The list face.
		enterFileHistory(t, tr, tab, "top.go")
		if _, ok := tr.Find("filehist list card"); !ok {
			t.Fatalf("%s: the list card never showed: %v", suffix, tr.Texts())
		}
		diagnosticsPNG(t, tr, name2(base, "list", suffix))

		// The card face: the pick plus the changeset landing.
		if err := tr.Click("the second touch"); err != nil {
			t.Fatalf("%s row pick: %v (texts %v)", suffix, err, tr.Texts())
		}
		tab.mu.Lock()
		sel := tab.fileHistSel
		tab.mu.Unlock()
		waitFileHistCard(t, tr, tab, sel)
		pump(tr, 3)
		if !tr.HasText("1 file changed in this commit") {
			t.Fatalf("%s: the card face never landed its count row: %v", suffix, tr.Texts())
		}
		diagnosticsPNG(t, tr, name2(base+1, "card", suffix))

		// The patch face: the stat row opens the narrowed diff.
		if err := tr.Click("+1"); err != nil {
			t.Fatalf("%s stat row click: %v (texts %v)", suffix, err, tr.Texts())
		}
		pump(tr, 2)
		waitFileHistPatch(t, tr, tab, sel, "top.go")
		if _, ok := tr.Find("filehist patch card"); !ok {
			t.Fatalf("%s: the patch card never showed: %v", suffix, tr.Texts())
		}
		diagnosticsPNG(t, tr, name2(base+2, "patch", suffix))
	}
}

// hWait polls a condition inside pumped frames; the loaders land on
// background goroutines, so the probes ride the card_phantom idiom
// (deadline + Frame series) instead of a fixed frame count.
func hWait(t *testing.T, tr *ui.Tester, want func() bool, what string) {
	t.Helper()
	deadline := time.Now().Add(slowWait(6 * time.Second))
	for time.Now().Before(deadline) {
		tr.Frame()
		time.Sleep(25 * time.Millisecond)
		if want() {
			return
		}
	}
	t.Fatalf("the wait never answered: %s (texts %v)", what, tr.Texts())
}

// hWaitCommits waits the history walk to publish rows.
func hWaitCommits(t *testing.T, tr *ui.Tester) []git.CommitRow {
	t.Helper()
	hWait(t, tr, func() bool {
		if wt := app.tab(); wt != nil {
			return len(wt.commitsSnapshot()) > 0
		}
		return false
	}, "commits")
	return app.tab().commitsSnapshot()
}

// hWaitFileHist waits the filehistory lane's walk to land for a path.
func hWaitFileHist(t *testing.T, tr *ui.Tester, path string) []git.CommitRow {
	t.Helper()
	wt := app.tab()
	hWait(t, tr, func() bool {
		wt.mu.Lock()
		defer wt.mu.Unlock()
		return wt.fileHistKey != "" && wt.fileHistKey == wt.treeHead+"\x00"+path && len(wt.fileHistRows) > 0
	}, "filehist rows for "+path)
	wt.mu.Lock()
	defer wt.mu.Unlock()
	return append([]git.CommitRow(nil), wt.fileHistRows...)
}

// ---- D1: the working band's left-rim ledger — does every face speak
// paneLeftRim in both sidebar states? (historyPane / commitDiffPane
// book windowRim on the LEFT; workPane / the terminal seats speak the
// paneLeftRim ledger.) ----

func TestFileHistoryRimLedger(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git not installed")
	}
	for _, dark := range []bool{false, true} {
		name := "light"
		if dark {
			name = "dark"
		}
		t.Run(name, func(t *testing.T) {
			tr, dir := pSetup(t, 1100, 720, dark)
			wt := app.tab()
			commits := hWaitCommits(t, tr)
			tip := commits[0].Hash

			measure := func(tag string) {
				p := func(k string) ui.Rect {
					r, ok := tr.Find(k)
					if !ok {
						t.Logf("D1 %s %s: '%s' ABSENT", name, tag, k)
						return ui.Rect{}
					}
					return r
				}
				// workPane reference: un-picked Changes face
				wt.viewSel = viewChanges
				app.invalidate()
				wt.selFile = "code.go"
				app.invalidate()
				pump(tr, 6)
				diff := p("diff pane")
				// History landing face (selCommit "" auto-picks the tip:
				// commitByHash's HasPrefix("", …)) — the landed card
				wt.viewSel = viewHistory
				app.invalidate()
				wt.selCommit = ""
				app.invalidate()
				pump(tr, 6)
				land := p("commit card")
				// History explicitly picked (the row click's own state)
				wt.selCommit = tip
				app.invalidate()
				pump(tr, 8)
				card := p("commit card")
				// commit patch — the merge tip's changeset is feature.go
				hWait(t, tr, func() bool {
					wt.mu.Lock()
					defer wt.mu.Unlock()
					return wt.commitFilesLoadedFor == tip
				}, "changeset for tip")
				wt.selCommitFile = "feature.go"
				app.invalidate()
				pump(tr, 8)
				patch := p("commit patch card")
				// close the patch before the Graph read (the patch face
				// would otherwise answer the Graph landing)
				wt.selCommitFile = ""
				app.invalidate()
				pump(tr, 4)
				// Graph (landing face; leave selCommit at the pick)
				wt.viewSel = viewGraph
				app.invalidate()
				pump(tr, 6)
				graphCard := p("commit card")
				t.Logf("D1 %s %s: diffPane=%s histLand=%s commitCard=%s patchCard=%s graphCard=%s",
					name, tag, pRect(diff), pRect(land), pRect(card), pRect(patch), pRect(graphCard))
				t.Logf("D1 %s %s deltas: landRef=%.1f cardRef=%.1f patchRef=%.1f graphRef=%.1f",
					name, tag,
					land.X-diff.X, card.X-diff.X, patch.X-diff.X, graphCard.X-diff.X)
			}

			wt.setSidebarWidth(300)
			measure("expanded")
			app.sidebarCollapsed = true
			app.invalidate()
			pump(tr, 6)
			measure("collapsed")
			app.sidebarCollapsed = false
			app.invalidate()
			pump(tr, 4)
			_ = dir
		})
	}
}

// ---- D2: the filehist chain's left rim (chromeEdge unconditional)
// against the same ledger, plus the chain card widths ----

func TestFileHistoryPanelRim(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git not installed")
	}
	resetAppState()
	dir := dumpGitRepo(t)
	if err := app.openTab(dir); err != nil {
		t.Fatalf("open: %v", err)
	}
	tr := ui.NewTester(app.view, float32(1100), float32(720))
	pump(tr, 6)
	wt := app.tab()
	hWaitCommits(t, tr)

	enter := func(tag string) {
		wt.viewSel = viewFiles
		app.invalidate()
		wt.mu.Lock()
		wt.fileHistPath, wt.fileHistSel, wt.fileHistPatchOpen = "", "", false
		wt.mu.Unlock()
		// the reader mounts first and aims the head probe; the binding
		// needs treeHead landed (the walk keys head\x00path)
		hWait(t, tr, func() bool {
			wt.mu.Lock()
			defer wt.mu.Unlock()
			return wt.treeHead != ""
		}, "treeHead")
		wt.mu.Lock()
		wt.fileHistPath, wt.fileHistSel, wt.fileHistPatchOpen = "code.go", "", false
		wt.mu.Unlock()
		rows := hWaitFileHist(t, tr, "code.go")
		pump(tr, 4)
		p := func(k string) ui.Rect {
			r, ok := tr.Find(k)
			if !ok {
				t.Logf("D2 %s: '%s' ABSENT", tag, k)
				return ui.Rect{}
			}
			return r
		}
		list := p("filehist list card")
		// the chain's card level
		wt.mu.Lock()
		wt.fileHistSel = rows[0].Hash
		wt.mu.Unlock()
		app.invalidate()
		pump(tr, 8)
		card := p("commit card")
		// patch level
		wt.mu.Lock()
		wt.fileHistPatchOpen = true
		wt.mu.Unlock()
		app.invalidate()
		pump(tr, 8)
		patch := p("filehist patch card")
		t.Logf("D2 %s: list=%s card=%s patch=%s", tag, pRect(list), pRect(card), pRect(patch))
		t.Logf("D2 %s deltas: cardList=%.1f patchList=%.1f listW=%.1f cardW=%.1f patchW=%.1f",
			tag, card.X-list.X, patch.X-list.X, list.W, card.W, patch.W)
	}

	app.sidebarCollapsed = false
	wt.setSidebarWidth(300)
	app.invalidate()
	pump(tr, 6)
	enter("expanded")
	app.sidebarCollapsed = true
	app.invalidate()
	pump(tr, 6)
	enter("collapsed")
	app.sidebarCollapsed = false
	app.invalidate()
	pump(tr, 4)
	_ = dir
}

// ---- D3: the graph's geometry -- dot column vs lane-line column, dot
// radius, the HEAD ring, line-through-dot continuity, and the parent
// edge's mid-point (it assumes a rightward join) -- at dpr1 and dpr2.
// The rows carry no label, so each probed row is clicked by its subject
// and its rect read off the sunken2 wash inside the list card. ----

func TestFileHistoryGraphPixels(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git not installed")
	}
	for _, sc := range []int{1, 2} {
		t.Run(fmt.Sprintf("dpr%d", sc), func(t *testing.T) {
			tr, dir := pSetup(t, 1100, 720, false)
			tr.SetScale(float32(sc))
			pump(tr, 6)
			wt := app.tab()
			rows := hWaitCommits(t, tr)
			wt.viewSel = viewGraph
			app.invalidate()
			pump(tr, 8)
			g := wt.graphData.g
			tk := tokens(false)
			scale := float32(sc)

			laneColors := graphLaneColors(tk)
			listCard, ok := tr.Find("list column card")
			if !ok {
				t.Fatalf("D3 the list card never showed: %v", tr.Texts())
			}
			laneXDip := func(rowX float32, l int) float32 {
				return rowX + float32(8) + 3 + float32(l)*float32(9) // pad+3+lane*stride (sz.pad, graphBody's own)
			}
			near := func(c color.RGBA, want style.Color) bool {
				return absI(int(c.R), int(want.R)) <= 48 && absI(int(c.G), int(want.G)) <= 48 && absI(int(c.B), int(want.B)) <= 48
			}
			// rowRect clicks a row and reads its selected band.
			rowRect := func(subject string) ui.Rect {
				if err := tr.Click(subject); err != nil {
					t.Fatalf("D3 dpr%d: the graph row %q never showed: %v", sc, subject, tr.Texts())
				}
				pump(tr, 4)
				rr, ok := selectedRowBand(tr.Image(), listCard, int(scale), tk)
				if !ok {
					t.Fatalf("D3 dpr%d: no selected shelf band for %q", sc, subject)
				}
				return rr
			}
			img := tr.Image()

			// walk the layout to log the fixture's shape
			for i, gr := range g {
				t.Logf("D3 dpr%d row%d %s lane=%d links=%v dead=%v top-has=%v after-has=%v",
					sc, i, rows[i].Hash[:7], gr.lane, gr.links, gr.dead,
					len(gr.topHashes) > gr.lane && gr.topHashes[gr.lane] != "",
					len(gr.afterHashes) > gr.lane && gr.afterHashes[gr.lane] != "")
			}

			// (a) the HEAD ring: the tip row's dot run across x (row
			// picked: the punch core reads the shelf)
			r0 := rowRect(rows[0].Message)
			cx := laneXDip(r0.X, g[0].lane) * scale
			cy := (r0.Y + r0.H/2) * scale
			t.Logf("D3 dpr%d HEAD row=%s dot center device=(%.0f,%.0f) ringR=%.1f dip rowH=%.1f",
				sc, rows[0].Hash[:7], cx, cy, float32(2.6)+2.2, r0.H)
			run := ""
			for x := int(cx) - 8; x <= int(cx)+8; x++ {
				c := img.RGBAAt(x, int(cy))
				switch {
				case near(c, laneColors[g[0].lane%len(laneColors)]):
					run += "R"
				case near(c, tk.Sunken):
					run += "."
				default:
					run += " "
				}
			}
			t.Logf("D3 dpr%d HEAD x-run [-8..+8]: %s", sc, run)

			// (b) a plain dot's radius + the lane line's column under it
			for i := 1; i < len(g); i++ {
				gr := g[i]
				if len(gr.topHashes) <= gr.lane || gr.topHashes[gr.lane] == "" {
					continue
				}
				rr := rowRect(rows[i].Message)
				lx := laneXDip(rr.X, gr.lane)
				img2 := tr.Image()
				cy2 := (rr.Y + rr.H/2) * scale
				n := 0
				for x := int(lx*scale) - 8; x <= int(lx*scale)+8; x++ {
					if near(img2.RGBAAt(x, int(cy2)), laneColors[gr.lane%len(laneColors)]) {
						n++
					}
				}
				t.Logf("D3 dpr%d row%d lane%d dot ink-run=%.1f dip (want ~%.1f)", sc, i, gr.lane,
					float32(n)/scale, 2*float32(2.6))
				best, bestN := -1, -1
				for x := int(lx*scale) - 6; x <= int(lx*scale)+6; x++ {
					cnt := 0
					for y := int(rr.Y*scale) + 1; y < int((rr.Y+rr.H/2)*scale)-2*sc; y++ {
						if near(img2.RGBAAt(x, y), laneColors[gr.lane%len(laneColors)]) {
							cnt++
						}
					}
					if cnt > bestN {
						best, bestN = x, cnt
					}
				}
				t.Logf("D3 dpr%d row%d lane%d line col=%d want=%.0f (off %.1f)", sc, i, gr.lane,
					best, lx*scale, float32(best)-lx*scale)
				break
			}

			// (c) the parent edge's mid-point: the draw steps
			// +laneStride/2 from the SOURCE lane regardless of the join's
			// direction -- a LEFTWARD join (k < lane) should bow right of
			// the source line first. The edge ink speaks laneColors[k].
			for i := range g {
				gr := g[i]
				for _, k := range gr.links {
					if k < 0 || k == gr.lane || k >= len(gr.afterHashes) {
						continue
					}
					kind := "right join"
					if k < gr.lane {
						kind = "LEFT join"
					}
					rr := rowRect(rows[i].Message)
					img3 := tr.Image()
					sx := laneXDip(rr.X, gr.lane)
					kx := laneXDip(rr.X, k)
					ink := 0
					maxX := 0
					for y := int((rr.Y+rr.H/2)*scale) + 2*sc; y < int((rr.Y+rr.H)*scale)-1; y++ {
						for x := int(sx*scale) + 2*sc; x <= int(sx*scale)+int(6*scale); x++ {
							if near(img3.RGBAAt(x, y), laneColors[k%len(laneColors)]) {
								ink++
								if x > maxX {
									maxX = x
								}
							}
						}
					}
					t.Logf("D3 dpr%d row%d %s lane%d->lane%d (src x=%.0f dst x=%.0f): ink right of src+2 = %d px, maxX-src=%.1f dip (mid-point steps +%.1f)",
						sc, i, kind, gr.lane, k, sx*scale, kx*scale, ink, float32(maxX)-sx*scale, float32(9)/2)
				}
			}

			// (d) line-through-dot continuity across the row boundary:
			// the vertical below row i meets row i+1's at the same column.
			for i := 0; i+1 < len(g) && i < 2; i++ {
				gr := g[i]
				if len(gr.afterHashes) <= gr.lane || gr.afterHashes[gr.lane] == "" {
					continue
				}
				rr := rowRect(rows[i].Message)
				nr := rowRect(rows[i+1].Message)
				img4 := tr.Image()
				lx := laneXDip(rr.X, gr.lane)
				yMid := int(nr.Y * scale)
				inkA := near(img4.RGBAAt(int(lx*scale), yMid-1), laneColors[gr.lane%len(laneColors)]) ||
					near(img4.RGBAAt(int(lx*scale), yMid-2), laneColors[gr.lane%len(laneColors)])
				inkB := near(img4.RGBAAt(int(lx*scale), yMid), laneColors[gr.lane%len(laneColors)]) ||
					near(img4.RGBAAt(int(lx*scale), yMid+1), laneColors[gr.lane%len(laneColors)])
				t.Logf("D3 dpr%d rows %d->%d lane%d boundary continuity: below=%v above=%v", sc, i, i+1, gr.lane, inkA, inkB)
			}
			_ = img
			_ = dir
		})
	}
}

// ---- D4: the history list's columns — the subject's left line across
// rows, the time cell's true right alignment (End), the picked wash's
// geometry, and the detail card's text line vs the rows'. ----

func TestFileHistoryColumns(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git not installed")
	}
	tr, dir := pSetup(t, 1100, 720, false)
	wt := app.tab()
	rows := hWaitCommits(t, tr)
	wt.viewSel = viewHistory
	app.invalidate()
	pump(tr, 6)
	tk := tokens(false)
	sz := sizes()
	listCard, _ := tr.Find("list column card")
	plate, _ := tr.Find("commit card")
	img := tr.Image()

	// rowRect clicks by subject and locates the selected band.
	rowRect := func(subject string) ui.Rect {
		if err := tr.Click(subject); err != nil {
			t.Fatalf("D4: the history row %q never showed: %v", subject, tr.Texts())
		}
		pump(tr, 4)
		rr, ok := selectedRowBand(tr.Image(), listCard, scaleD4, tk)
		if !ok {
			t.Fatalf("D4: no selected shelf band for %q", subject)
		}
		return rr
	}

	probe := func(subject string) {
		r := rowRect(subject)
		img = tr.Image()
		// subject ink left: inkBox in the row's leading window, voice ink
		lMsg := inkBoxT(img, ui.Rect{X: r.X + 2, Y: r.Y, W: sz.TimeCol * 3, H: r.H}, voice3(tk.Ink))
		// time cell: inkBox over the trailing timeCol window, voice faint
		faint := voice3(tk.Faint)
		_, _, _, tRight := inkBox(img, ui.Rect{X: r.X + r.W - sz.TimeCol - 1, Y: r.Y, W: sz.TimeCol + 1, H: r.H}, faint)
		// hash cell: 7-char mono faint text left of the time cell
		_, _, _, hRight := inkBox(img, ui.Rect{X: r.X + r.W - sz.TimeCol - 60, Y: r.Y, W: 60, H: r.H}, faint)
		washL, washR := int(r.X), int(r.X+r.W-1)
		t.Logf("D4 %q: row=([%d..%d] y %.0f h %.1f) subjectLeft=%d (want row+%.0f) timeRight=%d hRight=%d rowRight=%d (time gap=%.0f tol bearing)",
			subject[:min(20, len(subject))], washL, washR, r.Y, r.H, lMsg, sz.Gap, tRight, hRight, washR,
			float32(washR)-float32(tRight))
		// per-column faint ink counts across the row's right half
		cols := ""
		for x := int(r.X) + int(r.W)/2; x <= washR; x++ {
			c := 0
			for y := int(r.Y); y < int(r.Y+r.H); y++ {
				p := img.RGBAAt(x, y)
				if absI(int(p.R), faint[0]) <= 48 && absI(int(p.G), faint[1]) <= 48 && absI(int(p.B), faint[2]) <= 48 {
					c++
				}
			}
			cols += fmt.Sprintf("%d", min(c, 9))
		}
		t.Logf("D4 %q faint ink fold (x=%d..%d): %s", subject[:min(20, len(subject))], int(r.X)+int(r.W)/2, washR, cols)
	}
	// rows 3..5 of the fixture walk carry no ref chips -- measure three
	// to compare the subject line and the time column across heights.
	n := 0
	for i, cm := range rows {
		if len(cm.Refs) == 0 && n < 3 && i > 0 {
			probe(cm.Message)
			n++
		}
	}

	// the detail card's own content line (plate subject at pad 8 after
	// the head/hairline — the alignment_audit pin rides the same scan)
	img = tr.Image()
	cd := flatScanX(img, int(plate.Y)+int(sz.TermHeadH+sz.HairlineW)+14, int(plate.Y)+int(sz.TermHeadH+sz.HairlineW)+48, int(plate.X)+2, int(plate.X)+80)
	t.Logf("D4 detail plate=[%.0f..%.0f] subjectStart=%.0f (plate+pad=%.1f)",
		plate.X, plate.X+plate.W, float32(cd), plate.X+float32(sz.Pad)+float32(sz.HairlineW))
	_ = dir
}

// scaleD4 is the probe's fixed scale (dpr1 keeps the arithmetic exact).
const scaleD4 = 1

// inkBoxT returns just the left edge of a voice box (D4 sugar).
func inkBoxT(img *image.RGBA, r ui.Rect, voices ...[3]int) int {
	_, _, l, _ := inkBox(img, r, voices...)
	return l
}

// ---- D5: the empty voices -- the unborn repository's History seats
// (list note + the headless workPane card) and the filehist lane's
// landed-empty walk (a path no commit touches). ----

func TestFileHistoryUnbornRepo(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git not installed")
	}
	// an UNBORN repository: git init, no commit
	resetAppState()
	dir := t.TempDir()
	if out, err := exec.Command("git", "-C", dir, "init", "-q", "--initial-branch=main").CombinedOutput(); err != nil {
		t.Fatalf("git init: %v %s", err, out)
	}
	if err := app.openTab(dir); err != nil {
		t.Fatalf("open: %v", err)
	}
	tr := ui.NewTester(app.view, float32(1100), float32(720))
	pump(tr, 10)
	wt := app.tab()
	wt.viewSel = viewHistory
	app.invalidate()
	pump(tr, 12)
	t.Logf("D5 unborn texts: loadingNote=%v noCommits=%v emptyCard=%v",
		tr.HasText("Loading history"), tr.HasText("No commits yet"),
		tr.HasText("No commit selected"))
	if p, ok := tr.Find("history pane"); ok {
		card, _ := tr.Find("diff pane")
		t.Logf("D5 unborn: empty history pane card=%s (diff reference=%s delta=%.1f)",
			pRect(p), pRect(card), p.X-card.X)
	} else {
		t.Logf("D5 unborn: 'history pane' ABSENT (texts %v)", tr.Texts())
	}

	// the filehist lane's landed-empty walk: a path no commit touches
	resetAppState()
	dir2 := dumpGitRepo(t)
	if err := app.openTab(dir2); err != nil {
		t.Fatalf("open2: %v", err)
	}
	tr = ui.NewTester(app.view, float32(1100), float32(720))
	pump(tr, 6)
	wt = app.tab()
	wt.viewSel = viewFiles
	app.invalidate()
	hWait(t, tr, func() bool {
		wt.mu.Lock()
		defer wt.mu.Unlock()
		return wt.treeHead != ""
	}, "treeHead")
	wt.mu.Lock()
	wt.fileHistPath, wt.fileHistSel, wt.fileHistPatchOpen = "untracked.txt", "", false
	wt.mu.Unlock()
	hWait(t, tr, func() bool {
		wt.mu.Lock()
		defer wt.mu.Unlock()
		return wt.fileHistKey != "" && wt.fileHistKey == wt.treeHead+"\x00"+"untracked.txt"
	}, "empty walk land")
	pump(tr, 4)
	t.Logf("D5 filehist empty: note=%v listCard=%s (walk landed empty, the honest seat)",
		tr.HasText("No commits touch this file yet"), pRect(mustFind(t, tr, "filehist list card")))
	_ = dir2
}

func absI(a, b int) int {
	if a < b {
		return b - a
	}
	return a - b
}
