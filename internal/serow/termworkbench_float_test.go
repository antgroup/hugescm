package serow

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"github.com/antgroup/hugescm/internal/serow/term"
	"github.com/antgroup/hugescm/internal/session"
)

// countTermLeaves counts the leaves of a saved session tree.
func countTermLeaves(p *session.TermPane) int {
	if p == nil {
		return 0
	}
	if p.Axis != "columns" && p.Axis != "rows" {
		return 1
	}
	return countTermLeaves(p.First) + countTermLeaves(p.Second)
}

// openWorkbenchTerminal opens a repository's workbench with the bottom
// terminal panel showing and returns the tester.
func openWorkbenchTerminal(t *testing.T, w, h float32) *ui.Tester {
	t.Helper()
	resetAppState()
	dir := newTestRepo(t)
	if err := app.openTab(dir); err != nil {
		t.Fatalf("open: %v", err)
	}
	tr := ui.NewTester(app.view, w, h)
	tr.SetDark(true)
	app.termOpen = true
	app.invalidate()
	pump(tr, 10)
	t.Cleanup(func() {
		for _, tv := range app.termTabs {
			tv.Close()
		}
	})
	return tr
}

// TestWorkbenchTerminalFloat pins floating panes in the workbench's
// bottom terminal panel: a split pane lifts into a card over the window,
// folds back on dock, hides with the panel, and merges into the
// repository's session tree.
func TestWorkbenchTerminalFloat(t *testing.T) {
	tr := openWorkbenchTerminal(t, 1100, 720)
	app.splitFocusedPane(termAxisCols)
	pump(tr, 8)
	if _, ok := tr.Find("Float Pane"); !ok {
		t.Fatalf("workbench split head lacks the float verb: %v", tr.Texts())
	}
	app.floatFocusedPane()
	tr.Advance(300 * time.Millisecond)
	pump(tr, 4)
	if len(app.termFloats) != 1 {
		t.Fatalf("workbench floats = %d, want 1", len(app.termFloats))
	}
	if got := len(termLeaves(app.termRoot)); got != 1 {
		t.Fatalf("workbench tiled leaves = %d, want 1", got)
	}
	card, ok := tr.Find("Floated terminal pane")
	if !ok {
		t.Fatalf("workbench float card missing: %v", tr.Texts())
	}
	if card.X < 0 || card.Y < 0 || card.X+card.W > 1101 || card.Y+card.H > 721 {
		t.Errorf("workbench float card rect %+v escapes the window", card)
	}
	if out := "../../bin/serow"; os.MkdirAll(out, 0o755) == nil {
		writeShot(t, filepath.Join(out, "workbench-terminal-float-dark.png"), tr)
	}
	// The workbench session snapshot folds the card into the repo tree.
	var d session.Data
	app.snapshotTermPanes(&d)
	if d.TermPanes == nil || countTermLeaves(d.TermPanes) != 2 {
		t.Errorf("workbench snapshot lost the float leaf: %+v", d.TermPanes)
	}
	if tree, ok := d.TermRepos[app.repoRoot()]; !ok || countTermLeaves(tree.Panes) != 2 {
		t.Errorf("workbench repo snapshot lost the float leaf: %+v", d.TermRepos)
	}
	// Closing the terminal panel hides the card without dropping it.
	app.termOpen = false
	app.invalidate()
	pump(tr, 6)
	if _, ok := tr.Find("Floated terminal pane"); ok {
		t.Errorf("closed workbench terminal panel still shows the float card")
	}
	if len(app.termFloats) != 1 {
		t.Errorf("closing the panel dropped the float state")
	}
	app.termOpen = true
	app.invalidate()
	pump(tr, 8)
	if _, ok := tr.Find("Floated terminal pane"); !ok {
		t.Errorf("reopened workbench terminal panel lost the float card")
	}
	// Dock folds the card back into the tiled split.
	if err := tr.Click("Dock Pane"); err != nil {
		t.Fatalf("dock click: %v", err)
	}
	tr.Advance(300 * time.Millisecond)
	pump(tr, 4)
	if len(app.termFloats) != 0 {
		t.Errorf("workbench floats after dock = %d, want 0", len(app.termFloats))
	}
	if got := len(termLeaves(app.termRoot)); got != 2 {
		t.Errorf("workbench tiled leaves after dock = %d, want 2", got)
	}
}

// TestWorkbenchFloatParksPerRepo pins repository parking: switching
// repositories parks the active repo's float cards with its tree and
// restores them when that repository returns.
func TestWorkbenchFloatParksPerRepo(t *testing.T) {
	resetAppState()
	t.Cleanup(resetAppState)
	app.surface = surfaceFull
	leafA := &termPane{axis: termAxisLeaf, id: 1}
	leafA.tv = &term.View{}
	f := &termFloat{root: leafA, focus: leafA}
	app.termFloats = []*termFloat{f}
	app.termFocus = leafA
	app.termView = leafA.tv

	app.switchWorkbenchTerminals("/repo/a", "/repo/b")
	if len(app.termFloats) != 0 {
		t.Fatalf("switching left active floats: %v", app.termFloats)
	}
	st := app.termRepos["/repo/a"]
	if st == nil || len(st.floats) != 1 || st.floats[0] != f {
		t.Fatalf("repo a floats were not parked: %+v", st)
	}
	app.switchWorkbenchTerminals("/repo/b", "/repo/a")
	if len(app.termFloats) != 1 || app.termFloats[0] != f {
		t.Fatalf("returning to repo a lost its floats: %v", app.termFloats)
	}
	if app.termFocus != leafA || app.termView != leafA.tv {
		t.Errorf("returning to repo a lost its focus: %v %v", app.termFocus, app.termView)
	}
}
