package term

import (
	"bytes"
	"encoding/base64"
	"image"
	"image/color"
	"image/png"
	"math"
	"strings"
	"testing"

	"github.com/antgroup/hugescm/modules/graphics"
	"github.com/antgroup/hugescm/modules/vt"
	"github.com/antgroup/hugescm/modules/vt/crosswords/grid"
	"github.com/egoist/mygo/ui"
)

// phCell builds a placeholder cell with its mark rungs.
func phCell(idLow uint32, placement uint32, marks ...rune) grid.RenderCell {
	c := grid.RenderCell{
		C:  kittyPlaceholder,
		FG: grid.Color{Kind: grid.ColorSpec, R: byte(idLow >> 16), G: byte(idLow >> 8), B: byte(idLow)},
	}
	if placement != 0 {
		c.UnderlineColor = grid.Color{Kind: grid.ColorSpec, R: byte(placement >> 16), G: byte(placement >> 8), B: byte(placement)}
	}
	if len(marks) > 0 {
		c.Extra = &grid.CellExtra{Zerowidth: marks}
	}
	return c
}

func diacritic(i uint32) rune { return kittyDiacritics[i] }

// TestKittyRunCellDecode checks per-cell decode and mark order.
func TestKittyRunCellDecode(t *testing.T) {
	rc := kittyRunCellFrom(phCell(0x0001F5, 7, diacritic(3), diacritic(9), diacritic(1)))
	if !rc.hasRow || rc.row != 3 || !rc.hasCol || rc.col != 9 || !rc.hasHigh || rc.imageHigh != 1 {
		t.Fatalf("decode = %+v, want row=3 col=9 high=1", rc)
	}
	if rc.imageLow != 0x0001F5 || rc.placement != 7 {
		t.Fatalf("ids = (%x, %d), want (1F5, 7)", rc.imageLow, rc.placement)
	}
	// No marks: everything inherits.
	rc = kittyRunCellFrom(phCell(5, 0))
	if rc.hasRow || rc.hasCol || rc.hasHigh || rc.placement != 0 || rc.width != 1 {
		t.Fatalf("bare decode = %+v, want all-optional", rc)
	}
	// An indexed fg carries the slot as the id (rio color_to_id).
	rc = kittyRunCellFrom(grid.RenderCell{C: kittyPlaceholder, FG: grid.Color{Kind: grid.ColorIndexed, Index: 240}})
	if rc.imageLow != 240 {
		t.Fatalf("indexed fg id = %d, want 240", rc.imageLow)
	}
}

// TestKittyRunMerge checks the continuation and inheritance rules.
func TestKittyRunMerge(t *testing.T) {
	base := kittyRunCellFrom(phCell(9, 4, diacritic(2), diacritic(0))) // row=2, col=0
	if !base.canAppend(kittyRunCellFrom(phCell(9, 4))) {               // both omitted → extend
		t.Fatal("omitted marks should extend the run")
	}
	if !base.canAppend(kittyRunCellFrom(phCell(9, 4, diacritic(2), diacritic(1)))) {
		t.Fatal("col=1 == the run's next column (0 + width) — should extend")
	}
	if base.canAppend(kittyRunCellFrom(phCell(9, 4, diacritic(3), diacritic(1)))) {
		t.Fatal("row=3 ≠ the run's row=2 — should break the run")
	}
	if base.canAppend(kittyRunCellFrom(phCell(8, 4))) {
		t.Fatal("another image id breaks the run")
	}
}

// TestKittyResolvePlacement checks exact and lowest-id matches.
func TestKittyResolvePlacement(t *testing.T) {
	places := []graphics.VirtualPlacement{
		{ImageID: 5, PlacementID: 11, Columns: 8, Rows: 4},
		{ImageID: 5, PlacementID: 3, Columns: 4, Rows: 2},
		{ImageID: 6, PlacementID: 1},
	}
	if got := kittyResolvePlacement(places, 5, 11); got == nil || got.PlacementID != 11 {
		t.Fatalf("exact match failed: %+v", got)
	}
	if got := kittyResolvePlacement(places, 5, 0); got == nil || got.PlacementID != 3 {
		t.Fatalf("zero-id fallback = %+v, want the lowest (3)", got)
	}
	if got := kittyResolvePlacement(places, 7, 0); got != nil {
		t.Fatalf("unknown image resolved: %+v", got)
	}
}

