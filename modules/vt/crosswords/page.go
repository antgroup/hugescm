package crosswords

import (
	"slices"

	"github.com/antgroup/hugescm/modules/vt/grid"
	"github.com/antgroup/hugescm/modules/vt/parser"
)

// page.go is the parked-screen ingress: pageState isolates the structural state a
// page-addressed write must not borrow from (or leak into) the visible screen.

// pageState is the per-page slice of terminal state; ownership (maps/slices) moves with it.
type pageState struct {
	mode                      Mode
	scrollStart, scrollEnd    grid.Line
	marginLeft, marginRightEx grid.Column
	tabs                      tabStops
	charsets                  [4]StandardCharset
	activeCharset             CharsetIndex
	singleShift               int8
	savedPrivate              map[uint16]bool
	protectedMode             protectedModeClass
	conformanceLevel          uint16
	conformanceC1On           bool
	statusDisplay             uint16
	statusLineType            uint16
	attrChangeExtent          uint16
	linesPerPage              uint16
	linesPerScreen            uint16
	xtChecksumFlags           xtChecksumFlags
	xtChecksumReport          bool
	keyboardModeStack         [keyboardModeStackMaxDepth]uint8
	keyboardModeIdx           int
	modifyOtherKeys           uint8
	osc133                    osc133Flow
	osc133Redraw              promptRedrawMode
	pendingCommand            string
	sync                      syncState
	cursorShape               CursorShape
	precedingChar             rune
	pendingPrepend            []rune
	apcBuf, sosBuf, pmBuf     []byte
	sixel                     *sixelParser
	decrqssActive             bool
	decrqssBody               []byte
	xtgettcapActive           bool
	xtgettcapBody             []byte
}

// defaultPageState is a fresh screen's structural state.
func defaultPageState(rows, cols int, cursorShape CursorShape) pageState {
	return pageState{
		mode:          ModeDefault,
		scrollEnd:     grid.Line(rows),
		marginRightEx: grid.Column(cols),
		tabs:          newTabStops(cols),
		charsets:      [4]StandardCharset{StdAscii, StdAscii, StdAscii, StdAscii},
		activeCharset: CharsetG0,
		singleShift:   ssNone,
		cursorShape:   cursorShape,
		osc133:        osc133Flow{kind: osc133Output},
		osc133Redraw:  promptRedrawTrue,
		protectedMode: protectedModeOff,
	}
}

// ActivePage returns the visible page: main, the VT alternate, or an API screen buffer.
func (t *Crosswords) ActivePage() grid.Page { return t.activePage }

// PageGrid returns the addressed page's grid; an unknown page falls back to main.
func (t *Crosswords) PageGrid(page grid.Page) *grid.Grid {
	switch page {
	case grid.PageMain:
		return t.mainGrid
	case grid.PageAlt:
		return t.inactiveGrid
	}
	if g := t.extraPages[page]; g != nil {
		return g
	}
	return t.mainGrid
}

// Pages returns every live page id, primary and alternate first.
func (t *Crosswords) Pages() []grid.Page {
	out := make([]grid.Page, 0, 2+len(t.extraPages))
	out = append(out, grid.PageMain, grid.PageAlt)
	for page := range t.extraPages {
		out = append(out, page)
	}
	slices.Sort(out)
	return out
}

// MaxHistorySize returns the largest history length across live pages.
func (t *Crosswords) MaxHistorySize() int {
	h := t.mainGrid.HistorySize()
	if x := t.inactiveGrid.HistorySize(); x > h {
		h = x
	}
	for _, g := range t.extraPages {
		if x := g.HistorySize(); x > h {
			h = x
		}
	}
	return h
}

// TrimHistoryTo drops oldest history beyond limit on every page, preserving configured caps.
func (t *Crosswords) TrimHistoryTo(limit int) {
	if limit < 0 {
		limit = 0
	}
	t.mainGrid.TrimHistoryTo(limit)
	t.inactiveGrid.TrimHistoryTo(limit)
	for _, g := range t.extraPages {
		g.TrimHistoryTo(limit)
	}
}

