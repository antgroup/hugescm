package crosswords

import (
	"fmt"

	"github.com/antgroup/hugescm/modules/graphics"
	"github.com/antgroup/hugescm/modules/vt/crosswords/grid"
)

// setMode handles CSI h for the public ANSI modes (KAM=2, Insert=4, SRM=12, LNM=20); unknown modes are ignored and observed via the unknown-sequence seam.
func (t *Crosswords) setMode(raw int) {
	switch NamedMode(raw) {
	case NamedModeKAM:
		t.mode |= ModeKAM
	case NamedModeSRM:
		t.mode |= ModeSRM
	case NamedModeInsert:
		t.mode |= ModeInsert
	case NamedModeLineFeedNewLine:
		t.mode |= ModeLineFeedNewLine
	default:
		t.unknownSeq(KindMode, fmt.Sprintf("ANSI h %d", raw))
	}
}

// unsetMode handles CSI l; unsetting INSERT fully damages (leaving insert mode forces a redraw).
func (t *Crosswords) unsetMode(raw int) {
	switch NamedMode(raw) {
	case NamedModeKAM:
		t.mode &^= ModeKAM
	case NamedModeSRM:
		t.mode &^= ModeSRM
	case NamedModeInsert:
		t.mode &^= ModeInsert
		t.markFullyDamaged()
	case NamedModeLineFeedNewLine:
		t.mode &^= ModeLineFeedNewLine
	default:
		t.unknownSeq(KindMode, fmt.Sprintf("ANSI l %d", raw))
	}
}

// reportMode is DECRQM for a public ANSI mode (CSI Ps $ p): 1 set / 2 reset / 4 unsupported (xterm's "permanently reset" for unimplemented modes); a tracked VT level 2 (DECSCL 62) has no DECRQM and drains.
func (t *Crosswords) reportMode(raw int) {
	if t.conformanceLevel == 62 {
		t.unknownSeq(KindCsi, "DECRQM at VT level 2")
		return
	}
	var state byte
	switch NamedMode(raw) {
	case NamedModeKAM:
		state = modeStateBool(t.mode.Has(ModeKAM))
	case NamedModeSRM:
		state = modeStateBool(t.mode.Has(ModeSRM))
	case NamedModeInsert:
		state = modeStateBool(t.mode.Has(ModeInsert))
	case NamedModeLineFeedNewLine:
		state = modeStateBool(t.mode.Has(ModeLineFeedNewLine))
	default:
		state = modeStatePermanentlyReset
	}
	t.writeTTYf("\x1b[%d;%d$y", raw, state)
}

// setPrivateMode handles CSI ? h for the DEC private modes; 1049 is the alt-screen swap, 3 is DECCOLM.
func (t *Crosswords) setPrivateMode(raw int) {
	t.runPrivateMode(uint16(raw), true)
}

// unsetPrivateMode handles CSI ? l; the mouse-report modes all share the MouseMode union (mutually exclusive).
func (t *Crosswords) unsetPrivateMode(raw int) {
	t.runPrivateMode(uint16(raw), false)
}

// savePrivateModes is XTSAVE (CSI ? Pm s): snapshot each listed mode's current state.
// Ghostty saves each mode exactly once into a per-mode slot; unknown modes are skipped.
func (t *Crosswords) savePrivateModes(w *csiCursor) {
	for {
		g, ok := w.take()
		if !ok {
			break
		}
		if len(g) == 0 {
			continue
		}
		if t.privateModeState(g[0]) == modeStateNotSupported {
			continue
		}
		if t.savedPrivate == nil {
			t.savedPrivate = make(map[uint16]bool)
		}
		t.savedPrivate[g[0]] = t.privateModeState(g[0]) == modeStateSet
	}
}

// restorePrivateModes is XTRESTORE (CSI ? Pm r): reapply each listed mode from its
// saved slot (missing = false, ghostty's zeroed slot) through the full side-effect path.
func (t *Crosswords) restorePrivateModes(w *csiCursor) {
	for {
		g, ok := w.take()
		if !ok {
			break
		}
		if len(g) == 0 {
			continue
		}
		if t.privateModeState(uint16(g[0])) == modeStateNotSupported {
			continue
		}
		on := t.savedPrivate[uint16(g[0])]
		if uint16(g[0]) == uint16(PrivateSyncUpdate) {
			// ?2026 rides the same arm/disarm interception as ?h/?l.
			if on {
				w.t.armSync()
			} else {
				w.t.disarmSync()
			}
			continue
		}
		if on {
			t.setPrivateMode(int(g[0]))
		} else {
			t.unsetPrivateMode(int(g[0]))
		}
	}
}

