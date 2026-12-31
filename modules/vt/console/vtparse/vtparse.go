// Package vtparse is a build-agnostic streaming VT (ECMA-48 subset) parser: byte stream to Events for a renderer or input translator.
// The model mirrors xterm/OpenConsole main states (GROUND/ESCAPE/CSI/OSC/DCS); Feed returns events completed in that call.
// Partial sequences buffer across Feed calls (escape sequences and a trailing incomplete UTF-8 rune), so any split point yields identical results.
package vtparse

// Kind is the event class.
type Kind uint8

// Event kinds classify parsed VT units.
const (
	KindText    Kind = iota // a run of printable / high bytes (UTF-8 text)
	KindControl             // a single C0 control byte (BS HT LF CR FF VT BEL …; ESC excluded)
	KindESC                 // ESC <intermediates?> <final>     (ESC 7, ESC 8, ESC M, ESC D, ESC c, …)
	KindCSI                 // CSI <private?> <params> <intermed?> <final>  (ESC [ … <final>)
	KindOSC                 // OSC payload terminated by BEL or ST(ESC '\')
	KindDCS                 // DCS/SOS/PM/APC marker: payload skipped, bytes must pass through verbatim
)

// Event is one parsed VT unit; slice fields alias parser buffers and stay valid only while the input buffer does.
type Event struct {
	Kind    Kind
	Text    []byte // KindText bytes (parser buffer)
	Final   byte   // KindESC/KindCSI: final byte 0x40..0x7e
	Inter   []byte // KindESC/KindCSI: intermediate bytes 0x20..0x2f
	Params  []int  // KindCSI: numeric params (omitted→0)
	Private byte   // KindCSI: private marker '?','>','=','<' or 0
	Payload string // KindOSC: payload up to the terminator
}

// Accumulator caps keep hostile streams from growing parser state without bound.
const (
	maxStringBytes   = 1 << 20 // OSC/DCS payload and pending raw sequence cap
	maxParams        = 64
	maxIntermediates = 16
	maxParamValue    = 1 << 30
)

// Parser is the streaming state machine; the zero value is not usable, use New.
type Parser struct {
	state state

	textBuf       []byte // GROUND printable accumulation
	intermediates []byte // ESC/CSI intermediate accumulation
	params        []int  // CSI param list
	currentParam  int    // current param being accumulated
	sawDigit      bool   // a digit seen for the current param
	private       byte   // CSI private marker
	payload       []byte // OSC payload (and DCS payload while skipping)
	expectST      bool   // OSC/DCS: saw ESC, expect '\' to form ST
	raw           []byte // bytes of the current incomplete escape/OSC/DCS sequence

	out []Event // events completed in the current Feed
}

// New returns a ready parser.
func New() *Parser { return &Parser{state: sGround} }

type state uint8

const (
	sGround state = iota
	sEscape       // saw ESC
	sCSI          // saw ESC [ ; collecting
	sOSC          // saw ESC ] ; collecting payload
	sDCS          // saw ESC P (or X/^/_); skip to ST/BEL
)

// Feed consumes b and returns events completed during this call; partial sequences persist across calls.
func (p *Parser) Feed(b []byte) []Event {
	p.out = p.out[:0]
	for i := 0; i < len(b); {
		// A carried partial UTF-8 rune cannot continue past a non-continuation byte: flush it as invalid first.
		if len(p.textBuf) > 0 && b[i]&0xc0 != 0x80 && incompleteUTF8Tail(p.textBuf) > 0 {
			p.flushText(false)
		}
		if p.state == sGround && len(p.textBuf) == 0 {
			if n := scanGroundText(b[i:]); n > 0 {
				i = p.emitGroundText(b, i, n)
				continue
			}
		}
		if (p.state != sGround || b[i] == 0x1b) && len(p.raw) < maxStringBytes {
			p.raw = append(p.raw, b[i])
		}
		p.step(b[i])
		i++
		if p.state == sGround && len(p.textBuf) == 0 {
			p.raw = p.raw[:0]
		}
	}
	p.flushText(true)
	return p.out
}

