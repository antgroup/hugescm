package term

// decorations.go paints SGR underline and strikeout decorations.

import (
	"image"
	"image/color"
	"math"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"github.com/antgroup/hugescm/modules/vt"
	"github.com/antgroup/hugescm/modules/vt/grid"
)

// Decoration is one SGR underline or strikeout shape.
type Decoration uint8

const (
	DecorationSolid     Decoration = iota // bottom strip — plain SGR 4 / 4:1
	DecorationDouble                      // two strips + a gap — SGR 4:2
	DecorationUndercurl                   // one full sine period per cell — SGR 4:3
	DecorationDotted                      // round dots — SGR 4:4
	DecorationDashed                      // dash/gap runs — SGR 4:5
	DecorationStrikeout                   // mid strip — SGR 9
)

// CellDecoration picks a cell's underline shape.
func CellDecoration(cell grid.RenderCell) Decoration {
	switch {
	case cell.Flags.Has(grid.FlagDoubleUnderline):
		return DecorationDouble
	case cell.Flags.Has(grid.FlagUndercurl):
		return DecorationUndercurl
	case cell.Flags.Has(grid.FlagDottedUnderline):
		return DecorationDotted
	case cell.Flags.Has(grid.FlagDashedUnderline):
		return DecorationDashed
	}
	return DecorationSolid
}

// SynthDecorationMask builds a curvy shape's alpha mask in device pixels.
func SynthDecorationMask(kind Decoration, pw, ulHpx int) *image.RGBA {
	pw, ulHpx = max(pw, 1), max(ulHpx, 1)
	var w, h, ul int
	switch kind {
	case DecorationUndercurl:
		w, h, ul = pw, 4*ulHpx, ulHpx
	case DecorationDotted, DecorationDashed:
		w, h = pw, ulHpx
	default:
		return nil
	}
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	ink := color.RGBA{R: 255, G: 255, B: 255, A: 255}
	switch kind {
	case DecorationUndercurl:
		undercurlMask(img, w, h, ul, ink)
	case DecorationDotted:
		dottedUnderlineMask(img, w, h, ink)
	case DecorationDashed:
		dashedUnderlineMask(img, w, h, ink)
	}
	return img
}

// undercurlMask draws one sine period per cell with stroke width ul.
func undercurlMask(img *image.RGBA, w, h, ul int, ink color.RGBA) {
	const twoPi = 2 * 3.141592653589793
	amp := float64(h-ul) / 2
	mid := float64(h) / 2
	for x := range w {
		// one full period per cell: phase 0 at x=0, 2π at x=w.
		cy := mid + amp*math.Sin(twoPi*float64(x)/float64(w)) - float64(ul)/2
		y0 := max(0, int(math.Round(cy)))
		y1 := min(h, y0+ul)
		for y := y0; y < y1; y++ {
			img.SetRGBA(x, y, ink)
		}
	}
}

// dottedUnderlineMask draws round dots of diameter h spaced 2h apart.
func dottedUnderlineMask(img *image.RGBA, w, h int, ink color.RGBA) {
	r := float64(h) / 2
	for cx := 0; cx < w; cx += 2 * h { // one dot every 2·h px
		for dx := 0; dx < 2*h && cx+dx < w; dx++ {
			for dy := range h {
				px := float64(dx) - r + 0.5
				py := float64(dy) - r + 0.5
				if px*px+py*py <= r*r {
					img.SetRGBA(cx+dx, dy, ink)
				}
			}
		}
	}
}

// dashedUnderlineMask draws dash 3h on, 2h off.
func dashedUnderlineMask(img *image.RGBA, w, h int, ink color.RGBA) {
	const run, gap = 3, 2
	for x0 := 0; x0 < w; x0 += (run + gap) * h {
		for dx := 0; dx < run*h && x0+dx < w; dx++ {
			for y := range h {
				img.SetRGBA(x0+dx, y, ink)
			}
		}
	}
}

// decoKey is the mask cache key in device pixels.
type decoKey struct {
	kind Decoration
	w, h int
}

// DecorationCache keeps the curvy shapes' bitmaps across frames.
var (
	DecorationCache = map[decoKey]*ui.Bitmap{}
	DecorationBytes int64
)

// decorationBudget bounds the mask cache; past it the map resets.
const decorationBudget int64 = 256 << 10

// DecorationMaskBitmap returns the shape's bitmap, caching per size.
func DecorationMaskBitmap(kind Decoration, pw, ulHpx int) *ui.Bitmap {
	var h int
	switch kind {
	case DecorationUndercurl:
		h = 4 * ulHpx
	case DecorationDotted, DecorationDashed:
		h = ulHpx
	default:
		return nil
	}
	key := decoKey{kind: kind, w: pw, h: h}
	if bmp, ok := DecorationCache[key]; ok {
		return bmp
	}
	img := SynthDecorationMask(kind, pw, ulHpx)
	if img == nil {
		return nil
	}
	bmp := ui.NewBitmap(img).Pixelated() // 1:1 draw keeps mask edges sharp
	if DecorationBytes+int64(pw)*int64(h)*4 > decorationBudget && len(DecorationCache) > 0 {
		DecorationCache = map[decoKey]*ui.Bitmap{}
		DecorationBytes = 0
	}
	DecorationCache[key] = bmp
	DecorationBytes += int64(pw) * int64(h) * 4
	return bmp
}

