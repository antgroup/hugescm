// Key encoding helpers: legacy, kitty, and modifyOtherKeys sequences.

package vt

import (
	"strconv"
	"unicode/utf8"
)

func baseLayoutLegacy(dst []byte, event *KeyEvent, mods Modifiers, ctx EncodeContext) ([]byte, bool) {
	if event.BaseLayoutKey == 0 || event.Key.Kind != KeyChar {
		return nil, false
	}
	if ctx.Kitty.Has(KittyReportAllAsEsc) || ctx.Kitty.Has(KittyDisambiguate) {
		return nil, false
	}
	base := event.BaseLayoutKey
	if !isLegacyASCII(base) || isLegacyASCII(event.Key.Char) {
		return nil, false
	}
	ctrl := mods.Has(ModCtrl)
	alt := mods.Has(ModAlt)
	if mods.Difference(ModCtrl|ModAlt|ModCapsLock|ModNumLock|ModScrollLock) != 0 || (!ctrl && !alt) {
		return nil, false
	}
	if ctrl {
		b, ok := ctrlByte(base)
		if !ok {
			return nil, false
		}
		if alt && ctx.AltIsMeta {
			return append(dst, 0x1b, b), true
		}
		return append(dst, b), true
	}
	if !ctx.AltIsMeta {
		return nil, false
	}
	return append(dst, 0x1b, byte(base)), true
}

func isLegacyASCII(r rune) bool {
	return (r >= 0x20 && r <= 0x7e)
}

// needsDisambiguation reports whether the legacy form loses information the terminal asked to see.
func needsDisambiguation(key Key, mods Modifiers) bool {
	if mods.Has(ModCtrl) || mods.Has(ModAlt) {
		return true
	}
	return key.Kind == KeyEscape
}

// encodeKitty encodes in kitty's form into caller scratch; mods is what the mods param reports.
func encodeKitty(dst []byte, event *KeyEvent, mods Modifiers, ctx *EncodeContext) []byte {
	out := append(dst, 0x1b, '[')

	if n, ok := tildeNumber(event.Key); ok {
		out = strconv.AppendUint(out, uint64(n), 10)
		out = pushModsAndEvent(out, mods, event.Action, ctx.Kitty)
		out = append(out, '~')
		return out
	}

	if final, _, ok := csiFinal(event.Key); ok {
		// A modifier or event type needs the leading 1 so params line up.
		hasParams := !mods.IsEmpty() || (ctx.Kitty.Has(KittyReportEventTypes) && event.Action != KeyPress)
		if hasParams {
			out = append(out, '1')
		}
		out = pushModsAndEvent(out, mods, event.Action, ctx.Kitty)
		out = append(out, final)
		return out
	}

	codepoint := kittyCodepoint(event.Key)
	if codepoint == 0 {
		return dst
	}
	out = strconv.AppendUint(out, uint64(codepoint), 10)
	if shifted, hasShifted, base, hasBase := alternateKeys(event, ctx); hasShifted || hasBase {
		out = append(out, ':')
		if hasShifted {
			out = strconv.AppendUint(out, uint64(shifted), 10)
		}
		if hasBase {
			out = append(out, ':')
			out = strconv.AppendUint(out, uint64(base), 10)
		}
	}
	// The text is the third parameter, so an unused modifier slot stays empty.
	modsEmitted := !mods.IsEmpty() || (ctx.Kitty.Has(KittyReportEventTypes) && event.Action != KeyPress)
	out = pushModsAndEvent(out, mods, event.Action, ctx.Kitty)
	if text := associatedText(event, ctx); text != "" {
		out = append(out, ';')
		if !modsEmitted {
			out = append(out, ';')
		}
		first := true
		for _, c := range text {
			if isC0(c) {
				continue
			}
			if !first {
				out = append(out, ':')
			}
			first = false
			out = strconv.AppendUint(out, uint64(c), 10)
		}
	}
	return append(out, 'u')
}