// emitGroundText emits one printable run without copying, splitting off a trailing incomplete UTF-8 rune.
func (p *Parser) emitGroundText(b []byte, i, n int) int {
	run := b[i : i+n]
	end := i + n
	if end == len(b) {
		if tail := incompleteUTF8Tail(run); tail > 0 {
			if complete := run[:len(run)-tail]; len(complete) > 0 {
				p.out = append(p.out, Event{Kind: KindText, Text: complete})
			}
			p.textBuf = append(p.textBuf[:0], run[len(run)-tail:]...)
			return end
		}
	}
	p.out = append(p.out, Event{Kind: KindText, Text: run})
	return end
}

// Pending reports a carried escape sequence or UTF-8 rune, so the stream is mid-unit and must not be re-serialized.
func (p *Parser) Pending() bool { return p.state != sGround || len(p.textBuf) > 0 }

// PendingBytes returns the carried incomplete sequence or trailing partial rune; the slice aliases parser buffers.
func (p *Parser) PendingBytes() []byte {
	if p.state != sGround {
		return p.raw
	}
	return p.textBuf
}

// flushText emits the accumulated printable run; at a Feed boundary an incomplete trailing rune stays buffered.
func (p *Parser) flushText(boundary bool) {
	if len(p.textBuf) == 0 {
		return
	}
	if boundary {
		if n := incompleteUTF8Tail(p.textBuf); n > 0 {
			if len(p.textBuf) > n {
				p.out = append(p.out, Event{Kind: KindText, Text: append([]byte(nil), p.textBuf[:len(p.textBuf)-n]...)})
			}
			carry := append([]byte(nil), p.textBuf[len(p.textBuf)-n:]...)
			p.textBuf = append(p.textBuf[:0], carry...)
			return
		}
	}
	p.out = append(p.out, Event{Kind: KindText, Text: append([]byte(nil), p.textBuf...)})
	p.textBuf = p.textBuf[:0]
}

// incompleteUTF8Tail returns the length (1..3) of a valid but unfinished UTF-8 sequence at the end of b.
func incompleteUTF8Tail(b []byte) int {
	for n := 1; n <= 4 && n <= len(b); n++ {
		c := b[len(b)-n]
		if c < 0x80 {
			return 0 // ASCII ends the scan
		}
		if c < 0xc2 { // continuation byte (or an invalid lead C0/C1): keep scanning for the lead
			continue
		}
		need := 2
		switch {
		case c >= 0xf0:
			need = 4
		case c >= 0xe0:
			need = 3
		}
		if n >= need {
			return 0 // complete
		}
		for _, x := range b[len(b)-n+1:] {
			if x < 0x80 || x >= 0xc0 {
				return 0 // not a clean prefix; let the renderer mark it invalid
			}
		}
		return n
	}
	return 0
}

// emit flushes pending text then appends e; a control/escape boundary proves any partial rune invalid.
func (p *Parser) emit(e Event) {
	p.flushText(false)
	p.out = append(p.out, e)
}

func (p *Parser) step(c byte) {
	// ST terminator: ESC in OSC/DCS is followed by '\' to end; anything else cancels.
	if p.expectST {
		p.expectST = false
		if c == '\\' {
			p.terminateOSC(false) // success: OSC emits, DCS discards
			p.state = sGround
			return
		}
		p.terminateOSC(true) // cancel: discard everything (OSC keeps nothing)
		p.resetEscape()
		p.state = sEscape
		p.stepEscape(c)
		return
	}

	switch p.state {
	case sGround:
		p.stepGround(c)
	case sEscape:
		p.stepEscape(c)
	case sCSI:
		p.stepCSI(c)
	case sOSC:
		p.stepOSC(c)
	case sDCS:
		p.stepDCS(c)
	}
}

func (p *Parser) stepGround(c byte) {
	switch {
	case c == 0x1b: // ESC
		p.resetEscape()
		p.state = sEscape
	case c <= 0x1f || c == 0x7f: // C0 controls + DEL; emitting DEL lets cooked backspace work
		p.emit(Event{Kind: KindControl, Final: c})
	default: // 0x20..0x7e printable + 0x80..0xff UTF-8 continuation
		p.textBuf = append(p.textBuf, c)
	}
}

