package serow

// filestree_marks_test.go pins the Files tree's status projection and
// renders its two appearances for the eye.

import (
	"os"
	"testing"
	"time"

	"github.com/antgroup/hugescm/internal/serow/git"
	"github.com/egoist/mygo/ui"
)

// TestTreeMarksProjection checks the letter fold and the directory dot.
func TestTreeMarksProjection(t *testing.T) {
	staged := []git.FileEntry{
		{Path: "src/a.go", Marks: "M "},
		{Path: "src/new.go", Marks: "A "},
		{Path: "conflict.txt", Marks: "UU"},
	}
	unstaged := []git.FileEntry{
		{Path: "src/a.go", Marks: " M"},
		{Path: "conflict.txt", Marks: "UU"},
		{Path: "notes.md", Marks: "??"},
		{Path: "gone.txt", Marks: " D"},
		{Path: "untracked dir/", Marks: "??"},
	}
	m := newTreeMarks(staged, unstaged)
	for path, want := range map[string]string{
		"src/a.go":      "M",
		"src/new.go":    "A",
		"conflict.txt":  "C",
		"notes.md":      "U",
		"gone.txt":      "D",
		"top.go":        "", // untouched
		"untracked dir": "", // a directory row reads the dot, not the letter
	} {
		row := filesRow{Path: path}
		m.mark(&row)
		if row.Mark != want {
			t.Errorf("%s: mark = %q, want %q", path, row.Mark, want)
		}
	}
	for _, dir := range []string{"src", "untracked dir"} {
		row := filesRow{Path: dir, Dir: true}
		m.mark(&row)
		if row.Mark != "•" {
			t.Errorf("%s: directory dot = %q, want •", dir, row.Mark)
		}
	}
	clean := filesRow{Path: "docs", Dir: true}
	m.mark(&clean)
	if clean.Mark != "" {
		t.Errorf("an untouched directory carries %q", clean.Mark)
	}
}

// TestTreeStatusLandingDuringPressKeepsTheClick pins the in-place mark
// repaint: a status landing while the pointer is held must not remake the
// row hearing the release (a remount drops the click, so the file never
// opens).
func TestTreeStatusLandingDuringPressKeepsTheClick(t *testing.T) {
	tr, tab, _, _ := openFilesFlow(t)
	pump(tr, 6)
	r, ok := tr.Find("top.go")
	if !ok {
		t.Fatalf("no top.go row: %v", tr.Texts())
	}
	tr.PressButton(r.Center(), 0, 1)
	// The status landing repaints the marks through the tab's signal.
	tab.treeMarksOut.Set(&treeMarks{files: map[string]string{"top.go": "M"}})
	pump(tr, 2)
	tr.ReleaseButton(r.Center(), 0)
	pump(tr, 4)
	if ft := tab.activeFileTab(); ft == nil || ft.path != "top.go" {
		t.Fatalf("the status landing ate the click: activeFileTab=%+v", ft)
	}
}

// TestFilesTreeStatusMarks renders the decorated tree in both themes.
func TestFilesTreeStatusMarks(t *testing.T) {
	tr, tab, _, dir := openFilesFlow(t)
	// One of each status: modified, staged-added, deleted, untracked.
	if err := writeWorktreeFile(dir+"/src/one.go", "package one\n\n// edited in the worktree\n"); err != nil {
		t.Fatal(err)
	}
	if err := writeWorktreeFile(dir+"/added.txt", "added\n"); err != nil {
		t.Fatal(err)
	}
	gitRun(t, dir, "add", "added.txt")
	if err := os.Remove(dir + "/docs/book.md"); err != nil {
		t.Fatal(err)
	}
	if err := writeWorktreeFile(dir+"/untracked.md", "# a new note\n"); err != nil {
		t.Fatal(err)
	}
	tab.treeSetOpen("src", true)
	tab.treeSetOpen("src/inner", true)
	tab.treeSetOpen("docs", true)
	tab.treeSetOpen("assets", true)
	tab.clearTreeCaches() // the new paths are external writes; rebuild the index
	gen := tab.statusGenNow()
	go tab.loadStatus()
	deadline := time.Now().Add(slowWait(8 * time.Second))
	for time.Now().Before(deadline) {
		pump(tr, 2)
		if tab.statusGenNow() != gen {
			break
		}
	}
	pump(tr, 6)

	out := "../../bin/serow"
	if err := os.MkdirAll(out, 0o755); err != nil {
		t.Fatal(err)
	}
	writeShot(t, out+"/files-tree-marks-dark.png", tr)
	tr.SetDark(false)
	pump(tr, 6)
	writeShot(t, out+"/files-tree-marks-light.png", tr)

	// The keyboard cursor: the shelf and focus ring follow the arrows.
	tr.SetDark(true)
	pump(tr, 4)
	if err := tr.Click("src"); err != nil {
		t.Fatal(err)
	}
	pump(tr, 4)
	tr.Key(0, ui.KeyDown)
	pump(tr, 4)
	if tab.treeCursor != "added.txt" {
		t.Fatalf("the probe cursor is %q, want added.txt", tab.treeCursor)
	}
	tr.MoveTo(ui.Point{X: 700, Y: 400}) // the pointer leaves the hovered row for the eye
	pump(tr, 3)
	writeShot(t, out+"/files-tree-keyboard-dark.png", tr)

	// The preview seat's chip: italic until pinned.
	if err := tr.Click("top.go"); err != nil {
		t.Fatal(err)
	}
	pump(tr, 5)
	writeShot(t, out+"/files-preview-tab-dark.png", tr)
}
