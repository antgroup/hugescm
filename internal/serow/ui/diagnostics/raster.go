package diagnostics

// raster.go bakes the diagnostics bubble map's static layer. The stage used
// to fill every cell with Painter.FillPath, so the frame asked mygo's
// atlas for one mask per cell — bounds-sized, and at HiDPI the sum of
// the map's levels runs into the 16.8M-pixel atlas mygo caps at. The map
// is a static picture between (scene, box, appearance, scale) changes,
// so it bakes into one premultiplied RGBA here and the painter blits it
// as a single image op: no path masks at all, and the only per-frame
// path left is the hovered leaf's lift (at most one).
//
// The hovered cell is deliberately NOT in the cache key: a pointer
// sweep across the map would re-rasterize it on every cell boundary.
// Its lifted fill and accent rim paint over the image instead, exactly
// as the old loop did, one path.
//
// Hidden leaves keep their quiet hairlineStrong outline — baked as a
// thin quad run, since a 1px outline's joins are sub-pixel.

import (
	"image"
	"image/color"
	"math"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"golang.org/x/image/vector"

	"github.com/antgroup/hugescm/internal/serow/bubble"
	"github.com/antgroup/hugescm/internal/serow/tokens"
)

// rasterKey names one baked map: the scene pointer (focus and box
// rebuilds mint a new one), the appearance and the device scale.
type rasterKey struct {
	scene *bubble.Scene
	w, h  float32
	dark  bool
	scale float32
}

// raster holds the baked pixels and their GPU bitmap. The image stays
// referenced alongside the bitmap: ui.NewBitmap's source is weak, so
// dropping the pixels would leave nothing to re-upload after the
// renderer releases them.
type raster struct {
	img *image.RGBA
	bmp *ui.Bitmap
}

// rasterFor returns the stage's baked bitmap for this frame, rasterizing
// when the key misses. It runs on the UI thread like the scene cache.
func rasterFor(st *State, scene *bubble.Scene, w, h, scale float32, tk tokens.Theme, hairline float32, th bubble.Theme, dark bool) *ui.Bitmap {
	if scene == nil || w < 1 || h < 1 {
		return nil
	}
	if scale <= 0 {
		scale = 1
	}
	key := rasterKey{scene: scene, w: w, h: h, dark: dark, scale: scale}
	if st.raster != nil && st.rasterKey == key {
		return st.raster.bmp
	}
	// The bake is tens of milliseconds (240ms on a large HiDPI stage).
	img := rasterize(scene, int(w*scale+.5), int(h*scale+.5), scale, tk, hairline, th, dark)
	var bmp *ui.Bitmap
	if img != nil {
		bmp = ui.NewBitmap(img)
	}
	st.raster = &raster{img: img, bmp: bmp}
	st.rasterKey = key
	return bmp
}

// rasterize paints the map's static layer: every cell's fill (the
// parent wall voice for bodies, the tone fill for leaves) and the hidden
// leaves' hairline rim. Hover is omitted on purpose.
func rasterize(scene *bubble.Scene, w, h int, scale float32, tk tokens.Theme, hairline float32, th bubble.Theme, dark bool) *image.RGBA {
	if w <= 0 || h <= 0 || w > 8192 || h > 8192 {
		return nil
	}
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	for idx := range scene.Cells {
		cell := &scene.Cells[idx]
		if len(cell.Raw) < 3 {
			continue
		}
		hidden := bubble.CellHidden(scene, idx)
		tone := cell.Tone
		if hidden {
			tone = bubble.MakeTone(bubble.RoleHidden, 0)
		}
		var fill s.Color
		if len(cell.Children) > 0 {
			fill = cellWall(cellFill(&th, cell, tone, false))
		} else {
			fill = cellFill(&th, cell, tone, false)
		}
		poly := bubble.CellPolygon(cell)
		rasterFill(img, poly, scale, fill)
		if hidden {
			rasterStroke(img, poly, scale, hairline*scale, tk.HairlineStrong)
		}
	}
	return img
}

