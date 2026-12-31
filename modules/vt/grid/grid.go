package grid

import "slices"

// Grid: screen buffer = Storage ring + viewport + scrollback + cursor state.
type Grid struct {
	raw *Storage

	columns int
	lines   int

	// extras: Grid-owned CellExtra slot table; Cell.Extras ids resolve here.
	extras ExtrasTable

	// styles is the Grid-owned interned-Style slot table (0 = default).
	styles StyleTable
	// styleLive is the reused mark bitmap for style sweeps.
	styleLive []bool

	// displayOffset is the scroll-back-into-history offset (0 = bottom).
	displayOffset int

	// below holds console buffer rows written below the viewport, keyed by line+belowShift.
	below map[int]*RowBuf
	// belowShift counts rows promoted into the viewport so keys need no rekeying.
	belowShift int
	// right holds console buffer cells beyond the viewport width, keyed by line and column.
	right map[rightKey]Cell
	// scrollCount counts full-window scroll positions since tracking began (console buffer origin).
	scrollCount int
	// scrollOrigin keeps scrollCount live; only console buffer pages need it.
	scrollOrigin bool

	// maxScrollLimit is the configured scrollback cap (history lines).
	maxScrollLimit int

	// totalLinesScrolled: stable absolute row space image anchors ride in.
	totalLinesScrolled uint64

	// rowMoveGen bumps on every row surgery; the search hit table rides it.
	rowMoveGen uint64
	// promptGen bumps when prompt/command metadata changes; render
	// snapshots use it to refresh their sticky-command cache.
	promptGen uint64

	// Cursor seam (see struct doc).
	cursorTemplate Cell
	cursorPos      Pos
	// cursorShouldWrap parks at last col; next print wraps if LINE_WRAP on.
	cursorShouldWrap    bool
	savedCursorTemplate Cell
	savedCursorPos      Pos
	// savedCursorShouldWrap is the DECSC save slot for cursorShouldWrap.
	savedCursorShouldWrap bool
	// savedCursorOrigin is the DECSC save slot for origin mode (restored by DECRC).
	savedCursorOrigin bool
	// penStyle/penDirty are the lazy pen: interning defers to SyncPenStyle.
	penStyle Style
	penDirty bool
	// savedCursorPenStyle/savedCursorPenDirty ride the DECSC/DECRC save slot.
	savedCursorPenStyle Style
	savedCursorPenDirty bool

	// trackReflowRemap gates whether the column reflow records a row remap.
	trackReflowRemap bool
	// reflowRemap holds the last column reflow's row remap (nil if none).
	reflowRemap *ReflowRemap
}

// ReflowRemap: last reflow's row remap, nil if none; image-anchor input.
func (g *Grid) ReflowRemap() *ReflowRemap { return g.reflowRemap }

// SetTrackReflowRemap arms remap tracking for ONE resize; disarm on use.
func (g *Grid) SetTrackReflowRemap(track bool) { g.trackReflowRemap = track }

// New builds a Grid of lines×columns with the given scrollback cap.
func New(lines, columns, maxScrollLimit int) *Grid {
	lines = max(lines, 0)
	return &Grid{
		raw:            NewStorage(lines, columns),
		maxScrollLimit: maxScrollLimit,
		lines:          lines,
		columns:        columns,
	}
}

// Raw: underlying ring storage for resize/reflow and snapshots.
func (g *Grid) Raw() *Storage { return g.raw }

// CursorTemplate returns the cursor's reset-style template cell.
func (g *Grid) CursorTemplate() *Cell { return &g.cursorTemplate }

// SetCursorTemplate: replaces cursor template; SGR syncs via SyncPenStyle.
func (g *Grid) SetCursorTemplate(c Cell) { g.cursorTemplate = c }

// PenStyle returns the live SGR pen without touching the style table.
func (g *Grid) PenStyle() Style { return g.penStyle }

// PenStyleForUpdate exposes the live pen for in-place folding; call MarkPenDirty after.
func (g *Grid) PenStyleForUpdate() *Style { return &g.penStyle }

// MarkPenDirty records an in-place pen change for the next template sync.
func (g *Grid) MarkPenDirty() { g.penDirty = true }

// SetPenStyle records the live SGR state as a plain write, marked unsynced.
func (g *Grid) SetPenStyle(s Style) {
	g.penStyle = s
	g.penDirty = true
}