// TestKittyRunDrawFit checks the aspect-fit math.
func TestKittyRunDrawFit(t *testing.T) {
	place := &graphics.VirtualPlacement{ImageID: 5, PlacementID: 7, Columns: 8, Rows: 4}
	gd := &graphics.GraphicData{ID: graphics.NewGraphicID(5), Width: 32, Height: 64,
		ColorType: graphics.ColorTypeRGBA, Pixels: make([]byte, 32*64*4)}
	src := &graphics.PlacedImage{ID: graphics.NewGraphicID(graphics.KittyImageKey(5)), Data: *gd}

	run := kittyRun{imageID: 5, placementID: 7, row: 1, col: 0, width: 8}
	draw, ok := kittyRunDraw(run, place, src, 8, 16, 0, 30, 1, 0)
	if !ok {
		t.Fatal("geometry returned ok=false for a valid run")
	}
	if draw.Dst.X != 16 || draw.Dst.Y != 30+16 || draw.Dst.W != 32 || draw.Dst.H != 16 {
		t.Errorf("dest = (%v,%v,%v,%v), want (16, 46, 32, 16)", draw.Dst.X, draw.Dst.Y, draw.Dst.W, draw.Dst.H)
	}
	// The run covers the fitted placement box horizontally.
	if draw.SrcX != 0 || draw.SrcW != 32 {
		t.Errorf("x range = [%v, %v], want [0, 32] (the run covers the fitted width)", draw.SrcX, draw.SrcW)
	}
	// Row 1 of 4: the slice's source height is one quarter of the image.
	if draw.PxH != 16 {
		t.Errorf("slice source height = %d, want 16 (row 1 of 4)", draw.PxH)
	}

	// A cropped placement fits the crop, not the whole image.
	crop := &graphics.VirtualPlacement{ImageID: 5, PlacementID: 7, Columns: 4, Rows: 1, SourceX: 8, SourceY: 16, SourceW: 16, SourceH: 16}
	r2, ok := kittyRunDraw(kittyRun{imageID: 5, placementID: 7, row: 0, col: 2, width: 2}, crop, src, 8, 16, 0, 30, 2, 2)
	if !ok {
		t.Fatal("cropped geometry ok=false")
	}
	if r2.Dst.X != 2*8 || r2.Dst.Y != 30+2*16 || r2.Dst.W != 8 || r2.Dst.H != 16 {
		t.Errorf("cropped dest = (%v,%v,%v,%v), want (16, 62, 8, 16)", r2.Dst.X, r2.Dst.Y, r2.Dst.W, r2.Dst.H)
	}
	// x range in FULL-image pixels (the strike bitmap is the whole image):
	// uv [0.5,0.75] of 32px = x[16,24]; the slice's source height 16px of
	// 64 = v[0.25,0.5].
	if r2.SrcX != 16 || r2.SrcW != 8 || r2.PxH != 16 {
		t.Errorf("cropped slice = x[%v,%v] h=%v, want x[16,24] h=16", r2.SrcX, r2.SrcX+r2.SrcW, r2.PxH)
	}
}

