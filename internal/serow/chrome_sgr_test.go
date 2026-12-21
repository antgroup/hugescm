package serow

import (
	"fmt"
	"image"
	"image/color"
	"math"
	"os/exec"
	"testing"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"github.com/antgroup/hugescm/modules/vt/grid"
)

// TestTerminalSGR4PlainUnderlinePaints — SGR 4's solid strip draws at
// the row band's bottom, in the resolved fg, and nothing fg-colored
// sits in the rows just above (the styled blanks carry no glyph ink,
// so any such ink would be a mis-placed strip).
func TestTerminalSGR4PlainUnderlinePaints(t *testing.T) {
	if _, err := exec.LookPath("bash"); err != nil {
		t.Skip("no shell on this machine")
	}
	tr, tv := termOverlayShell(t)
	tv.Surf.Inject([]byte("\x1b[4m    \x1b[24m"))
	row, col, cx := decoCellLoc(t, tr, tv, hasUnderline)
	_, u := tv.UlHFor(tv.LastScale)
	bottom := cx.Y + float32(row+1)*tv.CellDipH
	img := tr.Image()
	fg := tv.Theme.FG
	band := image.Rect(int(cx.X+float32(col)*tv.CellDipW), int(bottom-u),
		int(cx.X+float32(col+4)*tv.CellDipW), int(bottom))
	if ink := decoInkNear(img, band, fg); ink < 8 {
		t.Errorf("the solid underline band holds %d fg px, want the 4-cell strip", ink)
	}
	ctl := image.Rect(band.Min.X, band.Min.Y-int(2*u), band.Max.X, band.Min.Y)
	if n := decoInkNear(img, ctl, fg); n != 0 {
		t.Errorf("the control band above the strip holds %d fg px, want none", n)
	}
	dumpDeco(t, "sgr4", img)
}

// TestTerminalSGRDoubleUnderlinePaints — 4:2's two strips land where
// doubleUnderlineMask puts them (bottom [cH−u, cH], top [cH−3u, cH−2u])
// with the one-strip gap between them clean: ink in BOTH strips kills a
// dropped second Fill, the top strip's own band kills a mis-placed Y
// (e.g. [cH−2u, cH−u], which would empty this band and double-paint the
// bottom), and the empty gap band keeps the two from reading as one
// thick solid. Same blank-cells probe as the plain-4 test.
func TestTerminalSGRDoubleUnderlinePaints(t *testing.T) {
	if _, err := exec.LookPath("bash"); err != nil {
		t.Skip("no shell on this machine")
	}
	tr, tv := termOverlayShell(t)
	tv.Surf.Inject([]byte("\x1b[4:2m    \x1b[m"))
	row, col, cx := decoCellLoc(t, tr, tv, hasDouble)
	_, u := tv.UlHFor(tv.LastScale)
	bottom := cx.Y + float32(row+1)*tv.CellDipH
	img := tr.Image()
	fg := tv.Theme.FG
	x0 := int(cx.X + float32(col)*tv.CellDipW)
	x1 := int(cx.X + float32(col+4)*tv.CellDipW)
	bot := image.Rect(x0, int(bottom-u), x1, int(bottom))
	if ink := decoInkNear(img, bot, fg); ink < 8 {
		t.Errorf("the double underline's bottom strip holds %d fg px, want the 4-cell strip", ink)
	}
	top := image.Rect(x0, int(bottom-3*u), x1, int(bottom-2*u))
	if ink := decoInkNear(img, top, fg); ink < 8 {
		t.Errorf("the double underline's top strip [cH−3u, cH−2u) holds %d fg px, want the 4-cell strip", ink)
	}
	gap := image.Rect(x0, int(bottom-2*u), x1, int(bottom-u))
	if n := decoInkNear(img, gap, fg); n != 0 {
		t.Errorf("the gap band [cH−2u, cH−u) holds %d fg px, want none — the two strips merged", n)
	}
	above := image.Rect(x0, max(int(bottom-5*u), int(bottom-tv.CellDipH)), x1, int(bottom-3*u))
	if n := decoInkNear(img, above, fg); n != 0 {
		t.Errorf("the control band above the top strip holds %d fg px, want none", n)
	}
	dumpDeco(t, "sgr4_2", img)
}

