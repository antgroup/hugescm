package serow

// compare_ui_test.go covers the reference comparison flow: the History
// row verbs, the branch-picker row verbs, the file list and the
// read-only diff face.

import (
	"encoding/json"
	"fmt"
	"slices"
	"testing"
	"time"

	"github.com/antgroup/hugescm/internal/serow/git"
	"github.com/egoist/mygo/ui"
)

// compareBranchesRepo builds a clean repository with main (+main.txt),
// feature (+feature.txt) and side (at the base commit).
func compareBranchesRepo(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	gitRun(t, dir, "init", "-q", "--initial-branch=main")
	gitRun(t, dir, "config", "user.name", "Tester")
	gitRun(t, dir, "config", "user.email", "tester@example.com")
	gitRun(t, dir, "config", "commit.gpgsign", "false")
	if err := writeWorktreeFile(dir+"/shared.txt", "base\n"); err != nil {
		t.Fatal(err)
	}
	gitRun(t, dir, "add", ".")
	gitRun(t, dir, "commit", "-q", "-m", "base commit")
	base := gitRun(t, dir, "rev-parse", "HEAD")
	gitRun(t, dir, "branch", "side", base)
	gitRun(t, dir, "checkout", "-qb", "feature")
	if err := writeWorktreeFile(dir+"/feature.txt", "feature\n"); err != nil {
		t.Fatal(err)
	}
	gitRun(t, dir, "add", ".")
	gitRun(t, dir, "commit", "-q", "-m", "feature commit")
	gitRun(t, dir, "checkout", "-q", "main")
	if err := writeWorktreeFile(dir+"/main.txt", "main\n"); err != nil {
		t.Fatal(err)
	}
	gitRun(t, dir, "add", ".")
	gitRun(t, dir, "commit", "-q", "-m", "main commit")
	return dir
}

// compareRow finds one landed comparison row by path.
func compareRow(t *testing.T, files []git.CompareFile, path string) git.CompareFile {
	t.Helper()
	for _, f := range files {
		if f.Path == path {
			return f
		}
	}
	t.Fatalf("compare row %q missing: %+v", path, files)
	return git.CompareFile{}
}

// waitCompareFiles waits until the active compare tab lands its rows.
func waitCompareFiles(t *testing.T, tr *ui.Tester, wt *workspaceTab) compareView {
	t.Helper()
	deadline := time.Now().Add(slowWait(8 * time.Second))
	for time.Now().Before(deadline) {
		if ft := wt.activeFileTab(); ft != nil && ft.kind == fileCompare {
			v := wt.compareView()
			if v.filesLoaded {
				pump(tr, 2)
				return wt.compareView()
			}
		}
		pump(tr, 1)
		time.Sleep(20 * time.Millisecond)
	}
	t.Fatalf("compare rows never loaded: active=%+v texts=%v", wt.activeFileTab(), tr.Texts())
	return compareView{}
}

// waitComparePatch waits until the picked file's pair lands.
func waitComparePatch(t *testing.T, tr *ui.Tester, wt *workspaceTab, path string) {
	t.Helper()
	deadline := time.Now().Add(slowWait(8 * time.Second))
	for time.Now().Before(deadline) {
		v := wt.compareView()
		if v.sel == path && v.patchKey == comparePatchCacheKey(v.base, v.head, path) && v.patch != nil {
			pump(tr, 2)
			return
		}
		pump(tr, 1)
		time.Sleep(20 * time.Millisecond)
	}
	t.Fatalf("compare patch for %q never landed: %+v", path, wt.compareView())
}

// compareHistoryAt opens the fixture in History view with a mounted tester.
func compareHistoryAt(t *testing.T, dir string) (*ui.Tester, *workspaceTab) {
	t.Helper()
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
	return tr, wt
}