// SyncPenStyle interns pen into template at materialization points.
func (g *Grid) SyncPenStyle() {
	if g.penDirty {
		g.syncPenStyle()
	}
}

func (g *Grid) syncPenStyle() {
	id := uint32(0)
	if g.penStyle != (Style{}) {
		id = g.StyleAlloc(g.penStyle)
	}
	g.cursorTemplate = g.cursorTemplate.WithStyleID(id)
	g.penDirty = false
}

// StyleTableLen reports the live style slot count (diagnostics/tests).
func (g *Grid) StyleTableLen() int { return g.styles.Len() }

// CursorPos returns the cursor position.
func (g *Grid) CursorPos() Pos { return g.cursorPos }

// MaxScrollLimit returns the scrollback cap.
func (g *Grid) MaxScrollLimit() int { return g.maxScrollLimit }

// SavedCursorState returns the DECSC slot: position, pending wrap, origin, and saved SGR.
func (g *Grid) SavedCursorState() (Pos, bool, bool, Style) {
	return g.savedCursorPos, g.savedCursorShouldWrap, g.savedCursorOrigin, g.savedCursorPenStyle
}

// RestoreSavedCursor installs a DECSC slot (state restore); the template mirrors the saved SGR.
func (g *Grid) RestoreSavedCursor(pos Pos, shouldWrap, origin bool, style Style) {
	g.savedCursorPos = pos
	g.savedCursorShouldWrap = shouldWrap
	g.savedCursorOrigin = origin
	g.savedCursorPenStyle = style
	g.savedCursorPenDirty = false
	g.savedCursorTemplate = g.savedCursorTemplate.WithStyleID(g.StyleAlloc(style))
}

// LoadStyleTable installs a serialized style slot table (slot 0 = default).
func (g *Grid) LoadStyleTable(slots []Style) { g.styles.Load(slots) }

// LoadExtrasTable installs a serialized extras slot table (slot 0 = none).
func (g *Grid) LoadExtrasTable(slots []CellExtra) { g.extras.Load(slots) }

// SetCursorPos sets the cursor position.
func (g *Grid) SetCursorPos(p Pos) { g.cursorPos = p }

// CursorShouldWrap reports the pending end-of-line wrap flag.
func (g *Grid) CursorShouldWrap() bool { return g.cursorShouldWrap }

// SetCursorShouldWrap sets the pending end-of-line wrap flag.
func (g *Grid) SetCursorShouldWrap(on bool) { g.cursorShouldWrap = on }

// SavedCursorTemplate/Pos/SaveCursor/RestoreCursor: DECSC save slot.
func (g *Grid) SavedCursorTemplate() *Cell { return &g.savedCursorTemplate }
func (g *Grid) SavedCursorPos() Pos        { return g.savedCursorPos }
func (g *Grid) SaveCursor(origin bool) {
	g.savedCursorTemplate = g.cursorTemplate
	g.savedCursorPos = g.cursorPos
	g.savedCursorShouldWrap = g.cursorShouldWrap
	g.savedCursorOrigin = origin
	g.savedCursorPenStyle = g.penStyle
	g.savedCursorPenDirty = g.penDirty
}

// RestoreCursor restores the cursor slot and returns the saved origin bit.
func (g *Grid) RestoreCursor() bool {
	g.cursorTemplate = g.savedCursorTemplate
	g.cursorPos = g.savedCursorPos
	g.cursorShouldWrap = g.savedCursorShouldWrap
	g.penStyle = g.savedCursorPenStyle
	g.penDirty = g.savedCursorPenDirty
	return g.savedCursorOrigin
}

// ResetSavedCursor zeroes the DECSC/DECRC slot (DECSTR clear).
func (g *Grid) ResetSavedCursor() {
	g.savedCursorTemplate = Cell(0)
	g.savedCursorPenStyle = Style{}
	g.savedCursorPenDirty = false
	g.savedCursorPos = Pos{}
	g.savedCursorShouldWrap = false
	g.savedCursorOrigin = false
}

// CursorCell returns cell under cursor for mutation; sets row occ/dirty; out-of-range returns nil.
func (g *Grid) CursorCell() *Cell {
	return g.raw.Row(g.cursorPos.Row).Mut(g.cursorPos.Col)
}

// Row returns the row at logical line L.
func (g *Grid) Row(l Line) RowRef { return g.raw.Row(l) }

