package crane

// files_multiselect_test.go covers the Files tree's multi-row choice:
// Ctrl-click builds a set, Shift extends from the anchor, a right-click
// inside the set offers the batch verbs, and delete acts on every row.

import (
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/egoist/mygo/ui"
)

// TestFilesMultiSelectBatchCut builds a three-row choice and cuts it.
func TestFilesMultiSelectBatchCut(t *testing.T) {
	tr, tab, _, _ := openFilesFlow(t)
	waitTreeListing(t, tr, tab, "")

	for _, name := range []string{"top.go", "notes.blueprint", "empty.txt"} {
		if err := tr.ClickWith(ui.Ctrl, name); err != nil {
			t.Fatalf("ctrl-click %s: %v", name, err)
		}
		pump(tr, 2)
	}
	if len(tab.filesSel) != 3 {
		t.Fatalf("the choice holds %d rows, want 3: %v", len(tab.filesSel), tab.filesSel)
	}
	if tab.filesAnchor != "empty.txt" {
		t.Errorf("the anchor = %q, want the last toggled row", tab.filesAnchor)
	}
	// A right-click on a chosen row keeps the set and offers batch verbs.
	if err := tr.RightClick("top.go"); err != nil {
		t.Fatalf("right-click top.go: %v", err)
	}
	tr.Frame()
	menu := tr.Menu()
	for _, want := range []string{"Copy 3 paths", "Cut 3 items", "Delete 3 items…"} {
		if !slices.Contains(menu, want) {
			t.Fatalf("the batch menu lacks %q: %v", want, menu)
		}
	}
	if err := tr.ChooseMenuItem("Cut 3 items"); err != nil {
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
	if err := tr.ClickWith(ui.Shift, "notes.blueprint"); err != nil {
		t.Fatalf("shift-click notes.blueprint: %v", err)
	}
	pump(tr, 2)
	want := map[string]bool{"notes.blueprint": true, "top.go": true}
	if len(tab.filesSel) != len(want) {
		t.Fatalf("the range = %v, want %v", tab.filesSel, want)
	}
	for path := range want {
		if !tab.filesSel[path] {
			t.Errorf("the range lacks %q: %v", path, tab.filesSel)
		}
	}
	// A choice a collapsed directory hides still drives the verbs.
	tab.filesSel["src/one.go"] = true
	tab.treeSetOpen("src", false)
	rows := tab.filesChoiceRows("top.go")
	if len(rows) != 3 || !slices.Contains(rows, "src/one.go") {
		t.Errorf("the action set = %v, want the hidden row too", rows)
	}
}

// TestFilesMultiSelectDelete deletes a batch through the confirm.
func TestFilesMultiSelectDelete(t *testing.T) {
	t.Setenv("XDG_DATA_HOME", t.TempDir()) // keep the trash on the test volume
	tr, tab, _, dir := openFilesFlow(t)
	waitTreeListing(t, tr, tab, "")

	for _, name := range []string{"notes.blueprint", "empty.txt"} {
		if err := tr.ClickWith(ui.Ctrl, name); err != nil {
			t.Fatalf("ctrl-click %s: %v", name, err)
		}
		pump(tr, 2)
	}
	if err := tr.RightClick("notes.blueprint"); err != nil {
		t.Fatalf("right-click: %v", err)
	}
	pump(tr, 1)
	if err := tr.Click("Delete 2 items…"); err != nil {
		t.Fatalf("delete menu item: %v", err)
	}
	pumpUntil(t, tr, func() bool {
		return app.confirmDelete && len(app.confirmDeletePaths) == 2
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
		return gone && !app.confirmDelete
	}, "the batch delete to land")
	// The choice drops the removed rows; top.go was never chosen.
	pumpUntil(t, tr, func() bool { return len(tab.filesSel) == 0 }, "the choice to prune")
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
	if len(tab.filesSel) != len(tab.treeOrder) {
		t.Fatalf("Cmd+A chose %d rows, want %d", len(tab.filesSel), len(tab.treeOrder))
	}
	tr.Key(0, ui.KeyEscape)
	pump(tr, 2)
	if len(tab.filesSel) != 0 {
		t.Fatalf("Esc left the choice %v", tab.filesSel)
	}
}

// TestFilesMultiSelectRightClickOutside resets the choice to the row a
// right-click lands on when that row was not chosen, as Finder does.
func TestFilesMultiSelectRightClickOutside(t *testing.T) {
	tr, tab, _, _ := openFilesFlow(t)
	waitTreeListing(t, tr, tab, "")
	for _, name := range []string{"top.go", "empty.txt"} {
		if err := tr.ClickWith(ui.Ctrl, name); err != nil {
			t.Fatalf("ctrl-click %s: %v", name, err)
		}
		pump(tr, 2)
	}
	if err := tr.RightClick("notes.blueprint"); err != nil {
		t.Fatalf("right-click notes.blueprint: %v", err)
	}
	pump(tr, 2)
	if len(tab.filesSel) != 1 || !tab.filesSel["notes.blueprint"] {
		t.Fatalf("the choice = %v, want the clicked row alone", tab.filesSel)
	}
	menu := tr.Menu()
	if slices.Contains(menu, "Copy 2 paths") {
		t.Fatalf("the row outside the choice kept the batch menu: %v", menu)
	}
	if !slices.Contains(menu, "Rename…") {
		t.Fatalf("the single-row menu never showed: %v", menu)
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
	if err := tr.ClickWith(ui.Ctrl, "top.go"); err != nil {
		t.Fatalf("ctrl-click top.go: %v", err)
	}
	pump(tr, 2)
	if len(tab.filesSel) != 2 {
		t.Fatalf("the choice = %v, want 2 rows", tab.filesSel)
	}
	tr.Key(0, ui.KeyDown)
	pump(tr, 3)
	if len(tab.filesSel) != 1 || !tab.filesSel["top.go"] || tab.filesAnchor != "top.go" {
		t.Fatalf("the arrow left choice %v anchor %q, want the cursor row alone",
			tab.filesSel, tab.filesAnchor)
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
		for _, name := range []string{"top.go", "notes.blueprint", "empty.txt"} {
			if err := tr.ClickWith(ui.Ctrl, name); err != nil {
				t.Fatalf("ctrl-click %s: %v", name, err)
			}
			pump(tr, 2)
		}
		if err := tr.RightClick("top.go"); err != nil {
			t.Fatalf("right-click: %v", err)
		}
		tr.Frame()
		name := "light"
		if dark {
			name = "dark"
		}
		writeShot(t, "../../bin/crane/files-multiselect-"+name+".png", tr)
		tr.CloseMenu()
		pump(tr, 2)
	}
}
