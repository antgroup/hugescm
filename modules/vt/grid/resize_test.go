package grid

import (
	"strings"
	"testing"
)

// Grid column-reflow resize tests (AUTHOR mapping: grid[Line(n)][Column(m)] = x → *g.Row(Line(n)).Mut(Column(m)) = x); green pins the iteration direction, wide-char Spacer handling, and ReflowRemap tracking.

// mkCell is the `cell(c: char)` builder: a blank cell carrying rune c.
func mkCell(c rune) Cell { return MakeCell(c, 0, 0, 0, WideNarrow) }

// mkWrapCell is the `wrap_cell` shape: a content cell with the soft-wrap marker.
func mkWrapCell(c rune) Cell { x := mkCell(c); x.SetWrapLine(true); return x }

// mkWideCell is the `wide_cell` shape: a content cell marked WideWide.
func mkWideCell(c rune) Cell { x := mkCell(c); return x.WithWide(WideWide) }

// mkSpacerCell is the `spacer_cell` shape: a blank cell marked WideSpacer.
func mkSpacerCell() Cell { return MakeCell(0, 0, 0, 0, WideSpacer) }

// TestGridGrowReflowCollapseClampsViewport: a scrolled viewport whose wrapped line unwraps to fewer rows clamps its offset.
func TestGridGrowReflowCollapseClampsViewport(t *testing.T) {
	g := New(8, 4, 100)
	for r := range 8 {
		row := g.Row(Line(r))
		for c := range 4 {
			*row.Mut(Column(c)) = mkCell(rune('a' + r*4 + c))
		}
		if r < 7 {
			row.Mut(Column(3)).SetWrapLine(true)
		}
	}

	g.ScrollUp(Line(0), Line(8), 2) // two wrapped rows fall into history
	if g.HistorySize() == 0 {
		t.Fatal("setup produced no history")
	}
	g.ScrollDisplayTop()
	if g.DisplayOffset() == 0 {
		t.Fatal("viewport is not pinned into history")
	}

	g.Resize(true, 6, 32, PromptRedrawOff) // the whole line unwraps into one row, fewer than the screen
	if got := g.DisplayOffset(); got < 0 || got > g.HistorySize() {
		t.Fatalf("displayOffset=%d outside [0,%d]", got, g.HistorySize())
	}
	if got := g.TotalLines(); got != g.HistorySize()+g.ScreenLines() {
		t.Fatalf("total=%d history=%d screen=%d", got, g.HistorySize(), g.ScreenLines())
	}
	if pos := g.CursorPos(); pos.Row < 0 || pos.Row >= Line(g.ScreenLines()) {
		t.Fatalf("cursor row=%d outside the viewport", pos.Row)
	}

	var text strings.Builder
	for line := g.TopmostLine(); line <= g.BottommostLine(); line++ {
		row := g.Row(line)
		for c := range row.Len() {
			if ch := row.At(Column(c)).Char(); ch != 0 {
				text.WriteRune(ch)
			}
		}
	}
	if !strings.Contains(text.String(), "abcdefghijklmnopqrstuvwx") {
		t.Fatalf("unwrapped content lost: %q", text.String())
	}
}

