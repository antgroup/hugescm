package vt

import (
	"strconv"

	"github.com/antgroup/hugescm/modules/vt/crosswords"
)

// key.go: host→terminal key encoder; event in, PTY bytes out.

// KeyKind is the key's family; KeyNone = no key, only committed text.
type KeyKind uint8

const (
	// KeyNone: zero value, no keystroke, text only; not CharKey(0).
	KeyNone KeyKind = iota
	KeyChar         // payload: Char (the unshifted codepoint)
	KeyEnter
	KeyTab
	KeyBackspace
	KeyEscape
	KeyUp
	KeyDown
	KeyLeft
	KeyRight
	KeyHome
	KeyEnd
	KeyPageUp
	KeyPageDown
	KeyInsert
	KeyDelete
	KeyF // payload: F (function-key number, 1..12 for the legacy forms)
	KeyCapsLock
	KeyShiftLeft
	KeyShiftRight
	KeyControlLeft
	KeyControlRight
	KeyAltLeft
	KeyAltRight
	KeySuperLeft
	KeySuperRight
	KeyNumpad
	KeyNumLock
	KeyScrollLock
	KeyPrintScreen
	KeyPause
	KeyCancel
	KeyContextMenu
)

// Numpad key identities; a keypad key's NumLock state decides digit vs navigation.
const (
	Numpad0 uint8 = iota
	Numpad1
	Numpad2
	Numpad3
	Numpad4
	Numpad5
	Numpad6
	Numpad7
	Numpad8
	Numpad9
	NumpadDecimal
	NumpadDivide
	NumpadMultiply
	NumpadSubtract
	NumpadAdd
	NumpadEnter
	NumpadEqual
	NumpadComma
	NumpadSeparator
)

// Key is a platform-agnostic key identity; constructed via
// [CharKey] / [FuncKey] or the package values.
type Key struct {
	Kind   KeyKind
	Char   rune  // valid when Kind == KeyChar
	F      uint8 // valid when Kind == KeyF (1..24)
	Numpad uint8 // valid when Kind == KeyNumpad
}

// Predefined non-payload key values, modifiers-as-keys included.
var (
	Enter        = Key{Kind: KeyEnter}
	Tab          = Key{Kind: KeyTab}
	Backspace    = Key{Kind: KeyBackspace}
	Escape       = Key{Kind: KeyEscape}
	Up           = Key{Kind: KeyUp}
	Down         = Key{Kind: KeyDown}
	Left         = Key{Kind: KeyLeft}
	Right        = Key{Kind: KeyRight}
	Home         = Key{Kind: KeyHome}
	End          = Key{Kind: KeyEnd}
	PageUp       = Key{Kind: KeyPageUp}
	PageDown     = Key{Kind: KeyPageDown}
	Insert       = Key{Kind: KeyInsert}
	Delete       = Key{Kind: KeyDelete}
	CapsLock     = Key{Kind: KeyCapsLock}
	ShiftLeft    = Key{Kind: KeyShiftLeft}
	ShiftRight   = Key{Kind: KeyShiftRight}
	ControlLeft  = Key{Kind: KeyControlLeft}
	ControlRight = Key{Kind: KeyControlRight}
	AltLeft      = Key{Kind: KeyAltLeft}
	AltRight     = Key{Kind: KeyAltRight}
	SuperLeft    = Key{Kind: KeySuperLeft}
	SuperRight   = Key{Kind: KeySuperRight}
	NumLock      = Key{Kind: KeyNumLock}
	ScrollLock   = Key{Kind: KeyScrollLock}
	PrintScreen  = Key{Kind: KeyPrintScreen}
	Pause        = Key{Kind: KeyPause}
	Cancel       = Key{Kind: KeyCancel}
	ContextMenu  = Key{Kind: KeyContextMenu}
)

// CharKey builds a character key from the unshifted codepoint;
// the shifted text rides in Text.
func CharKey(c rune) Key { return Key{Kind: KeyChar, Char: c} }

// FuncKey builds a function key; the win32 encoder covers 1..24.
func FuncKey(n uint8) Key { return Key{Kind: KeyF, F: n} }

// NumpadKey builds a keypad key; n is one of the Numpad* identities.
func NumpadKey(n uint8) Key { return Key{Kind: KeyNumpad, Numpad: n} }