// reportPrivateMode is DECRQM for a DEC private mode (CSI ? Ps $ p); unknown modes reply 4 (xterm's "permanently reset") while the XTSAVE slots keep consulting the raw 0.
func (t *Crosswords) reportPrivateMode(raw int) {
	state := t.privateModeState(uint16(raw))
	if state == modeStateNotSupported {
		state = modeStatePermanentlyReset
	}
	t.writeTTYf("\x1b[?%d;%d$y", raw, state)
}

// runPrivateMode implements set/unset (the `on` flag picks direction) for a DEC private mode: mutually-exclusive mouse protocols, alt-screen swap on 1049, DECCOLM on 3.
func (t *Crosswords) runPrivateMode(raw uint16, on bool) {
	set := func(m Mode) {
		if on {
			t.mode |= m
		} else {
			t.mode &^= m
		}
	}
	switch NamedPrivateMode(raw) {
	case PrivateUrgencyHints:
		set(ModeUrgencyHints)
	case PrivateSwapScreenAndSetRestoreCursor:
		// 1049 enters alt (off→on) / leaves alt (on→off) — guarded against no-op.
		if on != t.mode.Has(ModeAltScreen) {
			t.swapAlt()
		}
	case PrivateUseLegacyAlternateScreen:
		// ?47 — legacy alt screen: cursor copied both ways, no save, no clear; no-op when already in the target screen.
		if on != t.mode.Has(ModeAltScreen) {
			t.swapAltCopyCursor()
		}
	case PrivateUseAlternateScreen:
		// ?1047 — same legacy cursor-copy swap, but the alternate screen is cleared on the way out; the active screen is never cleared.
		if on != t.mode.Has(ModeAltScreen) {
			if !on {
				// Clear the alt screen being left; its exit is a full-screen erase, the "wipe it all" gesture, so every placeholder row's placement dies (kitty floats included) while the alt set is still the active set — swapAltCopyCursor swaps after.
				t.grid.ResetRegion(0, gridBottom(t))
				t.dropGraphicsRows(0, int(gridBottom(t)))
			}
			t.swapAltCopyCursor()
		}
	case PrivateSaveRestoreCursor:
		// ?1048 — the cursor half of ?1049 in isolation: save on set, restore on reset; no screen swap.
		if on {
			t.grid.SaveCursor(t.mode.Has(ModeOrigin))
		} else {
			t.mode = t.mode.Set(ModeOrigin, t.grid.RestoreCursor())
		}
	case PrivateShowCursor:
		set(ModeShowCursor)
	case PrivateCursorKeys:
		set(ModeAppCursor)
	case PrivateReportX10MouseClicks:
		t.mode &^= ModeMouse
		if on {
			t.mode |= ModeMouseReportX10
		}
	case PrivateReportMouseClicks:
		t.mode &^= ModeMouse
		if on {
			t.mode |= ModeMouseReportClick
		}
	case PrivateReportCellMouseMotion:
		t.mode &^= ModeMouse
		if on {
			t.mode |= ModeMouseDrag
		}
	case PrivateReportAllMouseMotion:
		t.mode &^= ModeMouse
		if on {
			t.mode |= ModeMouseMotion
		}
	case PrivateReportFocusInOut:
		set(ModeFocusInOut)
	case PrivateBracketedPaste:
		set(ModeBracketedPaste)
	case PrivateSgrMouse:
		// The mouse-encoding bits (SGR ?1006 / UTF-8 ?1005 / urxvt ?1015) are mutually exclusive — one report shape at a time; ModeMouse (WHICH events report) is untouched.
		t.mode &^= ModeSgrMouse | ModeUtf8Mouse | ModeUrxvtMouse
		if on {
			t.mode |= ModeSgrMouse
		}
	case PrivateUrxvtMouse:
		// ?1015 (crane extension): same mutual-exclusion as SGR/UTF-8.
		t.mode &^= ModeSgrMouse | ModeUtf8Mouse | ModeUrxvtMouse
		if on {
			t.mode |= ModeUrxvtMouse
		}
	case PrivateUtf8Mouse:
		t.mode &^= ModeSgrMouse | ModeUtf8Mouse | ModeUrxvtMouse
		if on {
			t.mode |= ModeUtf8Mouse
		}
	case PrivateAlternateScroll:
		set(ModeAlternateScroll)
	case PrivateLineWrap:
		set(ModeLineWrap)
	case PrivateOrigin:
		set(ModeOrigin)
		// Ghostty homes on both directions; cursorTo resolves the home relative to the new state.
		t.cursorTo(0, 0)
	case PrivateColumnMode:
		// Side effects run either way; the DECRQM-reportable 132-col selection tracks here.
		t.mode = t.mode.Set(ModeColumn132, on)
		t.deccolm()
	case PrivateBlinkingCursor:
		t.blinkingCursor = on
	case PrivateGraphemeCluster:
		set(ModeGraphemeCluster)
	case PrivateReverseWrap:
		set(ModeReverseWrap)
	case PrivateReverseWrapExtended:
		set(ModeReverseWrapExtended)
	case PrivateLeftRightMargin:
		// DECLRMM (?69) arms the DECSLRM margins — arming installs nothing (margins come from CSI Pl;Pr s); disarming clears installed margins without homing the cursor.
		set(ModeLeftRightMargin)
		if !on {
			t.resetLeftRightMargins()
		}
	case PrivateSyncUpdate:
	case PrivateReportColorScheme:
		// kitty 2031: set/reset records only — the ?997;n report fires on the next real host-side flip; enabling does NOT report the current side.
		set(ModeReportColorScheme)
	case PrivateInBandSizeReports:
		// kitty 2048: enabling reports the committed pixel geometry immediately on EVERY enable; disabling is silent; with no committed geometry (SetCellSize never ran) nothing reports and the mode still sets.
		set(ModeInBandSizeReports)
		if on {
			if rep := t.SizeReport2048(); rep != nil {
				t.writePTY(rep)
			}
		}
	case PrivateSixelDisplayMode:
		set(ModeSixelDisplay)
	case PrivateSixelCursorRight:
		set(ModeSixelCursorRight)
	case PrivateSmoothScroll:
		set(ModeSmoothScroll)
	case PrivateReverseVideo:
		set(ModeReverseVideo)
	case PrivatePrintFormFeed:
		set(ModePrintFormFeed)
	case PrivatePrintExtent:
		set(ModePrintExtent)
	case PrivateHebrewEchoMode:
		set(ModeHebrewEchoMode)
	case PrivateNationalCharset:
		set(ModeNationalCharset)
	case PrivateNumericKeypad:
		set(ModeNumericKeypad)
	case PrivateBackarrowKey:
		set(ModeBackarrowKey)
	case PrivateNoClearOnColumnMode:
		set(ModeNCSM)
	default:
		// An unknown private-mode number is ignored; observed via the unknown-sequence seam.
		t.unknownSeq(KindMode, fmt.Sprintf("DEC %s %d", hOrL(on), raw))
	}
}

