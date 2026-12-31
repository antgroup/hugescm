package crosswords

import (
	"fmt"
	"unicode/utf8"

	"github.com/antgroup/hugescm/modules/graphemes"
	"github.com/antgroup/hugescm/modules/vt/grid"
	"github.com/antgroup/hugescm/modules/vt/parser"
)

// performDefaults aliases parser.PerformDefaults; bulk methods route here.
type performDefaults = parser.PerformDefaults

// Compile-time pin: *Crosswords satisfies parser.Perform.
var _ parser.Perform = (*Crosswords)(nil)

// Print handles one codepoint width-aware: 1 narrow, 2 pair, 0 zero-width.
func (t *Crosswords) Print(c rune) {
	if len(t.pendingPrepend) != 0 && t.flushPrependRune(c) {
		return
	}
	// Consume charset before shape branch; shift burns per codepoint.
	cs := t.printCharset()
	if t.continueCluster(c) {
		return
	}
	width := t.cpWidth(c)
	if width == 0 {
		// DECSET 2027: zero-width arrival has no base yet and still attaches.
		if t.mode.Has(ModeGraphemeCluster) {
			t.attachCombining(c)
			return
		}
		// Legacy: attach zero-width wcwidth-style; width must never change here.
		if !isVariationSelector(c) {
			t.attachCombining(c)
			return
		}
		// VS15/VS16 need an EMOJI base; FE00..FE0D attach as plain zero-width.
		if c < 0xFE0E || t.extPictographicTarget() {
			t.attachCombining(c)
		}
		return
	}

	if t.grid.CursorShouldWrap() {
		t.wrapline()
	}
	cols := t.grid.Columns()

	// 1-column grid (or 1-wide slice) holds no wide pair; drop to narrow.
	marginWidth := int(t.marginRightEx) - int(t.marginLeft)
	if width == 2 && (cols < 2 || marginWidth < 2) {
		c, width = ' ', 1
	}

	// Right margin bounds fill only while cursor is inside the slice.
	rightEx := cols
	if int(t.grid.CursorPos().Col) < int(t.marginRightEx) {
		rightEx = int(t.marginRightEx)
	}

	if width == 2 {
		pos := t.grid.CursorPos()
		if int(pos.Col)+1 >= rightEx {
			// No room for the pair on this row.
			if t.mode.Has(ModeLineWrap) {
				t.writeCursorCharWith(StdAscii, ' ')
				// Ghostty: spacer head only at real screen edge, not at margin.
				if rightEx >= cols {
					p := t.grid.CursorCell()
					*p = p.WithWide(grid.WideLeadingSpacer)
				}
				t.wrapline()
				// fall through: write the pair at the (wrapped) line head.
			} else {
				t.grid.SetCursorShouldWrap(true)
				t.precedingChar = c // REP (CSI b) reprints the deferred wide.
				return
			}
		}
		if t.mode.Has(ModeInsert) {
			t.shiftRowRight(t.grid.CursorPos(), 2)
		}
		// Clear the pair window whole first, or the spacer-half gate would skip and tear the pair.
		t.gateBlocksForPrint(2)
		// Lead (cursor holds on col), then the spacer at col+1.
		t.writeCursorCharWith(cs, c)
		p2 := t.grid.CursorCell()
		*p2 = p2.WithWide(grid.WideWide)
		t.grid.SetCursorPos(grid.NewPos(t.grid.CursorPos().Row, t.grid.CursorPos().Col+1))
		t.writeCursorCharWith(StdAscii, ' ')
		p3 := t.grid.CursorCell()
		*p3 = p3.WithWide(grid.WideSpacer)
	} else {
		if t.mode.Has(ModeInsert) {
			t.shiftRowRight(t.grid.CursorPos(), 1)
		}
		t.writeCursorCharWith(cs, c)
	}
	t.precedingChar = c

	// Wide path left the cursor on the spacer col, so +1 moves past the pair.
	pos := t.grid.CursorPos()
	if int(pos.Col)+1 < rightEx {
		t.grid.SetCursorPos(grid.NewPos(pos.Row, pos.Col+1))
	} else {
		t.grid.SetCursorShouldWrap(true)
	}
	t.damageCursor()
}

