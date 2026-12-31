package vt

import (
	"strings"
	"testing"

	"github.com/antgroup/hugescm/modules/vt/crosswords"
	"github.com/antgroup/hugescm/modules/vt/grid"
)

// selection_text_test.go — Surface.SelectionText: copy payload, soft-wrap rejoin, block semantics.

// L0N renders the two-digit line labels the fixtures inject (L01..L10).
func L0N(i int) string {
	return "L" + string(rune('0'+(i/10)%10)) + string(rune('0'+i%10))
}

func selTextSurface(t *testing.T, desc SurfaceDesc) *Surface {
	t.Helper()
	s, err := NewEngine(&outputTesterDelegate{}).CreateSurface(&desc)
	if err != nil {
		t.Fatalf("CreateSurface: %v", err)
	}
	return s
}

func drag(s *Surface, beginRow, beginCol, endRow, endCol int, kind SelectionKind) {
	s.SelectionBegin(beginRow, beginCol, kind, crosswords.SideLeft)
	s.SelectionUpdate(endRow, endCol, crosswords.SideRight)
}

func TestSelectionText_NoSelectionIsEmpty(t *testing.T) {
	s := selTextSurface(t, SurfaceDesc{Cols: 8, Rows: 2})
	s.Inject([]byte("hello"))
	if got := s.SelectionText(); got != "" {
		t.Fatalf("SelectionText with no selection = %q, want \"\"", got)
	}
}

// TestSelectionText_LineKeepsIndentation: triple-click line selection copies the whole line's
// leading indentation and interior blank rows; trailing blanks still trim.
func TestSelectionText_LineKeepsIndentation(t *testing.T) {
	s := selTextSurface(t, SurfaceDesc{Cols: 20, Rows: 4})
	s.Inject([]byte("    let x = 1;   \r\n\r\n        y();"))
	drag(s, 0, 6, 2, 3, SelectionLine)
	if got, want := s.SelectionText(), "    let x = 1;\n\n        y();"; got != want {
		t.Fatalf("line copy = %q, want %q", got, want)
	}
}

// TestSelectionText_SoftWrapRejoins: a logical line split across two grid rows copies as ONE line.
func TestSelectionText_SoftWrapRejoins(t *testing.T) {
	s := selTextSurface(t, SurfaceDesc{Cols: 8, Rows: 3})
	s.Inject([]byte("abcdefghij")) // 8-col grid → "abcdefgh" + wrap + "ij".
	drag(s, 0, 0, 1, 1, SelectionSimple)
	if got, want := s.SelectionText(), "abcdefghij"; got != want {
		t.Fatalf("soft-wrapped copy = %q, want %q (rows rejoined)", got, want)
	}

	// Fresh surface: the row beyond the selection drags nothing in; the wrap adds no newline.
	s2 := selTextSurface(t, SurfaceDesc{Cols: 8, Rows: 3})
	s2.Inject([]byte("ab\r\nCD\r\nefghijkl")) // two hard rows + one wrapped tail
	drag(s2, 0, 0, 1, 1, SelectionSimple)
	if got, want := s2.SelectionText(), "ab\nCD"; got != want {
		t.Fatalf("hard-row copy = %q, want %q (newline kept)", got, want)
	}
}

// TestSelectionText_MultiLineKeepsEndpointColumns: a diagonal multi-line range uses each row's own column; only same-row ranges may swap ends.
func TestSelectionText_MultiLineKeepsEndpointColumns(t *testing.T) {
	s := selTextSurface(t, SurfaceDesc{Cols: 10, Rows: 2})
	s.Inject([]byte("0123456789\r\nabcdefghij"))
	drag(s, 0, 7, 1, 2, SelectionSimple)
	if got, want := s.SelectionText(), "789\nabc"; got != want {
		t.Fatalf("diagonal copy (start col > end col) = %q, want %q", got, want)
	}
	s.Inject([]byte("\x1b[2J\x1b[H"))
	s.Inject([]byte("0123456789\r\nabcdefghij"))
	drag(s, 0, 2, 1, 7, SelectionSimple)
	if got, want := s.SelectionText(), "23456789\nabcdefgh"; got != want {
		t.Fatalf("diagonal copy (start col < end col) = %q, want %q", got, want)
	}
}

