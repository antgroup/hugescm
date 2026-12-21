package crosswords

import (
	"io"
	"time"

	"github.com/antgroup/hugescm/modules/graphics"
	"github.com/antgroup/hugescm/modules/vt/grid"
	"github.com/antgroup/hugescm/modules/vt/parser"
)

// graphicsScreen is one screen's graphics state, value-swapped between primary and alt at swapAlt.
type graphicsScreen struct {
	// graphics is the inline-image store (OSC 1337, kitty a=T/a=p, sixel); nil until the first image.
	graphics []graphics.PlacedImage
	// kittyImages is the transmit-only kitty store: a=t stores without placing, drawn only via placements.
	kittyImages map[uint32]graphics.GraphicData
	// kittyImageNumbers maps I= to the newest image id under it (delete-by-number is newest-wins).
	kittyImageNumbers map[uint32]uint32
	// kittyVirtualPlacements registers a=p/T,U=1 placements reached via U+10EEEE placeholder cells.
	kittyVirtualPlacements map[kittyVPKey]kittyVirtualPlacement
	// kittyAnimations is the a=f/c/a=a frame store, swept by RIS and same-id retransmits.
	kittyAnimations map[uint32]*kittyAnimation
}

// Crosswords is the terminal core; it implements parser.Perform so PTY bytes drive it directly.
type Crosswords struct {
	// grid aliases the active page; mainGrid is the primary screen and inactiveGrid the VT alternate.
	grid         *grid.Grid
	mainGrid     *grid.Grid
	inactiveGrid *grid.Grid
	// extraPages holds console API screen buffers (CreateConsoleScreenBuffer); activePage names the visible one.
	extraPages map[grid.Page]*grid.Grid
	activePage grid.Page
	nextPage   uint16

	mode        Mode
	scrollStart grid.Line
	scrollEnd   grid.Line
	tabs        tabStops

	// DECSLRM margins: marginRightEx is exclusive, matching scrollEnd's shape.
	marginLeft    grid.Column
	marginRightEx grid.Column

	// Cursor charsets (G0..G3 designations) and the active invocation.
	charsets      [4]StandardCharset
	activeCharset CharsetIndex

	// singleShift is the pending SS2/SS3 one-shot invocation for the next printed codepoint.
	singleShift int8

	// printScratch is the print path's reusable byte carrier, main-loop only.
	printScratch []byte
	// sliceWidths is printSliceFast's per-segment width scratch, reusable, main-loop only.
	sliceWidths []uint8

	cursorShape        CursorShape
	defaultCursorShape CursorShape
	blinkingCursor     bool

	// savedPrivate is the XTSAVE (?s) snapshot per mode raw; XTRESTORE (?r) reads it,
	// missing keys restore false like ghostty's zeroed saved slot. Cleared by RIS.
	savedPrivate map[uint16]bool

	// xtChecksumFlags/xtChecksumReport back DECRQCRA/XTCHECKSUM; gate closed drains unchanged.
	// xtChecksumFlagsDefault is what RIS/DECSTR restore (ghostty's default_xt_checksum).
	xtChecksumFlags        xtChecksumFlags
	xtChecksumReport       bool
	xtChecksumFlagsDefault xtChecksumFlags

	// DECRQSS echo states: DECSCL conformance + the "<set then query>" selectors xterm answers
	// with `1 $ r {current} {mnemonic}`; each holds the last value a set could change.
	conformanceLevel uint16
	conformanceC1On  bool
	statusDisplay    uint16
	statusLineType   uint16
	attrChangeExtent uint16
	linesPerPage     uint16
	linesPerScreen   uint16

	// osc133 holds the OSC 133 semantic-content flow: prompt/input inherit
	// continuation marks into the print flow (wrap/LF), output keys the ED 2
	// no-archive gate (ghostty 1.1). Zero = output, so shells without 133
	// integration see the old behavior.
	osc133 osc133Flow
	// osc133Redraw is the A/N redraw= option: the shell-redraw mode a resize
	// blanks prompts by; separate from the flow so 133;D does not drop it.
	osc133Redraw promptRedrawMode
	// pendingCommand is the OSC 633;E command line waiting for 633;C.
	pendingCommand string

	title      string
	titleStack []string

	currentDirectory string

	// programStatus is the OSC 7501 record set; read only via ProgramStatusAction snapshots.
	programStatus      map[string]ProgramStatusRecord
	programStatusOrder []string

	// programResume is the OSC 7577 seam: the token gates every report
	// ("" = feature off ⇒ everything ignores); the clock injects now so tests
	// are deterministic; resumeAccepted holds the per-pid monotonic gate
	// (pure, in-memory — record storage/persistence is host policy).
	resumeToken     string
	resumeClock     func() time.Time
	resumeAccepted  map[int64]int64 // per-pid monotonic gate
	resumeQualified []int64         // acceptance order over resumeAccepted, for cap eviction

	// palette is the per-grid color override table; nil until the first OSC 4/10/11/12/104 touch.
	palette *paletteTable

	// specialColors is the OSC 5/13..19 override table; a nil slot defers to the host theme.
	specialColors [specialColorSlots]*ColorRGB

	// colorSchemeKnown/Dark hold the host's dark/light scheme; unknown keeps the ?996 query silent.
	colorSchemeKnown bool
	colorSchemeDark  bool

	// delegate is the OSC event fan-out; nil-safe via noOpDelegate.
	delegate Delegate

	// kittyClip is the OSC 5522 state: session pw grants plus the in-flight write transaction.
	kittyClip kittyClipState

	// The ACTIVE screen's graphics state, promoted via the embedded seam.
	graphicsScreen
	// inactiveGraphicsScreen is the parked screen's copy, value-swapped on alt enter/leave.
	inactiveGraphicsScreen graphicsScreen

	// atlasGraphicSeq feeds nextAtlasGraphicID for sixel/iTerm2.
	atlasGraphicSeq uint64
	// kittyTextureContents is the per-image upload gate: re-placing does not resend.
	kittyTextureContents map[uint32]time.Time
	// kittyPendingImages is the upload queue; one entry per image id of current pixels.
	kittyPendingImages []kittyPendingImage
	// kittyChunked is the m=1 chunk accumulator; the m=0 chunk stitches and dispatches.
	kittyChunked map[uint32]*kittyChunkedTransmission
	// kittyVirtualVersion advances on every virtual-placement mutation; render snapshots gate on it.
	kittyVirtualVersion uint64
	// kittyImageVersion advances on every transmit-store mutation; render snapshots gate on it.
	kittyImageVersion uint64
	// gfxLedger is the unified graphics byte pool; the parked alt screen uncharges for the swap.
	gfxLedger graphicLedger
	// kittyCurrentChunkKey pins the in-progress transmission for i=-less continuation chunks.
	kittyCurrentChunkKey uint32
	// cellWPx/cellHPx + viewWPx/viewHPx feed the inline-image cursor advance via SetCellSize.
	cellWPx, cellHPx float64
	viewWPx, viewHPx float64
	// gfxScale converts device-px image dimensions into logical-px cursor advance; fed via SetCellSize.
	gfxScale float64

	// sixel is the active DCS sixel decoder; Unhook finalizes into placements.
	sixel *sixelParser

	// sixelPalette is the device palette shared across sixel rasters, xterm-style.
	sixelPalette []ColorRGB

	// decrqss holds the active DECRQSS (DCS $ q) session; Unhook replies 1 $ r or 0 $ r.
	decrqssActive bool
	decrqssBody   []byte

	// xtgettcap holds the active XTGETTCAP (DCS + q) session; Unhook answers from the cap table.
	xtgettcapActive bool
	xtgettcapBody   []byte

	// terminfoName is the name XTGETTCAP's "TN" query reports; empty leaves TN unanswered.
	terminfoName string

	// apcBuf accumulates the active APC body; 'G' feeds the kitty graphics dispatcher.
	apcBuf []byte

	// glossary is the Glyph Protocol store with FIFO eviction, cleared by RIS alone.
	glossary glyphGlossary

	// glyphSystemProbe is the q query's system-bit answer; must be a pure cmap read.
	glyphSystemProbe func(rune) bool

	// osc99Pending holds in-flight kitty OSC 99 notifications (d=0 parts keyed by i=); cleared by RIS.
	osc99Pending map[string]*osc99Assembly
	// osc99Reported tracks ids owing a kitty close report (c=1 arms it, id-less arms as "0", notifications.py:1009); NotificationClosed consumes.
	osc99Reported map[string]bool

	// dnd72 is the kitty OSC 72 drop-target state; nil = no registered client, and only its chunk reassembly clears on RIS.
	dnd72 *dnd72Machine

	// kittyPredec is the off-lock kitty decode memo; a miss decodes exactly as before.
	kittyPredec kittyPredecode

	// sosBuf/pmBuf accumulate the SOS/PM bodies for OnUnknownSequence.
	sosBuf []byte
	pmBuf  []byte

	// ptyWriter receives terminal-to-host replies; nil drops until SetPTYWriter.
	ptyWriter io.Writer

	// parser is the Williams machine for the sync-aware Advance path; nil fine in tests.
	parser *parser.Parser
	// pageParsers parses page-addressed writes to a parked page without disturbing the stream parser.
	pageParsers map[grid.Page]*parser.Parser
	// pageStates holds each parked page's structural state; the active page's state is live.
	pageStates map[grid.Page]pageState
	// apiGraphics/apiGraphicsPage stash the visible VT screen's graphics while an API page is active.
	apiGraphics     *graphicsScreen
	apiGraphicsPage grid.Page
	// applyingParked marks a page-addressed apply so RIS and screen swaps leave the visible page alone.
	applyingParked bool

	// sync is the DECSET ?2026 state, buffered until the ESU (terminal_sync.go).
	sync syncState

	// precedingChar drives REP (CSI Ps b) — the last codepoint the parser printed.
	precedingChar rune

	// fullDamage coalesces viewport-wide damage so the change check stays O(1).
	fullDamage bool
	// scrollShift is the pending full-screen scroll delta; valid only while fullDamage came from that scroll.
	scrollShift int
	scrollValid bool
	// damageDirty records a non-scroll full damage since the last consume, invalidating scrollShift.
	damageDirty bool

	// selection is the live drag selection; the alt partner survives a screen swap, RIS clears both.
	selection          *Selection
	altScreenSelection *Selection

	// keyboardModeStack is the CSI u stack mirrored into mode; the inactive pair crosses an alt swap.
	keyboardModeStack         [keyboardModeStackMaxDepth]uint8
	keyboardModeIdx           int
	inactiveKeyboardModeStack [keyboardModeStackMaxDepth]uint8
	inactiveKeyboardModeIdx   int
	modifyOtherKeys           uint8

	// protectedMode is the character-protection class the erase family consults; sticky until RIS only.
	protectedMode protectedModeClass

	// anyTextBlocks is sticky once an OSC 66 block lands; the edit/scroll/resize block walks gate on it so block-free sessions pay nothing.
	anyTextBlocks bool

	// performDefaults routes unoverridden Perform methods through Self; New sets Self.
	performDefaults
}