func (p *Parser) stepEscape(c byte) {
	switch {
	case c == '[': // → CSI
		p.resetEscape()
		p.state = sCSI
	case c == ']': // → OSC
		p.payload = p.payload[:0]
		p.state = sOSC
	case c == 'P' || c == 'X' || c == '^' || c == '_': // → DCS / SOS / PM / APC (skip)
		p.emit(Event{Kind: KindDCS})
		p.payload = p.payload[:0]
		p.state = sDCS
	case c == 0x1b: // ESC restarts escape (drops the prior one)
		return
	case c == 0x18 || c == 0x1a: // CAN/SUB cancel
		p.state = sGround
	case c >= 0x20 && c <= 0x2f: // intermediate
		if len(p.intermediates) < maxIntermediates {
			p.intermediates = append(p.intermediates, c)
		}
	case c >= 0x30 && c <= 0x7e: // ESC final
		p.emit(Event{Kind: KindESC, Final: c, Inter: append([]byte(nil), p.intermediates...)})
		p.resetEscape()
		p.state = sGround
	default: // unexpected byte: defer to ground
		p.state = sGround
		p.stepGround(c)
	}
}

func (p *Parser) stepCSI(c byte) {
	switch {
	case c >= 0x30 && c <= 0x39: // digit
		if p.currentParam < maxParamValue {
			p.currentParam = p.currentParam*10 + int(c-'0')
			if p.currentParam > maxParamValue {
				p.currentParam = maxParamValue
			}
		}
		p.sawDigit = true
	case c == ';': // param separator
		p.pushParam()
	case c == 0x3f || c == 0x3e || c == 0x3d || c == 0x3c: // private marker
		if len(p.params) == 0 && !p.sawDigit && p.private == 0 {
			p.private = c
		}
	case c >= 0x20 && c <= 0x2f: // intermediate
		if len(p.intermediates) < maxIntermediates {
			p.intermediates = append(p.intermediates, c)
		}
	case c >= 0x40 && c <= 0x7e: // final
		if p.sawDigit || len(p.params) > 0 {
			p.pushParam()
		}
		p.emit(Event{
			Kind:    KindCSI,
			Final:   c,
			Inter:   append([]byte(nil), p.intermediates...),
			Params:  append([]int(nil), p.params...),
			Private: p.private,
		})
		p.resetEscape()
		p.state = sGround
	case c == 0x1b: // ESC: abort current CSI, start new escape
		p.resetEscape()
		p.state = sEscape
	case c == 0x18 || c == 0x1a:
		p.resetEscape()
		p.state = sGround
	default: // skip unknown bytes within CSI (e.g. ':' sub-param) defensively
	}
}

func (p *Parser) stepOSC(c byte) {
	switch c {
	case 0x07: // BEL terminator
		p.terminateOSC(false)
		p.state = sGround
	case 0x1b: // ESC: expect '\' for ST
		p.expectST = true
	case 0x18, 0x1a: // cancel
		p.payload = p.payload[:0]
		p.state = sGround
	default:
		if len(p.payload) < maxStringBytes {
			p.payload = append(p.payload, c)
		}
	}
}

func (p *Parser) stepDCS(c byte) {
	switch c {
	case 0x07:
		p.payload = p.payload[:0]
		p.state = sGround
	case 0x1b:
		p.expectST = true
	case 0x18, 0x1a:
		p.payload = p.payload[:0]
		p.state = sGround
	default:
		_ = c // DCS payload is skipped verbatim; no event carries it
	}
}

// terminateOSC ends an OSC/DCS: success emits KindOSC for OSC and discards DCS; cancel drops both.
func (p *Parser) terminateOSC(canceled bool) {
	defer func() {
		p.payload = p.payload[:0]
	}()
	if canceled || p.state == sDCS {
		return
	}
	p.emit(Event{Kind: KindOSC, Payload: string(p.payload)})
}

func (p *Parser) pushParam() {
	if len(p.params) < maxParams {
		p.params = append(p.params, p.currentParam) // 0 when no digits were seen
	}
	p.currentParam = 0
	p.sawDigit = false
}

func (p *Parser) resetEscape() {
	p.intermediates = p.intermediates[:0]
	p.params = p.params[:0]
	p.currentParam = 0
	p.sawDigit = false
	p.private = 0
}