// TestSelectionText_TrailingTrimAndInteriorSpaces: trailing whitespace trims; interior blanks copy verbatim.
func TestSelectionText_TrailingTrimAndInteriorSpaces(t *testing.T) {
	s := selTextSurface(t, SurfaceDesc{Cols: 8, Rows: 2})
	s.Inject([]byte("a b"))
	drag(s, 0, 0, 0, 2, SelectionSimple)
	if got, want := s.SelectionText(), "a b"; got != want {
		t.Fatalf("interior space copy = %q, want %q", got, want)
	}
	// Selecting past the written cells: the blanks are spaces, then trimmed.
	drag(s, 0, 0, 0, 5, SelectionSimple)
	if got := s.SelectionText(); got != "a b" {
		t.Fatalf("blank-tailed copy = %q, want %q", got, "a b")
	}
}

// TestSelectionText_TrimsUnicodeWhitespace pins corehost's whitespace audit: trailing U+3000/NBSP trim, interior keeps.
func TestSelectionText_TrimsUnicodeWhitespace(t *testing.T) {
	s := selTextSurface(t, SurfaceDesc{Cols: 10, Rows: 2})
	s.Inject([]byte("a\u3000b\u3000\u00a0"))
	drag(s, 0, 0, 0, 9, SelectionSimple)
	if got, want := s.SelectionText(), "a\u3000b"; got != want {
		t.Fatalf("unicode trailing trim = %q, want %q", got, want)
	}
}

// TestSelectionText_WideCellsFoldBack: a double-cell rune copies once; the spacer column drops.
func TestSelectionText_WideCellsFoldBack(t *testing.T) {
	s := selTextSurface(t, SurfaceDesc{Cols: 8, Rows: 2})
	s.Inject([]byte("a中文b"))
	drag(s, 0, 0, 0, 6, SelectionSimple)
	if got, want := s.SelectionText(), "a中文b"; got != want {
		t.Fatalf("wide-cell copy = %q, want %q", got, want)
	}
}

// TestSelectionText_BlockKeepsRectangle: same column span per row, newlines between rows.
func TestSelectionText_BlockKeepsRectangle(t *testing.T) {
	s := selTextSurface(t, SurfaceDesc{Cols: 8, Rows: 3})
	s.Inject([]byte("a bcd\r\nxyz"))
	drag(s, 0, 1, 1, 2, SelectionBlock)
	if got, want := s.SelectionText(), " b\nyz"; got != want {
		t.Fatalf("block copy = %q, want %q", got, want)
	}
}

// TestSelectionText_CopiesHalfScrolledSelection: the grid-anchored selection copies even when half off-screen.
func TestSelectionText_CopiesHalfScrolledSelection(t *testing.T) {
	s := selTextSurface(t, SurfaceDesc{Cols: 8, Rows: 4, Scrollback: 50})
	var b []byte
	for i := 1; i <= 10; i++ {
		b = append(b, []byte(L0N(i)+"\r\n")...)
	}
	s.Inject(b[:len(b)-2]) // 10 lines: L01..L10, history holds L01..L06

	drag(s, 0, 0, 3, 3, SelectionSimple) // viewport rows 0..3 = L07..L10
	if got, want := s.SelectionText(), "L07\nL08\nL09\nL10"; got != want {
		t.Fatalf("pre-scroll copy = %q, want %q", got, want)
	}

	s.Scroll(3) // viewport climbs into history; the selection hangs off-screen
	// A display scroll moves the viewport, not the anchors; 3 of 4 rows now lie above the screen.
	if got, want := s.SelectionText(), "L07\nL08\nL09\nL10"; got != want {
		t.Fatalf("post-scroll copy = %q, want %q (history rows must survive)", got, want)
	}
}

// TestSelectionText_RejoinStopsAtSelectionEnd: the wrap chain does not pull rows the selection never covered.
func TestSelectionText_RejoinStopsAtSelectionEnd(t *testing.T) {
	s := selTextSurface(t, SurfaceDesc{Cols: 8, Rows: 3})
	s.Inject([]byte("abcdefghij")) // "abcdefgh" + wrap + "ij"
	drag(s, 0, 2, 0, 5, SelectionSimple)
	if got, want := s.SelectionText(), "cdef"; got != want {
		t.Fatalf("mid-row slice = %q, want %q", got, want)
	}
}

// Probed edge cases: an unfitted wide glyph leaves its LeadingSpacer carrying FlagWrapLine at the last column.