// wantUnderlineDeco reports a cell's underline kind and whether to draw it.
// A plain SGR 4 hyperlink cell skips the strip; the link accent paints it.
func wantUnderlineDeco(cell grid.RenderCell) (Decoration, bool) {
	if cell.Flags&grid.AllUnderlinesMask() == 0 {
		return 0, false
	}
	kind := CellDecoration(cell)
	if kind == DecorationSolid && cell.HasHyperlink() {
		return kind, false
	}
	return kind, true
}

// CellDecorationPaint decides a cell's underline, strikeout and skip state.
func CellDecorationPaint(cell grid.RenderCell) (underline Decoration, drawU, drawS bool) {
	if cell.C == kittyPlaceholder {
		return 0, false, false
	}
	underline, drawU = wantUnderlineDeco(cell)
	drawS = cell.Flags.Has(grid.FlagStrikeout)
	return underline, drawU, drawS
}

// DecorationColor returns the SGR 58 underline color or the cell's fg.
func (tv *View) DecorationColor(cell grid.RenderCell, rs *vt.RenderState) s.Color {
	if cell.UnderlineColor.Kind() != grid.ColorDefault {
		return tv.ResolveColor(cell.UnderlineColor, true, rs)
	}
	return tv.ResolveCellFg(cell, rs)
}

// UlHFor returns the decoration thickness in device pixels and DIP.
func (tv *View) UlHFor(scale float32) (ulHpx int, ulDip float32) {
	cHpx := int(math.Round(float64(tv.CellDipH * scale)))
	ulHpx = max(2, cHpx/12)
	return ulHpx, float32(ulHpx) / scale
}

// drawDecorations paints one row's SGR decorations.
func (tv *View) drawDecorations(p *ui.Painter, row []grid.RenderCell, y float32, r ui.Rect, cols int, rs *vt.RenderState) {
	scale := p.Scale()
	ulHpx, ulDip := tv.UlHFor(scale)
	pw := int(tv.CellW) // the physical cell width the masks are sized to
	for col, cell := range row {
		if col >= cols {
			break
		}
		kind, drawU, drawS := CellDecorationPaint(cell)
		if !drawU && !drawS {
			continue
		}
		if drawU {
			tv.drawDecoration(p, kind, cell, col, y, r, rs, ulDip, ulHpx, pw)
		}
		if drawS {
			// independent mid strip, coexists with any underline.
			tv.drawDecoration(p, DecorationStrikeout, cell, col, y, r, rs, ulDip, ulHpx, pw)
		}
	}
}

// drawDecoration paints one cell's one decoration.
func (tv *View) drawDecoration(p *ui.Painter, kind Decoration, cell grid.RenderCell, col int, y float32, r ui.Rect, rs *vt.RenderState, ulDip float32, ulHpx, pw int) {
	dc := tv.DecorationColor(cell, rs)
	x := r.X + float32(col)*tv.CellDipW
	switch kind {
	case DecorationSolid:
		p.Fill(ui.Rect{X: x, Y: y + tv.CellDipH - ulDip, W: tv.CellDipW, H: ulDip}, dc, 0)
	case DecorationStrikeout:
		// the strip centers on the cell
		p.Fill(ui.Rect{X: x, Y: y + (tv.CellDipH-ulDip)/2, W: tv.CellDipW, H: ulDip}, dc, 0)
	case DecorationDouble:
		// two strips with a one-strip gap: bottom and top
		p.Fill(ui.Rect{X: x, Y: y + tv.CellDipH - ulDip, W: tv.CellDipW, H: ulDip}, dc, 0)
		p.Fill(ui.Rect{X: x, Y: y + tv.CellDipH - 3*ulDip, W: tv.CellDipW, H: ulDip}, dc, 0)
	case DecorationUndercurl:
		// the mask is 4·ulH tall; the DIP rect carries it 1:1
		if bmp := DecorationMaskBitmap(kind, pw, ulHpx); bmp != nil {
			p.ImageRegion(bmp, ui.Rect{W: float32(pw), H: float32(4 * ulHpx)},
				ui.Rect{X: x, Y: y + tv.CellDipH - 4*ulDip, W: tv.CellDipW, H: 4 * ulDip},
				ui.ImageOptions{Tint: dc})
		}
	case DecorationDotted, DecorationDashed:
		if bmp := DecorationMaskBitmap(kind, pw, ulHpx); bmp != nil {
			p.ImageRegion(bmp, ui.Rect{W: float32(pw), H: float32(ulHpx)},
				ui.Rect{X: x, Y: y + tv.CellDipH - ulDip, W: tv.CellDipW, H: ulDip},
				ui.ImageOptions{Tint: dc})
		}
	}
}