// PrintStr: defensive bulk entry; validates the run, bulks the prefix.
func (t *Crosswords) PrintStr(s string) {
	if len(t.pendingPrepend) != 0 && len(s) > 0 {
		c, size := utf8.DecodeRuneInString(s)
		if t.flushPrependRune(c) {
			s = s[size:]
			if len(s) == 0 {
				return
			}
		}
	}
	// Single shift / G1 mapping / insert mode ride the per-rune path.
	if t.singleShift != ssNone ||
		t.charsets[t.activeCharset] != StdAscii ||
		t.mode.Has(ModeInsert) {
		for _, c := range s {
			t.Print(c)
		}
		return
	}
	k := 0
	for k < len(s) && s[k] >= 0x20 && s[k] <= 0x7E {
		k++
	}
	t.printSliceASCIIFill(s[:k])
	for _, c := range s[k:] {
		t.Print(c)
	}
}

// PrintSliceASCII is the parser-only bulk seam; bytes pre-verified ASCII.
func (t *Crosswords) PrintSliceASCII(s string) {
	if len(t.pendingPrepend) != 0 && len(s) > 0 {
		if t.flushPrependRune(rune(s[0])) {
			s = s[1:]
			if len(s) == 0 {
				return
			}
		}
	}
	if t.singleShift != ssNone ||
		t.charsets[t.activeCharset] != StdAscii ||
		t.mode.Has(ModeInsert) {
		for _, c := range s {
			t.Print(c)
		}
		return
	}
	t.printSliceASCIIFill(s)
}

// printSliceASCIIFill writes a pre-gated printable-ASCII run into the rows.
func (t *Crosswords) printSliceASCIIFill(s string) {
	n := len(s)
	// Pen cannot change within one run; template hoisted per call.
	tmpl := t.cellTemplate()
	base := tmpl.WithoutChar()
	i := 0
	for i < n {
		if t.grid.CursorShouldWrap() {
			t.wrapline()
			if t.grid.CursorShouldWrap() {
				break // parked (DECAWM off): per-rune handles the parked writes
			}
		}
		pos := t.grid.CursorPos()
		col := int(pos.Col)
		// DECSLRM: bulk fill stops at the right margin while cursor is inside.
		rightEx := t.grid.Columns()
		if col < int(t.marginRightEx) {
			rightEx = int(t.marginRightEx)
		}
		avail := rightEx - col
		if avail <= 0 {
			break
		}
		m := min(n-i, avail)
		// Overwrite rules ②③④ gate the run: bulk only the cells before the first block cell; the block cell itself rides the per-rune gate in writeCursorCharWith.
		if t.anyTextBlocks {
			if off := t.blockCellOffset(pos.Row, col, m); off >= 0 {
				if off == 0 {
					break
				}
				m = off
			}
		}
		src := s[i : i+m]
		if m >= asciiStoreMin && asciiStoreEnabled {
			row := t.grid.Row(pos.Row)
			// A blank row holds only zero cells; the seam scan is provably empty.
			scanSeam := !row.Blank()
			// Re-pin len to static m so seg[j] bounds check folds against src.
			seg := row.MutRange(grid.Column(col), grid.Column(col+m))[:m:m]
			// Any wide half routes the whole run to cleanWideSeam's per-cell repair.
			if scanSeam {
				seam := false
				for j := range seg {
					if seg[j].Wide() != grid.WideNarrow {
						seam = true
						break
					}
				}
				if seam {
					break
				}
			}
			storeASCII(&seg[0], src, base)
		} else if !t.grid.WriteASCIICells(pos.Row, col, base, src) {
			break // cleanWideSeam's per-cell repair must own this run
		}
		// Extras id interned/shareable; bypasses Put's auto-mark, so note.
		if tmpl.ExtrasID() != 0 {
			t.grid.NoteExtras(pos.Row)
		}
		t.precedingChar = rune(s[i+m-1])
		i += m
		// Print's advance: cursor parks on last cell with shouldWrap set.
		end := col + m
		if end >= rightEx {
			end = rightEx - 1
			t.grid.SetCursorPos(grid.NewPos(pos.Row, grid.Column(end)))
			t.grid.SetCursorShouldWrap(true)
		} else {
			t.grid.SetCursorPos(grid.NewPos(pos.Row, grid.Column(end)))
		}
	}
	for _, c := range s[i:] {
		t.Print(c)
	}
}

