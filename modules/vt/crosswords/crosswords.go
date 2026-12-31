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
	// kittyImplicit marks images sent without i=/I= (freed with their last placement).
	kittyImplicit map[uint32]struct{}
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
	// clusterJoinBuffer is continueCluster's reusable UTF-8 encoder, main-loop only.
	clusterJoinBuffer []byte
	// variationScratch is filterVariationSelectors's reusable drop buffer, main-loop only.
	variationScratch []rune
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
	// shellStatus is the OSC 133 shell activity/result snapshot (shell_status.go).
	shellStatus ShellStatus
	// osc133Redraw is the A/N redraw= option: the shell-redraw mode a resize
	// blanks prompts by; separate from the flow so 133;D does not drop it.
	osc133Redraw promptRedrawMode
	// pendingCommand is the OSC 633;E command line waiting for 633;C.
	pendingCommand      string
	replica             bool
	resetGen            uint64
	commandLine         string
	commandLineExpanded string
	commandRunning      bool
	promptSpecialKey    bool
	promptClickEvents   uint8
	userVars            []UserVar
	notifySupport       NotifySupport
	notifySupportSet    bool
	osc99Live           []string
	osc99LiveInfo       map[string]osc99LiveInfo
	// pointers holds the per-screen OSC 22 shape stacks; nil until the first OSC 22.
	pointers                                 map[grid.Page]*pointerStack
	pointerConfigured                        bool
	pointerDefaultShape, pointerGrabbedShape PointerShape
	// osc133InputSaved holds the shell modes a running command changed; restored when it ends.
	osc133InputSaved   bool
	osc133PasteEvents  bool
	osc133EndsReported bool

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
	// fileTransfers is the OSC 5113 state; disabled by default.
	fileTransfers fileTransferState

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
	// apcMaxBytes/apcHook receive unclaimed APC bodies when set (0 = off).
	apcMaxBytes int
	apcHook     func(data []byte, truncated bool)

	// glossary is the Glyph Protocol store with FIFO eviction, cleared by RIS alone.
	glossary glyphGlossary

	// glyphSystemProbe is the q query's system-bit answer; must be a pure cmap read.
	glyphSystemProbe func(rune) bool
	// glyphGraphemeProbe is the q;grapheme= system answer; nil omits cap=grapheme.
	glyphGraphemeProbe func([]rune) bool
	// glyphFormatsOverride pins the s/r format set (e.g. external browser renderer); nil means the registered Go formats.
	glyphFormatsOverride []uint8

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
	// suppressJoin stops Print's cross-frame continuation while a deliberately split orphan modifier prints.
	suppressJoin bool
	// pendingPrepend holds a trailing Prepend cluster until the codepoint it glues to arrives (GB9b).
	pendingPrepend []rune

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

// CompressScrollback packs idle scrollback pages of every managed screen.
func (t *Crosswords) CompressScrollback() (packed, rawBytes, storedBytes int) {
	seen := map[*grid.Grid]bool{}
	for _, g := range []*grid.Grid{t.grid, t.mainGrid, t.inactiveGrid} {
		if g == nil || seen[g] {
			continue
		}
		seen[g] = true
		p, r, s := g.CompressHistory()
		packed += p
		rawBytes += r
		storedBytes += s
	}
	for _, g := range t.extraPages {
		if g == nil || seen[g] {
			continue
		}
		seen[g] = true
		p, r, s := g.CompressHistory()
		packed += p
		rawBytes += r
		storedBytes += s
	}
	return packed, rawBytes, storedBytes
}

// ParserAtGround reports whether the terminal can be snapshotted as a byte stream: parser at ground with no in-flight chunked kitty transmission.
func (t *Crosswords) ParserAtGround() bool {
	return t.parser.AtGround() && len(t.kittyChunked) == 0
}

// Mode returns the current mode bitset.
func (t *Crosswords) Mode() Mode { return t.mode }

// CommandLine returns the active OSC 133 ;C command line.
func (t *Crosswords) CommandLine() string { return t.commandLine }

// CommandLineExpanded returns the alias-expanded OSC 133 ;C command line.
func (t *Crosswords) CommandLineExpanded() string { return t.commandLineExpanded }