// shrink_reflow (tests.rs:162): 5 cells on one line reflow down to 2-wide.
func TestGridShrinkReflow(t *testing.T) {
	g := New(1, 5, 2)
	*g.Row(Line(0)).Mut(Column(0)) = mkCell('1')
	*g.Row(Line(0)).Mut(Column(1)) = mkCell('2')
	*g.Row(Line(0)).Mut(Column(2)) = mkCell('3')
	*g.Row(Line(0)).Mut(Column(3)) = mkCell('4')
	*g.Row(Line(0)).Mut(Column(4)) = mkCell('5')

	g.Resize(true, 1, 2, PromptRedrawOff)

	if got := g.TotalLines(); got != 3 {
		t.Fatalf("total_lines=%d want 3", got)
	}
	wantLen2 := func(l Line, desc string) {
		if got := g.Row(l).Len(); got != 2 {
			t.Errorf("%s len=%d want 2", desc, got)
		}
	}
	wantLen2(Line(-2), "Line(-2)")
	wantLen2(Line(-1), "Line(-1)")
	wantLen2(Line(0), "Line(0)")

	if c := g.Row(Line(-2)).At(Column(0)); c != mkCell('1') {
		t.Errorf("Line(-2)[0]=%+v want '1'", c)
	}
	if c := g.Row(Line(-2)).At(Column(1)); c != mkWrapCell('2') {
		t.Errorf("Line(-2)[1]=%+v want wrap '2'", c)
	}
	if c := g.Row(Line(-1)).At(Column(0)); c != mkCell('3') {
		t.Errorf("Line(-1)[0]=%+v want '3'", c)
	}
	if c := g.Row(Line(-1)).At(Column(1)); c != mkWrapCell('4') {
		t.Errorf("Line(-1)[1]=%+v want wrap '4'", c)
	}
	if c := g.Row(Line(0)).At(Column(0)); c != mkCell('5') {
		t.Errorf("Line(0)[0]=%+v want '5'", c)
	}
	if c := g.Row(Line(0)).At(Column(1)); c != (Cell(0)) {
		t.Errorf("Line(0)[1]=%+v want blank", c)
	}
}

// shrink_reflow_twice (tests.rs:188): two consecutive shrinks end where one does.
func TestGridShrinkReflowTwice(t *testing.T) {
	g := New(1, 5, 2)
	*g.Row(Line(0)).Mut(Column(0)) = mkCell('1')
	*g.Row(Line(0)).Mut(Column(1)) = mkCell('2')
	*g.Row(Line(0)).Mut(Column(2)) = mkCell('3')
	*g.Row(Line(0)).Mut(Column(3)) = mkCell('4')
	*g.Row(Line(0)).Mut(Column(4)) = mkCell('5')

	g.Resize(true, 1, 4, PromptRedrawOff)
	g.Resize(true, 1, 2, PromptRedrawOff)

	if got := g.TotalLines(); got != 3 {
		t.Fatalf("total_lines=%d want 3", got)
	}
	if c := g.Row(Line(-2)).At(Column(0)); c != mkCell('1') {
		t.Errorf("Line(-2)[0]=%+v want '1'", c)
	}
	if c := g.Row(Line(-2)).At(Column(1)); c != mkWrapCell('2') {
		t.Errorf("Line(-2)[1]=%+v want wrap '2'", c)
	}
	if c := g.Row(Line(-1)).At(Column(0)); c != mkCell('3') {
		t.Errorf("Line(-1)[0]=%+v want '3'", c)
	}
	if c := g.Row(Line(-1)).At(Column(1)); c != mkWrapCell('4') {
		t.Errorf("Line(-1)[1]=%+v want wrap '4'", c)
	}
	if c := g.Row(Line(0)).At(Column(0)); c != mkCell('5') {
		t.Errorf("Line(0)[0]=%+v want '5'", c)
	}
	if c := g.Row(Line(0)).At(Column(1)); c != (Cell(0)) {
		t.Errorf("Line(0)[1]=%+v want blank", c)
	}
}

