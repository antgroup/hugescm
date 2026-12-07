package crane

// changes_multiselect_test.go covers the Changes list's multi-row choice:
// Ctrl-click builds a set, a right-click inside it acts on the whole set,
// and a directory head pins at the top while its files scroll under it.

import (
	"fmt"
	"slices"
	"testing"

	"github.com/egoist/mygo/ui"
)

func TestChangesMultiSelectBatchStage(t *testing.T) {
	dir := scratchGitRepo(t, map[string]string{
		"pkg/a.go": "package pkg\n",
		"pkg/b.go": "package pkg\n",
		"pkg/c.go": "package pkg\n",
	})
	for _, name := range []string{"pkg/a.go", "pkg/b.go", "pkg/c.go"} {
		if err := writeWorktreeFile(dir+"/"+name, "package pkg\n\n// edit\n"); err != nil {
			t.Fatal(err)
		}
	}
	tr, tab := discardFlow(t, dir)
	for _, name := range []string{"a.go", "b.go"} {
		if err := tr.ClickWith(ui.Ctrl, name); err != nil {
			t.Fatalf("ctrl-click %s: %v", name, err)
		}
		pump(tr, 2)
	}
	if got := len(tab.changesSel); got != 2 {
		t.Fatalf("the choice holds %d rows, want 2", got)
	}
	// A right-click on a chosen row keeps the set and offers batch verbs.
	if err := tr.RightClick("b.go"); err != nil {
		t.Fatalf("right-click b.go: %v", err)
	}
	tr.Frame()
	menu := tr.Menu()
	for _, want := range []string{"Copy 2 paths", "Stage 2 files", "Discard 2 files…"} {
		if !slices.Contains(menu, want) {
			t.Fatalf("the batch menu lacks %q: %v", want, menu)
		}
	}
	if err := tr.ChooseMenuItem("Stage 2 files"); err != nil {
		t.Fatalf("stage batch: %v", err)
	}
	waitStatus(t, tr, tab, func() bool {
		return hasPath(tab.stagedSnapshot(), "pkg/a.go") && hasPath(tab.stagedSnapshot(), "pkg/b.go")
	})
	if hasPath(tab.stagedSnapshot(), "pkg/c.go") {
		t.Errorf("the batch staged an unchosen row: %v", tab.stagedSnapshot())
	}
}

func TestChangesFolderHeaderPins(t *testing.T) {
	files := map[string]string{}
	for i := 1; i <= 40; i++ {
		files[fmt.Sprintf("pkg/f%02d.go", i)] = "package pkg\n"
	}
	root := scratchGitRepo(t, files)
	for name := range files {
		if err := writeWorktreeFile(root+"/"+name, "package pkg\n\n// edit\n"); err != nil {
			t.Fatal(err)
		}
	}
	tr, _ := discardFlow(t, root)
	head, ok := tr.Find("PKG")
	if !ok {
		t.Fatalf("the folder head never showed: %v", tr.Texts())
	}
	if _, ok := tr.Find("f30.go"); ok {
		t.Fatalf("the late row was already in view: %v", tr.Texts())
	}
	// Scroll deep enough that the head would be far above the viewport.
	if err := tr.Click("f05.go"); err != nil {
		t.Fatalf("find a row to scroll over: %v", err)
	}
	r, ok := tr.Find("f05.go")
	if !ok {
		t.Fatalf("the file row left the frame: %v", tr.Texts())
	}
	tr.Scroll(r.X+r.W/2, r.Y+r.H/2, 0, 2000)
	pump(tr, 4)
	if _, ok := tr.Find("f30.go"); !ok {
		t.Fatalf("the list did not scroll: %v", tr.Texts())
	}
	pinned, ok := tr.Find("PKG")
	if !ok {
		t.Fatalf("the folder head did not stay pinned: %v", tr.Texts())
	}
	if pinned.Y > head.Y+1 {
		t.Errorf("the pinned head sits at %v, not at the list top (%v)", pinned.Y, head.Y)
	}
	// At least one file of the group is under the pinned head.
	under := false
	for i := 1; i <= 40; i++ {
		if fr, ok := tr.Find(fmt.Sprintf("f%02d.go", i)); ok && fr.Y > pinned.Y {
			under = true
			break
		}
	}
	if !under {
		t.Errorf("no file row shows under the pinned head")
	}
}

// TestChangesMultiSelectPNG writes the multi-row choice and its batch
// menu, and the pinned folder head over scrolling files.
func TestChangesMultiSelectPNG(t *testing.T) {
	if testing.Short() {
		t.Skip("png capture")
	}
	dir := scratchGitRepo(t, map[string]string{
		"pkg/a.go": "package pkg\n",
		"pkg/b.go": "package pkg\n",
		"pkg/c.go": "package pkg\n",
		"pkg/d.go": "package pkg\n",
		"pkg/e.go": "package pkg\n",
	})
	for _, name := range []string{"pkg/a.go", "pkg/b.go", "pkg/c.go", "pkg/d.go", "pkg/e.go"} {
		if err := writeWorktreeFile(dir+"/"+name, "package pkg\n\n// edit\n"); err != nil {
			t.Fatal(err)
		}
	}
	for _, dark := range []bool{false, true} {
		name := "light"
		if dark {
			name = "dark"
		}
		tr, _ := discardFlow(t, dir)
		tr.SetDark(dark)
		pump(tr, 4)
		for _, row := range []string{"a.go", "b.go", "c.go"} {
			if err := tr.ClickWith(ui.Ctrl, row); err != nil {
				t.Fatalf("ctrl-click %s: %v", row, err)
			}
			pump(tr, 2)
		}
		if err := tr.RightClick("b.go"); err != nil {
			t.Fatalf("right-click b.go: %v", err)
		}
		tr.Frame()
		writeShot(t, "../../bin/crane/changes-multiselect-"+name+".png", tr)
		tr.CloseMenu()
		pump(tr, 2)
	}
}

func TestChangesStickyHeaderPNG(t *testing.T) {
	if testing.Short() {
		t.Skip("png capture")
	}
	files := map[string]string{}
	for i := 1; i <= 40; i++ {
		files[fmt.Sprintf("pkg/f%02d.go", i)] = "package pkg\n"
	}
	root := scratchGitRepo(t, files)
	for name := range files {
		if err := writeWorktreeFile(root+"/"+name, "package pkg\n\n// edit\n"); err != nil {
			t.Fatal(err)
		}
	}
	for _, dark := range []bool{false, true} {
		name := "light"
		if dark {
			name = "dark"
		}
		tr, _ := discardFlow(t, root)
		tr.SetDark(dark)
		pump(tr, 4)
		r, ok := tr.Find("f05.go")
		if !ok {
			t.Fatalf("no row to scroll over: %v", tr.Texts())
		}
		tr.Scroll(r.X+r.W/2, r.Y+r.H/2, 0, 2000)
		pump(tr, 4)
		writeShot(t, "../../bin/crane/changes-sticky-"+name+".png", tr)
	}
}
