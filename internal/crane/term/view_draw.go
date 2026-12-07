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
	"github.com/antgroup/hugescm/modules/vt/crosswords/grid"
	"github.com/egoist/mygo/ui"
)

// paintScrollbar draws the scrollback scrollbar on the pane's right edge.
func (tv *TermView) paintScrollbar(p *ui.Painter, r ui.Rect) {
	hist := tv.RS.HistorySize()
	if hist <= 0 || tv.CellDipH <= 0 {
		return
	}
	off, screen := tv.Surf.ViewportStripe()
	total := hist + screen
	w := max(4*tv.LastScale, 3)
	track := ui.Rect{X: r.X + r.W - w, Y: r.Y, W: w, H: r.H}
	p.Fill(track, ui.RGBA(0xff, 0xff, 0xff, 0.05), 0)
	thumbH := max(float32(screen)/float32(total)*track.H, 2*tv.LastScale)
	scrollMax := float32(hist)
	thumbY := track.Y + (scrollMax-float32(off))/scrollMax*(track.H-thumbH)
	thumb := ui.Rect{X: track.X, Y: thumbY, W: track.W, H: thumbH}
	p.Fill(thumb, ui.RGBA(0xff, 0xff, 0xff, 0.16), 0)
}

// ScrollbarHit reports whether a pointer rides the scrollbar band.
func (tv *TermView) ScrollbarHit(x, y float32) bool {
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
func (tv *TermView) scrollbarDrag(y float32) {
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

func (tv *TermView) View(c *ui.Context) ui.Element {
	fn := func() { c.Invalidate() }
	tv.invalidate.Store(&fn)
	tv.Dark = c.Theme().Dark
	if tv.Surf == nil || tv.Exited.Load() {
		return ui.Box(c)
	}
	// The macOS keyboard contract: only committed text reaches the pty.
	// The OSC 8 open queued by the click is handed over on this frame.
	tv.RunsMu.Lock()
	pending := tv.PendingLink
	tv.PendingLink = ""
	tv.RunsMu.Unlock()
	if pending != "" && tv.chrome.OpenURL != nil {
		tv.chrome.OpenURL(pending)
	}
	// The canvas fills the card to its edges; bottom corners follow the
	// card's arc while the top stays square against the head hairline.
	canvasR := tv.chrome.BlockRadius - tv.chrome.HairlineW
	if tv.canvasRadius >= 0 {
		canvasR = tv.canvasRadius
	}
	e := ui.Box(c).Direction(ui.LeftToRight).Focusable().FocusRing(false).Clip().
		Radius(0, 0, canvasR, canvasR).
		Label("Terminal").
		Background(tv.Theme.BG).
		HandleInput(tv.Input).
		Bind(&tv.Self).
		TextCaret(tv.caretRect()).InputMethod(true).
		PopoverMenu(tv.contextMenu).
		Draw(tv.draw)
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
	// Closing the search bar unmounts its input, so the canvas must claim
	// the keyboard back explicitly or every keystroke would be dropped.
	if tv.takeCanvasFocus() {
		e.Focus()
	}
	// A focus change arms the DEC 1004 report and rides ptyWrite.
	if f := e.Focused(); f != tv.focused {
		tv.focused = f
		if tv.Surf != nil {
			if seq := tv.Surf.FocusReport(f); len(seq) > 0 {
				tv.ptyWrite(seq)
			}
		}
	}
	// The drop lane: a hover ring in the draw pass, drops via handleDrop.
	over := e.FileDragOver()
	if over != tv.dndHovered {
		tv.dndHovered = over
		if !over {
			tv.oscMu.Lock()
			registered := tv.dndRegistered
			tv.oscMu.Unlock()
			if registered {
				tv.Surf.DndLeave()
			}
		} else {
			tv.Surf.DndDragMove(0, 0, 1 /* copy */, []string{"text/uri-list", "text/plain"})
			tv.scheduleRepaint()
		}
	}
	if files := e.DroppedFiles(); len(files) > 0 {
		tv.handleDrop(files)
	}
	// The BEL flash and focus share one border slot.
	if tv.BellActive() {
		e.BorderWidth(tv.chrome.HairlineW).BorderColor(tv.chrome.AccentBorder)
	} else if tv.focused {
		e.BorderWidth(tv.chrome.HairlineW).BorderColor(tv.chrome.HairlineStrong)
	}
	if f := e.Focused(); f != tv.focusLogged {
		tv.focusLogged = f
		debugLog("term canvas focus -> %v", f)
	}
	if tv.SearchOpenNow() && tv.SearchEdit != tv.LastSeenEdit {
		tv.LastSeenEdit = tv.SearchEdit
		tv.searchSchedule()
	}
	return e
}

// measureOnce derives the monospace cell size at the window's scale.
// caretRect anchors platform text input to the cursor cell.
func (tv *TermView) caretRect() ui.Rect {
	if !tv.curSeen {
		return ui.Rect{}
	}
	return ui.Rect{X: float32(tv.curCol) * tv.curW,
		Y: float32(tv.curLine) * tv.curH,
		W: tv.curW, H: tv.curH}
}

func (tv *TermView) MeasureOnce(scale float32) {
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
func (tv *TermView) fontFace() string {
	if tv.FontFamily != "" {
		return tv.FontFamily
	}
	return "monospace"
}

// fontFeatures answers the ligature feature string.
func (tv *TermView) fontFeatures() string {
	if tv.Ligatures {
		return "liga,calt"
	}
	return ""
}

// FontFor is the run's shaped face with bold and italic applied.
func (tv *TermView) FontFor(run Run) ui.Font {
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
func (tv *TermView) draw(p *ui.Painter, r ui.Rect) {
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
	overlays := OverlayRects(rs.Overlays(), off, lines, r, tv.CellDipW, tv.CellDipH)
	// Kitty U=1 virtual placements resolve per frame into image slices.
	if vPlaces, vImages := rs.VirtualPlacements(), rs.VirtualImages(); len(vPlaces) > 0 && len(vImages) > 0 {
		overlays = append(overlays, KittyVirtualDraws(vPlaces, vImages, rs.Cell, lines, cols, r, tv.CellDipW, tv.CellDipH)...)
		SortOverlays(overlays)
	}
	if debugLogWanted() && len(rs.Overlays()) > 0 {
		debugLog("draw overlay feed: n=%d off=%v lines=%d r=%v cell=%v/%v rows=%d", len(rs.Overlays()), off, lines, r, tv.CellDipW, tv.CellDipH, rows)
	}
	if len(overlays) > 0 {
		DrawOverlayTier(p, overlays, graphics.ImageLayerBelowBackground, -1, r, tv.CellDipH)
	}
	for line := range lines {
		row := rs.Row(line)
		bundle := tv.runs[line]
		if bundle.row == nil || !sameRow(bundle.row, row) || rs.RowDirty(line) {
			bundle.row = row
			bundle.runs, bundle.decor, bundle.sprite = BuildRuns(tv, row, rs)
			tv.runs[line] = bundle
		}
		runs := bundle.runs
		y := r.Y + float32(line)*tv.CellDipH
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
		// The search wash sits under the glyphs: it tints the cell
		// background, never the text.
		if searchHits != nil {
			for _, hit := range searchHits[line] {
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
		// The OSC 8 underline: one accent hairline per hyperlink run.
		for _, run := range runs {
			if !run.HL || run.C1 <= run.C0 {
				continue
			}
			p.Fill(ui.Rect{X: r.X + float32(run.C0)*tv.CellDipW,
				Y: y + tv.CellDipH - linkHairline(tv),
				W: float32(min(run.C1, cols)-run.C0) * tv.CellDipW,
				H: linkHairline(tv)}, tv.chrome.Accent, 0)
		}
		// The plain-text hover face: a solid strip in the cells' own ink.
		if tv.HoverLine == line && tv.HoverC1 > tv.HoverC0 {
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
	}
	rs.ResetDirty()

	// Selection and the cursor wash paint over the grid; the search fill
	// sat under the glyphs as a cell background.
	tv.paintCursor(p, rs, lines, r)
	tv.paintSelection(p, rs, lines, r)

	// The above-text overlay tier is one whole-viewport pass after the cursor.
	DrawOverlayTier(p, overlays, graphics.ImageLayerAboveText, -1, r, tv.CellDipH)
	tv.paintScrollbar(p, r)
	// The drag-over ring uses geometry-free fills so the canvas never
	// resizes.
	if tv.dndHovered {
		edge := float32(2)
		a := tv.chrome.AccentBorder
		box := ui.Rect{X: r.X + 1, Y: r.Y + 1, W: r.W - 2, H: r.H - 2}
		p.Fill(ui.Rect{X: box.X, Y: box.Y, W: box.W, H: edge}, a, 0)
		p.Fill(ui.Rect{X: box.X, Y: box.Y + box.H - edge, W: box.W, H: edge}, a, 0)
		p.Fill(ui.Rect{X: box.X, Y: box.Y, W: edge, H: box.H}, a, 0)
		p.Fill(ui.Rect{X: box.X + box.W - edge, Y: box.Y, W: edge, H: box.H}, a, 0)
	}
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
func (tv *TermView) paintSelection(p *ui.Painter, rs *vt.RenderState, lines int, r ui.Rect) {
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
func (tv *TermView) paintCursor(p *ui.Painter, rs *vt.RenderState, lines int, r ui.Rect) {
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
				p.After(time.Duration(1060-ms) * time.Millisecond) // the off flip
			} else {
				p.After(time.Duration(530-ms) * time.Millisecond) // the on flip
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
	// The caret cell, read next frame by TextCaret.
	tv.curCol, tv.curLine, tv.curW, tv.curH = cc, cl, cw, ch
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
func (tv *TermView) drawTextBlocks(p *ui.Painter, row []grid.RenderCell, y float32, r ui.Rect, rs *vt.RenderState) {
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
func (tv *TermView) ResolveCellFg(cell grid.RenderCell, rs *vt.RenderState) ui.Color {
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
func (tv *TermView) GridText() string {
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