// NewPage allocates a parked console screen buffer at the active page's size.
func (t *Crosswords) NewPage() (grid.Page, bool) {
	if t.nextPage < 2 {
		t.nextPage = 2
	}
	for t.nextPage < 256 {
		page := grid.Page(t.nextPage)
		t.nextPage++
		if _, ok := t.extraPages[page]; ok {
			continue
		}
		if t.extraPages == nil {
			t.extraPages = make(map[grid.Page]*grid.Grid)
		}
		t.extraPages[page] = grid.New(t.grid.ScreenLines(), t.grid.Columns(), 0)
		return page, true
	}
	return grid.PageMain, false
}

// ClosePage drops a parked API page; main, the VT alternate, and the active page are not closable.
func (t *Crosswords) ClosePage(page grid.Page) bool {
	if page == grid.PageMain || page == grid.PageAlt || page == t.activePage {
		return false
	}
	if _, ok := t.extraPages[page]; !ok {
		return false
	}
	delete(t.extraPages, page)
	delete(t.pageStates, page)
	delete(t.pageParsers, page)
	return true
}

// ActivatePage makes page visible; the caller repaints because the whole screen changes.
func (t *Crosswords) ActivatePage(page grid.Page) bool {
	if page != grid.PageMain && page != grid.PageAlt {
		if _, ok := t.extraPages[page]; !ok {
			return false
		}
	}
	if page == t.activePage {
		return true
	}
	t.switchPageStateful(page)
	t.markFullyDamaged()
	return true
}

// switchVT moves between the two VT screens: the live structural state carries over (alt inherits
// DECAWM on entry and hands its last value back on exit); the leaving screen is archived.
func (t *Crosswords) switchVT(page grid.Page) {
	from := t.activePage
	t.pageStates[from] = t.savePageState()
	t.activePage = page
	t.grid = t.PageGrid(page)
	t.setAltMode()
}

// switchPageStateful installs page's archived structural state (console buffer activation).
func (t *Crosswords) switchPageStateful(page grid.Page) {
	from := t.activePage
	t.pageStates[from] = t.savePageState()
	switch {
	case isAPIPage(page) && !isAPIPage(from):
		stash := t.graphicsScreen
		t.apiGraphics = &stash
		t.apiGraphicsPage = from
		t.graphicsScreen = graphicsScreen{}
	case !isAPIPage(page) && isAPIPage(from) && t.apiGraphics != nil:
		saved := *t.apiGraphics
		t.apiGraphics = nil
		if t.apiGraphicsPage == page {
			t.graphicsScreen = saved
		} else {
			// The target's graphics live in the parked slot; the stashed screen takes that slot.
			t.graphicsScreen, t.inactiveGraphicsScreen = t.inactiveGraphicsScreen, saved
		}
	}
	t.activePage = page
	t.grid = t.PageGrid(page)
	st, ok := t.pageStates[page]
	if !ok {
		st = defaultPageState(t.grid.ScreenLines(), t.grid.Columns(), t.defaultCursorShape)
	}
	t.loadPageState(st)
	t.setAltMode()
	if isAPIPage(page) {
		t.selection = nil
	}
}

// setAltMode keeps the model-internal alt bit in step with the visible page.
func (t *Crosswords) setAltMode() {
	if t.activePage == grid.PageAlt {
		t.mode |= ModeAltScreen
		return
	}
	t.mode &^= ModeAltScreen
}

// isAPIPage reports a console API screen buffer (not main and not the VT alternate).
func isAPIPage(page grid.Page) bool { return page != grid.PageMain && page != grid.PageAlt }

// graphicsDisabled reports a write that must not reach the graphics ledger (parked page or console buffer).
func (t *Crosswords) graphicsDisabled() bool { return t.applyingParked || isAPIPage(t.activePage) }

