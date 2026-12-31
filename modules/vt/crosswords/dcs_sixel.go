// DCS seam on [Crosswords]: Hook/Put/PutSlice/Unhook drive one active session — bare `q` → Sixel decoder, `$ q` → DECRQSS, `+ q` → XTGETTCAP (per-name hit→reply / miss→silence from the capability table), `= 1|2 s` → the legacy synchronized-update BSU/ESU arming the same ?2026 window terminal_sync.go drives.

package crosswords

import (
	"strconv"

	"github.com/antgroup/hugescm/modules/vt/grid"
	"github.com/antgroup/hugescm/modules/vt/parser"
)

// Hook is parser.Perform.Hook: final `q` + intermediate `$` → DECRQSS, `q` + `+` → XTGETTCAP, `s` + `=` → legacy synchronized-update BSU/ESU (param 1 arms, 2 disarms), bare `q` → Sixel; the intermediate checks are required because DECRQSS/XTGETTCAP share final `q` with Sixel and would misroute as raster data otherwise.
func (t *Crosswords) Hook(params *parser.Params, intermediates []byte, ignore bool, action rune) {
	t.clearPendingPrepend()
	switch {
	case action == 'q' && !ignore && len(intermediates) == 1 && intermediates[0] == '$':
		// DECRQSS. Open the session; body (the setting mnemonic) accumulates.
		t.decrqssActive = true
		t.decrqssBody = t.decrqssBody[:0]
	case action == 'q' && !ignore && len(intermediates) == 1 && intermediates[0] == '+':
		// XTGETTCAP (DCS + q): the body (hex-encoded ';'-separated cap names) accumulates; Unhook answers each from the capability table.
		t.xtgettcapActive = true
		t.xtgettcapBody = t.xtgettcapBody[:0]
	case action == 'q' && !ignore && len(intermediates) == 0:
		var shared []ColorRGB
		if !t.mode.Has(ModeSixelPrivPalette) {
			shared = t.sixelPalette
		}
		t.sixel = newSixelParser(params, shared)
	case action == 's' && !ignore && len(intermediates) == 1 && intermediates[0] == '=':
		// Legacy sync markers `DCS = 1 s` (BSU) / `DCS = 2 s` (ESU) — must gate presentation like CSI ?2026; this is the live-ingress arm (armed ingress is buffered pre-parser, markers caught by advanceSyncCsi's scan).
		param := 0
		if groups := params.Groups(); len(groups) > 0 && len(groups[0]) > 0 {
			param = int(groups[0][0])
		}
		switch param {
		case 1:
			t.armSync()
		case 2:
			t.disarmSync()
		}
	default:
		// Any other DCS hook opens no session, so the overridden Put/PutSlice/Unhook drop it — observed so the drop is measurable.
		t.unknownSeq(KindDcs, dcsName(intermediates, action))
	}
}

// decrqssBodyCap bounds the DECRQSS mnemonic body (mnemonics are ≤3 bytes; past it the reply is "not recognized" and the buffer cannot grow unbounded); xtgettcapBodyCap mirrors it.
const decrqssBodyCap = 16

// appendDECRQSS accumulates the DECRQSS setting mnemonic, bounded by decrqssBodyCap.
func (t *Crosswords) appendDECRQSS(b []byte) {
	room := decrqssBodyCap - len(t.decrqssBody)
	if room <= 0 {
		return
	}
	if len(b) > room {
		b = b[:room]
	}
	t.decrqssBody = append(t.decrqssBody, b...)
}

// xtgettcapBodyCap bounds the XTGETTCAP cap-name list at 4 KiB — anything longer cannot match the capability table anyway.
const xtgettcapBodyCap = 4096

// appendXTGETCAP accumulates the XTGETTCAP hex-encoded ';'-separated cap-name list, bounded by xtgettcapBodyCap.
func (t *Crosswords) appendXTGETCAP(b []byte) {
	room := xtgettcapBodyCap - len(t.xtgettcapBody)
	if room <= 0 {
		return
	}
	if len(b) > room {
		b = b[:room]
	}
	t.xtgettcapBody = append(t.xtgettcapBody, b...)
}

// Put feeds one byte to the active session (rare — the Williams parser bulk-calls PutSlice); errors drop.
func (t *Crosswords) Put(b byte) {
	t.clearPendingPrepend()
	if t.decrqssActive {
		t.appendDECRQSS([]byte{b})
		return
	}
	if t.xtgettcapActive {
		t.appendXTGETCAP([]byte{b})
		return
	}
	if t.sixel != nil {
		_ = t.sixel.put(b) // malformed sixel bytes drop; Unhook discards the raster
	}
}

