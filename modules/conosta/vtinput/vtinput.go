// Package vtinput turns terminal keystroke bytes into Win32 KEY_EVENT_RECORDs for the console input queue.
// It streams a self-contained parser (SS3 included) that is build-agnostic and table-testable on any host.
// OSC/DCS replies are buffered verbatim for a raw-read shell instead of being reified as keystrokes.
package vtinput

import "unicode/utf8"

// Win32 virtual-key codes (winuser.h) a VT keystroke can name; OEM_* keys are out of the input set.
const (
	VKBack    = 0x08
	VKTab     = 0x09
	VKReturn  = 0x0D
	VKShift   = 0x10
	VKControl = 0x11
	VKMenu    = 0x12
	VKEscape  = 0x1B

	VKPrior  = 0x21
	VKNext   = 0x22
	VKEnd    = 0x23
	VKHome   = 0x24
	VKLeft   = 0x25
	VKUp     = 0x26
	VKRight  = 0x27
	VKDown   = 0x28
	VKInsert = 0x2D
	VKDelete = 0x2E

	VKF1  = 0x70
	VKF2  = 0x71
	VKF3  = 0x72
	VKF4  = 0x73
	VKF5  = 0x74
	VKF6  = 0x75
	VKF7  = 0x76
	VKF8  = 0x77
	VKF9  = 0x78
	VKF10 = 0x79
	VKF11 = 0x7A
	VKF12 = 0x7B
)

// Win32 dwControlKeyState bits (wincon.h).
const (
	RightAltPressed  = 0x0001
	LeftAltPressed   = 0x0002
	RightCtrlPressed = 0x0004
	LeftCtrlPressed  = 0x0008
	ShiftPressed     = 0x0010
	EnhancedKey      = 0x0100
)

// KeyEvent is the down/up half of a keypress; InputRecord renders it to the Win64 wire type.
type KeyEvent struct {
	Down   bool   // bKeyDown
	VKey   uint16 // wVirtualKeyCode
	Scan   uint16 // wVirtualScanCode, 0 when unknown
	Char   uint16 // uChar.UnicodeChar
	Mods   uint32 // dwControlKeyState
	Repeat uint16 // wRepeatCount, always >= 1
}

// InputRecord renders the 20-byte Win64 INPUT_RECORD: KEY_EVENT, bKeyDown, repeat/vkey/scan/char, key state; little-endian.
func (k KeyEvent) InputRecord() [20]byte {
	var b [20]byte
	b[0] = 0x01 // EventType = KEY_EVENT
	// b[2],b[3] padding = 0
	put32(b[4:], boolU32(k.Down))
	rep := k.Repeat // wRepeatCount is always >= 1
	if rep == 0 {
		rep = 1
	}
	put16(b[8:], rep)
	put16(b[10:], k.VKey)
	put16(b[12:], k.Scan)
	put16(b[14:], k.Char)
	put32(b[16:], k.Mods)
	return b
}

// EventKind discriminates the queue entry types a console input buffer holds.
type EventKind uint8

// Event kinds discriminate key, focus, and mouse records.
const (
	EventKey EventKind = iota // KeyEvent
	EventFocus
	EventMouse
)

// MouseEvent is a Win32 MOUSE_EVENT_RECORD payload: cell position, button bits, modifier bits, and event flags.
type MouseEvent struct {
	X, Y    int16
	Buttons uint32
	Mods    uint32
	Flags   uint32
	Raw     string // original SGR report bytes, forwarded as text when the app owns the alt screen
}

// Event is one console input queue entry; Kind selects the populated payload.
type Event struct {
	Kind EventKind
	KeyEvent
	Win32 bool       // EventKey came from a Win32 input-mode record
	Focus bool       // EventFocus: bSetFocus
	Mouse MouseEvent // EventMouse
}

// InputRecord renders the event to its 20-byte Win64 INPUT_RECORD.
func (e Event) InputRecord() [20]byte {
	switch e.Kind {
	case EventFocus:
		return FocusRecord(e.Focus)
	case EventMouse:
		return MouseRecord(e.Mouse)
	default:
		return e.KeyEvent.InputRecord()
	}
}

// FocusEventType is the INPUT_RECORD type for a focus event (0x0010).
const FocusEventType = 0x0010