// alternateKeys returns the shifted and base-layout keys for report-alternate-keys.
func alternateKeys(event *KeyEvent, ctx *EncodeContext) (uint32, bool, uint32, bool) {
	if !ctx.Kitty.Has(KittyReportAlternateKeys) || event.Key.Kind != KeyChar {
		return 0, false, 0, false
	}
	var (
		shifted    uint32
		hasShifted bool
		base       uint32
		hasBase    bool
	)
	if event.Mods.Has(ModShift) {
		switch {
		case event.ShiftedKey != 0:
			shifted, hasShifted = uint32(event.ShiftedKey), true
		case event.ShiftedKey == 0 && !event.Mods.Has(ModAlt) && !event.Mods.Has(ModCtrl):
			chars := []rune(event.Text)
			if len(chars) == 1 && chars[0] != event.Key.Char && !isC0(chars[0]) {
				shifted, hasShifted = uint32(chars[0]), true
			}
		}
	}
	if event.BaseLayoutKey != 0 {
		base, hasBase = uint32(event.BaseLayoutKey), true
	}
	return shifted, hasShifted, base, hasBase
}

// associatedText is what the key typed under report-all; never on release or chords, control chars skipped.
func associatedText(event *KeyEvent, ctx *EncodeContext) string {
	if !ctx.Kitty.Has(KittyReportAssociatedText) || !ctx.Kitty.Has(KittyReportAllAsEsc) {
		return ""
	}
	if event.Action == KeyRelease || event.Key.Kind != KeyChar {
		return ""
	}
	if event.Mods.Has(ModCtrl) || event.Mods.Has(ModSuper) ||
		(event.Mods.Has(ModAlt) && ctx.AltIsMeta) {
		return ""
	}
	for _, c := range event.Text {
		if !isC0(c) {
			return event.Text
		}
	}
	return ""
}

// isC0 reports whether r is a C0 control or DEL.
func isC0(r rune) bool { return r < 0x20 || r == 0x7f }

// pushModsAndEvent appends the shared modifier/event param pair.
func pushModsAndEvent(b []byte, mods Modifiers, action KeyAction, kitty KittyFlags) []byte {
	reportEvent := kitty.Has(KittyReportEventTypes) && action != KeyPress
	if mods.IsEmpty() && !reportEvent {
		return b
	}
	b = append(b, ';')
	b = strconv.AppendUint(b, uint64(mods.param()), 10)
	if reportEvent {
		b = append(b, ':')
		b = strconv.AppendUint(b, uint64(action.kittyEventParam()), 10)
	}
	return b
}

// encodeModifyOtherKeys is `CSI 27 ; mods ; codepoint ~`.
func encodeModifyOtherKeys(dst []byte, codepoint uint32, mods Modifiers) []byte {
	if dst == nil {
		dst = make([]byte, 0, 32)
	}
	out := append(dst, "\x1b[27;"...)
	out = strconv.AppendUint(out, uint64(mods.param()), 10)
	out = append(out, ';')
	out = strconv.AppendUint(out, uint64(codepoint), 10)
	return append(out, '~')
}

// ss3 marks when a key's unmodified form uses SS3 rather than CSI.
type ss3 uint8

const (
	// ss3WhenAppCursor: only in application cursor mode.
	ss3WhenAppCursor ss3 = iota
	// ss3Always: F1..F4 are SS3 by convention, independent of DECCKM.
	ss3Always
)