// PutSlice feeds a bulk DCS passthrough run (the Williams fast-path); overrides PerformDefaults.PutSlice so the run reaches the decoder instead of looping the no-op Put.
func (t *Crosswords) PutSlice(b []byte) {
	t.clearPendingPrepend()
	if t.decrqssActive {
		t.appendDECRQSS(b)
		return
	}
	if t.xtgettcapActive {
		t.appendXTGETCAP(b)
		return
	}
	if t.sixel == nil {
		return
	}
	for i := range b {
		_ = t.sixel.put(b[i]) // malformed sixel bytes drop; Unhook discards the raster
	}
}

// Unhook finalizes the active session: DECRQSS replies, Sixel decodes its raster and places the image into the inline store at the cursor (right-of-image move); decode errors drop.
func (t *Crosswords) Unhook() {
	t.clearPendingPrepend()
	if t.decrqssActive {
		t.decrqssActive = false
		// decrqssBody resets on the next Hook; reply from the current snapshot first.
		t.replyDECRQSS(t.decrqssBody)
		return
	}
	if t.xtgettcapActive {
		t.xtgettcapActive = false
		t.replyXTGETCAP(t.xtgettcapBody)
		return
	}
	s := t.sixel
	t.sixel = nil
	if s == nil {
		return
	}
	gd, palette, err := s.finish()
	if err != nil {
		return
	}
	// The registers the raster used carry forward — even when the raster itself is empty (a
	// palette-definition-only stream still re-arms the device palette): the next image that names
	// no colors of its own keeps drawing with them.
	if len(palette) > 0 && !t.mode.Has(ModeSixelPrivPalette) {
		t.sixelPalette = palette
	}
	if gd.Width <= 0 || gd.Height <= 0 {
		return
	}
	gd.ID = t.nextAtlasGraphicID()
	switch {
	case t.mode.Has(ModeSixelDisplay):
		// ?80 (DECSDM): no scrolling — the raster anchors at the screen's top-left and the cursor stays put.
		t.placeInlineImageAt(gd, cursorDoNotMove, 0, 0)
	case t.mode.Has(ModeSixelCursorRight):
		t.placeInlineImage(gd, cursorBesideImage)
	default:
		t.placeInlineImage(gd, cursorRightOfImage)
	}
}

// replyDECRQSS answers DECRQSS: recognized settings reply `DCS 1 $ r {value} ST` (sgr/decscusr/decstbm/decscl/decscs/decslrm/decsasd/decssdt/decsace/decslpp/decsnls), everything else `DCS 0 $ r ST` (the spec-true nack). The SGR arm answers the exacting round-trip shapes — fancy underlines 4:{2|3|4|5} and the SGR 58 underline color, both dropped by the replay writeSgr.
func (t *Crosswords) replyDECRQSS(setting []byte) {
	switch string(setting) {
	case "m": // SGR — the live pen's current SGR.
		reply := writeSgrReply(t, []byte("\x1bP1$r"))
		reply = append(reply, "\x1b\\"...)
		t.writePTY(reply)
	case " q": // DECSCUSR (intermediate SP + final q).
		t.writeTTYf("\x1bP1$r%c q\x1b\\", t.decscusrCode())
	case "r": // DECSTBM — 1-indexed top;bottom (scrollEnd is exclusive).
		t.writeTTYf("\x1bP1$r%d;%dr\x1b\\", int(t.scrollStart)+1, int(t.scrollEnd))
	case "s": // DECSLRM — 1-indexed left;right (marginRightEx is exclusive); the unset margins report the full width.
		t.writeTTYf("\x1bP1$r%d;%ds\x1b\\", int(t.marginLeft)+1, int(t.marginRightEx))
	case `"p`: // DECSCL — conformance level + 8-bit-C1 flag.
		if level, c1 := t.conformanceReply(); c1 {
			t.writeTTYf("\x1bP1$r%d;1\"p\x1b\\", level)
		} else {
			t.writeTTYf("\x1bP1$r%d;0\"p\x1b\\", level)
		}
	case `"q`: // DECSCA — 1 while the remembered class is DEC, else 0.
		if t.protectedMode == protectedModeDEC {
			t.writePTY([]byte("\x1bP1$r1\"q\x1b\\"))
		} else {
			t.writePTY([]byte("\x1bP1$r0\"q\x1b\\"))
		}
	case "$}": // DECSASD — status display.
		t.writeTTYf("\x1bP1$r%d$}\x1b\\", t.statusDisplay)
	case "$~": // DECSSDT — status line type.
		t.writeTTYf("\x1bP1$r%d$~\x1b\\", t.statusLineType)
	case "*x": // DECSACE — attribute change extent.
		t.writeTTYf("\x1bP1$r%d*x\x1b\\", t.attrChangeExtent)
	case "*|": // DECSNLS — lines per screen (tracked value, else the screen height).
		if t.linesPerScreen != 0 {
			t.writeTTYf("\x1bP1$r%d*|\x1b\\", t.linesPerScreen)
		} else {
			t.writeTTYf("\x1bP1$r%d*|\x1b\\", t.grid.ScreenLines())
		}
	case ">4m": // XTQMODKEYS DECRQSS form — the payload `CSI ? 4 m` echoes: the tracked modifyOtherKeys level.
		lv, _ := t.ModifyOtherKeys()
		t.writeTTYf("\x1bP1$r>4;%dm\x1b\\", lv)
	case "t": // DECSLPP — lines per page (tracked value, else the screen height).
		if t.linesPerPage != 0 {
			t.writeTTYf("\x1bP1$r%dt\x1b\\", t.linesPerPage)
		} else {
			t.writeTTYf("\x1bP1$r%dt\x1b\\", t.grid.ScreenLines())
		}
	default:
		t.writePTY([]byte("\x1bP0$r\x1b\\"))
	}
}