// MouseEventType is the INPUT_RECORD type for a mouse event (0x0002).
const MouseEventType = 0x0002

// FocusRecord renders FOCUS_EVENT: type at 0, BOOL bSetFocus at 4, rest zero.
func FocusRecord(focused bool) [20]byte {
	var b [20]byte
	b[0] = 0x10
	put32(b[4:], boolU32(focused))
	return b
}

// MouseRecord renders MOUSE_EVENT: type at 0, COORD at 4, button/modifier state, event flags.
func MouseRecord(m MouseEvent) [20]byte {
	var b [20]byte
	b[0] = 0x02
	put16(b[4:], uint16(m.X))
	put16(b[6:], uint16(m.Y))
	put32(b[8:], m.Buttons)
	put32(b[12:], m.Mods)
	put32(b[16:], m.Flags)
	return b
}

// Mouse event flags (wincon.h).
const (
	MouseMoved     uint32 = 0x0001
	DoubleClick    uint32 = 0x0002
	MouseWheeled   uint32 = 0x0004
	MouseHWheeled  uint32 = 0x0008
	MouseButton1   uint32 = 0x0001 // FROM_LEFT_1ST_BUTTON_PRESSED
	MouseButton2   uint32 = 0x0004 // FROM_LEFT_2ND_BUTTON_PRESSED
	MouseButton3   uint32 = 0x0002 // RIGHTMOST_BUTTON_PRESSED
	MouseWheelStep int32  = 120
)

// EventType is the INPUT_RECORD type for a key event.
const EventType = 0x0001

// WindowBufferSizeEventType is the INPUT_RECORD type for a window-buffer-size event (0x0004).
const WindowBufferSizeEventType = 0x0004

// WindowBufferSizeRecord renders a size change as a 20-byte INPUT_RECORD: type at 0, COORD dwSize at 4, rest zero.
func WindowBufferSizeRecord(x, y int16) [20]byte {
	var b [20]byte
	b[0] = 0x04
	// b[1] EventType high byte, b[2],b[3] padding = 0
	put16(b[4:], uint16(x))
	put16(b[6:], uint16(y))
	return b
}

// ParseRecord decodes a 20-byte INPUT_RECORD into a KeyEvent; only KEY_EVENT records round-trip (ok=false otherwise).
func ParseRecord(rec [20]byte) (key KeyEvent, ok bool) {
	if get16(rec[0:]) != EventType {
		return KeyEvent{}, false
	}
	k := KeyEvent{
		Down: get32(rec[4:]) != 0,
		VKey: get16(rec[10:]),
		Scan: get16(rec[12:]),
		Char: get16(rec[14:]),
		Mods: get32(rec[16:]),
	}
	if k.Repeat = get16(rec[8:]); k.Repeat == 0 {
		k.Repeat = 1
	}
	return k, true
}

// keypress is a down+up emission for one logical key.
type keypress struct {
	vkey uint16
	scan uint16
	ch   uint16
	mods uint32
}

// vtScan is the IBM PC/AT set-1 scan code for a vkey (MapVirtualKeyW VK_TO_VSC); letters/digits/symbols use 0.
var vtScan = map[uint16]uint16{
	VKBack: 0x0E, VKTab: 0x0F, VKReturn: 0x1C, VKEscape: 0x01,
	VKShift: 0x2A, VKControl: 0x1D, VKMenu: 0x38,
	VKPrior: 0x49, VKNext: 0x51, VKEnd: 0x4F, VKHome: 0x47,
	VKLeft: 0x4B, VKUp: 0x48, VKRight: 0x4D, VKDown: 0x50,
	VKInsert: 0x52, VKDelete: 0x53,
	VKF1: 0x3B, VKF2: 0x3C, VKF3: 0x3D, VKF4: 0x3E, VKF5: 0x3F, VKF6: 0x40,
	VKF7: 0x41, VKF8: 0x42, VKF9: 0x43, VKF10: 0x44, VKF11: 0x57, VKF12: 0x58,
}

// scanFor returns the scan code for vkey, 0 when unknown.
func scanFor(vkey uint16) uint16 { return vtScan[vkey] }