// WriteASCIICells writes a short printable-ASCII run at (l, col) in one row lookup; false leaves the cells untouched when any target is not wide-narrow.
func (g *Grid) WriteASCIICells(l Line, col int, base Cell, src string) bool {
	if len(src) == 0 {
		return true
	}
	row := g.raw.Row(l)
	if col < 0 || len(src) > row.Len()-col {
		return false
	}
	seam := !row.Blank()
	seg := row.mutRange(col, col+len(src))
	if seam {
		for j := range seg {
			if seg[j].Wide() != WideNarrow {
				return false
			}
		}
	}
	for j := range len(src) {
		seg[j] = base | Cell(src[j])
	}
	return true
}

// TakeRowDirty reads and clears a row's dirty bit with its cell length in one storage lookup.
func (g *Grid) TakeRowDirty(l Line) (bool, int) { return g.raw.takeRowDirty(l) }

// TakeRowDirtyWarm is TakeRowDirty for a storage with no cold history pages.
func (g *Grid) TakeRowDirtyWarm(l Line) (bool, int) {
	idx := g.raw.computeIndex(l)
	if idx < 0 {
		return false, 0
	}
	return g.raw.takeRowDirtyAt(idx)
}

// HasColdPages reports whether encoded history pages remain unmaterialized.
func (g *Grid) HasColdPages() bool { return len(g.raw.cold) != 0 }

// RowLineMeta returns the console line flags and OSC 133;D exit code for a row.
func (g *Grid) RowLineMeta(l Line) (LineFlag, int) {
	row := g.raw.Row(l)
	if !row.Valid() || row.loc() == noRowLoc {
		return 0, 0
	}
	e := g.raw.rowExtras.get(row.loc())
	return e.lineFlags, e.exitCode
}

// RowPromptMeta returns row l's semantic prompt mark plus its shell-integration
// command line and OSC 133;D exit code.
func (g *Grid) RowPromptMeta(l Line) (SemanticPrompt, string, int) {
	row := g.raw.Row(l)
	if !row.Valid() {
		return SemanticPromptNone, "", 0
	}
	e := row.rowMeta()
	return row.SemanticPrompt(), e.commandLine, e.exitCode
}

// SetRowCommandLine sets row l's shell-integration command line.
func (g *Grid) SetRowCommandLine(l Line, line string) { g.raw.Row(l).SetCommandLine(line) }

// SetRowCommandExitCode sets row l's OSC 133;D exit code.
func (g *Grid) SetRowCommandExitCode(l Line, code int) { g.raw.Row(l).SetCommandExitCode(code) }

// RowCommandStart reports whether row l is the prompt that ran a command.
func (g *Grid) RowCommandStart(l Line) bool {
	row := g.raw.Row(l)
	if !row.Valid() || row.loc() == noRowLoc {
		return false
	}
	return g.raw.rowExtras.get(row.loc()).commandStart
}

// SetRowCommandStart sets row l's prompt-ran-a-command flag.
func (g *Grid) SetRowCommandStart(l Line, on bool) {
	row := g.raw.Row(l)
	if !row.Valid() || row.loc() == noRowLoc {
		return
	}
	ext := g.raw.rowExtras.get(row.loc())
	ext.commandStart = on
	g.raw.rowExtras.set(row.loc(), ext)
}

// Cell returns the cell at a position (read copy); out-of-range positions return the zero cell.
func (g *Grid) Cell(p Pos) Cell { return g.raw.Row(p.Row).At(p.Col) }

// CellMut returns the cell at a position for mutation (occ/dirty tracked); out-of-range returns nil.
func (g *Grid) CellMut(p Pos) *Cell { return g.raw.Row(p.Row).Mut(p.Col) }

// ExtrasContent resolves an Extras id to content; copy out before realloc.
func (g *Grid) ExtrasContent(id uint32) *CellExtra { return g.extras.Get(id) }

// ExtrasKey resolves an Extras id to its interned content identity.
func (g *Grid) ExtrasKey(id uint32) (ExtrasKey, bool) { return g.extras.key(id) }

// ExtrasTableLen reports the live extras slot count.
func (g *Grid) ExtrasTableLen() int { return g.extras.Len() }

// ExtrasAlloc interns extras content (0 = empty); sweep runs before alloc.
func (g *Grid) ExtrasAlloc(extras CellExtra) uint32 {
	if g.extras.shouldReclaim() {
		g.reclaimExtras()
	}
	return g.extras.Alloc(extras)
}

