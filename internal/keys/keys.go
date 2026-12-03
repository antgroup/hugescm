package keys

// keys.go maps mygo keys to VT keys.

import (
	"github.com/antgroup/hugescm/modules/vt"
	"github.com/egoist/mygo/ui"
)

// Mods maps mygo modifiers onto the VT's bits.
func Mods(m ui.Modifiers) vt.Modifiers {
	var out vt.Modifiers
	if m&ui.Shift != 0 {
		out |= vt.ModShift
	}
	if m&ui.Ctrl != 0 {
		out |= vt.ModCtrl
	}
	if m&ui.Alt != 0 {
		out |= vt.ModAlt
	}
	if m&ui.Super != 0 {
		out |= vt.ModSuper
	}
	return out
}

// SpecialKey maps keys a terminal sees as keys, not text.
func SpecialKey(k ui.Key) (vt.Key, bool) {
	switch k {
	case ui.KeyEnter:
		return vt.Enter, true
	case ui.KeyTab:
		return vt.Tab, true
	case ui.KeyBackspace:
		return vt.Backspace, true
	case ui.KeyEscape:
		return vt.Escape, true
	case ui.KeyUp:
		return vt.Up, true
	case ui.KeyDown:
		return vt.Down, true
	case ui.KeyLeft:
		return vt.Left, true
	case ui.KeyRight:
		return vt.Right, true
	case ui.KeyHome:
		return vt.Home, true
	case ui.KeyEnd:
		return vt.End, true
	case ui.KeyPageUp:
		return vt.PageUp, true
	case ui.KeyPageDown:
		return vt.PageDown, true
	case ui.KeyInsert:
		return vt.Insert, true
	case ui.KeyDelete:
		return vt.Delete, true
	}
	return vt.Key{}, false
}

// CharKey returns a text key's unshifted codepoint.
func CharKey(k ui.Key) (rune, bool) {
	switch {
	case k >= ui.KeyA && k <= ui.KeyZ:
		return 'a' + rune(k-ui.KeyA), true
	case k >= ui.Key0 && k <= ui.Key9:
		return '0' + rune(k-ui.Key0), true
	}
	switch k {
	case ui.KeyMinus:
		return '-', true
	case ui.KeyEqual:
		return '=', true
	case ui.KeyComma:
		return ',', true
	case ui.KeyPeriod:
		return '.', true
	case ui.KeySlash:
		return '/', true
	case ui.KeySemicolon:
		return ';', true
	case ui.KeyQuote:
		return '\'', true
	case ui.KeyBracketLeft:
		return '[', true
	case ui.KeyBracketRight:
		return ']', true
	case ui.KeyBackslash:
		return '\\', true
	case ui.KeyBackquote:
		return '`', true
	case ui.KeySpace:
		return ' ', true
	}
	return 0, false
}