// csiFinal maps a CSI final (arrows, Home/End, F1-F4) to a vkey.
var csiFinal = map[byte]uint16{
	'A': VKUp, 'B': VKDown, 'C': VKRight, 'D': VKLeft,
	'H': VKHome, 'F': VKEnd,
	'P': VKF1, 'Q': VKF2, 'R': VKF3, 'S': VKF4,
}

// ss3Final maps an SS3 (ESC O) final to a vkey: arrows, Home/End, F1-F4.
var ss3Final = map[byte]uint16{
	'A': VKUp, 'B': VKDown, 'C': VKRight, 'D': VKLeft,
	'H': VKHome, 'F': VKEnd,
	'P': VKF1, 'Q': VKF2, 'R': VKF3, 'S': VKF4,
}

// genericFinal maps the CSI ~ first param to a vkey (OpenConsole GenericKeyIdentifiers).
var genericFinal = map[int]uint16{
	1: VKHome, 2: VKInsert, 3: VKDelete, 4: VKEnd, 5: VKPrior, 6: VKNext,
	15: VKF5, 17: VKF6, 18: VKF7, 19: VKF8, 20: VKF9, 21: VKF10,
	23: VKF11, 24: VKF12,
}

// decodeMods turns an xterm modifier param (1 + shift + 2*alt + 4*ctrl) into Win32 dwControlKeyState.
func decodeMods(param int) uint32 {
	v := param - 1
	var m uint32
	if v&1 != 0 {
		m |= ShiftPressed
	}
	if v&2 != 0 {
		m |= LeftAltPressed
	}
	if v&4 != 0 {
		m |= LeftCtrlPressed
	}
	return m
}

// Parser is the streaming input state machine; partial sequences persist across Feed calls.
type Parser struct {
	state state

	currentParam int   // current CSI param
	sawDigit     bool  // a digit seen for the current param
	params       []int // collected params

	utfBuf []byte // GROUND UTF-8 run

	keyOut []KeyEvent // key-only output of the current Feed (legacy Feed)
	events []Event    // full typed output of the current Feed (keys, text runs, focus, mouse)

	seq      []byte // in-flight CSI/SS3 bytes, introducer included
	sgrMouse bool   // current CSI opened with '<' (SGR mouse report)
	buttons  uint32 // mouse button state carried across SGR reports
	vtInput  bool   // app enabled ENABLE_VIRTUAL_TERMINAL_INPUT: ESC+char is raw text, not Alt+key

	osc      []byte // in-flight OSC/DCS bytes, introducer included
	rawReady []byte // OSC/DCS sequences completed this Feed, verbatim
}

type state uint8

const (
	sGround state = iota
	sESC
	sCSI
	sSS3   // ESC O
	sOSC   // ESC ] until BEL or ST
	sOSCSt // inside OSC, saw ESC, expect '\'
	sDCS   // ESC P until ST
	sDCSSt // inside DCS, saw ESC, expect '\'
)

// New returns a ready Parser.
func New() *Parser { return &Parser{state: sGround} }

// SetVTInput mirrors ENABLE_VIRTUAL_TERMINAL_INPUT: ESC+key and ordinary VT key sequences pass through as raw text.
func (p *Parser) SetVTInput(on bool) { p.vtInput = on }

// RawOSC returns and clears the OSC/DCS bytes completed during the last Feed; the slice aliases the parser buffer.
func (p *Parser) RawOSC() []byte {
	out := p.rawReady
	p.rawReady = nil
	return out
}

// Feed consumes b and returns only the key events completed during this call (legacy helper; OSC/DCS stay in RawOSC).
func (p *Parser) Feed(b []byte) []KeyEvent {
	p.feed(b)
	return p.keyOut
}

// FeedEvents consumes b and returns every typed event completed during this call, including raw text runs and focus/mouse.
func (p *Parser) FeedEvents(b []byte) []Event {
	p.feed(b)
	p.rawReady = p.rawReady[:0] // typed mode carries OSC/DCS in the event stream; keep RawOSC from growing
	return p.events
}

func (p *Parser) feed(b []byte) {
	p.keyOut = p.keyOut[:0]
	p.events = p.events[:0]
	for _, c := range b {
		p.step(c)
	}
	p.flushUTF8()
}