// TestCompareFromHistoryCommit drives History row → Compare with… → ref
// picker → file list → read-only diff → back.
func TestCompareFromHistoryCommit(t *testing.T) {
	dir := dumpGitRepo(t)
	tr, wt := compareHistoryAt(t, dir)
	const subject = "commit 6: keep the sample history rolling"
	waitFrameText(t, tr, subject)
	if err := tr.RightClick(subject); err != nil {
		t.Fatalf("commit row right-click: %v", err)
	}
	pump(tr, 2)
	if err := chooseMenu(tr, "Compare with…"); err != nil {
		t.Fatalf("compare menu item: %v", err)
	}
	pump(tr, 4)
	waitFrameText(t, tr, "Select a reference to compare with")
	deadline := time.Now().Add(slowWait(5 * time.Second))
	for time.Now().Before(deadline) && !tr.HasText("feature/lane") {
		wt.loadBranches()
		pump(tr, 1)
		time.Sleep(20 * time.Millisecond)
	}
	if err := tr.Click("feature/lane"); err != nil {
		t.Fatalf("pick base: %v (%v)", err, tr.Texts())
	}
	v := waitCompareFiles(t, tr, wt)
	if wt.viewSel != viewChanges {
		t.Errorf("view = %v, want Changes", wt.viewSel)
	}
	if v.base != "feature/lane" || v.head == "" {
		t.Fatalf("sides = %q / %q, want feature/lane / commit", v.base, v.head)
	}
	if !tr.HasText("feature/lane ← " + shortRev(v.head)) {
		t.Errorf("header missed the labels: %v", tr.Texts())
	}
	// feature/lane carries feature.go; the picked base commit does not,
	// so the row reads as a deletion from base to head.
	row := compareRow(t, v.files, "feature.go")
	if row.Mark != "D" {
		t.Errorf("feature.go mark = %q, want D", row.Mark)
	}
	writePNG(t, "vcs-compare-list", tr)
	if err := tr.Click("feature.go"); err != nil {
		t.Fatalf("file row click: %v", err)
	}
	waitComparePatch(t, tr, wt, "feature.go")
	if !tr.HasText("Back to comparison") {
		t.Errorf("diff face missed the back verb: %v", tr.Texts())
	}
	if !tr.HasText("1 / 1") {
		t.Errorf("diff face missed its position: %v", tr.Texts())
	}
	writePNG(t, "vcs-compare-diff", tr)
	if err := tr.Click("Back to comparison"); err != nil {
		t.Fatalf("back click: %v", err)
	}
	pump(tr, 3)
	if v := wt.compareView(); v.sel != "" {
		t.Errorf("back left the selection %q", v.sel)
	}
}

// TestCompareWithWorkingTree opens the worktree comparison from a commit
// row and walks the multi-file list.
func TestCompareWithWorkingTree(t *testing.T) {
	dir := dumpGitRepo(t)
	tr, wt := compareHistoryAt(t, dir)
	const subject = "commit 6: keep the sample history rolling"
	waitFrameText(t, tr, subject)
	if err := tr.RightClick(subject); err != nil {
		t.Fatalf("commit row right-click: %v", err)
	}
	pump(tr, 2)
	if err := chooseMenu(tr, "Compare with Working Tree"); err != nil {
		t.Fatalf("worktree item: %v", err)
	}
	v := waitCompareFiles(t, tr, wt)
	if v.head != "" || v.headLabel != "Working Tree" {
		t.Fatalf("sides = %q/%q (%q/%q), want commit / Working Tree", v.base, v.head, v.baseLabel, v.headLabel)
	}
	if !tr.HasText("← Working Tree") {
		t.Errorf("header missed Working Tree: %v", tr.Texts())
	}
	// The merged HEAD files are additions against commit 6, and the
	// dirty code.go is a modification.
	future := compareRow(t, v.files, "main.go")
	if future.Mark != "A" {
		t.Errorf("main.go mark = %q, want A", future.Mark)
	}
	mod := compareRow(t, v.files, "code.go")
	if mod.Mark != "M" {
		t.Errorf("code.go mark = %q, want M", mod.Mark)
	}
	first := compareRow(t, v.files, "feature.go").Path
	if err := tr.Click(first); err != nil {
		t.Fatalf("file row click: %v", err)
	}
	waitComparePatch(t, tr, wt, first)
	idx := 0
	for i, f := range v.files {
		if f.Path == first {
			idx = i
			break
		}
	}
	if want := fmt.Sprintf("%d / %d", idx+1, len(v.files)); !tr.HasText(want) {
		t.Errorf("position readout missed %q: %v", want, tr.Texts())
	}
	if len(v.files) > 1 {
		second := v.files[(idx+1)%len(v.files)].Path
		if err := tr.Click("Next file"); err != nil {
			t.Fatalf("next file click: %v", err)
		}
		waitComparePatch(t, tr, wt, second)
		if got := wt.compareView().sel; got != second {
			t.Errorf("next file selected %q, want %q", got, second)
		}
	}
}