// New builds a Crosswords with default cursor shape, scrollback cap, and default modes.
func New(rows, cols, scrollbackHistoryLimit int, cursorShape CursorShape) *Crosswords {
	base := grid.New(rows, cols, scrollbackHistoryLimit)
	alt := grid.New(rows, cols, 0)
	t := &Crosswords{
		grid:               base,
		mainGrid:           base,
		inactiveGrid:       alt,
		activePage:         grid.PageMain,
		mode:               ModeDefault,
		scrollStart:        0,
		scrollEnd:          grid.Line(int32(rows)),
		marginLeft:         0,
		marginRightEx:      grid.Column(int32(cols)),
		tabs:               newTabStops(cols),
		singleShift:        ssNone,
		cursorShape:        cursorShape,
		defaultCursorShape: cursorShape,
		delegate:           noOpDelegate{},
	}
	t.parser = parser.New()
	t.pageStates = map[grid.Page]pageState{grid.PageAlt: defaultPageState(rows, cols, cursorShape)}
	t.Self = t
	return t
}

// Grid exposes the grid for the renderer snapshot and the differential harness.
func (t *Crosswords) Grid() *grid.Grid { return t.grid }

// ParserAtGround reports whether the terminal parser is on a clean byte boundary.
func (t *Crosswords) ParserAtGround() bool { return t.parser.AtGround() }

// Mode returns the current mode bitset.
func (t *Crosswords) Mode() Mode { return t.mode }

// cellTemplate returns a template copy — the lazy pen's single sync funnel for interning.
func (t *Crosswords) cellTemplate() grid.Cell {
	t.grid.SyncPenStyle()
	c := *t.grid.CursorTemplate()
	return c
}

// blankWithBg is the erase-cell primitive: a blank carrying only the template's background.
func (t *Crosswords) blankWithBg(bg grid.Color) grid.Cell {
	// bg-only packed form encodes natively, zero style-table traffic.
	return grid.BackgroundCell(bg)
}

// templateBG resolves the pen background; a pen-value read, no template-id resolve.
func (t *Crosswords) templateBG() grid.Color { return t.penStyle().BG }

// writeAtCursor overwrites the cell under the cursor with c (advancing occ/dirty).
func (t *Crosswords) writeAtCursor(c grid.Cell) {
	*t.grid.CellMut(t.grid.CursorPos()) = c
}

// writeCursorCharWith is the per-cell write primitive; wide-pair halves repair here, and the OSC 66 overwrite rules gate every write at this seam.
func (t *Crosswords) writeCursorCharWith(cs StandardCharset, c rune) {
	t.gateBlocksForPrint(1)
	t.cleanWideSeam()
	cell := t.cellTemplate().WithChar(cs.Map(c))
	// No clone: the Extras id is interned content; note the row for the sweep walk.
	t.writeAtCursor(cell)
	if cell.ExtrasID() != 0 {
		t.grid.NoteExtras(t.grid.CursorPos().Row)
	}
}

// zeroWidthTarget resolves the attach cell; deferred wrap or col 0 gives ok=false.
func (t *Crosswords) zeroWidthTarget() (grid.Pos, bool) {
	if t.grid.CursorShouldWrap() {
		return grid.Pos{}, false
	}
	pos := t.grid.CursorPos()
	if pos.Col == 0 {
		return grid.Pos{}, false
	}
	target := grid.NewPos(pos.Row, pos.Col-1)
	if t.grid.Cell(target).Wide() == grid.WideSpacer {
		if pos.Col < 2 {
			return grid.Pos{}, false
		}
		target = grid.NewPos(pos.Row, pos.Col-2)
	}
	return target, true
}

// maxZerowidthPerCell caps combining marks per cell; later marks drop (rio #2041).
const maxZerowidthPerCell = 64

// attachCombining appends a zero-width mark to the preceding glyph; the cursor stays.
func (t *Crosswords) attachCombining(c rune) {
	target, ok := t.zeroWidthTarget()
	if !ok && t.grid.CursorShouldWrap() && !t.mode.Has(ModeGraphemeCluster) {
		// Ghostty attaches a lone combining mark to the parked cursor cell itself
		// (Terminal.zig:5189); clustered mode ignores width-0 outright, and the
		// VS15/VS16 gate keeps its own parked drop above.
		target, ok = t.grid.CursorPos(), true
	}
	if !ok {
		return
	}
	// Overwrite rule ①: a mark joins the preceding multicell — Row and body-row followers both resolve to the block lead, or the mark would vanish off-lead.
	if cell := t.grid.Cell(target); cell.HasTextBlockRow() || cell.HasTextBlockBelow() {
		if lead, _, ok := textBlockLeadOf(t.grid, target); ok {
			target = lead
		}
	}
	cell := t.grid.CellMut(target)
	// COW: append to a clone of the interned slot; slots are shared across equal-content cells.
	ext := grid.CellExtra{}
	if old := t.grid.ExtrasContent(cell.ExtrasID()); old != nil {
		if len(old.Zerowidth) >= maxZerowidthPerCell {
			return // cap reached: drop the mark, keep the cell's existing extras.
		}
		ext = grid.CloneCellExtra(*old)
	}
	ext.Zerowidth = append(ext.Zerowidth, c)
	if id := t.grid.ExtrasAlloc(ext); id != 0 {
		*cell = cell.WithExtrasID(id)
		*cell = cell.AddMarks(grid.FlagGrapheme)
		t.grid.NoteExtras(target.Row)
		// The attach bypasses write-path damage bookkeeping — mark the row or it never repaints.
		t.markLineDirty(int(target.Row))
	}
	// id == 0: the extras table is exhausted; only the new mark is lost.
}

// cleanWideSeam clears the orphaned wide half before an overwrite (write side of the seam).
func (t *Crosswords) cleanWideSeam() {
	cur := t.grid.CursorCell()
	switch cur.Wide() {
	case grid.WideWide:
		// Overwriting the lead makes its spacer at col+1 an orphaned narrow blank.
		pos := t.grid.CursorPos()
		if pos.Col < t.grid.LastColumn() {
			p := t.grid.CellMut(grid.NewPos(pos.Row, pos.Col+1))
			*p = p.WithWide(grid.WideNarrow)
		}
	case grid.WideSpacer:
		// Overwriting the spacer: clear the lead's cell, keep WRAPLINE.
		pos := t.grid.CursorPos()
		if pos.Col > 0 {
			lead := t.grid.CellMut(grid.NewPos(pos.Row, pos.Col-1))
			*lead = grid.MakeCell(0, 0, 0, lead.Marks()&grid.FlagWrapLine, grid.WideNarrow)
		}
	default:
		return // fast path: cursor cell isn't a wide half.
	}
	// A write at col 0/1 may sever the cross-row LeadingSpacer closing the previous row — clear it.
	pos := t.grid.CursorPos()
	if pos.Col <= 1 && pos.Row != t.grid.TopmostLine() {
		prev := t.grid.CellMut(grid.NewPos(pos.Row-1, t.grid.LastColumn()))
		if prev.Wide() == grid.WideLeadingSpacer {
			*prev = prev.WithWide(grid.WideNarrow)
		}
	}
}

// splitWideSeam clears wide pairs a boundary mutation would split (erase side of the seam).
func (t *Crosswords) splitWideSeam(row grid.Line, col int, blank grid.Cell) {
	cols := t.grid.Columns()
	// Boundary right of the final cell: retrim stale pre-wrap padding.
	if col >= cols {
		last := t.grid.LastColumn()
		if c := t.grid.CellMut(grid.NewPos(row, last)); c.Wide() == grid.WideLeadingSpacer {
			*c = c.WithWide(grid.WideNarrow)
		}
		return
	}
	// A wide char at col 0 pairs with a LeadingSpacer on the previous row.
	if col <= 1 && row != t.grid.TopmostLine() &&
		t.grid.Cell(grid.NewPos(row, 0)).Wide() == grid.WideWide {
		prev := t.grid.CellMut(grid.NewPos(row-1, t.grid.LastColumn()))
		if prev.Wide() == grid.WideLeadingSpacer {
			*prev = prev.WithWide(grid.WideNarrow)
			if prevRow := int(row) - 1; prevRow >= 0 {
				t.markLineDirty(prevRow)
			}
		}
	}
	if col == 0 {
		return
	}
	// Interior boundary: erase the whole pair whose lead sits at col-1.
	if t.grid.Cell(grid.NewPos(row, grid.Column(col-1))).Wide() == grid.WideWide {
		t.clearPairPreservingWrapline(row, col-1, blank)
	}
}

