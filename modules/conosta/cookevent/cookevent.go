// Package cookevent adapts a vtinput.KeyEvent into the vtparse.Event stream the cooked line editor consumes.
// It bridges the input-record queue to vtedit: the queue stores KEY_EVENT records, the editor speaks VT events.
// Stateless and pure data; only the down half of a keypair is used, like conhost's cooked read.
package cookevent

import (
	"unicode/utf8"

	"github.com/antgroup/hugescm/modules/conosta/vtinput"
	"github.com/antgroup/hugescm/modules/vt/console/vtparse"
)

// Events maps one KeyEvent to vtparse events: key-up yields none, Ctrl+letter its control byte, nav keys CSI finals, printable text a KindText run.
func Events(key vtinput.KeyEvent) []vtparse.Event {
	// The up half of a down+up pair contributes nothing.
	if !key.Down {
		return nil
	}

	// Ctrl+letter (vkey 0x41..0x5A) becomes control byte 0x01..0x1A.
	if key.Mods&(vtinput.LeftCtrlPressed|vtinput.RightCtrlPressed) != 0 &&
		key.VKey >= 0x41 && key.VKey <= 0x5A {
		return []vtparse.Event{{Kind: vtparse.KindControl, Final: byte(key.VKey - 0x40)}}
	}

	// Nav keys map to the finals vtedit.csi switches on.
	switch key.VKey {
	case vtinput.VKReturn:
		return []vtparse.Event{{Kind: vtparse.KindControl, Final: '\r'}}
	case vtinput.VKBack:
		// vtinput sends ch=0x08 for BS; vtedit.control treats both 0x08 and 0x7f as backspace.
		return []vtparse.Event{{Kind: vtparse.KindControl, Final: 0x08}}
	case vtinput.VKTab:
		return []vtparse.Event{{Kind: vtparse.KindControl, Final: '\t'}}
	case vtinput.VKEscape:
		// Bare ESC: vtedit ignores KindESC; emitting 0x1b as text would corrupt the line.
		return nil
	case vtinput.VKLeft:
		return []vtparse.Event{{Kind: vtparse.KindCSI, Final: 'D', Params: []int{1}}}
	case vtinput.VKRight:
		return []vtparse.Event{{Kind: vtparse.KindCSI, Final: 'C', Params: []int{1}}}
	case vtinput.VKUp:
		return []vtparse.Event{{Kind: vtparse.KindCSI, Final: 'A', Params: []int{1}}}
	case vtinput.VKDown:
		return []vtparse.Event{{Kind: vtparse.KindCSI, Final: 'B', Params: []int{1}}}
	case vtinput.VKHome:
		return []vtparse.Event{{Kind: vtparse.KindCSI, Final: 'H'}}
	case vtinput.VKEnd:
		return []vtparse.Event{{Kind: vtparse.KindCSI, Final: 'F'}}
	case vtinput.VKDelete:
		return []vtparse.Event{{Kind: vtparse.KindCSI, Final: '~', Params: []int{3}}}
	case vtinput.VKInsert:
		return []vtparse.Event{{Kind: vtparse.KindCSI, Final: '~', Params: []int{2}}}
	}

	// A non-zero UnicodeChar wins; a lone surrogate encodes as CESU-8 best-effort (ReadConsoleInput sees the halves separately).
	if key.Char != 0 {
		return []vtparse.Event{{Kind: vtparse.KindText, Text: utf8.AppendRune(nil, rune(key.Char))}}
	}
	return nil
}