// TestTerminalSGRDottedUnderlinePaints — 4:4's round dots land in the
// bottom band [cH−u, cH] (the same strip the solid Fill owns) but read
// as dots, not a strip: interior columns of the band go clean between
// the inked ones (the mask's 2·ul gaps, tiled per cell), and the band
// just above stays empty. A dst-Y slip (e.g. the undercurl's [cH−4u,
// cH], or mid-row) empties the bottom band or inks the control band;
// a lost mask would fill the gaps. The blank cells carry no glyph ink,
// so every fg pixel in either band is decoration.
func TestTerminalSGRDottedUnderlinePaints(t *testing.T) {
	if _, err := exec.LookPath("bash"); err != nil {
		t.Skip("no shell on this machine")
	}
	tr, tv := termOverlayShell(t)
	tv.Surf.Inject([]byte("\x1b[4:4m      \x1b[m"))
	row, col, cx := decoCellLoc(t, tr, tv, hasDotted)
	_, u := tv.UlHFor(tv.LastScale)
	bottom := cx.Y + float32(row+1)*tv.CellDipH
	img := tr.Image()
	fg := tv.Theme.FG
	x0 := int(cx.X + float32(col)*tv.CellDipW)
	x1 := int(cx.X + float32(col+6)*tv.CellDipW)
	band := image.Rect(x0, int(bottom-u), x1, int(bottom))
	if ink := decoInkNear(img, band, fg); ink < 8 {
		t.Errorf("the dotted band holds %d fg px, want the dot run", ink)
	}
	clean := 0
	for x := x0 + 1; x < x1-1; x++ {
		if decoInkRows(img, x, band.Min.Y, band.Max.Y, fg) == 0 {
			clean++
		}
	}
	if clean < 2 {
		t.Errorf("only %d interior columns of the dotted band went clean — the dots read as a solid strip", clean)
	}
	ctl := image.Rect(x0, int(bottom-2*u), x1, int(bottom-u))
	if n := decoInkNear(img, ctl, fg); n != 0 {
		t.Errorf("the control band above the dot row holds %d fg px, want none", n)
	}
	dumpDeco(t, "sgr4_4", img)
}

// TestTerminalSGRDashedUnderlinePaints checks the painted dash rhythm.
func TestTerminalSGRDashedUnderlinePaints(t *testing.T) {
	if _, err := exec.LookPath("bash"); err != nil {
		t.Skip("no shell on this machine")
	}
	tr, tv := termOverlayShell(t)
	tv.FontPt += 6
	tv.CellDipH = 0 // force measureOnce to remeasure at the bigger font
	app.invalidate()
	pump(tr, 4)
	// The remeasure happens in the draw; settle until the cell height is
	// steady, or the band geometry races the painted glyph metrics.
	prev, stable := float32(-1), 0
	for stable < 3 {
		pump(tr, 1)
		if h := tv.CellDipH; h > 0 && h == prev {
			stable++
		} else {
			prev, stable = h, 0
		}
	}
	tv.Surf.Inject([]byte("\x1b[4:5m      \x1b[m"))
	row, col, cx := decoCellLoc(t, tr, tv, hasDashed)
	_, u := tv.UlHFor(tv.LastScale)
	bottom := cx.Y + float32(row+1)*tv.CellDipH
	img := tr.Image()
	fg := tv.Theme.FG
	x0 := int(cx.X + float32(col)*tv.CellDipW)
	x1 := int(cx.X + float32(col+6)*tv.CellDipW)
	band := image.Rect(x0, int(bottom-u), x1, int(bottom))
	if ink := decoInkNear(img, band, fg); ink < 8 {
		t.Errorf("the dashed band holds %d fg px, want the dash runs", ink)
	}
	clean := 0
	for x := x0 + 1; x < x1-1; x++ {
		if decoInkRows(img, x, band.Min.Y, band.Max.Y, fg) == 0 {
			clean++
		}
	}
	if clean < 2 {
		t.Errorf("only %d interior columns of the dashed band went clean — the gaps closed into a solid strip (scale=%v font=%v cellDip=%vx%v zoom=%v lastWinScale=%v ul=%v)", clean, tv.LastScale, tv.FontPt, tv.CellDipW, tv.CellDipH, uiZoom, app.lastWinScale, u)
	}
	ctl := image.Rect(x0, int(bottom-2*u), x1, int(bottom-u))
	if n := decoInkNear(img, ctl, fg); n != 0 {
		t.Errorf("the control band above the dash row holds %d fg px, want none", n)
	}
	dumpDeco(t, "sgr4_5", img)
}

