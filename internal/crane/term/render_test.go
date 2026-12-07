package term

// render_test.go covers the pure render helpers: cursor geometry, bold
// ink, run folding, glyph snapping, the rune→column table and Env.

import (
	"fmt"
	"math"
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"

	"github.com/antgroup/hugescm/modules/vt"
	"github.com/antgroup/hugescm/modules/vt/crosswords/grid"
)

// TestTermCursorRect pins the cursor-rect math — the shape assertion's
// pure side: the beam is a ~1-DIP hairline bar (full line tall), the
// underline a thin band along the bottom, the block the whole cell, and
// ALL of it scale-free — the painter owns the device scale, so a scale
// term here drew Retina beams 4 DIP wide (the "the beam looks like a
// gray block" report).
func TestTermCursorRect(t *testing.T) {
	cw, ch := float32(9), float32(20)
	bw, bh := CursorRect(vt.CursorShapeBeam, cw, ch, 1)
	if bw > 1.5 || bh != ch {
		t.Errorf("beam rect = %v×%v, want a ≤1.5-DIP full-line bar", bw, bh)
	}
	uw, uh := CursorRect(vt.CursorShapeUnderline, cw, ch, 1)
	if uw != cw || uh < 2 || uh > ch*0.2 {
		t.Errorf("underline rect = %v×%v, want a thin (~12%%) full-width band", uw, uh)
	}
	bw2, _ := CursorRect(vt.CursorShapeBeam, cw, ch, 2)
	if bw2 != bw {
		t.Errorf("the beam width moved with the scale (%v → %v): the bar is DIP, the painter scales", bw, bw2)
	}
	ww, wh := CursorRect(vt.CursorShapeBlock, cw, ch, 1)
	if ww != cw || wh != ch {
		t.Errorf("block rect = %v×%v, want the whole cell", ww, wh)
	}
}

// TestTerminalLookMetrics checks font metrics and line height.
func TestTerminalLookMetrics(t *testing.T) {
	tv := &TermView{FontPt: 12, FontFamily: "Menlo", Ligatures: true, LineHeight: 1}
	tv.MeasureOnce(1)
	if tv.FontPx.Family != "Menlo" || tv.FontPx.Features != "liga,calt" {
		t.Fatalf("face = family %q features %q", tv.FontPx.Family, tv.FontPx.Features)
	}
	baseH, baseAscent := tv.CellDipH, tv.Ascent
	if baseH <= 0 {
		t.Fatalf("no metrics: %v", baseH)
	}
	tv.LineHeight = 1.5
	tv.CellDipH = 0
	tv.MeasureOnce(1)
	if tv.CellDipH <= baseH {
		t.Errorf("line height 1.5 did not grow the cell: %v -> %v", baseH, tv.CellDipH)
	}
	if tv.Ascent != baseAscent {
		t.Errorf("the baseline moved: ascent %v -> %v, want anchored", baseAscent, tv.Ascent)
	}
	tv.LineHeight, tv.Ligatures, tv.FontFamily = 1, false, ""
	tv.CellDipH = 0
	tv.MeasureOnce(1)
	if tv.FontPx.Family != "monospace" || tv.FontPx.Features != "" {
		t.Errorf("fallback face = family %q features %q", tv.FontPx.Family, tv.FontPx.Features)
	}
}

// TestTerminalBoldColor checks auto, bright and fixed bold inks.
func TestTerminalBoldColor(t *testing.T) {
	tv := &TermView{Theme: ThemeByName("default")}
	red := grid.Color{Kind: grid.ColorNamed, Named: grid.NamedRed}
	plain := tv.ResolveCellFg(grid.RenderCell{FG: red}, nil)
	bold := tv.ResolveCellFg(grid.RenderCell{FG: red, Flags: grid.FlagBold}, nil)
	if bold != plain {
		t.Errorf("Auto changed the ink: %v -> %v", plain, bold)
	}
	tv.BoldColor = "bright"
	bright := tv.ResolveCellFg(grid.RenderCell{FG: red, Flags: grid.FlagBold}, nil)
	if want := tv.Theme.ANSI[9]; bright != want {
		t.Errorf("bright ink = %v, want ansi[9] %v", bright, want)
	}
	if got := tv.ResolveCellFg(grid.RenderCell{FG: red}, nil); got != plain {
		t.Errorf("bright touched a non-bold cell: %v", got)
	}
	hex, ok := ParseBoldHex("#FC0")
	if !ok {
		t.Fatal("parseBoldHex rejected #FC0")
	}
	tv.BoldColor = "#FC0"
	tv.BoldHex, tv.BoldHexOK = hex, true
	def := tv.ResolveCellFg(grid.RenderCell{Flags: grid.FlagBold}, nil)
	if def != hex {
		t.Errorf("custom bold ink = %v, want %v", def, hex)
	}
	// The shaped face carries the weight/style flags.
	f := tv.FontFor(Run{Bold: true, Italic: true})
	if f.Weight != 700 || !f.Italic {
		t.Errorf("bold/italic face = weight %d italic %v", f.Weight, f.Italic)
	}
}

