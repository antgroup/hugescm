package term

// kitty_virtual.go renders kitty U=1 virtual image placements.

import (
	"github.com/antgroup/hugescm/modules/graphics"
	"github.com/antgroup/hugescm/modules/vt/crosswords/grid"
	"github.com/egoist/mygo/ui"
)

const kittyPlaceholder = rune(0x10EEEE)

// kittyDiacritics is kitty's row/column diacritics table.
var kittyDiacritics = [...]rune{
	0x0305, 0x030D, 0x030E, 0x0310, 0x0312, 0x033D, 0x033E, 0x033F, 0x0346,
	0x034A, 0x034B, 0x034C, 0x0350, 0x0351, 0x0352, 0x0357, 0x035B, 0x0363,
	0x0364, 0x0365, 0x0366, 0x0367, 0x0368, 0x0369, 0x036A, 0x036B, 0x036C,
	0x036D, 0x036E, 0x036F, 0x0483, 0x0484, 0x0485, 0x0486, 0x0487, 0x0592,
	0x0593, 0x0594, 0x0595, 0x0597, 0x0598, 0x0599, 0x059C, 0x059D, 0x059E,
	0x059F, 0x05A0, 0x05A1, 0x05A8, 0x05A9, 0x05AB, 0x05AC, 0x05AF, 0x05C4,
	0x0610, 0x0611, 0x0612, 0x0613, 0x0614, 0x0615, 0x0616, 0x0617, 0x0657,
	0x0658, 0x0659, 0x065A, 0x065B, 0x065D, 0x065E, 0x06D6, 0x06D7, 0x06D8,
	0x06D9, 0x06DA, 0x06DB, 0x06DC, 0x06DF, 0x06E0, 0x06E1, 0x06E2, 0x06E4,
	0x06E7, 0x06E8, 0x06EB, 0x06EC, 0x0730, 0x0732, 0x0733, 0x0735, 0x0736,
	0x073A, 0x073D, 0x073F, 0x0740, 0x0741, 0x0743, 0x0745, 0x0747, 0x0749,
	0x074A, 0x07EB, 0x07EC, 0x07ED, 0x07EE, 0x07EF, 0x07F0, 0x07F1, 0x07F3,
	0x0816, 0x0817, 0x0818, 0x0819, 0x081B, 0x081C, 0x081D, 0x081E, 0x081F,
	0x0820, 0x0821, 0x0822, 0x0823, 0x0825, 0x0826, 0x0827, 0x0829, 0x082A,
	0x082B, 0x082C, 0x082D, 0x0951, 0x0953, 0x0954, 0x0F82, 0x0F83, 0x0F86,
	0x0F87, 0x135D, 0x135E, 0x135F, 0x17DD, 0x193A, 0x1A17, 0x1A75, 0x1A76,
	0x1A77, 0x1A78, 0x1A79, 0x1A7A, 0x1A7B, 0x1A7C, 0x1B6B, 0x1B6D, 0x1B6E,
	0x1B6F, 0x1B70, 0x1B71, 0x1B72, 0x1B73, 0x1CD0, 0x1CD1, 0x1CD2, 0x1CDA, 0x1CDB, 0x1CE0, 0x1DC0, 0x1DC1, 0x1DC3, 0x1DC4, 0x1DC5, 0x1DC6,
	0x1DC7, 0x1DC8, 0x1DC9, 0x1DCB, 0x1DCC, 0x1DD1, 0x1DD2, 0x1DD3, 0x1DD4,
	0x1DD5, 0x1DD6, 0x1DD7, 0x1DD8, 0x1DD9, 0x1DDA, 0x1DDB, 0x1DDC, 0x1DDD,
	0x1DDE, 0x1DDF, 0x1DE0, 0x1DE1, 0x1DE2, 0x1DE3, 0x1DE4, 0x1DE5, 0x1DE6,
	0x1DFE, 0x20D0, 0x20D1, 0x20D4, 0x20D5, 0x20D6, 0x20D7, 0x20DB, 0x20DC,
	0x20E1, 0x20E7, 0x20E9, 0x20F0, 0x2CEF, 0x2CF0, 0x2CF1, 0x2DE0, 0x2DE1,
	0x2DE2, 0x2DE3, 0x2DE4, 0x2DE5, 0x2DE6, 0x2DE7, 0x2DE8, 0x2DE9, 0x2DEA,
	0x2DEB, 0x2DEC, 0x2DED, 0x2DEE, 0x2DEF, 0x2DF0, 0x2DF1, 0x2DF2, 0x2DF3,
	0x2DF4, 0x2DF5, 0x2DF6, 0x2DF7, 0x2DF8, 0x2DF9, 0x2DFA, 0x2DFB, 0x2DFC,
	0x2DFD, 0x2DFE, 0x2DFF, 0xA66F, 0xA67C, 0xA67D, 0xA6F0, 0xA6F1, 0xA8E0,
	0xA8E1, 0xA8E2, 0xA8E3, 0xA8E4, 0xA8E5, 0xA8E6, 0xA8E7, 0xA8E8, 0xA8E9,
	0xA8EA, 0xA8EB, 0xA8EC, 0xA8ED, 0xA8EE, 0xA8EF, 0xA8F0, 0xA8F1, 0xAAB0,
	0xAAB2, 0xAAB3, 0xAAB7, 0xAAB8, 0xAABE, 0xAABF, 0xAAC1, 0xFE20, 0xFE21,
	0xFE22, 0xFE23, 0xFE24, 0xFE25, 0xFE26, 0x10A0F, 0x10A38, 0x1D185, 0x1D186,
	0x1D187, 0x1D188, 0x1D189, 0x1D1AA, 0x1D1AB, 0x1D1AC, 0x1D1AD, 0x1D242,
	0x1D243, 0x1D244,
}

