package conosta

import "github.com/antgroup/hugescm/modules/conosta/vtinput"

// Local keyboard codec for ConPTY VT input re-encoding, ported from corehost key_input.hpp (non-kitty subset).

const (
	vkClear uint16 = 0x0c
	vkSpace uint16 = 0x20
	vkLF    uint16 = 0x0a
	vkF13   uint16 = 0x7c
	vkF14   uint16 = 0x7d
	vkF15   uint16 = 0x7e
	vkF16   uint16 = 0x7f
	vkF17   uint16 = 0x80
	vkF18   uint16 = 0x81
	vkF19   uint16 = 0x82
	vkF20   uint16 = 0x83
)

func keyShift(mods uint32) bool { return mods&vtinput.ShiftPressed != 0 }
func keyAlt(mods uint32) bool   { return mods&(vtinput.LeftAltPressed|vtinput.RightAltPressed) != 0 }
func keyControl(mods uint32) bool {
	return mods&(vtinput.LeftCtrlPressed|vtinput.RightCtrlPressed) != 0
}

func keyIsModifier(vk uint16) bool {
	return (vk >= 0x10 && vk <= 0x12) || (vk >= 0xa0 && vk <= 0xa5)
}

func controlCharacter(ch uint16) uint16 {
	if ch >= '@' && ch <= '~' {
		return ch & 0x1f
	}
	if ch == ' ' {
		return 0
	}
	if ch == '/' {
		return 0x1f
	}
	if ch == '?' {
		return 0x7f
	}
	if ch >= '2' && ch <= '8' {
		numeric := [...]uint16{0, 27, 28, 29, 30, 31, 127}
		return numeric[int(ch-'2')]
	}
	return ch
}

func appendUint32(out []uint16, v uint32) []uint16 {
	if v >= 10 {
		out = appendUint32(out, v/10)
	}
	return append(out, uint16('0'+v%10))
}

func appendASCIIUnits(out []uint16, s string) []uint16 {
	for i := 0; i < len(s); i++ {
		out = append(out, uint16(s[i]))
	}
	return out
}

func appendCSIKey(out []uint16, code int, final uint16, modifiers int) []uint16 {
	out = appendASCIIUnits(out, "\x1b[")
	out = appendUint32(out, uint32(code))
	if modifiers != 1 {
		out = append(out, ';')
		out = appendUint32(out, uint32(modifiers))
	}
	return append(out, final)
}

func appendLegacyCursorKey(out []uint16, final uint16, ansi, cursorKeys bool, modifiers int) []uint16 {
	if !ansi {
		return append(out, 0x1b, final)
	}
	if modifiers == 1 {
		if cursorKeys {
			return append(out, 0x1b, 'O', final)
		}
		return append(out, 0x1b, '[', final)
	}
	return appendCSIKey(out, 1, final, modifiers)
}

func appendWin32KeySequence(out []uint16, key vtinput.KeyEvent) []uint16 {
	repeat := key.Repeat
	if repeat == 0 {
		repeat = 1
	}
	down := uint16(0)
	if key.Down {
		down = 1
	}
	out = appendASCIIUnits(out, "\x1b[")
	out = appendUint32(out, uint32(key.VKey))
	out = append(out, ';')
	out = appendUint32(out, uint32(key.Scan))
	out = append(out, ';')
	out = appendUint32(out, uint32(key.Char))
	out = append(out, ';')
	out = appendUint32(out, uint32(down))
	out = append(out, ';')
	out = appendUint32(out, key.Mods)
	out = append(out, ';')
	out = appendUint32(out, uint32(repeat))
	return append(out, '_')
}