// clearPairPreservingWrapline blanks both halves, keeping each cell's WRAPLINE bit.
func (t *Crosswords) clearPairPreservingWrapline(row grid.Line, col int, blank grid.Cell) {
	cols := t.grid.Columns()
	for c := col; c < min(col+2, cols); c++ {
		cell := t.grid.CellMut(grid.NewPos(row, grid.Column(c)))
		wrap := cell.Marks().Has(grid.FlagWrapLine)
		*cell = blank
		if wrap {
			*cell = cell.AddMarks(grid.FlagWrapLine)
		}
	}
}

// shiftRowRight shifts [col, cols) right by n so an IRM print of width n writes into freed room.
func (t *Crosswords) shiftRowRight(pos grid.Pos, n int) {
	if int(pos.Col) >= t.grid.Columns() {
		return
	}
	row := t.grid.Row(pos.Row)
	slc := row.MutRange(pos.Col, grid.Column(t.grid.Columns()))
	for i := len(slc) - 1; i >= n; i-- {
		slc[i] = slc[i-n]
	}
}

// markLineDirty dirties a viewport line (0-based, must be in [0, screen_lines)).
func (t *Crosswords) markLineDirty(line int) {
	if line >= 0 && line < t.grid.ScreenLines() {
		t.grid.Row(grid.Line(int32(line))).Dirty = true
	}
}

// markFullyDamaged sets the full-damage coalescer.
func (t *Crosswords) markFullyDamaged() {
	t.fullDamage = true
	t.scrollValid = false
	t.damageDirty = true
}

// markScrolled records a viewport-wide scroll; a prior non-scroll full damage keeps the shift invalid.
func (t *Crosswords) markScrolled(lines int) {
	t.fullDamage = true
	if t.damageDirty {
		t.scrollValid = false
		return
	}
	if t.scrollValid {
		t.scrollShift += lines
	} else {
		t.scrollShift = lines
		t.scrollValid = true
	}
}

// SelectionRange resolves the drag selection to grid-ordered bounds, or nil when none.
func (t *Crosswords) SelectionRange() *SelectionRange {
	if t.selection == nil {
		return nil
	}
	return t.selection.toRange(t)
}

// SetSelection installs a drag selection (host mousedown/mouse-move drive this); nil clears it.
func (t *Crosswords) SetSelection(s *Selection) { t.selection = s }

// Selection returns the live drag selection (nil when none) — the host update path needs the pointer.
func (t *Crosswords) Selection() *Selection { return t.selection }

// ClearSelection drops the live selection so stale selections do not survive mutations.
func (t *Crosswords) ClearSelection() { t.selection = nil }

// SetSize resizes via reflow and fully damages; the signature is rows-first at the ABI boundary.
func (t *Crosswords) SetSize(rows, cols int) {
	t.setSize(rows, cols, t.mode.Has(ModeLineWrap))
}

// SetSizeMainReflow resizes like SetSize with the caller choosing whether the primary screen reflows.
func (t *Crosswords) SetSizeMainReflow(rows, cols int, mainReflow bool) {
	t.setSize(rows, cols, mainReflow)
}

// setSize is the resize body; only the primary screen reflows, and only when mainReflow is set.
func (t *Crosswords) setSize(rows, cols int, mainReflow bool) {
	cols = max(cols, 1)
	rows = max(rows, 1)
	// Pre-resize geometry for the selection rotate/clear hook.
	oldCols := t.grid.Columns()
	oldLines := t.grid.ScreenLines()
	// Arm reflow-remap tracking only for a screen that carries placements.
	sizeChanged := cols != oldCols || rows != oldLines
	activeGrid := t.PageGrid(t.activePage)
	parkedGrid := t.PageGrid(t.parkedGraphicsPage())
	trackActive := sizeChanged && !isAPIPage(t.activePage) && len(t.graphics) > 0
	trackParked := sizeChanged && len(t.inactiveGraphicsScreen.graphics) > 0
	if trackActive {
		activeGrid.SetTrackReflowRemap(true)
	}
	if trackParked {
		parkedGrid.SetTrackReflowRemap(true)
	}
	preActive, preInactive := newGraphicsRegridFrame(activeGrid), newGraphicsRegridFrame(parkedGrid)
	// Reflow can tear blocks (spec permits losing them): erase the doomed ones first.
	t.eraseBlocksForResize(activeGrid, oldCols, cols, rows)
	t.eraseBlocksForResize(parkedGrid, oldCols, cols, rows)
	for _, g := range t.extraPages {
		t.eraseBlocksForResize(g, oldCols, cols, rows)
	}
	// Ghostty: the primary screen reflows only under DECAWM; the alt and API buffers never reflow
	// (role-gated, not active-gated). The shell-redraw plan belongs to the PRIMARY screen (upstream
	// passes prompt_redraw to it even while the alternate screen is active — prompts live there).
	primaryRedraw := grid.PromptRedrawOff
	if t.osc133.kind != osc133Output {
		primaryRedraw = promptRedrawForResize(t.osc133Redraw)
	}
	t.mainGrid.Resize(mainReflow, rows, cols, primaryRedraw)
	t.inactiveGrid.Resize(false, rows, cols, grid.PromptRedrawOff)
	for _, g := range t.extraPages {
		g.Resize(false, rows, cols, grid.PromptRedrawOff)
	}
	t.tabs = newTabStops(cols)

	// Reset region and margins on every resize; a fit-only clamp strands the region.
	t.resetLeftRightMargins()
	t.scrollStart = 0
	t.scrollEnd = grid.Line(int32(t.grid.ScreenLines()))

	// A column change clears the selection; a row change rotates it by the line delta.
	if s := t.selection; s != nil {
		if cols != oldCols {
			t.ClearSelection()
		} else if delta := rows - oldLines; delta != 0 {
			t.selection = s.Rotate(t.grid, 0, grid.Line(int32(maxLinesFromTwo(oldLines, rows))), -int32(delta))
		}
	}

	// Inline images ride the reflow: re-anchor placements through the row map, drop destroyed ones.
	if trackActive || trackParked {
		t.regridGraphics(preActive, preInactive, activeGrid, parkedGrid, rows-oldLines, cols)
		if trackActive {
			activeGrid.SetTrackReflowRemap(false)
		}
		if trackParked {
			parkedGrid.SetTrackReflowRemap(false)
		}
	}

	t.markFullyDamaged()
}

// maxLinesFromTwo bounds the SetSize selection-rotate range for grow and shrink.
func maxLinesFromTwo(a, b int) int {
	return max(a, b)
}

// damageCursor dirties the cursor's line.
func (t *Crosswords) damageCursor() { t.markLineDirty(int(t.grid.CursorPos().Row)) }

// scrollUpRelative scrolls [origin, scrollEnd) up; freed bottom rows clear to the template.
// archive=false keeps the move inside the viewport (DL) so nothing lands in history.
func (t *Crosswords) scrollUpRelative(origin grid.Line, lines int, archive bool) {
	regionSize := int(t.scrollEnd) - int(t.scrollStart)
	lines = min(lines, regionSize, int(t.scrollEnd)-int(origin))
	if lines <= 0 {
		return
	}
	// Scroll up (DL family): rows move whole, so only blocks torn by the move erase — straddling the origin, split by the dropped band, or crossing the bottom cutoff.
	if t.anyTextBlocks { // hoisted so block-free scrolls skip the closure alloc
		t.eraseBlocksTouching(origin, t.scrollEnd, 0, t.grid.Columns(), t.blankWithBg(t.templateBG()), nil,
			func(lead grid.Pos, w, h int) bool {
				bottom := lead.Row + grid.Line(int32(h-1))
				band := origin + grid.Line(int32(lines))
				return lead.Row < origin ||
					(h > 1 && ((lead.Row < band && bottom >= band) || bottom >= t.scrollEnd-grid.Line(int32(lines))))
			})
	}
	// Rotate the live selection before the grid moves (positions are pre-scroll).
	if s := t.selection; s != nil {
		t.selection = s.Rotate(t.grid, origin, t.scrollEnd, int32(lines))
	}
	if archive {
		t.grid.ScrollUp(origin, t.scrollEnd, lines)
	} else {
		t.grid.ScrollUpInPlace(origin, t.scrollEnd, lines)
	}
	// Kitty placements stay pinned to the viewport on a mid-region scroll; the grid plane archives.
	t.shiftGraphicsAnchors(origin, t.scrollEnd, int32(lines), archive && origin == 0)
	if int(origin) <= 0 {
		// A full-screen archive scroll can reuse the snapshot rows; other full-region moves re-copy.
		if archive && t.scrollEnd == grid.Line(t.grid.ScreenLines()) {
			t.markScrolled(lines)
		} else {
			t.markFullyDamaged()
		}
	} else {
		for l := int(origin); l < int(t.scrollEnd); l++ {
			t.markLineDirty(l)
		}
	}
}

