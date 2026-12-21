package serow

// filestree_key_test.go pins the Files tree's keyboard: the cursor walk,
// expand/collapse, open, rename and delete chords.

import (
	"testing"

	"github.com/egoist/mygo/ui"
)

// TestTreeKeyboardFocusSurvivesRebuild pins the cursor as the restore
// target: after an arrow move and a page rebuild, the focus stays on the
// cursor row, not on the row clicked before it. A stale path would ring
// the old row and strand the next key there.
func TestTreeKeyboardFocusSurvivesRebuild(t *testing.T) {
	tr, tab, _, _ := openFilesFlow(t)
	pump(tr, 6)
	if err := tr.Click("top.go"); err != nil {
		t.Fatal(err)
	}
	pump(tr, 4)
	tr.Key(0, ui.KeyUp)
	pump(tr, 4)
	if tab.treeCursor != "notes.blueprint" {
		t.Fatalf("Up left the cursor at %q", tab.treeCursor)
	}
	if tab.treeFocusPath != tab.treeCursor {
		t.Fatalf("the restore target is %q, want the cursor %q", tab.treeFocusPath, tab.treeCursor)
	}
	app.invalidate()
	pump(tr, 4)
	if !tr.Focused("notes.blueprint") || tr.Focused("top.go") {
		t.Fatal("the rebuild handed the keyboard back to the old clicked row")
	}
	// The next key still acts on the cursor row.
	tr.Key(0, ui.KeyDown)
	pump(tr, 3)
	if tab.treeCursor != "top.go" {
		t.Fatalf("Down from the rebuilt focus left the cursor at %q", tab.treeCursor)
	}
}

// TestTreeKeyboardNavigation walks the tree with the keys alone.
func TestTreeKeyboardNavigation(t *testing.T) {
	tr, tab, _, _ := openFilesFlow(t)
	pump(tr, 6)
	if err := tr.Click("top.go"); err != nil {
		t.Fatal(err)
	}
	pump(tr, 4)
	if tab.treeCursor != "top.go" {
		t.Fatalf("the click left the cursor at %q", tab.treeCursor)
	}
	// Up moves the cursor; the pick (and the open tab) stays put.
	tr.Key(0, ui.KeyUp)
	pump(tr, 3)
	if tab.treeCursor != "notes.blueprint" {
		t.Fatalf("Up left the cursor at %q, want notes.blueprint", tab.treeCursor)
	}
	if tab.selPath != "top.go" {
		t.Fatalf("the arrow moved the pick to %q", tab.selPath)
	}
	tr.Key(0, ui.KeyDown)
	pump(tr, 3)
	if tab.treeCursor != "top.go" {
		t.Fatalf("Down left the cursor at %q, want top.go", tab.treeCursor)
	}

	// A directory opens on click; Right steps into it, then into the next.
	if err := tr.Click("src"); err != nil {
		t.Fatal(err)
	}
	pump(tr, 4)
	if !tab.treeIsOpen("src") || tab.treeCursor != "src" {
		t.Fatalf("clicking src gave open=%v cursor=%q", tab.treeIsOpen("src"), tab.treeCursor)
	}
	tr.Key(0, ui.KeyRight)
	pump(tr, 3)
	if tab.treeCursor != "src/inner" {
		t.Fatalf("Right from src gave %q, want src/inner", tab.treeCursor)
	}
	tr.Key(0, ui.KeyRight) // inner is closed: expand
	pump(tr, 3)
	if !tab.treeIsOpen("src/inner") {
		t.Fatalf("Right never expanded src/inner")
	}
	tr.Key(0, ui.KeyRight) // open: step to its first file
	pump(tr, 3)
	if tab.treeCursor != "src/inner/two.md" {
		t.Fatalf("Right from an open inner gave %q, want its first file", tab.treeCursor)
	}
	tr.Key(0, ui.KeyLeft)
	pump(tr, 3)
	if tab.treeCursor != "src/inner" {
		t.Fatalf("Left from a file gave %q, want the parent row", tab.treeCursor)
	}
	tr.Key(0, ui.KeyLeft) // open: collapse
	pump(tr, 3)
	if tab.treeIsOpen("src/inner") {
		t.Fatalf("Left never collapsed src/inner")
	}

	// Enter opens the focused file's tab (Down first leaves the collapsed
	// inner row for its sibling one.go).
	tr.Key(0, ui.KeyDown)
	pump(tr, 3)
	tr.Key(0, ui.KeyEnter)
	pump(tr, 4)
	if ft := tab.activeFileTab(); ft == nil || ft.kind != fileCode || ft.path != "src/one.go" {
		t.Fatalf("Enter opened %+v, want src/one.go", ft)
	}

	// F2 renames the focused row; Cmd+Backspace asks to delete it. A click
	// puts the row's focus and the cursor on the same path.
	if err := tr.Click("top.go"); err != nil {
		t.Fatal(err)
	}
	pump(tr, 4)
	tr.Key(0, ui.KeyF2)
	pump(tr, 3)
	if !app.fileOpOpen.Peek() || app.fileOpKind != fileOpRename || app.fileOpBase != "top.go" {
		t.Fatalf("F2 opened %v %v %q", app.fileOpOpen.Peek(), app.fileOpKind, app.fileOpBase)
	}
	app.fileOpOpen.Set(false)
	app.invalidate()
	pump(tr, 3) // the dialog leaves; the row takes the click again
	if err := tr.Click("top.go"); err != nil {
		t.Fatal(err)
	}
	pump(tr, 4)
	tr.Key(ui.Cmd, ui.KeyBackspace)
	pumpUntil(t, tr, func() bool {
		return app.confirmDelete.Peek() && len(app.confirmDeletePaths) == 1 && app.confirmDeletePaths[0] == "top.go"
	}, "Cmd+Backspace to ask the confirm")
	app.confirmDelete.Set(false)
}