// TestSelectionText_WideLeadAtLastColumnJoins: the copy joins and folds the spacer; the glyph appears once.
func TestSelectionText_WideLeadAtLastColumnJoins(t *testing.T) {
	s := selTextSurface(t, SurfaceDesc{Cols: 8, Rows: 3})
	s.Inject([]byte("0123456\u4e2dX")) // "0123456" LSPC/Wrap | "中" spacer "X"
	drag(s, 0, 0, 1, 2, SelectionSimple)
	if got, want := s.SelectionText(), "0123456\u4e2dX"; got != want {
		t.Fatalf("wide-lead-at-last-column copy = %q, want %q (joined, spacer folded)", got, want)
	}
	// The no-trailing-text form: the glyph row IS the selection's end row.
	s2 := selTextSurface(t, SurfaceDesc{Cols: 8, Rows: 3})
	s2.Inject([]byte("0123456\u4e2d"))
	drag(s2, 0, 0, 1, 1, SelectionSimple)
	if got, want := s2.SelectionText(), "0123456\u4e2d"; got != want {
		t.Fatalf("wide-lead-at-last-column (glyph at end) copy = %q, want %q", got, want)
	}
}

// TestSelectionText_WidePairMidRowKeepsNewline: a wide pair before the last column carries no wrap flag.
func TestSelectionText_WidePairMidRowKeepsNewline(t *testing.T) {
	s := selTextSurface(t, SurfaceDesc{Cols: 8, Rows: 3})
	s.Inject([]byte("\u4e2d\u4e2d\r\nab")) // 中中 / ab
	drag(s, 0, 0, 1, 1, SelectionSimple)
	if got, want := s.SelectionText(), "\u4e2d\u4e2d\nab"; got != want {
		t.Fatalf("wide-pair copy = %q, want %q (no phantom join)", got, want)
	}
}

// TestSelectionText_JoinsInHistoryAndAfterReflow: wrapped rows still join in the ring and after reflow.
func TestSelectionText_JoinsInHistoryAndAfterReflow(t *testing.T) {
	s := selTextSurface(t, SurfaceDesc{Cols: 8, Rows: 4, Scrollback: 50})
	s.Inject([]byte("abcdefghij\r\nK\r\nL5\r\nL6\r\nL7"))
	// The wrapped pair is now entirely in history: scroll up, then select both rows.
	s.Scroll(2)
	drag(s, 0, 0, 1, 1, SelectionSimple)
	if got, want := s.SelectionText(), "abcdefghij"; got != want {
		t.Fatalf("history copy = %q, want %q (wrap flag must survive the ring)", got, want)
	}
	s.SelectionClear()

	// Reflow to 6 columns re-splits the line; the wrap flags rebuild and the copy rejoins again.
	s.Resize(6, 4, 0, 0)
	s.Scroll(-1000) // snap to the live bottom, then climb to the reflowed pair
	s.Scroll(2)
	rs := s.NewRenderState()
	rs.Update()
	if got := rowSnapshot(rs, 0); got != "abcdef" || rowSnapshot(rs, 1) != "ghij" {
		t.Fatalf("reflowed rows = %q / %q, want abcdef / ghij", rowSnapshot(rs, 0), rowSnapshot(rs, 1))
	}
	drag(s, 0, 0, 1, 3, SelectionSimple)
	if got, want := s.SelectionText(), "abcdefghij"; got != want {
		t.Fatalf("post-reflow copy = %q, want %q (flags rebuilt at the new breakpoints)", got, want)
	}
}

// TestSelectionText_BlockOverBlankTailCollapsesEmpty: a block over an all-blank tail copies "".
func TestSelectionText_BlockOverBlankTailCollapsesEmpty(t *testing.T) {
	s := selTextSurface(t, SurfaceDesc{Cols: 8, Rows: 3})
	s.Inject([]byte("a bcd\r\nxyz\r\n    "))
	drag(s, 0, 5, 2, 7, SelectionBlock)
	if got := s.SelectionText(); got != "" {
		t.Fatalf("block over blank tail = %q, want \"\"", got)
	}
	// Interior blank rows keep their line; only TRAILING blanks collapse.
	s2 := selTextSurface(t, SurfaceDesc{Cols: 8, Rows: 3})
	s2.Inject([]byte("one\r\n\r\ntwo"))
	drag(s2, 0, 0, 2, 2, SelectionSimple)
	if got, want := s2.SelectionText(), "one\n\ntwo"; got != want {
		t.Fatalf("interior blank row = %q, want %q", got, want)
	}
	// A simple selection running past the content stops copying separators.
	s3 := selTextSurface(t, SurfaceDesc{Cols: 8, Rows: 3})
	s3.Inject([]byte("hey"))
	drag(s3, 0, 0, 2, 4, SelectionSimple)
	if got, want := s3.SelectionText(), "hey"; got != want {
		t.Fatalf("trailing-blank drag = %q, want %q", got, want)
	}
}