// writeSgrReply appends the DECRQSS `m` body reproducing the live pen's SGR state starting at `0;…m` (no CSI prefix; the caller frames it in DCS 1 $ r … ST): attribute order mirrors writeSgr but as the round-trip encoder — fancy underlines carry their subparameter and the underline color rides SGR 58; default/Named colors and unrenderables (blink 5, overline 53) emit nothing.
func writeSgrReply(t *Crosswords, out []byte) []byte {
	out = append(out, '0')
	// The pen is authoritative: the cursor template's style id can lag until the next SyncPenStyle.
	st := t.penStyle()
	f := st.Flags & grid.SgrFlagsMask()
	if f.Has(grid.FlagBold) {
		out = append(out, ";1"...)
	}
	if f.Has(grid.FlagDim) {
		out = append(out, ";2"...)
	}
	if f.Has(grid.FlagItalic) {
		out = append(out, ";3"...)
	}
	switch f & grid.AllUnderlinesMask() {
	case grid.FlagUnderline:
		out = append(out, ";4"...)
	case grid.FlagDoubleUnderline:
		out = append(out, ";4:2"...)
	case grid.FlagUndercurl:
		out = append(out, ";4:3"...)
	case grid.FlagDottedUnderline:
		out = append(out, ";4:4"...)
	case grid.FlagDashedUnderline:
		out = append(out, ";4:5"...)
	}
	if f.Has(grid.FlagInverse) {
		out = append(out, ";7"...)
	}
	if f.Has(grid.FlagHide) {
		out = append(out, ";8"...)
	}
	if f.Has(grid.FlagStrikeout) {
		out = append(out, ";9"...)
	}
	out = pushColor(out, st.FG, true)
	out = pushColor(out, st.BG, false)
	switch st.UnderlineColor.Kind() {
	case grid.ColorIndexed:
		out = append(out, ";58;5;"...)
		out = strconv.AppendUint(out, uint64(st.UnderlineColor.Index()), 10)
	case grid.ColorSpec:
		out = append(out, ";58;2;"...)
		out = strconv.AppendUint(out, uint64(st.UnderlineColor.R()), 10)
		out = append(out, ';')
		out = strconv.AppendUint(out, uint64(st.UnderlineColor.G()), 10)
		out = append(out, ';')
		out = strconv.AppendUint(out, uint64(st.UnderlineColor.B()), 10)
	}
	out = append(out, 'm')
	return out
}

// decscusrCode maps the live cursor shape + blink to the DECSCUSR Ps reproducing it (block 1/2, underline 3/4, beam 5/6; odd blinks, steady = +1); DECSCUSR has no hidden shape, so a hidden cursor reports the configured default.
func (t *Crosswords) decscusrCode() byte {
	shape := t.cursorShape
	if shape == CursorShapeHidden {
		shape = t.defaultCursorShape
		if shape == CursorShapeHidden {
			shape = CursorShapeBlock
		}
	}
	code := byte('2') // steady block is the default DECSCUSR shape (DECSCUSR Ps=2).
	switch shape {
	case CursorShapeBlock:
		if t.blinkingCursor {
			code = '1'
		}
	case CursorShapeUnderline:
		code = '4'
		if t.blinkingCursor {
			code = '3'
		}
	case CursorShapeBeam:
		code = '6'
		if t.blinkingCursor {
			code = '5'
		}
	}
	return code
}