// TestKittyVirtualDrawsScan checks the full synthetic scan.
func TestKittyVirtualDrawsScan(t *testing.T) {
	places := []graphics.VirtualPlacement{{ImageID: 5, PlacementID: 7, Columns: 8, Rows: 4}}
	src := graphics.PlacedImage{ID: graphics.NewGraphicID(graphics.KittyImageKey(5)),
		Data: graphics.GraphicData{Width: 32, Height: 64, ColorType: graphics.ColorTypeRGBA, Pixels: make([]byte, 32*64*4)}}

	cells := make([][]grid.RenderCell, 4)
	for row := range cells {
		cells[row] = make([]grid.RenderCell, 10)
		for col := range cells[row] {
			if row == 1 && col == 3 {
				continue // a gap mid-run breaks it into two runs on that row
			}
			cells[row][col] = phCell(5, 7, diacritic(uint32(row)), diacritic(uint32(col)))
		}
	}
	draws := KittyVirtualDraws(places, []graphics.PlacedImage{src},
		func(r, c int) grid.RenderCell { return cells[r][c] }, 4, 10,
		ui.Rect{X: 0, Y: 30, W: 80, H: 64}, 8, 16)
	// 4 rows × 1 run, apart from row 1 (the col-3 gap splits it) → 5 draws.
	if len(draws) != 5 {
		t.Fatalf("scan produced %d draws, want 5 (row 1 splits at the gap): %+v", len(draws), draws)
	}
	for _, d := range draws {
		if d.P.ID.Get() != graphics.KittyImageKey(5) {
			t.Errorf("draw id = %v, want the kitty key of image 5", d.P.ID.Get())
		}
	}
	// Row 0's run spans the full width; its slice is the top quarter.
	d0 := draws[0]
	if d0.Dst.X != 16 || d0.Dst.Y != 30 || d0.Dst.W != 32 || d0.Dst.H != 16 {
		t.Errorf("row-0 rect = (%v,%v,%v,%v), want (16,30,32,16)", d0.Dst.X, d0.Dst.Y, d0.Dst.W, d0.Dst.H)
	}
	if d0.SrcX != 0 || d0.SrcW != 32 || d0.PxH != 16 {
		t.Errorf("row-0 slice = x[%v,%v] h=%v, want x[0,32] h=16", d0.SrcX, d0.SrcX+d0.SrcW, d0.PxH)
	}
}

// TestKittyRunDrawOffset checks the X/Y offset consumption.
func TestKittyRunDrawOffset(t *testing.T) {
	gd := &graphics.GraphicData{ID: graphics.NewGraphicID(5), Width: 32, Height: 64,
		ColorType: graphics.ColorTypeRGBA, Pixels: make([]byte, 32*64*4)}
	src := &graphics.PlacedImage{ID: graphics.NewGraphicID(graphics.KittyImageKey(5)), Data: *gd}
	mk := func(x, y uint32) *graphics.VirtualPlacement {
		return &graphics.VirtualPlacement{ImageID: 5, PlacementID: 7, Columns: 8, Rows: 4, CellXOffset: x, CellYOffset: y}
	}

	// The baseline run top edge sits at the box top.
	base0, _ := kittyRunDraw(kittyRun{imageID: 5, placementID: 7, row: 0, col: 0, width: 8}, mk(0, 0), src, 8, 16, 0, 30, 0, 0)
	if base0.Dst.X != 16 || base0.Dst.Y != 30 || base0.Dst.W != 32 || base0.Dst.H != 16 {
		t.Fatalf("baseline row0 = (%v,%v,%v,%v), want (16,30,32,16)", base0.Dst.X, base0.Dst.Y, base0.Dst.W, base0.Dst.H)
	}

	// Both offsets shift the fitted rect and clip its overflow.
	shift0, ok := kittyRunDraw(kittyRun{imageID: 5, placementID: 7, row: 0, col: 0, width: 8}, mk(5, 3), src, 8, 16, 0, 30, 0, 0)
	if !ok {
		t.Fatal("shift row0 ok=false")
	}
	if shift0.Dst.X != 21 || shift0.Dst.Y != 33 || shift0.Dst.W != 32 || shift0.Dst.H != 13 {
		t.Errorf("shift row0 = (%v,%v,%v,%v), want (21,33,32,13)", shift0.Dst.X, shift0.Dst.Y, shift0.Dst.W, shift0.Dst.H)
	}

	// Interior rows stay cell-glued while content slides.
	base1, _ := kittyRunDraw(kittyRun{imageID: 5, placementID: 7, row: 1, col: 0, width: 8}, mk(0, 0), src, 8, 16, 0, 30, 1, 0)
	shift1, ok := kittyRunDraw(kittyRun{imageID: 5, placementID: 7, row: 1, col: 0, width: 8}, mk(0, 3), src, 8, 16, 0, 30, 1, 0)
	if !ok {
		t.Fatal("shift row1 ok=false")
	}
	if shift1.Dst.X != base1.Dst.X || shift1.Dst.Y != base1.Dst.Y || shift1.Dst.H != base1.Dst.H {
		t.Errorf("interior dest moved: (%v,%v,…,%v), want (%v,%v,…,%v)", shift1.Dst.X, shift1.Dst.Y, shift1.Dst.H, base1.Dst.X, base1.Dst.Y, base1.Dst.H)
	}
	if shift1.PxH != 16 {
		t.Errorf("interior slice height = %d, want 16 (the content slid behind the cells)", shift1.PxH)
	}

	// A huge offset clamps to one cell (X=100, cellDipW 8 → 7; Y likewise 15).
	clamped, ok := kittyRunDraw(kittyRun{imageID: 5, placementID: 7, row: 0, col: 0, width: 8}, mk(100, 100), src, 8, 16, 0, 30, 0, 0)
	if !ok {
		t.Fatal("clamped geometry ok=false")
	}
	if clamped.Dst.X != 16+7 || clamped.Dst.Y != 30+15 {
		t.Errorf("clamped dest origin = (%v,%v), want (23,45) (clamp to cellDipW-1/cellDipH-1)", clamped.Dst.X, clamped.Dst.Y)
	}
}