// TestTerminalBuildRunsBold pins the fold: an SGR-bold cell starts its
// own run (the theme/weight change must not bleed into the neighbor)
// and that run's shaped face carries 700.
func TestTerminalBuildRunsBold(t *testing.T) {
	tv := &TermView{Theme: ThemeByName("default")}
	row := []grid.RenderCell{
		{C: 'B', Flags: grid.FlagBold},
		{C: 'o'},
		{C: 'L', Flags: grid.FlagBold | grid.FlagItalic},
	}
	runs, _, _ := BuildRuns(tv, row, nil)
	if len(runs) != 3 {
		t.Fatalf("runs = %d, want 3: %+v", len(runs), runs)
	}
	if !runs[0].Bold || runs[1].Bold || !runs[2].Bold || !runs[2].Italic {
		t.Errorf("bold/italic flags folded wrong: %+v", runs)
	}
	if f := tv.FontFor(runs[0]); f.Weight != 700 {
		t.Errorf("bold face weight = %d", f.Weight)
	}
	if f := tv.FontFor(runs[2]); f.Weight != 700 || !f.Italic {
		t.Errorf("bold italic face = %d/%v", f.Weight, f.Italic)
	}
}

// shapedOf builds a glyph table the way a shaper leaves it: one glyph
// per rune, X the natural advance sum.
func shapedOf(text string, perRune float32) []ui.Glyph {
	out := make([]ui.Glyph, 0, 8)
	x := float32(0)
	for ri := range text {
		_ = ri
	}
	_ = x
	for ri, r := range text {
		_ = r
		out = append(out, ui.Glyph{Cluster: ri, Runes: 1, X: x, Advance: perRune})
		x += perRune
	}
	return out
}

// TestSnapGlyphsColumnMapping checks the cluster column mapping: each
// group's ink centers in the cells it spans.
func TestSnapGlyphsColumnMapping(t *testing.T) {
	const cw = 8.0
	text := "中文ab"
	shaped := []ui.Glyph{
		{Cluster: 0, Runes: 1, X: 0, Advance: 15.5},
		{Cluster: 1, Runes: 1, X: 15.5, Advance: 15.5},
		{Cluster: 2, Runes: 1, X: 31, Advance: 8},
		{Cluster: 3, Runes: 1, X: 39, Advance: 8},
	}
	cols := []int16{0, 2, 4, 5}
	gs := SnapGlyphs(text, shaped, cols, 0, 6, cw)
	// 中 and 文 each span two cells; their 0.25-DIP centering snaps to the
	// cell edge, as PlaceRun's half-device-pixel threshold does.
	want := []float32{0, 2 * cw, 4 * cw, 5 * cw}
	for i := range gs {
		if gs[i].X != want[i] {
			t.Errorf("glyph %d X = %v, want the cell edge %v", i, gs[i].X, want[i])
		}
	}
	if shaped[0].X != 0 || shaped[1].X != 15.5 {
		t.Errorf("snapGlyphs moved the caller's slice: %v %v", shaped[0].X, shaped[1].X)
	}
}

// TestSnapGlyphsWideTail: a lone wide char centers by the run's own
// cell span (c1-c0), no next rune needed.
func TestSnapGlyphsWideTail(t *testing.T) {
	const cw = 8.0
	shaped := []ui.Glyph{{Cluster: 0, X: 0, Advance: 19}}
	gs := SnapGlyphs("文", shaped, nil, 3, 5, cw)
	want := (2*cw - float32(19)) / 2
	if gs[0].X != want {
		t.Errorf("lone wide X = %v, want %v", gs[0].X, want)
	}
}

// TestSnapGlyphsASCIIFastPath: an ASCII run already on the grid returns
// the shaped slice itself — no copy, no movement.
func TestSnapGlyphsASCIIFastPath(t *testing.T) {
	text := "ls -la 200"
	shaped := shapedOf(text, 8)
	gs := SnapGlyphs(text, shaped, nil, 0, len(text), 8)
	if len(gs) != len(shaped) || &gs[0] != &shaped[0] {
		t.Fatal("the ASCII fast path copied or moved the glyphs")
	}
}

