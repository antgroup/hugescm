package crosswords

import (
	"testing"

	"github.com/antgroup/hugescm/modules/vt/grid"
)

// parkedCell returns the parked screen's cell at (row, col).
func parkedCell(t *Crosswords, row int, col grid.Column) grid.Cell {
	return t.PageGrid(grid.PageAlt).Cell(grid.NewPos(grid.Line(int32(row)), col))
}

// TestApplyVTToParkedLeavesVisibleScreen pins that a page-addressed write only touches the parked screen.
func TestApplyVTToParkedLeavesVisibleScreen(t *testing.T) {
	term := newTerm(3, 10, 0)
	feed(term, "MAIN")
	term.ApplyVTTo(grid.PageAlt, []byte("\x1b[31mALT"))

	assertRow(t, term, 0, "MAIN", "visible screen")
	if x, y := term.grid.CursorPos().Col, term.grid.CursorPos().Row; x != 4 || y != 0 {
		t.Fatalf("visible cursor = (%d,%d), want (4,0)", x, y)
	}
	if got := parkedCell(term, 0, 0).Char(); got != 'A' {
		t.Fatalf("parked cell(0,0) = %q, want A", got)
	}
	if got := parkedCell(term, 0, 2).Char(); got != 'T' {
		t.Fatalf("parked cell(0,2) = %q, want T", got)
	}
	if fg := term.PageGrid(grid.PageAlt).PenStyle().FG; fg.Kind() != grid.ColorNamed || fg.Named() != grid.NamedRed {
		t.Fatalf("parked pen fg = %+v, want named red", fg)
	}
	if fg := term.grid.PenStyle().FG; fg != (grid.Color(0)) {
		t.Fatalf("visible pen leaked the parked SGR: %+v", fg)
	}
	if p := term.grid.CursorPos(); p.Col != 4 {
		t.Fatalf("visible cursor moved to %d", p.Col)
	}
}

// TestApplyVTToParkedIsolatesStructuralState pins that modes, margins, and regions stay page-local.
func TestApplyVTToParkedIsolatesStructuralState(t *testing.T) {
	term := newTerm(5, 10, 0)
	beforeStart, beforeEnd := term.scrollStart, term.scrollEnd

	term.ApplyVTTo(grid.PageAlt, []byte("\x1b[?7l\x1b[2;4r"))
	if !term.mode.Has(ModeLineWrap) {
		t.Fatal("visible autowrap changed by a parked write")
	}
	if term.scrollStart != beforeStart || term.scrollEnd != beforeEnd {
		t.Fatalf("visible scroll region changed: %d..%d", term.scrollStart, term.scrollEnd)
	}
	if term.pageStates[grid.PageAlt].mode.Has(ModeLineWrap) {
		t.Fatal("parked autowrap not recorded")
	}
	if term.pageStates[grid.PageAlt].scrollStart != 1 || term.pageStates[grid.PageAlt].scrollEnd != 4 {
		t.Fatalf("parked region = %d..%d, want 1..4", term.pageStates[grid.PageAlt].scrollStart, term.pageStates[grid.PageAlt].scrollEnd)
	}

	// The parked page keeps its own region on a later write.
	term.ApplyVTTo(grid.PageAlt, []byte("\x1b[1;1Htop"))
	if got := parkedCell(term, 0, 0).Char(); got != 't' {
		t.Fatalf("parked row 0 = %q, want t", got)
	}
}

// TestApplyVTToParkedRISStaysPageLocal pins that a parked RIS resets only the parked screen.
func TestApplyVTToParkedRISStaysPageLocal(t *testing.T) {
	term := newTerm(3, 10, 0)
	feed(term, "MAIN")
	term.ApplyVTTo(grid.PageAlt, []byte("ALT\x1bc"))
	assertRow(t, term, 0, "MAIN", "visible screen after parked RIS")
	for _, col := range []grid.Column{0, 1, 2} {
		if got := parkedCell(term, 0, col).Char(); got != 0 {
			t.Fatalf("parked cell(0,%d) = %q, want blank after RIS", col, got)
		}
	}
	if term.pageStates[grid.PageAlt].mode != ModeDefault {
		t.Fatalf("parked mode = %#x, want default", term.pageStates[grid.PageAlt].mode)
	}
	if term.ActivePage() != grid.PageMain {
		t.Fatal("parked RIS changed the visible page")
	}
}

// TestApplyVTToParkedIgnoresScreenSwitches pins that alt-screen sequences in parked bytes do not move the visible screen.
func TestApplyVTToParkedIgnoresScreenSwitches(t *testing.T) {
	term := newTerm(3, 10, 0)
	feed(term, "MAIN")
	term.ApplyVTTo(grid.PageAlt, []byte("X\x1b[?1049hY"))
	if term.ActivePage() != grid.PageMain {
		t.Fatal("parked 1049h switched the visible screen")
	}
	assertRow(t, term, 0, "MAIN", "visible screen")
	if got := parkedCell(term, 0, 0).Char(); got != 'X' {
		t.Fatalf("parked cell(0,0) = %q, want X", got)
	}
	if got := parkedCell(term, 0, 1).Char(); got != 'Y' {
		t.Fatalf("parked cell(0,1) = %q, want Y (1049h ignored)", got)
	}
}

