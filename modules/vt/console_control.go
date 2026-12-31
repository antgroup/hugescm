package vt

import (
	"github.com/antgroup/hugescm/modules/vt/console"
	"github.com/antgroup/hugescm/modules/vt/grid"
)

// console_control.go bundles the roles the console driver needs over one Surface:
// the synchronous write entry, the Win32 read projection, and structural control.

var _ console.Model = (*Surface)(nil)

// Controller exposes buffer/viewport structure changes; defaultAttr is the SGR-0 legacy target.
func (s *Surface) Controller(defaultAttr console.Attr) console.Controller {
	return surfaceController{s: s, defaultAttr: defaultAttr}
}

// surfaceController adapts the Surface's host-facing primitives to console.Controller.
type surfaceController struct {
	s           *Surface
	defaultAttr console.Attr
}

// ResizeWindow changes the terminal window size; buffer extents are untouched.
func (c surfaceController) ResizeWindow(cols, rows int) {
	cols, rows = min(max(cols, 1), 0xffff), min(max(rows, 1), 0xffff)
	if c.s.reent.detect("ResizeWindow") {
		return
	}
	var report []byte
	func() {
		c.s.mu.Lock()
		defer c.s.mu.Unlock()
		oldRows := c.s.term.Grid().ScreenLines()
		report = c.s.resizeLocked(uint16(cols), uint16(rows), 0, 0)
		delta := c.s.term.Grid().ScreenLines() - oldRows
		for _, page := range c.s.term.Pages() {
			if delta != 0 {
				c.s.pageGridLocked(page).ReanchorBelow(delta)
			}
			if p, ok := c.s.console[page]; ok {
				g := c.s.pageGridLocked(page)
				keep := p.lines - g.ScreenLines() - c.s.pageOriginLocked(page)
				g.DropBelow(max(keep, 0))
			}
		}
	}()
	if len(report) > 0 {
		_, _ = c.s.out.Write(report)
	}
	c.s.delegate.Wakeup(c.s.id)
}

// CreatePage allocates a parked console screen buffer.
func (c surfaceController) CreatePage() (console.Page, bool) {
	c.s.mu.Lock()
	defer c.s.mu.Unlock()
	return c.s.term.NewPage()
}

// ClosePage drops a parked console screen buffer and its buffer metadata.
func (c surfaceController) ClosePage(page console.Page) bool {
	c.s.mu.Lock()
	defer c.s.mu.Unlock()
	delete(c.s.console, page)
	return c.s.term.ClosePage(page)
}

// ActivatePage makes a page visible; the host repaints because the whole screen changes.
func (c surfaceController) ActivatePage(page console.Page) bool {
	c.s.mu.Lock()
	ok := c.s.term.ActivatePage(page)
	c.s.mu.Unlock()
	if ok {
		c.s.delegate.Wakeup(c.s.id)
	}
	return ok
}

// SetBufferSize sets a page's console buffer extent; the window keeps its size.
func (c surfaceController) SetBufferSize(page console.Page, cols, rows int) {
	c.s.mu.Lock()
	defer c.s.mu.Unlock()
	g := c.s.pageGridLocked(page)
	lines := max(rows, g.ScreenLines())
	width := max(cols, g.Columns())
	// Buffer rows above the window live in grid history; the cap must retain the whole buffer.
	if g.MaxScrollLimit() < lines {
		g.UpdateHistory(lines)
	}
	meta, ok := c.s.console[page]
	if !ok {
		g.TrackScrollOrigin()
		meta.base = g.ScrollCount()
	}
	meta.lines, meta.cols = lines, width
	if c.s.console == nil {
		c.s.console = make(map[grid.Page]consolePage)
	}
	c.s.console[page] = meta
	g.DropRightFrom(width)
	keep := lines - g.ScreenLines() - c.s.pageOriginLocked(page)
	g.DropBelow(max(keep, 0))
}

// SetWindowOrigin scrolls the displayed window to buffer row y; a window below the live one
// scrolls the buffer content up so the window follows, matching console ScrollPosition.
func (c surfaceController) SetWindowOrigin(page console.Page, y int) {
	c.s.mu.Lock()
	g := c.s.pageGridLocked(page)
	lines := g.ScreenLines()
	if p, ok := c.s.console[page]; ok {
		lines = p.lines
	}
	y = min(max(y, 0), max(lines-g.ScreenLines(), 0))
	live := c.s.pageOriginLocked(page)
	switch {
	case y < live:
		g.SetDisplayOffset(live - y)
	case y > live:
		g.SetDisplayOffset(0)
		// Scroll in viewport-sized chunks: larger single scrolls clear archived rows.
		for delta := y - live; delta > 0; {
			n := min(delta, g.ScreenLines())
			g.ScrollUp(0, grid.Line(g.ScreenLines()), n)
			delta -= n
		}
	default:
		g.SetDisplayOffset(0)
	}
	c.s.mu.Unlock()
	c.s.delegate.Wakeup(c.s.id)
}