// TestTerminalSGRUndercurlAndStrikeout — 4:3's wave undulates across
// the run (no flat strip) in the resolved fg; SGR 9's mid strip draws
// in the SGR 58 color and the bottom band stays clean (the glyph-free
// blanks make the two strips separable).
func TestTerminalSGRUndercurlAndStrikeout(t *testing.T) {
	if _, err := exec.LookPath("bash"); err != nil {
		t.Skip("no shell on this machine")
	}
	tr, tv := termOverlayShell(t)
	fg := tv.Theme.FG

	tv.Surf.Inject([]byte("\x1b[4:3m      \x1b[m"))
	row, col, cx := decoCellLoc(t, tr, tv, hasUndercurl)
	_, u := tv.UlHFor(tv.LastScale)
	bottom := cx.Y + float32(row+1)*tv.CellDipH
	img := tr.Image()
	x0 := int(cx.X + float32(col)*tv.CellDipW)
	x1 := int(cx.X + float32(col+6)*tv.CellDipW)
	y0, y1 := int(bottom-4*u), int(bottom)
	minTop, maxTop, inked := math.MaxInt, -1, 0
	for x := x0; x < x1; x++ {
		for y := y0; y < y1; y++ {
			if decoNear(img.RGBAAt(x, y), fg) {
				inked++
				minTop, maxTop = min(minTop, y), max(maxTop, y)
			}
		}
	}
	if inked == 0 {
		t.Fatal("the undercurl band holds no fg ink at all")
	}
	if maxTop-minTop < 1 {
		t.Errorf("the undercurl band is flat (ink span %d px) — the sine never undulated", maxTop-minTop)
	}
	dumpDeco(t, "undercurl", img)

	tv.Surf.Inject([]byte("\x1b[9m\x1b[58;2;0;0;255m    \x1b[m"))
	row, col, cx = decoCellLoc(t, tr, tv, hasStrikeout)
	bottom = cx.Y + float32(row+1)*tv.CellDipH
	cellTop := bottom - tv.CellDipH
	blue := s.RGB(0, 0, 255)
	img = tr.Image()
	x0 = int(cx.X + float32(col)*tv.CellDipW)
	x1 = int(cx.X + float32(col+4)*tv.CellDipW)
	// the mid strip centers on the cell: [cellTop+(H−u)/2, cellTop+(H+u)/2].
	mid := image.Rect(x0, int(cellTop+(tv.CellDipH-u)/2)-1, x1, int(cellTop+(tv.CellDipH+u)/2)+1)
	if ink := decoInkNear(img, mid, blue); ink < 4 {
		t.Errorf("the strikeout mid strip holds %d blue px, want the 4-cell strip", ink)
	}
	bot := image.Rect(x0, int(bottom-u+1), x1, int(bottom))
	if ink := decoInkNear(img, bot, blue); ink != 0 {
		t.Errorf("the bottom band holds %d blue px under strikeout-only, want none", ink)
	}
	dumpDeco(t, "strikeout", img)
}

// TestTerminalSGR58UnderlineColor — the SGR 58 stream colors the
// underline strip in its own RGB, not the cell's fg.
func TestTerminalSGR58UnderlineColor(t *testing.T) {
	if _, err := exec.LookPath("bash"); err != nil {
		t.Skip("no shell on this machine")
	}
	tr, tv := termOverlayShell(t)
	tv.Surf.Inject([]byte("\x1b[58;2;200;30;30;4m    \x1b[m"))
	row, col, cx := decoCellLoc(t, tr, tv, hasUnderline)
	_, u := tv.UlHFor(tv.LastScale)
	bottom := cx.Y + float32(row+1)*tv.CellDipH
	img := tr.Image()
	want := s.RGB(200, 30, 30)
	band := image.Rect(int(cx.X+float32(col)*tv.CellDipW), int(bottom-u),
		int(cx.X+float32(col+4)*tv.CellDipW), int(bottom))
	if ink := decoInkNear(img, band, want); ink < 8 {
		t.Errorf("the 58-colored strip holds %d matched px, want the 4-cell strip", ink)
	}
	if ink := decoInkNear(img, band, tv.Theme.FG); ink > 0 && tv.Theme.FG != want {
		t.Errorf("the strip also holds %d fg px — the 58 color did not take over", ink)
	}
	dumpDeco(t, "sgr58", img)
}