// rowSnapshot reads one viewport row's text through a fresh snapshot (test-side).
func rowSnapshot(rs *RenderState, line int) string {
	rs.Update()
	out := make([]rune, 0, 8)
	for col := 0; col < rs.Columns(); col++ {
		c := rs.Cell(line, col)
		if c.C == 0 {
			continue
		}
		out = append(out, c.C)
	}
	return strings.TrimRight(string(out), " ")
}

// TestSelectionText_BlockGlyphAtomicWindows: mid-glyph windows snap like the paint rows.
func TestSelectionText_BlockGlyphAtomicWindows(t *testing.T) {
	s := selTextSurface(t, SurfaceDesc{Cols: 8, Rows: 3})
	s.Inject([]byte("ab\r\n中文ef\r\ngh"))
	// Both corner cells are non-glyph; every edge below is the copy window's job.
	drag(s, 0, 1, 2, 2, SelectionBlock)
	if got, want := s.SelectionText(), "b\n中文\nh"; got != want {
		t.Fatalf("glyph-atomic block copy = %q, want %q (row1's [1..2] snaps to [0..3]: a left spacer pulls its lead in, a wide lead reaches its spacer — matching the paint rows)", got, want)
	}
}

// TestSelectionText_OSC66BlockExportsItsText pins the OSC 66 copy rule: a block exports its stored text once and its placeholder cells never appear (spec-silent).
func TestSelectionText_OSC66BlockExportsItsText(t *testing.T) {
	s := selTextSurface(t, SurfaceDesc{Cols: 12, Rows: 3})
	s.Inject([]byte("\x1b]66;s=2:w=2;ab\x1b\\"))
	s.Inject([]byte("xy"))
	// Whole-block window: the block's text once, no placeholder blanks.
	drag(s, 0, 0, 0, 3, SelectionSimple)
	if got, want := s.SelectionText(), "ab"; got != want {
		t.Fatalf("whole-block copy = %q, want %q", got, want)
	}

	// Window over the placeholder half only: the lead is outside, nothing of the block.
	s2 := selTextSurface(t, SurfaceDesc{Cols: 12, Rows: 3})
	s2.Inject([]byte("\x1b]66;s=2:w=2;ab\x1b\\"))
	s2.Inject([]byte("xy"))
	drag(s2, 0, 2, 0, 5, SelectionSimple)
	if got, want := s2.SelectionText(), "xy"; got != want {
		t.Fatalf("placeholder-half copy = %q, want %q", got, want)
	}

	// A two-row block copies one text line; the continuation row adds nothing.
	s3 := selTextSurface(t, SurfaceDesc{Cols: 12, Rows: 3})
	s3.Inject([]byte("\x1b]66;s=2:w=2;ab\x1b\\"))
	drag(s3, 0, 0, 1, 3, SelectionSimple)
	if got, want := s3.SelectionText(), "ab"; got != want {
		t.Fatalf("two-row block copy = %q, want %q", got, want)
	}
}

// TestSelectionText_BGOnlyExtrasByteDoesNotLeakBlocks pins the bg-only extras gate: a truecolor bg's blue byte rides the cell's extras field (grid bgOnlyCell), so a fill landing on a live TextBlock slot must not export that block's text.
func TestSelectionText_BGOnlyExtrasByteDoesNotLeakBlocks(t *testing.T) {
	s := selTextSurface(t, SurfaceDesc{Cols: 8, Rows: 2})
	s.Inject([]byte("\x1b]66;s=1:w=1;LEAKTXT\x1b\\")) // takes the fresh table's slot 1
	s.Inject([]byte("\x1b[48;2;9;9;1m\x1b[2J"))       // blue byte 1 → the bg-only cells READ as extras slot 1
	c := s.term.Grid().Row(0).At(0)
	if !c.IsBGOnly() || c.ExtrasID() != 1 {
		t.Fatalf("fixture drifted: bgOnly=%v extrasID=%d (the collision precondition broke)", c.IsBGOnly(), c.ExtrasID())
	}
	drag(s, 0, 0, 1, 7, SelectionSimple)
	if got := s.SelectionText(); strings.Contains(got, "LEAKTXT") {
		t.Fatalf("bg-only extras byte leaked the block text: %q", got)
	}
}

