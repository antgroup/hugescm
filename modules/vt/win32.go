package vt

import (
	"strconv"
	"unicode/utf16"
	"unicode/utf8"
)

// win32.go: win32-input-mode key records, `CSI Vk ; Sc ; Uc ; Kd ; Cs ; Rc _`.

// Win32Key is a key's native Windows identity; a zero Vk means infer from Key.
type Win32Key struct {
	Vk     uint8
	Scan   uint16 // set-1 make code; 0xE0xx is an extended key
	Repeat uint8  // 0 means 1
}

// Win32ControlState is the record's Cs bitmask (wincon.h's dwControlKeyState).
type Win32ControlState uint16

// dwControlKeyState bits carried in a win32-input-mode record.
const (
	Win32RightAlt   Win32ControlState = 0x0001
	Win32LeftAlt    Win32ControlState = 0x0002
	Win32RightCtrl  Win32ControlState = 0x0004
	Win32LeftCtrl   Win32ControlState = 0x0008
	Win32Shift      Win32ControlState = 0x0010
	Win32NumLock    Win32ControlState = 0x0020
	Win32ScrollLock Win32ControlState = 0x0040
	Win32CapsLock   Win32ControlState = 0x0080
	Win32Enhanced   Win32ControlState = 0x0100
)

// Win32KeyFor builds the US-layout identity for a key; false when Windows has no code.
func Win32KeyFor(k Key, mods Modifiers) (Win32Key, bool) {
	if k.Kind == KeyNone {
		return Win32Key{}, false
	}
	if k.Kind == KeyPause && mods.Has(ModCtrl) {
		return Win32Key{Vk: 0x03, Scan: 0xE046}, true // Break
	}
	vk := win32VK(k)
	if vk == 0 {
		return Win32Key{}, false
	}
	return Win32Key{Vk: vk, Scan: win32Scan(k)}, true
}

// appendWin32 appends the record bytes and reports whether the event was handled.
func appendWin32(dst []byte, event *KeyEvent) ([]byte, bool) {
	// Composed text and multi-key text go through as plain text.
	if event.Win32.Vk == 0 && event.Action != KeyRelease && event.Text != "" && !isKeyText(event) {
		return append(dst, event.Text...), true
	}
	if event.Key.Kind == KeyNone && event.Win32.Vk == 0 {
		if event.Action != KeyRelease && event.Text != "" {
			return append(dst, event.Text...), true
		}
		return nil, true
	}
	ident := event.Win32
	if ident.Vk == 0 {
		var ok bool
		ident, ok = Win32KeyFor(event.Key, event.Mods)
		if !ok {
			if event.Action != KeyRelease && event.Text != "" {
				return append(dst, event.Text...), true
			}
			return nil, true
		}
	}
	if dst == nil {
		return win32Records(event, ident), true
	}
	return appendWin32Records(dst, event, ident), true
}

// win32Records renders one record per UTF-16 unit of the key's character.
func win32Records(event *KeyEvent, ident Win32Key) []byte {
	var buf [96]byte
	return appendWin32Records(buf[:0:cap(buf)], event, ident)
}

// appendWin32Records appends the records to dst.
func appendWin32Records(dst []byte, event *KeyEvent, ident Win32Key) []byte {
	down := event.Action != KeyRelease
	navVK, nav, numLock := win32Nav(event)
	vk := ident.Vk
	if nav {
		vk = navVK
	}
	ch := win32Char(event, vk, nav)
	state := win32State(event, ident.Scan, nav, numLock)
	repeat := ident.Repeat
	if repeat == 0 {
		repeat = 1
	}

	var units [2]uint16
	n := 1
	switch {
	case ch <= 0xFFFF:
		units[0] = uint16(ch)
	case down:
		hi, lo := utf16.EncodeRune(ch)
		units[0], units[1] = uint16(hi), uint16(lo)
		n = 2
	}

	out := dst
	for i := range n {
		out = append(out, 0x1b, '[')
		out = strconv.AppendUint(out, uint64(vk), 10)
		out = append(out, ';')
		out = strconv.AppendUint(out, uint64(ident.Scan&0xFF), 10)
		out = append(out, ';')
		out = strconv.AppendUint(out, uint64(units[i]), 10)
		out = append(out, ';')
		if down {
			out = append(out, '1')
		} else {
			out = append(out, '0')
		}
		out = append(out, ';')
		out = strconv.AppendUint(out, uint64(state), 10)
		out = append(out, ';')
		out = strconv.AppendUint(out, uint64(repeat), 10)
		out = append(out, '_')
	}
	return out
}