// printClusteredTail re-encodes a cluster window; returns resume index.
func (t *Crosswords) printClusteredTail(cps []rune, i int) int {
	j := i + 1
	for j < len(cps) && graphemes.GlueAfter(cps[j-1], cps[j]) {
		j++
	}
	t.printScratch = t.printScratch[:0]
	for _, r := range cps[i:j] {
		t.printScratch = utf8.AppendRune(t.printScratch, r)
	}
	g := t.widthOptions().BytesGraphemes(t.printScratch)
	for g.Next() {
		v := g.Value()
		rl := utf8.RuneCount(v)
		t.printClusterRun(cps[i : i+rl])
		i += rl
	}
	return i
}

// Execute runs a C0 or C1 control byte; the C1 one-shot forms live below.
func (t *Crosswords) Execute(b byte) {
	t.clearPendingPrepend()
	switch b {
	case 0x09: // HT
		t.putTab(1)
	case 0x08: // BS
		t.backspace()
	case 0x0D: // CR
		t.carriageReturn()
	case 0x0A, 0x0B, 0x0C: // LF, VT, FF
		t.linefeed()
	case 0x07: // BEL
		t.bell()
	case 0x1A: // SUB
		t.substitute()
	case 0x0F: // SI — invoke G0
		t.setActiveCharset(CharsetG0)
	case 0x0E: // SO — invoke G1
		t.setActiveCharset(CharsetG1)
	case 0x8E: // C1 SS2 — same one-shot as ESC N
		t.singleShift = int8(CharsetG2)
	case 0x8F: // C1 SS3 — same one-shot as ESC O
		t.singleShift = int8(CharsetG3)
	case 0x84: // C1 IND — the ESC D form real emitters C1-execute.
		t.index()
	case 0x85: // C1 NEL — the ESC E form.
		t.index()
		t.carriageReturn()
	case 0x88: // C1 HTS — the ESC H form.
		t.setHorizontalTabstop()
	case 0x8D: // C1 RI — the ESC M form.
		t.reverseIndex()
	}
}

// CsiDispatch handles a CSI final; params via take/nextParamOr/drain.
func (t *Crosswords) CsiDispatch(params *parser.Params, intermediates []byte, shouldIgnore bool, action rune) {
	t.clearPendingPrepend()
	if shouldIgnore || len(intermediates) > 2 {
		// Parser saturated or invalid: dropped, observed not silent.
		t.unknownSeq(KindCsi, csiName(intermediates, action)+" (dropped)")
		return
	}
	// In-place params cursor: zero-allocation window iteration.
	w := csiCursor{t: t, it: params.Iter()}
	var inter0 byte
	if len(intermediates) > 0 {
		inter0 = intermediates[0]
	}
	switch {
	case len(intermediates) == 0:
		w.csiPlainFinal(intermediates, inter0, action)
	case inter0 == '?':
		w.csiPrivateFinal(intermediates, action)
	default:
		w.csiIntermediateFinal(intermediates, inter0, action)
	}
}

// csiCursor rides in-place params window; arms share iterator helpers.
type csiCursor struct {
	t  *Crosswords
	it parser.ParamsIter
}

func (w *csiCursor) take() ([]uint16, bool) { return w.it.Next() }

func (w *csiCursor) nextParamOr(def uint16) int {
	if g, ok := w.it.Next(); ok && len(g) > 0 && g[0] != 0 {
		return int(g[0])
	}
	return int(def)
}

func (w *csiCursor) drain() {
	for {
		if _, ok := w.it.Next(); !ok {
			break
		}
	}
}