// hOrL names the DECSET/DECRESET direction in unknown-sequence identities.
func hOrL(on bool) string {
	if on {
		return "h"
	}
	return "l"
}

// privateModeState is the DECRQM reply state for a private mode: 1 set / 2 reset / 0 not-supported.
func (t *Crosswords) privateModeState(raw uint16) byte {
	switch NamedPrivateMode(raw) {
	case PrivateCursorKeys:
		return modeStateBool(t.mode.Has(ModeAppCursor))
	case PrivateOrigin:
		return modeStateBool(t.mode.Has(ModeOrigin))
	case PrivateLineWrap:
		return modeStateBool(t.mode.Has(ModeLineWrap))
	case PrivateBlinkingCursor:
		return modeStateBool(t.blinkingCursor)
	case PrivateShowCursor:
		return modeStateBool(t.mode.Has(ModeShowCursor))
	case PrivateReportX10MouseClicks:
		return modeStateBool(t.mode.Has(ModeMouseReportX10))
	case PrivateReportMouseClicks:
		return modeStateBool(t.mode.Has(ModeMouseReportClick))
	case PrivateReportCellMouseMotion:
		return modeStateBool(t.mode.Has(ModeMouseDrag))
	case PrivateReportAllMouseMotion:
		return modeStateBool(t.mode.Has(ModeMouseMotion))
	case PrivateReportFocusInOut:
		return modeStateBool(t.mode.Has(ModeFocusInOut))
	case PrivateUtf8Mouse:
		return modeStateBool(t.mode.Has(ModeUtf8Mouse))
	case PrivateSgrMouse:
		return modeStateBool(t.mode.Has(ModeSgrMouse))
	case PrivateUrxvtMouse:
		return modeStateBool(t.mode.Has(ModeUrxvtMouse))
	case PrivateAlternateScroll:
		return modeStateBool(t.mode.Has(ModeAlternateScroll))
	case PrivateUrgencyHints:
		return modeStateBool(t.mode.Has(ModeUrgencyHints))
	case PrivateSwapScreenAndSetRestoreCursor:
		return modeStateBool(t.mode.Has(ModeAltScreen))
	case PrivateUseLegacyAlternateScreen:
		return modeStateBool(t.mode.Has(ModeAltScreen))
	case PrivateUseAlternateScreen:
		return modeStateBool(t.mode.Has(ModeAltScreen))
	case PrivateSaveRestoreCursor:
		// ?1048 is an action, not a toggle — xterm reports it as set (the capability is always available).
		return modeStateSet
	case PrivateBracketedPaste:
		return modeStateBool(t.mode.Has(ModeBracketedPaste))
	case PrivateGraphemeCluster:
		return modeStateBool(t.mode.Has(ModeGraphemeCluster))
	case PrivateReverseWrap:
		return modeStateBool(t.mode.Has(ModeReverseWrap))
	case PrivateReverseWrapExtended:
		return modeStateBool(t.mode.Has(ModeReverseWrapExtended))
	case PrivateLeftRightMargin:
		// ?69 is supported here (answers the DECRQM form).
		return modeStateBool(t.mode.Has(ModeLeftRightMargin))
	case PrivateSixelDisplayMode:
		return modeStateBool(t.mode.Has(ModeSixelDisplay))
	case PrivateSixelCursorRight:
		return modeStateBool(t.mode.Has(ModeSixelCursorRight))
	case PrivateSyncUpdate:
		// ?2026 reports real state: set while the BSU window is armed (the buffered frame flushes at its deadline or the ESU), reset while idle.
		return modeStateBool(t.syncArmed())
	case PrivateReportColorScheme:
		return modeStateBool(t.mode.Has(ModeReportColorScheme))
	case PrivateInBandSizeReports:
		return modeStateBool(t.mode.Has(ModeInBandSizeReports))
	case PrivateColumnMode:
		return modeStateBool(t.mode.Has(ModeColumn132))
	case PrivateSmoothScroll:
		return modeStateBool(t.mode.Has(ModeSmoothScroll))
	case PrivateReverseVideo:
		return modeStateBool(t.mode.Has(ModeReverseVideo))
	case PrivatePrintFormFeed:
		return modeStateBool(t.mode.Has(ModePrintFormFeed))
	case PrivatePrintExtent:
		return modeStateBool(t.mode.Has(ModePrintExtent))
	case PrivateHebrewEchoMode:
		return modeStateBool(t.mode.Has(ModeHebrewEchoMode))
	case PrivateNationalCharset:
		return modeStateBool(t.mode.Has(ModeNationalCharset))
	case PrivateNumericKeypad:
		return modeStateBool(t.mode.Has(ModeNumericKeypad))
	case PrivateBackarrowKey:
		return modeStateBool(t.mode.Has(ModeBackarrowKey))
	case PrivateNoClearOnColumnMode:
		return modeStateBool(t.mode.Has(ModeNCSM))
	}
	return modeStateNotSupported
}