// TestTerminalHyperlinkPlusPlain4NoDoubleLine — the OSC 8 verdict: a
// link's plain SGR 4 adds nothing the accent hairline doesn't already
// draw (the band's inked-row count matches the link-only baseline);
// the accent line stays the vehicle, so the ink reads accent, not fg.
func TestTerminalHyperlinkPlusPlain4NoDoubleLine(t *testing.T) {
	if _, err := exec.LookPath("bash"); err != nil {
		t.Skip("no shell on this machine")
	}
	tr, tv := termOverlayShell(t)
	accent := tokens(tv.Dark).Accent

	tv.Surf.Inject([]byte("\x1b]8;;https://zeta.example/doc\x1b\\  \x1b]8;;\x1b\\"))
	row, col, cx := decoCellLoc(t, tr, tv, hasHyperlink)
	bottom := cx.Y + float32(row+1)*tv.CellDipH
	img := tr.Image()
	xm := int(cx.X + float32(col)*tv.CellDipW + tv.CellDipW/2)
	base := decoInkRows(img, xm, int(bottom-8), int(bottom), accent)
	dumpDeco(t, "link_only", img)

	tv.Surf.Inject([]byte("\x1b]8;;https://zeta.example/doc\x1b\\\x1b[4m  \x1b]8;;\x1b\\\x1b[m"))
	row, col, cx = decoCellLoc(t, tr, tv, func(cell grid.RenderCell) bool {
		return hasUnderline(cell) && hasHyperlink(cell)
	})
	bottom = cx.Y + float32(row+1)*tv.CellDipH
	img = tr.Image()
	xm = int(cx.X + float32(col)*tv.CellDipW + tv.CellDipW/2)
	both := decoInkRows(img, xm, int(bottom-8), int(bottom), accent)
	if both == 0 {
		t.Fatal("the link ⊕ underline band holds no accent ink at all")
	}
	if d := both - base; d > 1 || d < -1 {
		t.Errorf("link-only band has %d accent rows, link ⊕ plain-4 has %d — the solid strip double-painted", base, both)
	}
	if n := decoInkNear(img, image.Rect(xm, int(bottom-8), xm+1, int(bottom)), tv.Theme.FG); n > 0 && tv.Theme.FG != accent {
		t.Errorf("the band holds %d fg px — an fg strip painted next to the accent line", n)
	}
	dumpDeco(t, "link_plus_4", img)
}