// ExtrasAllocAppend interns id's extras with tail appended (COW, 0 = empty or full).
func (g *Grid) ExtrasAllocAppend(id uint32, tail []rune) uint32 {
	if g.extras.shouldReclaim() {
		g.reclaimExtras()
	}
	return g.extras.allocAppend(id, tail)
}

// reclaimExtras sweeps unmarked slots; free-pool rows stay unmarked.
func (g *Grid) reclaimExtras() {
	live := make([]bool, len(g.extras.slots))
	markID := func(id uint32) {
		if int(id) < len(live) {
			live[id] = true
		}
	}
	markRow := func(r RowRef) {
		if !r.HasExtras() {
			return
		}
		lo, hi := r.scanRange()
		cells := r.All()
		for j := lo; j < hi; j++ {
			if id := cells[j].ExtrasID(); id != 0 {
				markID(id)
			}
		}
	}
	if id := g.cursorTemplate.ExtrasID(); id != 0 {
		markID(id)
	}
	if id := g.savedCursorTemplate.ExtrasID(); id != 0 {
		markID(id)
	}
	g.raw.materializeAll()
	for i := range g.raw.rows {
		markRow(g.raw.rowAtPhysical(i))
	}
	g.extras.SweepUnmarked(live)
}

// NoteExtras marks row line possibly referencing extras (pointer paths).
func (g *Grid) NoteExtras(l Line) {
	row := g.raw.Row(l)
	if !row.Valid() {
		return
	}
	row.SetHasExtras(true)
}

// resetFill: Row.Reset's fill; bg-only packs inline, else style-id form.
func (g *Grid) resetFill() Cell {
	if !g.penDirty && g.cursorTemplate.StyleID() == 0 {
		return 0
	}
	return g.resetFillSlow()
}

func (g *Grid) resetFillSlow() Cell {
	g.SyncPenStyle() // reset fills materialize the pen too (see SyncPenStyle)
	id := g.cursorTemplate.StyleID()
	if id == 0 {
		return 0
	}
	return g.resetFillStyle(id)
}

func (g *Grid) resetFillStyle(id uint32) Cell {
	st := g.styles.get(id)
	if st.FG.IsDefault() && st.UnderlineColor.IsDefault() && st.Flags == 0 {
		if bg := bgOnlyCell(st.BG); bg != 0 {
			return bg
		}
	}
	return MakeCell(0, id, 0, 0, WideNarrow)
}

// StyleContent resolves a Style id to its value (default 0 or invalid).
func (g *Grid) StyleContent(id uint32) Style { return g.styles.get(id) }

// StyleAlloc interns style value; returns id (0 = default); sweep first.
func (g *Grid) StyleAlloc(s Style) uint32 {
	if g.styles.shouldReclaim() {
		g.reclaimStyles()
	}
	return g.styles.Alloc(s)
}

// reclaimStyles: reclaimExtras twin; walk skips rows missing Styled.
func (g *Grid) reclaimStyles() {
	n := len(g.styles.slots)
	live := g.styleLive
	if cap(live) < n {
		live = make([]bool, n)
		g.styleLive = live
	}
	live = live[:n]
	clear(live)
	if id := g.cursorTemplate.StyleID(); id != 0 && int(id) < len(live) {
		live[id] = true
	}
	if id := g.savedCursorTemplate.StyleID(); id != 0 && int(id) < len(live) {
		live[id] = true
	}
	walkedCells := 0
	g.raw.materializeAll()
	for i := range g.raw.rows {
		r := g.raw.rowAtPhysical(i)
		if !r.Styled() {
			continue
		}
		lo, hi := r.scanRange()
		walkedCells += len(r.All())
		cells := r.All()
		for j := lo; j < hi; j++ {
			if id := cells[j].StyleID(); id != 0 && int(id) < len(live) {
				live[id] = true
			}
		}
	}
	minNovel := min(walkedCells/256, maxTableIDs/4)
	g.styles.SweepUnmarked(live, minNovel)
}

func (g *Grid) Columns() int     { return g.columns }
func (g *Grid) Lines() int       { return g.lines }
func (g *Grid) ScreenLines() int { return g.lines }

// TotalLines is the full buffer length (scrollback + visible).
func (g *Grid) TotalLines() int { return g.raw.Len() }

// HistorySize is total minus visible.
func (g *Grid) HistorySize() int { return max(0, g.TotalLines()-g.ScreenLines()) }

