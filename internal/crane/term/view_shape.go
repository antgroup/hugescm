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
	"github.com/antgroup/hugescm/modules/vt/crosswords/grid"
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
	FG, BG ui.Color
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
func (tv *TermView) PlaceRun(run *Run) []GlyphSeg {
	font := tv.FontFor(*run)
	offSnap := float32(0)
	if tv.LastScale > 0 {
		offSnap = 0.5 / tv.LastScale // half a device px: no subpixel jitter
	}
	return placeRun(run.Text, ShapeText(run.Text, font), run.Cols, run.C0, run.C1,
		tv.CellDipW, tv.FitDipW, tv.Ascent, tv.CellDipH, offSnap,
		func(text string, f float32) []ui.Glyph {
			small := font
			small.Size *= f
			return ShapeText(text, small)
		})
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
	clampRune := func(r int) int {
		if r < 0 {
			return 0
		}
		if r >= n {
			return n - 1
		}
		return r
	}
	relCol := func(r int) int {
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
	width := func(r int) int {
		if r+1 < n {
			return max(relCol(r+1)-relCol(r), 1)
		}
		return max((c1-c0)-relCol(r), 1) // the run-final cell
	}
	var segs []GlyphSeg
	var cur GlyphSeg
	for i := 0; i < len(shaped); {
		first := clampRune(shaped[i].Cluster)
		col := relCol(first)
		last := first
		j := i
		for {
			g := shaped[j]
			if end := clampRune(g.Cluster) + max(g.Runes, 1); end-1 > last {
				last = min(end-1, n-1)
			}
			if j+1 >= len(shaped) || relCol(clampRune(shaped[j+1].Cluster)) != col {
				break
			}
			j++
		}
		group := shaped[i : j+1]
		x0, x1 := inkBounds(group)
		span := 0
		for k := first; k <= last; k++ {
			span += width(k)
		}
		span = max(span, 1)
		room := float32(span) * cellDipW
		dy := float32(0)
		if shapeSub != nil && fitDipW > 0 && x1 > x0 {
			if f := float32(span) * fitDipW / (x1 - x0); f < 0.95 {
				f = max(f, 0.5)
				if small := shapeSub(string(runes[first:last+1]), f); len(small) > 0 {
					group = small
					dy = -(1 - f) * (ascent - cellDipH/2)
					x0, x1 = inkBounds(group)
				}
			}
		}
		off := (room - (x1 - x0)) / 2
		if offSnap > 0 && math.Abs(float64(off)) < float64(offSnap) {
			off = 0
		}
		if dy != cur.DY {
			if len(cur.Glyphs) > 0 {
				segs = append(segs, cur)
			}
			cur = GlyphSeg{DY: dy}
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
func BuildRuns(tv *TermView, row []grid.RenderCell, rs *vt.RenderState) ([]Run, bool, bool) {
	var runs []Run
	var cur *Run
	decor := false
	proc := false
	for col, cell := range row {
		if cell.Flags&(grid.AllUnderlinesMask()|grid.FlagStrikeout) != 0 {
			decor = true
		}
		if cell.IsSpacer() {
			// A wide char's spacer folds into the run's span.
			if cur != nil && cur.C1 == col {
				cur.C1 = col + 1
			}
			continue
		}
		ch := cell.C
		if ch == kittyPlaceholder {
			// A kitty U=1 marker cell carries no ink; only its bg span counts.
			if cur != nil && cur.C1 == col {
				cur.C1 = col + 1
			}
			continue
		}
		if _, _, ok := sprite.Family(ch); ok {
			// A proc sprite paints in the sprite pass, so its rune is never shaped.
			proc = true
			bg := tv.ResolveColor(cell.BG, false, rs)
			hl := cell.HasHyperlink()
			if cur != nil && cur.C1 == col && cur.BG == bg && cur.HL == hl {
				cur.C1 = col + 1
			} else {
				// The blank carrier keeps nrune and columns aligned for later folds.
				runs = append(runs, Run{C0: col, C1: col + 1,
					FG: tv.ResolveCellFg(cell, rs), BG: bg,
					Text: " ", HL: hl, NRune: 1})
				cur = &runs[len(runs)-1]
			}
			continue
		}
		if cell.Block.Role == grid.BlockLead && cell.Extra != nil &&
			cell.Extra.TextBlock.Scale != 0 {
			// An OSC 66 lead paints in the block pass, never shaped here.
			bg := tv.ResolveColor(cell.BG, false, rs)
			hl := cell.HasHyperlink()
			if cur != nil && cur.C1 == col && cur.BG == bg && cur.HL == hl {
				cur.C1 = col + 1
			} else {
				runs = append(runs, Run{C0: col, C1: col + 1,
					FG: tv.ResolveCellFg(cell, rs), BG: bg,
					Text: " ", HL: hl, NRune: 1})
				cur = &runs[len(runs)-1]
			}
			continue
		}
		if ch == 0 {
			ch = ' '
		}
		fg := tv.ResolveCellFg(cell, rs)
		bg := tv.ResolveColor(cell.BG, false, rs)
		hl := cell.HasHyperlink()
		bold := cell.Flags&grid.FlagBold != 0
		italic := cell.Flags&grid.FlagItalic != 0
		if cur != nil && cur.FG == fg && cur.BG == bg && cur.HL == hl &&
			cur.Bold == bold && cur.Italic == italic && cur.C1 == col {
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
			continue
		}
		runs = append(runs, Run{C0: col, C1: col + 1, FG: fg, BG: bg, Text: string(ch), HL: hl,
			Bold: bold, Italic: italic, NRune: 1})
		cur = &runs[len(runs)-1]
	}
	return runs, decor, proc
}

// textBlockFrac reads the n/d fractional size share of an OSC 66 block.
func textBlockFrac(tb grid.TextBlock) float32 {
	if tb.Numerator == 0 || tb.Denominator <= tb.Numerator {
		return 0
	}
	return float32(tb.Numerator) / float32(tb.Denominator)
}

// textBlockCells is a block's footprint in cells.
func textBlockCells(tv *TermView, tb grid.TextBlock, leadCol int) (w, h int) {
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