// TestTerminalWideGlyphUnderlineSeam — a wide CJK's underline covers
// lead AND spacer as one seamless band: the spacer mirrors the lead's
// flags (the pen template projects it), and no column in the two-cell
// span goes uninked.
func TestTerminalWideGlyphUnderlineSeam(t *testing.T) {
	if _, err := exec.LookPath("bash"); err != nil {
		t.Skip("no shell on this machine")
	}
	tr, tv := termOverlayShell(t)
	tv.Surf.Inject([]byte("\x1b[4m中\x1b[m"))
	decoCellLoc(t, tr, tv, hasUnderline) // settle the paint side
	// the spacer mirror itself, straight off the snapshot
	tv.RS.Update()
	gRow, gCol := -1, -1
	for v := 0; v < tv.RS.Lines() && gRow < 0; v++ {
		for c, cell := range tv.RS.Row(v) {
			if hasUnderline(cell) && cell.IsWide() {
				gRow, gCol = v, c
				break
			}
		}
	}
	if gRow < 0 {
		t.Fatal("no wide underline cell ever landed")
	}
	row, col := gRow, gCol
	spacer := tv.RS.Row(row)[col+1]
	if !spacer.IsSpacer() || !spacer.Flags.Has(grid.FlagUnderline) {
		t.Fatalf("the wide lead's spacer lost the mirror: wide=%v flags=%04x", spacer.IsSpacer(), spacer.Flags)
	}
	// the grid row maps to the viewport one back through the view stripe
	off, _ := tv.Surf.ViewportStripe()
	if row-off < 0 {
		t.Skip("the wide cell scrolled into history")
	}
	cx, _ := tr.Find("Terminal")
	_, u := tv.UlHFor(tv.LastScale)
	bottom := cx.Y + float32(row-off+1)*tv.CellDipH
	img := tr.Image()
	fg := tv.Theme.FG
	broken := 0
	for x := int(cx.X + float32(col)*tv.CellDipW); x < int(cx.X+float32(col+2)*tv.CellDipW); x++ {
		if decoInkRows(img, x, int(bottom-u), int(bottom), fg) == 0 {
			broken++
		}
	}
	if broken > 0 {
		t.Errorf("%d columns of the two-cell underline band went uninked — the strip broke at the lead/spacer seam", broken)
	}
	dumpDeco(t, "wide_seam", img)
}

// TestTerminalDecorationThicknessSerowParity checks stroke floors.
func TestTerminalDecorationThicknessSerowParity(t *testing.T) {
	if _, err := exec.LookPath("bash"); err != nil {
		t.Skip("no shell on this machine")
	}
	tr, tv := termOverlayShell(t)
	tr.SetScale(2)
	pump(tr, 30)
	tv.RS.Update()
	const z = 2 // the tester's own device scale: image px = DIP × z

	extent := func(cx ui.Rect, row, col, ncol int, fromDip, toDip float32) (inked, minTop, maxTop int) {
		img := tr.Image()
		fg := tv.Theme.FG
		minTop, maxTop = 1<<30, -1
		x0 := int((cx.X + float32(col)*tv.CellDipW) * z)
		x1 := int((cx.X + float32(col+ncol)*tv.CellDipW) * z)
		y0 := int((cx.Y + (float32(row)+fromDip)*tv.CellDipH) * z)
		y1 := int((cx.Y + (float32(row)+toDip)*tv.CellDipH) * z)
		for y := y0; y < y1; y++ {
			for x := x0; x < x1; x++ {
				if decoNear(img.RGBAAt(x, y), fg) {
					inked++
					minTop, maxTop = min(minTop, y), max(maxTop, y)
				}
			}
		}
		return inked, minTop, maxTop
	}
	// The solid strip is two device pixels tall.
	tv.Surf.Inject([]byte("\x1b[4m    \x1b[m"))
	row, col, cx := decoCellLoc(t, tr, tv, hasUnderline)
	// The scan spans the WHOLE cell (styled blanks carry no other ink),
	// so the stroke's full height reads — a band tight around the
	// expected hairline would truncate the fat stroke the probe exists
	// to catch.
	inked, minTop, maxTop := extent(cx, row, col, 3, 0.05, 1.0)
	if inked == 0 {
		t.Fatal("the solid strip holds no fg ink at scale 2")
	}
	// The oracle is an independent copy of the formula.
	uHpx := max(2, int(math.Round(float64(tv.CellDipH*2)))/12)
	h := maxTop - minTop + 1
	if h > uHpx+1 {
		t.Errorf("the solid strip is %d image px tall, want serow's device floor (%d ± ceil dust)", h, uHpx)
	}

	// The undercurl (4:3 over blanks): the wave rides INSIDE a
	// 4·ulH = 8-image-px box — crest to trough ~5 px. The retired form
	// (~4× thicker) spanned 20+.
	tv.Surf.Inject([]byte("\x1b[4:3m    \x1b[m"))
	row, col, cx = decoCellLoc(t, tr, tv, hasUndercurl)
	inked, minTop, maxTop = extent(cx, row, col, 3, 0.05, 1.0)
	if inked == 0 {
		t.Fatal("the undercurl band holds no fg ink at scale 2")
	}
	span := maxTop - minTop + 1
	if span > 4*uHpx {
		t.Errorf("the undercurl ink spans %d image px, want ≤ the serow band's 4·ulH = %d (the retired form drew ~4×)", span, 4*uHpx)
	}
	if span < 3 {
		t.Errorf("the undercurl ink spans only %d image px — the sine went flat", span)
	}
}