// IsModifier reports whether k is a modifier-as-key;
// only kitty report-all mode encodes one.
func (k Key) IsModifier() bool {
	switch k.Kind {
	case KeyCapsLock, KeyShiftLeft, KeyShiftRight, KeyControlLeft, KeyControlRight,
		KeyAltLeft, KeyAltRight, KeySuperLeft, KeySuperRight:
		return true
	}
	return false
}

// KeyAction is the press/repeat/release kind of a key event.
type KeyAction uint8

const (
	KeyPress KeyAction = iota
	KeyRepeat
	KeyRelease
)

// kittyEventParam: the event-type param — press 1, repeat 2, release 3.
func (a KeyAction) kittyEventParam() uint8 {
	switch a {
	case KeyPress:
		return 1
	case KeyRepeat:
		return 2
	case KeyRelease:
		return 3
	}
	return 1
}

// KittyFlags is the kitty flag subset, normalized to module bit order.
type KittyFlags uint8

const (
	KittyDisambiguate         KittyFlags = 1 << 0
	KittyReportEventTypes     KittyFlags = 1 << 1
	KittyReportAllAsEsc       KittyFlags = 1 << 2
	KittyReportAlternateKeys  KittyFlags = 1 << 3
	KittyReportAssociatedText KittyFlags = 1 << 4
)

// Has reports whether all the masked kitty flags are set.
func (k KittyFlags) Has(m KittyFlags) bool { return k&m == m }

// IsEmpty reports whether no kitty flags are set.
func (k KittyFlags) IsEmpty() bool { return k == 0 }

// kittyFlagsFromMode derives [KittyFlags] from [crosswords.Mode].
func kittyFlagsFromMode(m crosswords.Mode) KittyFlags {
	var k KittyFlags
	if m.Has(crosswords.ModeDisambiguateEscCodes) {
		k |= KittyDisambiguate
	}
	if m.Has(crosswords.ModeReportEventTypes) {
		k |= KittyReportEventTypes
	}
	if m.Has(crosswords.ModeReportAllKeysAsEsc) {
		k |= KittyReportAllAsEsc
	}
	if m.Has(crosswords.ModeReportAlternateKeys) {
		k |= KittyReportAlternateKeys
	}
	if m.Has(crosswords.ModeReportAssociatedText) {
		k |= KittyReportAssociatedText
	}
	return k
}

// KeyEvent is the platform key event as it arrived, plus its text.
type KeyEvent struct {
	Action KeyAction
	// Key is unshifted: `shift+a` is CharKey('a') and the "A" rides in Text.
	Key          Key
	Mods         Modifiers
	ConsumedMods Modifiers // modifiers the platform already spent producing Text
	// Text is what the platform produced for this key, post-composition;
	// empty when none.
	Text      string
	Composing bool // an input method owns the key; nothing encodes pre-commit
	// Win32 is the host-native Windows identity; a zero Vk infers it from Key.
	Win32 Win32Key
	// RightCtrl/RightAlt report the held side; false means the left side.
	RightCtrl, RightAlt bool
}

// EncodeContext is the terminal state the encoding depends on;
// [Surface] builds it from live modes.
type EncodeContext struct {
	AppCursor bool
	Kitty     KittyFlags
	// HasOtherKeys false: level never set; encoding path is skipped.
	ModifyOtherKeys uint8
	HasOtherKeys    bool
	AltIsMeta       bool
	// Win32Input encodes every key as a win32-input-mode record; the host sets it,
	// never derived from mode 9001 inside this package.
	Win32Input bool
}

