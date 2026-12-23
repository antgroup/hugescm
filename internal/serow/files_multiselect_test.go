package serow

// files_multiselect_test.go covers the Files tree's multi-row choice:
// Ctrl-click builds a set and opens the row (VS Code's modified click),
// Shift extends from the anchor, a right-click inside the set offers the
// batch verbs, and delete acts on every row.

import (
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
)

// TestFilesMultiSelectOpensAndChooses pins VS Code's modified click:
// Ctrl/Cmd-click both toggles the choice and opens (or re-activates) the
// file's tab, so a modified click never leaves the other file unopened.
func TestFilesMultiSelectOpensAndChooses(t *testing.T) {
	tr, tab, _, _ := openFilesFlow(t)
	waitTreeListing(t, tr, tab, "")
	tr.SetDark(true)
	pump(tr, 3)
	notesRow, ok := tr.Find("notes.blueprint")
	if !ok {
		t.Fatalf("notes row never showed: %v", tr.Texts())
	}
	if err := tr.Click("top.go"); err != nil {
		t.Fatalf("click top.go: %v", err)
	}
	pump(tr, 6)
	if err := clickWith(tr, ui.Cmd, "notes.blueprint"); err != nil {
		t.Fatalf("ctrl-click notes.blueprint: %v", err)
	}
	pump(tr, 6)
	if ft := tab.activeFileTab(); ft == nil || ft.path != "notes.blueprint" {
		t.Fatalf("the modified click left the tab on %+v, want notes.blueprint", ft)
	}
	if !tab.filesSel.PeekHas("top.go") || !tab.filesSel.PeekHas("notes.blueprint") {
		t.Fatalf("the choice lost a row: %v", tab.filesSel.PeekKeys())
	}
	// The chosen row still carries the shelf face, not just the tab.
	tr.MoveTo(ui.Point{X: 4, Y: 4})
	tr.Advance(300 * time.Millisecond)
	img := tr.Image()
	got := img.RGBAAt(int(notesRow.X+notesRow.W-4), int(notesRow.Y+notesRow.H/2))
	if !pxIs(got, tokens(true).Sunken) {
		t.Errorf("the chosen row's face reads %v, want the shelf %v", got, tokens(true).Sunken)
	}
}

// TestFilesMultiSelectBatchCut builds a three-row choice and cuts it.
func TestFilesMultiSelectBatchCut(t *testing.T) {
	tr, tab, _, _ := openFilesFlow(t)
	waitTreeListing(t, tr, tab, "")
	topRow, ok := tr.Find("top.go")
	if !ok {
		t.Fatalf("top row never showed: %v", tr.Texts())
	}

	for _, name := range []string{"top.go", "notes.blueprint", "empty.txt"} {
		if err := clickWith(tr, ui.Cmd, name); err != nil {
			t.Fatalf("ctrl-click %s: %v", name, err)
		}
		pump(tr, 6)
	}
	if got := tab.filesSel.PeekLen(); got != 3 {
		t.Fatalf("the choice holds %d rows, want 3: %v", got, tab.filesSel.PeekKeys())
	}
	if got := tab.filesAnchor.Peek(); got != "empty.txt" {
		t.Errorf("the anchor = %q, want the last toggled row", got)
	}
	waitReaderDoc(t, tr, tab, "empty.txt")
	// A right-click on a chosen row keeps the set and offers batch verbs.
	tr.RightClickAt(ui.Point{X: topRow.X + topRow.W/2, Y: topRow.Y + topRow.H/2})
	tr.Frame()
	for _, want := range []string{"Copy 3 paths", "Cut 3 items", "Delete 3 items…"} {
		if !menuShows(tr, want) {
			t.Fatalf("the batch menu lacks %q: %v", want, tr.Texts())
		}
	}
	if err := chooseMenu(tr, "Cut 3 items"); err != nil {
		t.Fatalf("cut batch: %v", err)
	}
	pump(tr, 2)
	payload, ok := readFileTransfer()
	if !ok || !payload.Cut || len(payload.Paths) != 3 {
		t.Fatalf("the clipboard payload = %+v, %v; want a 3-item cut", payload, ok)
	}
	for _, name := range []string{"top.go", "notes.blueprint", "empty.txt"} {
		if !slices.Contains(payload.Paths, name) {
			t.Errorf("the cut payload lacks %q: %v", name, payload.Paths)
		}
	}
}