// Flush resolves idle introducer state: a lone ESC becomes the Escape key, partial CSI/SS3/OSC/DCS is dropped.
func (p *Parser) Flush() []KeyEvent {
	p.flush()
	return p.keyOut
}

// FlushEvents is Flush returning the typed event list.
func (p *Parser) FlushEvents() []Event {
	p.flush()
	p.rawReady = p.rawReady[:0]
	return p.events
}

func (p *Parser) flush() {
	p.keyOut = p.keyOut[:0]
	p.events = p.events[:0]
	switch p.state {
	case sESC:
		p.emit(keypress{vkey: VKEscape, ch: 0x1b, scan: scanFor(VKEscape)})
		p.state = sGround
	case sOSC, sOSCSt:
		// Abandoned mid-payload — discard (no key, no RawOSC delivery).
		p.osc = p.osc[:0]
		p.state = sGround
	case sDCS, sDCSSt:
		p.osc = p.osc[:0]
		p.state = sGround
	}
	p.resetSeq()
	p.utfBuf = p.utfBuf[:0]
}

// emit appends a down+up pair for a logical key.
func (p *Parser) emit(press keypress) {
	p.flushUTF8() // text typed before this key keeps its stream order
	p.appendKey(press)
}

// appendKey adds a key pair without flushing pending UTF-8 (flushUTF8's sink).
func (p *Parser) appendKey(press keypress) {
	down := KeyEvent{Down: true, VKey: press.vkey, Scan: press.scan, Char: press.ch, Mods: press.mods}
	up := KeyEvent{Down: false, VKey: press.vkey, Scan: press.scan, Char: press.ch, Mods: press.mods}
	p.keyOut = append(p.keyOut, down, up)
	p.events = append(p.events, Event{Kind: EventKey, KeyEvent: down}, Event{Kind: EventKey, KeyEvent: up})
}

// emitRaw appends a single Win32 input-mode KeyEvent with no automatic up.
func (p *Parser) emitRaw(k KeyEvent) {
	p.flushUTF8()
	p.keyOut = append(p.keyOut, k)
	p.events = append(p.events, Event{Kind: EventKey, KeyEvent: k, Win32: true})
}

// emitText appends a raw byte run as down+up key records, one pair per UTF-16 unit.
func (p *Parser) emitText(raw []byte) {
	p.flushUTF8()
	for len(raw) > 0 {
		r, sz := decodeRune(raw)
		if sz == 0 { // invalid byte: keep it as a widened unit rather than dropping it
			p.emitTextUnit(uint16(raw[0]))
			raw = raw[1:]
			continue
		}
		raw = raw[sz:]
		if r < 0x10000 {
			p.emitTextUnit(uint16(r))
		} else {
			r -= 0x10000
			p.emitTextUnit(uint16(0xd800 + (r >> 10)))
			p.emitTextUnit(uint16(0xdc00 + (r & 0x3ff)))
		}
	}
}

// emitTextUnit appends one down+up key pair carrying a text unit.
func (p *Parser) emitTextUnit(ch uint16) {
	p.events = append(p.events,
		Event{Kind: EventKey, Down: true, Char: ch},
		Event{Kind: EventKey, Down: false, Char: ch})
}

// emitFocus appends one FOCUS_EVENT.
func (p *Parser) emitFocus(focused bool) {
	p.flushUTF8()
	p.events = append(p.events, Event{Kind: EventFocus, Focus: focused})
}

// emitMouse appends one MOUSE_EVENT.
func (p *Parser) emitMouse(m MouseEvent) {
	p.flushUTF8()
	p.events = append(p.events, Event{Kind: EventMouse, Mouse: m})
}

func (p *Parser) step(c byte) {
	switch p.state {
	case sGround:
		p.stepGround(c)
	case sESC:
		p.stepEsc(c)
	case sCSI:
		p.stepSeq(c, false)
	case sSS3:
		p.stepSeq(c, true)
	case sOSC, sOSCSt:
		p.stepOSC(c, false)
	case sDCS, sDCSSt:
		p.stepOSC(c, true)
	}
}