// Encode returns the bytes to send to the PTY, or nil to send nothing.
func Encode(event *KeyEvent, ctx *EncodeContext) []byte {
	if event.Composing {
		return nil
	}

	// Kitty flags take precedence; win32 records are the console's dual.
	if ctx.Win32Input && ctx.Kitty.IsEmpty() {
		if out, ok := encodeWin32(event); ok {
			return out
		}
	}

	// No key: a text-only event; pressed text goes through as-is.
	if event.Key.Kind == KeyNone {
		if event.Action != KeyPress {
			return nil
		}
		if event.Text != "" {
			return []byte(event.Text)
		}
		return nil
	}

	// Releases exist only for programs that asked for event types.
	if event.Action == KeyRelease && !ctx.Kitty.Has(KittyReportEventTypes) {
		return nil
	}

	key := event.Key

	// Bare modifiers exist only in kitty's report-all mode;
	// every other encoding has nothing to send for one.
	if key.IsModifier() {
		if !ctx.Kitty.Has(KittyReportAllAsEsc) {
			return nil
		}
		mods := event.Mods.Difference(event.ConsumedMods)
		return encodeKitty(event, mods, ctx)
	}

	// A modifier spent producing the text must not double as meta
	// (AltGr printing [ must not send ESC).
	mods := event.Mods.Difference(event.ConsumedMods)
	text := event.Text

	if !ctx.Kitty.IsEmpty() {
		all := ctx.Kitty.Has(KittyReportAllAsEsc)
		eventTypes := ctx.Kitty.Has(KittyReportEventTypes) && event.Action != KeyPress
		disambiguate := ctx.Kitty.Has(KittyDisambiguate) && needsDisambiguation(key, mods)

		if all || eventTypes || disambiguate {
			return encodeKitty(event, mods, ctx)
		}
	}

	// Text keys with a modifier the legacy form mangles:
	// fires when the program asked the unambiguous form.
	if ctx.HasOtherKeys && ctx.ModifyOtherKeys >= 1 {
		if key.Kind == KeyChar && (mods.Has(ModCtrl) || mods.Has(ModAlt)) {
			return encodeModifyOtherKeys(uint32(key.Char), mods)
		}
	}

	// Super is the platform's own modifier; swallowing it keeps
	// cmd+c from reaching the shell as a bare c.
	if mods.Has(ModSuper) {
		return nil
	}

	return encodeLegacy(key, mods, text, ctx)
}

// needsDisambiguation reports whether the legacy form loses
// information the terminal asked to see.
func needsDisambiguation(key Key, mods Modifiers) bool {
	if mods.Has(ModCtrl) || mods.Has(ModAlt) {
		return true
	}
	return key.Kind == KeyEscape
}