// TestSnapGlyphsASCIIDrift: a shaper whose advance differs from the
// device-rounded cell re-spaces the run onto the grid, so the text ends
// at the cursor's column instead of a cell behind it.
func TestSnapGlyphsASCIIDrift(t *testing.T) {
	text := "abcd"
	shaped := shapedOf(text, 8.4)
	gs := SnapGlyphs(text, shaped, nil, 3, 7, 8.5)
	for i := range gs {
		want := float32(i) * 8.5
		if gs[i].X != want {
			t.Errorf("glyph %d X = %v, want the cell edge %v", i, gs[i].X, want)
		}
	}
	// The caller's shaped slice must survive the snap.
	if d := shaped[3].X - 25.2; d > 0.001 || d < -0.001 {
		t.Errorf("snapASCII moved the caller's slice: %v", shaped[3].X)
	}
}

// TestSnapGlyphsASCIILigature: a ligature's cluster keeps its column and
// is not centered over the runes it swallowed.
func TestSnapGlyphsASCIILigature(t *testing.T) {
	text := "a->b"
	shaped := []ui.Glyph{
		{Cluster: 0, Runes: 1, X: 0, Advance: 8.4},
		{Cluster: 1, Runes: 2, X: 8.4, Advance: 16.8}, // the ligature for "->"
		{Cluster: 3, Runes: 1, X: 25.2, Advance: 8.4},
	}
	gs := SnapGlyphs(text, shaped, nil, 0, 4, 8.5)
	want := []float32{0, 8.5, 3 * 8.5}
	for i := range gs {
		if gs[i].X != want[i] {
			t.Errorf("glyph %d X = %v, want %v", i, gs[i].X, want[i])
		}
	}
}

// TestPlaceRunShrinksOverflow: an emoji wider than its cells re-shapes at
// the fit size, centers in the span, and lifts to the cell's middle.
func TestPlaceRunShrinksOverflow(t *testing.T) {
	text := "😀"
	shaped := []ui.Glyph{{Cluster: 0, Runes: 1, X: 0, Advance: 20}}
	var scales []float32
	segs := placeRun(text, shaped, nil, 0, 2, 8, 8, 10, 16, 0,
		func(_ string, f float32) []ui.Glyph {
			scales = append(scales, f)
			return []ui.Glyph{{Cluster: 0, Runes: 1, X: 0, Advance: 20 * f}}
		})
	// span 2 cells: room = fit = 16, so 20 → 16 is a 0.8 scale.
	if len(scales) != 1 || math.Abs(float64(scales[0]-0.8)) > 1e-6 {
		t.Fatalf("scale calls = %v, want one at 0.8", scales)
	}
	if len(segs) != 1 || len(segs[0].Glyphs) != 1 {
		t.Fatalf("segments = %+v, want one glyph", segs)
	}
	// The fit glyph spans the room, so it centers on the span's edge.
	if got := segs[0].Glyphs[0].X; got != 0 {
		t.Errorf("glyph X = %v, want the cell edge 0", got)
	}
	// Mid-cell lift: -(1-0.8)*(ascent 10 - cellH/2 8) = -0.4.
	if got := segs[0].DY; math.Abs(float64(got-(-0.4))) > 1e-6 {
		t.Errorf("DY = %v, want -0.4", got)
	}
}

// TestPlaceRunCentersClusterInk: a base and its mark share a cell and
// center as one ink box, not as the base's advance alone.
func TestPlaceRunCentersClusterInk(t *testing.T) {
	text := "é" // e + combining acute
	shaped := []ui.Glyph{
		{Cluster: 0, Runes: 1, X: 0, Advance: 10},
		{Cluster: 0, Runes: 1, X: 5, Advance: 2},
	}
	segs := placeRun(text, shaped, nil, 0, 1, 12, 0, 0, 0, 0, nil)
	if len(segs) != 1 || len(segs[0].Glyphs) != 2 {
		t.Fatalf("segments = %+v, want the two-glyph cluster", segs)
	}
	// Ink is [0, 10) in a 12-DIP cell: 1 DIP in on each side.
	if got := segs[0].Glyphs[0].X; got != 1 {
		t.Errorf("base X = %v, want the centered 1", got)
	}
	if got := segs[0].Glyphs[1].X; got != 6 {
		t.Errorf("mark X = %v, want the base's spacing at 6", got)
	}
}