// stepGround handles C0 controls, Ctrl+letter, printable ASCII, and UTF-8 runs.
func (p *Parser) stepGround(c byte) {
	switch {
	case c == 0x1b: // ESC introducer
		p.resetSeq()
		p.state = sESC
	case c == 0x00: // NUL — not a console key
	case c == 0x08: // BS
		p.emit(keypress{vkey: VKBack, ch: 0x08, scan: scanFor(VKBack)})
	case c == 0x09: // HT
		p.emit(keypress{vkey: VKTab, ch: 0x09, scan: scanFor(VKTab)})
	case c == 0x0d: // CR == Enter on tty
		p.emit(keypress{vkey: VKReturn, ch: 0x0d, scan: scanFor(VKReturn)})
	case c == 0x7f: // DEL → backspace (tty convention)
		p.emit(keypress{vkey: VKBack, ch: 0x08, scan: scanFor(VKBack)})
	case c >= 0x01 && c <= 0x1a: // Ctrl+A..Z (H/I/M handled above)
		p.emit(keypress{vkey: uint16(c) + 0x40, ch: uint16(c), mods: LeftCtrlPressed})
	case c >= 0x1c && c <= 0x1f: // Ctrl+\ ] ^ _ (OEM vkey is layout-dependent)
		p.emit(keypress{ch: uint16(c), mods: LeftCtrlPressed})
	case c >= 0x20 && c <= 0x7e: // printable ASCII
		p.emit(printable(c))
	case c >= 0x80: // UTF-8 continuation / lead
		p.utfBuf = append(p.utfBuf, c)
	}
}

// flushUTF8 decodes a pending UTF-8 run into one keypress per code point, splitting supplementary code points into surrogates.
func (p *Parser) flushUTF8() {
	for len(p.utfBuf) > 0 {
		if !utf8.FullRune(p.utfBuf) {
			return // incomplete rune: keep it for the next Feed
		}
		r, sz := decodeRune(p.utfBuf)
		if sz == 0 {
			// Invalid encoding: drop one byte and resume, so the following bytes are not lost with the bad lead.
			p.utfBuf = p.utfBuf[1:]
			continue
		}
		p.utfBuf = p.utfBuf[sz:]
		if r < 0x10000 {
			p.appendKey(keypress{ch: uint16(r)})
		} else {
			// Supplementary pair: emit both surrogates so the line buffer sees both UTF-16 units.
			r -= 0x10000
			p.appendKey(keypress{ch: uint16(0xd800 + (r >> 10))})
			p.appendKey(keypress{ch: uint16(0xdc00 + (r & 0x3ff))})
		}
	}
}

// printable maps an ASCII byte to a keypress; letters use the uppercase vkey, digits/space themselves, other symbols vkey 0.
func printable(c byte) keypress {
	ch := uint16(c)
	var vk uint16
	switch {
	case c >= 'a' && c <= 'z':
		vk = uint16(c - 0x20)
	case c >= 'A' && c <= 'Z', c >= '0' && c <= '9', c == ' ':
		vk = ch
	}
	return keypress{vkey: vk, ch: ch}
}

func (p *Parser) stepEsc(c byte) {
	switch c {
	case '[': // CSI
		p.resetSeq()
		p.seq = append(p.seq[:0], 0x1b, '[')
		p.state = sCSI
	case 'O': // SS3
		p.resetSeq()
		p.seq = append(p.seq[:0], 0x1b, 'O')
		p.state = sSS3
	case ']': // OSC
		p.osc = append(p.osc[:0], 0x1b, ']')
		p.state = sOSC
	case 'P': // DCS
		p.osc = append(p.osc[:0], 0x1b, 'P')
		p.state = sDCS
	case 0x1b: // ESC restarts the escape
		return
	default:
		// ESC + char is raw bytes under VT input, else Alt+char (C0/DEL become Alt+Ctrl+key).
		if p.vtInput {
			p.emitText([]byte{0x1b, c})
		} else {
			p.emit(altKey(c))
		}
		p.state = sGround
	}
}

