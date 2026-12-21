package serow

// editor_rebuild_test.go covers the editor's pointer selection against
// the window's whole-page rebuild.

import (
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"
)

// TestEditorSelectionSurvivesPageRebuild pins a drag across a rebuild: the
// page waits for the release, so the element hearing it stays mounted, the
// deferred rebuild lands after, and a plain hover does not extend the
// selection (the sticky drag).
func TestEditorSelectionSurvivesPageRebuild(t *testing.T) {
	body := ""
	for i := range 24 {
		body += "line " + string(rune('a'+i)) + " of the fixture text\n"
	}
	dir := scratchGitRepo(t, map[string]string{"a.txt": body})
	resetAppState()
	t.Cleanup(resetAppState)
	if err := app.openTab(dir); err != nil {
		t.Fatal(err)
	}
	tr := ui.NewTester(app.view, float32(1200), float32(760))
	tr.SetDark(true)
	pump(tr, 8)
	wt := app.tab()
	app.openCodeTab(wt, "a.txt")
	pump(tr, 10)
	ft := wt.activeFileTab()
	if ft == nil || ft.ed == nil {
		t.Fatalf("no editor: %+v", ft)
	}
	ed := ft.ed

	lineOff := func(line int) int {
		off := 0
		for i, l := range strings.SplitAfter(body, "\n") {
			if i == line {
				return off
			}
			off += len(l)
		}
		return off
	}
	box, ok := tr.Find("Code editor")
	if !ok {
		t.Fatalf("no editor box: %v", tr.Texts())
	}
	point := func(line int) ui.Point {
		r, _ := ed.Rect(lineOff(line))
		return ui.Point{X: box.X + r.X + 2, Y: box.Y + r.Y + r.H/2}
	}
	from, to := point(3), point(7)
	tr.PressButton(from, 0, 1)
	tr.MoveTo(to)
	t.Logf("dragging: %+v", ed.Selections())

	// A page rebuild is asked for mid-drag, as a watcher event would.
	v0 := app.ver.Peek()
	app.invalidate()
	tr.Frame()
	tr.Frame()
	if app.ver.Peek() != v0 {
		t.Fatalf("the page rebuilt under a held pointer (ver %d -> %d)", v0, app.ver.Peek())
	}
	tr.ReleaseButton(point(7), 0)
	tr.Frame()
	tr.Frame()
	if app.ver.Peek() == v0 {
		t.Errorf("the deferred rebuild never landed after the release")
	}
	before := ed.Selections()
	box, _ = tr.Find("Code editor")

	// Plain hover after the release: a stale gesture would extend.
	tr.MoveTo(point(12))
	after := ed.Selections()
	if len(before) != len(after) || before[0].Head != after[0].Head {
		t.Errorf("the selection followed a released pointer: %+v -> %+v", before, after)
	}
}