var kittyDiacriticIndex = func() map[rune]uint32 {
	m := make(map[rune]uint32, len(kittyDiacritics))
	for i, d := range kittyDiacritics {
		m[d] = uint32(i)
	}
	return m
}()

func kittyColorID(c grid.Color) uint32 {
	switch c.Kind {
	case grid.ColorSpec:
		return uint32(c.R)<<16 | uint32(c.G)<<8 | uint32(c.B)
	case grid.ColorIndexed:
		return uint32(c.Index)
	default:
		return 0
	}
}

// kittyRunCell is one decoded placeholder cell.
type kittyRunCell struct {
	imageLow  uint32 // fg color → image id low 24 bits
	imageHigh uint32 // 3rd mark → image id high byte; hasHigh gates
	hasHigh   bool
	placement uint32 // underline color → placement id (0 = any)
	row       uint32
	hasRow    bool
	col       uint32
	hasCol    bool
	width     uint32 // 1 from a single cell; the run append grows it
}

// kittyRunCellFrom decodes one placeholder cell.
func kittyRunCellFrom(c grid.RenderCell) kittyRunCell {
	rc := kittyRunCell{imageLow: kittyColorID(c.FG), placement: kittyColorID(c.UnderlineColor), width: 1}
	if c.Extra == nil {
		return rc
	}
	zw := c.Extra.Zerowidth
	d := 0
	visit := func(r rune) bool {
		idx, ok := kittyDiacriticIndex[r]
		if !ok {
			return false // not a table diacritic: stop the walk
		}
		switch d {
		case 0:
			rc.row, rc.hasRow = idx, true
		case 1:
			rc.col, rc.hasCol = idx, true
		default:
			if idx <= 255 {
				rc.imageHigh, rc.hasHigh = idx, true
			}
		}
		d++
		return d < 3
	}
	i := 0
	for i < len(zw) && visit(zw[i]) {
		i++
	}
	return rc
}

func (rc kittyRunCell) canAppend(other kittyRunCell) bool {
	if rc.imageLow != other.imageLow || rc.placement != other.placement {
		return false
	}
	if other.hasRow && (other.row != rc.row || !rc.hasRow) {
		return false
	}
	if other.hasCol {
		if !rc.hasCol || other.col != rc.col+rc.width {
			return false
		}
	}
	if other.hasHigh && (other.imageHigh != rc.imageHigh || !rc.hasHigh) {
		return false
	}
	return true
}

type kittyRun struct {
	imageID     uint32
	placementID uint32
	row, col    uint32 // placement-grid row / leftmost column
	width       uint32 // cells in this run
}

// complete resolves a run's omitted fields.
func (rc kittyRunCell) complete() kittyRun {
	high := uint32(0)
	if rc.hasHigh {
		high = rc.imageHigh
	}
	row, col := uint32(0), uint32(0)
	if rc.hasRow {
		row = rc.row
	}
	if rc.hasCol {
		col = rc.col
	}
	return kittyRun{
		imageID:     high<<24 | (rc.imageLow & 0x00FF_FFFF),
		placementID: rc.placement,
		row:         row,
		col:         col,
		width:       rc.width,
	}
}

// kittyResolvePlacement finds the placement for an image.
func kittyResolvePlacement(places []graphics.VirtualPlacement, imageID, placementID uint32) *graphics.VirtualPlacement {
	var fallback *graphics.VirtualPlacement
	for i := range places {
		p := &places[i]
		if p.ImageID != imageID {
			continue
		}
		if p.PlacementID == placementID {
			if placementID != 0 {
				return p
			}
			if fallback == nil || p.PlacementID < fallback.PlacementID {
				fallback = p
			}
			continue
		}
		if placementID == 0 && (fallback == nil || p.PlacementID < fallback.PlacementID) {
			fallback = p
		}
	}
	return fallback
}