// TestSelectionText_PartialWindowBlockIsAtomic pins the glyph-atomic precedent: blocks export atomically on their lead, so a window holding the lead gets the whole text and a window missing the lead exports nothing.
func TestSelectionText_PartialWindowBlockIsAtomic(t *testing.T) {
	s := selTextSurface(t, SurfaceDesc{Cols: 12, Rows: 3})
	s.Inject([]byte("\x1b]66;s=2:w=2;ab\x1b\\"))
	drag(s, 0, 0, 0, 1, SelectionSimple) // truncated window, lead still inside
	if got, want := s.SelectionText(), "ab"; got != want {
		t.Fatalf("lead-inside truncated window = %q, want %q (atomic on the lead)", got, want)
	}
	s2 := selTextSurface(t, SurfaceDesc{Cols: 12, Rows: 3})
	s2.Inject([]byte("\x1b]66;s=2:w=2;ab\x1b\\"))
	drag(s2, 1, 0, 1, 3, SelectionSimple) // the continuation row alone
	if got := s2.SelectionText(); got != "" {
		t.Fatalf("continuation-row-only window = %q, want \"\" (lead outside)", got)
	}
}

// TestSelectionUpdate_OutOfRangeLineNoPanic pins the toRange END clamp onto (bottommost, lastColumn).
func TestSelectionUpdate_OutOfRangeLineNoPanic(t *testing.T) {
	s := newTestSurface(t, 16, 4) // 16 cols, 4 visible rows (lines 0..3; bottommost=3)
	rs := s.NewRenderState()
	s.SelectionBegin(0, 0, SelectionSimple, SideLeft) // begin somewhere valid
	// Drag the end one past bottommost. Without the toRange bounds-check, t.grid.Cell(r.End) panics.
	defer func() {
		if r := recover(); r != nil {
			t.Fatalf("SelectionUpdate with out-of-range line panicked (want graceful clip to the visible window): %v", r)
		}
	}()
	s.SelectionUpdate(4, 0, SideRight)
	rs.Update() // mapSelection clips EndLine to the visible window — no crash.
	_ = rs.Selection()
}

// TestSelectionUpdate_SemanticBelowBottomNoPanic: the semantic walk reads the RAW anchor before the clamp.
func TestSelectionUpdate_SemanticBelowBottomNoPanic(t *testing.T) {
	s := newTestSurface(t, 16, 4) // 16 cols, 4 visible rows (lines 0..3; bottommost=3)
	rs := s.NewRenderState()
	s.SelectionBegin(0, 0, SelectionWord, SideLeft)
	// Drag to viewportLine 4 at the LAST column — the exact cell the semantic walk hit pre-clamp.
	defer func() {
		if r := recover(); r != nil {
			t.Fatalf("SEMANTIC drag past bottommost panicked (toRange must clamp the oor END): %v", r)
		}
	}()
	s.SelectionUpdate(4, 15, SideRight)
	rs.Update()
	// The clamped END maps to the same full-width bottom row the SIMPLE variant paints.
	sel := rs.Selection()
	if sel == nil {
		t.Fatal("no selection")
	}
	if sel.EndLine != 3 || sel.EndCol != 15 {
		t.Fatalf("clamped END = (line %d, col %d), want (3, 15)", sel.EndLine, sel.EndCol)
	}
}

// TestSelectionUpdate_LinesBelowBottomClamped: any kind's out-of-range END lands on the full-width bottom row.
func TestSelectionUpdate_LinesBelowBottomClamped(t *testing.T) {
	s := newTestSurface(t, 16, 4)
	rs := s.NewRenderState()
	s.SelectionBegin(0, 0, SelectionLine, SideLeft)
	s.SelectionUpdate(4, 3, SideRight)
	rs.Update()
	// rowSearchRight pins Col to lastColumn: the bottom row paints full-width.
	sel := rs.Selection()
	if sel == nil {
		t.Fatal("no selection")
	}
	if sel.EndLine != 3 || sel.EndCol != 15 {
		t.Fatalf("clamped END = (line %d, col %d), want (3, 15)", sel.EndLine, sel.EndCol)
	}
}