// parkedGraphicsPage names the VT screen whose graphics live in inactiveGraphicsScreen.
func (t *Crosswords) parkedGraphicsPage() grid.Page {
	origin := t.activePage
	if isAPIPage(origin) && t.apiGraphics != nil {
		origin = t.apiGraphicsPage
	}
	if origin == grid.PageAlt {
		return grid.PageMain
	}
	return grid.PageAlt
}

// MoveRectTo copies src to dst on page, then fills fill with fillCell; cells move losslessly.
func (t *Crosswords) moveRectTo(page grid.Page, src, dst, fill grid.Rect, fillCell grid.Cell) {
	t.PageGrid(page).MoveRect(src, dst, fill, fillCell)
}

// ApplyVTTo feeds b to page through the terminal parser; the visible screen is untouched when page is parked.
func (t *Crosswords) ApplyVTTo(page grid.Page, b []byte) {
	if len(b) == 0 {
		return
	}
	if t.activePage == page {
		t.Advance(b)
		return
	}
	t.applyToPage(page, b)
}

// applyToPage installs the parked page and its structural state, parses, then restores the visible side.
func (t *Crosswords) applyToPage(page grid.Page, b []byte) {
	old := t.activePage
	t.pageStates[old] = t.savePageState()
	t.activePage = page
	t.grid = t.PageGrid(page)
	st, ok := t.pageStates[page]
	if !ok {
		st = defaultPageState(t.grid.ScreenLines(), t.grid.Columns(), t.defaultCursorShape)
	}
	t.loadPageState(st)
	t.setAltMode()
	if t.pageParsers == nil {
		t.pageParsers = make(map[grid.Page]*parser.Parser)
	}
	p := t.pageParsers[page]
	if p == nil {
		p = parser.New()
		t.pageParsers[page] = p
	}
	t.applyingParked = true
	p.Advance(t, b)
	t.applyingParked = false
	t.pageStates[page] = t.savePageState()
	t.activePage = old
	t.grid = t.PageGrid(old)
	t.loadPageState(t.pageStates[old])
	t.setAltMode()
}

// savePageState snapshots the page-scoped fields; the model-internal alt bit stays with the visible side.
func (t *Crosswords) savePageState() pageState {
	return pageState{
		mode:              t.mode &^ ModeAltScreen,
		scrollStart:       t.scrollStart,
		scrollEnd:         t.scrollEnd,
		marginLeft:        t.marginLeft,
		marginRightEx:     t.marginRightEx,
		tabs:              t.tabs,
		charsets:          t.charsets,
		activeCharset:     t.activeCharset,
		singleShift:       t.singleShift,
		savedPrivate:      t.savedPrivate,
		protectedMode:     t.protectedMode,
		conformanceLevel:  t.conformanceLevel,
		conformanceC1On:   t.conformanceC1On,
		statusDisplay:     t.statusDisplay,
		statusLineType:    t.statusLineType,
		attrChangeExtent:  t.attrChangeExtent,
		linesPerPage:      t.linesPerPage,
		linesPerScreen:    t.linesPerScreen,
		xtChecksumFlags:   t.xtChecksumFlags,
		xtChecksumReport:  t.xtChecksumReport,
		keyboardModeStack: t.keyboardModeStack,
		keyboardModeIdx:   t.keyboardModeIdx,
		modifyOtherKeys:   t.modifyOtherKeys,
		osc133:            t.osc133,
		osc133Redraw:      t.osc133Redraw,
		pendingCommand:    t.pendingCommand,
		sync:              t.sync,
		cursorShape:       t.cursorShape,
		precedingChar:     t.precedingChar,
		pendingPrepend:    append([]rune(nil), t.pendingPrepend...),
		apcBuf:            t.apcBuf,
		sosBuf:            t.sosBuf,
		pmBuf:             t.pmBuf,
		sixel:             t.sixel,
		decrqssActive:     t.decrqssActive,
		decrqssBody:       t.decrqssBody,
		xtgettcapActive:   t.xtgettcapActive,
		xtgettcapBody:     t.xtgettcapBody,
	}
}