// encodeLegacy returns nil when legacy cannot express the key.
func encodeLegacy(dst []byte, key Key, mods Modifiers, text string, ctx *EncodeContext) []byte {
	// Any modifier takes the parameterised CSI form for keys that have one.
	if final, ss, ok := csiFinal(key); ok {
		if mods.IsEmpty() {
			if ss == ss3Always || ctx.AppCursor {
				if dst == nil {
					return []byte{0x1b, 'O', final}
				}
				return append(dst, 0x1b, 'O', final)
			}
			if dst == nil {
				return []byte{0x1b, '[', final}
			}
			return append(dst, 0x1b, '[', final)
		}
		dst = append(dst, "\x1b[1;"...)
		dst = strconv.AppendUint(dst, uint64(mods.param()), 10)
		return append(dst, final)
	}

	if n, ok := tildeNumber(key); ok {
		if dst == nil {
			var buf [16]byte
			out := buf[:0:cap(buf)]
			out = append(out, "\x1b["...)
			out = strconv.AppendUint(out, uint64(n), 10)
			if !mods.IsEmpty() {
				out = append(out, ';')
				out = strconv.AppendUint(out, uint64(mods.param()), 10)
			}
			return append(out, '~')
		}
		dst = append(dst, "\x1b["...)
		dst = strconv.AppendUint(dst, uint64(n), 10)
		if !mods.IsEmpty() {
			dst = append(dst, ';')
			dst = strconv.AppendUint(dst, uint64(mods.param()), 10)
		}
		return append(dst, '~')
	}

	alt := mods.Has(ModAlt)
	ctrl := mods.Has(ModCtrl)

	var base legacyBase
	switch key.Kind {
	case KeyEnter:
		base = legacyBase{kind: legacyBaseByte, char: '\r'}
	case KeyTab:
		if mods.Has(ModShift) {
			// Shift-Tab is back-tab, before any base is considered.
			return append(dst, 0x1b, '[', 'Z')
		}
		base = legacyBase{kind: legacyBaseByte, char: '\t'}
	case KeyBackspace:
		base = legacyBase{kind: legacyBaseByte, char: 0x7f}
	case KeyEscape:
		base = legacyBase{kind: legacyBaseByte, char: 0x1b}
	case KeyNumpad:
		switch key.Numpad {
		case NumpadLeft:
			return encodeLegacy(dst, Left, mods, text, ctx)
		case NumpadRight:
			return encodeLegacy(dst, Right, mods, text, ctx)
		case NumpadUp:
			return encodeLegacy(dst, Up, mods, text, ctx)
		case NumpadDown:
			return encodeLegacy(dst, Down, mods, text, ctx)
		case NumpadPageUp:
			return encodeLegacy(dst, PageUp, mods, text, ctx)
		case NumpadPageDown:
			return encodeLegacy(dst, PageDown, mods, text, ctx)
		case NumpadHome:
			return encodeLegacy(dst, Home, mods, text, ctx)
		case NumpadEnd:
			return encodeLegacy(dst, End, mods, text, ctx)
		case NumpadInsert:
			return encodeLegacy(dst, Insert, mods, text, ctx)
		case NumpadDelete:
			return encodeLegacy(dst, Delete, mods, text, ctx)
		case NumpadEnter:
			base = legacyBase{kind: legacyBaseByte, char: '\r'}
		case NumpadAdd:
			base = legacyBase{kind: legacyBaseText, text: "+"}
		case NumpadSubtract:
			base = legacyBase{kind: legacyBaseText, text: "-"}
		case NumpadMultiply:
			base = legacyBase{kind: legacyBaseText, text: "*"}
		case NumpadDivide:
			base = legacyBase{kind: legacyBaseText, text: "/"}
		default:
			if ctrl {
				return nil
			}
			if text != "" {
				base = legacyBase{kind: legacyBaseText, text: text}
			} else if mods.Has(ModNumLock) && !mods.Has(ModShift) {
				if ch := numLockOnChar(key.Numpad); ch != 0 {
					base = legacyBase{kind: legacyBaseRune, rune: ch}
				}
			}
			if base.kind == legacyBaseNone {
				return nil
			}
		}
	case KeyChar:
		char := key.Char
		altAsMeta := alt && ctx.AltIsMeta
		switch {
		case ctrl:
			// A ctrl+key with no control byte sends nothing legacy can express.
			ctrlCode, ok := ctrlByte(char)
			if !ok {
				return nil
			}
			if altAsMeta {
				if dst == nil {
					return []byte{0x1b, ctrlCode}
				}
				return append(append(dst, 0x1b), ctrlCode)
			}
			if dst == nil {
				return []byte{ctrlCode}
			}
			return append(dst, ctrlCode)
		case text != "":
			// Prefer what the platform produced.
			if altAsMeta {
				if dst == nil {
					dst = make([]byte, 0, len(text)+1)
				}
				dst = append(dst, 0x1b)
				return append(dst, text...)
			}
			if dst == nil {
				return []byte(text)
			}
			return append(dst, text...)
		default:
			if altAsMeta {
				if dst == nil {
					dst = make([]byte, 0, 1+utf8.RuneLen(char))
				}
				dst = append(dst, 0x1b)
				return utf8.AppendRune(dst, char)
			}
			if dst == nil {
				return []byte(string(char))
			}
			return utf8.AppendRune(dst, char)
		}
	default:
		// Modifier-as-keys and arrow/fn keys have no legacy base.
		return nil
	}

	if alt && ctx.AltIsMeta {
		dst = append(dst, 0x1b)
	} else if dst == nil {
		switch base.kind {
		case legacyBaseByte:
			return []byte{base.char}
		case legacyBaseText:
			return []byte(base.text)
		default:
			return []byte(string(base.rune))
		}
	}
	switch base.kind {
	case legacyBaseByte:
		return append(dst, base.char)
	case legacyBaseText:
		return append(dst, base.text...)
	default:
		return utf8.AppendRune(dst, base.rune)
	}
}