// altKey maps ESC + c to the key event OpenConsole synthesizes for Alt chords.
func altKey(c byte) keypress {
	switch c {
	case 0x08: // ESC BS: OpenConsole rewrites BS to DEL, keeping Ctrl+Alt
		return keypress{vkey: VKBack, ch: 0x7f, scan: scanFor(VKBack), mods: LeftAltPressed | LeftCtrlPressed}
	case 0x1b: // ESC ESC collapses to the Escape key
		return keypress{vkey: VKEscape, ch: 0x1b, scan: scanFor(VKEscape), mods: LeftAltPressed}
	case 0x7f: // ESC DEL: Alt+Backspace (char is BS)
		return keypress{vkey: VKBack, ch: 0x08, scan: scanFor(VKBack), mods: LeftAltPressed}
	case '\r':
		return keypress{vkey: VKReturn, ch: '\r', scan: scanFor(VKReturn), mods: LeftAltPressed}
	case '\t':
		return keypress{vkey: VKTab, ch: '\t', scan: scanFor(VKTab), mods: LeftAltPressed}
	}
	mods := uint32(LeftAltPressed)
	var vkey uint16
	if c < 0x20 {
		mods |= LeftCtrlPressed
		if c >= 0x01 && c <= 0x1a {
			vkey = uint16(c) + 0x40
		}
	} else {
		vkey = printable(c).vkey
	}
	return keypress{vkey: vkey, ch: uint16(c), scan: scanFor(vkey), mods: mods}
}

// stepOSC collects an OSC (BEL or ST terminator) or DCS (ST only) body; completed sequences move to rawReady.
func (p *Parser) stepOSC(c byte, dcs bool) {
	switch p.state {
	case sOSC, sDCS:
		switch c {
		case 0x07: // BEL ends an OSC; a DCS keeps it as payload
			if dcs {
				p.osc = append(p.osc, c)
				return
			}
			p.osc = append(p.osc, c)
			p.completeOSC()
		case 0x1b: // maybe ST (ESC \)
			p.osc = append(p.osc, c)
			if dcs {
				p.state = sDCSSt
			} else {
				p.state = sOSCSt
			}
		case 0x18, 0x1a: // CAN/SUB cancel
			p.osc = p.osc[:0]
			p.state = sGround
		default:
			p.osc = append(p.osc, c)
		}
	case sOSCSt, sDCSSt:
		switch c {
		case '\\': // ST complete
			p.osc = append(p.osc, c)
			p.completeOSC()
		case 0x1b: // another ESC, stay in the maybe-ST state
			p.osc = append(p.osc, c)
			// stay in *St
		case 0x18, 0x1a:
			p.osc = p.osc[:0]
			p.state = sGround
		default:
			// The ESC was a body ESC; resume the body.
			p.osc = append(p.osc, c)
			if dcs {
				p.state = sDCS
			} else {
				p.state = sOSC
			}
		}
	}
}

// completeOSC appends a finished OSC/DCS sequence to rawReady (and to the typed event stream) and returns to GROUND.
func (p *Parser) completeOSC() {
	p.rawReady = append(p.rawReady, p.osc...)
	p.emitText(p.osc)
	p.osc = p.osc[:0]
	p.state = sGround
}

// stepSeq collects CSI/SS3 params, then dispatches on the final byte.
func (p *Parser) stepSeq(c byte, ss3 bool) {
	p.seq = append(p.seq, c)
	switch {
	case c >= 0x30 && c <= 0x39: // digit
		p.currentParam = p.currentParam*10 + int(c-'0')
		p.sawDigit = true
	case c == ';': // param separator
		p.pushParam()
	case c == '<': // SGR mouse report introducer (CSI < Cb ; Cx ; Cy M/m)
		p.sgrMouse = true
	case c >= 0x40 && c <= 0x7e: // final byte
		if p.sawDigit || len(p.params) > 0 {
			p.pushParam()
		}
		if ss3 {
			p.dispatchSS3(c)
		} else {
			p.dispatch(c)
		}
		p.state = sGround
	case c == 0x1b: // ESC restarts the escape
		p.resetSeq()
		p.state = sESC
	case c == 0x18 || c == 0x1a: // CAN/SUB cancel
		p.state = sGround
	default: // parameter/intermediate byte: captured in seq, no key meaning
	}
}

func (p *Parser) pushParam() {
	p.params = append(p.params, p.currentParam) // 0 when no digits were seen
	p.currentParam = 0
	p.sawDigit = false
}

// param returns params[i] or def when absent.
func (p *Parser) param(i, def int) int {
	if i >= len(p.params) {
		return def
	}
	return p.params[i]
}

