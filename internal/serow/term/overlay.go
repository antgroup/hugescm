package term

// overlay.go paints inline images decoded by the graphics module.

import (
	"image"
	"sort"
	"time"

	"github.com/antgroup/hugescm/modules/graphics"
	"github.com/egoist/mygo/ui"
)

// overlayKey is the strike-cache key.
type overlayKey struct {
	id       graphics.GraphicID
	transmit time.Time
	w, h     int
}

// Draw is one placement's frame-ready crop.
type Draw struct {
	P    graphics.PlacedImage
	Dst  ui.Rect // the whole image's display rect, window DIPs
	Clip ui.Rect // the visible crop of it this frame draws
	H    float32 // display height, DIPs
	PxW  int     // source pixel width
	PxH  int     // source pixel height
	SrcX float32 // source-pixel x of the crop's left edge
	SrcW float32 // source-pixel x width of the crop
}

// SrcTop is the source-pixel v of the crop's top row.
func (o Draw) SrcTop() float32 {
	if o.H <= 0 {
		return 0
	}
	return (o.Clip.Y - o.Dst.Y) / o.H * float32(o.PxH)
}

// SrcBottom is the source-pixel v of the crop's bottom edge.
func (o Draw) SrcBottom() float32 {
	if o.H <= 0 {
		return float32(o.PxH)
	}
	return (o.Clip.Y - o.Dst.Y + o.Clip.H) / o.H * float32(o.PxH)
}

// OverlayRects maps placed images to the frame's draw sites.
func OverlayRects(overlays []graphics.PlacedImage, off, lines int, r ui.Rect, cellDipW, cellDipH float32) []Draw {
	if len(overlays) > 0 {
		logOverlayProbe(overlays, off, lines, r)
	}
	if len(overlays) == 0 || cellDipW <= 0 || cellDipH <= 0 || lines <= 0 {
		return nil
	}
	out := make([]Draw, 0, len(overlays))
	for _, p := range overlays {
		if d, ok := overlayDraw(p, off, lines, r, cellDipW, cellDipH); ok {
			out = append(out, d)
		}
	}
	SortOverlays(out)
	return out
}

// logOverlayProbe records the overlay ledger at debug level.
func logOverlayProbe(overlays []graphics.PlacedImage, off, lines int, r ui.Rect) {
	debugLog("overlay probe: n=%d off=%v lines=%d rect=%v", len(overlays), off, lines, r)
	for i, p := range overlays {
		dw, dh := 0, 0
		if p.Data.DisplayWidth != nil {
			dw = *p.Data.DisplayWidth
		}
		if p.Data.DisplayHeight != nil {
			dh = *p.Data.DisplayHeight
		}
		debugLog("overlay[%d]: anchor=%d,%d px=%dx%d display=%dx%d layer=%v",
			i, p.AnchorRow, p.AnchorCol, p.Data.Width, p.Data.Height, dw, dh, p.Layer)
	}
}

// overlayDraw resolves one placed image's crop inside the viewport.
func overlayDraw(p graphics.PlacedImage, off, lines int, r ui.Rect, cellDipW, cellDipH float32) (Draw, bool) {
	if p.Data.Width <= 0 || p.Data.Height <= 0 || len(p.Data.Pixels) == 0 {
		return Draw{}, false
	}
	w := float32(p.Data.Width)
	h := float32(p.Data.Height)
	if p.Data.DisplayWidth != nil && *p.Data.DisplayWidth > 0 {
		w = float32(*p.Data.DisplayWidth)
	}
	if p.Data.DisplayHeight != nil && *p.Data.DisplayHeight > 0 {
		h = float32(*p.Data.DisplayHeight)
	}
	// fit the image into the live pane: contain, never scale up;
	// explicit sizes from the protocol are kept as authored
	if p.Data.IsImpliedSize() && w > 0 && h > 0 {
		w, h = fitOverlaySize(w, h, r, lines, cellDipH)
	}
	imgTop := r.Y + float32(p.AnchorRow+off)*cellDipH
	dst := ui.Rect{X: r.X + float32(p.AnchorCol)*cellDipW, Y: imgTop, W: w, H: h}
	clipTop, clipBot := r.Y, r.Y+float32(lines)*cellDipH
	top, bot := max(imgTop, clipTop), min(imgTop+h, clipBot)
	if bot <= top {
		return Draw{}, false // no booked row of this image is inside the viewport
	}
	return Draw{P: p, Dst: dst,
		Clip: ui.Rect{X: dst.X, Y: top, W: dst.W, H: bot - top}, H: h,
		PxW: p.Data.Width, PxH: p.Data.Height, SrcX: 0, SrcW: float32(p.Data.Width)}, true
}

// fitOverlaySize contains an implied-size image in the live pane.
func fitOverlaySize(w, h float32, r ui.Rect, lines int, cellDipH float32) (float32, float32) {
	ratio := w / h
	if w > r.W {
		w = r.W
		h = w / ratio
	}
	if vh := float32(lines) * cellDipH; h > vh {
		h = vh
		w = h * ratio
	}
	return w, h
}

// SortOverlays orders draw sites by layer then z-index.
func SortOverlays(draws []Draw) {
	sort.SliceStable(draws, func(i, j int) bool {
		if draws[i].P.Layer != draws[j].P.Layer {
			return draws[i].P.Layer < draws[j].P.Layer
		}
		return draws[i].P.ZIndex < draws[j].P.ZIndex
	})
}