// shrink_reflow_empty_cell_inside_line: an empty cell inside a line survives reflow on its own row — this test pins the iteration direction (TakeAll newest→oldest + backward walk keeps the remap index consistent with the drain+rev shape).
func TestGridShrinkReflowEmptyCellInsideLine(t *testing.T) {
	g := New(1, 5, 3)
	*g.Row(Line(0)).Mut(Column(0)) = mkCell('1')
	*g.Row(Line(0)).Mut(Column(1)) = Cell(0)
	*g.Row(Line(0)).Mut(Column(2)) = mkCell('3')
	*g.Row(Line(0)).Mut(Column(3)) = mkCell('4')
	*g.Row(Line(0)).Mut(Column(4)) = Cell(0)

	g.Resize(true, 1, 2, PromptRedrawOff)

	if got := g.TotalLines(); got != 2 {
		t.Fatalf("after first resize total_lines=%d want 2", got)
	}
	if c := g.Row(Line(-1)).At(Column(0)); c != mkCell('1') {
		t.Errorf("Line(-1)[0]=%+v want '1'", c)
	}
	if c := g.Row(Line(-1)).At(Column(1)); c != mkWrapCell(0) {
		t.Errorf("Line(-1)[1]=%+v want wrap-blank", c)
	}
	if c := g.Row(Line(0)).At(Column(0)); c != mkCell('3') {
		t.Errorf("Line(0)[0]=%+v want '3'", c)
	}
	if c := g.Row(Line(0)).At(Column(1)); c != mkCell('4') {
		t.Errorf("Line(0)[1]=%+v want '4'", c)
	}

	g.Resize(true, 1, 1, PromptRedrawOff)

	if got := g.TotalLines(); got != 4 {
		t.Fatalf("after second resize total_lines=%d want 4", got)
	}
	if c := g.Row(Line(-3)).At(Column(0)); c != mkWrapCell('1') {
		t.Errorf("Line(-3)[0]=%+v want wrap '1'", c)
	}
	if c := g.Row(Line(-2)).At(Column(0)); c != mkWrapCell(0) {
		t.Errorf("Line(-2)[0]=%+v want wrap-blank", c)
	}
	if c := g.Row(Line(-1)).At(Column(0)); c != mkWrapCell('3') {
		t.Errorf("Line(-1)[0]=%+v want wrap '3'", c)
	}
	if c := g.Row(Line(0)).At(Column(0)); c != mkCell('4') {
		t.Errorf("Line(0)[0]=%+v want '4'", c)
	}
}

// grow_reflow (tests.rs:253): a wrapped 2-wide row rejoins the next on grow.
func TestGridGrowReflow(t *testing.T) {
	g := New(2, 2, 0)
	*g.Row(Line(0)).Mut(Column(0)) = mkCell('1')
	*g.Row(Line(0)).Mut(Column(1)) = mkWrapCell('2')
	*g.Row(Line(1)).Mut(Column(0)) = mkCell('3')
	*g.Row(Line(1)).Mut(Column(1)) = Cell(0)

	g.Resize(true, 2, 3, PromptRedrawOff)

	if got := g.TotalLines(); got != 2 {
		t.Fatalf("total_lines=%d want 2", got)
	}
	if got := g.Row(Line(0)).Len(); got != 3 {
		t.Errorf("Line(0) len=%d want 3", got)
	}
	if c := g.Row(Line(0)).At(Column(0)); c != mkCell('1') {
		t.Errorf("Line(0)[0]=%+v want '1'", c)
	}
	if c := g.Row(Line(0)).At(Column(1)); c != mkCell('2') {
		t.Errorf("Line(0)[1]=%+v want '2'", c)
	}
	if c := g.Row(Line(0)).At(Column(2)); c != mkCell('3') {
		t.Errorf("Line(0)[2]=%+v want '3'", c)
	}
	// Rest of grid empty.
	if got := g.Row(Line(1)).Len(); got != 3 {
		t.Errorf("Line(1) len=%d want 3", got)
	}
	for c := range 3 {
		if cell := g.Row(Line(1)).At(Column(c)); cell != (Cell(0)) {
			t.Errorf("Line(1)[%d]=%+v want blank", c, cell)
		}
	}
}