// legacyBaseKind identifies which legacyBase field carries a key's base bytes.
type legacyBaseKind uint8

const (
	legacyBaseNone legacyBaseKind = iota
	legacyBaseByte
	legacyBaseText
	legacyBaseRune
)

// legacyBase holds the single-key bytes encodeLegacy emits before the alt prefix.
type legacyBase struct {
	kind legacyBaseKind
	char byte
	rune rune
	text string
}

// csiFinal returns the final byte of a key's legacy CSI form and whether it uses SS3.
func csiFinal(key Key) (byte, ss3, bool) {
	switch key.Kind {
	case KeyUp:
		return 'A', ss3WhenAppCursor, true
	case KeyDown:
		return 'B', ss3WhenAppCursor, true
	case KeyRight:
		return 'C', ss3WhenAppCursor, true
	case KeyLeft:
		return 'D', ss3WhenAppCursor, true
	case KeyHome:
		return 'H', ss3WhenAppCursor, true
	case KeyEnd:
		return 'F', ss3WhenAppCursor, true
	case KeyF:
		switch key.F {
		case 1:
			return 'P', ss3Always, true
		case 2:
			return 'Q', ss3Always, true
		case 3:
			return 'R', ss3Always, true
		case 4:
			return 'S', ss3Always, true
		}
	}
	return 0, 0, false
}

// tildeNumber returns the number in a key's legacy `CSI n ~` form.
func tildeNumber(key Key) (uint8, bool) {
	switch key.Kind {
	case KeyInsert:
		return 2, true
	case KeyDelete:
		return 3, true
	case KeyPageUp:
		return 5, true
	case KeyPageDown:
		return 6, true
	case KeyF:
		switch key.F {
		case 5:
			return 15, true
		case 6:
			return 17, true
		case 7:
			return 18, true
		case 8:
			return 19, true
		case 9:
			return 20, true
		case 10:
			return 21, true
		case 11:
			return 23, true
		case 12:
			return 24, true
		}
	}
	return 0, false
}

