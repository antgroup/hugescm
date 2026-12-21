package serow

// changestree_test.go covers the Changes list's nested tree, its order
// switches and the row-hover verbs.

import (
	"github.com/egoist/mygo/ui"
	"os"
	"testing"
	"time"
)

// TestChangesHoverActions stages and discards through the row verbs that
// appear on hover.
func TestChangesHoverActions(t *testing.T) {
	base := "hello\n"
	dir := scratchGitRepo(t, map[string]string{"hello.txt": base})
	if err := writeWorktreeFile(dir+"/hello.txt", base+"edit\n"); err != nil {
		t.Fatal(err)
	}
	tr, tab := discardFlow(t, dir)

	hover := func(label string) {
		t.Helper()
		r, ok := tr.Find(label)
		if !ok {
			t.Fatalf("row %q never showed: %v", label, tr.Texts())
		}
		tr.MoveTo(ui.Point{X: r.X + r.W/2, Y: r.Y + r.H/2})
		pump(tr, 3)
	}
	hover("hello.txt")
	if err := tr.Click("Stage hello.txt"); err != nil {
		t.Fatalf("hover stage: %v", err)
	}
	deadline := time.Now().Add(slowWait(8 * time.Second))
	for time.Now().Before(deadline) && !hasPath(tab.stagedSnapshot(), "hello.txt") {
		pump(tr, 2)
	}
	if !hasPath(tab.stagedSnapshot(), "hello.txt") {
		t.Fatalf("the hover stage never staged the file")
	}
	if len(tab.openFiles) != 0 {
		t.Errorf("the hover verb also activated the row: %d tab(s)", len(tab.openFiles))
	}

	hover("hello.txt")
	if err := tr.Click("Discard changes to hello.txt"); err != nil {
		t.Fatalf("hover discard: %v", err)
	}
	pump(tr, 3)
	if err := tr.Click("Discard"); err != nil {
		t.Fatalf("discard answer: %v", err)
	}
	pump(tr, 8)
	if body, err := os.ReadFile(dir + "/hello.txt"); err != nil || string(body) != base {
		t.Errorf("the hover discard left %q, %v", body, err)
	}
}

// TestChangesTreePNG writes the nested list with a row's hover verbs.
func TestChangesTreePNG(t *testing.T) {
	if testing.Short() {
		t.Skip("png capture")
	}
	dir := scratchGitRepo(t, map[string]string{
		"root.go":            "package root\n",
		"src/app/main.go":    "package app\n\nfunc main() {}\n",
		"src/app/view.go":    "package app\n\nfunc view() {}\n",
		"src/core/engine.go": "package core\n\nfunc engine() {}\n",
		"docs/guide.md":      "# guide\n",
	})
	for name := range map[string]string{
		"root.go":            "",
		"src/app/main.go":    "",
		"src/app/view.go":    "",
		"src/core/engine.go": "",
		"docs/guide.md":      "",
	} {
		body, err := os.ReadFile(dir + "/" + name)
		if err != nil {
			t.Fatal(err)
		}
		if err := writeWorktreeFile(dir+"/"+name, string(body)+"// edit\n"); err != nil {
			t.Fatal(err)
		}
	}
	for _, dark := range []bool{false, true} {
		name := "light"
		if dark {
			name = "dark"
		}
		tr, tab := discardFlow(t, dir)
		tr.SetDark(dark)
		tab.changesTree = true
		app.invalidate()
		pump(tr, 6)
		if r, ok := tr.Find("main.go"); ok {
			tr.MoveTo(ui.Point{X: r.X + r.W/2, Y: r.Y + r.H/2})
			pump(tr, 3)
		}
		writeShot(t, "../../bin/serow/changes-tree-"+name+".png", tr)
	}
}

// TestChangesViewMenu collapses and expands the tree from the head menu.
func TestChangesViewMenu(t *testing.T) {
	dir := scratchGitRepo(t, map[string]string{
		"root.go":   "package root\n",
		"deep/a.go": "package deep\n\nfunc a() {}\n",
		"deep/b.go": "package deep\n\nfunc b() {}\n",
	})
	for name, body := range map[string]string{
		"root.go":   "package root\n\n// edit\n",
		"deep/a.go": "package deep\n\n// edit a\nfunc a() {}\n",
	} {
		if err := writeWorktreeFile(dir+"/"+name, body); err != nil {
			t.Fatal(err)
		}
	}
	tr, tab := discardFlow(t, dir)
	if !tab.changesTree {
		t.Fatal("a new tab did not start in tree view")
	}
	if err := tr.Click("Changes view options"); err != nil {
		t.Fatalf("view menu: %v", err)
	}
	pump(tr, 2)
	if err := chooseMenu(tr, "Collapse all folders"); err != nil {
		t.Fatalf("collapse: %v", err)
	}
	pump(tr, 4)
	if tr.HasText("a.go") {
		t.Errorf("a collapsed tree still shows the child file: %v", tr.Texts())
	}
	if !tr.HasText("DEEP") {
		t.Errorf("the collapsed tree lost its folder head: %v", tr.Texts())
	}
	if err := tr.Click("Changes view options"); err != nil {
		t.Fatalf("view menu again: %v", err)
	}
	pump(tr, 2)
	if err := chooseMenu(tr, "Expand all folders"); err != nil {
		t.Fatalf("expand: %v", err)
	}
	pump(tr, 4)
	if !tr.HasText("a.go") {
		t.Errorf("expand all did not restore the child rows")
	}
	// The root group folds through the same open map as any folder.
	if _, ok := tr.Find("(ROOT)"); !ok {
		t.Fatalf("the root group head missing: %v", tr.Texts())
	}
	if err := tr.Click("(ROOT)"); err != nil {
		t.Fatalf("root head: %v", err)
	}
	pump(tr, 4)
	if tr.HasText("root.go") {
		t.Errorf("the collapsed root group still shows its file: %v", tr.Texts())
	}
	if err := tr.Click("(ROOT)"); err != nil {
		t.Fatalf("root head reopen: %v", err)
	}
	pump(tr, 4)
	if !tr.HasText("root.go") {
		t.Errorf("the reopened root group lost its file: %v", tr.Texts())
	}
	// The flat form restores the parent suffix on each file row.
	if err := tr.Click("Changes view options"); err != nil {
		t.Fatalf("view menu flat: %v", err)
	}
	pump(tr, 2)
	if err := chooseMenu(tr, "Flat view"); err != nil {
		t.Fatalf("flat: %v", err)
	}
	pump(tr, 4)
	if tab.changesTree {
		t.Error("Flat view did not leave the tree form")
	}
	if !tr.HasText("deep") {
		t.Errorf("the flat row lost its parent suffix: %v", tr.Texts())
	}
}
