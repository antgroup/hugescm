package vt

import (
	"github.com/antgroup/hugescm/modules/vt/console"
	"github.com/antgroup/hugescm/modules/vt/grid"
)

// console_read.go is the console read face over the single terminal model:
// ApplyVT/ApplyVTTo are the write entries, Reader the Win32 projection.

// ApplyVT feeds bytes synchronously into the shared model (the read face sees them when it returns).
func (s *Surface) ApplyVT(b []byte) { s.Inject(b) }

// ApplyVTTo feeds bytes to one page without changing which page is visible.
func (s *Surface) ApplyVTTo(page console.Page, b []byte) {
	if len(b) == 0 {
		return
	}
	if s.reent.detect("ApplyVTTo") {
		return
	}
	for len(b) > 0 {
		n := min(len(b), injectChunkCap)
		chunk := b[:n]
		s.lockedAdvanceReplies(func() {
			s.term.ApplyVTTo(page, chunk)
		})
		b = b[n:]
	}
	s.delegate.Wakeup(s.id)
}

// Reader projects the surface onto the Win32 console read face; defaultAttr is the SGR-0 legacy target.
func (s *Surface) Reader(defaultAttr console.Attr) console.Reader {
	return &surfaceReader{s: s, defaultAttr: defaultAttr}
}