// csiPlainFinal services no-intermediate finals (moves, SGR, modes).
func (w *csiCursor) csiPlainFinal(intermediates []byte, inter0 byte, action rune) {
	switch action {
	case '@':
		w.t.insertBlank(w.nextParamOr(1))
	case 'A':
		w.t.moveUp(w.nextParamOr(1))
	case 'B', 'e':
		w.t.moveDown(w.nextParamOr(1))
	case 'b':
		if w.t.precedingChar != 0 {
			n := w.nextParamOr(1)
			for range n {
				w.t.Print(w.t.precedingChar)
			}
		} else {
			w.nextParamOr(1)
		}
	case 'C', 'a':
		w.t.moveForward(grid.Column(w.nextParamOr(1)))
	case 'D':
		w.t.moveBackward(grid.Column(w.nextParamOr(1)))
	case 'd':
		w.t.gotoLine(grid.Line(int32(w.nextParamOr(1) - 1)))
	case 'E':
		w.t.moveDownAndCr(w.nextParamOr(1))
	case 'F':
		w.t.moveUpAndCr(w.nextParamOr(1))
	case 'G', '`':
		w.t.gotoCol(grid.Column(w.nextParamOr(1) - 1))
	case 'g':
		switch w.nextParamOr(0) {
		case 0:
			w.t.clearTabs(TabClearCurrent)
		case 3:
			w.t.clearTabs(TabClearAll)
		}
	case 'H', 'f':
		y := w.nextParamOr(1)
		x := w.nextParamOr(1)
		w.t.cursorTo(grid.Line(int32(y-1)), grid.Column(x-1))
	case 'I':
		w.t.moveForwardTabs(w.nextParamOr(1))
	case 'J':
		switch w.nextParamOr(0) {
		case 0:
			w.t.clearScreen(ClearBelow, false)
		case 1:
			w.t.clearScreen(ClearAbove, false)
		case 2:
			w.t.clearScreen(ClearAll, false)
		case 3:
			w.t.clearScreen(ClearSaved, false)
		}
	case 'K':
		switch w.nextParamOr(0) {
		case 0:
			w.t.clearLine(LineClearRight, false)
		case 1:
			w.t.clearLine(LineClearLeft, false)
		case 2:
			w.t.clearLine(LineClearAll, false)
		}
	case 'L':
		w.t.insertBlankLines(w.nextParamOr(1))
	case 'M':
		w.t.deleteLines(w.nextParamOr(1))
	case 'P':
		w.t.deleteChars(w.nextParamOr(1))
	case 'S':
		w.t.scrollUp(w.nextParamOr(1))
	case 'T':
		w.t.scrollDown(w.nextParamOr(1))
	case 'X':
		w.t.eraseChars(w.nextParamOr(1))
	case 'Z':
		w.t.moveBackwardTabs(w.nextParamOr(1))
	case 'r':
		top := w.nextParamOr(1)
		bottom := 0
		if g, ok := w.take(); ok && len(g) > 0 && g[0] != 0 {
			bottom = int(g[0])
		}
		w.t.setScrollingRegion(top, bottom)
	case 's':
		// xterm CSI s split: ?69 off = SCOSC; armed: 0 reset, 1 DECSLRM, 2 pair.
		if !w.t.mode.Has(ModeLeftRightMargin) {
			w.t.saveCursorPosition()
			break
		}
		g0, ok := w.it.Next()
		if !ok {
			w.t.setLeftAndRightMargin(0, 0)
			break
		}
		l := 0
		if len(g0) > 0 {
			l = int(g0[0])
		}
		r := 0
		if g1, ok2 := w.it.Next(); ok2 && len(g1) > 0 {
			r = int(g1[0])
		}
		if _, more := w.it.Next(); more {
			w.t.unknownSeq(KindCsi, csiName(intermediates, action))
			w.drain()
			break
		}
		w.t.setLeftAndRightMargin(l, r)
	case 'u':
		w.t.restoreCursorPosition()
	case 'h':
		for {
			if g, ok := w.take(); !ok {
				break
			} else if len(g) > 0 {
				w.t.setMode(int(g[0]))
			}
		}
	case 'l':
		for {
			if g, ok := w.take(); !ok {
				break
			} else if len(g) > 0 {
				w.t.unsetMode(int(g[0]))
			}
		}
	case 'm':
		// SGR consumes the entire param list; the iterator is still at the head.
		w.t.applySGR(&w.it)
		return
	case 'n':
		// DSR 5/6.
		w.t.deviceStatus(w.nextParamOr(0))
		w.drain()
	case 'c':
		// DA1/DA2. Param 0 → DA1; param nonzero with '>' inter → DA2.
		if w.nextParamOr(0) == 0 {
			w.t.identifyTerminal(0)
		} else {
			w.t.identifyTerminal(inter0)
		}
		w.drain()
	case 't':
		// XTWINOPS: windowOps answers recognized params; unrecognized drain.
		w.t.windowOps(w.take)
		w.drain()
	case 'y':
		// DECRQM '?' form only; no-inter 'y' undefined. Drain (observed).
		w.t.unknownSeq(KindCsi, "CSI "+string(action))
		w.drain()
	default:
		// Remaining unknown finals with no intermediate.
		w.t.unknownSeq(KindCsi, "CSI "+string(action))
		w.drain()
	}
}