// TestFilesMultiSelectShiftRange pins the Shift click's visible-row range.
func TestFilesMultiSelectShiftRange(t *testing.T) {
	tr, tab, _, _ := openFilesFlow(t)
	waitTreeListing(t, tr, tab, "")

	if err := tr.Click("top.go"); err != nil {
		t.Fatalf("click top.go: %v", err)
	}
	pump(tr, 2)
	if err := clickWith(tr, ui.Shift, "notes.blueprint"); err != nil {
		t.Fatalf("shift-click notes.blueprint: %v", err)
	}
	pump(tr, 2)
	want := map[string]bool{"notes.blueprint": true, "top.go": true}
	if tab.filesSel.PeekLen() != len(want) {
		t.Fatalf("the range = %v, want %v", tab.filesSel.PeekKeys(), want)
	}
	for path := range want {
		if !tab.filesSel.PeekHas(path) {
			t.Errorf("the range lacks %q: %v", path, tab.filesSel.PeekKeys())
		}
	}
	// A choice a collapsed directory hides still drives the verbs.
	tab.filesSel.Add("src/one.go")
	tab.treeSetOpen("src", false)
	rows := tab.filesChoiceRows("top.go")
	if len(rows) != 3 || !slices.Contains(rows, "src/one.go") {
		t.Errorf("the action set = %v, want the hidden row too", rows)
	}
}

// TestFilesMultiSelectDelete deletes a batch through the confirm.
func TestFilesMultiSelectDelete(t *testing.T) {
	testTrashDir(t) // keep the trash on the test volume
	tr, tab, _, dir := openFilesFlow(t)
	waitTreeListing(t, tr, tab, "")
	if _, ok := tr.Find("notes.blueprint"); !ok {
		t.Fatalf("notes row never showed: %v", tr.Texts())
	}

	for _, name := range []string{"notes.blueprint", "empty.txt"} {
		if err := clickWith(tr, ui.Cmd, name); err != nil {
			t.Fatalf("ctrl-click %s: %v", name, err)
		}
		pump(tr, 6)
	}
	waitReaderDoc(t, tr, tab, "empty.txt")
	notesRow, ok := tr.Find("notes.blueprint")
	if !ok {
		t.Fatalf("notes row vanished after selection: %v", tr.Texts())
	}
	tr.RightClickAt(ui.Point{X: notesRow.X + notesRow.W/2, Y: notesRow.Y + notesRow.H/2})
	tr.Frame()
	if err := tr.Click("Delete 2 items…"); err != nil {
		t.Fatalf("delete menu item: %v", err)
	}
	pumpUntil(t, tr, func() bool {
		return app.confirmDelete.Peek() && len(app.confirmDeletePaths) == 2
	}, "the delete confirm to open")
	label := "Delete"
	if app.deleteToTrash {
		label = "Move to Trash"
	}
	if err := tr.Click(label); err != nil {
		t.Fatalf("confirm button %q: %v", label, err)
	}
	pumpUntil(t, tr, func() bool {
		gone := true
		for _, name := range []string{"notes.blueprint", "empty.txt"} {
			if _, err := os.Stat(filepath.Join(dir, name)); !os.IsNotExist(err) {
				gone = false
			}
		}
		return gone && !app.confirmDelete.Peek()
	}, "the batch delete to land")
	// The choice drops the removed rows; top.go was never chosen.
	pumpUntil(t, tr, func() bool { return tab.filesSel.PeekLen() == 0 }, "the choice to prune")
}

// TestFilesMultiSelectKeyboard covers Cmd+A and Esc on the tree.
func TestFilesMultiSelectKeyboard(t *testing.T) {
	tr, tab, _, _ := openFilesFlow(t)
	waitTreeListing(t, tr, tab, "")
	if err := tr.Click("top.go"); err != nil {
		t.Fatalf("click top.go: %v", err)
	}
	pump(tr, 3)
	tr.Key(ui.Cmd, ui.KeyA)
	pump(tr, 2)
	if got := tab.filesSel.PeekLen(); got != len(tab.treeOrder) {
		t.Fatalf("Cmd+A chose %d rows, want %d", got, len(tab.treeOrder))
	}
	tr.Key(0, ui.KeyEscape)
	pump(tr, 2)
	if tab.filesSel.PeekLen() != 0 {
		t.Fatalf("Esc left the choice %v", tab.filesSel.PeekKeys())
	}
}

