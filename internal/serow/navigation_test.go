package serow

// navigation_test.go covers the visit stack and its editor wiring.

import (
	"testing"

	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/editor"
)

func TestNavHistoryStack(t *testing.T) {
	var h navHistory
	h.open(navVisit{path: "a.go"})
	h.open(navVisit{path: "b.go"})
	h.open(navVisit{path: "c.go"})
	if h.next != 3 || !h.canMove(-1) || h.canMove(1) {
		t.Fatalf("stack after three opens: next %d", h.next)
	}
	// Reopening the current document keeps its stop.
	h.open(navVisit{path: "c.go"})
	if h.next != 3 {
		t.Errorf("a same-document open grew the stack to %d", h.next)
	}
	// The cursor refreshes the current stop only.
	h.cursor(navVisit{path: "c.go", line: 9, col: 2})
	if h.entries[2].line != 9 {
		t.Errorf("the cursor did not land on the top stop: %+v", h.entries[2])
	}
	v, ok := h.move(-1)
	if !ok || v.path != "b.go" || h.next != 2 {
		t.Fatalf("back = %+v, ok %v, next %d", v, ok, h.next)
	}
	// A new open after a back truncates the forward tail.
	h.open(navVisit{path: "d.go"})
	if h.next != 3 || h.entries[2].path != "d.go" || h.canMove(1) {
		t.Fatalf("the forward tail survived a new open: %+v next %d", h.entries, h.next)
	}
	// Relocation follows a rename and deletion drops a subtree.
	h.relocate(func(p string) string {
		if p == "d.go" {
			return "e.go"
		}
		return p
	})
	if h.entries[2].path != "e.go" {
		t.Errorf("relocate left %q", h.entries[2].path)
	}
	h.removeUnder("b.go")
	if len(h.entries) != 2 || h.entries[0].path != "a.go" || h.entries[1].path != "e.go" || h.next != 2 {
		t.Errorf("removeUnder left %+v next %d", h.entries, h.next)
	}
}

// TestNavBackForward walks two files and returns to the first caret.
func TestNavBackForward(t *testing.T) {
	dir := scratchGitRepo(t, map[string]string{
		"a.go": "package a\n\nfunc a() {}\n\n// tail\n",
		"b.go": "package b\n",
	})
	tr, tab := discardFlow(t, dir)
	app.openCodeTab(tab, "a.go")
	ft := waitCodeEditor(t, tr, tab, "a.go")
	if ft == nil || ft.path != "a.go" {
		t.Fatalf("a.go never opened: %+v", ft)
	}
	ft.ed.GoTo(editor.Pos{Line: 2, Col: 1})
	pump(tr, 2)

	app.openCodeTab(tab, "b.go")
	waitCodeEditor(t, tr, tab, "b.go")
	if ft := tab.activeFileTab(); ft == nil || ft.path != "b.go" {
		t.Fatalf("b.go never opened: %+v", ft)
	}
	// The button is the visible entrance.
	if err := tr.Click("Go back"); err != nil {
		t.Fatalf("back button: %v", err)
	}
	pumpUntil(t, tr, func() bool {
		ft := tab.activeFileTab()
		return ft != nil && ft.path == "a.go" && ft.ed != nil
	}, "the back move")
	pump(tr, 4)
	ft = tab.activeFileTab()
	if pos := ft.ed.CursorPos(); pos.Line != 2 || pos.Col != 1 {
		t.Errorf("back restored the caret to %+v, want 2:1", pos)
	}
	if err := tr.Click("Go forward"); err != nil {
		t.Fatalf("forward button: %v", err)
	}
	pumpUntil(t, tr, func() bool {
		ft := tab.activeFileTab()
		return ft != nil && ft.path == "b.go"
	}, "the forward move")
}

// TestNavNewOpenTruncatesForward pins the forward tail's retirement.
func TestNavNewOpenTruncatesForward(t *testing.T) {
	dir := scratchGitRepo(t, map[string]string{
		"a.go": "package a\n",
		"b.go": "package b\n",
		"c.go": "package c\n",
	})
	tr, tab := discardFlow(t, dir)
	app.openCodeTab(tab, "a.go")
	pump(tr, 4)
	app.openCodeTab(tab, "b.go")
	pump(tr, 4)
	app.navMove(-1)
	pump(tr, 4)
	if ft := tab.activeFileTab(); ft == nil || ft.path != "a.go" {
		t.Fatalf("the back move landed on %+v", ft)
	}
	// A new open truncates b.go; forward has nowhere to go.
	app.openCodeTab(tab, "c.go")
	pump(tr, 4)
	app.navMove(1)
	pump(tr, 2)
	if ft := tab.activeFileTab(); ft == nil || ft.path != "c.go" {
		t.Errorf("forward after a new open moved to %+v", ft)
	}
	// The forward chord does nothing at the end of the stack.
	tr.Key(ui.Ctrl|ui.Shift, ui.KeyMinus)
	pump(tr, 2)
	if ft := tab.activeFileTab(); ft == nil || ft.path != "c.go" {
		t.Errorf("the end-of-stack chord moved to %+v", ft)
	}
}

// TestNavJumpKeepsUTF16Columns pins the saved stop's protocol column: a
// jump target on a line with wide runes returns to the intended column.
func TestNavJumpKeepsUTF16Columns(t *testing.T) {
	dir := scratchGitRepo(t, map[string]string{"a.go": "package a\n// 中文abc\n"})
	tr, tab := discardFlow(t, dir)
	app.openCodeTab(tab, "a.go")
	pump(tr, 6)
	// UTF-16 column 5 is after "// 中文" (byte column 9).
	app.navJump(tab, navVisit{path: "a.go", line: 1, col: 5, utf16: true})
	app.invalidate()
	pump(tr, 6)
	ft := tab.activeFileTab()
	if ft == nil || ft.ed == nil {
		t.Fatalf("a.go missing: %+v", ft)
	}
	if pos := ft.ed.CursorPos(); pos.Line != 1 || pos.Col != 9 {
		t.Fatalf("nav jump landed at %+v, want 1:9", pos)
	}
}