// scrollDownRelative mirrors scrollUpRelative; freed top rows clear to the template.
func (t *Crosswords) scrollDownRelative(origin grid.Line, lines int) {
	regionSize := int(t.scrollEnd) - int(t.scrollStart)
	lines = min(lines, regionSize, int(t.scrollEnd)-int(origin))
	if lines <= 0 {
		return
	}
	// Scroll down (IL family, spec): the moved band carries its blocks down whole, so only blocks straddling the origin or crossing the bottom cutoff erase.
	if t.anyTextBlocks { // hoisted so block-free scrolls skip the closure alloc
		t.eraseBlocksTouching(origin, t.scrollEnd, 0, t.grid.Columns(), t.blankWithBg(t.templateBG()), nil,
			func(lead grid.Pos, w, h int) bool {
				return lead.Row < origin ||
					(h > 1 && lead.Row+grid.Line(int32(h-1)) >= t.scrollEnd-grid.Line(int32(lines)))
			})
	}
	// Rotate the live selection by the (negative) scroll before the grid moves.
	if s := t.selection; s != nil {
		t.selection = s.Rotate(t.grid, origin, t.scrollEnd, -int32(lines))
	}
	t.grid.ScrollDown(origin, t.scrollEnd, lines)
	// Only the grid plane moves with a scroll-down's content; kitty placements float.
	t.shiftGraphicsAnchors(origin, t.scrollEnd, -int32(lines), false)
	for l := int(origin); l < int(t.scrollEnd); l++ {
		t.markLineDirty(l)
	}
	if int(origin) <= 0 {
		t.markFullyDamaged()
	}
}

// wrapline soft-wraps: mark WrapLine, then next line or scroll; no-op without LINE_WRAP.
func (t *Crosswords) wrapline() {
	if !t.mode.Has(ModeLineWrap) {
		return
	}
	cur := t.grid.CursorPos()
	if int(cur.Col) >= int(t.grid.LastColumn()) {
		t.grid.CursorCell().SetWrapLine(true)
	}
	if int(cur.Row)+1 >= int(t.scrollEnd) {
		t.linefeed()
	} else {
		t.damageCursor()
		t.grid.SetCursorPos(grid.NewPos(cur.Row+1, cur.Col))
		t.damageCursor()
	}
	nc := t.grid.CursorPos()
	t.grid.SetCursorPos(grid.NewPos(nc.Row, t.marginLeft))
	t.grid.SetCursorShouldWrap(false)
	t.damageCursor()
	// The row a wrap lands on is a prompt continuation under the 133 prompt/input flow (ghostty printWrap's mark).
	t.markOsc133Wrap()
}

func (t *Crosswords) putTab(count int) {
	// Ghostty's HT is a no-op while a wrap is pending (the parked cursor is at the margin edge).
	if t.grid.CursorShouldWrap() {
		return
	}
	cs := t.charsets[t.activeCharset]
	// DECSLRM: HT stops at the right margin; the parked margin cell keeps taking a tab glyph.
	cols := int(t.marginRightEx)
	if !t.marginsActive() {
		cols = t.grid.Columns()
	}
	pos := t.grid.CursorPos()
	for int(pos.Col) < cols && count != 0 {
		count--
		cellp := t.grid.CellMut(pos)
		if cellp.Char() == 0 {
			// A tab glyph painted onto a block cell is an overwrite: the owner erases whole first (overwrite rules ②/③ extended to HT painting, spec-silent).
			if lead, _, ok := textBlockLeadOf(t.grid, pos); ok {
				t.eraseTextBlockAt(t.grid, lead, t.blankWithBg(t.templateBG()))
				cellp = t.grid.CellMut(pos)
			}
			*cellp = cellp.WithChar(cs.Map('\t'))
		}
		for int(pos.Col)+1 < cols {
			pos.Col++
			if t.tabs.at(int(pos.Col)) {
				break
			}
		}
	}
	t.grid.SetCursorPos(pos)
	t.damageCursor()
}

// backspace is C0 BS shaped as cursor_left(1) so it rides the reverse-wraparound family.
func (t *Crosswords) backspace() {
	if t.wrapMoveMode() != wrapMoveNone {
		t.moveBackwardWrapped(1)
		return
	}
	pos := t.grid.CursorPos()
	limit := t.marginLeft
	if pos.Col < limit {
		// Already left of the margin (CUP-able with DECSLRM armed): clamp at the screen edge instead.
		limit = 0
	}
	if pos.Col > limit {
		t.markLineDirty(int(pos.Row))
		pos.Col--
		t.grid.SetCursorPos(pos)
		t.grid.SetCursorShouldWrap(false)
	}
}

func (t *Crosswords) carriageReturn() {
	pos := t.grid.CursorPos()
	t.markLineDirty(int(pos.Row))
	// DECSLRM: origin mode homes to the margin; else CR lands there only at-or-right of it.
	var col int
	switch {
	case t.mode.Has(ModeOrigin):
		col = int(t.marginLeft)
	case int(pos.Col) >= int(t.marginLeft):
		col = int(t.marginLeft)
	}
	pos.Col = grid.Column(col)
	t.grid.SetCursorPos(pos)
	t.grid.SetCursorShouldWrap(false)
}

// ExecuteCRLF is the fused CR LF the ground scan dispatches for an in-chunk pair; same state and damage as CR then LF.
func (t *Crosswords) ExecuteCRLF() {
	pos := t.grid.CursorPos()
	t.markLineDirty(int(pos.Row))
	var col int
	switch {
	case t.mode.Has(ModeOrigin):
		col = int(t.marginLeft)
	case int(pos.Col) >= int(t.marginLeft):
		col = int(t.marginLeft)
	}
	pos.Col = grid.Column(col)
	t.grid.SetCursorShouldWrap(false)
	next := pos.Row + 1
	switch {
	case next == t.scrollEnd:
		if col >= int(t.marginLeft) && col < int(t.marginRightEx) {
			t.grid.SetCursorPos(pos)
			t.regionScrollUp(t.scrollStart, 1)
			t.markOsc133Land()
			return
		}
	case int(next) < t.grid.ScreenLines():
		t.markLineDirty(int(next))
		pos.Row = next
	}
	t.grid.SetCursorPos(pos)
	// An LF lands a prompt/input-flow continuation row; 133;I ends the input flow at the LF instead.
	t.markOsc133Land()
}

// linefeed advances one row; only a cursor inside the margin slice scrolls.
func (t *Crosswords) linefeed() {
	pos := t.grid.CursorPos()
	next := pos.Row + 1
	if next == t.scrollEnd {
		if int(pos.Col) >= int(t.marginLeft) && int(pos.Col) < int(t.marginRightEx) {
			t.regionScrollUp(t.scrollStart, 1)
			t.markOsc133Land()
		}
	} else if int(next) < t.grid.ScreenLines() {
		t.damageCursor()
		t.grid.SetCursorPos(grid.NewPos(next, pos.Col))
		t.damageCursor()
		t.markOsc133Land()
	}
}

func (t *Crosswords) bell()       { t.delegate.OnBell() }
func (t *Crosswords) substitute() {} // SUB is a no-op (xterm)

func (t *Crosswords) setActiveCharset(idx CharsetIndex) { t.activeCharset = idx }

func (t *Crosswords) configureCharset(idx CharsetIndex, ch StandardCharset) {
	t.charsets[idx] = ch
}

func (t *Crosswords) setHorizontalTabstop() {
	pos := t.grid.CursorPos()
	t.tabs.setAt(int(pos.Col), true)
}

func (t *Crosswords) clearTabs(m TabulationClearMode) {
	switch m {
	case TabClearCurrent:
		t.tabs.setAt(int(t.grid.CursorPos().Col), false)
	case TabClearAll:
		t.tabs.clearAll()
	}
}

// moveForwardTabs is CHT: repeat the margin-bounded HT walk count times.
func (t *Crosswords) moveForwardTabs(count int) {
	cols := int(t.marginRightEx)
	if !t.marginsActive() {
		cols = t.grid.Columns()
	}
	pos := t.grid.CursorPos()
	for range count {
		if int(pos.Col) == cols-1 {
			break
		}
		for c := int(pos.Col) + 1; c < cols; c++ {
			pos.Col = grid.Column(c)
			if t.tabs.at(c) {
				break
			}
		}
	}
	t.grid.SetCursorPos(pos)
	t.damageCursor()
}

func (t *Crosswords) moveBackwardTabs(count int) {
	// Origin mode's walk limit is the DECSLRM left margin; otherwise the screen edge.
	leftLimit := 0
	if t.mode.Has(ModeOrigin) {
		leftLimit = int(t.marginLeft)
	}
	pos := t.grid.CursorPos()
	for range count {
		col := int(pos.Col)
		if col <= leftLimit {
			break
		}
		for c := col - 1; c >= leftLimit; c-- {
			pos.Col = grid.Column(c)
			if t.tabs.at(c) {
				break
			}
		}
	}
	t.grid.SetCursorPos(pos)
	t.damageCursor()
}

// cursorTo honours ORIGIN mode and clamps to the region and viewport.
func (t *Crosswords) cursorTo(line grid.Line, col grid.Column) {
	var yOffset, maxY grid.Line
	if t.mode.Has(ModeOrigin) {
		yOffset = t.scrollStart
		maxY = t.scrollEnd - 1
	} else {
		yOffset = 0
		maxY = t.grid.BottommostLine()
	}
	t.damageCursor()
	row := min(max(line+yOffset, 0), maxY)
	lastCol := t.grid.LastColumn()
	if t.mode.Has(ModeOrigin) {
		// Origin col offset + clamp; default margins reduce to the plain clamp.
		col = grid.Column(min(int(t.marginRightEx)-1, int(col)+int(t.marginLeft)))
	}
	col = min(col, lastCol)
	t.grid.SetCursorPos(grid.NewPos(row, col))
	t.grid.SetCursorShouldWrap(false)
	t.damageCursor()
}