// csiPrivateFinal services the DEC-private (?) arm; DECRQM ?$p first.
func (w *csiCursor) csiPrivateFinal(intermediates []byte, action rune) {
	// Check the '? $ p' DECRQM shape before the generic '?h'/'?l' branch.
	if len(intermediates) >= 2 && intermediates[1] == '$' {
		w.t.reportPrivateMode(w.nextParamOr(0))
		w.drain()
		return
	}
	switch action {
	case 'h':
		for {
			if g, ok := w.take(); !ok {
				break
			} else if len(g) > 0 {
				// DECSET ?2026 (sync BSU) armed opaquely; deadline so Advance buffers.
				if g[0] == uint16(PrivateSyncUpdate) {
					w.t.armSync()
				}
				w.t.setPrivateMode(int(g[0]))
			}
		}
	case 'l':
		for {
			if g, ok := w.take(); !ok {
				break
			} else if len(g) > 0 {
				// ESU here just disarms; in-frame ESU caught by advanceSyncCsi.
				if g[0] == uint16(PrivateSyncUpdate) {
					w.t.disarmSync()
				}
				w.t.unsetPrivateMode(int(g[0]))
			}
		}
	case 'm':
		// XTQMODKEYS (`CSI ? 4 m`) — echo the tracked modifyOtherKeys level (xterm reports the setter's value verbatim).
		if w.nextParamOr(0) == 4 {
			if _, more := w.take(); !more {
				lv, _ := w.t.ModifyOtherKeys()
				w.t.writeTTYf("\x1b[>4;%dm", lv)
				break
			}
		}
		// Unsupported resource or extra parameter: silent, but observed (the dispatch matrix pins it).
		w.t.unknownSeq(KindCsi, "CSI ?"+string(action))
		w.drain()
	case 'n':
		// ? private DSR — DECXCPR (?6n), the DECDSR feature checks, DECCKSR's echo id (only it may carry a second parameter); XTSMGRAPHICS (?S) drains.
		fn := w.nextParamOr(0)
		var id int
		if g, more := w.take(); more {
			if len(g) > 0 {
				id = int(g[0])
			}
			if fn != 63 {
				w.drain()
				return
			}
			if _, over := w.take(); over {
				w.drain()
				return
			}
		}
		w.t.deviceStatusPrivate(fn, id)
		w.drain()
	case 'J', 'K':
		// DECSED/DECSEL (?J/?K) = selective erase; >1 param is invalid.
		ps := w.nextParamOr(0)
		if _, more := w.take(); more {
			w.t.unknownSeq(KindCsi, csiName(intermediates, action))
			w.drain()
			return
		}
		if action == 'J' {
			switch ps {
			case 0:
				w.t.clearScreen(ClearBelow, true)
			case 1:
				w.t.clearScreen(ClearAbove, true)
			case 2:
				w.t.clearScreen(ClearAll, true)
			case 3:
				// Scrollback purge: no visible cells, guard-free.
				w.t.clearScreen(ClearSaved, true)
			}
		} else {
			switch ps {
			case 0:
				w.t.clearLine(LineClearRight, true)
			case 1:
				w.t.clearLine(LineClearLeft, true)
			case 2:
				w.t.clearLine(LineClearAll, true)
			}
		}
	case 'S':
		// ? graphics-attribute — unhandled, drain.
		w.t.unknownSeq(KindCsi, "CSI ?"+string(action))
		w.drain()
	case 'W':
		// ?W — set_tabs is a trait-default no-op; drain.
		w.t.unknownSeq(KindCsi, "CSI ?"+string(action))
		_ = w.nextParamOr(0) // missing parameter uses the default
		w.drain()
	case 's':
		// XTSAVE — per-mode saved slots; empty list saves nothing (ghostty shape).
		w.t.savePrivateModes(w)
	case 'r':
		// XTRESTORE — reapply saved state through the full side-effect path.
		w.t.restorePrivateModes(w)
	case 'u':
		// kitty CSI ? u: reply mode top as `CSI ? flags u`.
		w.t.reportKeyboardMode()
		w.drain()
	default:
		w.t.unknownSeq(KindCsi, csiName(intermediates, action))
		w.drain()
	}
}