// resetSeq clears the CSI/SS3 accumulators.
func (p *Parser) resetSeq() {
	p.params = p.params[:0]
	p.currentParam = 0
	p.sawDigit = false
	p.sgrMouse = false
}

// dispatch handles a complete CSI sequence.
func (p *Parser) dispatch(final byte) {
	if p.sgrMouse {
		if final == 'M' || final == 'm' {
			if p.emitSGRMouse(final == 'm') {
				return
			}
		}
		// A malformed SGR report falls through to the text path below.
		p.emitText(p.seq)
		return
	}
	switch final {
	case 'I': // CSI I (no params) is focus-in in the input direction; with params it is CHT = Tab
		if len(p.params) == 0 {
			p.emitFocus(true)
			return
		}
		if p.vtInput {
			p.emitText(p.seq)
			return
		}
		p.emit(keypress{vkey: VKTab, ch: 0x09, scan: scanFor(VKTab)})
		return
	case 'O': // CSI O (no params) is focus-out in the input direction
		if len(p.params) == 0 {
			p.emitFocus(false)
			return
		}
	case '~': // generic nav/fkeys
		if p.vtInput {
			p.emitText(p.seq)
			return
		}
		id := p.param(0, 0)
		if vkey, ok := genericFinal[id]; ok {
			press := keypress{vkey: vkey, scan: scanFor(vkey), mods: decodeMods(p.param(1, 1))}
			if id >= 1 && id <= 6 {
				press.mods |= EnhancedKey
			}
			p.emit(press)
			return
		}
		// Unknown parameter (bracketed paste 200~/201~, other extensions): forward verbatim.
		p.emitText(p.seq)
		return
	case 'Z': // back-tab = Shift+Tab
		if p.vtInput {
			p.emitText(p.seq)
			return
		}
		p.emit(keypress{vkey: VKTab, ch: 0x09, scan: scanFor(VKTab), mods: ShiftPressed})
		return
	case '_': // Win32-input-mode: CSI Vk;Sc;Uc;Kd;Cs;Rc _
		p.emitWin32()
		return
	}
	if vkey, ok := csiFinal[final]; ok { // A/B/C/D/H/F/P/Q/R/S
		// CSI Pl;Pc R with parameters is a CPR reply, not modified F3.
		if final == 'R' && len(p.params) > 0 {
			p.emitText(p.seq)
			return
		}
		if p.vtInput {
			p.emitText(p.seq)
			return
		}
		press := keypress{vkey: vkey, scan: scanFor(vkey), mods: decodeMods(p.param(1, 1))}
		if final == 'A' || final == 'B' || final == 'C' || final == 'D' || final == 'H' || final == 'F' {
			press.mods |= EnhancedKey
		}
		p.emit(press)
		return
	}
	// Unknown sequence (mouse reports other than SGR, terminal replies, kitty CSI u, ...): forward verbatim.
	p.emitText(p.seq)
}

// emitSGRMouse decodes CSI < Cb ; Cx ; Cy M/m into a MOUSE_EVENT; release selects the final 'm'.
func (p *Parser) emitSGRMouse(release bool) bool {
	if len(p.params) < 3 {
		return false
	}
	cb := p.params[0]
	x := p.params[1] - 1
	y := p.params[2] - 1
	if x < 0 {
		x = 0
	}
	if y < 0 {
		y = 0
	}
	if x > 0x7fff {
		x = 0x7fff
	}
	if y > 0x7fff {
		y = 0x7fff
	}

	mods := p.mouseMods(cb)
	raw := string(p.seq)
	if cb&64 != 0 { // wheel: 64/65 vertical, 66/67 horizontal
		delta := MouseWheelStep
		if cb&1 != 0 {
			delta = -MouseWheelStep
		}
		flags := MouseWheeled
		if cb&3 >= 2 {
			flags = MouseHWheeled
		}
		p.emitMouse(MouseEvent{X: int16(x), Y: int16(y), Buttons: uint32(delta) << 16, Mods: mods, Flags: flags,
			Raw: raw})
		return true
	}

	button := uint32(0)
	switch cb & 3 {
	case 0:
		button = MouseButton1
	case 1:
		button = MouseButton2
	case 2:
		button = MouseButton3
	}
	flags := uint32(0)
	switch {
	case cb&32 != 0:
		flags = MouseMoved
		if button != 0 {
			p.buttons |= button
		}
	case release:
		p.buttons &^= button
	default:
		p.buttons |= button
	}
	p.emitMouse(MouseEvent{X: int16(x), Y: int16(y), Buttons: p.buttons, Mods: mods, Flags: flags, Raw: raw})
	return true
}