// encodeKitty encodes in kitty's form, assembling into caller-frame
// scratch (the write lane copies). mods is what the mods param reports;
// the alternates/text gates read event.Mods as physically held.
func encodeKitty(event *KeyEvent, mods Modifiers, ctx *EncodeContext) []byte {
	var buf [64]byte
	out := buf[:0:cap(buf)]
	out = append(out, 0x1b, '[')

	if n, ok := tildeNumber(event.Key); ok {
		out = strconv.AppendUint(out, uint64(n), 10)
		out = pushModsAndEvent(out, mods, event.Action, ctx.Kitty)
		out = append(out, '~')
		return out
	}

	if final, _, ok := csiFinal(event.Key); ok {
		// A modifier or event type needs the leading 1 so the params line up:
		// `CSI 1 ; 5 A` rather than `CSI ; 5 A`.
		hasParams := !mods.IsEmpty() || (ctx.Kitty.Has(KittyReportEventTypes) && event.Action != KeyPress)
		if hasParams {
			out = append(out, '1')
		}
		out = pushModsAndEvent(out, mods, event.Action, ctx.Kitty)
		out = append(out, final)
		return out
	}

	out = strconv.AppendUint(out, uint64(kittyCodepoint(event.Key)), 10)
	if shifted, ok := alternateKey(event, ctx); ok {
		out = append(out, ':')
		out = strconv.AppendUint(out, uint64(shifted), 10)
	}
	// The text is the third parameter, so an unused modifier slot stays
	// empty, as kitty and ghostty write it: `CSI 97 ; ; 97 u`.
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

// alternateKey is the shifted-key codepoint for report-alternate-keys: the
// single character the platform produced when shift alone is what made it,
// and it differs from the key itself. Alt or ctrl also down means the text
// is not what shift makes. The base-layout key is not reported: the platform
// hands over the key it saw, not the US-layout key in its place.
func alternateKey(event *KeyEvent, ctx *EncodeContext) (uint32, bool) {
	if !ctx.Kitty.Has(KittyReportAlternateKeys) || event.Key.Kind != KeyChar {
		return 0, false
	}
	if !event.Mods.Has(ModShift) || event.Mods.Has(ModAlt) || event.Mods.Has(ModCtrl) {
		return 0, false
	}
	chars := []rune(event.Text)
	if len(chars) != 1 || chars[0] == event.Key.Char || isC0(chars[0]) {
		return 0, false
	}
	return uint32(chars[0]), true
}

// associatedText is what the key typed for report-associated-text, which
// only makes sense under report-all: never on release, never for a chord
// (ctrl or super, or alt when it acts as meta), only for keys that type.
// Control characters are skipped at write time.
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

// encodeModifyOtherKeys is `CSI 27 ; mods ; codepoint ~`,
// xterm's unambiguous form for a modified key.
func encodeModifyOtherKeys(codepoint uint32, mods Modifiers) []byte {
	var buf [32]byte
	out := buf[:0:cap(buf)]
	out = append(out, "\x1b[27;"...)
	out = strconv.AppendUint(out, uint64(mods.param()), 10)
	out = append(out, ';')
	out = strconv.AppendUint(out, uint64(codepoint), 10)
	return append(out, '~')
}

// ss3 marks when a key's unmodified form uses SS3 rather than CSI.
type ss3 uint8

const (
	// ss3WhenAppCursor: only in application cursor mode
	// (arrows and Home/End follow DECCKM).
	ss3WhenAppCursor ss3 = iota
	// ss3Always: F1..F4 are SS3 by convention, independent of DECCKM.
	ss3Always
)

// encodeLegacy returns nil when legacy cannot express the key;
// parametrized arms use caller scratch.
func encodeLegacy(key Key, mods Modifiers, text string, ctx *EncodeContext) []byte {
	// Any modifier takes the parameterised CSI form for keys that have one.
	if final, ss, ok := csiFinal(key); ok {
		if mods.IsEmpty() {
			if ss == ss3Always || ctx.AppCursor {
				return []byte{0x1b, 'O', final}
			}
			return []byte{0x1b, '[', final}
		}
		var buf [16]byte
		out := buf[:0:cap(buf)]
		out = append(out, "\x1b[1;"...)
		out = strconv.AppendUint(out, uint64(mods.param()), 10)
		return append(out, final)
	}

	if n, ok := tildeNumber(key); ok {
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

	alt := mods.Has(ModAlt)
	ctrl := mods.Has(ModCtrl)

	var base []byte
	switch key.Kind {
	case KeyEnter:
		base = []byte{'\r'}
	case KeyTab:
		if mods.Has(ModShift) {
			// Shift-Tab is back-tab, before any base is considered.
			return []byte{0x1b, '[', 'Z'}
		}
		base = []byte{'\t'}
	case KeyBackspace:
		base = []byte{0x7f}
	case KeyEscape:
		base = []byte{0x1b}
	case KeyNumpad:
		switch key.Numpad {
		case NumpadEnter:
			base = []byte{'\r'}
		case NumpadAdd:
			base = []byte("+")
		case NumpadSubtract:
			base = []byte("-")
		case NumpadMultiply:
			base = []byte("*")
		case NumpadDivide:
			base = []byte("/")
		default:
			if ctrl {
				return nil
			}
			if text != "" {
				base = []byte(text)
			} else if mods.Has(ModNumLock) && !mods.Has(ModShift) {
				if ch := numLockOnChar(key.Numpad); ch != 0 {
					base = []byte(string(ch))
				}
			}
			if base == nil {
				return nil
			}
		}
	case KeyChar:
		c := key.Char
		switch {
		case ctrl:
			// A ctrl+key with no control byte sends nothing legacy can express.
			b, ok := ctrlByte(c)
			if !ok {
				return nil
			}
			base = []byte{b}
		case text != "":
			// Prefer what the platform produced: it accounts for shift,
			// the layout, and any dead key.
			base = []byte(text)
		default:
			base = []byte(string(c))
		}
	default:
		// Modifier-as-keys and arrow/fn keys are csiFinal/tildeNumber's;
		// neither has a legacy base.
		return nil
	}

	if alt && ctx.AltIsMeta {
		out := make([]byte, 0, len(base)+1)
		out = append(out, 0x1b)
		out = append(out, base...)
		return out
	}
	return base
}

// csiFinal returns the final byte of a key's legacy CSI form,
// and whether that form uses SS3, if it has one.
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

// kittyCodepoint returns the codepoint kitty identifies a key by;
// others use the private range.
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
		return uint32(57363 + int(key.F) - 1)
	case KeyCapsLock:
		return 57358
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
		}
	}
	return 0
}

// ctrlByte returns the control byte with ctrl held;
// (0,false) when no conventional one exists.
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
	// ctrl+2 and ctrl+3..ctrl+8 alias the block above on most keyboards
	// (where those symbols sit unshifted).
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

// param is the 1-based xterm modifier parameter, a deliberate
// remap of [Modifiers] bit positions.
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