// moveToRow is cursorTo's row-only form; the column is untouched.
func (t *Crosswords) moveToRow(line grid.Line) {
	var yOffset, maxY grid.Line
	if t.mode.Has(ModeOrigin) {
		yOffset = t.scrollStart
		maxY = t.scrollEnd - 1
	} else {
		yOffset = 0
		maxY = t.grid.BottommostLine()
	}
	t.damageCursor()
	row := min(max(line+yOffset, 0), maxY)
	t.grid.SetCursorPos(grid.NewPos(row, t.grid.CursorPos().Col))
	t.grid.SetCursorShouldWrap(false)
	t.damageCursor()
}

func (t *Crosswords) moveUp(rows int) {
	pos := t.grid.CursorPos()
	t.moveToRowClamped(pos.Row - grid.Line(rows))
}

// moveToRowClamped backs CUU/CUD/CNL/CPL/VPR, clamped to margins inside the region.
func (t *Crosswords) moveToRowClamped(line grid.Line) {
	t.damageCursor()
	pos := t.grid.CursorPos()
	lo, hi := grid.Line(0), t.grid.BottommostLine()
	if pos.Row >= t.scrollStart && pos.Row <= t.scrollEnd-1 {
		lo, hi = t.scrollStart, t.scrollEnd-1
	}
	row := min(max(line, lo), hi)
	t.grid.SetCursorPos(grid.NewPos(row, pos.Col))
	t.grid.SetCursorShouldWrap(false)
	t.damageCursor()
}

func (t *Crosswords) moveDown(rows int) {
	pos := t.grid.CursorPos()
	t.moveToRowClamped(pos.Row + grid.Line(rows))
}
func (t *Crosswords) moveDownAndCr(rows int) {
	pos := t.grid.CursorPos()
	// CNL = cursor down + carriage return.
	t.moveToRowClamped(pos.Row + grid.Line(rows))
	t.carriageReturn()
}
func (t *Crosswords) moveUpAndCr(rows int) {
	pos := t.grid.CursorPos()
	t.moveToRowClamped(pos.Row - grid.Line(rows))
	t.carriageReturn()
}
func (t *Crosswords) moveForward(cols grid.Column) {
	pos := t.grid.CursorPos()
	// DECSLRM: CUF clamps at the right margin inside the slice; beyond it runs to the screen edge.
	rightIncl := int(t.marginRightEx) - 1
	last := t.grid.LastColumn()
	if rightIncl >= int(pos.Col) && rightIncl < int(last) {
		last = grid.Column(int32(rightIncl))
	}
	if pos.Col+cols > last {
		pos.Col = last
	} else {
		pos.Col += cols
	}
	t.grid.SetCursorPos(pos)
	t.grid.SetCursorShouldWrap(false)
	t.damageCursor()
}
func (t *Crosswords) moveBackward(cols grid.Column) {
	if t.wrapMoveMode() != wrapMoveNone {
		t.moveBackwardWrapped(int(cols))
		return
	}
	pos := t.grid.CursorPos()
	limit := t.marginLeft
	if pos.Col < limit {
		// Already left of the margin (CUP-able with DECSLRM armed): clamp at the screen edge instead.
		limit = 0
	}
	if int(cols) > int(pos.Col-limit) {
		pos.Col = limit
	} else {
		pos.Col -= cols
	}
	t.grid.SetCursorPos(pos)
	t.grid.SetCursorShouldWrap(false)
	t.damageCursor()
}

// wrapMoveMode picks the cursor-left shape: none, reverse (?45), or reverse-extended (?1045).
type wrapMoveMode uint8

const (
	wrapMoveNone wrapMoveMode = iota
	wrapMoveReverse
	wrapMoveReverseExtended
)

func (t *Crosswords) wrapMoveMode() wrapMoveMode {
	if !t.mode.Has(ModeLineWrap) {
		return wrapMoveNone
	}
	if t.mode.Has(ModeReverseWrapExtended) {
		return wrapMoveReverseExtended
	}
	if t.mode.Has(ModeReverseWrap) {
		return wrapMoveReverse
	}
	return wrapMoveNone
}

// moveBackwardWrapped is the xterm reverse-wraparound walk over the wrap-move mode.
func (t *Crosswords) moveBackwardWrapped(count int) {
	mode := t.wrapMoveMode()
	if count < 1 {
		count = 1
	}
	pos := t.grid.CursorPos()
	if t.grid.CursorShouldWrap() {
		// xterm: the pending wrap consumes one step of the move.
		if count <= 1 {
			t.grid.SetCursorShouldWrap(false)
			return
		}
		count -= 1
		t.grid.SetCursorShouldWrap(false)
	}

	// The walk's left floor is the left margin, or col 0 when the cursor is left of it.
	leftMargin := 0
	if int(pos.Col) >= int(t.marginLeft) {
		leftMargin = int(t.marginLeft)
	}
	rightMargin := max(int(t.marginRightEx)-1, 0)
	top := int(t.scrollStart)
	if mode == wrapMoveReverse && int(pos.Col) == leftMargin && int(pos.Row) <= top {
		pos = grid.NewPos(grid.Line(int32(top)), grid.Column(leftMargin))
		t.wrapAbsSet(pos)
		t.damageCursor()
		return
	}
	for {
		max := int(pos.Col) - leftMargin
		amount := min(count, max)
		count -= amount
		pos.Col = grid.Column(int(pos.Col) - amount)
		t.grid.SetCursorPos(pos)
		if count == 0 {
			break
		}
		if int(pos.Row) == top {
			if mode != wrapMoveReverseExtended {
				break
			}
			// XTREVWRAP2: cross the region top into the bottom-right (scrollEnd exclusive).
			bottomRow := int(t.scrollEnd) - 1
			pos = grid.NewPos(grid.Line(int32(bottomRow)), grid.Column(rightMargin))
			t.wrapAbsSet(pos)
			count -= 1
			continue
		}
		if int(pos.Row) == 0 {
			// Grid top: both modes stop here (xterm crashes; ghostty documents the stop).
			break
		}
		if mode != wrapMoveReverseExtended && !t.rowSoftWrapped(grid.Line(int(pos.Row)-1)) {
			break
		}
		pos = grid.NewPos(grid.Line(int32(int(pos.Row)-1)), grid.Column(rightMargin))
		t.wrapAbsSet(pos)
		count -= 1
	}
	t.grid.SetCursorShouldWrap(false)
	t.damageCursor()
}

// wrapAbsSet lands the cursor at an absolute (row, col) point, clearing the pending wrap.
func (t *Crosswords) wrapAbsSet(pos grid.Pos) {
	t.grid.SetCursorShouldWrap(false)
	t.grid.SetCursorPos(pos)
}

// rowSoftWrapped reports the row's soft-wrap marker (WRAPLINE on the tail cell).
func (t *Crosswords) rowSoftWrapped(row grid.Line) bool {
	last := int(t.grid.Columns()) - 1
	if last < 0 {
		return false
	}
	return t.grid.Cell(grid.NewPos(row, grid.Column(last))).WrapLine()
}
func (t *Crosswords) gotoLine(line grid.Line) {
	// VPA is a row-only move: the column is untouched.
	t.moveToRow(line)
}
func (t *Crosswords) gotoCol(col grid.Column) {
	pos := t.grid.CursorPos()
	// cursorTo adds the origin offset on top, so feed a region-relative row first in origin mode.
	line := pos.Row
	if t.mode.Has(ModeOrigin) {
		line -= t.scrollStart
	}
	t.cursorTo(line, col)
}

// saveCursorPosition snapshots cursor position + template onto the grid's saved-cursor seam; the origin bit rides along (per screen, like ghostty's saved_cursor).
func (t *Crosswords) saveCursorPosition() {
	t.grid.SaveCursor(t.mode.Has(ModeOrigin))
}

func (t *Crosswords) restoreCursorPosition() {
	t.damageCursor()
	// Restore origin from the slot and keep the saved absolute position (ghostty Terminal.zig:2719 — no re-home).
	t.mode = t.mode.Set(ModeOrigin, t.grid.RestoreCursor())
	t.damageCursor()
}

// resetState is RIS; on a console buffer it resets that buffer alone, otherwise it returns to the primary screen before resetting both VT screens.
func (t *Crosswords) resetState() {
	if t.applyingParked || isAPIPage(t.activePage) {
		t.resetPage()
		if !t.applyingParked {
			t.graphicsScreen = graphicsScreen{}
		}
		return
	}
	if t.activePage != grid.PageMain {
		t.switchVT(grid.PageMain)
	}
	t.activeCharset = CharsetG0
	t.charsets = [4]StandardCharset{StdAscii, StdAscii, StdAscii, StdAscii}
	t.singleShift = ssNone
	t.cursorShape = t.defaultCursorShape
	t.mainGrid.Reset()
	t.inactiveGrid.Reset()
	t.pageStates = map[grid.Page]pageState{grid.PageAlt: defaultPageState(t.mainGrid.ScreenLines(), t.mainGrid.Columns(), t.defaultCursorShape)}
	t.activePage = grid.PageMain
	t.grid = t.mainGrid
	t.scrollStart = 0
	t.scrollEnd = grid.Line(int32(t.grid.ScreenLines()))
	t.resetLeftRightMargins()
	t.tabs = newTabStops(t.grid.Columns())
	t.titleStack = t.titleStack[:0]
	t.title = ""
	t.mode = ModeDefault
	t.savedPrivate = nil // ghostty's mode reset clears the XTSAVE slots
	t.markFullyDamaged()
	// RIS resets the kitty keyboard stack and modifyOtherKeys.
	t.resetKeyboardModeState()
	// RIS drops the 133 flow: no shell integration survives a terminal reset.
	t.osc133 = osc133Flow{kind: osc133Output}
	t.osc133Redraw = promptRedrawTrue
	t.ClearSelection()
	t.ClearGraphicsStore()
	// Full reset clears the glossary; DECSTR does not.
	t.glossary.clear()
	// Full reset removes every record; DECSTR does not.
	t.resetProgramStatus()
	// RIS restores the checksum option bits to the seeded default; DECSTR mirrors it.
	t.xtChecksumFlags = t.xtChecksumFlagsDefault
	// Conformance level and the DECRQSS echo states return to their defaults.
	t.resetQueryState()
	// RIS is the only path returning protection to off.
	t.protectedMode = protectedModeOff
	// RIS wipes every cell, block state included.
	t.anyTextBlocks = false
	// RIS drops the in-flight kitty notification assembly.
	t.osc99Pending = nil
	t.osc99Reported = nil
	if t.dnd72 != nil {
		t.dnd72.chunking = DND72Chunking{}
	}
}

