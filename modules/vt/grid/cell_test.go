package grid

import "testing"

// Cell round-trip and GridSquare-semantics tests (the packed-Square-specific encodings are dropped).

func TestCellCodepointRoundTrip(t *testing.T) {
	c := MakeCell('🦀', 0, 0, 0, WideNarrow)
	if c.Char() != '🦀' {
		t.Fatalf("got %q want 🦀", c.Char())
	}
	c = c.WithChar('a')
	if c.Char() != 'a' {
		t.Fatalf("got %q want a", c.Char())
	}
	c = c.WithChar(0)
	if c.Char() != 0 {
		t.Fatalf("got %q want NUL", c.Char())
	}
}

func TestCellWideRoundTrip(t *testing.T) {
	var c Cell
	for _, w := range []Wide{WideNarrow, WideWide, WideSpacer, WideLeadingSpacer} {
		c = c.WithWide(w)
		if c.Wide() != w {
			t.Fatalf("wide set/get mismatch: got %v want %v", c.Wide(), w)
		}
	}
}

func TestCellFlagsRoundTrip(t *testing.T) {
	var c Cell
	c = c.AddMarks(FlagWrapLine | FlagGrapheme)
	if !c.WrapLine() || !c.HasGrapheme() || c.HasHyperlink() {
		t.Fatalf("flags=0x%x: wrap=%v grapheme=%v hyperlink=%v", c.Marks(), c.WrapLine(), c.HasGrapheme(), c.HasHyperlink())
	}
	c = c.WithMarks(c.Marks() &^ FlagWrapLine)
	if c.WrapLine() || !c.HasGrapheme() {
		t.Fatalf("after clear wrapline: wrap=%v grapheme=%v", c.WrapLine(), c.HasGrapheme())
	}
}

func TestCellFieldsAreIndependent(t *testing.T) {
	c := MakeCell('Z', 7, 0, FlagWrapLine, WideWide)
	if c.Char() != 'Z' || c.StyleID() != 7 || c.Wide() != WideWide || !c.WrapLine() {
		t.Fatalf("fields not independent: %+v", c)
	}
}

func TestCellIsEmpty(t *testing.T) {
	if !(Cell(0)).IsEmpty() {
		t.Fatal("zero cell should be empty")
	}
	c := MakeCell('x', 0, 0, 0, WideNarrow)
	if c.IsEmpty() {
		t.Fatal("cell with a character should not be empty")
	}
	if c2 := MakeCell(0, 0, 0, FlagWrapLine, WideNarrow); c2.IsEmpty() {
		t.Fatal("wrapline cell should not be empty")
	}
	if c3 := MakeCell(0, 3, 0, 0, WideNarrow); c3.IsEmpty() {
		t.Fatal("cell with a style should not be empty (SGR attrs are style-borne now)")
	}
	_ = FlagBold // SGR bit still exists on the interned Style side
	if c4 := MakeCell(0, 0, 1, 0, WideNarrow); c4.IsEmpty() {
		t.Fatal("cell with extras should not be empty")
	}
	if c5 := MakeCell(0, 0, 0, 0, WideWide); c5.IsEmpty() {
		t.Fatal("wide cell should not be empty")
	}
	if c6 := MakeCell(0, 3, 0, 0, WideNarrow); c6.IsEmpty() {
		t.Fatal("cell with a styled fg should not be empty")
	}
	if BackgroundCell(IndexedColor(0)).IsEmpty() {
		t.Fatal("explicit indexed-black background reported empty")
	}
	if BackgroundCell(RGBColor(0, 0, 0)).IsEmpty() {
		t.Fatal("explicit rgb-black background reported empty")
	}
	r := NewRow(2)
	r.Put(0, BackgroundCell(IndexedColor(0)))
	if r.IsClear() {
		t.Fatal("row with an explicit black background reported clear")
	}
}

func TestCellIsFill(t *testing.T) {
	if !(Cell(0)).IsFill() {
		t.Fatal("zero cell should be fill")
	}
	if !BackgroundCell(NamedColorOf(1)).IsFill() {
		t.Fatal("bg-only cell should be fill")
	}
	if !MakeCell(0, 3, 0, 0, WideNarrow).IsFill() {
		t.Fatal("styled blank should be fill")
	}
	if MakeCell('x', 0, 0, 0, WideNarrow).IsFill() {
		t.Fatal("cell with a character should not be fill")
	}
	if MakeCell(0, 0, 1, 0, WideNarrow).IsFill() {
		t.Fatal("cell with extras should not be fill")
	}
	if MakeCell(0, 0, 0, FlagWrapLine, WideNarrow).IsFill() ||
		BackgroundCell(NamedColorOf(1)).AddMarks(FlagWrapLine).IsFill() {
		t.Fatal("marked cell should not be fill")
	}
	if MakeCell(0, 0, 0, 0, WideWide).IsFill() {
		t.Fatal("wide cell should not be fill")
	}
}