// SetDisplayOffset scrolls the view into history (0 = live screen, clamped).
func (c surfaceController) SetDisplayOffset(lines int) { c.s.ScrollToOffset(lines) }

// MoveRect moves cells within one page, then fills with cell; it returns the touched buffer rect.
func (c surfaceController) MoveRect(page console.Page, src, dst, fill console.Rect, cell console.Cell) console.Rect {
	var touched console.Rect
	c.mutatePage(page, func(v grid.BufferView) {
		attr := cell.Attr &^ (console.CommonLvbLeadingByte | console.CommonLvbTrailingByte)
		fillCell := grid.MakeCell(rune(cell.Rune), v.StyleAlloc(console.StyleOf(attr, c.defaultAttr)), 0, 0, grid.WideNarrow)
		touched = v.MoveRect(src, dst, fill, fillCell)
	})
	return touched
}

// WriteCells writes a row-major legacy cell block from start.
func (c surfaceController) WriteCells(page console.Page, start console.Coord, cells []console.Cell, cols int) console.Rect {
	var touched console.Rect
	if cols <= 0 || len(cells) == 0 {
		return touched
	}
	c.mutatePage(page, func(v grid.BufferView) {
		minX, maxX, minY, maxY := v.Columns(), -1, v.Lines(), -1
		for i, cell := range cells {
			x := int(start.X) + i%cols
			y := int(start.Y) + i/cols
			attr := cell.Attr &^ (console.CommonLvbLeadingByte | console.CommonLvbTrailingByte)
			wide := grid.WideNarrow
			switch {
			case cell.Attr&console.CommonLvbTrailingByte != 0:
				wide = grid.WideSpacer
			case cell.Attr&console.CommonLvbLeadingByte != 0:
				wide = grid.WideWide
			}
			id := v.StyleAlloc(console.StyleOf(attr, c.defaultAttr))
			if !v.PutCell(x, y, grid.MakeCell(rune(cell.Rune), id, 0, 0, wide)) {
				continue
			}
			minX, maxX = min(minX, x), max(maxX, x)
			minY, maxY = min(minY, y), max(maxY, y)
		}
		if maxX >= minX {
			touched = console.Rect{Left: int16(minX), Top: int16(minY), Right: int16(maxX), Bottom: int16(maxY)}
		}
	})
	return touched
}

// SetAttrRect rewrites legacy attributes; it returns the clipped buffer rect.
func (c surfaceController) SetAttrRect(page console.Page, rect console.Rect, attr console.Attr) console.Rect {
	var touched console.Rect
	c.mutatePage(page, func(v grid.BufferView) {
		touched = v.SetStyleRect(rect, console.StyleOf(attr&^(console.CommonLvbLeadingByte|console.CommonLvbTrailingByte), c.defaultAttr))
	})
	return touched
}

// WriteChars writes chars linearly, preserving destination styles; it returns the touched rect and count.
func (c surfaceController) WriteChars(page console.Page, start console.Coord, chars []rune, widths []uint8) (console.Rect, int) {
	var touched console.Rect
	written := 0
	c.mutatePage(page, func(v grid.BufferView) {
		touched, written = v.WriteChars(int(start.X), int(start.Y), chars, widths)
	})
	return touched, written
}

// FillChars writes ch n times from start, preserving destination styles; it returns the touched rect and count.
func (c surfaceController) FillChars(page console.Page, start console.Coord, ch rune, width, n int) (console.Rect, int) {
	var touched console.Rect
	written := 0
	c.mutatePage(page, func(v grid.BufferView) {
		touched, written = v.FillChars(int(start.X), int(start.Y), ch, width, n)
	})
	return touched, written
}

// mutatePage runs fn against the addressed page's console buffer under the surface lock.
func (c surfaceController) mutatePage(page console.Page, fn func(grid.BufferView)) {
	c.s.mu.Lock()
	g := c.s.pageGridLocked(page)
	v := g.Buffer(c.s.pageOriginLocked(page), c.s.pageBufferLinesLocked(page)).BufferWidth(c.s.pageBufferColsLocked(page))
	fn(v)
	c.s.mu.Unlock()
	c.s.delegate.Wakeup(c.s.id)
}