// mouseMods maps xterm SGR modifier bits (4/8/16) to Win32 control-key state.
func (p *Parser) mouseMods(cb int) uint32 {
	var mods uint32
	if cb&4 != 0 {
		mods |= ShiftPressed
	}
	if cb&8 != 0 {
		mods |= LeftAltPressed
	}
	if cb&16 != 0 {
		mods |= LeftCtrlPressed
	}
	return mods
}

// dispatchSS3 handles a complete SS3 (ESC O) sequence.
func (p *Parser) dispatchSS3(final byte) {
	if p.vtInput {
		p.emitText(p.seq)
		return
	}
	vkey, ok := ss3Final[final]
	if !ok {
		p.emitText(p.seq) // unknown SS3 sequence: forward verbatim
		return
	}
	// SS3 keys are not ENHANCED: OpenConsole's SS3CursorKeyTest expects dwControlKeyState 0.
	press := keypress{vkey: vkey, scan: scanFor(vkey), mods: decodeMods(p.param(1, 1))}
	p.emit(press)
}

// emitWin32 decodes CSI Vk;Sc;Uc;Kd;Cs;Rc _ into a raw KeyEvent; all fields default 0 except repeat (1).
func (p *Parser) emitWin32() {
	p.emitRaw(KeyEvent{
		VKey:   uint16(p.param(0, 0)),
		Scan:   uint16(p.param(1, 0)),
		Char:   uint16(p.param(2, 0)),
		Down:   p.param(3, 0) != 0,
		Mods:   uint32(p.param(4, 0)),
		Repeat: uint16(p.param(5, 1)),
	})
}

func get16(b []byte) uint16 {
	return uint16(b[0]) | uint16(b[1])<<8
}

func get32(b []byte) uint32 {
	return uint32(b[0]) | uint32(b[1])<<8 | uint32(b[2])<<16 | uint32(b[3])<<24
}

func put16(b []byte, v uint16) {
	b[0] = byte(v)
	b[1] = byte(v >> 8)
}

func put32(b []byte, v uint32) {
	b[0] = byte(v)
	b[1] = byte(v >> 8)
	b[2] = byte(v >> 16)
	b[3] = byte(v >> 24)
}

func boolU32(b bool) uint32 {
	if b {
		return 1
	}
	return 0
}

// decodeRune decodes one strict UTF-8 rune; size 0 means incomplete or invalid (overlong, surrogate, out-of-range), matching utf8.FullRune.
func decodeRune(b []byte) (rune, int) {
	if len(b) == 0 {
		return 0, 0
	}
	c := b[0]
	switch {
	case c < 0x80:
		return rune(c), 1
	case c < 0xc2: // continuation byte or overlong C0/C1 lead
		return 0, 0
	case c < 0xe0:
		if len(b) < 2 || b[1]&0xc0 != 0x80 {
			return 0, 0
		}
		return rune(c&0x1f)<<6 | rune(b[1]&0x3f), 2
	case c < 0xf0:
		if len(b) < 3 || b[1]&0xc0 != 0x80 || b[2]&0xc0 != 0x80 {
			return 0, 0
		}
		r := rune(c&0x0f)<<12 | rune(b[1]&0x3f)<<6 | rune(b[2]&0x3f)
		if r < 0x800 || (r >= 0xd800 && r <= 0xdfff) {
			return 0, 0
		}
		return r, 3
	case c < 0xf5:
		if len(b) < 4 || b[1]&0xc0 != 0x80 || b[2]&0xc0 != 0x80 || b[3]&0xc0 != 0x80 {
			return 0, 0
		}
		r := rune(c&0x07)<<18 | rune(b[1]&0x3f)<<12 | rune(b[2]&0x3f)<<6 | rune(b[3]&0x3f)
		if r < 0x10000 || r > 0x10ffff {
			return 0, 0
		}
		return r, 4
	}
	return 0, 0
}