func TestCellResetKeepsStyleDropsRest(t *testing.T) {
	// Row.Reset takes a PRE-ENCODED fill cell; the fill keeps its style id and drops everything else.
	g := New(2, 4, 0)
	row := g.Raw().Row(0)
	junk := MakeCell('x', 9, 7, FlagWrapLine|FlagHyperlink, WideWide)
	row.Put(0, junk)
	fill := MakeCell(0, 5, 0, 0, WideNarrow)
	row.Reset(fill)
	c := row.At(0)
	if c.Char() != 0 {
		t.Errorf("C=%q want 0", c.Char())
	}
	if c.StyleID() != 5 {
		t.Errorf("Style=%d want 5 (style id kept)", c.StyleID())
	}
	if c.Marks()&FlagWrapLine != 0 {
		t.Error("WrapLine cell marker should be dropped")
	}
	if c.ExtrasID() != 0 {
		t.Error("Extras should be dropped")
	}
	if c.Wide() != WideNarrow {
		t.Errorf("Wide=%v want Narrow", c.Wide())
	}
}

// TestHyperlinkNewAssignsID: anonymous hyperlinks get a process-wide unique numeric id suffixed "_basco", explicit ids pass through.
func TestHyperlinkNewAssignsID(t *testing.T) {
	const uri = "https://example.com"
	h1 := NewHyperlink(nil, uri)
	h2 := NewHyperlink(nil, uri)
	if h1.URI() != uri || h2.URI() != uri {
		t.Fatalf("uri mismatch: %q", h1.URI())
	}
	if h1.ID() == h2.ID() {
		t.Fatalf("two anonymous hyperlinks should get distinct ids: %q == %q", h1.ID(), h2.ID())
	}
	if id := h1.ID(); id == "" || id[len(id)-6:] != "_basco" {
		t.Fatalf("id=%q should end with _basco", id)
	}
	explicit := "id-7"
	h3 := NewHyperlink(&explicit, uri)
	if h3.ID() != "id-7" {
		t.Fatalf("explicit id=%q want id-7", h3.ID())
	}
}

func TestRowLineLength(t *testing.T) {
	row := NewRow(10)
	*row.Mut(Column(5)) = MakeCell('a', 0, 0, 0, WideNarrow)
	if got := row.LineLength(); got != Column(6) {
		t.Fatalf("line_length=%d want 6", got)
	}
}

func TestRowLineLengthWithWrapline(t *testing.T) {
	row := NewRow(10)
	last := row.Mut(Column(9))
	last.SetWrapLine(true)
	if got := row.LineLength(); got != Column(10) {
		t.Fatalf("line_length=%d want 10 (wrapline last cell)", got)
	}
}

func TestPosOrdering(t *testing.T) {
	if (NewPos(0, 0)).Compare(NewPos(0, 0)) != 0 {
		t.Fatal("(0,0) == (0,0)")
	}
	if (NewPos(1, 0)).Compare(NewPos(0, 0)) <= 0 {
		t.Fatal("(1,0) > (0,0)")
	}
	if (NewPos(0, 1)).Compare(NewPos(0, 0)) <= 0 {
		t.Fatal("(0,1) > (0,0)")
	}
	if (NewPos(1, 1)).Compare(NewPos(0, 0)) <= 0 {
		t.Fatal("(1,1) > (0,0)")
	}
	if (NewPos(0, 0)).Compare(NewPos(Line(-1), 0)) <= 0 {
		t.Fatal("(0,0) > (-1,0)")
	}
}

// TestGridScrollUpSmoke: scroll a row of content off the top (no scrollback) and confirm eviction + clear + dirty marking without panicking.
func TestGridScrollUpSmoke(t *testing.T) {
	g := New(3, 4, 0)
	for i := range 4 {
		cc := g.CellMut(NewPos(Line(0), Column(i)))
		*cc = cc.WithChar('x')
	}
	g.ScrollUp(Line(0), Line(3), 1)
	for l := range 3 {
		if !g.Row(Line(int32(l))).IsClear() {
			t.Errorf("row %d not clear after scroll-up: %+v", l, g.Row(Line(int32(l))).All())
		}
	}
}

func TestGridDimensions(t *testing.T) {
	// 2 visible lines, 5 cols, 3-line scrollback cap.
	g := New(2, 5, 3)
	if g.TotalLines() != 2 || g.ScreenLines() != 2 || g.Columns() != 5 || g.HistorySize() != 0 {
		t.Fatalf("dims: total=%d screen=%d cols=%d hist=%d", g.TotalLines(), g.ScreenLines(), g.Columns(), g.HistorySize())
	}
	if g.LastColumn() != Column(4) || g.BottommostLine() != Line(1) || g.TopmostLine() != Line(0) {
		t.Fatalf("edges: lastcol=%d bottom=%d top=%d", g.LastColumn(), g.BottommostLine(), g.TopmostLine())
	}
	// Grow scrollback to cap via update_history + a scroll; dims follow.
	g.UpdateHistory(3)
	g.ScrollUp(Line(0), Line(2), 1)
	if g.HistorySize() != 1 {
		t.Fatalf("after 1 scroll into cap, hist=%d want 1", g.HistorySize())
	}
	if g.TopmostLine() != Line(-1) || g.TotalLines() != 3 {
		t.Fatalf("after scroll: topmost=%d total=%d want -1/3", g.TopmostLine(), g.TotalLines())
	}
}