// modeState values: 0 NotSupported (reset-side DECRQM callers keep it apart from the reply), 1 Set, 2 Reset, 4 PermanentlyReset (the DECRQM wire value for modes the model does not recognize).
const (
	modeStateNotSupported     byte = 0
	modeStateSet              byte = 1
	modeStateReset            byte = 2
	modeStatePermanentlyReset byte = 4
)

func modeStateBool(on bool) byte {
	if on {
		return modeStateSet
	}
	return modeStateReset
}

// deccolm is DECCOLM (DECSET 3): reset the scroll region and clear the grid (side effects only); the DECSLRM margins reset too while DECLRMM itself stays armed.
func (t *Crosswords) deccolm() {
	t.resetLeftRightMargins()
	t.setScrollingRegion(1, 0) // full screen
	// ?95 (DECNCSM) suppresses the clear — xterm's VT-level-5 wording esctest pins; explicit levels 61..64 keep xterm's always-clear (the unset level keeps the pre-gate behavior).
	if !t.mode.Has(ModeNCSM) || (t.conformanceLevel != 0 && t.conformanceLevel != 65) {
		t.grid.ResetRegion(0, gridBottom(t))
	}
	t.markFullyDamaged()
}

// swapAlt is the ?1049 swap: entering copies the primary cursor onto the alt screen, saves it, and blanks the alt contents; leaving just swaps back. The kitty keyboard-mode stack follows its screen; modifyOtherKeys persists; the per-screen graphics state and selections swap along.
func (t *Crosswords) swapAlt() {
	entering := !t.mode.Has(ModeAltScreen)
	if entering {
		// Entering alt (?1049): pin the primary cursor position onto the alt grid and blank the visible rows via ResetRegion (Grid.Reset would zero the cursor seam + clear scrollback); the alt cursor TEMPLATE starts DEFAULT.
		t.inactiveGrid.SetCursorPos(t.grid.CursorPos())
		// The lazy pen rides the grid — zero it with the template or a dirty pen materializes stale content on the alt screen's first reset fill; Sync makes the zero explicit (interns to the default sentinel).
		t.inactiveGrid.SetPenStyle(grid.Style{})
		t.inactiveGrid.SyncPenStyle()
		t.inactiveGrid.SetCursorTemplate(grid.Cell(0))
		t.inactiveGrid.SetCursorShouldWrap(t.grid.CursorShouldWrap())
		t.grid.SaveCursor(t.mode.Has(ModeOrigin))
		t.inactiveGrid.ResetRegion(0, grid.Line(t.inactiveGrid.ScreenLines()))
	}
	// Swap grids.
	t.grid, t.inactiveGrid = t.inactiveGrid, t.grid
	t.mode ^= ModeAltScreen
	t.markFullyDamaged()
	// The kitty keyboard-mode stack follows the screen it was set on (an alt-screen TUI's mode reverts on exit); modifyOtherKeys persists.
	t.keyboardModeStack, t.inactiveKeyboardModeStack = t.inactiveKeyboardModeStack, t.keyboardModeStack
	t.keyboardModeIdx, t.inactiveKeyboardModeIdx = t.inactiveKeyboardModeIdx, t.keyboardModeIdx
	// Per-screen graphics: the sets follow their screens; sets only mutate while active, so a plain struct assignment is safe. The byte pool re-seats around the swap — the parked screen's share uncharges, the incoming screen's retakes.
	t.reseatGraphicsLedger()
	t.graphicsScreen, t.inactiveGraphicsScreen = t.inactiveGraphicsScreen, t.graphicsScreen
	t.reseatGraphicsLedger()
	if entering {
		// The alt screen starts blank graphics-wise: stale sixel/iTerm2 placements from a previous alt session die with its contents (kitty state intentionally persists per screen); the incoming set is now active so filterGraphics runs on it.
		t.filterGraphics(func(p graphics.PlacedImage) bool { return !isAtlasPlacement(p) })
	}
	// Per-screen selections: the screens exchange their live selections (the primary's mark is stashed while vim owns the pointer; the alt starts selection-free).
	t.selection, t.altScreenSelection = t.altScreenSelection, t.selection
}