// grow_reflow_multiline: three soft-wrapped rows chain into one on a wide-enough grow — pins iteration direction AND wrapline preservation across the chained merge (clear the OLD last cell's wrapline before appending the next, so the appended wrapline bit survives).
func TestGridGrowReflowMultiline(t *testing.T) {
	g := New(3, 2, 0)
	*g.Row(Line(0)).Mut(Column(0)) = mkCell('1')
	*g.Row(Line(0)).Mut(Column(1)) = mkWrapCell('2')
	*g.Row(Line(1)).Mut(Column(0)) = mkCell('3')
	*g.Row(Line(1)).Mut(Column(1)) = mkWrapCell('4')
	*g.Row(Line(2)).Mut(Column(0)) = mkCell('5')
	*g.Row(Line(2)).Mut(Column(1)) = mkCell('6')

	g.Resize(true, 3, 6, PromptRedrawOff)

	if got := g.TotalLines(); got != 3 {
		t.Fatalf("total_lines=%d want 3", got)
	}
	if got := g.Row(Line(0)).Len(); got != 6 {
		t.Errorf("Line(0) len=%d want 6", got)
	}
	want := []rune{'1', '2', '3', '4', '5', '6'}
	for c, w := range want {
		if got := g.Row(Line(0)).At(Column(c)); got != mkCell(w) {
			t.Errorf("Line(0)[%d]=%+v want %q", c, got, w)
		}
	}
	// Rest empty.
	for r := 1; r < 3; r++ {
		if got := g.Row(Line(r)).Len(); got != 6 {
			t.Errorf("Line(%d) len=%d want 6", r, got)
		}
		for c := range 6 {
			if cell := g.Row(Line(r)).At(Column(c)); cell != (Cell(0)) {
				t.Errorf("Line(%d)[%d]=%+v want blank", r, c, cell)
			}
		}
	}
}

// grow_reflow_disabled (tests.rs:308): reflow=false leaves the wrap marker in place and grows rows without rejoining.
func TestGridGrowReflowDisabled(t *testing.T) {
	g := New(2, 2, 0)
	*g.Row(Line(0)).Mut(Column(0)) = mkCell('1')
	*g.Row(Line(0)).Mut(Column(1)) = mkWrapCell('2')
	*g.Row(Line(1)).Mut(Column(0)) = mkCell('3')
	*g.Row(Line(1)).Mut(Column(1)) = Cell(0)

	g.Resize(false, 2, 3, PromptRedrawOff)

	if got := g.TotalLines(); got != 2 {
		t.Fatalf("total_lines=%d want 2", got)
	}
	if c := g.Row(Line(0)).At(Column(0)); c != mkCell('1') {
		t.Errorf("Line(0)[0]=%+v want '1'", c)
	}
	if c := g.Row(Line(0)).At(Column(1)); c != mkWrapCell('2') {
		t.Errorf("Line(0)[1]=%+v want wrap '2'", c)
	}
	if c := g.Row(Line(0)).At(Column(2)); c != (Cell(0)) {
		t.Errorf("Line(0)[2]=%+v want blank", c)
	}
	if c := g.Row(Line(1)).At(Column(0)); c != mkCell('3') {
		t.Errorf("Line(1)[0]=%+v want '3'", c)
	}
	if c := g.Row(Line(1)).At(Column(1)); c != (Cell(0)) {
		t.Errorf("Line(1)[1]=%+v want blank", c)
	}
	if c := g.Row(Line(1)).At(Column(2)); c != (Cell(0)) {
		t.Errorf("Line(1)[2]=%+v want blank", c)
	}
}

// shrink_reflow_disabled (tests.rs:331): reflow=false truncates.
func TestGridShrinkReflowDisabled(t *testing.T) {
	g := New(1, 5, 2)
	*g.Row(Line(0)).Mut(Column(0)) = mkCell('1')
	*g.Row(Line(0)).Mut(Column(1)) = mkCell('2')
	*g.Row(Line(0)).Mut(Column(2)) = mkCell('3')
	*g.Row(Line(0)).Mut(Column(3)) = mkCell('4')
	*g.Row(Line(0)).Mut(Column(4)) = mkCell('5')

	g.Resize(false, 1, 2, PromptRedrawOff)

	if got := g.TotalLines(); got != 1 {
		t.Fatalf("total_lines=%d want 1", got)
	}
	if c := g.Row(Line(0)).At(Column(0)); c != mkCell('1') {
		t.Errorf("Line(0)[0]=%+v want '1'", c)
	}
	if c := g.Row(Line(0)).At(Column(1)); c != mkCell('2') {
		t.Errorf("Line(0)[1]=%+v want '2'", c)
	}
}