// DrawOverlayTier paints one tier's placements touching a row band.
func DrawOverlayTier(p *ui.Painter, draws []Draw, layer graphics.ImageLayer, row int, r ui.Rect, cellDipH float32) {
	if debugLogWanted() && layer == graphics.ImageLayerAboveText {
		seen := map[*graphics.PlacedImage]bool{}
		for i := range draws {
			seen[&draws[i].P] = true
		}
		debugLog("tier call row=%d draws=%d len(overlays)=%d", row, len(draws), len(seen))
	}
	for _, o := range draws {
		if o.P.Layer != layer {
			continue
		}
		bmp, ok := strikeBitmap(o.P)
		if !ok {
			if o.P.Layer == graphics.ImageLayerAboveText {
				// debug: a tier that skips here is visible in the log
				debugLog("tier skip: id=%d no bitmap (colorType=%v px=%dx%d)", uint64(o.P.ID), o.P.Data.ColorType, o.P.Data.Width, o.P.Data.Height)
			}
			continue
		}
		top, bot := o.Clip.Y, o.Clip.Y+o.Clip.H
		if row >= 0 {
			chTop := r.Y + float32(row)*cellDipH
			top, bot = max(top, chTop), min(bot, chTop+cellDipH)
		}
		if bot <= top {
			if layer == graphics.ImageLayerAboveText {
				debugLog("tier skip: id=%d band out of viewport (clip=%v row=%v)", uint64(o.P.ID), o.Clip, row)
			}
			continue
		}
		// the band's share of the crop, matched on the source side
		srcTop := o.SrcTop() + (top-o.Clip.Y)/max(o.H, 1e-4)*float32(o.PxH)
		srcH := (bot - top) / max(o.H, 1e-4) * float32(o.PxH)
		dst := ui.Rect{X: o.Clip.X, Y: top, W: o.Clip.W, H: bot - top}
		if layer == graphics.ImageLayerAboveText && debugLogWanted() {
			debugLog("tier draw: id=%d dst=%v srcTop=%.0f srcH=%.0f pxH=%d", uint64(o.P.ID), dst, srcTop, srcH, o.PxH)
		}
		p.ImageRegion(bmp, ui.Rect{X: o.SrcX, Y: srcTop, W: o.SrcW, H: srcH}, dst, ui.ImageOptions{})
	}
}

// strikeCache keeps decoded bitmaps under a byte budget.
var (
	strikeCache = map[overlayKey]*strikeEntry{}
	strikeBytes int64
)

const strikeBudget int64 = 128 << 20

type strikeEntry struct {
	bmp    *ui.Bitmap
	w, h   int
	bytes  int64
	pixSrc image.Image
}

// strikeBitmap builds the placement's bitmap once per id and transmit.
func strikeBitmap(p graphics.PlacedImage) (*ui.Bitmap, bool) {
	if p.Data.ColorType != graphics.ColorTypeRGBA && p.Data.ColorType != graphics.ColorTypeRGB {
		return nil, false
	}
	key := overlayKey{id: p.ID, transmit: p.Data.TransmitTime, w: p.Data.Width, h: p.Data.Height}
	if e, ok := strikeCache[key]; ok {
		return e.bmp, true
	}
	// sweep before striking so the new entry has headroom
	newBytes := int64(p.Data.Width) * int64(p.Data.Height) * 4
	for strikeBytes+newBytes > strikeBudget && len(strikeCache) > 0 {
		oldestKey, oldest, have := overlayKey{}, (*strikeEntry)(nil), false
		for k, e := range strikeCache {
			if !have || k.transmit.Before(oldestKey.transmit) {
				oldestKey, oldest, have = k, e, true
			}
		}
		if !have {
			break
		}
		strikeBytes -= oldest.bytes
		delete(strikeCache, oldestKey)
	}
	img := image.NewRGBA(image.Rect(0, 0, p.Data.Width, p.Data.Height))
	switch p.Data.ColorType {
	case graphics.ColorTypeRGBA:
		for i := 0; i < p.Data.Width*p.Data.Height; i++ {
			s := p.Data.Pixels[i*4 : i*4+4]
			a := uint32(s[3])
			d := img.Pix[i*4 : i*4+4]
			d[0], d[1], d[2], d[3] =
				uint8(uint32(s[0])*a/255), uint8(uint32(s[1])*a/255),
				uint8(uint32(s[2])*a/255), uint8(a)
		}
	default:
		for y := 0; y < p.Data.Height; y++ {
			src := p.Data.Pixels[y*p.Data.Width*3 : (y+1)*p.Data.Width*3]
			dst := img.Pix[y*img.Stride : y*img.Stride+p.Data.Width*4]
			for x := 0; x < p.Data.Width; x++ {
				dst[x*4], dst[x*4+1], dst[x*4+2], dst[x*4+3] =
					src[x*3], src[x*3+1], src[x*3+2], 255
			}
		}
	}
	bmp := ui.NewBitmap(img)
	entry := &strikeEntry{bmp: bmp, w: p.Data.Width, h: p.Data.Height, bytes: int64(p.Data.Width) * int64(p.Data.Height) * 4, pixSrc: img}
	strikeCache[key] = entry
	strikeBytes += entry.bytes
	return bmp, true
}