// marginsActive reports whether the DECSLRM slice differs from the full screen.
func (t *Crosswords) marginsActive() bool {
	return t.marginLeft > 0 || int(t.marginRightEx) < t.grid.Columns()
}

// resetLeftRightMargins clears the margins, leaving DECLRMM (?69) alone.
func (t *Crosswords) resetLeftRightMargins() {
	t.marginLeft = 0
	t.marginRightEx = grid.Column(int32(t.grid.Columns()))
}

// setLeftAndRightMargin is DECSLRM, gated behind DECLRMM; degenerate requests are rejected.
func (t *Crosswords) setLeftAndRightMargin(left, right int) {
	if !t.mode.Has(ModeLeftRightMargin) {
		return
	}
	// A tracked conformance level below VT420 (61..63) has no DECSLRM (DECSCL's level wording; esctest pins level 3).
	if t.conformanceLevel != 0 && t.conformanceLevel < 64 {
		return
	}
	cols := t.grid.Columns()
	if left < 1 {
		left = 1
	}
	if right == 0 || right > cols {
		right = cols
	}
	if left >= right {
		return
	}
	t.marginLeft = grid.Column(int32(left - 1))
	t.marginRightEx = grid.Column(int32(right))
	t.cursorTo(0, 0)
}

// rotateColumnSlice moves the DECSLRM slice; boundary seams cut before the snapshot.
func (t *Crosswords) rotateColumnSlice(origin grid.Line, lines int, down bool) {
	if lines <= 0 {
		return
	}
	first := max(int(origin), 0)
	last := min(int(t.scrollEnd), t.grid.ScreenLines())
	if first >= last {
		return
	}
	count := min(lines, last-first)
	if count <= 0 {
		return
	}
	left := int(t.marginLeft)
	rightEx := int(t.marginRightEx)
	if rightEx <= left {
		return
	}
	width := rightEx - left
	blank := t.blankWithBg(t.templateBG())
	// Slice move (IL/DL with margins): blocks torn by the move erase whole — astride a slice edge or the region top, split by the dropped band, or cut by the bottom.
	if t.anyTextBlocks { // hoisted so block-free slice moves skip the closure alloc
		t.eraseBlocksTouching(grid.Line(int32(first)), grid.Line(int32(last)), left, rightEx, blank, nil,
			func(lead grid.Pos, w, h int) bool {
				bottom := int(lead.Row) + h - 1
				band := first + count
				if down {
					return int(lead.Col) < left || int(lead.Col)+w > rightEx ||
						int(lead.Row) < first ||
						(h > 1 && bottom >= last-count)
				}
				return int(lead.Col) < left || int(lead.Col)+w > rightEx ||
					int(lead.Row) < first ||
					(h > 1 && ((int(lead.Row) < band && bottom >= band) || bottom >= last-count))
			})
	}
	// Cut both boundary seams before the snapshot so the shift cannot orphan a wide half.
	for l := first; l < last; l++ {
		line := grid.Line(int32(l))
		t.splitWideSeam(line, left, blank)
		t.splitWideSeam(line, rightEx, blank)
	}
	// Snapshot the slice in row-major order, then write it back shifted.
	rows := last - first
	buf := make([]grid.Cell, rows*width)
	prompts := make([]grid.SemanticPrompt, rows)
	for l := first; l < last; l++ {
		row := t.grid.Row(grid.Line(int32(l)))
		prompts[l-first] = row.SemanticPrompt
		src := row.Range(grid.Column(left), grid.Column(rightEx))
		copy(buf[(l-first)*width:], src)
	}
	for l := first; l < last; l++ {
		var srcIdx int
		if down {
			srcIdx = (l - first) - count
		} else {
			srcIdx = (l - first) + count
		}
		row := t.grid.Row(grid.Line(int32(l)))
		dst := row.MutRange(grid.Column(left), grid.Column(rightEx))
		for j := range dst {
			if srcIdx >= 0 && srcIdx < rows {
				dst[j] = buf[srcIdx*width+j]
			} else {
				dst[j] = blank
			}
		}
		if srcIdx >= 0 && srcIdx < rows {
			row.SemanticPrompt = prompts[l-first].Combine(prompts[srcIdx])
		}
		t.markLineDirty(l)
	}
	// The selection is line-indexed; a partial-width shift moves it the same line delta.
	if s := t.selection; s != nil {
		delta := int32(count)
		if !down {
			delta = -delta
		}
		t.selection = s.Rotate(t.grid, grid.Line(int32(first)), t.scrollEnd, delta)
	}
}

// regionScrollUp: margins make it a column-slice move, else the archiving scroll.
func (t *Crosswords) regionScrollUp(origin grid.Line, lines int) {
	if t.marginsActive() {
		t.rotateColumnSlice(origin, lines, false)
		return
	}
	t.scrollUpRelative(origin, lines, true)
}

// regionScrollDown mirrors regionScrollUp for the IL/SD/RI scroll direction.
func (t *Crosswords) regionScrollDown(origin grid.Line, lines int) {
	if t.marginsActive() {
		t.rotateColumnSlice(origin, lines, true)
		return
	}
	t.scrollDownRelative(origin, lines)
}

// setScrollingRegion is DECSTBM; a degenerate region leaves both untouched.
func (t *Crosswords) setScrollingRegion(top, bottom int) {
	screenLines := t.grid.ScreenLines()
	// VT params are 1-based; 0/absent means default.
	if top == 0 {
		top = 1
	}
	if bottom == 0 {
		bottom = screenLines
	}
	// Degenerate (invalid) region: reject with no change.
	if top >= bottom {
		return
	}
	// scrollEnd is exclusive, scrollStart 0-based; both clamp to the screen line count.
	t.scrollStart = grid.Line(min(int32(top-1), int32(screenLines)))
	t.scrollEnd = grid.Line(min(int32(bottom), int32(screenLines)))
	// DECSTBM moves the cursor to the home position.
	t.cursorTo(0, 0)
}

// decaln is DECALN: fill with E using DEFAULT cells, not the SGR template.
func (t *Crosswords) decaln() {
	screenLines := t.grid.ScreenLines()
	cols := t.grid.Columns()
	// Ghostty also clears origin, resets the scroll region to full screen, and homes the cursor.
	t.mode &^= ModeOrigin
	t.resetLeftRightMargins()
	t.setScrollingRegion(1, 0) // full screen; homes the cursor
	for row := range screenLines {
		for col := range cols {
			*t.grid.CellMut(grid.NewPos(grid.Line(int32(row)), grid.Column(col))) = grid.MakeCell('E', 0, 0, 0, grid.WideNarrow)
		}
	}
	t.markFullyDamaged()
}

func (t *Crosswords) insertBlank(count int) {
	bg := t.templateBG()
	blank := t.blankWithBg(bg)
	cols := t.grid.Columns()
	pos := t.grid.CursorPos()
	// DECSLRM: the insert fills to the right margin and a cursor outside the slice is a no-op.
	if t.marginsActive() {
		t.grid.SetCursorShouldWrap(false)
		if !t.inColumnSlice(pos) {
			return
		}
		cols = int(t.marginRightEx)
	}
	source := int(pos.Col)
	if count > cols-source {
		count = cols - source
	}
	destination := min(source+count, cols)
	numCells := cols - destination
	// ICH (spec): blocks intersecting the shifted span erase whole unless they ride it.
	t.eraseBlocksTouching(pos.Row, pos.Row+1, source, cols, blank, nil,
		func(lead grid.Pos, w, h int) bool {
			return h > 1 || int(lead.Col) < source || int(lead.Col)+w > cols-count
		})
	// The insert splits wide pairs at source and tail; clear the trailing source-wide lead.
	t.splitWideSeam(pos.Row, source, blank)
	t.splitWideSeam(pos.Row, cols, blank)
	if numCells > 0 {
		lastSrc := source + numCells - 1
		if t.grid.Cell(grid.NewPos(pos.Row, grid.Column(lastSrc))).Wide() == grid.WideWide {
			t.clearPairPreservingWrapline(pos.Row, lastSrc, blank)
		}
	}
	row := t.grid.Row(pos.Row)
	slc := row.MutRange(grid.Column(0), grid.Column(cols))
	for off := numCells - 1; off >= 0; off-- {
		slc[destination+off], slc[source+off] = slc[source+off], slc[destination+off]
	}
	for i := source; i < destination; i++ {
		slc[i] = blank
	}
	t.markLineDirty(int(pos.Row))
}

