// Graphics replay for the format 2 state dump: placements, the transmit-only kitty store, and virtual placements re-emit through their own protocols.

package crosswords

import (
	"bytes"
	"cmp"
	"encoding/base64"
	"fmt"
	"image"
	"image/png"
	"math"
	"slices"

	"github.com/antgroup/hugescm/modules/graphics"
)

// appendRowGraphicsVt places the images anchored on line, at their column.
func (t *Crosswords) appendRowGraphicsVt(out []byte, gs *graphicsScreen, line int) []byte {
	for _, placed := range gs.graphics {
		if placed.AnchorRow != line {
			continue
		}
		out = append(out, '\r')
		if placed.AnchorCol > 0 {
			out = append(out, fmt.Sprintf("\x1b[%dC", placed.AnchorCol)...)
		}
		out = t.appendPlacedImageVt(out, placed)
	}
	return out
}

// appendPlacedImageVt re-transmits one placement with its anchor already set.
func (t *Crosswords) appendPlacedImageVt(out []byte, placed graphics.PlacedImage) []byte {
	payload, ok := pngPayload(placed.Data)
	if !ok {
		return out
	}
	id := placed.ID.Get()
	if isAtlasPlacement(placed) {
		out = append(out, fmt.Sprintf("\x1b]1337;File=inline=1;size=%d;doNotMoveCursor=1", len(payload))...)
		out = append(out, iterm2SizeParams(placed.Data)...)
		out = append(out, ':')
		out = append(out, base64.StdEncoding.EncodeToString(payload)...)
		return append(out, "\x1b\\"...)
	}
	out = append(out, fmt.Sprintf("\x1b_Ga=T,f=100,i=%d,z=%d,C=1", uint32(id), placed.ZIndex)...)
	// An implied-size image keeps its fit-to-pane law across restore; baking c/r would pin it to the old cell metrics.
	if !placed.Data.IsImpliedSize() {
		if cols, rows, ok := kittyCellSize(t, placed.Data); ok {
			out = append(out, fmt.Sprintf(",c=%d,r=%d", cols, rows)...)
		}
	}
	out = append(out, ';')
	out = append(out, base64.StdEncoding.EncodeToString(payload)...)
	return append(out, "\x1b\\"...)
}

// appendScreenGraphicsVt re-registers the screen's transmit-only kitty images and virtual placements.
func (t *Crosswords) appendScreenGraphicsVt(out []byte, gs *graphicsScreen) []byte {
	imageIDs := make([]uint32, 0, len(gs.kittyImages))
	for imageID := range gs.kittyImages {
		imageIDs = append(imageIDs, imageID)
	}
	slices.Sort(imageIDs)
	for _, imageID := range imageIDs {
		payload, ok := pngPayload(gs.kittyImages[imageID])
		if !ok {
			continue
		}
		out = append(out, fmt.Sprintf("\x1b_Ga=t,f=100,i=%d;", imageID)...)
		out = append(out, base64.StdEncoding.EncodeToString(payload)...)
		out = append(out, "\x1b\\"...)
	}
	keys := make([]kittyVPKey, 0, len(gs.kittyVirtualPlacements))
	for key := range gs.kittyVirtualPlacements {
		keys = append(keys, key)
	}
	slices.SortFunc(keys, func(a, b kittyVPKey) int {
		if a.imageID != b.imageID {
			return cmp.Compare(a.imageID, b.imageID)
		}
		return cmp.Compare(a.placementID, b.placementID)
	})
	for _, key := range keys {
		p := gs.kittyVirtualPlacements[key]
		out = append(out, fmt.Sprintf("\x1b_Ga=p,U=1,i=%d,p=%d,c=%d,r=%d,x=%d,y=%d,w=%d,h=%d,X=%d,Y=%d,z=%d\x1b\\",
			p.imageID, p.placementID, p.columns, p.rows, p.sourceX, p.sourceY,
			p.sourceWidth, p.sourceHeight, p.cellXOffset, p.cellYOffset, p.zIndex)...)
	}
	return out
}

// iterm2SizeParams mirrors the display sizing the server settled on.
func iterm2SizeParams(gd graphics.GraphicData) []byte {
	if gd.DisplayWidth != nil && gd.DisplayHeight != nil {
		return fmt.Appendf(nil, ";width=%dpx;height=%dpx;preserveAspectRatio=0", *gd.DisplayWidth, *gd.DisplayHeight)
	}
	if gd.Resize == nil {
		return nil
	}
	out := fmt.Appendf(nil, ";width=%s;height=%s", iterm2SizeValue(gd.Resize.Width), iterm2SizeValue(gd.Resize.Height))
	if !gd.Resize.PreserveAspectRatio {
		out = append(out, ";preserveAspectRatio=0"...)
	}
	return out
}

func iterm2SizeValue(p graphics.ResizeParameter) string {
	switch p.Kind {
	case graphics.ResizePixels:
		return fmt.Sprintf("%dpx", p.N)
	case graphics.ResizeCells:
		return fmt.Sprintf("%d", p.N)
	case graphics.ResizeWindowPercent:
		return fmt.Sprintf("%d%%", p.N)
	default:
		return "auto"
	}
}

// kittyCellSize recovers the c=/r= footprint from the computed display size or an explicit cell resize.
func kittyCellSize(t *Crosswords, gd graphics.GraphicData) (int, int, bool) {
	if t.cellWPx > 0 && t.cellHPx > 0 && gd.DisplayWidth != nil && gd.DisplayHeight != nil {
		cols := int(math.Ceil(float64(*gd.DisplayWidth) / t.cellWPx))
		rows := int(math.Ceil(float64(*gd.DisplayHeight) / t.cellHPx))
		if cols >= 1 && rows >= 1 {
			return cols, rows, true
		}
	}
	if gd.Resize != nil && gd.Resize.Width.Kind == graphics.ResizeCells && gd.Resize.Height.Kind == graphics.ResizeCells {
		return int(gd.Resize.Width.N), int(gd.Resize.Height.N), true
	}
	return 0, 0, false
}

// pngPayload encodes the placed pixels for re-transmission.
func pngPayload(gd graphics.GraphicData) ([]byte, bool) {
	if gd.Width <= 0 || gd.Height <= 0 {
		return nil, false
	}
	stride := gd.Width * gd.ColorType.BytesPerPixel()
	if stride <= 0 || len(gd.Pixels) < stride*gd.Height {
		return nil, false
	}
	var img image.Image
	switch gd.ColorType {
	case graphics.ColorTypeRGB:
		pix := make([]byte, gd.Width*gd.Height*4)
		for i, j := 0, 0; i+3 <= len(gd.Pixels) && j+4 <= len(pix); i, j = i+3, j+4 {
			pix[j], pix[j+1], pix[j+2], pix[j+3] = gd.Pixels[i], gd.Pixels[i+1], gd.Pixels[i+2], 255
		}
		img = &image.NRGBA{Pix: pix, Stride: gd.Width * 4, Rect: image.Rect(0, 0, gd.Width, gd.Height)}
	default:
		if len(gd.Pixels) < gd.Width*gd.Height*4 {
			return nil, false
		}
		img = &image.NRGBA{Pix: gd.Pixels, Stride: gd.Width * 4, Rect: image.Rect(0, 0, gd.Width, gd.Height)}
	}
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		return nil, false
	}
	return buf.Bytes(), true
}
