package serow

// filestree_tabs_test.go covers the tree's open semantics: every pick
// keeps its own tab (browsing never replaces an open file), and a
// markdown source opens alone until the user asks for the preview.

import (
	"github.com/egoist/mygo/ui"
	"testing"
)

// TestMarkdownPreviewTogglePNG writes the tab row's trailing toggle in
// both states and appearances.
func TestMarkdownPreviewTogglePNG(t *testing.T) {
	if testing.Short() {
		t.Skip("png capture")
	}
	for _, dark := range []bool{false, true} {
		tr, tab, _, _ := openFilesFlow(t)
		tr.SetDark(dark)
		app.openCodeTab(tab, "docs/book.md")
		pump(tr, 6)
		name := "light"
		if dark {
			name = "dark"
		}
		writeShot(t, "../../bin/serow/markdown-preview-off-"+name+".png", tr)
		app.toggleMarkdownPreview(tab, "docs/book.md")
		pump(tr, 6)
		writeShot(t, "../../bin/serow/markdown-preview-on-"+name+".png", tr)
	}
}

// TestTreeClicksKeepTabs drives two file clicks and the markdown toggle.
func TestTreeClicksKeepTabs(t *testing.T) {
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

	// A click opens the file's own tab.
	tr.ClickAt(ui.Point{X: topX, Y: topY})
	pump(tr, 4)
	if n := len(tab.openFiles); n != 1 || tab.openFiles[0].path != "top.go" || tab.openFiles[0].kind != fileCode {
		t.Fatalf("the first click gave %d tab(s), %+v", n, tab.openFiles)
	}
	// The next click adds a tab instead of replacing the first.
	tr.ClickAt(ui.Point{X: emptyX, Y: emptyY})
	pump(tr, 4)
	if n := len(tab.openFiles); n != 2 || tab.openFiles[0].path != "top.go" ||
		tab.openFiles[1].path != "empty.txt" || tab.activeFile != 1 {
		t.Fatalf("the second click gave %d tab(s), active %d, %+v",
			len(tab.openFiles), tab.activeFile, tab.openFiles)
	}
	// Re-picking an open file activates its tab, never duplicates it.
	tr.ClickAt(ui.Point{X: topX, Y: topY})
	pump(tr, 4)
	if n := len(tab.openFiles); n != 2 || tab.activeFile != 0 {
		t.Fatalf("the re-pick gave %d tab(s), active %d", n, tab.activeFile)
	}

	// A markdown source opens alone; the preview is the user's choice.
	app.openCodeTab(tab, "src/inner/two.md")
	pump(tr, 6)
	if n := len(tab.openFiles); n != 3 || tab.openFiles[2].kind != fileCode {
		t.Fatalf("the markdown open gave %d tab(s): %+v", n, tab.openFiles)
	}
	if err := tr.Click("Preview"); err != nil {
		t.Fatalf("the preview toggle never showed: %v", err)
	}
	pump(tr, 6)
	if n := len(tab.openFiles); n != 4 || tab.openFiles[3].kind != filePreview ||
		tab.openFiles[3].path != "src/inner/two.md" || tab.activeFile != 3 {
		t.Fatalf("the toggle gave %d tab(s), active %d: %+v", n, tab.activeFile, tab.openFiles)
	}
	// The checked toggle closes the rendered sibling and returns to source.
	if err := tr.Click("Preview"); err != nil {
		t.Fatalf("the checked toggle never showed: %v", err)
	}
	pump(tr, 6)
	if n := len(tab.openFiles); n != 3 || tab.openFiles[2].kind != fileCode || tab.activeFile != 2 {
		t.Fatalf("the toggle close gave %d tab(s), active %d: %+v", n, tab.activeFile, tab.openFiles)
	}
}