// TestSelectionUpdate_BelowBottomFullWidthBottomRow: the clamp lands on (bottommost, lastColumn).
func TestSelectionUpdate_BelowBottomFullWidthBottomRow(t *testing.T) {
	s := newTestSurface(t, 16, 4) // 16 cols, 4 visible rows (lines 0..3; bottommost=3)
	rs := s.NewRenderState()
	s.Inject([]byte("a")) // row0 = 'a'; rows 1..3 blank
	rs.Update()
	// Drag END one past bottom at mid-row col 3 — a "drag down to the bottom" gesture.
	s.SelectionBegin(0, 0, SelectionSimple, SideLeft)
	s.SelectionUpdate(4, 3, SideRight)
	rs.Update()
	sel := rs.Selection()
	if sel == nil {
		t.Fatal("no selection")
	}
	// EndCol must be the full width (columns-1 = 15), not the pointer col (3).
	if sel.EndCol != 15 {
		t.Errorf("below-bottom EndCol = %d, want 15 (full-width-to-bottom; the bottom row covers [0..columns-1], not the pointer col 3)", sel.EndCol)
	}
	// EndLine clipped to bottommost.
	if sel.EndLine != 3 {
		t.Errorf("below-bottom EndLine = %d, want 3 (clipped to bottommost)", sel.EndLine)
	}
}

// TestMapSelectionClippedEnds pins the Clipped flags: cut edge square, boundary end roundable.
func TestMapSelectionClippedEnds(t *testing.T) {
	cases := []struct {
		name                       string
		startRow, endRow           int
		offset                     int
		wantStartClip, wantEndClip bool
		wantStartLine, wantEndLine uint16
		wantStartCol, wantEndCol   uint16
	}{
		// Start row -3 with offset 2: one row above the top → StartClipped, StartCol folds to 0.
		{"startScrollsOutTop", -3, 1, 2, true, false, 0, 3, 0, 5},
		// Same viewport geometry with the start exactly at the top: no clip.
		{"startAtTopRow", 0, 1, 2, false, false, 2, 3, 7, 5},
		// End one past the bottom → EndClipped, EndCol folds to columns-1.
		{"endScrollsOutBottom", 1, 4, 0, false, true, 1, 3, 7, 9},
		// End exactly on the bottom row: real, no clip.
		{"endAtBottomRow", 1, 3, 0, false, false, 1, 3, 7, 5},
	}
	for _, c := range cases {
		sr := &crosswords.SelectionRange{
			Start: grid.NewPos(grid.Line(c.startRow), grid.Column(7)),
			End:   grid.NewPos(grid.Line(c.endRow), grid.Column(5)),
		}
		var vs ViewportSelection
		if !mapSelection(sr, c.offset, 4, 10, &vs) {
			t.Fatalf("%s: mapSelection returned nil", c.name)
		}
		if vs.StartClipped != c.wantStartClip || vs.EndClipped != c.wantEndClip {
			t.Errorf("%s: Clipped = %v/%v, want %v/%v", c.name, vs.StartClipped, vs.EndClipped, c.wantStartClip, c.wantEndClip)
		}
		if vs.StartLine != c.wantStartLine || vs.EndLine != c.wantEndLine {
			t.Errorf("%s: lines = %d..%d, want %d..%d", c.name, vs.StartLine, vs.EndLine, c.wantStartLine, c.wantEndLine)
		}
		if vs.StartCol != c.wantStartCol || vs.EndCol != c.wantEndCol {
			t.Errorf("%s: cols = %d..%d, want %d..%d", c.name, vs.StartCol, vs.EndCol, c.wantStartCol, c.wantEndCol)
		}
	}
}

// TestSelectionText_CopyVisibleOnly: concealed (SGR 8) cells copy by default and drop when opted in.
func TestSelectionText_CopyVisibleOnly(t *testing.T) {
	s := selTextSurface(t, SurfaceDesc{Cols: 20, Rows: 2})
	s.Inject([]byte("1. \x1b[8m**\x1b[28mfirst\x1b[8m**\x1b[0m\r\n2. second"))
	drag(s, 0, 0, 1, 8, SelectionSimple)
	if got, want := s.SelectionText(), "1. **first**\n2. second"; got != want {
		t.Fatalf("default copy = %q, want %q", got, want)
	}
	s.SetCopyVisibleOnly(true)
	if got, want := s.SelectionText(), "1. first\n2. second"; got != want {
		t.Fatalf("visible-only copy = %q, want %q", got, want)
	}
	// Construction-time option and an all-concealed selection.
	s2 := selTextSurface(t, SurfaceDesc{Cols: 8, Rows: 1, CopyVisibleOnly: true})
	s2.Inject([]byte("\x1b[8mhidden\x1b[0m"))
	drag(s2, 0, 0, 0, 5, SelectionSimple)
	if got := s2.SelectionText(); got != "" {
		t.Fatalf("all-concealed copy = %q, want empty", got)
	}
}