// KittyVirtualDraws collects the overlay draws for placeholder runs.
func KittyVirtualDraws(places []graphics.VirtualPlacement, images []graphics.PlacedImage,
	cellAt func(row, col int) grid.RenderCell, lines, cols int,
	r ui.Rect, cellDipW, cellDipH float32) []Draw {
	if len(places) == 0 || len(images) == 0 || cellDipW <= 0 || cellDipH <= 0 {
		return nil
	}
	srcByID := make(map[uint64]*graphics.PlacedImage, len(images))
	for i := range images {
		srcByID[images[i].ID.Get()] = &images[i]
	}
	out := make([]Draw, 0, 4)
	for row := range lines {
		// Per-run state: cur grows / flush on a non-appendable or broken cell.
		var run kittyRunCell
		startCol := 0
		inRun := false
		flush := func() {
			if !inRun {
				return
			}
			inRun = false
			kv := run.complete()
			src, ok := srcByID[graphics.KittyImageKey(kv.imageID)]
			if !ok || src.Data.Width <= 0 || src.Data.Height <= 0 || len(src.Data.Pixels) == 0 {
				return // un-stored / deleted image (a deletion the cells still reference)
			}
			p := kittyResolvePlacement(places, kv.imageID, kv.placementID)
			if p == nil {
				return
			}
			if draw, ok := kittyRunDraw(kv, p, src, float64(cellDipW), float64(cellDipH), float64(r.X), float64(r.Y), row, startCol); ok {
				out = append(out, draw)
			}
		}
		for col := range cols {
			cell := cellAt(row, col)
			if cell.C != kittyPlaceholder {
				flush()
				continue
			}
			next := kittyRunCellFrom(cell)
			if inRun && run.canAppend(next) {
				run.width++
				continue
			}
			flush()
			run, startCol, inRun = next, col, true
		}
		flush()
	}
	if len(out) == 0 {
		return nil
	}
	return out
}

// kittyRunDraw computes one run's draw rect and source crop.
func kittyRunDraw(run kittyRun, place *graphics.VirtualPlacement, src *graphics.PlacedImage,
	cellDipW, cellDipH, originX, originY float64, screenLine, startCol int) (Draw, bool) {
	imgW, imgH := float64(src.Data.Width), float64(src.Data.Height)
	cropX := minF(float64(place.SourceX), imgW)
	cropY := minF(float64(place.SourceY), imgH)
	cropW := float64(place.SourceW)
	if cropW <= 0 {
		cropW = imgW - cropX
	} else {
		cropW = minF(cropW, imgW-cropX)
	}
	cropH := float64(place.SourceH)
	if cropH <= 0 {
		cropH = imgH - cropY
	} else {
		cropH = minF(cropH, imgH-cropY)
	}
	if cropW <= 0 || cropH <= 0 {
		return Draw{}, false
	}
	// 2. the placement box (optional c=/r=)
	colsPx := maxF(1, ceilF(cropW/cellDipW))
	if place.Columns > 0 {
		colsPx = float64(place.Columns) * cellDipW
	}
	rowsPx := maxF(1, ceilF(cropH/cellDipH))
	if place.Rows > 0 {
		rowsPx = float64(place.Rows) * cellDipH
	}
	// 3. aspect fit and centering
	scale := minF(colsPx/cropW, rowsPx/cropH)
	fitW, fitH := cropW*scale, cropH*scale
	padX, padY := (colsPx-fitW)*0.5, (rowsPx-fitH)*0.5
	// 3b. the sub-cell offset translates the fitted rect
	padX += minF(float64(place.CellXOffset), maxF(cellDipW-1, 0))
	padY += minF(float64(place.CellYOffset), maxF(cellDipH-1, 0))
	// 4. intersect the run rect with the fitted image rect
	runX, runY := float64(run.col)*cellDipW, float64(run.row)*cellDipH
	runW, runH := float64(run.width)*cellDipW, cellDipH
	visX0, visY0 := maxF(runX, padX), maxF(runY, padY)
	visX1, visY1 := minF(runX+runW, padX+fitW), minF(runY+runH, padY+fitH)
	if visX1 <= visX0 || visY1 <= visY0 {
		return Draw{}, false
	}
	// 5. screen dst and the x-range crop; the vertical range is
	// cropped later by Draw against the viewport band
	sx := cropX + (visX0-padX)/fitW*cropW
	sw := (visX1 - visX0) / fitW * cropW
	sh := (visY1 - visY0) / fitH * cropH
	if sw <= 0 || sh <= 0 {
		return Draw{}, false
	}
	dst := ui.Rect{
		X: float32(originX + float64(startCol)*cellDipW + (visX0 - runX)),
		Y: float32(originY + float64(screenLine)*cellDipH + (visY0 - runY)),
		W: float32(visX1 - visX0),
		H: float32(visY1 - visY0),
	}
	p := *src // the placement supplies tier and z
	p.Layer = graphics.ImageLayerFromZ(place.ZIndex)
	p.ZIndex = place.ZIndex
	return Draw{
		P:    p,
		Dst:  dst,
		Clip: dst, // the viewport crop DrawOverlayTier applies on top
		H:    dst.H,
		PxW:  int(sw + 0.5),
		PxH:  int(sh + 0.5),
		SrcX: float32(sx),
		SrcW: float32(sw),
	}, true
}

func minF(a, b float64) float64 {
	if a < b {
		return a
	}
	return b
}

func maxF(a, b float64) float64 {
	if a > b {
		return a
	}
	return b
}

func ceilF(v float64) float64 {
	if v > 0 && v != float64(int64(v)) {
		return float64(int64(v) + 1)
	}
	return float64(int64(v))
}
