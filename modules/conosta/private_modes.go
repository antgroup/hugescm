package conosta

import "bytes"

// privateModes is the application-visible DEC private-mode state needed by the ConPTY input bridge.
// The terminal transport keeps 1004/9001 enabled; this mirror tracks what the application requested.
type privateModes struct {
	ansi        bool // DECANM (mode 2), initial on
	autoRepeat  bool // DECARM (mode 8), initial on
	cursorKeys  bool // DECCKM (mode 1)
	backarrow   bool // DECBKM (mode 67)
	focusEvents bool // mode 1004
	win32Input  bool // mode 9001
}

func defaultPrivateModes() privateModes {
	return privateModes{ansi: true, autoRepeat: true}
}

func (m *privateModes) reset() { *m = defaultPrivateModes() }

func (m *privateModes) set(id int, on bool) {
	switch id {
	case 1:
		m.cursorKeys = on
	case 2:
		m.ansi = on
	case 8:
		m.autoRepeat = on
	case 67:
		m.backarrow = on
	case 1004:
		m.focusEvents = on
	case 9001:
		m.win32Input = on
	}
}

// outputModeScanner tracks application private modes while preserving exact output ordering:
// transport-mode reassertions are inserted immediately after a reset/RIS sequence.
type outputModeScanner struct {
	modes *privateModes

	state    uint8
	private  byte
	params   []int
	current  int
	sawDigit bool
}

const (
	modeGround uint8 = iota
	modeEsc
	modeEscInter
	modeCSI
	modeOSC
	modeOSCSt
	modeDCS
	modeDCSSt
)

const (
	reassertFocus = "\x1b[?1004h"
	reassertWin32 = "\x1b[?9001h"
)

func newOutputModeScanner(modes *privateModes) *outputModeScanner {
	return &outputModeScanner{modes: modes}
}

// transform returns the app bytes with reassertions inserted at the exact reset boundaries.
func (s *outputModeScanner) transform(b []byte) []byte {
	if s == nil || s.modes == nil || len(b) == 0 {
		return b
	}
	if s.state == modeGround && bytes.IndexByte(b, 0x1b) < 0 {
		return b
	}
	out := make([]byte, 0, len(b)+2*len(reassertFocus))
	for _, c := range b {
		out = append(out, c)
		out = s.step(c, out)
	}
	return out
}

func (s *outputModeScanner) step(c byte, out []byte) []byte {
	switch s.state {
	case modeGround:
		if c == 0x1b {
			s.state = modeEsc
		}
	case modeEsc:
		switch {
		case c == '[':
			s.state = modeCSI
			s.private = 0
			s.params = s.params[:0]
			s.current = 0
			s.sawDigit = false
		case c == ']':
			s.state = modeOSC
		case c == 'P' || c == 'X' || c == '^' || c == '_':
			s.state = modeDCS
		case c == 'c':
			s.modes.reset()
			out = append(out, reassertFocus...)
			out = append(out, reassertWin32...)
			s.state = modeGround
		case c == 0x1b:
			// ESC restarts.
		case c >= 0x20 && c <= 0x2f:
			s.state = modeEscInter
		default:
			s.state = modeGround
		}
	case modeEscInter:
		if c == 0x1b {
			s.state = modeEsc
		} else if c < 0x20 || c > 0x2f {
			s.state = modeGround
		}
	case modeCSI:
		switch {
		case c >= '0' && c <= '9':
			s.current = s.current*10 + int(c-'0')
			s.sawDigit = true
		case c == ';':
			s.params = append(s.params, s.current)
			s.current = 0
			s.sawDigit = false
		case c == '?':
			if s.private == 0 && !s.sawDigit && len(s.params) == 0 {
				s.private = '?'
			}
		case c >= 0x20 && c <= 0x2f:
			// Intermediate bytes are not mode commands.
		case c >= 0x40 && c <= 0x7e:
			if s.sawDigit || len(s.params) > 0 {
				s.params = append(s.params, s.current)
			}
			out = s.applyCSI(c, out)
			s.state = modeGround
		case c == 0x1b:
			s.state = modeEsc
		case c == 0x18 || c == 0x1a:
			s.state = modeGround
		}
	case modeOSC:
		switch c {
		case 0x07:
			s.state = modeGround
		case 0x1b:
			s.state = modeOSCSt
		case 0x18, 0x1a:
			s.state = modeGround
		}
	case modeOSCSt:
		switch c {
		case '\\':
			s.state = modeGround
		case 0x1b:
			// keep waiting for ST backslash
		default:
			s.state = modeOSC
		}
	case modeDCS:
		switch c {
		case 0x1b:
			s.state = modeDCSSt
		case 0x18, 0x1a:
			s.state = modeGround
		}
	case modeDCSSt:
		if c == '\\' {
			s.state = modeGround
		} else if c != 0x1b {
			s.state = modeDCS
		}
	}
	return out
}

func (s *outputModeScanner) applyCSI(final byte, out []byte) []byte {
	if s.private != '?' || (final != 'h' && final != 'l') {
		return out
	}
	on := final == 'h'
	reassertF, reassertW := false, false
	for _, raw := range s.params {
		if raw <= 0 {
			continue
		}
		s.modes.set(raw, on)
		if !on && raw == 1004 {
			reassertF = true
		}
		if !on && raw == 9001 {
			reassertW = true
		}
	}
	if reassertF {
		out = append(out, reassertFocus...)
	}
	if reassertW {
		out = append(out, reassertWin32...)
	}
	return out
}