// TestSnapGlyphsClusterTail: the glyphs after the first in a cluster
// (marks, ligature parts) keep their shaped spacing while the cluster
// head pins to the cell.
func TestSnapGlyphsClusterTail(t *testing.T) {
	const cw = 10.0
	shaped := []ui.Glyph{
		{Cluster: 0, X: 3.2, Advance: 10},
		{Cluster: 0, X: 5.4, Advance: 2}, // the mark rides its base
		{Cluster: 1, X: 13.2, Advance: 10},
	}
	gs := SnapGlyphs("éz", shaped, nil, 0, 2, cw)
	if gs[0].X != 0 {
		t.Errorf("base X = %v, want the cell edge 0", gs[0].X)
	}
	if gs[1].X != 5.4-3.2 {
		t.Errorf("mark X = %v, want the base's shaped spacing 2.2", gs[1].X)
	}
	if gs[2].X != cw {
		t.Errorf("z X = %v, want cell 1's edge %v", gs[2].X, cw)
	}
}

// TestSnapGlyphsEmoji: a 2-cell emoji cluster centers over its span.
func TestSnapGlyphsEmoji(t *testing.T) {
	const cw = 8.0
	text := "ab😀"
	shaped := shapedOf(text, 8)
	shaped[2].Advance = 14
	cols := []int16{0, 1, 2}
	gs := SnapGlyphs(text, shaped, cols, 0, 4, cw)
	want := 2*cw + (2*cw-float32(14))/2
	if gs[2].X != want {
		t.Errorf("emoji X = %v, want the 2-cell center %v", gs[2].X, want)
	}
	if gs[0].X != 0 || gs[1].X != cw {
		t.Errorf("the ascii before the emoji moved: %v %v", gs[0].X, gs[1].X)
	}
}

// TestBuildRunsColsTable: the rune→column table stays nil while the
// run's columns are identity and records the jump a folded wide cell
// causes.
func TestBuildRunsColsTable(t *testing.T) {
	ink := grid.Color{Kind: grid.ColorSpec, R: 0xe8, G: 0xea, B: 0xed}
	accent := grid.Color{Kind: grid.ColorSpec, R: 0x2a, G: 0x4a, B: 0x8a}
	tv := &TermView{Theme: ThemeByName("default")}
	row := []grid.RenderCell{
		{C: 'a', FG: ink},
		{C: 'b', FG: ink},
	}
	runs, _, _ := BuildRuns(tv, row, nil)
	if len(runs) != 1 || runs[0].Cols != nil {
		t.Fatalf("plain run keeps no table: %+v", runs)
	}
	// One styled run across the fold: a, the wide eating column 2, b.
	// The fold makes the offsets jump — the table records them.
	row = []grid.RenderCell{
		{C: 'a', FG: ink},
		{C: '中', FG: ink, Wide: grid.WideWide},
		{Wide: grid.WideSpacer},
		{C: 'b', FG: ink},
	}
	runs, _, _ = BuildRuns(tv, row, nil)
	if len(runs) != 1 {
		t.Fatalf("same-style run folded to %d runs, want 1", len(runs))
	}
	r := runs[0]
	if r.NRune != 3 || r.C1-r.C0 != 4 || r.Text != "a中b" {
		t.Errorf("run = %+v, want a中b: 3 runes over 4 cells (the fold)", r)
	}
	want := []int16{0, 1, 3} // the wide eats column 2
	if len(r.Cols) != len(want) {
		t.Fatalf("cols = %v, want %v", r.Cols, want)
	}
	for i := range want {
		if r.Cols[i] != want[i] {
			t.Errorf("cols[%d] = %d, want %d", i, r.Cols[i], want[i])
		}
	}
	// A styled wide keeps its own run: one rune, identity offsets.
	row = []grid.RenderCell{
		{C: '中', FG: ink, BG: accent, Wide: grid.WideWide},
		{BG: accent, Wide: grid.WideSpacer},
		{C: 'x', FG: ink, Wide: grid.WideNarrow},
	}
	runs, _, _ = BuildRuns(tv, row, nil)
	if len(runs) != 2 {
		t.Fatalf("styled runs = %d, want 2", len(runs))
	}
	wide := runs[0]
	if wide.Text != "中" || wide.C1-wide.C0 != 2 {
		t.Fatalf("wide run = %+v, want one rune over two cells", wide)
	}
	if wide.Cols != nil {
		t.Errorf("lone wide keeps no table (identity): %v", wide.Cols)
	}
	if runs[1].C0 != 2 || runs[1].NRune != 1 {
		t.Fatalf("after run = %+v, want one rune at col 2", runs[1])
	}
}