// LastColumn is Columns()-1.
func (g *Grid) LastColumn() Column { return Column(g.columns - 1) }

// TopmostLine is the oldest history line.
func (g *Grid) TopmostLine() Line { return Line(-int32(g.HistorySize())) }

// BottommostLine is screen_lines()-1.
func (g *Grid) BottommostLine() Line { return Line(int32(g.lines) - 1) }

// SquareWidth / SquareHeight are 0 until the renderer wires glyph metrics.
func (g *Grid) SquareWidth() float32  { return 0 }
func (g *Grid) SquareHeight() float32 { return 0 }

// DisplayOffset returns the viewport's scroll-into-history offset.
func (g *Grid) DisplayOffset() int { return g.displayOffset }

// LinesEvicted returns the total rows ever dropped off the ring.
func (g *Grid) LinesEvicted() uint64 { return g.totalLinesScrolled }

// RowMoveGen is the row-surgery generation for staleness stamps.
func (g *Grid) RowMoveGen() uint64 { return g.rowMoveGen }

// PromptGen returns the prompt-metadata generation.
func (g *Grid) PromptGen() uint64 { return g.promptGen }

// PromptMetadataChanged records an edit to a row's prompt/command metadata.
func (g *Grid) PromptMetadataChanged() { g.promptGen++ }

// RegridEvictionSkew: bookkeeping-only advance a cap-busting grow bills.
func (g *Grid) RegridEvictionSkew(linesAdded int) uint64 {
	if linesAdded <= 0 || linesAdded <= g.maxScrollLimit {
		return 0
	}
	return uint64(linesAdded) - uint64(g.maxScrollLimit)
}

// UpdateHistory resizes the scrollback cap, evicting/dropping as needed.
func (g *Grid) UpdateHistory(historySize int) {
	historySize = max(historySize, 0)
	cur := g.HistorySize()
	if cur > historySize {
		dropped := cur - historySize
		g.totalLinesScrolled += uint64(dropped)
		g.raw.ShrinkLines(dropped)
	}
	g.displayOffset = min(g.displayOffset, historySize)
	g.maxScrollLimit = historySize
}

// TrimHistoryTo drops oldest scrollback lines beyond limit, preserving the configured cap.
func (g *Grid) TrimHistoryTo(limit int) {
	limit = max(limit, 0)
	cur := g.HistorySize()
	if cur <= limit {
		return
	}
	dropped := cur - limit
	g.totalLinesScrolled += uint64(dropped)
	g.raw.ShrinkLines(dropped)
	g.displayOffset = min(g.displayOffset, limit)
}

// ScrollDisplayDelta moves the viewport by count lines (positive = up), saturating at the ends.
func (g *Grid) ScrollDisplayDelta(count int) {
	if count > 0 {
		if maxOffset := g.HistorySize(); count > maxOffset-g.displayOffset {
			g.displayOffset = maxOffset
		} else {
			g.displayOffset += count
		}
		return
	}
	if count < -g.displayOffset {
		g.displayOffset = 0
	} else {
		g.displayOffset += count
	}
}

// SetDisplayOffset moves the viewport to an absolute scroll-into-history offset, clamped to [0, HistorySize].
func (g *Grid) SetDisplayOffset(offset int) {
	g.displayOffset = min(max(offset, 0), g.HistorySize())
}

// ScrollDisplayPageUp scrolls one viewport up into history.
func (g *Grid) ScrollDisplayPageUp() {
	g.displayOffset = min(g.displayOffset+g.lines, g.HistorySize())
}

// ScrollDisplayPageDown scrolls one viewport down toward the bottom.
func (g *Grid) ScrollDisplayPageDown() {
	g.displayOffset = max(g.displayOffset-g.lines, 0)
}

// ScrollDisplayTop jumps to the top of history.
func (g *Grid) ScrollDisplayTop() { g.displayOffset = g.HistorySize() }

// ScrollDisplayBottom jumps to the bottom (live).
func (g *Grid) ScrollDisplayBottom() { g.displayOffset = 0 }

// increaseScrollLimit grows scrollback, excluded from totalLinesScrolled.
func (g *Grid) increaseScrollLimit(count int) {
	c := min(count, g.maxScrollLimit-g.HistorySize())
	if c != 0 {
		g.raw.Initialize(c, g.columns)
	}
}