// TestCompareFromBranchPicker drives the branch and tag row menus inside
// the branch picker, including the merge-base verb.
func TestCompareFromBranchPicker(t *testing.T) {
	dir := compareBranchesRepo(t)
	gitRun(t, dir, "tag", "v1")
	resetAppState()
	t.Cleanup(resetAppState)
	if err := app.openTab(dir); err != nil {
		t.Fatalf("open: %v", err)
	}
	tr := ui.NewTester(app.view, float32(1100), float32(720))
	tr.SetDark(true)
	pump(tr, 10)
	wt := app.tab()

	// Branch row → Compare with merge base: merge-base(main, feature) is
	// the base commit, so feature.txt is an addition.
	if err := tr.Click("Current branch main; switch branch"); err != nil {
		t.Fatalf("branch chip: %v", err)
	}
	pump(tr, 4)
	waitRefs(t, wt, tr, func(_ []git.RemoteBranch, tags []git.TagInfo) bool {
		return slices.ContainsFunc(tags, func(tag git.TagInfo) bool { return tag.Name == "v1" })
	})
	if err := tr.RightClick("feature"); err != nil {
		t.Fatalf("branch row right-click: %v", err)
	}
	pump(tr, 2)
	if err := chooseMenu(tr, "Compare with merge base"); err != nil {
		t.Fatalf("merge-base item: %v", err)
	}
	v := waitCompareFiles(t, tr, wt)
	if v.head != "feature" {
		t.Fatalf("merge-base head = %q, want feature", v.head)
	}
	if !tr.HasText("Merge base ") {
		t.Errorf("header missed the merge-base label: %v", tr.Texts())
	}
	row := compareRow(t, v.files, "feature.txt")
	if row.Mark != "A" || row.Adds != 1 {
		t.Errorf("feature.txt = %+v, want A +1", row)
	}

	// Branch row → Compare with… → pick side as the base.
	if err := tr.Click("Current branch main; switch branch"); err != nil {
		t.Fatalf("branch chip 2: %v", err)
	}
	pump(tr, 4)
	if err := tr.RightClick("feature"); err != nil {
		t.Fatalf("branch row right-click 2: %v", err)
	}
	pump(tr, 2)
	if err := chooseMenu(tr, "Compare with…"); err != nil {
		t.Fatalf("compare item 2: %v", err)
	}
	pump(tr, 4)
	waitFrameText(t, tr, "Select a reference to compare with")
	if err := tr.Click("side"); err != nil {
		t.Fatalf("pick side: %v (%v)", err, tr.Texts())
	}
	v = waitCompareFiles(t, tr, wt)
	if v.base != "side" || v.head != "feature" {
		t.Fatalf("sides = %q/%q, want side/feature", v.base, v.head)
	}
	if !tr.HasText("side ← feature") {
		t.Errorf("header missed side ← feature: %v", tr.Texts())
	}

	// Tag row → Compare with Working Tree: the worktree adds main.txt
	// against the v1 tag, which points at main's tip? v1 tags HEAD=main,
	// so compare v1 with the worktree leaves no tracked changes.
	if err := tr.Click("Current branch main; switch branch"); err != nil {
		t.Fatalf("branch chip 3: %v", err)
	}
	pump(tr, 4)
	if err := tr.RightClick("v1"); err != nil {
		t.Fatalf("tag row right-click: %v", err)
	}
	pump(tr, 2)
	if err := chooseMenu(tr, "Compare with Working Tree"); err != nil {
		t.Fatalf("tag worktree item: %v", err)
	}
	v = waitCompareFiles(t, tr, wt)
	if v.base != "v1" || v.head != "" || v.headLabel != "Working Tree" {
		t.Fatalf("tag compare sides = %q/%q (%q), want v1 / Working Tree", v.base, v.head, v.headLabel)
	}
	if !tr.HasText("No differences") {
		t.Errorf("clean worktree compare missed its empty note: %v", tr.Texts())
	}
}

// TestCompareFromGraphRow drives the same compare verbs from the Graph
// view's commit rows.
func TestCompareFromGraphRow(t *testing.T) {
	dir := dumpGitRepo(t)
	resetAppState()
	t.Cleanup(resetAppState)
	if err := app.openTab(dir); err != nil {
		t.Fatalf("open: %v", err)
	}
	tr := ui.NewTester(app.view, float32(1100), float32(720))
	tr.SetDark(true)
	pump(tr, 10)
	wt := app.tab()
	wt.viewSel = viewGraph
	app.invalidate()
	pump(tr, 6)
	const subject = "commit 6: keep the sample history rolling"
	waitFrameText(t, tr, subject)
	if err := tr.RightClick(subject); err != nil {
		t.Fatalf("graph row right-click: %v", err)
	}
	pump(tr, 2)
	if err := chooseMenu(tr, "Compare with Working Tree"); err != nil {
		t.Fatalf("graph compare item: %v", err)
	}
	v := waitCompareFiles(t, tr, wt)
	if v.head != "" || v.headLabel != "Working Tree" {
		t.Fatalf("graph compare sides = %q/%q (%q)", v.base, v.head, v.headLabel)
	}
}