// kittyCodepoint returns the codepoint kitty identifies a key by.
func kittyCodepoint(key Key) uint32 {
	switch key.Kind {
	case KeyChar:
		return uint32(key.Char)
	case KeyEscape:
		return 27
	case KeyEnter:
		return 13
	case KeyTab:
		return 9
	case KeyBackspace:
		return 127
	case KeyInsert:
		return 2
	case KeyDelete:
		return 3
	case KeyLeft:
		return 57417
	case KeyRight:
		return 57418
	case KeyUp:
		return 57419
	case KeyDown:
		return 57420
	case KeyPageUp:
		return 57421
	case KeyPageDown:
		return 57422
	case KeyHome:
		return 57423
	case KeyEnd:
		return 57424
	case KeyF:
		f := min(max(key.F, 1), 35)
		return uint32(57364 + int(f) - 1)
	case KeyCapsLock:
		return 57358
	case KeyScrollLock:
		return 57359
	case KeyNumLock:
		return 57360
	case KeyPrintScreen:
		return 57361
	case KeyPause:
		return 57362
	case KeyContextMenu:
		return 57363
	case KeyShiftLeft:
		return 57441
	case KeyShiftRight:
		return 57447
	case KeyControlLeft:
		return 57442
	case KeyControlRight:
		return 57448
	case KeyAltLeft:
		return 57443
	case KeyAltRight:
		return 57449
	case KeySuperLeft:
		return 57444
	case KeySuperRight:
		return 57450
	case KeyNumpad:
		switch key.Numpad {
		case Numpad0, Numpad1, Numpad2, Numpad3, Numpad4,
			Numpad5, Numpad6, Numpad7, Numpad8, Numpad9:
			return uint32(57399) + uint32(key.Numpad)
		case NumpadDecimal:
			return 57409
		case NumpadDivide:
			return 57410
		case NumpadMultiply:
			return 57411
		case NumpadSubtract:
			return 57412
		case NumpadAdd:
			return 57413
		case NumpadEnter:
			return 57414
		case NumpadEqual:
			return 57415
		case NumpadComma, NumpadSeparator:
			return 57416
		case NumpadLeft:
			return 57417
		case NumpadRight:
			return 57418
		case NumpadUp:
			return 57419
		case NumpadDown:
			return 57420
		case NumpadPageUp:
			return 57421
		case NumpadPageDown:
			return 57422
		case NumpadHome:
			return 57423
		case NumpadEnd:
			return 57424
		case NumpadInsert:
			return 57425
		case NumpadDelete:
			return 57426
		case NumpadBegin:
			return 57427
		}
	}
	return 0
}

// ctrlByte returns the control byte with ctrl held; (0,false) when none exists.
func ctrlByte(c rune) (byte, bool) {
	switch c {
	case ' ', '@':
		return 0x00, true
	case '[':
		return 0x1b, true
	case '\\':
		return 0x1c, true
	case ']':
		return 0x1d, true
	case '^':
		return 0x1e, true
	case '_':
		return 0x1f, true
	case '?':
		return 0x7f, true
	// ctrl+2 and ctrl+3..ctrl+8 alias the block above on most keyboards.
	case '2':
		return 0x00, true
	case '3':
		return 0x1b, true
	case '4':
		return 0x1c, true
	case '5':
		return 0x1d, true
	case '6':
		return 0x1e, true
	case '7', '/':
		return 0x1f, true
	case '8':
		return 0x7f, true
	}
	if (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z') {
		return byte(c) & 0x1f, true
	}
	return 0, false
}

// param is the 1-based xterm modifier parameter, remapped from [Modifiers] bit positions.
func (m Modifiers) param() uint8 {
	v := uint8(1)
	if m.Has(ModShift) {
		v += 1
	}
	if m.Has(ModAlt) {
		v += 2
	}
	if m.Has(ModCtrl) {
		v += 4
	}
	if m.Has(ModSuper) {
		v += 8
	}
	return v
}

// Difference returns the modifiers in m not in other (`m &^ other`).
func (m Modifiers) Difference(other Modifiers) Modifiers { return m &^ other }