// win32Nav maps a keypad digit to its NumLock-off navigation key.
func win32Nav(event *KeyEvent) (vk uint8, nav, numLock bool) {
	numLock = event.Mods.Has(ModNumLock)
	k := event.Key
	if k.Kind != KeyNumpad {
		return 0, false, numLock
	}
	vk = numLockOffVK(k.Numpad)
	if vk == 0 {
		return 0, false, numLock
	}
	typed := typedNumLockChar(event, k.Numpad)
	numLock = numLock || typed
	nav = !typed && (!numLock || event.Mods.Has(ModShift))
	return vk, nav, numLock
}

// typedNumLockChar reports whether the key typed its NumLock-on character.
func typedNumLockChar(event *KeyEvent, n uint8) bool {
	want := numLockOnChar(n)
	if want == 0 {
		return false
	}
	for _, cp := range []rune{event.Key.Char, singleRuneOr0(event.Text)} {
		if cp == want || (want == '.' && cp == ',') {
			return true
		}
	}
	return false
}

// win32Char is the character the record carries, or 0 when the key has none.
func win32Char(event *KeyEvent, vk uint8, nav bool) rune {
	mods := event.Mods
	if event.Action == KeyRelease && mods.Has(ModAlt) {
		return 0
	}
	if nav {
		return 0
	}
	if !mods.Difference(event.ConsumedMods).Has(ModCtrl) && isKeyText(event) {
		if cp, ok := singleRune(event.Text); ok && cp >= 0x20 && cp != 0x7f {
			return cp
		}
	}
	if mods.Has(ModCtrl) && mods.Has(ModAlt) {
		return 0
	}
	if mods.Has(ModCtrl) {
		return ctrlChar(vk, mods.Has(ModShift))
	}
	switch event.Key.Kind {
	case KeyEnter:
		return '\r'
	case KeyNumpad:
		switch event.Key.Numpad {
		case NumpadEnter:
			return '\r'
		case NumpadMultiply:
			return '*'
		case NumpadAdd:
			return '+'
		case NumpadSubtract:
			return '-'
		case NumpadDivide:
			return '/'
		}
		if cp := numLockOnChar(event.Key.Numpad); cp != 0 {
			return cp
		}
	case KeyTab:
		return '\t'
	case KeyBackspace:
		return 0x08
	case KeyEscape:
		return 0x1B
	}
	return textKeyChar(event)
}

// textKeyChar is what a text key types without Ctrl, on a US layout.
func textKeyChar(event *KeyEvent) rune {
	k := event.Key
	pair, ok := usLayoutChars(k)
	if !ok {
		if cp, ok := singleRune(event.Text); ok && cp >= 0x20 && cp != 0x7f {
			return cp
		}
		return k.Char
	}
	letter := pair[0] >= 'a' && pair[0] <= 'z'
	shifted := event.Mods.Has(ModShift) != (event.Mods.Has(ModCapsLock) && letter)
	if unshifted := k.Char; unshifted != 0 && unshifted != rune(pair[0]) {
		if unshifted > 0xFFFF || unshifted < 0x20 {
			return 0
		}
		if unshifted < 0x80 {
			c := byte(unshifted)
			if c >= 'a' && c <= 'z' && event.Mods.Has(ModShift) != event.Mods.Has(ModCapsLock) {
				return rune(c - 'a' + 'A')
			}
		}
		return unshifted
	}
	if shifted {
		return rune(pair[1])
	}
	return rune(pair[0])
}

