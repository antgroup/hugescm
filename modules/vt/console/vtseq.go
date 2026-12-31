// vtseq.go is the console-API→VT bridge: it turns Win32 console state mutations into the VT
// bytes a host terminal needs. It covers cursor position, attribute, visibility, screen-buffer
// switch, and scroll region. Pure data with no Windows ABI, table-testable on any host.

package console

import (
	"strconv"
	"unicode/utf8"
)

// SGR returns the VT sequence matching a Win32 cell attribute; facets matching defaultAttr emit 39/49/0, and cumulative rendition forces off-state asserts (22, 27).
func SGR(attr, defaultAttr Attr) []byte {
	return appendAttrSGR(nil, attr, defaultAttr)
}

// CUP returns the CSI placing the cursor at 0-based (col, row); VT CUP is 1-based "row;col".
func CUP(col, row int) []byte {
	return appendCUP(nil, col, row)
}

// CursorVisibility returns DECTCEM (CSI ?25 h/l) to show or hide the host cursor.
func CursorVisibility(visible bool) []byte {
	if visible {
		return []byte("\x1b[?25h")
	}
	return []byte("\x1b[?25l")
}

// AltBuffer returns DECSET 1049 h/l to enter or exit the alternate screen buffer.
func AltBuffer(alternate bool) []byte {
	if alternate {
		return []byte("\x1b[?1049h")
	}
	return []byte("\x1b[?1049l")
}

// ScrollRegion returns DECSTBM (CSI top+1 ; bottom+1 r) for the half-open 0-based [top, bottom); negative args reset to full screen.
func ScrollRegion(top, bottom int) []byte {
	if top < 0 || bottom < 0 {
		return []byte("\x1b[r")
	}
	b := make([]byte, 0, 12)
	b = append(b, "\x1b["...)
	b = strconv.AppendInt(b, int64(top+1), 10)
	b = append(b, ';')
	b = strconv.AppendInt(b, int64(bottom+1), 10)
	return append(b, 'r')
}

// Win32Input is the ?9001 request for the console's current input mode.
func Win32Input(on bool) []byte {
	if on {
		return []byte("\x1b[?9001h")
	}
	return []byte("\x1b[?9001l")
}

// FocusTracking is the ?1004 request that makes the host report focus in/out (CSI I/O).
func FocusTracking(on bool) []byte {
	if on {
		return []byte("\x1b[?1004h")
	}
	return []byte("\x1b[?1004l")
}

// MouseInputMode is the conhost API mouse-input switch: any-event tracking plus SGR encoding (?1003;1006 h/l).
func MouseInputMode(on bool) []byte {
	if on {
		return []byte("\x1b[?1003;1006h")
	}
	return []byte("\x1b[?1003;1006l")
}

// Title encodes a console title as OSC 0, dropping C0 controls that would break the BEL framing.
func Title(title string) []byte {
	out := make([]byte, 0, len(title)+5)
	out = append(out, 0x1b, ']', '0', ';')
	for _, r := range title {
		if r < 0x20 || r == 0x7f {
			continue
		}
		out = utf8.AppendRune(out, r)
	}
	return append(out, 0x07)
}

// Autowrap is DECAWM (?7h / ?7l).
func Autowrap(on bool) []byte {
	if on {
		return []byte("\x1b[?7h")
	}
	return []byte("\x1b[?7l")
}