// decreaseScrollLimit trims scrollback without feeding evicted ledger.
func (g *Grid) decreaseScrollLimit(count int) {
	c := min(count, g.HistorySize())
	if c != 0 {
		g.raw.ShrinkLines(min(c, g.HistorySize()))
		g.displayOffset = min(g.displayOffset, g.HistorySize())
	}
}

// ScrollUp: lines up in [start, end); a top-region scroll enters history.
// scrollRegion validates a scroll region and clamps positions to its height.
func (g *Grid) scrollRegion(start, end Line, positions int) (int, bool) {
	if positions <= 0 || uint(start) >= uint(end) || uint(end) > uint(g.lines) {
		return 0, false
	}
	if height := int(end) - int(start); positions > height {
		positions = height
	}
	return positions, true
}

// ScrollUp moves [start, end) up; a start of 0 archives the scrolled-out rows into history.
func (g *Grid) ScrollUp(start, end Line, positions int) {
	if start != 0 {
		g.ScrollUpInPlace(start, end, positions)
		return
	}
	endInt := int(end)
	if positions <= 0 || uint(endInt-1) >= uint(g.lines) {
		return
	}
	if positions > endInt {
		positions = endInt
	}
	g.rowMoveGen++
	// scrolled-in viewport stays pinned: offset grows alongside history.
	if g.displayOffset != 0 {
		if positions > g.maxScrollLimit-g.displayOffset {
			g.displayOffset = g.maxScrollLimit
		} else {
			g.displayOffset += positions
		}
	}
	grown := min(positions, g.maxScrollLimit-g.HistorySize())
	g.totalLinesScrolled += uint64(positions - grown)
	if grown > 0 {
		g.increaseScrollLimit(grown)
	}

	// rotate buffer up, then swap fixed lines below region back in place.
	g.raw.rotateBounded(-positions)
	screenLines := g.ScreenLines()
	for i := screenLines - 1; i >= int(end); i-- {
		g.raw.Swap(Line(i), Line(i-positions))
	}

	// Ensure the freed rows at the bottom of the region are fully cleared.
	fill := g.resetFill()
	if int(end) == screenLines {
		g.raw.resetBottomRows(positions, fill)
	} else {
		for i := int(end) - positions; i < int(end); i++ {
			g.raw.resetLine(Line(i), fill)
		}
	}
	if int(end) == screenLines {
		// A full-height scroll moves the console window down one buffer row per line.
		if len(g.below) == 0 && len(g.right) == 0 {
			if g.scrollOrigin {
				g.scrollCount += positions
			}
		} else {
			g.promoteBelow(positions)
		}
	} else {
		g.shiftRightArchiveRegion(end, positions)
	}
	if int(end) != screenLines {
		g.raw.MarkLinesDirty(start, int(end)-int(start))
	}
}

// ScrollUpInPlace moves [start, end) up within the viewport without touching
// history or the display offset — the DL shape (ghostty never archives a delete).
func (g *Grid) ScrollUpInPlace(start, end Line, positions int) {
	positions, ok := g.scrollRegion(start, end, positions)
	if !ok {
		return
	}
	g.rowMoveGen++
	if int(end)-int(start) <= positions {
		fill := g.resetFill()
		for i := int(start); i < int(end); i++ {
			g.raw.resetLine(Line(i), fill)
		}
		g.raw.MarkLinesDirty(start, int(end)-int(start))
		g.dropRightRange(start, end)
		return
	}
	// Rotate lines without moving anything into history.
	for i := int(start); i < int(end)-positions; i++ {
		g.raw.Swap(Line(i), Line(i+positions))
	}

	// Ensure the freed rows at the bottom of the region are fully cleared.
	fill := g.resetFill()
	for i := int(end) - positions; i < int(end); i++ {
		g.raw.resetLine(Line(i), fill)
	}
	g.dropRightRange(start, Line(int(start)+positions))
	g.shiftRightRange(Line(int(start)+positions), end, -positions)
	g.raw.MarkLinesDirty(start, int(end)-int(start))
}