// cellTemplate returns a template copy — the lazy pen's single sync funnel for interning.
func (t *Crosswords) cellTemplate() grid.Cell {
	t.grid.SyncPenStyle()
	c := *t.grid.CursorTemplate()
	if t.osc133.kind != osc133Output {
		c = c.AddMarks(grid.FlagSemanticNonOutput)
	} else {
		c = c.WithMarks(c.Marks() &^ grid.FlagSemanticNonOutput)
	}
	return c
}

// blankWithBg is the erase-cell primitive: a blank carrying only the template's background.
func (t *Crosswords) blankWithBg(bg grid.Color) grid.Cell {
	// bg-only packed form encodes natively, zero style-table traffic.
	return grid.BackgroundCell(bg)
}

// templateBG resolves the pen background; a pen-value read, no template-id resolve.
func (t *Crosswords) templateBG() grid.Color { return t.penStyle().BG }

// markLineDirty dirties a viewport line (0-based, must be in [0, screen_lines)).
func (t *Crosswords) markLineDirty(line int) {
	if line >= 0 && line < t.grid.ScreenLines() {
		t.grid.Row(grid.Line(int32(line))).SetDirty(true)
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

// SetReplica marks the model as a host-replayed copy whose resizes never simulate shell prompt redraw.
func (t *Crosswords) SetReplica(on bool) { t.replica = on }

// ResetGen counts RIS resets so hosts can drop anchored overlays.
func (t *Crosswords) ResetGen() uint64 { return t.resetGen }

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
	if len(t.graphics) != 0 {
		t.shiftGraphicsAnchors(origin, t.scrollEnd, int32(lines), archive && origin == 0)
	}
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
	if len(t.graphics) != 0 {
		t.shiftGraphicsAnchors(origin, t.scrollEnd, -int32(lines), false)
	}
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
	t.clearPendingPrepend()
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

// index advances one row and drops the pending wrap; only a cursor inside the margin slice scrolls.
func (t *Crosswords) index() {
	t.grid.SetCursorShouldWrap(false)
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

// linefeed is LF/VT/FF: an index, and a carriage return too in LNM (mode 20).
func (t *Crosswords) linefeed() {
	t.index()
	if t.mode.Has(ModeLineFeedNewLine) {
		t.carriageReturn()
	}
}

func (t *Crosswords) bell()       { t.delegate.OnBell() }
func (t *Crosswords) substitute() {} // SUB is a no-op (xterm)

// resetState is RIS; on a console buffer it resets that buffer alone, otherwise it returns to the primary screen before resetting both VT screens.
func (t *Crosswords) resetState() {
	t.resetGen++
	t.clearPendingPrepend()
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
	clear(t.titleStack)
	t.titleStack = t.titleStack[:0]
	t.title = ""
	was132 := t.mode.Has(ModeEnableMode3) && t.mode.Has(ModeColumn132)
	t.mode = ModeDefault
	t.savedPrivate = nil // ghostty's mode reset clears the XTSAVE slots
	t.markFullyDamaged()
	// RIS resets the kitty keyboard stack and modifyOtherKeys.
	t.resetKeyboardModeState()
	// RIS drops the 133 flow: no shell integration survives a terminal reset.
	t.osc133 = osc133Flow{kind: osc133Output}
	t.osc133Redraw = promptRedrawTrue
	t.osc133InputSaved = false
	t.osc133PasteEvents = false
	t.osc133EndsReported = false
	t.updateShellStatus(ShellStatus{})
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
	t.osc99Live = nil
	t.osc99LiveInfo = nil
	if t.dnd72 != nil {
		t.dnd72.chunking = DND72Chunking{}
	}
	t.kittyClip.write = nil
	t.kittyClip.pastes = nil
	t.pointers = nil
	t.commandLine = ""
	t.commandLineExpanded = ""
	t.commandRunning = false
	t.pendingCommand = ""
	t.promptSpecialKey = false
	t.promptClickEvents = 0
	t.userVars = nil
	if was132 {
		t.delegate.OnResizeWindow(ResizeRequest{Rows: 0, Columns: 80})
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
		prompts[l-first] = row.SemanticPrompt()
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
			row.SetSemanticPrompt(prompts[l-first].Combine(prompts[srcIdx]))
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