// benchRows builds 200 rows of 80 cells in one of three shapes:
// ascii (the ls -la usual), cjk (every cell CJK — the worst case), and
// mixed (one CJK cluster every 4 cells — the log-file usual).
func benchRows(kind string) (texts [][]string, colss [][]([]int16), spans [][]int) {
	const rows, cols = 200, 80
	texts = make([][]string, rows)
	colss = make([][]([]int16), rows)
	spans = make([][]int, rows)
	for r := range texts {
		var sb strings.Builder
		var colsRow []int16
		off := 0
		for c := 0; c < cols; {
			switch kind {
			case "ascii":
				fmt.Fprintf(&sb, "%c", 'a'+rune(c%26))
				colsRow = append(colsRow, int16(off))
				off++
				c++
			case "cjk":
				sb.WriteString("中")
				colsRow = append(colsRow, int16(off))
				off += 2
				c += 2
			default: // mixed: ascii triplet, CJK, repeat
				if c%4 == 3 {
					sb.WriteString("文")
					colsRow = append(colsRow, int16(off))
					off += 2
					c += 2
				} else {
					sb.WriteString("x")
					colsRow = append(colsRow, int16(off))
					off++
					c++
				}
			}
		}
		texts[r] = []string{sb.String()}
		colss[r] = [][]int16{colsRow}
		spans[r] = []int{off}
	}
	return texts, colss, spans
}

// snapAll prices one dirty grid: shapeText (the cache's steady state,
// the old draw's whole cost) plus the snap walk.
func snapAll(b *testing.B, kind string, f ui.Font) {
	texts, colss, spans := benchRows(kind)
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		for r := range texts {
			shaped := ShapeText(texts[r][0], f)
			SnapGlyphs(texts[r][0], shaped, colss[r][0], 0, spans[r][0], 8.4)
		}
	}
}

func BenchmarkSnapGridASCII(b *testing.B) {
	snapAll(b, "ascii", ui.Font{Family: "monospace", Size: 13})
}

func BenchmarkSnapGridMixed(b *testing.B) {
	snapAll(b, "mixed", ui.Font{Family: "monospace", Size: 13})
}

func BenchmarkSnapGridCJK(b *testing.B) {
	snapAll(b, "cjk", ui.Font{Family: "monospace", Size: 13})
}

// BenchmarkBaselineShapeCache is the before number: the old draw paid
// only a shape-cache hit per row.
func BenchmarkBaselineShapeCache(b *testing.B) {
	texts, _, _ := benchRows("mixed")
	f := ui.Font{Family: "monospace", Size: 13}
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		for r := range texts {
			ShapeText(texts[r][0], f)
		}
	}
}

// TestTermEnvTerminalVars pins the environment the shell reads: crane's
// own TERM_PROGRAM pair, with a parent terminal's entries dropped rather
// than left first in the list where getenv would find them.
func TestTermEnvTerminalVars(t *testing.T) {
	base := []string{
		"PATH=/bin",
		"TERM=screen-256color",
		"COLORTERM=24bit",
		"TERM_PROGRAM=iTerm.app",
		"TERM_PROGRAM_VERSION=3.5",
		"ZETA_DESKTOP=0",
		"HOME=/home/x",
	}
	got := Env(base, "1.2.3", []string{"LANG=C.UTF-8", "TERM_PROGRAM_VERSION=profile"})
	seen := map[string]string{}
	for _, e := range got {
		k, v, ok := strings.Cut(e, "=")
		if !ok {
			t.Fatalf("malformed entry %q", e)
		}
		if _, dup := seen[k]; dup {
			t.Errorf("duplicate %s in %v", k, got)
		}
		seen[k] = v
	}
	for k, want := range map[string]string{
		"PATH":                 "/bin",
		"HOME":                 "/home/x",
		"TERM":                 "xterm-256color",
		"COLORTERM":            "truecolor",
		"TERM_PROGRAM":         "crane",
		"TERM_PROGRAM_VERSION": "profile", // the profile's entry wins
		"ZETA_DESKTOP":         "1",
		"LANG":                 "C.UTF-8",
	} {
		if got := seen[k]; got != want {
			t.Errorf("%s = %q, want %q", k, got, want)
		}
	}
}
