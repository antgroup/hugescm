package term

// view_draw.go paints the terminal: cells, text blocks, selection,
// cursor, scrollbar and the grid read-out.

import (
	"math"
	"runtime"
	"strings"
	"time"

	"github.com/antgroup/hugescm/modules/graphics"
	"github.com/antgroup/hugescm/modules/vt"
	"github.com/antgroup/hugescm/modules/vt/grid"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// paintScrollbar draws the scrollback scrollbar on the pane's right edge.
func (tv *View) paintScrollbar(p *ui.Painter, r ui.Rect) {
	hist := tv.RS.HistorySize()
	if hist <= 0 || tv.CellDipH <= 0 {
		return
	}
	off, screen := tv.Surf.ViewportStripe()
	total := hist + screen
	w := max(4*tv.LastScale, 3)
	track := ui.Rect{X: r.X + r.W - w, Y: r.Y, W: w, H: r.H}
	p.Fill(track, s.RGBA(0xff, 0xff, 0xff, 0.05), 0)
	thumbH := max(float32(screen)/float32(total)*track.H, 2*tv.LastScale)
	scrollMax := float32(hist)
	thumbY := track.Y + (scrollMax-float32(off))/scrollMax*(track.H-thumbH)
	thumb := ui.Rect{X: track.X, Y: thumbY, W: track.W, H: thumbH}
	p.Fill(thumb, s.RGBA(0xff, 0xff, 0xff, 0.16), 0)
}

// ScrollbarHit reports whether a pointer rides the scrollbar band.
func (tv *View) ScrollbarHit(x, y float32) bool {
	if tv.RS == nil || tv.RS.HistorySize() <= 0 {
		return false
	}
	r := tv.LastRect
	w := max(4*tv.LastScale, 3)
	// Pointer events arrive in element coordinates; the band uses r's own
	// size.
	return x >= r.W-w && x <= r.W && y >= 0 && y <= r.H
}

// scrollbarDrag maps a pointer y to a display offset.
func (tv *View) scrollbarDrag(y float32) {
	hist := tv.RS.HistorySize()
	if hist <= 0 {
		return
	}
	_, screen := tv.Surf.ViewportStripe()
	total := hist + screen
	r := tv.LastRect
	thumbH := max(float32(screen)/float32(total)*r.H, 2*tv.LastScale)
	travel := max(r.H-thumbH, 1)
	scrollMax := float32(hist)
	frac := (y - thumbH/2) / travel
	want := min(max(int(scrollMax-frac*scrollMax), 0), hist)
	if want != tv.sbOff {
		tv.Surf.Scroll(want - tv.sbOff)
		tv.sbOff = want
	}
}

// sameRow is the row-slice identity check.
func sameRow(a, b []grid.RenderCell) bool {
	return len(a) == len(b) && (&a[0] == &b[0])
}

// View fills with the terminal and takes its input.
func (tv *View) View() ui.Element {
	c := ui.Current()
	tv.uiCtx = c
	tv.Dark = ui.Untrack(func() bool { return c.Theme().Dark })
	if tv.searchEdit == nil {
		tv.searchEdit = ui.NewSignal(tv.SearchEdit)
	}
	if tv.bell == nil {
		tv.bell = ui.NewSignal(false)
	}
	// The search field owns its text now; keep the string the search
	// readers use in step with it, and debounce live typing.
	ui.Effect(func() {
		q := tv.searchEdit.Get()
		tv.RunsMu.Lock()
		tv.SearchEdit = q
		open := tv.searchOpen
		tv.RunsMu.Unlock()
		if open && q != tv.LastSeenEdit {
			tv.LastSeenEdit = q
			tv.searchSchedule()
		}
	})
	if tv.Surf == nil || (tv.Exited.Load() && !tv.KeepOutput) {
		empty := ui.Box()
		fn := func() { c.Post(empty.Repaint) }
		tv.invalidate.Store(&fn)
		return empty
	}
	// The canvas fills the card to its edges; bottom corners follow the
	// card's arc while the top stays square against the head hairline.
	canvasR := tv.chrome.BlockRadius - tv.chrome.HairlineW
	if tv.canvasRadius >= 0 {
		canvasR = tv.canvasRadius
	}
	e := ui.Box().Direction(ui.LeftToRight).Focusable().FocusRing(false).
		Style(
			s.Overflow(s.Clip), s.Background(tv.Theme.BG), s.Radius(0, 0, canvasR, canvasR),
			s.Focused(s.BorderWidth(tv.chrome.HairlineW), s.BorderColor(tv.chrome.HairlineStrong)),
			s.Dynamic(func() s.Attr {
				if tv.bell.Get() {
					return s.Of(s.BorderWidth(tv.chrome.HairlineW), s.BorderColor(tv.chrome.AccentBorder))
				}
				return s.Attr{}
			}),
		).
		Label("Terminal")
	// A wake from a pty goroutine asks for a repaint on the window thread.
	fn := func() { c.Post(e.Repaint) }
	tv.invalidate.Store(&fn)
	e.TextClient(tv).
		OnKey(tv.keyDown).
		OnPointer(tv.pointer).
		OnPointerMove(func(x, y float32) { tv.pointerMoved(x, y, c.Modifiers(), false) }).
		OnFocus(tv.focusChanged).
		OnScroll(tv.scrollWheel).
		OnFileDragOver(tv.fileDragOver).
		OnFileDrop(tv.handleDrop).
		Ref(&tv.Self).
		Draw(tv.draw)
	// Over a program that reports the mouse, the right press belongs to it:
	// no menu would take the press the engine routes before OnPointer.
	if tv.Surf == nil || !tv.Surf.MouseReporting() {
		tv.Self.PopoverMenu(tv.contextMenu)
	}
	// The clipboard chords are element shortcuts, not only key handlers:
	// the Edit menu learns from them whether its items act, and a menu
	// command that arrives while the window's focus is uncertain runs
	// through the shortcut instead of falling on the floor.
	copyMods := ui.Ctrl | ui.Shift
	if runtime.GOOS == "darwin" {
		copyMods = ui.Cmd
	}
	e.OnShortcut(copyMods, ui.KeyC, func() { tv.copy() })
	e.OnShortcut(copyMods, ui.KeyV, func() { tv.paste() })
	e.OnShortcut(copyMods, ui.KeyA, func() {
		if tv.Surf != nil {
			tv.Surf.SelectionAll()
			tv.scheduleRepaint()
		}
	})
	if runtime.GOOS != "darwin" {
		e.OnShortcut(ui.Ctrl, ui.KeyInsert, func() { tv.copy() })
		e.OnShortcut(ui.Shift, ui.KeyInsert, func() { tv.paste() })
	}
	if runtime.GOOS == "windows" {
		// Windows Terminal pastes on plain Ctrl+V. Ctrl+C stays the
		// shell's interrupt unless a selection turns it into copy; that
		// condition cannot be a shortcut, so keyDown holds it.
		e.OnShortcut(ui.Ctrl, ui.KeyV, func() { tv.paste() })
	}
	// A remade page holds no focus; the canvas that had it takes it back,
	// as the editor's own state does. A click elsewhere clears tv.focused.
	if tv.takeCanvasFocus() || tv.focused {
		e.AutoFocus()
	}
	return e
}

// focusChanged reports the canvas's keyboard focus to the shell and
// records it for the border.
func (tv *View) focusChanged(f bool) {
	tv.focused, tv.focusLogged = f, f
	if tv.Surf != nil {
		if seq := tv.Surf.FocusReport(f); len(seq) > 0 {
			tv.ptyWrite(seq)
		}
	}
	if tv.OnFocusChanged != nil {
		tv.OnFocusChanged(f)
	}
}

// fileDragOver tracks a native file drag over the canvas.
func (tv *View) fileDragOver(over bool) {
	tv.dndHovered = over
	if !over {
		tv.oscMu.Lock()
		registered := tv.dndRegistered
		tv.oscMu.Unlock()
		if registered {
			tv.Surf.DndLeave()
		}
		return
	}
	tv.Surf.DndDragMove(0, 0, 1 /* copy */, []string{"text/uri-list", "text/plain"})
	tv.scheduleRepaint()
}

// setBell updates the bell flash signal from the shell's event.
func (tv *View) setBell(on bool) {
	if tv.bell == nil {
		return
	}
	if c := tv.uiCtx; c != nil {
		c.Post(func() { tv.bell.Set(on) })
		return
	}
	tv.bell.Set(on)
}

// measureOnce derives the monospace cell size at the window's scale.
// caretRect anchors platform text input to the cursor cell. The platform
// takes it in window DIPs, so the canvas origin the cursor was painted at
// rides along; a cell-only rect puts the input method's window at the
// surface's top-left instead of the shell's cursor.
func (tv *View) caretRect() ui.Rect {
	if !tv.curSeen {
		return ui.Rect{}
	}
	return ui.Rect{X: tv.curX + float32(tv.curCol)*tv.curW,
		Y: tv.curY + float32(tv.curLine)*tv.curH,
		W: tv.curW, H: tv.curH}
}

func (tv *View) MeasureOnce(scale float32) {
	if tv.CellDipH != 0 && tv.LastScale == scale {
		return
	}
	tv.LastScale = scale
	tv.FontPx = ui.Font{Family: tv.fontFace(), Size: tv.FontPt, Features: tv.fontFeatures()}
	m := tv.FontPx.Metrics()
	natural := m.Ascent + m.Descent + max(m.LineGap, 2)
	// The line-height multiplier grows the cell below the baseline.
	if tv.LineHeight > 1 {
		natural += natural * float32(tv.LineHeight-1)
	}
	dipH := natural
	dipW := float32(8)
	if g := ui.Shape("M", tv.FontPx); len(g) > 0 {
		dipW = max(g[0].Advance, 1)
	}
	// The fit box is the widest narrow cell, device-rounded up as the
	// plugin does: a glyph wider than its cells (an emoji, a fallback
	// face) shrinks to it rather than spilling into its neighbors.
	fitW := dipW
	if gs := ui.Shape(asciiPrintable, tv.FontPx); len(gs) > 0 {
		for _, g := range gs {
			// A ligature's advance spans its runes; only a one-rune
			// glyph measures the narrow cell.
			if g.Runes <= 1 {
				fitW = max(fitW, g.Advance)
			}
		}
	}
	tv.FitDipW = float32(max(int(math.Ceil(float64(fitW*scale-0.05))), 1)) / scale
	tv.CellW = float32(max(int(math.Round(float64(dipW*scale))), 1))
	tv.CellH = float32(max(int(math.Round(float64(dipH*scale))), 1))
	tv.Ascent = m.Ascent + max(m.LineGap, 2)/2
	tv.CellDipW = tv.CellW / scale
	tv.CellDipH = tv.CellH / scale
	tv.resetRuns() // the cell geometry changed: every row re-folds
}

// fontFace answers the configured family, or the mono stack.
func (tv *View) fontFace() string {
	if tv.FontFamily != "" {
		return tv.FontFamily
	}
	return "monospace"
}

// fontFeatures answers the ligature feature string.
func (tv *View) fontFeatures() string {
	if tv.Ligatures {
		return "liga,calt"
	}
	return ""
}

// FontFor is the run's shaped face with bold and italic applied.
func (tv *View) FontFor(run Run) ui.Font {
	f := tv.FontPx
	if run.Bold {
		f.Weight = 700
	}
	if run.Italic {
		f.Italic = true
	}
	return f
}

// draw paints the snapshot straight onto the window painter in DIPs.
func (tv *View) draw(p *ui.Painter, r ui.Rect) {
	rs := tv.RS
	rs.Update()
	tv.LastRect = r

	scale := p.Scale()
	tv.MeasureOnce(scale)

	// The grid fills the box: whole cells that fit, per axis.
	cols := max(int(r.W/tv.CellDipW), 2)
	rows := max(int(r.H/tv.CellDipH), 2)
	if cols != rs.Columns() || rows != rs.Lines() {
		debugLog("term resize: %dx%d -> %dx%d hist=%d off=%d",
			rs.Columns(), rs.Lines(), cols, rows, tv.Surf.HistorySize(), rs.DisplayOffset())
		tv.resizeWithPixels(cols, rows, cols*int(tv.CellW), rows*int(tv.CellH))
		tv.resetRuns()
		rs.ResetDirty()
		tv.scheduleRepaint()
	}
	// The graphics ledger needs cell and viewport geometry in logical px.
	tv.Surf.SetCellSize(float64(tv.CellDipW), float64(tv.CellDipH),
		float64(cols)*float64(tv.CellDipW), float64(rows)*float64(tv.CellDipH),
		float64(scale))
	p.Fill(r, tv.Theme.BG, 0)

	lines := min(rs.Lines(), rows)
	// Inline images ride the overlay tiers; anchor rows are raw composite
	// rows and overlayRects applies the viewport offset itself.
	off, _ := tv.Surf.ViewportStripe()
	// The search wash is a cell background, not an overlay: bucket the
	// hits once so the row pass can lay them under the glyph ink.
	searchHits := tv.searchHits(lines, off)
	overlays := tv.overlayDraws(rs, off, lines, cols, rows, r)
	if len(overlays) > 0 {
		DrawOverlayTier(p, overlays, graphics.ImageLayerBelowBackground, -1, r, tv.CellDipH)
	}
	for line := range lines {
		tv.drawRow(p, r, line, cols, rs, searchHits, overlays)
	}
	rs.ResetDirty()

	// Selection and the cursor wash paint over the grid; the search fill
	// sat under the glyphs as a cell background.
	tv.paintCursor(p, rs, lines, r)
	tv.paintSelection(p, rs, lines, r)

	// The above-text overlay tier is one whole-viewport pass after the cursor.
	DrawOverlayTier(p, overlays, graphics.ImageLayerAboveText, -1, r, tv.CellDipH)
	tv.paintPromptGuides(p, r, rs, lines)
	tv.drawStickyCommand(p, r, rs)
	tv.paintScrollbar(p, r)
	tv.drawDNDRing(p, r)
}

// overlayDraws resolves the frame's overlay draw sites, including the
// kitty U=1 virtual placements that resolve per frame into image slices.
func (tv *View) overlayDraws(rs *vt.RenderState, off, lines, cols, rows int, r ui.Rect) []Draw {
	overlays := OverlayRects(rs.Overlays(), off, lines, r, tv.CellDipW, tv.CellDipH)
	// Kitty U=1 virtual placements resolve per frame into image slices.
	if vPlaces, vImages := rs.VirtualPlacements(), rs.VirtualImages(); len(vPlaces) > 0 && len(vImages) > 0 {
		overlays = append(overlays, KittyVirtualDraws(vPlaces, vImages, rs.Cell, lines, cols, r, tv.CellDipW, tv.CellDipH)...)
		SortOverlays(overlays)
	}
	if debugLogWanted() && len(rs.Overlays()) > 0 {
		debugLog("draw overlay feed: n=%d off=%v lines=%d r=%v cell=%v/%v rows=%d", len(rs.Overlays()), off, lines, r, tv.CellDipW, tv.CellDipH, rows)
	}
	return overlays
}

// drawRow paints one grid row: backgrounds, search wash, overlays,
// decorations, sprites, text blocks, glyphs, links and the hover mark.
func (tv *View) drawRow(p *ui.Painter, r ui.Rect, line, cols int, rs *vt.RenderState, hits [][]termSearchHit, overlays []Draw) {
	row := rs.Row(line)
	bundle := tv.runs[line]
	if bundle.row == nil || !sameRow(bundle.row, row) || rs.RowDirty(line) {
		bundle.row = row
		bundle.runs, bundle.decor, bundle.sprite = BuildRuns(tv, row, rs)
		tv.runs[line] = bundle
	}
	runs := bundle.runs
	y := r.Y + float32(line)*tv.CellDipH
	tv.drawRunBackgrounds(p, r, y, cols, runs)
	// The search wash sits under the glyphs: it tints the cell
	// background, never the text.
	if hits != nil {
		tv.drawSearchWash(p, r, y, hits[line])
	}
	DrawOverlayTier(p, overlays, graphics.ImageLayerBelowText, line, r, tv.CellDipH)
	// SGR decorations paint between the below-text images and the glyph ink.
	if bundle.decor {
		tv.drawDecorations(p, row, y, r, cols, rs)
	}
	// Proc sprites paint in the glyph band, after decorations.
	if bundle.sprite {
		tv.drawProcSprites(p, row, y, r, cols, rs)
	}
	// OSC 66 text blocks paint over the row backgrounds, under the washes.
	tv.drawTextBlocks(p, row, y, r, rs)
	tv.drawRunGlyphs(p, r, y, cols, runs)
	tv.drawLinkUnderlines(p, r, y, cols, runs)
	tv.drawHoverMark(p, r, y, cols, line, row, rs)
}

// drawRunBackgrounds paints each run's cell background.
func (tv *View) drawRunBackgrounds(p *ui.Painter, r ui.Rect, y float32, cols int, runs []Run) {
	for _, run := range runs {
		if run.C1 > cols {
			run.C1 = cols
		}
		if run.C1 <= run.C0 {
			continue
		}
		if run.BG != tv.Theme.BG {
			p.Fill(ui.Rect{X: r.X + float32(run.C0)*tv.CellDipW, Y: y,
				W: float32(run.C1-run.C0) * tv.CellDipW, H: tv.CellDipH}, run.BG, 0)
		}
	}
}

// drawSearchWash paints the search highlight cells under the glyphs.
func (tv *View) drawSearchWash(p *ui.Painter, r ui.Rect, y float32, hits []termSearchHit) {
	for _, hit := range hits {
		wash := termSearchFill
		if hit.active {
			wash = termSearchActiveFill
		}
		p.Fill(ui.Rect{
			X: r.X + float32(hit.start)*tv.CellDipW, Y: y,
			W: float32(hit.end-hit.start+1) * tv.CellDipW, H: tv.CellDipH,
		}, wash, 0)
	}
}

// drawRunGlyphs shapes and paints each run's glyph segments.
func (tv *View) drawRunGlyphs(p *ui.Painter, r ui.Rect, y float32, cols int, runs []Run) {
	for i, run := range runs {
		if run.C1 > cols {
			run.C1 = cols
		}
		if run.C1 <= run.C0 {
			continue
		}
		if run.Text == "" {
			continue
		}
		// The placement is built once per dirty row; the cache holds it.
		segs := run.Segs
		if segs == nil {
			segs = tv.PlaceRun(&run)
			runs[i].Segs = segs
		}
		x := r.X + float32(run.C0)*tv.CellDipW
		for _, seg := range segs {
			p.Glyphs(seg.Glyphs, x, y+tv.Ascent+seg.DY, run.FG)
		}
	}
}

// drawLinkUnderlines paints the OSC 8 accent hairline per hyperlink run.
func (tv *View) drawLinkUnderlines(p *ui.Painter, r ui.Rect, y float32, cols int, runs []Run) {
	for _, run := range runs {
		if !run.HL || run.C1 <= run.C0 {
			continue
		}
		p.Fill(ui.Rect{X: r.X + float32(run.C0)*tv.CellDipW,
			Y: y + tv.CellDipH - linkHairline(tv),
			W: float32(min(run.C1, cols)-run.C0) * tv.CellDipW,
			H: linkHairline(tv)}, tv.chrome.Accent, 0)
	}
}

// drawHoverMark paints the plain-text hover face: a solid strip in the
// cells' own ink.
func (tv *View) drawHoverMark(p *ui.Painter, r ui.Rect, y float32, cols, line int, row []grid.RenderCell, rs *vt.RenderState) {
	if tv.HoverLine != line || tv.HoverC1 <= tv.HoverC0 {
		return
	}
	c0, c1 := max(tv.HoverC0, 0), min(tv.HoverC1, cols)
	fg := tv.Theme.FG
	if c0 < len(row) {
		fg = tv.ResolveCellFg(row[c0], rs)
	}
	p.Fill(ui.Rect{X: r.X + float32(c0)*tv.CellDipW,
		Y: y + tv.CellDipH - linkHairline(tv),
		W: float32(c1-c0) * tv.CellDipW,
		H: linkHairline(tv)}, fg, 0)
}

// drawDNDRing paints the drag-over ring with geometry-free fills so the
// canvas never resizes.
func (tv *View) drawDNDRing(p *ui.Painter, r ui.Rect) {
	if !tv.dndHovered {
		return
	}
	edge := float32(2)
	a := tv.chrome.AccentBorder
	box := ui.Rect{X: r.X + 1, Y: r.Y + 1, W: r.W - 2, H: r.H - 2}
	p.Fill(ui.Rect{X: box.X, Y: box.Y, W: box.W, H: edge}, a, 0)
	p.Fill(ui.Rect{X: box.X, Y: box.Y + box.H - edge, W: box.W, H: edge}, a, 0)
	p.Fill(ui.Rect{X: box.X, Y: box.Y, W: edge, H: box.H}, a, 0)
	p.Fill(ui.Rect{X: box.X + box.W - edge, Y: box.Y, W: edge, H: box.H}, a, 0)
}

// SelSpanFor computes one row's selection span, snapped to glyph edges.
func SelSpanFor(rs *vt.RenderState, line, cols int, sel *vt.ViewportSelection) (lo, hi int) {
	if sel == nil || line < int(sel.StartLine) || line > int(sel.EndLine) {
		return -1, -1
	}
	lo, hi = 0, cols-1
	if line == int(sel.StartLine) {
		lo = int(sel.StartCol)
	}
	if line == int(sel.EndLine) {
		hi = int(sel.EndCol)
	}
	if sel.IsBlock {
		lo, hi = int(sel.StartCol), int(sel.EndCol)
	}
	if lo > hi {
		lo, hi = hi, lo
	}
	if lo < 0 {
		lo = 0
	}
	if hi >= cols {
		hi = cols - 1
	}
	if lo < 0 || hi < lo {
		return -1, -1
	}
	if rs != nil {
		if rs.Cell(line, lo).IsSpacer() && lo > 0 {
			lo-- // include the glyph's left half
		}
		if rs.Cell(line, hi).IsWide() && hi < cols-1 {
			hi++ // include the glyph's right half
		}
	}
	return lo, hi
}

// SelRowRadii rounds only the silhouette's genuinely exposed corners.
func SelRowRadii(aboveLo, aboveHi, curLo, curHi, belowLo, belowHi int, rr float32) [4]float32 {
	var tl, tr, br, bl float32
	if aboveLo < 0 || aboveLo > curLo {
		tl = rr
	}
	if aboveLo < 0 || aboveHi < curHi {
		tr = rr
	}
	if belowLo < 0 || belowHi < curHi {
		br = rr
	}
	if belowLo < 0 || belowLo > curLo {
		bl = rr
	}
	return [4]float32{tl, tr, br, bl}
}

// paintSelection paints the drag highlight with rounded corners.
func (tv *View) paintSelection(p *ui.Painter, rs *vt.RenderState, lines int, r ui.Rect) {
	sel := rs.Selection()
	wash := tv.SelPaint()
	if sel == nil || wash.A == 0 {
		return
	}
	cw, ch := tv.CellDipW, tv.CellDipH
	scale := p.Scale()
	// The radius formula in device px, converted once.
	rad := ch * scale * 0.2
	if rad < 3 {
		rad = 3
	}
	if rad > 12 {
		rad = 12
	}
	if half := min(cw, ch) * scale * 0.5; rad > half {
		rad = half
	}
	rr := rad / scale
	cols := rs.Columns()
	for line := int(sel.StartLine); line <= int(sel.EndLine); line++ {
		if line < 0 || line >= lines {
			continue
		}
		curLo, curHi := SelSpanFor(rs, line, cols, sel)
		if curLo < 0 || curHi < curLo {
			continue
		}
		// The neighbors the corner rule sees.
		aboveLo, aboveHi := SelSpanFor(rs, line-1, cols, sel)
		belowLo, belowHi := SelSpanFor(rs, line+1, cols, sel)
		if sel.StartClipped && line == int(sel.StartLine) {
			aboveLo, aboveHi = 0, cols-1
		}
		if sel.EndClipped && line == int(sel.EndLine) {
			belowLo, belowHi = 0, cols-1
		}
		p.FillRadii(ui.Rect{X: r.X + float32(curLo)*cw, Y: r.Y + float32(line)*ch,
			W: float32(curHi-curLo+1) * cw, H: ch}, SelRowRadii(aboveLo, aboveHi, curLo, curHi, belowLo, belowHi, rr), wash)
	}
}

// paintCursor paints the cursor in the terminal's current shape and phase.
func (tv *View) paintCursor(p *ui.Painter, rs *vt.RenderState, lines int, r ui.Rect) {
	if !rs.CursorVisible() {
		return
	}
	// The RenderState's cursor shape is the live truth.
	shape := rs.CursorShape()
	on := true
	if tv.cursorBlink {
		now := p.Now()
		on = now.UnixMilli()%1060 < 530
		// Only flip frames request a repaint, scheduled at the flip's own time.
		if on != tv.blinkOn || !tv.blinkSet {
			tv.blinkOn, tv.blinkSet = on, true
			ms := now.UnixMilli() % 1060
			if on {
				p.RepaintAfter(time.Duration(1060-ms) * time.Millisecond) // the off flip
			} else {
				p.RepaintAfter(time.Duration(530-ms) * time.Millisecond) // the on flip
			}
		}
	}
	if !on {
		return
	}
	cl, cc := rs.Cursor()
	if cl < 0 || cc < 0 || cl >= lines || cc >= rs.Columns() {
		return
	}
	cw, ch := tv.CellDipW, tv.CellDipH
	// The caret cell and the canvas origin it was painted at, read next
	// frame by TextCaret: the platform wants window DIPs, not cell ones.
	tv.curCol, tv.curLine, tv.curW, tv.curH = cc, cl, cw, ch
	tv.curX, tv.curY = r.X, r.Y
	tv.curSeen = true
	x := r.X + float32(cc)*cw
	y := r.Y + float32(cl)*ch
	// OSC 12 precedes the theme's cursor, matching resolveColor's precedence.
	cur := PaletteSpecial(rs, tv.Theme.Cursor, grid.NamedCursor)
	if !tv.focused {
		cur = cur.Alpha(0.5) // dimmed: the keyboard is elsewhere
	}
	rw, rh := CursorRect(shape, cw, ch, tv.LastScale)
	switch shape {
	case vt.CursorShapeBeam:
		p.Fill(ui.Rect{X: x, Y: y, W: rw, H: rh}, cur, 0)
	case vt.CursorShapeUnderline:
		p.Fill(ui.Rect{X: x, Y: y + ch - rh, W: rw, H: rh}, cur, 0)
	default:
		p.Fill(ui.Rect{X: x, Y: y, W: rw, H: rh}, cur, 0)
	}
}

// CursorRect computes the cursor's DIP rect for a cell.
func CursorRect(shape vt.CursorShape, cw, ch, scale float32) (w, h float32) {
	bar := max(float32(1), cw*0.12)
	line := max(float32(1), ch*0.12)
	switch shape {
	case vt.CursorShapeBeam:
		return bar, ch
	case vt.CursorShapeUnderline:
		return cw, line
	}
	return cw, ch
}

// drawTextBlocks paints one row's OSC 66 blocks at their scaled faces.
func (tv *View) drawTextBlocks(p *ui.Painter, row []grid.RenderCell, y float32, r ui.Rect, rs *vt.RenderState) {
	for col, cell := range row {
		if cell.Block.Role != grid.BlockLead || cell.Extra == nil ||
			cell.Extra.TextBlock.Scale == 0 {
			continue
		}
		tb := cell.Extra.TextBlock
		w, h := textBlockCells(tv, tb, col)
		if w <= 0 || h <= 0 {
			continue
		}
		frac := textBlockFrac(tb)
		font := tv.FontPx
		font.Size = tv.FontPt * (float32(tb.Scale) + frac)
		gs := ShapeText(tb.Text, font)
		if len(gs) == 0 {
			continue
		}
		fm := font.Metrics()
		ascent := fm.Ascent + max(fm.LineGap, 2)/2
		textW := float32(0)
		for _, g := range gs {
			textW += g.Advance
		}
		bandW := float32(w) * tv.CellDipW
		bandH := float32(h) * tv.CellDipH
		x := r.X + float32(col)*tv.CellDipW
		switch tb.HAlign {
		case 1: // right
			x += bandW - textW
		case 2: // center
			x += (bandW - textW) / 2
		}
		bandTop := y
		baseline := bandTop + ascent
		if frac > 0 {
			textH := fm.Ascent + fm.Descent
			switch tb.VAlign {
			case 1: // bottom
				bandTop = y + bandH - textH
			case 2: // center
				bandTop = y + (bandH-textH)/2
			}
			baseline = bandTop + ascent
		}
		p.Glyphs(gs, x, baseline, tv.ResolveCellFg(cell, rs))
	}
}

// ResolveCellFg resolves a cell's foreground exactly as buildRuns does.
func (tv *View) ResolveCellFg(cell grid.RenderCell, rs *vt.RenderState) s.Color {
	c := cell.FG
	if cell.Flags&grid.FlagBold != 0 {
		switch {
		case tv.BoldColor == "bright" && c.Kind == grid.ColorNamed && c.Named < 8:
			// Legacy bold-is-bright steps a named 0-7 slot to its 8-15 sibling.
			c.Named += 8
		case tv.BoldHexOK && c.IsDefault():
			// A fixed bold ink wins as picked, with no contrast pass.
			return tv.BoldHex
		}
	}
	fg := tv.ResolveColor(c, true, rs)
	if tv.Theme.TrueOptActive() && c.Kind == grid.ColorSpec {
		bg := tv.ResolveColor(cell.BG, false, rs)
		if nudged, ok := tv.Theme.AdaptTruecolorFg(fg, bg, cell.BG.Kind != grid.ColorDefault); ok {
			fg = nudged
		}
	}
	return fg
}

// GridText flattens this view's viewport rows, one per line.
func (tv *View) GridText() string {
	if tv.RS == nil {
		return ""
	}
	tv.RS.Update()
	var sb strings.Builder
	for l := 0; l < tv.RS.Lines(); l++ {
		for _, cell := range tv.RS.Row(l) {
			if cell.IsSpacer() {
				continue
			}
			if cell.C == 0 {
				sb.WriteByte(' ')
			} else {
				sb.WriteRune(cell.C)
			}
		}
		sb.WriteByte('\n')
	}
	return sb.String()
}
