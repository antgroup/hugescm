package term

// view_shape.go shapes text into glyph runs and places them on the
// terminal grid.

import (
	"math"
	"sync"
	"unicode/utf8"

	"github.com/antgroup/hugescm/internal/sprite"
	"github.com/antgroup/hugescm/modules/displaywidth"
	"github.com/antgroup/hugescm/modules/vt"
	"github.com/antgroup/hugescm/modules/vt/grid"
	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// ---- view ----

// rowRuns is one snapshot row's paint bundle; the row slice is its
// identity.
type rowRuns struct {
	row  []grid.RenderCell
	runs []Run
	// decor: some cell claims a decoration, enabling the decor pass.
	decor bool
	// sprite: some cell is a proc sprite, enabling the sprite pass.
	sprite bool
}

// Run is one styled span of a row, in cells [c0, c1).
type Run struct {
	C0, C1 int
	FG, BG style.Color
	Text   string
	HL     bool // the span carries an OSC 8 hyperlink
	Bold   bool // the span's cells carry SGR bold
	Italic bool // the span's cells carry SGR italic
	// Cols maps rune index to column offset; Segs is the placed copy.
	Cols  []int16
	Segs  []GlyphSeg
	NRune int
}

type shapeKey struct {
	text     string
	size     float32
	family   string
	features string
	weight   int
	italic   bool
}

// ShapeText shapes one run of text under the cell grid's metrics.
func ShapeText(s string, f ui.Font) []ui.Glyph {
	if s == "" {
		return nil
	}
	k := shapeKey{text: s, size: f.Size, family: f.Family, features: f.Features, weight: f.Weight, italic: f.Italic}
	if g, ok := shapeCache.Load(k); ok {
		return g.([]ui.Glyph)
	}
	g := ui.Shape(s, f)
	if shapeCacheLen.Load() > 16384 {
		shapeCache = sync.Map{} // cheap bound; a frame rebuilds what it shows
		shapeCacheLen.Store(0)
	}
	shapeCache.Store(k, g)
	shapeCacheLen.Add(1)
	return g
}

// asciiOnly reports whether every byte is one ASCII rune.
func asciiOnly(s string) bool {
	for i := 0; i < len(s); i++ {
		if s[i] >= utf8.RuneSelf {
			return false
		}
	}
	return true
}

// asciiPrintable is every printable ASCII character, space included. Its
// widest shaped advance is the fit box a narrow cell is measured at.
const asciiPrintable = " !\"#$%&'()*+,-./0123456789:;<=>?@ABCDEFGHIJKLMNOPQRSTUVWXYZ[\\]^_`abcdefghijklmnopqrstuvwxyz{|}~"

// GlyphSeg is a placed slice of a run's glyphs sharing a vertical shift.
type GlyphSeg struct {
	Glyphs []ui.Glyph
	DY     float32 // DIP, added to the row's baseline
}

// PlaceRun pins a run's shaped glyphs to the grid columns: glyphs that
// share a cell are one group, its ink is centered in the cells it spans,
// and a group too wide for them (an emoji, a fallback face) is re-shaped
// smaller and shifted to the cell's middle, as mygo's terminal plugin
// places text.
func (tv *View) PlaceRun(run *Run) []GlyphSeg {
	font := tv.FontFor(*run)
	offSnap := float32(0)
	if tv.LastScale > 0 {
		offSnap = 0.5 / tv.LastScale // half a device px: no subpixel jitter
	}
	return placeRun(run.Text, tv.shapeMapped(run.Text, font), run.Cols, run.C0, run.C1,
		tv.CellDipW, tv.FitDipW, tv.Ascent, tv.CellDipH, offSnap,
		func(text string, f float32) []ui.Glyph {
			small := font
			small.Size *= f
			return tv.shapeMapped(text, small)
		})
}

// shapeMapped shapes text with the codepoint fallback overrides applied:
// contiguous runes sharing an override family are shaped together, with
// their glyph clusters rebased onto the whole run.
func (tv *View) shapeMapped(text string, font ui.Font) []ui.Glyph {
	if len(tv.FontMap) == 0 {
		return ShapeText(text, font)
	}
	runes := []rune(text)
	if len(runes) == 0 {
		return nil
	}
	out := make([]ui.Glyph, 0, len(runes))
	for i := 0; i < len(runes); {
		fam, _ := fontMapFamily(runes[i], tv.FontMap)
		j := i + 1
		for j < len(runes) {
			f2, _ := fontMapFamily(runes[j], tv.FontMap)
			if f2 != fam {
				break
			}
			j++
		}
		segFont := font
		if fam != "" {
			segFont.Family = fam
		}
		gs := ShapeText(string(runes[i:j]), segFont)
		for k := range gs {
			gs[k].Cluster += i
		}
		out = append(out, gs...)
		i = j
	}
	return out
}

// fontMapFamily answers the first override family covering r.
func fontMapFamily(r rune, rules []FontMapRule) (string, bool) {
	for _, rule := range rules {
		if r >= rule.Lo && r <= rule.Hi {
			return rule.Family, true
		}
	}
	return "", false
}

// sameFontMap reports whether two override lists are identical.
func sameFontMap(a, b []FontMapRule) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

// SnapGlyphs pins a run's shaped glyphs onto the grid's columns without
// the face that PlaceRun shrinks with; the pure placement tests and the
// callers that only need the flat glyph slice use it.
func SnapGlyphs(text string, shaped []ui.Glyph, cols []int16, c0, c1 int, cellDipW float32) []ui.Glyph {
	if len(shaped) == 0 {
		return shaped
	}
	if asciiOnly(text) && asciiOnGrid(shaped, cellDipW) && asciiCellAdvances(shaped, cellDipW) {
		return shaped
	}
	segs := placeRun(text, shaped, cols, c0, c1, cellDipW, 0, 0, 0, 0.5, nil)
	if len(segs) == 0 {
		return shaped
	}
	if len(segs) == 1 {
		return segs[0].Glyphs
	}
	out := make([]ui.Glyph, 0, len(shaped))
	for _, seg := range segs {
		out = append(out, seg.Glyphs...)
	}
	return out
}

// placeRun is the placement core: groups shaped glyphs by their cluster
// column, centers each group's ink in its cells, and — when shapeSub is
// set and the ink is wider than the cells at the font's own advance —
// re-shapes the group smaller and shifts it to the cell's middle.
func placeRun(text string, shaped []ui.Glyph, cols []int16, c0, c1 int, cellDipW, fitDipW, ascent, cellDipH, offSnap float32, shapeSub func(string, float32) []ui.Glyph) []GlyphSeg {
	runes := []rune(text)
	n := len(runes)
	if len(shaped) == 0 || n == 0 {
		return nil
	}
	// A mono run already on the grid (integer advances) needs no work:
	// every glyph is its cell, so centering and fitting are no-ops.
	if cols == nil && asciiOnly(text) && asciiOnGrid(shaped, cellDipW) && asciiCellAdvances(shaped, cellDipW) {
		return []GlyphSeg{{Glyphs: shaped}}
	}
	segs := make([]GlyphSeg, 0, 2)
	cur := GlyphSeg{Glyphs: make([]ui.Glyph, 0, len(shaped))}
	for i := 0; i < len(shaped); {
		first := clampRunRune(shaped[i].Cluster, n)
		col := runRelCol(cols, first)
		last := first
		j := i
		for {
			g := shaped[j]
			if end := clampRunRune(g.Cluster, n) + max(g.Runes, 1); end-1 > last {
				last = min(end-1, n-1)
			}
			if j+1 >= len(shaped) || runRelCol(cols, clampRunRune(shaped[j+1].Cluster, n)) != col {
				break
			}
			j++
		}
		group := shaped[i : j+1]
		x0, x1 := inkBounds(group)
		span := 0
		for k := first; k <= last; k++ {
			span += runCellWidth(cols, n, k, c0, c1)
		}
		span = max(span, 1)
		room := float32(span) * cellDipW
		group, dy := shrinkRunGroup(group, string(runes[first:last+1]), span, fitDipW, ascent, cellDipH, x0, x1, shapeSub)
		x0, x1 = inkBounds(group)
		off := (room - (x1 - x0)) / 2
		if offSnap > 0 && math.Abs(float64(off)) < float64(offSnap) {
			off = 0
		}
		if dy != cur.DY {
			if len(cur.Glyphs) > 0 {
				segs = append(segs, cur)
			}
			cur = GlyphSeg{DY: dy, Glyphs: make([]ui.Glyph, 0, len(shaped)-i)}
		}
		cellX := float32(col) * cellDipW
		for _, gl := range group {
			gl.X = cellX + off + (gl.X - x0)
			cur.Glyphs = append(cur.Glyphs, gl)
		}
		i = j + 1
	}
	if len(cur.Glyphs) > 0 {
		segs = append(segs, cur)
	}
	return segs
}

// clampRunRune keeps a rune index inside the run's text.
func clampRunRune(r, n int) int {
	if r < 0 {
		return 0
	}
	if r >= n {
		return n - 1
	}
	return r
}

// runRelCol maps a rune index onto its column offset in the run.
func runRelCol(cols []int16, r int) int {
	if cols == nil {
		return r
	}
	if r < 0 {
		r = 0
	}
	if r >= len(cols) {
		r = len(cols) - 1
	}
	return int(cols[r])
}

// runCellWidth is the number of cells one rune occupies in the run.
func runCellWidth(cols []int16, n, r, c0, c1 int) int {
	if r+1 < n {
		return max(runRelCol(cols, r+1)-runRelCol(cols, r), 1)
	}
	return max((c1-c0)-runRelCol(cols, r), 1) // the run-final cell
}

// shrinkRunGroup re-shapes a group smaller when its ink is wider than its
// cells at the font's own advance, returning the group and its dy shift.
func shrinkRunGroup(group []ui.Glyph, text string, span int, fitDipW, ascent, cellDipH, x0, x1 float32, shapeSub func(string, float32) []ui.Glyph) ([]ui.Glyph, float32) {
	if shapeSub == nil || fitDipW <= 0 || x1 <= x0 {
		return group, 0
	}
	f := float32(span) * fitDipW / (x1 - x0)
	if f >= 0.95 {
		return group, 0
	}
	f = max(f, 0.5)
	small := shapeSub(text, f)
	if len(small) == 0 {
		return group, 0
	}
	return small, -(1 - f) * (ascent - cellDipH/2)
}

// inkBounds is a glyph group's ink box, relative to the run start.
func inkBounds(group []ui.Glyph) (x0, x1 float32) {
	x0, x1 = group[0].X, group[0].X+group[0].Advance
	for _, g := range group[1:] {
		x0 = min(x0, g.X)
		x1 = max(x1, g.X+g.Advance)
	}
	return x0, x1
}

// asciiOnGrid reports whether every ASCII cluster already starts on its
// cell's left edge.
func asciiOnGrid(shaped []ui.Glyph, cellDipW float32) bool {
	for _, g := range shaped {
		if g.Cluster >= 0 && g.X != float32(g.Cluster)*cellDipW {
			return false
		}
	}
	return true
}

// asciiCellAdvances reports whether every ASCII glyph is exactly its cell
// wide, so the cell's ink is the glyph's advance.
func asciiCellAdvances(shaped []ui.Glyph, cellDipW float32) bool {
	for _, g := range shaped {
		if g.Advance != cellDipW {
			return false
		}
	}
	return true
}

// BuildRuns folds a row into styled spans and flags decorations and
// sprites.
func BuildRuns(tv *View, row []grid.RenderCell, rs *vt.RenderState) ([]Run, bool, bool) {
	b := runBuilder{cur: -1}
	decor := false
	proc := false
	for col, cell := range row {
		if cell.Flags&(grid.AllUnderlinesMask()|grid.FlagStrikeout) != 0 {
			decor = true
		}
		if cell.IsSpacer() {
			// A wide char's spacer folds into the run's span.
			b.extend(col)
			continue
		}
		ch := cell.C
		if ch == kittyPlaceholder {
			// A kitty U=1 marker cell carries no ink; only its bg span counts.
			b.extend(col)
			continue
		}
		if _, _, ok := sprite.Family(ch); ok {
			// A proc sprite paints in the sprite pass, so its rune is never shaped.
			proc = true
			b.carrier(tv, cell, col, rs)
			continue
		}
		if cell.Block.Role == grid.BlockLead && cell.Extra != nil &&
			cell.Extra.TextBlock.Scale != 0 {
			// An OSC 66 lead paints in the block pass, never shaped here.
			b.carrier(tv, cell, col, rs)
			continue
		}
		b.cell(tv, cell, col, rs)
	}
	return b.runs, decor, proc
}

// runBuilder folds a row's cells into styled runs.
type runBuilder struct {
	runs []Run
	cur  int // the open run's index, -1 before the first
}

// extend widens the open run across a spacer or placeholder cell.
func (b *runBuilder) extend(col int) {
	if b.cur >= 0 && b.runs[b.cur].C1 == col {
		b.runs[b.cur].C1 = col + 1
	}
}

// carrier folds a cell that paints outside the text pass (sprite or
// block lead) into a blank run carrying its background and link.
func (b *runBuilder) carrier(tv *View, cell grid.RenderCell, col int, rs *vt.RenderState) {
	bg := tv.ResolveColor(cell.BG, false, rs)
	hl := cell.HasHyperlink()
	if b.cur >= 0 && b.runs[b.cur].C1 == col && b.runs[b.cur].BG == bg && b.runs[b.cur].HL == hl {
		b.runs[b.cur].C1 = col + 1
		return
	}
	// The blank carrier keeps nrune and columns aligned for later folds.
	b.runs = append(b.runs, Run{C0: col, C1: col + 1,
		FG: tv.ResolveCellFg(cell, rs), BG: bg,
		Text: " ", HL: hl, NRune: 1})
	b.cur = len(b.runs) - 1
}

// cell folds a text cell into the open run when its style matches, else
// starts a new run.
func (b *runBuilder) cell(tv *View, cell grid.RenderCell, col int, rs *vt.RenderState) {
	ch := cell.C
	if ch == 0 {
		ch = ' '
	}
	fg := tv.ResolveCellFg(cell, rs)
	bg := tv.ResolveColor(cell.BG, false, rs)
	hl := cell.HasHyperlink()
	bold := cell.Flags&grid.FlagBold != 0
	italic := cell.Flags&grid.FlagItalic != 0
	if b.cur >= 0 && b.runs[b.cur].FG == fg && b.runs[b.cur].BG == bg && b.runs[b.cur].HL == hl &&
		b.runs[b.cur].Bold == bold && b.runs[b.cur].Italic == italic && b.runs[b.cur].C1 == col {
		cur := &b.runs[b.cur]
		// A folded wide cell switches the run to real column offsets.
		if cur.Cols == nil && col-cur.C0 != cur.NRune {
			cur.Cols = make([]int16, cur.NRune)
			for i := range cur.Cols {
				cur.Cols[i] = int16(i)
			}
		}
		if cur.Cols != nil {
			cur.Cols = append(cur.Cols, int16(col-cur.C0))
		}
		cur.Text += string(ch)
		cur.C1 = col + 1
		cur.NRune++
		return
	}
	b.runs = append(b.runs, Run{C0: col, C1: col + 1, FG: fg, BG: bg, Text: string(ch), HL: hl,
		Bold: bold, Italic: italic, NRune: 1})
	b.cur = len(b.runs) - 1
}

// textBlockFrac reads the n/d fractional size share of an OSC 66 block.
func textBlockFrac(tb grid.TextBlock) float32 {
	if tb.Numerator == 0 || tb.Denominator <= tb.Numerator {
		return 0
	}
	return float32(tb.Numerator) / float32(tb.Denominator)
}

// textBlockCells is a block's footprint in cells.
func textBlockCells(tv *View, tb grid.TextBlock, leadCol int) (w, h int) {
	s := max(int(tb.Scale), 1)
	if int(tb.Width) > 0 {
		w = int(tb.Width) * s
	} else {
		w = displaywidth.String(tb.Text) * s
	}
	if w < 1 {
		w = s
	}
	h = s
	// Fail closed past the pane: the block clips at the drawing's field.
	if leadCol+w > int(tv.LastRect.W/tv.CellDipW)+1 {
		w = int(tv.LastRect.W/tv.CellDipW) - leadCol
	}
	return w, h
}