// win32State is the record's control-key state.
func win32State(event *KeyEvent, scan uint16, nav, numLock bool) Win32ControlState {
	mods := event.Mods
	var st Win32ControlState
	if mods.Has(ModShift) {
		st |= Win32Shift
	}
	if mods.Has(ModCtrl) {
		if event.RightCtrl {
			st |= Win32RightCtrl
		} else {
			st |= Win32LeftCtrl
		}
	}
	if mods.Has(ModAlt) {
		if event.RightAlt {
			st |= Win32RightAlt
		} else {
			st |= Win32LeftAlt
		}
	}
	if mods.Has(ModCapsLock) {
		st |= Win32CapsLock
	}
	if numLock || mods.Has(ModNumLock) {
		st |= Win32NumLock
	}
	if mods.Has(ModScrollLock) {
		st |= Win32ScrollLock
	}
	if scan>>8 == 0xE0 {
		st |= Win32Enhanced
	}
	if nav && numLock && mods.Has(ModShift) {
		st &^= Win32Shift
	}

	// A modifier key's own bit follows its down state and side.
	down := event.Action != KeyRelease
	switch event.Key.Kind {
	case KeyShiftLeft, KeyShiftRight:
		if down {
			st |= Win32Shift
		} else {
			st &^= Win32Shift
		}
	case KeyControlLeft:
		st &^= Win32LeftCtrl | Win32RightCtrl
		if down {
			st |= Win32LeftCtrl
		}
	case KeyControlRight:
		st &^= Win32LeftCtrl | Win32RightCtrl
		if down {
			st |= Win32RightCtrl
		}
	case KeyAltLeft:
		st &^= Win32LeftAlt | Win32RightAlt
		if down {
			st |= Win32LeftAlt
		}
	case KeyAltRight:
		st &^= Win32LeftAlt | Win32RightAlt
		if down {
			st |= Win32RightAlt
		}
	}
	return st
}

// isKeyText reports whether text came from this key rather than composition.
func isKeyText(event *KeyEvent) bool {
	cp, ok := singleRune(event.Text)
	if !ok {
		return false
	}
	if cp < 0x20 || cp == 0x7f {
		return true
	}
	return isTextKey(event.Key)
}

// isTextKey reports whether a key types text of its own.
func isTextKey(k Key) bool {
	if _, ok := usLayoutChars(k); ok {
		return true
	}
	return k.Kind == KeyNumpad
}

// singleRune parses text that is exactly one codepoint.
func singleRune(s string) (rune, bool) {
	if s == "" {
		return 0, false
	}
	r, n := utf8.DecodeRuneInString(s)
	if n != len(s) {
		return 0, false
	}
	return r, true
}

// singleRuneOr0 is singleRune with a zero fallback.
func singleRuneOr0(s string) rune {
	r, _ := singleRune(s)
	return r
}

// usLayoutChars returns a text key's unshifted and shifted characters.
func usLayoutChars(k Key) ([2]byte, bool) {
	if k.Kind != KeyChar {
		return [2]byte{}, false
	}
	c := k.Char
	switch {
	case c >= 'a' && c <= 'z':
		return [2]byte{byte(c), byte(c - 'a' + 'A')}, true
	case c >= 'A' && c <= 'Z':
		return [2]byte{byte(c - 'A' + 'a'), byte(c)}, true
	case c >= '0' && c <= '9':
		return digitChars[c-'0'], true
	}
	pair, ok := punctChars[c]
	return pair, ok
}

// digitChars is the US layout's unshifted/shifted digit pairs.
var digitChars = [10][2]byte{
	{'0', ')'}, {'1', '!'}, {'2', '@'}, {'3', '#'}, {'4', '$'},
	{'5', '%'}, {'6', '^'}, {'7', '&'}, {'8', '*'}, {'9', '('},
}

// punctChars is the US layout's unshifted/shifted punctuation pairs.
var punctChars = map[rune][2]byte{
	'`': {'`', '~'}, '-': {'-', '_'}, '=': {'=', '+'},
	'[': {'[', '{'}, ']': {']', '}'}, '\\': {'\\', '|'},
	';': {';', ':'}, '\'': {'\'', '"'}, ',': {',', '<'},
	'.': {'.', '>'}, '/': {'/', '?'}, ' ': {' ', ' '},
}