// TestZZSeamDivider walks the seam between the diff card and the
// terminal card on both appearances and holds the 判罚's two clauses.
// RED on the current tree: the split's divider line rides the seam's
// first row on both.
func TestTerminalSeamFreeOfDivider(t *testing.T) {
	for _, dark := range []bool{true, false} {
		name := "zz-seam-light.png"
		if dark {
			name = "zz-seam-dark.png"
		}
		tr, bottom, term := zzSeamState(t, dark)
		zzDumpPNG(t, tr, name)

		tk := tokens(dark)
		floorG := zzGray8(color.RGBA{R: tk.Floor.R, G: tk.Floor.G, B: tk.Floor.B, A: 255})
		img := tr.Image()

		// The scan window: the seam's own rows (the rect end-exclusive,
		// so the seam's first row is int(bottom.Y+H)) over the cards'
		// span plus a two-pixel breath, so a divider poking past a
		// card's edge cannot hide outside the window.
		x0 := int(min(bottom.X, term.X)) - 2
		x1 := int(max(bottom.X+bottom.W, term.X+term.W)) + 2
		y0 := int(bottom.Y + bottom.H)
		y1 := int(term.Y) // exclusive

		// The band windows: dark keeps the 判罚's measured 33..52 (the
		// divider reads 42–43 over the 29–30 floor); light takes the
		// divider's own depth — no less than 8 steps under the floor,
		// while the cards' legit shadow breathes within 4 of it. inBand
		// governs the RUN clause, offFloor the FLOOD clause: the same
		// window in light (the divider is the only thing that darkens a
		// light seam), the 判罚's own pair in dark.
		var inBand, offFloor func(g int) bool
		if dark {
			inBand = func(g int) bool { return g >= 33 && g <= 52 }
			offFloor = func(g int) bool { return g > 32 }
		} else {
			inBand = func(g int) bool { return g <= floorG-8 }
			offFloor = func(g int) bool { return g <= floorG-8 }
		}

		type rowHit struct {
			y, start, end, count int
		}
		var flood []rowHit
		overflow := rowHit{-1, -1, -1, 0}
		shared := int(min(bottom.X, term.X)) // the cards' one left rim

		for y := y0; y < y1; y++ {
			run, best, start, end, count := 0, 0, -1, -1, 0
			for x := x0; x < x1 && x < img.Bounds().Dx(); x++ {
				g := zzGray8(img.RGBAAt(x, y))
				if inBand(g) {
					if run == 0 {
						start = x
					}
					run++
					end = x
					if run > best {
						best = run
					}
				} else {
					run = 0
				}
				if offFloor(g) {
					count++
				}
			}
			if count >= 40 {
				flood = append(flood, rowHit{y, start, end, count})
			}
			if best > 200 && best > shared {
				overflow = rowHit{y, start, end, best}
			}
		}

		band := "33..52 (the 判罚's measured 41–43)"
		if !dark {
			band = fmt.Sprintf("0..%d (the divider ~%d under the floor %d)", floorG-8, floorG-14, floorG)
		}
		if overflow.y >= 0 {
			t.Errorf("divider line overflows the seam: dark=%v row y=%d carries a %dpx band run at x %d..%d (gray window %s), wider than the cards' shared left x %d — the SplitVertical divider paints the hairline over the floor, across both cards' corners",
				dark, overflow.y, overflow.count, overflow.start, overflow.end, band, shared)
		}
		for _, f := range flood {
			t.Errorf("a 1px hairline floods the seam: dark=%v row y=%d holds %d off-floor pixels (x %d..%d), the verdict's cap is 40 — a 1px hairline runs ~735–834px and cannot hide under it",
				dark, f.y, f.count, f.start, f.end)
		}
		if t.Failed() {
			t.Logf("the seam rows scanned: y %d..%d of x %d..%d; the capture rides /tmp/diagnostics-png/%s", y0, y1-1, x0, x1, name)
		}
	}
}