// TestFilesMultiSelectRightClickOutside resets the choice to the row a
// right-click lands on when that row was not chosen, as Finder does.
func TestFilesMultiSelectRightClickOutside(t *testing.T) {
	tr, tab, _, _ := openFilesFlow(t)
	waitTreeListing(t, tr, tab, "")
	notesRow, ok := tr.Find("notes.blueprint")
	if !ok {
		t.Fatalf("notes row never showed: %v", tr.Texts())
	}
	for _, name := range []string{"top.go", "empty.txt"} {
		if err := clickWith(tr, ui.Cmd, name); err != nil {
			t.Fatalf("ctrl-click %s: %v", name, err)
		}
		pump(tr, 6)
	}
	waitReaderDoc(t, tr, tab, "empty.txt")
	tr.RightClickAt(ui.Point{X: notesRow.X + notesRow.W/2, Y: notesRow.Y + notesRow.H/2})
	pump(tr, 4)
	if tab.filesSel.PeekLen() != 1 || !tab.filesSel.PeekHas("notes.blueprint") {
		t.Fatalf("the choice = %v, want the clicked row alone", tab.filesSel.PeekKeys())
	}
	if menuShows(tr, "Copy 2 paths") {
		t.Fatalf("the row outside the choice kept the batch menu: %v", tr.Texts())
	}
	if !menuShows(tr, "Rename…") {
		t.Fatalf("the single-row menu never showed: %v", tr.Texts())
	}
}

// TestFilesMultiSelectCursorFollows pins arrow navigation replacing the
// multi-row choice, so a verb never acts on fewer rows than the frame
// marks.
func TestFilesMultiSelectCursorFollows(t *testing.T) {
	tr, tab, _, _ := openFilesFlow(t)
	waitTreeListing(t, tr, tab, "")
	if err := tr.Click("notes.blueprint"); err != nil {
		t.Fatalf("click notes.blueprint: %v", err)
	}
	pump(tr, 3)
	if err := clickWith(tr, ui.Cmd, "top.go"); err != nil {
		t.Fatalf("ctrl-click top.go: %v", err)
	}
	pump(tr, 2)
	if tab.filesSel.PeekLen() != 2 {
		t.Fatalf("the choice = %v, want 2 rows", tab.filesSel.PeekKeys())
	}
	tr.Key(0, ui.KeyDown)
	pump(tr, 3)
	if tab.filesSel.PeekLen() != 1 || !tab.filesSel.PeekHas("top.go") || tab.filesAnchor.Peek() != "top.go" {
		t.Fatalf("the arrow left choice %v anchor %q, want the cursor row alone",
			tab.filesSel.PeekKeys(), tab.filesAnchor.Peek())
	}
	// The verbs now match the mark: only the cursor row is cut.
	tr.Key(ui.Cmd, ui.KeyX)
	pump(tr, 2)
	payload, ok := readFileTransfer()
	if !ok || len(payload.Paths) != 1 || payload.Paths[0] != "top.go" {
		t.Fatalf("the cut payload = %+v, %v; want top.go alone", payload, ok)
	}
}

// TestFilesMultiSelectPNG writes the chosen rows and their batch menu.
func TestFilesMultiSelectPNG(t *testing.T) {
	if testing.Short() {
		t.Skip("png capture")
	}
	for _, dark := range []bool{false, true} {
		tr, tab, _, _ := openFilesFlow(t)
		tr.SetDark(dark)
		waitTreeListing(t, tr, tab, "")
		topRow, ok := tr.Find("top.go")
		if !ok {
			t.Fatalf("top row never showed: %v", tr.Texts())
		}
		for _, name := range []string{"top.go", "notes.blueprint", "empty.txt"} {
			if err := clickWith(tr, ui.Cmd, name); err != nil {
				t.Fatalf("ctrl-click %s: %v", name, err)
			}
			pump(tr, 6)
		}
		waitReaderDoc(t, tr, tab, "empty.txt")
		tr.RightClickAt(ui.Point{X: topRow.X + topRow.W/2, Y: topRow.Y + topRow.H/2})
		tr.Frame()
		name := "light"
		if dark {
			name = "dark"
		}
		writeShot(t, "../../bin/serow/files-multiselect-"+name+".png", tr)
		tr.CloseMenu()
		pump(tr, 2)
	}
}
