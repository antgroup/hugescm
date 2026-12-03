package crane

// filestree_preview_test.go covers the tree's single preview seat: a
// browse reuses it, a double click or an edit pins it.

import (
	"testing"
)

// TestTreePreviewAndPin drives click, double click and edit.
func TestTreePreviewAndPin(t *testing.T) {
	tr, tab, _, _ := openFilesFlow(t)
	pump(tr, 6)
	// The labels repeat in the tab strip once opened; fix the tree rows'
	// coordinates before any tab exists.
	at := func(label string) (float32, float32) {
		t.Helper()
		r, ok := tr.Find(label)
		if !ok {
			t.Fatalf("%q never showed: %v", label, tr.Texts())
		}
		return r.X + r.W/2, r.Y + r.H/2
	}
	topX, topY := at("top.go")
	emptyX, emptyY := at("empty.txt")
	notesX, notesY := at("notes.blueprint")

	// A click browses in the preview seat.
	tr.ClickAt(topX, topY)
	pump(tr, 4)
	if n := len(tab.openFiles); n != 1 || tab.openFiles[0].path != "top.go" || !tab.openFiles[0].preview {
		t.Fatalf("the first click gave %d tab(s), %+v", n, tab.openFiles)
	}
	// The next click replaces the seat instead of adding a tab.
	tr.ClickAt(emptyX, emptyY)
	pump(tr, 4)
	if n := len(tab.openFiles); n != 1 || tab.openFiles[0].path != "empty.txt" || !tab.openFiles[0].preview {
		t.Fatalf("the second browse gave %d tab(s), %+v", n, tab.openFiles)
	}
	// A double click pins the seat (the clicks share one interval).
	tr.ClickAt(emptyX, emptyY)
	pump(tr, 4)
	if tab.openFiles[0].preview {
		t.Fatal("the double click left the seat previewing")
	}
	// A pinned tab stays; the next browse opens a fresh preview seat.
	tr.ClickAt(notesX, notesY)
	pump(tr, 4)
	if n := len(tab.openFiles); n != 2 || tab.openFiles[1].path != "notes.blueprint" || !tab.openFiles[1].preview {
		t.Fatalf("the browse beside a pinned tab gave %d tab(s), %+v", n, tab.openFiles)
	}

	// An edit pins the preview seat too.
	tr.ClickAt(topX, topY)
	pump(tr, 4)
	ft := tab.activeFileTab()
	if ft == nil || !ft.preview {
		t.Fatalf("top.go did not land in the preview seat: %+v", ft)
	}
	if ft.ed == nil {
		t.Fatalf("the preview seat built no editor")
	}
	ft.ed.Buffer.Set("package top\n\n// edited\n")
	pump(tr, 3)
	if ft.preview {
		t.Fatal("the edit did not pin the preview seat")
	}
}
