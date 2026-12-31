package vt

import (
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
	NumpadLeft
	NumpadRight
	NumpadUp
	NumpadDown
	NumpadPageUp
	NumpadPageDown
	NumpadHome
	NumpadEnd
	NumpadInsert
	NumpadDelete
	NumpadBegin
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
	// ShiftedKey is the key at the same position with shift held; 0 = unknown.
	ShiftedKey rune
	// BaseLayoutKey is the key at the same physical position on a US layout; 0 = unknown.
	BaseLayoutKey rune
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
	return AppendEncode(nil, event, ctx)
}

// AppendEncode appends the key encoding to dst (whose contents stay transient); nil means send nothing.
func AppendEncode(dst []byte, event *KeyEvent, ctx *EncodeContext) []byte {
	if event.Composing {
		return nil
	}

	// Kitty flags take precedence; win32 records are the console's dual.
	if ctx.Win32Input && ctx.Kitty.IsEmpty() {
		if out, ok := appendWin32(dst, event); ok {
			return out
		}
	}

	// No key: a text-only event; pressed text goes through as-is.
	if event.Key.Kind == KeyNone {
		if event.Action != KeyPress {
			return nil
		}
		if event.Text != "" {
			return append(dst, event.Text...)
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
		return encodeKitty(dst, event, mods, ctx)
	}

	// A modifier spent producing the text must not double as meta
	// (AltGr printing [ must not send ESC).
	mods := event.Mods.Difference(event.ConsumedMods)
	text := event.Text

	if !ctx.Kitty.IsEmpty() {
		all := ctx.Kitty.Has(KittyReportAllAsEsc)
		eventTypes := ctx.Kitty.Has(KittyReportEventTypes) && event.Action != KeyPress
		disambiguate := ctx.Kitty.Has(KittyDisambiguate) && needsDisambiguation(key, mods)

		if all || eventTypes || disambiguate || (ctx.Kitty.Has(KittyDisambiguate) && key.Kind == KeyNumpad && text == "") {
			return encodeKitty(dst, event, mods, ctx)
		}
	}

	// Text keys with a modifier the legacy form mangles:
	// fires when the program asked the unambiguous form.
	if ctx.HasOtherKeys && ctx.ModifyOtherKeys >= 1 {
		if key.Kind == KeyChar && (mods.Has(ModCtrl) || mods.Has(ModAlt)) {
			return encodeModifyOtherKeys(dst, uint32(key.Char), mods)
		}
	}

	// Super is the platform's own modifier; swallowing it keeps
	// cmd+c from reaching the shell as a bare c.
	if mods.Has(ModSuper) {
		return nil
	}

	if out, ok := baseLayoutLegacy(dst, event, mods, *ctx); ok {
		return out
	}
	return encodeLegacy(dst, key, mods, text, ctx)
}