// shrink_reflow_remap_tracks_displaced_wide_char: a wrapped tail of exactly columns-1 cells is buffered into the next row whose first cell is a wide char; the spacer logic displaces that wide char into the following push, so the remap must record the row AFTER the one receiving the buffered tail.
func TestGridShrinkReflowRemapTracksDisplacedWideChar(t *testing.T) {
	g := New(3, 8, 4)
	for n, c := range "1234567" {
		*g.Row(Line(0)).Mut(Column(n)) = mkCell(c)
	}
	*g.Row(Line(0)).Mut(Column(6)) = mkWrapCell('7')
	*g.Row(Line(1)).Mut(Column(0)) = mkWideCell('W')
	*g.Row(Line(1)).Mut(Column(1)) = mkSpacerCell()
	*g.Row(Line(1)).Mut(Column(2)) = mkCell('x')

	g.trackReflowRemap = true
	g.Resize(true, 3, 4, PromptRedrawOff)
	g.trackReflowRemap = false

	remap := g.reflowRemap
	if remap == nil {
		t.Fatal("remap must be recorded")
	}
	if remap.BaseAbs != 0 {
		t.Errorf("remap.BaseAbs=%d want 0", remap.BaseAbs)
	}
	want := []int64{0, 2, 3}
	if len(remap.NewPos) != len(want) {
		t.Fatalf("remap.NewPos=%v want %v", remap.NewPos, want)
	}
	for i, w := range want {
		if got := remap.NewPos[i]; got != w {
			t.Errorf("remap.NewPos[%d]=%d want %d", i, got, w)
		}
	}

	// Cross-check against where the wide char actually sits.
	screen := int32(g.ScreenLines())
	total := int32(g.TotalLines())
	wideLine := Line(2 - (total - screen))
	if c := g.Row(wideLine).At(Column(0)); c != mkWideCell('W') {
		t.Errorf("wide char at Line(%d)[0]=%+v want wide 'W'", wideLine, c)
	}
}

// grow_reflow_remap_tracks_unmerged_wide_char: the merge target has exactly one free column, so only a leading spacer is appended and the wide char stays on its own row — the remap must record the pushed remainder row, not the merge target.
func TestGridGrowReflowRemapTracksUnmergedWideChar(t *testing.T) {
	g := New(2, 4, 2)
	for n, c := range "1234" {
		*g.Row(Line(0)).Mut(Column(n)) = mkCell(c)
	}
	*g.Row(Line(0)).Mut(Column(3)) = mkWrapCell('4')
	*g.Row(Line(1)).Mut(Column(0)) = mkWideCell('W')
	*g.Row(Line(1)).Mut(Column(1)) = mkSpacerCell()

	g.trackReflowRemap = true
	g.Resize(true, 2, 5, PromptRedrawOff)
	g.trackReflowRemap = false

	remap := g.reflowRemap
	if remap == nil {
		t.Fatal("remap must be recorded")
	}
	if remap.BaseAbs != 0 {
		t.Errorf("remap.BaseAbs=%d want 0", remap.BaseAbs)
	}
	want := []int64{0, 1}
	if len(remap.NewPos) != len(want) {
		t.Fatalf("remap.NewPos=%v want %v", remap.NewPos, want)
	}
	for i, w := range want {
		if got := remap.NewPos[i]; got != w {
			t.Errorf("remap.NewPos[%d]=%d want %d", i, got, w)
		}
	}
	if c := g.Row(Line(1)).At(Column(0)); c != mkWideCell('W') {
		t.Errorf("Line(1)[0]=%+v want wide 'W'", c)
	}
}