// loadPageState installs p, keeping the model-internal alt bit that names the visible screen.
func (t *Crosswords) loadPageState(p pageState) {
	t.mode = (p.mode &^ ModeAltScreen) | (t.mode & ModeAltScreen)
	t.scrollStart, t.scrollEnd = p.scrollStart, p.scrollEnd
	t.marginLeft, t.marginRightEx = p.marginLeft, p.marginRightEx
	t.tabs = p.tabs
	t.charsets = p.charsets
	t.activeCharset = p.activeCharset
	t.singleShift = p.singleShift
	t.savedPrivate = p.savedPrivate
	t.protectedMode = p.protectedMode
	t.conformanceLevel = p.conformanceLevel
	t.conformanceC1On = p.conformanceC1On
	t.statusDisplay = p.statusDisplay
	t.statusLineType = p.statusLineType
	t.attrChangeExtent = p.attrChangeExtent
	t.linesPerPage = p.linesPerPage
	t.linesPerScreen = p.linesPerScreen
	t.xtChecksumFlags = p.xtChecksumFlags
	t.xtChecksumReport = p.xtChecksumReport
	t.keyboardModeStack = p.keyboardModeStack
	t.keyboardModeIdx = p.keyboardModeIdx
	t.modifyOtherKeys = p.modifyOtherKeys
	t.osc133 = p.osc133
	t.osc133Redraw = p.osc133Redraw
	t.pendingCommand = p.pendingCommand
	t.sync = p.sync
	t.cursorShape = p.cursorShape
	t.precedingChar = p.precedingChar
	t.pendingPrepend = append(t.pendingPrepend[:0], p.pendingPrepend...)
	t.apcBuf = p.apcBuf
	t.sosBuf = p.sosBuf
	t.pmBuf = p.pmBuf
	t.sixel = p.sixel
	t.decrqssActive = p.decrqssActive
	t.decrqssBody = p.decrqssBody
	t.xtgettcapActive = p.xtgettcapActive
	t.xtgettcapBody = p.xtgettcapBody
	// A page parked across a resize carries the old geometry; clamp it to the current grid.
	cols, rows := t.grid.Columns(), t.grid.ScreenLines()
	if int(t.marginRightEx) > cols {
		t.marginRightEx = grid.Column(cols)
	}
	if int(t.marginLeft) > cols {
		t.marginLeft = 0
	}
	if int(t.scrollEnd) > rows {
		t.scrollEnd = grid.Line(rows)
	}
	if int(t.scrollStart) >= rows {
		t.scrollStart = 0
	}
}

// resetPage is RIS scoped to the page being applied: the parked grid and its page state reset, the visible side does not.
func (t *Crosswords) resetPage() {
	t.cursorShape = t.defaultCursorShape
	t.grid.Reset()
	t.scrollStart, t.scrollEnd = 0, grid.Line(t.grid.ScreenLines())
	t.resetLeftRightMargins()
	t.tabs = newTabStops(t.grid.Columns())
	t.charsets = [4]StandardCharset{StdAscii, StdAscii, StdAscii, StdAscii}
	t.activeCharset = CharsetG0
	t.singleShift = ssNone
	t.mode = ModeDefault | (t.mode & ModeAltScreen)
	t.savedPrivate = nil
	t.protectedMode = protectedModeOff
	t.xtChecksumFlags = t.xtChecksumFlagsDefault
	t.resetQueryState()
	t.osc133 = osc133Flow{kind: osc133Output}
	t.osc133Redraw = promptRedrawTrue
	t.pendingCommand = ""
	t.keyboardModeStack = [keyboardModeStackMaxDepth]uint8{}
	t.keyboardModeIdx = 0
	t.modifyOtherKeys = 0
	t.pointers = nil
	t.markFullyDamaged()
}