// TestCompareTabSessionRestores round-trips a compare tab through
// session.json: the revisions, labels and picked file come back.
func TestCompareTabSessionRestores(t *testing.T) {
	dir := compareBranchesRepo(t)
	resetAppState()
	t.Cleanup(resetAppState)
	if err := app.openTab(dir); err != nil {
		t.Fatalf("open: %v", err)
	}
	tr := ui.NewTester(app.view, float32(1100), float32(720))
	pump(tr, 10)
	wt := app.tab()
	app.openCompare(wt, "side", "feature", "side", "feature")
	waitCompareFiles(t, tr, wt)
	if err := tr.Click("feature.txt"); err != nil {
		t.Fatalf("file row click: %v", err)
	}
	waitComparePatch(t, tr, wt, "feature.txt")

	snap := app.sessionSnapshot()
	if len(snap.Tabs) != 1 || len(snap.Tabs[0].OpenFiles) != 1 {
		t.Fatalf("snapshot tabs = %+v", snap.Tabs)
	}
	of := snap.Tabs[0].OpenFiles[0]
	if of.Kind != "compare" || of.Compare == nil ||
		of.Compare.Base != "side" || of.Compare.Head != "feature" ||
		of.Compare.Selected != "feature.txt" {
		t.Fatalf("persisted compare tab = %+v", of)
	}
	body, err := json.Marshal(snap)
	if err != nil {
		t.Fatalf("marshal snapshot: %v", err)
	}
	resetAppState()
	if err := writeSessionFile(body); err != nil {
		t.Fatalf("write session: %v", err)
	}
	app.loadSession()
	wt2 := app.tab()
	if wt2 == nil {
		t.Fatalf("the session restored no tab")
	}
	ft := wt2.activeFileTab()
	if ft == nil || ft.kind != fileCompare {
		t.Fatalf("restored active tab = %+v", ft)
	}
	cv := wt2.compareView()
	if cv.base != "side" || cv.head != "feature" || cv.sel != "feature.txt" ||
		cv.baseLabel != "side" || cv.headLabel != "feature" {
		t.Fatalf("restored compare state = %+v", cv)
	}
}

// TestCompareMergeBaseUnrelatedNote pins the empty-history answer: the
// merge-base compare reports no common ancestor instead of opening an
// empty comparison.
func TestCompareMergeBaseUnrelatedNote(t *testing.T) {
	dir := compareBranchesRepo(t)
	gitRun(t, dir, "checkout", "-q", "--orphan", "lonely")
	gitRun(t, dir, "rm", "-q", "-rf", ".")
	if err := writeWorktreeFile(dir+"/lonely.txt", "lonely\n"); err != nil {
		t.Fatal(err)
	}
	gitRun(t, dir, "add", ".")
	gitRun(t, dir, "commit", "-q", "-m", "lonely root")
	gitRun(t, dir, "checkout", "-q", "main")
	resetAppState()
	t.Cleanup(resetAppState)
	if err := app.openTab(dir); err != nil {
		t.Fatalf("open: %v", err)
	}
	tr := ui.NewTester(app.view, float32(1100), float32(720))
	tr.SetDark(true)
	pump(tr, 10)
	wt := app.tab()
	if err := tr.Click("Current branch main; switch branch"); err != nil {
		t.Fatalf("branch chip: %v", err)
	}
	pump(tr, 4)
	deadline := time.Now().Add(slowWait(5 * time.Second))
	for time.Now().Before(deadline) && !tr.HasText("lonely") {
		wt.loadBranches()
		pump(tr, 1)
		time.Sleep(20 * time.Millisecond)
	}
	if err := tr.RightClick("lonely"); err != nil {
		t.Fatalf("branch right-click: %v", err)
	}
	pump(tr, 2)
	if err := chooseMenu(tr, "Compare with merge base"); err != nil {
		t.Fatalf("merge-base item: %v", err)
	}
	waitFrameText(t, tr, "No common ancestor")
	for _, ft := range wt.openFiles {
		if ft.kind == fileCompare {
			t.Errorf("an empty merge-base opened a compare tab: %+v", ft)
		}
	}
}
