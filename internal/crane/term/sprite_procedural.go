package term

// sprite_procedural.go caches and paints procedural cell sprites.

import (
	"image"

	"github.com/egoist/mygo/ui"

	"github.com/antgroup/hugescm/internal/sprite"
	"github.com/antgroup/hugescm/modules/vt"
	"github.com/antgroup/hugescm/modules/vt/crosswords/grid"
)

// ProcKey is the sprite bitmap's cache key.
type ProcKey struct {
	Face uint64
	GID  uint16
	W, H int
}

// the procedural sprite cache
var (
	ProcSpriteCache = map[ProcKey]*ui.Bitmap{}
	ProcSpriteBytes int64
)

// ProcSpriteBudget bounds the sprite cache at 1 MB.
const ProcSpriteBudget int64 = 1 << 20

// ProcSpriteBitmap returns the codepoint's sprite, caching per key.
func ProcSpriteBitmap(cp rune, cW, cH, boxLight int) (*ui.Bitmap, bool) {
	famBase, gid, ok := sprite.Family(cp)
	if !ok || cW < 1 || cH < 1 {
		return nil, false
	}
	key := ProcKey{Face: sprite.FaceID(famBase, boxLight), GID: gid, W: cW, H: cH}
	if bmp, ok := ProcSpriteCache[key]; ok {
		return bmp, true
	}
	mask, ok := sprite.Draw(cp, cW, cH, boxLight)
	if !ok {
		return nil, false
	}
	img := image.NewRGBA(image.Rect(0, 0, mask.W, mask.H))
	for i, k := range mask.Data {
		if k > 0 {
			o := i * 4
			// premultiplied white at coverage k: rgb = a = k
			img.Pix[o], img.Pix[o+1], img.Pix[o+2], img.Pix[o+3] = k, k, k, k
		}
	}
	bmp := ui.NewBitmap(img).Pixelated() // 1:1 draw keeps mask edges sharp
	if ProcSpriteBytes+int64(cW)*int64(cH)*4 > ProcSpriteBudget && len(ProcSpriteCache) > 0 {
		ProcSpriteCache = map[ProcKey]*ui.Bitmap{}
		ProcSpriteBytes = 0
	}
	ProcSpriteCache[key] = bmp
	ProcSpriteBytes += int64(cW) * int64(cH) * 4
	return bmp, true
}

// drawProcSprites paints one row's procedural sprites.
func (tv *TermView) drawProcSprites(p *ui.Painter, row []grid.RenderCell, y float32, r ui.Rect, cols int, rs *vt.RenderState) {
	// no font underline metric exists, so the geometric weight is used
	const boxLight = 0
	cw, chh := int(tv.CellW), int(tv.CellH)
	for col, cell := range row {
		if col >= cols {
			break
		}
		if cell.IsSpacer() || cell.C == kittyPlaceholder {
			continue
		}
		if _, _, ok := sprite.Family(cell.C); !ok {
			continue
		}
		bmp, ok := ProcSpriteBitmap(cell.C, cw, chh, boxLight)
		if !ok || bmp == nil {
			continue
		}
		fg := tv.ResolveCellFg(cell, rs)
		// source in device pixels, destination in DIP
		p.ImageRegion(bmp,
			ui.Rect{W: float32(cw), H: float32(chh)},
			ui.Rect{X: r.X + float32(col)*tv.CellDipW, Y: y, W: tv.CellDipW, H: tv.CellDipH},
			ui.ImageOptions{Tint: fg})
	}
}