// RenderVT serializes a page rect as explicit VT; the caller emits it to remote consumers.
func (s *Surface) RenderVT(page console.Page, rect console.Rect, defaultAttr console.Attr) []byte {
	if s.reent.detect("RenderVT") {
		return nil
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	g := s.pageGridLocked(page)
	origin := s.pageWindowOriginLocked(page)
	rect.Top -= int16(origin)
	rect.Bottom -= int16(origin)
	if rect.Top < 0 {
		rect.Top = 0
	}
	if rect.Bottom >= int16(g.ScreenLines()) {
		rect.Bottom = int16(g.ScreenLines() - 1)
	}
	if rect.Top > rect.Bottom {
		return nil
	}
	return console.RenderRectAt(g, grid.Line(-int32(g.DisplayOffset())), rect, defaultAttr)
}

// pageGridLocked returns the addressed page's grid; the caller holds the lock.
func (s *Surface) pageGridLocked(page console.Page) *grid.Grid { return s.term.PageGrid(page) }

// pageBufferColsLocked reports the page's console buffer width (viewport width when unset).
func (s *Surface) pageBufferColsLocked(page console.Page) int {
	g := s.pageGridLocked(page)
	if p, ok := s.console[page]; ok && p.cols > g.Columns() {
		return p.cols
	}
	return g.Columns()
}

// pageBufferLinesLocked reports the page's console buffer height (viewport height when unset).
func (s *Surface) pageBufferLinesLocked(page console.Page) int {
	g := s.pageGridLocked(page)
	if p, ok := s.console[page]; ok && p.lines > g.ScreenLines() {
		return p.lines
	}
	return g.ScreenLines()
}

// pageWindowOriginLocked reports the buffer row shown at the top of the displayed window.
func (s *Surface) pageWindowOriginLocked(page console.Page) int {
	g := s.pageGridLocked(page)
	origin := s.pageOriginLocked(page) - g.DisplayOffset()
	if limit := s.pageBufferLinesLocked(page) - g.ScreenLines(); origin > limit {
		origin = limit
	}
	return max(origin, 0)
}

// pageOriginLocked reports the buffer row at the live viewport top.
func (s *Surface) pageOriginLocked(page console.Page) int {
	p, ok := s.console[page]
	if !ok {
		return 0
	}
	g := s.pageGridLocked(page)
	limit := p.lines - g.ScreenLines()
	if limit <= 0 {
		return 0
	}
	return min(max(g.ScrollCount()-p.base, 0), limit)
}

// surfaceReader locks per call, so the io-loop writer and the GPU reader stay ordered.
type surfaceReader struct {
	s           *Surface
	defaultAttr console.Attr
}

// ReadCells copies an inclusive console rect out of the visible page.
func (r *surfaceReader) ReadCells(rect console.Rect) []console.Cell {
	r.s.mu.Lock()
	defer r.s.mu.Unlock()
	return r.readCellsLocked(r.s.term.ActivePage(), rect)
}

// ReadCellsFrom copies an inclusive console rect out of the addressed page.
func (r *surfaceReader) ReadCellsFrom(page console.Page, rect console.Rect) []console.Cell {
	r.s.mu.Lock()
	defer r.s.mu.Unlock()
	return r.readCellsLocked(page, rect)
}

// readCellsLocked projects one page; the caller holds the lock.
func (r *surfaceReader) readCellsLocked(page console.Page, rect console.Rect) []console.Cell {
	g := r.s.pageGridLocked(page)
	return console.ReadCellsBuffer(g, r.s.pageOriginLocked(page), r.s.pageBufferLinesLocked(page), r.s.pageBufferColsLocked(page), rect, r.defaultAttr)
}

// BufferInfo projects size, cursor, viewport, pen, and alt state for the visible page.
func (r *surfaceReader) BufferInfo() console.Info {
	r.s.mu.Lock()
	defer r.s.mu.Unlock()
	return r.bufferInfoLocked(r.s.term.ActivePage())
}

// BufferInfoFor projects the addressed page.
func (r *surfaceReader) BufferInfoFor(page console.Page) console.Info {
	r.s.mu.Lock()
	defer r.s.mu.Unlock()
	return r.bufferInfoLocked(page)
}

// bufferInfoLocked projects one page; the caller holds the lock.
func (r *surfaceReader) bufferInfoLocked(page console.Page) console.Info {
	g := r.s.pageGridLocked(page)
	cols, rows := g.Columns(), g.ScreenLines()
	lines := r.s.pageBufferLinesLocked(page)
	width := r.s.pageBufferColsLocked(page)
	origin := r.s.pageOriginLocked(page)
	window := r.s.pageWindowOriginLocked(page)
	p := g.CursorPos()
	return console.Info{
		Size:         console.Coord{X: int16(width), Y: int16(lines)},
		Cursor:       console.Coord{X: int16(p.Col), Y: int16(int(p.Row) + origin)},
		WindowOrigin: console.Coord{Y: int16(window)},
		WindowSize:   console.Coord{X: int16(cols), Y: int16(rows)},
		Attributes:   console.ProjectAttr(g.PenStyle(), r.defaultAttr),
		Alt:          page != console.PageMain,
	}
}

// AltActive reports whether a non-primary page (VT alternate or API buffer) is visible.
func (r *surfaceReader) AltActive() bool { return r.ActivePage() != grid.PageMain }

// ActivePage names the visible page.
func (r *surfaceReader) ActivePage() console.Page {
	r.s.mu.Lock()
	defer r.s.mu.Unlock()
	return r.s.term.ActivePage()
}

// HistorySize reports the visible page's scrollback depth.
func (r *surfaceReader) HistorySize() int {
	r.s.mu.Lock()
	defer r.s.mu.Unlock()
	return r.s.term.Grid().HistorySize()
}

// HistoryRows snapshots the visible page's scrollback, oldest first.
func (r *surfaceReader) HistoryRows(limit int) []console.HistoryRow {
	r.s.mu.Lock()
	defer r.s.mu.Unlock()
	g := r.s.term.Grid()
	n := g.HistorySize()
	if n <= 0 {
		return nil
	}
	start := 0
	if limit > 0 && n > limit {
		start = n - limit
	}
	top := g.TopmostLine()
	out := make([]console.HistoryRow, 0, n-start)
	for i := start; i < n; i++ {
		line := top + grid.Line(int32(i))
		flags, exitCode := g.RowLineMeta(line)
		out = append(out, console.HistoryRow{
			Cells:    console.ReadHistoryRow(g, line, r.defaultAttr),
			Flags:    flags,
			ExitCode: exitCode,
		})
	}
	return out
}