// win32VK returns the US-layout virtual key code, or 0.
func win32VK(k Key) uint8 {
	if _, ok := usLayoutChars(k); ok {
		c := k.Char
		switch {
		case c >= 'a' && c <= 'z':
			return uint8(c - 'a' + 'A')
		case c >= 'A' && c <= 'Z':
			return uint8(c)
		case c >= '0' && c <= '9':
			return uint8(c)
		}
		if vk, ok := punctVK[c]; ok {
			return vk
		}
	}
	switch k.Kind {
	case KeyEnter:
		return 0x0D
	case KeyTab:
		return 0x09
	case KeyBackspace:
		return 0x08
	case KeyEscape:
		return 0x1B
	case KeyUp:
		return 0x26
	case KeyDown:
		return 0x28
	case KeyLeft:
		return 0x25
	case KeyRight:
		return 0x27
	case KeyHome:
		return 0x24
	case KeyEnd:
		return 0x23
	case KeyPageUp:
		return 0x21
	case KeyPageDown:
		return 0x22
	case KeyInsert:
		return 0x2D
	case KeyDelete:
		return 0x2E
	case KeyF:
		if k.F >= 1 && k.F <= 24 {
			return 0x70 + k.F - 1
		}
	case KeyShiftLeft, KeyShiftRight:
		return 0x10
	case KeyControlLeft, KeyControlRight:
		return 0x11
	case KeyAltLeft, KeyAltRight:
		return 0x12
	case KeySuperLeft:
		return 0x5B
	case KeySuperRight:
		return 0x5C
	case KeyCapsLock:
		return 0x14
	case KeyNumLock:
		return 0x90
	case KeyScrollLock:
		return 0x91
	case KeyPrintScreen:
		return 0x2C
	case KeyPause:
		return 0x13
	case KeyCancel:
		return 0x03
	case KeyContextMenu:
		return 0x5D
	case KeyNumpad:
		return numpadVK(k.Numpad)
	}
	return 0
}

// punctVK is the US layout's virtual key code for punctuation.
var punctVK = map[rune]uint8{
	' ': 0x20, ';': 0xBA, '=': 0xBB, ',': 0xBC, '-': 0xBD,
	'.': 0xBE, '/': 0xBF, '`': 0xC0, '[': 0xDB, '\\': 0xDC,
	']': 0xDD, '\'': 0xDE,
}

// numpadVK is a keypad key's virtual key code.
func numpadVK(n uint8) uint8 {
	switch n {
	case Numpad0, Numpad1, Numpad2, Numpad3, Numpad4,
		Numpad5, Numpad6, Numpad7, Numpad8, Numpad9:
		return 0x60 + n
	case NumpadDecimal:
		return 0x6E
	case NumpadDivide:
		return 0x6F
	case NumpadMultiply:
		return 0x6A
	case NumpadSubtract:
		return 0x6D
	case NumpadAdd:
		return 0x6B
	case NumpadEnter:
		return 0x0D
	case NumpadEqual:
		return 0x0C
	case NumpadComma:
		return 0xC2
	case NumpadSeparator:
		return 0x6C
	}
	return 0
}

// win32Scan returns the US set-1 make code, with 0xE0 for extended keys.
func win32Scan(k Key) uint16 {
	if k.Kind == KeyChar {
		if pair, ok := usLayoutChars(k); ok {
			return uint16(scanChars[rune(pair[0])])
		}
	}
	switch k.Kind {
	case KeyEnter:
		return 0x1C
	case KeyTab:
		return 0x0F
	case KeyBackspace:
		return 0x0E
	case KeyEscape:
		return 0x01
	case KeyUp:
		return 0xE048
	case KeyDown:
		return 0xE050
	case KeyLeft:
		return 0xE04B
	case KeyRight:
		return 0xE04D
	case KeyHome:
		return 0xE047
	case KeyEnd:
		return 0xE04F
	case KeyPageUp:
		return 0xE049
	case KeyPageDown:
		return 0xE051
	case KeyInsert:
		return 0xE052
	case KeyDelete:
		return 0xE053
	case KeyF:
		switch {
		case k.F >= 1 && k.F <= 10:
			return 0x3B + uint16(k.F) - 1
		case k.F == 11:
			return 0x57
		case k.F == 12:
			return 0x58
		case k.F >= 13 && k.F <= 23:
			return 0x64 + uint16(k.F) - 13
		case k.F == 24:
			return 0x76
		}
	case KeyShiftLeft:
		return 0x2A
	case KeyShiftRight:
		return 0x36
	case KeyControlLeft:
		return 0x1D
	case KeyControlRight:
		return 0xE01D
	case KeyAltLeft:
		return 0x38
	case KeyAltRight:
		return 0xE038
	case KeySuperLeft:
		return 0xE05B
	case KeySuperRight:
		return 0xE05C
	case KeyCapsLock:
		return 0x3A
	case KeyNumLock:
		return 0xE045
	case KeyScrollLock:
		return 0x46
	case KeyPrintScreen:
		return 0xE037
	case KeyPause:
		return 0x45
	case KeyCancel:
		return 0xE046
	case KeyContextMenu:
		return 0xE05D
	case KeyNumpad:
		return numpadScan(k.Numpad)
	}
	return 0
}