// csiIntermediateFinal: one-intermediate finals (# * " $ ' ! > = < SP).
func (w *csiCursor) csiIntermediateFinal(intermediates []byte, inter0 byte, action rune) {
	if inter0 == '#' && len(intermediates) == 1 {
		switch action {
		case 'y':
			// XTCHECKSUM select; permission closed default keeps drain for parity.
			if !w.t.xtChecksumReport {
				w.t.unknownSeq(KindCsi, "CSI #"+string(action))
				w.drain()
				return
			}
			ps := w.nextParamOr(0)
			if _, more := w.take(); more {
				w.drain()
				return
			}
			w.t.xtChecksumExtension(ps)
		default:
			w.t.unknownSeq(KindCsi, csiName(intermediates, action))
			w.drain()
		}
	} else if inter0 == '*' && len(intermediates) == 1 {
		switch action {
		case 'x':
			// DECSACE: 0 streams / 1 rectangles / 2 all (tracked; the rect ops are absolute either way).
			w.t.attrChangeExtent = uint16(w.nextParamOr(0))
			w.drain()
			return
		case '|':
			// DECSNLS: lines per screen (tracked; the resize itself stays host-side).
			w.t.linesPerScreen = uint16(w.nextParamOr(0))
			w.drain()
			return
		case 'y':
			// DECRQCRA requests a rectangular-area checksum; same permission gate.
			if !w.t.xtChecksumReport {
				w.t.unknownSeq(KindCsi, "CSI *"+string(action))
				w.drain()
				return
			}
			// params[1]=page, [2..5] 1-based top/left/bottom/right, 0 = edge.
			firstId := w.nextParamOr(0)
			_ = w.nextParamOr(0) // Pg: page number — mono-screen, ignored
			top := w.nextParamOr(0)
			left := w.nextParamOr(0)
			bottom := w.nextParamOr(0)
			right := w.nextParamOr(0)
			// Ghostty rejects a 7th parameter up-front (invalid, silent).
			if _, more := w.take(); more {
				w.drain()
				return
			}
			w.t.requestXtChecksum(firstId, top, left, bottom, right)
			return
		default:
			w.t.unknownSeq(KindCsi, csiName(intermediates, action))
			w.drain()
		}
	} else if inter0 == '"' && len(intermediates) == 1 {
		switch action {
		case 'q':
			// DECSCA (CSI Ps " q): absent/0/2 = OFF, 1 = selective-erase class.
			switch w.nextParamOr(0) {
			case 0, 2:
				w.t.setProtectedMode(protectedModeOff)
			case 1:
				w.t.setProtectedMode(protectedModeDEC)
			}
			w.drain()
		case 'p':
			// DECSCL (CSI 6 Ps " p): levels 61..65 track for the DECRQSS echo.
			level := w.nextParamOr(0)
			c1 := 0
			if g, ok := w.take(); ok && len(g) > 0 {
				c1 = int(g[0])
			}
			w.t.setConformance(level, c1)
			w.drain()
		default:
			w.t.unknownSeq(KindCsi, csiName(intermediates, action))
			w.drain()
		}
	} else if inter0 == '$' && len(intermediates) == 1 {
		switch action {
		case 'p':
			// DECRQM (public ANSI mode).
			w.t.reportMode(w.nextParamOr(0))
			w.drain()
			return
		case '}':
			// DECSASD: 0 main display, 1 status line (tracked, no status line behind it).
			w.t.statusDisplay = uint16(w.nextParamOr(0))
			w.drain()
			return
		case '~':
			// DECSSDT: 0 none / 1 indicator / 2 host-writable status line (tracked).
			w.t.statusLineType = uint16(w.nextParamOr(0))
			w.drain()
			return
		case 'v', 'x', 'z', '{':
			// VT420 rect ops: DECCRA / DECFRA / DECERA / DECSERA share the coordinate shape.
			w.t.rectFinal(action, w)
		default:
			w.t.unknownSeq(KindCsi, csiName(intermediates, action))
			w.drain()
		}
	} else if inter0 == '\'' && len(intermediates) == 1 {
		switch action {
		case '}':
			// DECIC — VT420 horizontal scrolling.
			w.t.insertColumns(w.nextParamOr(1))
		case '~':
			// DECDC — VT420 horizontal scrolling.
			w.t.deleteColumns(w.nextParamOr(1))
		default:
			w.t.unknownSeq(KindCsi, csiName(intermediates, action))
		}
		w.drain()
	} else if inter0 == '!' && len(intermediates) == 1 {
		switch action {
		case 'p':
			// DECSTR (CSI ! p) — the xterm-family soft reset.
			w.t.softReset()
		default:
			w.t.unknownSeq(KindCsi, csiName(intermediates, action))
		}
		w.drain()
	} else if inter0 == '>' && len(intermediates) == 1 {
		switch action {
		case 'q':
			// XTVERSION. Param 0 only.
			if w.nextParamOr(0) == 0 {
				w.t.reportVersion()
			}
			w.drain()
		case 'c':
			// DA2 (secondary device attributes).
			w.nextParamOr(0)
			w.t.identifyTerminal('>')
			w.drain()
		case 's':
			// XTSHIFTESCAPE (CSI > s): params 0/1 fire delegate observation only.
			if v := w.nextParamOr(0); v <= 1 {
				w.t.delegate.OnMouseShiftCapture(v == 1)
			}
			w.drain()
		case 'm':
			// xterm modifyOtherKeys (CSI > 4 ; n m): resource 4, levels 0..2 set.
			resource := w.nextParamOr(0)
			level := w.nextParamOr(0)
			if resource == 4 && level <= 2 {
				w.t.setModifyOtherKeys(uint8(level))
			}
			w.drain()
		case 'u':
			// kitty CSI > n u: param 1 = 5-bit mode, default 0 = NO_MODE.
			w.t.pushKeyboardMode(uint8(w.nextParamOr(0)))
			w.drain()
		default:
			w.t.unknownSeq(KindCsi, csiName(intermediates, action))
			w.drain()
		}
	} else if inter0 == '=' && len(intermediates) == 1 {
		switch action {
		case 'c':
			// DA3 (tertiary device attributes) — answers "DCS !|00000000 ST".
			w.t.tertiaryDA()
			w.drain()
		case 'u':
			// kitty CSI = n ; behavior u: 2 Union, 3 Difference, else Replace.
			mode := uint8(w.nextParamOr(0))
			behavior := kbApplyReplace
			switch w.nextParamOr(1) {
			case 2:
				behavior = kbApplyUnion
			case 3:
				behavior = kbApplyDifference
			}
			w.t.setKeyboardMode(mode, behavior)
			w.drain()
		default:
			w.t.unknownSeq(KindCsi, csiName(intermediates, action))
			w.drain()
		}
	} else if inter0 == '<' && len(intermediates) == 1 {
		switch action {
		case 'u':
			// kitty pop keyboard mode (CSI < n u): param 1 = pop count, default 1.
			w.t.popKeyboardModes(w.nextParamOr(1))
			w.drain()
		default:
			w.t.unknownSeq(KindCsi, csiName(intermediates, action))
			w.drain()
		}
	} else if inter0 == ' ' && len(intermediates) == 1 {
		// DECSCUSR (SP q) and SCP (SP k) share SP intermediate; final picks.
		switch action {
		case 'q':
			// DECSCUSR: 0 default, odd blink, even steady; invalid id = no-op.
			switch id := w.nextParamOr(0); id {
			case 0:
				w.t.showCursorStyle(w.t.defaultCursorShape, false)
			case 1, 2:
				w.t.showCursorStyle(CursorShapeBlock, id == 1)
			case 3, 4:
				w.t.showCursorStyle(CursorShapeUnderline, id == 3)
			case 5, 6:
				w.t.showCursorStyle(CursorShapeBeam, id == 5)
			}
			w.drain()
		case 'k':
			// SCP — unhandled, drain.
			w.t.unknownSeq(KindCsi, "CSI _k")
			_ = w.nextParamOr(0) // missing parameter uses the default
			_ = w.nextParamOr(0) // missing parameter uses the default
			w.drain()
		default:
			w.t.unknownSeq(KindCsi, csiName(intermediates, action))
			w.drain()
		}
	} else {
		w.t.unknownSeq(KindCsi, csiName(intermediates, action))
		w.drain()
	}
}