func (t *Crosswords) deleteChars(count int) {
	cols := t.grid.Columns()
	bg := t.templateBG()
	blank := t.blankWithBg(bg)
	pos := t.grid.CursorPos()
	// DECSLRM: the delete shifts within the slice; a cursor outside it is a no-op.
	if t.marginsActive() {
		if !t.inColumnSlice(pos) {
			return
		}
		cols = int(t.marginRightEx)
	}
	if count > cols {
		count = cols
	}
	start := int(pos.Col)
	end := min(start+count, cols-1)
	// A delete splits wide pairs at start, the span end, and the row tail.
	boundary := min(start+count, cols)
	// DCH (spec): blocks astride the cut or the slice edge erase whole; innards ride.
	t.eraseBlocksTouching(pos.Row, pos.Row+1, start, cols, blank, nil,
		func(lead grid.Pos, w, h int) bool {
			return h > 1 || int(lead.Col) < start ||
				(int(lead.Col) < boundary && int(lead.Col)+w > boundary) ||
				int(lead.Col)+w > cols
		})
	t.splitWideSeam(pos.Row, start, blank)
	t.splitWideSeam(pos.Row, boundary, blank)
	t.splitWideSeam(pos.Row, cols, blank)
	numCells := cols - end
	row := t.grid.Row(pos.Row)
	slc := row.MutRange(grid.Column(start), grid.Column(cols))
	relEnd := end - start
	for off := range numCells {
		slc[off], slc[relEnd+off] = slc[relEnd+off], slc[off]
	}
	cut := max(cols-start-count, 0)
	for i := cut; i < cols-start; i++ {
		slc[i] = blank
	}
	// Ghostty resets soft-wrap on the acting path; margin-gated for the baseline.
	if t.marginsActive() {
		t.grid.SetCursorShouldWrap(false)
	}
	t.markLineDirty(int(pos.Row))
}

func (t *Crosswords) eraseChars(count int) {
	bg := t.templateBG()
	blank := t.blankWithBg(bg)
	pos := t.grid.CursorPos()
	start := int(pos.Col)
	cols := t.grid.Columns()
	end := min(start+count, cols)
	// ECH (spec): any block intersecting the erased cells erases whole; guarded cells under a selective erase do not count as touches.
	var keep func(grid.Cell) bool
	if t.skipProtectedCells(false) {
		keep = keepUnprotected
	}
	t.eraseBlocksTouching(pos.Row, pos.Row+1, start, end, blank, keep, nil)
	// An erase across a wide pair splits it at the seams before the fill.
	t.splitWideSeam(pos.Row, start, blank)
	t.splitWideSeam(pos.Row, end, blank)
	// ECH honors protection only under the ISO-remembered class.
	t.fillCells(pos.Row, start, end, blank, t.skipProtectedCells(false))
	t.markLineDirty(int(pos.Row))
}

// inColumnSlice reports whether the cursor's column is inside the DECSLRM slice.
func (t *Crosswords) inColumnSlice(pos grid.Pos) bool {
	return int(pos.Col) >= int(t.marginLeft) && int(pos.Col) < int(t.marginRightEx)
}

// cursorInScrollRegion is the DECIC/DECDC gate: column inside the slice, row inside the region.
func (t *Crosswords) cursorInScrollRegion() bool {
	pos := t.grid.CursorPos()
	return t.inColumnSlice(pos) && int(pos.Row) >= int(t.scrollStart) && int(pos.Row) < int(t.scrollEnd)
}

// insertColumns is DECIC: a blank column at the cursor in every region row.
func (t *Crosswords) insertColumns(count int) {
	t.forEachRegionRow(func() { t.insertBlank(count) })
}

// deleteColumns is DECDC: count columns deleted at the cursor in every region row.
func (t *Crosswords) deleteColumns(count int) {
	t.forEachRegionRow(func() { t.deleteChars(count) })
}

// forEachRegionRow runs a column op per region row, restoring the cursor and wrap state.
func (t *Crosswords) forEachRegionRow(op func()) {
	if !t.cursorInScrollRegion() {
		return
	}
	pos := t.grid.CursorPos()
	shouldWrap := t.grid.CursorShouldWrap()
	for row := int(t.scrollStart); row < int(t.scrollEnd); row++ {
		t.grid.SetCursorPos(grid.NewPos(grid.Line(int32(row)), pos.Col))
		op()
	}
	t.grid.SetCursorPos(pos)
	t.grid.SetCursorShouldWrap(shouldWrap)
}

// backIndex is DECBI: one step left; at the left margin the region shifts one column right.
func (t *Crosswords) backIndex() {
	t.grid.SetCursorShouldWrap(false)
	pos := t.grid.CursorPos()
	if int(pos.Col) == int(t.marginLeft) {
		t.insertColumns(1)
		return
	}
	if pos.Col > 0 {
		t.damageCursor()
		pos.Col--
		t.grid.SetCursorPos(pos)
	}
}

// forwardIndex is DECFI: one step right; at the right margin the region shifts one column left.
func (t *Crosswords) forwardIndex() {
	t.grid.SetCursorShouldWrap(false)
	pos := t.grid.CursorPos()
	if int(pos.Col) == int(t.marginRightEx)-1 {
		// The scroll deletes at the left margin, not under the cursor.
		shouldWrap := t.grid.CursorShouldWrap()
		t.grid.SetCursorPos(grid.NewPos(pos.Row, t.marginLeft))
		t.deleteColumns(1)
		t.grid.SetCursorPos(pos)
		t.grid.SetCursorShouldWrap(shouldWrap)
		return
	}
	if int(pos.Col) < t.grid.Columns()-1 {
		t.damageCursor()
		pos.Col++
		t.grid.SetCursorPos(pos)
	}
}

func (t *Crosswords) insertBlankLines(lines int) {
	// DECSLRM: IL needs the cursor inside the slice in both axes; margins make it a slice move.
	pos := t.grid.CursorPos()
	if int(pos.Row) >= int(t.scrollStart) && int(pos.Row) < int(t.scrollEnd) && t.inColumnSlice(pos) {
		if t.marginsActive() {
			t.rotateColumnSlice(pos.Row, lines, true)
		} else {
			t.scrollDownRelative(pos.Row, lines)
		}
		t.clearRowWrapAbove(pos.Row) // the row above now precedes fresh blanks: its soft-wrap claim is stale (xterm keeps it; VTE/iTerm2/ghostty drop it)
		if !t.marginsActive() {
			t.clearRowWrap(t.scrollEnd - 1) // the moved tail's old successor was pushed out of the region
		}
	}
}

// clearRowWrapAbove drops the wrap claim on the row above `l` after IL/DL moved the band below it — copying would join lines that were never one line, and a reflow would fuse them for good.
func (t *Crosswords) clearRowWrapAbove(l grid.Line) {
	t.clearRowWrap(l - 1)
}

// clearRowWrap drops the soft-wrap claim on row l after its successor changed.
func (t *Crosswords) clearRowWrap(l grid.Line) {
	if l < 0 || int(l) >= t.grid.ScreenLines() {
		return
	}
	row := t.grid.Row(l)
	for i := range row.Inner {
		if row.Inner[i].Marks().Has(grid.FlagWrapLine) {
			row.Inner[i].SetWrapLine(false)
		}
	}
}

func (t *Crosswords) deleteLines(lines int) {
	pos := t.grid.CursorPos()
	if int(pos.Row) < int(t.scrollStart) || int(pos.Row) >= int(t.scrollEnd) || !t.inColumnSlice(pos) {
		return
	}
	clamped := min(lines, int(t.scrollEnd)-int(pos.Row))
	if t.marginsActive() {
		t.rotateColumnSlice(pos.Row, clamped, false)
	} else {
		t.scrollUpRelative(pos.Row, clamped, false)
	}
	if clamped > 0 {
		t.clearRowWrapAbove(pos.Row) // the deleted band carried the old successor away: the row above's soft-wrap claim is stale
		if !t.marginsActive() && clamped < int(t.scrollEnd)-int(pos.Row) {
			t.clearRowWrap(t.scrollEnd - grid.Line(clamped) - 1) // the last moved row now precedes a blank
		}
	}
}

// scrollUp services SU/SD on the whole region regardless of the cursor.
func (t *Crosswords) scrollUp(lines int) {
	if t.marginsActive() {
		t.rotateColumnSlice(t.scrollStart, lines, false)
		return
	}
	t.scrollUpRelative(t.scrollStart, lines, true)
}
func (t *Crosswords) scrollDown(lines int) {
	if t.marginsActive() {
		t.rotateColumnSlice(t.scrollStart, lines, true)
		return
	}
	t.scrollDownRelative(t.scrollStart, lines)
}

type protectedModeClass uint8

const (
	protectedModeOff protectedModeClass = iota
	protectedModeISO
	protectedModeDEC
)

// setProtectedMode arms the pen and remembers the class; off only clears the pen.
func (t *Crosswords) setProtectedMode(m protectedModeClass) {
	switch m {
	case protectedModeOff:
		t.setPenProtected(false)
	case protectedModeISO:
		t.protectedMode = protectedModeISO
		t.setPenProtected(true)
	case protectedModeDEC:
		t.protectedMode = protectedModeDEC
		t.setPenProtected(true)
	}
}

// setPenProtected toggles the template's FlagProtected mark, which write paths and fills consult.
func (t *Crosswords) setPenProtected(on bool) {
	tmpl := t.grid.CursorTemplate()
	if on {
		*tmpl = tmpl.AddMarks(grid.FlagProtected)
	} else {
		*tmpl = tmpl.WithMarks(tmpl.Marks() &^ grid.FlagProtected)
	}
}