// scanChars is the US set-1 make code by unshifted character.
var scanChars = map[rune]uint8{
	'`': 0x29, '1': 0x02, '2': 0x03, '3': 0x04, '4': 0x05,
	'5': 0x06, '6': 0x07, '7': 0x08, '8': 0x09, '9': 0x0A,
	'0': 0x0B, '-': 0x0C, '=': 0x0D, 'q': 0x10, 'w': 0x11,
	'e': 0x12, 'r': 0x13, 't': 0x14, 'y': 0x15, 'u': 0x16,
	'i': 0x17, 'o': 0x18, 'p': 0x19, '[': 0x1A, ']': 0x1B,
	'a': 0x1E, 's': 0x1F, 'd': 0x20, 'f': 0x21, 'g': 0x22,
	'h': 0x23, 'j': 0x24, 'k': 0x25, 'l': 0x26, ';': 0x27,
	'\'': 0x28, '\\': 0x2B, 'z': 0x2C, 'x': 0x2D, 'c': 0x2E,
	'v': 0x2F, 'b': 0x30, 'n': 0x31, 'm': 0x32, ',': 0x33,
	'.': 0x34, '/': 0x35, ' ': 0x39,
}

// numpadScan is a keypad key's set-1 make code.
func numpadScan(n uint8) uint16 {
	switch n {
	case Numpad0:
		return 0x52
	case Numpad1:
		return 0x4F
	case Numpad2:
		return 0x50
	case Numpad3:
		return 0x51
	case Numpad4:
		return 0x4B
	case Numpad5:
		return 0x4C
	case Numpad6:
		return 0x4D
	case Numpad7:
		return 0x47
	case Numpad8:
		return 0x48
	case Numpad9:
		return 0x49
	case NumpadDecimal:
		return 0x53
	case NumpadDivide:
		return 0xE035
	case NumpadMultiply:
		return 0x37
	case NumpadSubtract:
		return 0x4A
	case NumpadAdd:
		return 0x4E
	case NumpadEnter:
		return 0xE01C
	case NumpadEqual:
		return 0x59
	case NumpadComma:
		return 0x7E
	}
	return 0
}

// numLockOffVK is the navigation key a keypad digit becomes with NumLock off.
func numLockOffVK(n uint8) uint8 {
	switch n {
	case Numpad0:
		return 0x2D
	case Numpad1:
		return 0x23
	case Numpad2:
		return 0x28
	case Numpad3:
		return 0x22
	case Numpad4:
		return 0x25
	case Numpad5:
		return 0x0C
	case Numpad6:
		return 0x27
	case Numpad7:
		return 0x24
	case Numpad8:
		return 0x26
	case Numpad9:
		return 0x21
	case NumpadDecimal:
		return 0x2E
	}
	return 0
}

// numLockOnChar is the character a keypad digit types with NumLock on.
func numLockOnChar(n uint8) rune {
	switch n {
	case Numpad0, Numpad1, Numpad2, Numpad3, Numpad4,
		Numpad5, Numpad6, Numpad7, Numpad8, Numpad9:
		return rune('0' + n)
	case NumpadDecimal:
		return '.'
	}
	return 0
}

// ctrlChar is what Ctrl makes with a key, as Windows gives it on a US layout.
func ctrlChar(vk uint8, shift bool) rune {
	if vk >= 'A' && vk <= 'Z' {
		return rune(vk - 0x40)
	}
	if shift {
		switch vk {
		case '6':
			return 0x1E
		case 0xBD:
			return 0x1F
		}
		return 0
	}
	switch vk {
	case 0x03:
		return 0x03 // Break
	case 0xDB:
		return 0x1B // [
	case 0xDC, 0xE2:
		return 0x1C // \
	case 0xDD:
		return 0x1D // ]
	case 0x20:
		return 0x20 // Space
	case 0x0D:
		return 0x0A // Enter
	case 0x08:
		return 0x7F // Backspace
	case 0x1B:
		return 0x1B // Escape
	}
	return 0
}