func tryEncodeFunctionalKey(m privateModes, key vtinput.KeyEvent, modifiers int) ([]uint16, bool) {
	vk := key.VKey
	if vk >= vtinput.VKF1 && vk <= vtinput.VKF4 {
		final := 'P' + (vk - vtinput.VKF1)
		if !m.ansi || modifiers == 1 {
			out := []uint16{0x1b}
			if m.ansi {
				out = append(out, 'O')
			}
			return append(out, final), true
		}
		return appendCSIKey(nil, 1, final, modifiers), true
	}
	switch vk {
	case vtinput.VKUp:
		return appendLegacyCursorKey(nil, 'A', m.ansi, m.cursorKeys, modifiers), true
	case vtinput.VKDown:
		return appendLegacyCursorKey(nil, 'B', m.ansi, m.cursorKeys, modifiers), true
	case vtinput.VKRight:
		return appendLegacyCursorKey(nil, 'C', m.ansi, m.cursorKeys, modifiers), true
	case vtinput.VKLeft:
		return appendLegacyCursorKey(nil, 'D', m.ansi, m.cursorKeys, modifiers), true
	case vtinput.VKHome:
		return appendLegacyCursorKey(nil, 'H', m.ansi, m.cursorKeys, modifiers), true
	case vtinput.VKEnd:
		return appendLegacyCursorKey(nil, 'F', m.ansi, m.cursorKeys, modifiers), true
	case vkClear:
		return appendLegacyCursorKey(nil, 'E', m.ansi, m.cursorKeys, modifiers), true
	case vtinput.VKInsert, vtinput.VKDelete, vtinput.VKPrior, vtinput.VKNext:
		if !m.ansi {
			return nil, true
		}
		code := 0
		switch vk {
		case vtinput.VKInsert:
			code = 2
		case vtinput.VKDelete:
			code = 3
		case vtinput.VKPrior:
			code = 5
		case vtinput.VKNext:
			code = 6
		}
		return appendCSIKey(nil, code, '~', modifiers), true
	}
	if vk >= vtinput.VKF5 && vk <= vkF20 {
		if !m.ansi {
			switch vk {
			case vtinput.VKF11:
				return []uint16{0x1b}, true
			case vtinput.VKF12:
				return []uint16{0x08}, true
			case vkF13:
				return []uint16{0x0a}, true
			}
			return nil, true
		}
		codes := [...]int{15, 17, 18, 19, 20, 21, 23, 24, 25, 26, 28, 29, 31, 32, 33, 34}
		return appendCSIKey(nil, codes[int(vk-vtinput.VKF5)], '~', modifiers), true
	}
	return nil, false
}

// encodeHostKey maps one Win32 key record to application input text under the local private modes.
func encodeHostKey(m privateModes, key vtinput.KeyEvent, keyRepeat bool) []uint16 {
	if m.win32Input {
		return appendWin32KeySequence(nil, key)
	}
	out := encodeHostKeyOnce(m, key, keyRepeat)
	if len(out) == 0 {
		return nil
	}
	repeat := max(int(key.Repeat), 1)
	if repeat == 1 {
		return out
	}
	repeated := make([]uint16, 0, len(out)*repeat)
	for range repeat {
		repeated = append(repeated, out...)
	}
	return repeated
}

func encodeHostKeyOnce(m privateModes, key vtinput.KeyEvent, keyRepeat bool) []uint16 {
	if !key.Down {
		return nil
	}
	if keyIsModifier(key.VKey) {
		return nil
	}
	if keyRepeat && !m.autoRepeat {
		return nil
	}
	shift := keyShift(key.Mods)
	alt := keyAlt(key.Mods)
	control := keyControl(key.Mods)
	modifiers := 1
	if shift {
		modifiers += 1
	}
	if alt {
		modifiers += 2
	}
	if control {
		modifiers += 4
	}
	if out, ok := tryEncodeFunctionalKey(m, key, modifiers); ok {
		return out
	}
	vk := key.VKey
	if vk == vtinput.VKBack || (vk == 0 && (key.Char == '\b' || key.Char == 0x7f)) {
		ch := uint16(0x7f)
		if control != m.backarrow {
			ch = 0x08
		}
		var out []uint16
		if alt && m.ansi {
			out = append(out, 0x1b)
		}
		return append(out, ch)
	}
	if vk == vtinput.VKTab || (vk == 0 && key.Char == '\t') {
		var out []uint16
		if alt && m.ansi {
			out = append(out, 0x1b)
		}
		if shift {
			out = append(out, 0x1b, '[', 'Z')
		} else {
			out = append(out, '\t')
		}
		return out
	}
	if vk == vtinput.VKEscape || (vk == 0 && key.Char == 0x1b) {
		return []uint16{0x1b}
	}
	if vk == vtinput.VKReturn {
		var out []uint16
		if alt && m.ansi {
			out = append(out, 0x1b)
		}
		ch := uint16('\r')
		if control {
			ch = '\n'
		}
		return append(out, ch)
	}
	var out []uint16
	if key.Char != 0 {
		ch := key.Char
		if control {
			ch = controlCharacter(ch)
		}
		if alt && m.ansi {
			out = append(out, 0x1b)
		}
		return append(out, ch)
	}
	if alt && !control && vk >= 'A' && vk <= 'Z' {
		if m.ansi {
			out = append(out, 0x1b)
		}
		ch := vk - 'A' + 'a'
		if shift {
			ch = vk
		}
		return append(out, ch)
	}
	if control && !alt && vk >= 'A' && vk <= 'Z' {
		return append(out, controlCharacter(vk))
	}
	return out
}
