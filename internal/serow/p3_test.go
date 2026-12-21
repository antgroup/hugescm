package serow

import (
	"testing"

	"github.com/egoist/mygo/ui"
)

// TestCleanTreeDropsGhostSelection pins the clean tree's face: a
// selection whose file left the status is no selection, so the main pane
// falls through to RECENT COMMITS instead of a stale "No differences".
// The list column clears the state when it renders; the main pane's own
// guard covers the collapsed column.
func TestCleanTreeDropsGhostSelection(t *testing.T) {
	resetAppState()
	t.Cleanup(resetAppState)
	dir := scratchGitRepo(t, map[string]string{"a.txt": "one\n"})
	if err := app.openTab(dir); err != nil {
		t.Fatalf("open: %v", err)
	}
	wt := app.tab()
	tr := ui.NewTester(app.view, float32(1100), float32(720))
	p4Wait(t, tr, "status", func() bool { return wt.statusLoadedNow() })
	p4Wait(t, tr, "history", func() bool {
		loaded, _ := wt.historyStates()
		return loaded
	})

	for _, collapsed := range []bool{false, true} {
		app.sidebarCollapsed = collapsed
		wt.mu.Lock()
		wt.selFile = "ghost.txt"
		wt.mu.Unlock()
		app.invalidate()
		pump(tr, 6)
		if !tr.HasText("RECENT COMMITS") {
			t.Errorf("collapsed=%v: the clean tree lost its recent face: %v", collapsed, tr.Texts())
		}
		if tr.HasText("No differences") {
			t.Errorf("collapsed=%v: the ghost selection kept the diff face", collapsed)
		}
		wt.mu.Lock()
		sel := wt.selFile
		wt.mu.Unlock()
		switch {
		case !collapsed && sel != "":
			t.Errorf("the rendered list left the ghost selection in state: %q", sel)
		case collapsed && sel != "ghost.txt":
			// The main pane only guards its face; the list owns the state.
			t.Logf("collapsed column kept the state at %q (the face still hid it)", sel)
		}
	}
	app.sidebarCollapsed = false
	app.invalidate()
	pump(tr, 4)
	diagnosticsPNG(t, tr, "p3-clean-tree.png")
}

// TestPreviewFollowsRelativeLinksIntoFileTabs pins VS Code's preview
// link semantics: a relative link opens (or reuses) the target's own file
// tab; markdown keeps its source+preview pair. The Files reader keeps its
// selection face for the same links and is covered by mdLink's fallback.
func TestPreviewFollowsRelativeLinksIntoFileTabs(t *testing.T) {
	resetAppState()
	t.Cleanup(resetAppState)
	dir := scratchGitRepo(t, map[string]string{
		"README.md": "# readme\n",
		"other.md":  "# other\n",
		"a.txt":     "hello\n",
	})
	if err := app.openTab(dir); err != nil {
		t.Fatalf("open: %v", err)
	}
	wt := app.tab()
	tr := ui.NewTester(app.view, float32(1100), float32(720))
	p4Wait(t, tr, "status", func() bool { return wt.statusLoadedNow() })

	wt.openFiles = []fileTab{{kind: filePreview, path: "README.md"}}
	wt.activeFile = 0

	// A fragment rides the link but not the path; a markdown target opens
	// its source tab alone (the preview stays the user's choice).
	app.mdLink("other.md#section")
	if ft := wt.activeFileTab(); ft == nil || ft.kind != fileCode || ft.path != "other.md" {
		t.Fatalf("markdown link landed on %+v, want the other.md source tab", ft)
	}
	previews := 0
	for i := range wt.openFiles {
		if wt.openFiles[i].kind == filePreview && wt.openFiles[i].path == "other.md" {
			previews++
		}
	}
	if previews != 0 {
		t.Errorf("the markdown target opened %d preview tabs, want none", previews)
	}

	// A non-markdown target opens a code tab, resolved against the preview
	// that owns the link.
	wt.activeFile = 0
	app.invalidate()
	app.mdLink("a.txt")
	if ft := wt.activeFileTab(); ft == nil || ft.kind != fileCode || ft.path != "a.txt" {
		t.Fatalf("file link landed on %+v, want the a.txt code tab", ft)
	}

	// A link that climbs out of the repository is ignored.
	wt.activeFile = 0
	before := len(wt.openFiles)
	app.mdLink("../outside.md")
	if len(wt.openFiles) != before {
		t.Errorf("an escaping link opened %d tabs, want the %d already open", len(wt.openFiles), before)
	}
	_ = dir
}