// TestSortOverlays checks stable order by layer and Z.
func TestSortOverlays(t *testing.T) {
	mk := func(marker uint64, layer graphics.ImageLayer, z int32) Draw {
		return Draw{P: graphics.PlacedImage{ID: graphics.NewGraphicID(marker), Layer: layer, ZIndex: z}}
	}
	in := []Draw{
		mk(0, graphics.ImageLayerAboveText, 0),             // anchored kitty direct — floats over the text
		mk(10, graphics.ImageLayerAboveText, 3),            // ahead-of-slice virtual
		mk(20, graphics.ImageLayerBelowText, -5),           // sixel / negative kitty
		mk(30, graphics.ImageLayerBelowText, 0),            // anchored sixel, second
		mk(40, graphics.ImageLayerBelowText, -5),           // second below-text, relative order vs marker 20 must survive
		mk(50, graphics.ImageLayerBelowBackground, -1<<30), // deep-negative kitty — sinks under the cell bg
	}
	SortOverlays(in)
	want := []graphics.GraphicID{50, 20, 40, 30, 0, 10}
	for i := range want {
		if in[i].P.ID != want[i] {
			t.Fatalf("sorted[%d] id = %d, want %d (stable by (layer, z))", i, in[i].P.ID, want[i])
		}
	}
}

// kittyUTx builds the wire form end-to-end tests use: an APC _G command.
func kittyUTx(control string) []byte {
	return []byte("\x1b_G" + control + "\x1b\\")
}

// kittyUPNG b64-encodes a w×h white PNG (the f=100 payload).
func kittyUPNG(w, h int) string {
	return base64.StdEncoding.EncodeToString(pngWhite(w, h))
}

// pngWhite encodes a w×h all-white PNG.
func pngWhite(w, h int) []byte {
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	for y := range h {
		for x := range w {
			img.Set(x, y, color.White)
		}
	}
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		panic(err)
	}
	return buf.Bytes()
}