// ScrollDown: lines down [start, end); freed top rows clear to template.
func (g *Grid) ScrollDown(start, end Line, positions int) {
	positions, ok := g.scrollRegion(start, end, positions)
	if !ok {
		return
	}
	g.rowMoveGen++
	if int(end)-int(start) <= positions {
		fill := g.resetFill()
		for i := int(start); i < int(end); i++ {
			g.raw.resetLine(Line(i), fill)
		}
		g.dropRightRange(start, end)
		return
	}
	if g.maxScrollLimit == 0 {
		// No scrollback: rotate the whole buffer down.
		screenLines := g.ScreenLines()
		for i := int(end); i < screenLines; i++ {
			g.raw.Swap(Line(i), Line(i-positions))
		}
		g.raw.rotateBounded(positions)
		fill := g.resetFill()
		for i := range positions {
			g.raw.resetLine(Line(i), fill)
		}
		for i := 0; i < int(start); i++ {
			g.raw.Swap(Line(i), Line(i+positions))
		}
		// The global rotation only matches the region rule for a full-window scroll.
		if start == 0 && int(end) == screenLines {
			g.dropRightRange(Line(screenLines-positions), end)
			g.shiftRightRange(start, Line(screenLines-positions), positions)
		}
	} else {
		// Subregion rotation: shift lines down within the region.
		for line := int(end) - 1; line >= int(start)+positions; line-- {
			g.raw.Swap(Line(line), Line(line-positions))
		}
		fill := g.resetFill()
		for line := int(start) + positions - 1; line >= int(start); line-- {
			g.raw.resetLine(Line(line), fill)
		}
		g.dropRightRange(Line(int(end)-positions), end)
		g.shiftRightRange(start, Line(int(end)-positions), positions)
	}
	for i := int(start); i < int(end); i++ {
		g.raw.Row(Line(i)).SetDirty(true)
	}
}

// ResetRegion clears rows [start, end) to cursor template; end exclusive.
func (g *Grid) ResetRegion(start, end Line) {
	g.ResetRegionFill(start, end, g.resetFill())
}

// ResetRegionFill resets rows [start, end) with fill, dropping stale right-cache rows.
func (g *Grid) ResetRegionFill(start, end Line, fill Cell) {
	if int(start) < 0 || int(start) >= g.ScreenLines() {
		return
	}
	if int(end) > g.ScreenLines() {
		end = Line(g.ScreenLines())
	}
	for i := int(start); i < int(end); i++ {
		g.raw.resetLine(Line(i), fill)
	}
	g.dropRightRange(start, end)
}

// ClearViewport archives viewport bottom rows to scrollback (ED 2).
func (g *Grid) ClearViewport() (archived int, changed bool) {
	positions := 0
scan:
	for row := g.lines - 1; row >= 0; row-- {
		r := g.raw.Row(Line(int32(row)))
		if r.Blank() {
			continue // every cell zero: no content and no wrapline marker can live here
		}
		for _, v := range slices.Backward(r.All()) {
			if !v.IsEmpty() {
				positions = row + 1
				break scan
			}
		}
	}
	if positions > 0 {
		changed = true
	}
	// Leading blank padding is not content: shift it out before archiving.
	top := 0
	for ; top < positions; top++ {
		r := g.raw.Row(Line(int32(top)))
		if r.Blank() {
			continue
		}
		if slices.ContainsFunc(r.All(), func(v Cell) bool { return !v.IsEmpty() }) {
			break
		}
	}
	if top > 0 {
		g.ScrollUpInPlace(Line(0), Line(int32(positions)), top)
		positions -= top
	}
	g.ScrollUp(Line(0), Line(int32(g.lines)), positions)
	fill := g.resetFill()
	def := fill == 0
	for line := 0; line < g.lines-positions; line++ {
		r := g.raw.Row(Line(int32(line)))
		// def-fill erase of blank row is bit-identical: skip Reset + dirty.
		if def && r.Blank() && r.SemanticPrompt() == SemanticPromptNone && !r.hasCommandMeta() {
			continue
		}
		g.raw.resetLine(Line(int32(line)), fill)
		changed = true
	}
	return positions, changed
}

// ViewportIsBlank reports every screen row blank with no prompt mark.
func (g *Grid) ViewportIsBlank() bool {
	return g.RegionIsDefBlank(0, Line(int32(g.lines)))
}

// RegionIsDefBlank: rows [start, end) blank under default reset fill.
func (g *Grid) RegionIsDefBlank(start, end Line) bool {
	if start < 0 || end < start || g.resetFill() != 0 {
		return false
	}
	for i := int(start); i < int(end) && i < g.lines; i++ {
		r := g.raw.Row(Line(int32(i)))
		if !r.Blank() || r.SemanticPrompt() != SemanticPromptNone {
			return false
		}
	}
	return true
}

// CompressHistory packs idle scrollback pages (no visible row) into byte planes + the registered page codec.
func (g *Grid) CompressHistory() (packed, rawBytes, storedBytes int) {
	return g.raw.PackColdPages()
}