// skipProtectedCells: the remembered ISO class or the DECSEL/DECSED request flag.
func (t *Crosswords) skipProtectedCells(requested bool) bool {
	return t.protectedMode == protectedModeISO || requested
}

// fillCells overwrites [left, right), skipping FlagProtected cells when asked.
func (t *Crosswords) fillCells(l grid.Line, left, right int, fill grid.Cell, skipProtected bool) {
	row := t.grid.Row(l)
	cols := t.grid.Columns()
	left = max(0, min(left, cols))
	right = max(0, min(right, cols))
	// Def-fill of a zero range writes nothing: blank row or the zero tail already matches.
	if fill == 0 && !skipProtected {
		if row.Blank() || (row.TailZero() && left >= row.Occ()) {
			return
		}
		if right == cols {
			row.ClearTail(grid.Column(left))
			return
		}
	}
	slc := row.MutRange(grid.Column(left), grid.Column(right))
	if !skipProtected {
		for i := range slc {
			slc[i] = fill
		}
		return
	}
	for i := range slc {
		if !slc[i].HasProtected() {
			slc[i] = fill
		}
	}
}

// fillUnprotectedRegion walks rows cell-by-cell so guarded cells survive a region erase.
func (t *Crosswords) fillUnprotectedRegion(start, end grid.Line, fill grid.Cell) {
	for l := start; l < end; l++ {
		t.fillCells(l, 0, t.grid.Columns(), fill, true)
	}
}

// clearLine is EL with the selective-erase flag (DECSEL's `?` arm passes selective=true).
func (t *Crosswords) clearLine(m LineClearMode, selective bool) {
	bg := t.templateBG()
	blank := t.blankWithBg(bg)
	pos := t.grid.CursorPos()
	shouldWrap := t.grid.CursorShouldWrap()
	var left, right int
	switch m {
	case LineClearRight:
		if shouldWrap {
			return
		}
		left = int(pos.Col)
		right = t.grid.Columns()
	case LineClearLeft:
		left = 0
		right = int(pos.Col) + 1
	case LineClearAll:
		left = 0
		right = t.grid.Columns()
	}
	if right > t.grid.Columns() {
		right = t.grid.Columns()
	}
	// EL (spec): like ECH — any block intersecting the erased cells erases whole.
	var keep func(grid.Cell) bool
	if t.skipProtectedCells(selective) {
		keep = keepUnprotected
	}
	t.eraseBlocksTouching(pos.Row, pos.Row+1, left, right, blank, keep, nil)
	// A line clear across a wide-pair boundary splits it — clear the whole char at the seams.
	t.splitWideSeam(pos.Row, left, blank)
	t.splitWideSeam(pos.Row, right, blank)
	// The DECSEL request or the remembered ISO class skips guarded cells.
	t.fillCells(pos.Row, left, right, blank, t.skipProtectedCells(selective))
	// No dirty mark when the erase provably wrote nothing.
	if blank != 0 || !t.grid.Row(pos.Row).Blank() {
		t.markLineDirty(int(pos.Row))
	}
	// A clear intersecting the selection's cursor line drops it.
	if s := t.selection; s != nil && s.IntersectsRange(rngIncl(pos.Row, pos.Row)) {
		t.ClearSelection()
	}
	// The cleared line's atlas placements drop; floating kitty placements persist.
	t.dropAtlasGraphicsRows(int(pos.Row), int(pos.Row)+1)
}

// clearScreen is ED with the selective-erase flag (DECSED's `?` arm passes selective=true).
func (t *Crosswords) clearScreen(m ClearMode, selective bool) {
	bg := t.templateBG()
	blank := t.blankWithBg(bg)
	screenLines := t.grid.ScreenLines()
	pos := t.grid.CursorPos()
	// Protection: remembered ISO class or the DECSED request gates the whole ED family.
	skip := t.skipProtectedCells(selective)
	// ED (spec): any block intersecting the erased region erases whole; guarded cells under a selective erase do not count as touches.
	var keep func(grid.Cell) bool
	if skip {
		keep = keepUnprotected
	}
	// markLineDirtyForErase skips a proven no-op erase (already-blank row under def fill).
	markLineDirtyForErase := func(l int) {
		if blank == 0 && t.grid.Row(grid.Line(int32(l))).Blank() {
			return
		}
		t.markLineDirty(l)
	}
	switch m {
	case ClearAbove:
		if pos.Row > 0 {
			t.eraseBlocksTouching(0, pos.Row, 0, t.grid.Columns(), blank, keep, nil)
			if skip {
				t.fillUnprotectedRegion(0, pos.Row, blank)
			} else {
				t.grid.ResetRegion(0, pos.Row)
			}
		}
		end := min(int(pos.Col)+1, t.grid.Columns())
		// The cursor-row partial erase splits a wide pair at col 0 and end.
		t.eraseBlocksTouching(pos.Row, pos.Row+1, 0, end, blank, keep, nil)
		t.splitWideSeam(pos.Row, 0, blank)
		t.splitWideSeam(pos.Row, end, blank)
		t.fillCells(pos.Row, 0, end, blank, skip)
		for l := 0; l <= int(pos.Row); l++ {
			markLineDirtyForErase(l)
		}
		// Drop the selection if it intersects [0, cursor.row].
		if s := t.selection; s != nil && s.IntersectsRange(rngIncl(0, pos.Row)) {
			t.ClearSelection()
		}
		// The erased lines' atlas placements go with their content.
		t.dropAtlasGraphicsRows(0, int(pos.Row)+1)
	case ClearBelow:
		// The cursor-row tail erase splits a wide pair at cursor.col.
		t.eraseBlocksTouching(pos.Row, pos.Row+1, int(pos.Col), t.grid.Columns(), blank, keep, nil)
		t.splitWideSeam(pos.Row, int(pos.Col), blank)
		t.fillCells(pos.Row, int(pos.Col), t.grid.Columns(), blank, skip)
		if int(pos.Row) < screenLines-1 {
			t.eraseBlocksTouching(pos.Row+1, grid.Line(int32(screenLines)), 0, t.grid.Columns(), blank, keep, nil)
			if skip {
				t.fillUnprotectedRegion(pos.Row+1, grid.Line(int32(screenLines)), blank)
			} else {
				t.grid.ResetRegion(pos.Row+1, grid.Line(int32(screenLines)))
			}
		}
		for l := int(pos.Row); l < screenLines; l++ {
			markLineDirtyForErase(l)
		}
		// Drop the selection if it intersects [cursor.row, screen_lines).
		if s := t.selection; s != nil && s.IntersectsRange(rng(pos.Row, grid.Line(int32(screenLines)))) {
			t.ClearSelection()
		}
		// The erased rows' placements drop; kitty floats a partial erase, ClearAll takes it too.
		t.dropAtlasGraphicsRows(int(pos.Row), screenLines)
	case ClearAll:
		archived := 0
		if skip {
			// Guarded cells force the slow cell-by-cell walk (no fast whole-region reset).
			t.fillUnprotectedRegion(0, grid.Line(int32(screenLines)), blank)
			t.markFullyDamaged()
		} else if t.activePage != grid.PageMain {
			// Alt-screen clear is a plain wipe unless already blank-for-reset.
			if !t.grid.RegionIsDefBlank(0, grid.Line(int32(screenLines))) || t.selection != nil {
				t.grid.ResetRegion(0, grid.Line(int32(screenLines)))
				t.markFullyDamaged()
			}
		} else if t.atOsc133Running() {
			// While a command's output flows (OSC 133;C/D on a live integration), the erase comes from the command,
			// not from Ctrl+L at a prompt (ghostty 1.1): macOS `clear` sends erase-scrollback + erase-screen and
			// would scroll the prompt it just erased into the history. Plain wipe, no archive.
			if !t.grid.RegionIsDefBlank(0, grid.Line(int32(screenLines))) || t.selection != nil {
				t.grid.ResetRegion(0, grid.Line(int32(screenLines)))
			}
			t.markFullyDamaged()
		} else {
			// Main-screen clear archives the content rows into scrollback; a blank viewport books no damage.
			var changed bool
			archived, changed = t.grid.ClearViewport()
			if changed || t.selection != nil {
				t.markFullyDamaged()
			}
		}
		// A full clear invalidates any selection.
		t.ClearSelection()
		// Every placement on the wiped screen dies, kitty direct included.
		t.dropGraphicsRows(0, screenLines)
		// History survivors follow the archive shift or paint offset by the archived count.
		if archived > 0 {
			t.shiftGraphicsAnchors(0, grid.Line(int32(screenLines)), int32(archived), true)
		}
	case ClearSaved:
		if t.grid.HistorySize() > 0 {
			// Placements the scroll pushed into history follow the purge — kitty direct included.
			t.dropHistoryGraphics()
			t.grid.ClearHistory()
			t.markFullyDamaged()
			// Drop the selection if it intersects history.
			if s := t.selection; s != nil && s.IntersectsRange(rngTo(0)) {
				t.ClearSelection()
			}
		}
	}
}

// reverse_index: at the region top scroll down 1 (inside the slice only), else move up clamped.
func (t *Crosswords) reverseIndex() {
	pos := t.grid.CursorPos()
	if pos.Row == t.scrollStart &&
		int(pos.Col) >= int(t.marginLeft) && int(pos.Col) < int(t.marginRightEx) {
		t.regionScrollDown(t.scrollStart, 1)
	} else {
		t.damageCursor()
		next := max(pos.Row-1, 0)
		t.grid.SetCursorPos(grid.NewPos(next, pos.Col))
		t.damageCursor()
	}
}