// TestKittyVirtualPlacementEndToEnd checks the U=1 wire flow.
func TestKittyVirtualPlacementEndToEnd(t *testing.T) {
	e := vt.NewEngine(vt.DefaultSurfaceDelegate{})
	surf, err := e.CreateSurface(&vt.SurfaceDesc{Cols: 16, Rows: 6, Scrollback: 20})
	if err != nil {
		t.Fatalf("CreateSurface: %v", err)
	}
	surf.SetCellSize(8, 16, 128, 96, 1)

	// Transmit-only stores the image until a placement references it.
	surf.Inject(kittyUTx("a=t,i=5,f=100,q=2;" + kittyUPNG(32, 64)))
	// 2. a=p;U=1: register the virtual placement over 8×4 cells + gate the upload.
	surf.Inject(kittyUTx("a=p,i=5,p=7,c=8,r=4,U=1;"))
	// The placeholder cells carry image id 5 and placement id 7.
	for row := range 4 {
		line := "\x1b[38:2:0:0:5m\x1b[58:2:0:0:7m"
		for col := range 8 {
			line += "\U0010EEEE" + string([]rune{diacritic(uint32(row)), diacritic(uint32(col))})
		}
		surf.Inject([]byte(line + "\x1b[0m\r\n"))
	}

	rs := surf.NewRenderState()
	rs.Update()

	places := rs.VirtualPlacements()
	if len(places) != 1 {
		t.Fatalf("VirtualPlacements=%d, want 1: %+v", len(places), places)
	}
	if places[0].ImageID != 5 || places[0].PlacementID != 7 || places[0].Columns != 8 || places[0].Rows != 4 {
		t.Fatalf("placement = %+v, want (5, 7, c8, r4)", places[0])
	}
	images := rs.VirtualImages()
	if len(images) != 1 || images[0].Data.Width != 32 || images[0].Data.Height != 64 || len(images[0].Data.Pixels) == 0 {
		t.Fatalf("VirtualImages = %+v, want the stored 32×64 image 5", images)
	}

	draws := KittyVirtualDraws(places, images, rs.Cell, rs.Lines(), rs.Columns(), ui.Rect{X: 0, Y: 30, W: 128, H: 96}, 8, 16)
	if len(draws) != 4 {
		t.Fatalf("scan = %d draws, want 4 (one per placement row): %+v", len(draws), draws)
	}
	for i, d := range draws {
		if d.Dst.X != 16 || d.Dst.Y != 30+float32(i*16) || d.Dst.W != 32 || d.Dst.H != 16 {
			t.Errorf("draw[%d] = (%v,%v,%v,%v), want (16, %v, 32, 16)", i, d.Dst.X, d.Dst.Y, d.Dst.W, d.Dst.H, 30+float32(i*16))
		}
		// An omitted Z means the above-text tier.
		if d.P.Layer != graphics.ImageLayerAboveText {
			t.Errorf("draw[%d] Layer = %d, want AboveText (z=0)", i, d.P.Layer)
		}
		wantH := 16 // 64px image / 4 rows
		if d.PxH != wantH {
			t.Errorf("draw[%d] slice height = %d, want %d", i, d.PxH, wantH)
		}
	}

	// Scrolling the cells off drops their draws.
	surf.Inject([]byte(strings.Repeat("\n", 10)))
	rs.Update()
	if draws := KittyVirtualDraws(rs.VirtualPlacements(), rs.VirtualImages(), rs.Cell, rs.Lines(), rs.Columns(), ui.Rect{X: 0, Y: 30, W: 128, H: 96}, 8, 16); len(draws) != 0 {
		t.Fatalf("post-scroll draws=%d, want 0 (the placeholder rows left the viewport — their cells ARE the anchor)", len(draws))
	}
}

// fitPlate stamps a placement with blob.png's shape (1720x1508 px) and
// a placement-time baked display override (the stale snapshot the
// per-frame fit re-derives around). revive==nil leaves the stamp off
// (native-pixel display).
func fitPlate(dispW, dispH int) graphics.PlacedImage {
	const pxW, pxH = 1720, 1508
	gd := graphics.GraphicData{Width: pxW, Height: pxH, ColorType: graphics.ColorTypeRGBA, IsOpaque: true}
	gd.Pixels = make([]byte, pxW*pxH*4)
	if dispW > 0 {
		gd.DisplayWidth = &dispW
		gd.DisplayHeight = &dispH
	}
	return graphics.PlacedImage{ID: graphics.NewGraphicID(42), Data: gd}
}