// ClearHistory purges scrollback and resets the display offset.
func (g *Grid) ClearHistory() {
	g.totalLinesScrolled += uint64(g.HistorySize())
	g.raw.ShrinkLines(g.HistorySize())
	g.displayOffset = 0
}

// Reset resets grid state (history + viewport + cursor seam).
func (g *Grid) Reset() {
	g.ClearHistory()
	g.savedCursorTemplate = Cell(0)
	g.savedCursorPos = Pos{}
	g.savedCursorShouldWrap = false
	g.savedCursorPenStyle = Style{}
	g.savedCursorPenDirty = false
	g.cursorTemplate = Cell(0)
	g.penStyle = Style{}
	g.penDirty = false
	g.cursorPos = Pos{}
	g.cursorShouldWrap = false
	g.displayOffset = 0
	g.ClearBelow()
	g.ClearRight()
	fill := g.resetFill()
	for l := int(g.TopmostLine()); l < g.ScreenLines(); l++ {
		g.raw.resetLine(Line(l), fill)
	}
}

// InitializeAll reinitializes every line (ref-test helper).
func (g *Grid) InitializeAll() {
	g.raw.Truncate()
	g.raw.Initialize(g.maxScrollLimit-g.HistorySize(), g.columns)
}

// Truncate drops inactive rows (ref-test helper).
func (g *Grid) Truncate() { g.raw.Truncate() }

// IndexedCell is a cell plus its position (value form).
type IndexedCell struct {
	Pos  Pos
	Cell Cell
}

// GridIterator walks cells from start Pos to end Pos, or backwards.
type GridIterator struct {
	grid    *Grid
	current Pos
	end     Pos
}

// IterFrom: iterator from current to bottommost/last-column grid corner.
func (g *Grid) IterFrom(current Pos) *GridIterator {
	return &GridIterator{
		grid:    g,
		current: current,
		end:     NewPos(g.BottommostLine(), g.LastColumn()),
	}
}

// DisplayIter returns an iterator over the display-offset region.
func (g *Grid) DisplayIter() *GridIterator {
	lastColumn := g.LastColumn()
	start := NewPos(Line(-int32(g.DisplayOffset())-1), lastColumn)
	endLine := Line(min(int(start.Row)+g.ScreenLines(), int(g.BottommostLine())))
	return &GridIterator{
		grid:    g,
		current: start,
		end:     NewPos(endLine, lastColumn),
	}
}

// Pos returns the current iterator position.
func (it *GridIterator) Pos() Pos { return it.current }

// Next advances forward (row-major); returns cell, false at end.
func (it *GridIterator) Next() (IndexedCell, bool) {
	if it.current.Compare(it.end) >= 0 {
		return IndexedCell{}, false
	}
	if it.current.Col == it.grid.LastColumn() {
		it.current.Col = 0
		it.current.Row++
	} else {
		it.current.Col++
	}
	// Guard both axes against stale positions across resize.
	screenLines := int32(it.grid.ScreenLines())
	history := int32(it.grid.TotalLines() - it.grid.ScreenLines())
	if it.current.Row >= Line(screenLines) || it.current.Row < -Line(history) {
		return IndexedCell{}, false
	}
	row := it.grid.Row(it.current.Row)
	if int(it.current.Col) >= row.Len() {
		return IndexedCell{}, false
	}
	return IndexedCell{Pos: it.current, Cell: row.At(it.current.Col)}, true
}

// Prev advances backward; returns cell at new position or false at start.
func (it *GridIterator) Prev() (IndexedCell, bool) {
	topmost := it.grid.TopmostLine()
	if it.current.Row == topmost && it.current.Col == 0 {
		return IndexedCell{}, false
	}
	it.current.Col--
	if it.current.Col < 0 {
		// Mirror Next's row guard: a stale position fails closed.
		it.current.Col = it.grid.LastColumn()
		it.current.Row--
	}
	screenLines := int32(it.grid.ScreenLines())
	history := int32(it.grid.TotalLines() - it.grid.ScreenLines())
	if it.current.Row >= Line(screenLines) || it.current.Row < Line(-history) || it.current.Col < 0 || it.current.Col > it.grid.LastColumn() {
		return IndexedCell{}, false
	}
	return IndexedCell{Pos: it.current, Cell: it.grid.Cell(it.current)}, true
}