// TestApplyVTToParkedCarriesSplitSequences pins the per-page parser across writes.
func TestApplyVTToParkedCarriesSplitSequences(t *testing.T) {
	term := newTerm(3, 10, 0)
	term.ApplyVTTo(grid.PageAlt, []byte("\x1b[3"))
	term.ApplyVTTo(grid.PageAlt, []byte("1mZ"))
	if fg := term.PageGrid(grid.PageAlt).PenStyle().FG; fg.Kind() != grid.ColorNamed || fg.Named() != grid.NamedRed {
		t.Fatalf("parked pen = %+v, want named red", fg)
	}
	if got := parkedCell(term, 0, 0).Char(); got != 'Z' {
		t.Fatalf("parked cell(0,0) = %q, want Z", got)
	}
	if fg := term.grid.PenStyle().FG; fg != (grid.Color(0)) {
		t.Fatalf("visible pen changed by a split parked sequence: %+v", fg)
	}
}

// TestMoveRectToParkedLeavesVisibleScreen pins a lossless rect move on the parked page.
func TestMoveRectToParkedLeavesVisibleScreen(t *testing.T) {
	term := newTerm(3, 10, 0)
	feed(term, "MAIN")
	term.ApplyVTTo(grid.PageAlt, []byte("ALT"))

	fill := grid.MakeCell(0, 0, 0, 0, grid.WideNarrow)
	term.moveRectTo(grid.PageAlt, grid.Rect{Left: 0, Top: 0, Right: 2, Bottom: 0}, grid.Rect{Left: 5, Top: 0, Right: 7, Bottom: 0}, grid.Rect{Left: 0, Top: 0, Right: 2, Bottom: 0}, fill)

	assertRow(t, term, 0, "MAIN", "visible screen")
	if got := parkedCell(term, 0, 0).Char(); got != 0 {
		t.Fatalf("parked cell(0,0) = %q, want the fill", got)
	}
	for i, want := range []rune{'A', 'L', 'T'} {
		if got := parkedCell(term, 0, grid.Column(5+i)).Char(); got != want {
			t.Fatalf("parked cell(0,%d) = %q, want %q", 5+i, got, want)
		}
	}
}

// TestApplyVTToActivePageUsesTheStreamParser pins the active-page branch.
func TestApplyVTToActivePageUsesTheStreamParser(t *testing.T) {
	term := newTerm(3, 10, 0)
	term.ApplyVTTo(grid.PageMain, []byte("live"))
	assertRow(t, term, 0, "live", "active page")
	if got := parkedCell(term, 0, 0).Char(); got != 0 {
		t.Fatalf("parked screen changed: %q", got)
	}
}

// TestAPIPageIsolationAndActivation pins a console buffer page: writes land on it alone, and
// activating it swaps the visible screen without touching the primary's content.
func TestAPIPageIsolationAndActivation(t *testing.T) {
	term := newTerm(3, 10, 0)
	feed(term, "MAIN")
	page, ok := term.NewPage()
	if !ok {
		t.Fatal("NewPage refused")
	}
	term.ApplyVTTo(page, []byte("PAGE"))
	assertRow(t, term, 0, "MAIN", "visible screen after a parked API write")
	if got := term.PageGrid(page).Row(0).At(0).Char(); got != 'P' {
		t.Fatalf("API page row 0 = %q, want P", got)
	}
	if !term.ActivatePage(page) {
		t.Fatal("ActivatePage refused")
	}
	if term.ActivePage() != page {
		t.Fatalf("active page = %d, want %d", term.ActivePage(), page)
	}
	if got := term.Grid().Row(0).At(0).Char(); got != 'P' {
		t.Fatalf("visible row 0 = %q, want P", got)
	}
	if !term.ActivatePage(grid.PageMain) {
		t.Fatal("return to main refused")
	}
	assertRow(t, term, 0, "MAIN", "primary screen after return")
}

// TestAPIPageClose pins close rules: parked API pages close, primary/alternate/active do not.
func TestAPIPageClose(t *testing.T) {
	term := newTerm(3, 10, 0)
	page, ok := term.NewPage()
	if !ok {
		t.Fatal("NewPage refused")
	}
	if !term.ClosePage(page) {
		t.Fatal("parked API page did not close")
	}
	if term.PageGrid(page) != term.mainGrid {
		t.Fatal("closed page did not fall back to main")
	}
	if term.ClosePage(grid.PageMain) || term.ClosePage(grid.PageAlt) {
		t.Fatal("main/alternate must not close")
	}
	page, _ = term.NewPage()
	_ = term.ActivatePage(page)
	if term.ClosePage(page) {
		t.Fatal("active page closed")
	}
}

// TestAPIPagesResizeTogether pins that every console page follows a surface resize and keeps its
// content; activation after the resize shows the resized page.
func TestAPIPagesResizeTogether(t *testing.T) {
	term := newTerm(4, 10, 0)
	p1, _ := term.NewPage()
	p2, _ := term.NewPage()
	term.ApplyVTTo(p1, []byte("one"))
	term.ApplyVTTo(p2, []byte("two"))
	term.SetSize(6, 12)
	for _, page := range []grid.Page{p1, p2} {
		g := term.PageGrid(page)
		if g.ScreenLines() != 6 || g.Columns() != 12 {
			t.Fatalf("page %d size = %dx%d, want 12x6", page, g.Columns(), g.ScreenLines())
		}
		if got := g.Row(0).At(0).Char(); got == 0 {
			t.Fatalf("page %d content lost", page)
		}
	}
	if !term.ActivatePage(p1) {
		t.Fatal("ActivatePage refused")
	}
	if got := term.Grid().Row(0).At(0).Char(); got != 'o' {
		t.Fatalf("active page row 0 = %q, want o", got)
	}
}