// TestOverlayRectsPerFrameFit re-derives the fit every frame.
func TestOverlayRectsPerFrameFit(t *testing.T) {
	const cellW, cellH = 8, 17.5
	// Placement-time stale snapshot: 758x665 (the machine's scale-2
	// form — 1720x1508 @2 = 860x754 logical, contained into a
	// 1080x665 pane; the aspect rides through the bake). The live
	// viewport is narrower AND shorter: 400x300.
	p := fitPlate(758, 665)
	mkRect := func(w, h float32) ui.Rect { return ui.Rect{X: 0, Y: 0, W: w, H: h} }
	sites := OverlayRects([]graphics.PlacedImage{p}, 0, 17, mkRect(400, 302), cellW, cellH)
	if len(sites) != 1 {
		t.Fatalf("no draw site for the fitted plate")
	}
	got := sites[0]
	// Contain 1.14-wide into 400x297.5 (17 rows × 17.5): the height
	// binds → ~339x297.5.
	if math.Abs(float64(got.Dst.W)-339) > 2 || math.Abs(float64(got.Dst.H)-297.5) > 0.1 {
		t.Errorf("the clamped size = %vx%v, want ~339x297.5 (the live viewport's contain)", got.Dst.W, got.Dst.H)
	}
	ratio := float64(got.Dst.W) / float64(got.Dst.H)
	if math.Abs(ratio-1720.0/1508.0) > 0.01 {
		t.Errorf("the clamp broke the aspect: %v, want ≈ %v", ratio, 1720.0/1508.0)
	}
	// The crop-ratio identity, per rect: a fully-visible draw maps V
	// 0..1 (srcTop 0, srcBottom = pxH), and each partial band maps the
	// same fraction on both sides.
	if got.SrcTop() != 0 || math.Abs(float64(got.SrcBottom())-1508) > 1 {
		t.Errorf("the fully-visible draw sampled V %v..%v, want 0..%d", got.SrcTop(), got.SrcBottom(), 1508)
	}
	half := got
	half.Clip = ui.Rect{X: got.Clip.X, Y: got.Clip.Y, W: got.Clip.W, H: got.Clip.H / 2}
	if half.SrcTop() != 0 || math.Abs(float64(half.SrcBottom())-754) > 1 {
		t.Errorf("the half crop sampled V %v..%v, want 0..754", half.SrcTop(), half.SrcBottom())
	}
	// No upscale in either direction: a stale snapshot smaller than the
	// live viewport rides unchanged (contain only ever shrinks).
	small := fitPlate(200, 100)
	small.Data.DisplayWidth = new(120)
	small.Data.DisplayHeight = new(105)
	up := OverlayRects([]graphics.PlacedImage{small}, 0, 17, mkRect(400, 302), cellW, cellH)
	if len(up) != 1 || up[0].Dst.W != 120 || up[0].Dst.H != 105 {
		t.Errorf("the fit scaled up: %v, want the stamp untouched", up[0].Dst)
	}
	// Explicit sizing never clamps: user intent outranks the pane.
	exp := fitPlate(758, 665)
	exp.Data.Resize = &graphics.ResizeCommand{
		Width:  graphics.ResizeParameter{Kind: graphics.ResizePixels, N: 1720},
		Height: graphics.ResizeParameter{Kind: graphics.ResizePixels, N: 1508},
	}
	ex := OverlayRects([]graphics.PlacedImage{exp}, 0, 17, mkRect(400, 302), cellW, cellH)
	if len(ex) != 1 || ex[0].Dst.W != 758 || ex[0].Dst.H != 665 {
		t.Errorf("the explicit placement was clamped to %v, want the stamp untouched", ex[0].Dst)
	}
}