// TestResizeFastPathInspectsSpareRows pins the fast-path predicate matching the reference scan across spare rows.
func TestResizeFastPathInspectsSpareRows(t *testing.T) {
	g := New(3, 10, 10)
	g.InitializeAll()
	row := g.Row(Line(-10))
	for i := range 8 {
		row.Put(Column(i), MakeCell('a', 0, 0, 0, 0))
	}
	g.ClearHistory()
	g.ResetRegionFill(Line(2), Line(3), Cell(0x1234))
	g.Resize(true, 3, 5, PromptRedrawOff)
	if g.TotalLines() != 4 || g.HistorySize() != 1 {
		t.Fatalf("resize result lines=%d history=%d, want 4/1", g.TotalLines(), g.HistorySize())
	}
}

// TestResizeFastPathFillTail pins the shrink fast path's tail predicate: empty and fill cells truncate; content and marked fill do not.
func TestResizeFastPathFillTail(t *testing.T) {
	g := New(2, 8, 10)
	row := g.Row(Line(0))
	bg := BackgroundCell(NamedColorOf(1))
	row.Put(Column(0), mkCell('a'))
	for c := 1; c < 8; c++ {
		row.Put(Column(c), bg)
	}
	if g.raw.anyRowOccOver(4) {
		t.Fatal("bg-only tail should not block the shrink fast path")
	}
	row.Put(Column(5), mkCell('x'))
	if !g.raw.anyRowOccOver(4) {
		t.Fatal("content past columns not detected")
	}
	row.Put(Column(5), bg)
	row.Put(Column(6), bg.AddMarks(FlagWrapLine))
	if !g.raw.anyRowOccOver(4) {
		t.Fatal("marked fill past columns must count as content")
	}
}

// TestResizeFastPathMismatchedFillTail pins that fill styles other than the boundary cell stay real content.
func TestResizeFastPathMismatchedFillTail(t *testing.T) {
	g := New(2, 8, 10)
	row := g.Row(Line(0))
	bg := BackgroundCell(NamedColorOf(1))
	other := BackgroundCell(NamedColorOf(2))
	row.Put(Column(0), MakeCell('a', 0, 0, 0, WideNarrow))
	for c := 1; c < 8; c++ {
		if c == 6 {
			row.Put(Column(c), other)
			continue
		}
		row.Put(Column(c), bg)
	}
	if !g.raw.anyRowOccOver(4) {
		t.Fatal("mismatched fill tail must not take the shrink fast path")
	}
}

// TestGridShrinkGrowFillTail pins fill-tail truncation on shrink and fill extension on grow.
func TestGridShrinkGrowFillTail(t *testing.T) {
	g := New(2, 12, 10)
	bg := BackgroundCell(NamedColorOf(1))
	row := g.Row(Line(0))
	row.Put(Column(0), mkCell('a'))
	row.Put(Column(1), mkCell('b'))
	for c := 2; c < 12; c++ {
		row.Put(Column(c), bg)
	}
	g.Resize(true, 2, 8, PromptRedrawOff)
	if got := g.TotalLines(); got != 2 {
		t.Fatalf("after shrink total_lines=%d want 2", got)
	}
	if got := g.Row(Line(0)).At(Column(0)); got != mkCell('a') {
		t.Fatalf("content lost: %+v", got)
	}
	for c := 2; c < 8; c++ {
		if got := g.Row(Line(0)).At(Column(c)); got != bg {
			t.Fatalf("after shrink col %d = %+v, want fill", c, got)
		}
	}
	g.Resize(true, 2, 12, PromptRedrawOff)
	if got := g.TotalLines(); got != 2 {
		t.Fatalf("after grow total_lines=%d want 2", got)
	}
	for c := 2; c < 12; c++ {
		if got := g.Row(Line(0)).At(Column(c)); got != bg {
			t.Fatalf("after grow col %d = %+v, want fill", c, got)
		}
	}
}