// swapAltCopyCursor is the legacy ?47/?1047 swap: no save, no clear — the live cursor (pos + template + wrap flag) is copied onto the inactive grid symmetrically, then the grids swap; ?1047's clear-on-exit is the caller's job; selections exchange like the ?1049 path.
func (t *Crosswords) swapAltCopyCursor() {
	t.inactiveGrid.SetCursorPos(t.grid.CursorPos())
	// Carry the pen VALUE and re-intern into the destination grid's own table — style ids are per-grid-l; the primary's style id resolves against the WRONG table on the alt grid.
	tmpl := *t.grid.CursorTemplate()
	// Same locality for the template's EXTRAS id: carry the CONTENT and re-intern into the destination table, or an OSC 8 link open across the swap resolves (and grafts) against the wrong table.
	if id := tmpl.ExtrasID(); id != 0 {
		if ext := t.grid.ExtrasContent(id); ext != nil {
			tmpl = tmpl.WithExtrasID(t.inactiveGrid.ExtrasAlloc(*ext))
		} else {
			tmpl = tmpl.WithExtrasID(0) // freed source id: no dangling ride
		}
	}
	t.inactiveGrid.SetPenStyle(t.grid.PenStyle())
	t.inactiveGrid.SetCursorTemplate(tmpl)
	t.inactiveGrid.SyncPenStyle() // stamps THIS table's id for the pen
	t.inactiveGrid.SetCursorShouldWrap(t.grid.CursorShouldWrap())
	t.grid, t.inactiveGrid = t.inactiveGrid, t.grid
	t.mode ^= ModeAltScreen
	t.markFullyDamaged()
	// Per-screen graphics swap, NO purge — the ?47/?1047 contract is "the alt screen retains its contents"; the pool re-seats around it like ?1049's swap does.
	t.reseatGraphicsLedger()
	t.graphicsScreen, t.inactiveGraphicsScreen = t.inactiveGraphicsScreen, t.graphicsScreen
	t.reseatGraphicsLedger()
	// Per-screen selection exchange (same reasoning as the ?1049 path).
	t.selection, t.altScreenSelection = t.altScreenSelection, t.selection
}