// EscDispatch: IND/NEL/RI/HTS/RIS/DECSC/DECRC/DECALN/KPAM/KPNM + charsets.
func (t *Crosswords) EscDispatch(intermediates []byte, ignore bool, b byte) {
	t.clearPendingPrepend()
	if len(intermediates) == 1 {
		idx := CharsetIndex(255)
		switch intermediates[0] {
		case '(':
			idx = CharsetG0
		case ')':
			idx = CharsetG1
		case '*':
			idx = CharsetG2
		case '+':
			idx = CharsetG3
		}
		if idx != 255 {
			switch b {
			case 'B':
				t.configureCharset(idx, StdAscii)
			case '0':
				t.configureCharset(idx, StdSpecialCharacterAndLineDrawing)
			case 'A':
				// British Latin-1 (ghostty charsets.zig `british`): maps '#' → £.
				t.configureCharset(idx, StdBritish)
			default:
				// A designated slot with an untranslatable final: observed, dropped.
				t.unknownSeq(KindEsc, fmt.Sprintf("ESC %c %c", intermediates[0], b))
			}
			return
		}
	}
	switch {
	case len(intermediates) == 0:
		switch b {
		case 'D':
			t.index()
		case 'E':
			t.index()
			t.carriageReturn()
		case 'H':
			t.setHorizontalTabstop()
		case 'M':
			t.reverseIndex()
		case '6':
			// DECBI — index family.
			t.backIndex()
		case '9':
			// DECFI — index family.
			t.forwardIndex()
		case 'c':
			t.resetState()
		case 'V', 'W':
			// SPA (ESC V) arms pen + ISO class; EPA (ESC W) disarms the pen.
			if b == 'V' {
				t.setProtectedMode(protectedModeISO)
			} else {
				t.setProtectedMode(protectedModeOff)
			}
		case '7':
			t.saveCursorPosition()
		case '8':
			t.restoreCursorPosition()
		case '=':
			t.mode = t.mode.Set(ModeAppKeypad, true)
		case '>':
			t.mode = t.mode.Set(ModeAppKeypad, false)
		case 'N', 'O':
			// SS2 (ESC N) / SS3 (ESC O): G2/G3 invoke next codepoint only.
			if b == 'N' {
				t.singleShift = int8(CharsetG2)
			} else {
				t.singleShift = int8(CharsetG3)
			}
		case '\\':
			// String terminator — no-op.
		case 'Z':
			// ESC Z is the legacy DA1 query form; reply the same as CSI c.
			t.identifyTerminal(0)
		default:
			// An unknown bare ESC final is ignored (e.g. `ESC 2`).
			t.unknownSeq(KindEsc, "ESC "+string(b))
		}
	case len(intermediates) == 1 && intermediates[0] == '#':
		if b == '8' {
			t.decaln()
		} else {
			// `#` designates DEC line-attribute tests; only DECALN exists.
			t.unknownSeq(KindEsc, fmt.Sprintf("ESC # %c", b))
		}
	default:
		// An unknown intermediate family (e.g. `ESC % G`): observed, dropped.
		t.unknownSeq(KindEsc, "ESC "+printablePreview(intermediates, 8)+string(b))
	}
}