// rasterFill fills one polygon with c, anti-aliased. The rasterizer only
// covers the polygon's own device bounds — one the whole canvas would
// scan 5M pixels per cell (the first version ran 8s for a 119-cell HiDPI
// map).
func rasterFill(dst *image.RGBA, poly bubble.Polygon, scale float32, c s.Color) {
	if len(poly) < 3 || c.A == 0 {
		return
	}
	r, ok := polyDeviceBounds(dst, poly, scale, 1)
	if !ok {
		return
	}
	z := vector.NewRasterizer(r.Dx(), r.Dy())
	addPoly(z, poly, scale, float32(r.Min.X), float32(r.Min.Y))
	z.Draw(dst, r, image.NewUniform(premul(c)), image.Point{})
}

// rasterStroke traces a closed polygon's outline as quads of width width
// (device pixels). 1px hairlines make the butt joints invisible; the map
// never strokes thicker.
func rasterStroke(dst *image.RGBA, poly bubble.Polygon, scale, width float32, c s.Color) {
	n := len(poly)
	if n < 3 || width <= 0 || c.A == 0 {
		return
	}
	hw := width / 2
	r, ok := polyDeviceBounds(dst, poly, scale, hw+1)
	if !ok {
		return
	}
	ox, oy := float32(r.Min.X), float32(r.Min.Y)
	z := vector.NewRasterizer(r.Dx(), r.Dy())
	for i := range n {
		a, b := poly[i], poly[(i+1)%n]
		x0, y0 := a.X*float64(scale), a.Y*float64(scale)
		x1, y1 := b.X*float64(scale), b.Y*float64(scale)
		dx, dy := x1-x0, y1-y0
		l := math.Hypot(dx, dy)
		if l < 1e-6 {
			continue
		}
		nx, ny := -dy/l*float64(hw), dx/l*float64(hw)
		z.MoveTo(float32(x0+nx)-ox, float32(y0+ny)-oy)
		z.LineTo(float32(x1+nx)-ox, float32(y1+ny)-oy)
		z.LineTo(float32(x1-nx)-ox, float32(y1-ny)-oy)
		z.LineTo(float32(x0-nx)-ox, float32(y0-ny)-oy)
		z.ClosePath()
	}
	z.Draw(dst, r, image.NewUniform(premul(c)), image.Point{})
}

// addPoly adds a closed device-space polygon to z, offset by (ox, oy).
func addPoly(z *vector.Rasterizer, poly bubble.Polygon, scale float32, ox, oy float32) {
	first := true
	for _, pt := range poly {
		x, y := float32(pt.X*float64(scale))-ox, float32(pt.Y*float64(scale))-oy
		if first {
			z.MoveTo(x, y)
			first = false
			continue
		}
		z.LineTo(x, y)
	}
	z.ClosePath()
}

// polyDeviceBounds is the polygon's device-pixel bounds, padded by margin
// and clipped to dst. ok is false when nothing of it shows.
func polyDeviceBounds(dst *image.RGBA, poly bubble.Polygon, scale, margin float32) (image.Rectangle, bool) {
	if len(poly) == 0 {
		return image.Rectangle{}, false
	}
	minX, minY := math.Inf(1), math.Inf(1)
	maxX, maxY := math.Inf(-1), math.Inf(-1)
	for _, pt := range poly {
		x, y := pt.X*float64(scale), pt.Y*float64(scale)
		minX, minY = math.Min(minX, x), math.Min(minY, y)
		maxX, maxY = math.Max(maxX, x), math.Max(maxY, y)
	}
	m := float64(margin)
	r := image.Rect(
		int(math.Floor(minX-m)), int(math.Floor(minY-m)),
		int(math.Ceil(maxX+m)), int(math.Ceil(maxY+m)),
	).Intersect(dst.Bounds())
	return r, r.Dx() > 0 && r.Dy() > 0
}

// premul turns a straight-alpha ui.Color into the premultiplied
// color.RGBA the rasterizer's fast path and mygo's image upload expect.
func premul(c s.Color) color.RGBA {
	a := uint32(c.A)
	return color.RGBA{
		R: uint8(uint32(c.R) * a / 255),
		G: uint8(uint32(c.G) * a / 255),
		B: uint8(uint32(c.B) * a / 255),
		A: c.A,
	}
}
