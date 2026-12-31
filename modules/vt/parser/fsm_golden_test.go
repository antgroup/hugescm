package parser

// Golden transcription of the Williams machine arms; matrix-tested.

import (
	"fmt"
)

// fsmState mirrors the engine's state enum (16 states, same order).
type fsmState uint8

// fsmState mirrors the engine enum order 1:1; ints compare vs p.state.
const (
	fsmGround fsmState = iota
	fsmCsiEntry
	fsmCsiIgnore
	fsmCsiIntermediate
	fsmCsiParam
	fsmDcsEntry
	fsmDcsIgnore
	fsmDcsIntermediate
	fsmDcsParam
	fsmDcsPassthrough
	fsmEscape
	fsmEscapeIntermediate
	fsmOscString
	fsmSosString
	fsmApcString
	fsmPmString
	fsmStateCount
)

var fsmStateNames = [fsmStateCount]string{
	"Ground", "CsiEntry", "CsiIgnore", "CsiIntermediate", "CsiParam",
	"DcsEntry", "DcsIgnore", "DcsIntermediate", "DcsParam", "DcsPassthrough",
	"Escape", "EscapeIntermediate", "OscString", "SosString", "ApcString",
	"PmString",
}

// fsmArm is one transcribed match arm.
type fsmArm struct {
	label  string
	covers func(b byte) bool
	next   fsmState
	act    func(rp *refParser, b byte)
}

// c0 is the escape-family C0 class (0x00..=0x17, 0x19, 0x1C..=0x1F).
func c0(b byte) bool { return b <= 0x17 || b == 0x19 || (b >= 0x1C && b <= 0x1F) }

func isCANorSUB(b byte) bool { return b == 0x18 || b == 0x1A }

func escDispatch(rp *refParser, b byte) {
	rp.emit(sequence{kind: seqEsc, inter: append([]byte(nil), rp.inter...), ignore: rp.ignoring, b: b})
}

// Reference parser.

type refParser struct {
	state fsmState
	// Params model = engine encoding: flat items + RLE counts.
	items    []uint16
	rle      []byte
	curSubs  int
	slots    int
	param    uint16
	inter    []byte
	ignoring bool
	// OSC raw accumulator + parameter ranges (start, end into raw).
	oscRaw    []byte
	oscRanges [][2]int
	// ground UTF-8 stash
	stash []byte

	events []sequence
}

func (rp *refParser) emit(e sequence) { rp.events = append(rp.events, e) }

func (rp *refParser) resetParams() {
	rp.inter = nil
	rp.ignoring = false
	rp.param = 0
	rp.items = nil
	rp.rle = nil
	rp.curSubs = 0
	rp.slots = 0
}

func (rp *refParser) actionCollect(b byte) {
	if len(rp.inter) >= maxIntermediates {
		rp.ignoring = true
		return
	}
	rp.inter = append(rp.inter, b)
}

func (rp *refParser) pushParam() {
	if rp.slots >= 32 {
		rp.ignoring = true
		return
	}
	rp.rle = setAt(rp.rle, len(rp.items)-rp.curSubs, byte(rp.curSubs+1))
	rp.items = append(rp.items, rp.param)
	rp.curSubs = 0
	rp.slots++
	rp.param = 0
}

func (rp *refParser) extendParam() {
	if rp.slots >= 32 {
		rp.ignoring = true
		return
	}
	rp.rle = setAt(rp.rle, len(rp.items)-rp.curSubs, byte(rp.curSubs+1))
	rp.items = append(rp.items, rp.param)
	rp.curSubs++
	rp.slots++
	rp.param = 0
}

func (rp *refParser) accumulateDigit(b byte) {
	if rp.slots >= 32 {
		rp.ignoring = true
		return
	}
	rp.param = satMulU16(rp.param, 10)
	rp.param = satAddU16(rp.param, uint16(b-'0'))
}

// setAt grows r to index i (zero-filled) and stores v.
func setAt(r []byte, i int, v byte) []byte {
	for len(r) <= i {
		r = append(r, 0)
	}
	r[i] = v
	return r
}

// snapshotGroups decodes items+rle like Params.Groups, clamped to len.
func (rp *refParser) snapshotGroups() [][]uint16 {
	var out [][]uint16
	i := 0
	for i < len(rp.items) {
		n := int(rp.rleAt(i))
		if n == 0 {
			n = 1
		}
		end := min(i+n, len(rp.items))
		out = append(out, append([]uint16(nil), rp.items[i:end]...))
		i += n
	}
	return out
}

func (rp *refParser) rleAt(i int) byte {
	if i < len(rp.rle) {
		return rp.rle[i]
	}
	return 0
}

// step advances the ref one byte, walking the state's arms in order.
func (rp *refParser) step(b byte) fsmState {
	for _, a := range fsmArms(rp.state) {
		if a.covers(b) {
			a.act(rp, b)
			rp.state = a.next
			return rp.state
		}
	}
	panic(fmt.Sprintf("ref arm gap in %s for %#02x", fsmStateNames[rp.state], b))
}

// fsmArms returns a state's arm list in the engine's switch order.
func fsmArms(s fsmState) []fsmArm {
	switch s {
	case fsmGround:
		return fsmGroundArms()
	case fsmEscape:
		return fsmEscapeArms()
	case fsmEscapeIntermediate:
		return fsmEscapeIntermediateArms()
	case fsmCsiEntry:
		return fsmCsiEntryArms()
	case fsmCsiParam:
		return fsmCsiParamArms()
	case fsmCsiIntermediate:
		return fsmCsiIntermediateArms()
	case fsmCsiIgnore:
		return fsmCsiIgnoreArms()
	case fsmDcsEntry:
		return fsmDcsEntryArms()
	case fsmDcsParam:
		return fsmDcsParamArms()
	case fsmDcsIntermediate:
		return fsmDcsIntermediateArms()
	case fsmDcsIgnore:
		return fsmDcsIgnoreArms()
	case fsmDcsPassthrough:
		return fsmDcsPassthroughArms()
	case fsmOscString:
		return fsmOscArms()
	case fsmSosString:
		return fsmOpaqueArms(opaqueSos)
	case fsmPmString:
		return fsmOpaqueArms(opaquePm)
	case fsmApcString:
		return fsmOpaqueArms(opaqueApc)
	}
	panic("ref: unknown state")
}

// fsmGroundArms transcribes advanceGround + groundDispatch w/ stash.
func fsmGroundArms() []fsmArm {
	return []fsmArm{
		{label: "ESC → Escape", covers: func(b byte) bool { return b == 0x1B },
			next: fsmEscape, act: func(rp *refParser, _ byte) { rp.resetParams() }},
		{label: "printable", covers: func(b byte) bool { return b >= 0x20 && b <= 0x7E },
			next: fsmGround, act: func(rp *refParser, b byte) { rp.emit(sequence{kind: seqPrint, c: rune(b)}) }},
		{label: "C0+DEL Execute (ESC excluded)", covers: func(b byte) bool {
			return (b < 0x20 && b != 0x1B) || b == 0x7F
		}, next: fsmGround, act: func(rp *refParser, b byte) { rp.emit(sequence{kind: seqExecute, b: b}) }},
		{label: "bare C1 Execute", covers: func(b byte) bool { return b >= 0x80 && b <= 0x9F },
			next: fsmGround, act: func(rp *refParser, b byte) { rp.emit(sequence{kind: seqExecute, b: b}) }},
		{label: "valid lead C2..F4 → stash (silent)", covers: func(b byte) bool { return b >= 0xC2 && b <= 0xF4 },
			next: fsmGround, act: func(rp *refParser, b byte) { rp.stash = []byte{b} }},
		{label: "invalid-alone → U+FFFD", covers: func(b byte) bool {
			return (b >= 0xA0 && b <= 0xBF) || b == 0xC0 || b == 0xC1 || b >= 0xF5
		}, next: fsmGround, act: func(rp *refParser, _ byte) {
			rp.emit(sequence{kind: seqPrint, c: replacementRune})
		}},
	}
}

func fsmEscapeArms() []fsmArm {
	// Dispatch classes per advanceEsc; introducers sit in between.
	d := func(lo, hi byte) fsmArm {
		return fsmArm{label: fmt.Sprintf("dispatch %#02x..%#02x", lo, hi),
			covers: func(b byte) bool { return b >= lo && b <= hi },
			next:   fsmGround, act: escDispatch}
	}
	return []fsmArm{
		{label: "C0 exec", covers: c0, next: fsmEscape,
			act: func(rp *refParser, b byte) { rp.emit(sequence{kind: seqExecute, b: b}) }},
		{label: "collect 0x20..0x2F", covers: func(b byte) bool { return b >= 0x20 && b <= 0x2F },
			next: fsmEscapeIntermediate, act: func(rp *refParser, b byte) { rp.actionCollect(b) }},
		d(0x30, 0x4F),
		{label: "DCS 0x50", covers: func(b byte) bool { return b == 0x50 },
			next: fsmDcsEntry, act: func(rp *refParser, _ byte) { rp.resetParams() }},
		d(0x51, 0x57),
		{label: "SOS 0x58", covers: func(b byte) bool { return b == 0x58 },
			next: fsmSosString, act: func(rp *refParser, _ byte) { rp.emit(sequence{kind: seqOpaqueStart, okind: opaqueSos}) }},
		d(0x59, 0x5A),
		{label: "CSI 0x5B", covers: func(b byte) bool { return b == 0x5B },
			next: fsmCsiEntry, act: func(rp *refParser, _ byte) { rp.resetParams() }},
		d(0x5C, 0x5C),
		{label: "OSC 0x5D", covers: func(b byte) bool { return b == 0x5D },
			next: fsmOscString, act: func(*refParser, byte) {}},
		{label: "PM 0x5E", covers: func(b byte) bool { return b == 0x5E },
			next: fsmPmString, act: func(rp *refParser, _ byte) { rp.emit(sequence{kind: seqOpaqueStart, okind: opaquePm}) }},
		{label: "APC 0x5F", covers: func(b byte) bool { return b == 0x5F },
			next: fsmApcString, act: func(rp *refParser, _ byte) { rp.emit(sequence{kind: seqOpaqueStart, okind: opaqueApc}) }},
		d(0x60, 0x7E),
		{label: "abort CAN/SUB", covers: isCANorSUB,
			next: fsmGround, act: func(rp *refParser, b byte) { rp.emit(sequence{kind: seqExecute, b: b}) }},
		{label: "ESC re-entry (stay, no events)", covers: func(b byte) bool { return b == 0x1B },
			next: fsmEscape, act: func(*refParser, byte) {}},
		{label: "ignore 0x7F", covers: func(b byte) bool { return b == 0x7F },
			next: fsmEscape, act: func(*refParser, byte) {}},
		{label: "anywhere C1+ (no-op stay)", covers: func(b byte) bool { return b >= 0x80 },
			next: fsmEscape, act: func(*refParser, byte) {}},
	}
}

func fsmEscapeIntermediateArms() []fsmArm {
	return []fsmArm{
		{label: "C0 exec", covers: c0, next: fsmEscapeIntermediate,
			act: func(rp *refParser, b byte) { rp.emit(sequence{kind: seqExecute, b: b}) }},
		{label: "collect 0x20..0x2F", covers: func(b byte) bool { return b >= 0x20 && b <= 0x2F },
			next: fsmEscapeIntermediate, act: func(rp *refParser, b byte) { rp.actionCollect(b) }},
		{label: "dispatch 0x30..0x7E", covers: func(b byte) bool { return b >= 0x30 && b <= 0x7E },
			next: fsmGround, act: escDispatch},
		{label: "abort CAN/SUB", covers: isCANorSUB,
			next: fsmGround, act: func(rp *refParser, b byte) { rp.emit(sequence{kind: seqExecute, b: b}) }},
		{label: "anywhere ESC", covers: func(b byte) bool { return b == 0x1B },
			next: fsmEscape, act: func(rp *refParser, _ byte) { rp.resetParams() }},
		{label: "ignore 0x7F", covers: func(b byte) bool { return b == 0x7F },
			next: fsmEscapeIntermediate, act: func(*refParser, byte) {}},
		{label: "anywhere C1+ (no-op stay)", covers: func(b byte) bool { return b >= 0x80 },
			next: fsmEscapeIntermediate, act: func(*refParser, byte) {}},
	}
}

func fsmCsiEntryArms() []fsmArm {
	return []fsmArm{
		{label: "C0 exec", covers: c0, next: fsmCsiEntry,
			act: func(rp *refParser, b byte) { rp.emit(sequence{kind: seqExecute, b: b}) }},
		{label: "collect 0x20..0x2F", covers: func(b byte) bool { return b >= 0x20 && b <= 0x2F },
			next: fsmCsiIntermediate, act: func(rp *refParser, b byte) { rp.actionCollect(b) }},
		{label: "paramnext digits", covers: func(b byte) bool { return b >= 0x30 && b <= 0x39 },
			next: fsmCsiParam, act: func(rp *refParser, b byte) { rp.accumulateDigit(b) }},
		{label: "subparam 0x3A", covers: func(b byte) bool { return b == 0x3A },
			next: fsmCsiParam, act: func(rp *refParser, _ byte) { rp.extendParam() }},
		{label: "param 0x3B", covers: func(b byte) bool { return b == 0x3B },
			next: fsmCsiParam, act: func(rp *refParser, _ byte) { rp.pushParam() }},
		{label: "private 0x3C..0x3F collect", covers: func(b byte) bool { return b >= 0x3C && b <= 0x3F },
			next: fsmCsiParam, act: func(rp *refParser, b byte) { rp.actionCollect(b) }},
		csiFinal(),
		{label: "abort CAN/SUB", covers: isCANorSUB,
			next: fsmGround, act: func(rp *refParser, b byte) { rp.emit(sequence{kind: seqExecute, b: b}) }},
		{label: "anywhere ESC", covers: func(b byte) bool { return b == 0x1B },
			next: fsmEscape, act: func(rp *refParser, _ byte) { rp.resetParams() }},
		{label: "ignore 0x7F", covers: func(b byte) bool { return b == 0x7F },
			next: fsmCsiEntry, act: func(*refParser, byte) {}},
		{label: "anywhere C1+ (no-op stay)", covers: func(b byte) bool { return b >= 0x80 },
			next: fsmCsiEntry, act: func(*refParser, byte) {}},
	}
}

func fsmCsiParamArms() []fsmArm {
	return []fsmArm{
		{label: "C0 exec", covers: c0, next: fsmCsiParam,
			act: func(rp *refParser, b byte) { rp.emit(sequence{kind: seqExecute, b: b}) }},
		{label: "collect 0x20..0x2F → intermediate", covers: func(b byte) bool { return b >= 0x20 && b <= 0x2F },
			next: fsmCsiIntermediate, act: func(rp *refParser, b byte) { rp.actionCollect(b) }},
		{label: "digits", covers: func(b byte) bool { return b >= 0x30 && b <= 0x39 },
			next: fsmCsiParam, act: func(rp *refParser, b byte) { rp.accumulateDigit(b) }},
		{label: "subparam 0x3A", covers: func(b byte) bool { return b == 0x3A },
			next: fsmCsiParam, act: func(rp *refParser, _ byte) { rp.extendParam() }},
		{label: "param 0x3B", covers: func(b byte) bool { return b == 0x3B },
			next: fsmCsiParam, act: func(rp *refParser, _ byte) { rp.pushParam() }},
		{label: "0x3C..0x3F → ignore state", covers: func(b byte) bool { return b >= 0x3C && b <= 0x3F },
			next: fsmCsiIgnore, act: func(*refParser, byte) {}},
		csiFinal(),
		{label: "abort CAN/SUB", covers: isCANorSUB,
			next: fsmGround, act: func(rp *refParser, b byte) { rp.emit(sequence{kind: seqExecute, b: b}) }},
		{label: "anywhere ESC", covers: func(b byte) bool { return b == 0x1B },
			next: fsmEscape, act: func(rp *refParser, _ byte) { rp.resetParams() }},
		{label: "ignore 0x7F", covers: func(b byte) bool { return b == 0x7F },
			next: fsmCsiParam, act: func(*refParser, byte) {}},
		{label: "anywhere C1+ (no-op stay)", covers: func(b byte) bool { return b >= 0x80 },
			next: fsmCsiParam, act: func(*refParser, byte) {}},
	}
}

func fsmCsiIntermediateArms() []fsmArm {
	return []fsmArm{
		{label: "C0 exec", covers: c0, next: fsmCsiIntermediate,
			act: func(rp *refParser, b byte) { rp.emit(sequence{kind: seqExecute, b: b}) }},
		{label: "collect 0x20..0x2F", covers: func(b byte) bool { return b >= 0x20 && b <= 0x2F },
			next: fsmCsiIntermediate, act: func(rp *refParser, b byte) { rp.actionCollect(b) }},
		{label: "0x30..0x3F → ignore state", covers: func(b byte) bool { return b >= 0x30 && b <= 0x3F },
			next: fsmCsiIgnore, act: func(*refParser, byte) {}},
		csiFinal(),
		{label: "abort CAN/SUB", covers: isCANorSUB,
			next: fsmGround, act: func(rp *refParser, b byte) { rp.emit(sequence{kind: seqExecute, b: b}) }},
		{label: "anywhere ESC", covers: func(b byte) bool { return b == 0x1B },
			next: fsmEscape, act: func(rp *refParser, _ byte) { rp.resetParams() }},
		{label: "ignore 0x7F", covers: func(b byte) bool { return b == 0x7F },
			next: fsmCsiIntermediate, act: func(*refParser, byte) {}},
		{label: "anywhere C1+ (no-op stay)", covers: func(b byte) bool { return b >= 0x80 },
			next: fsmCsiIntermediate, act: func(*refParser, byte) {}},
	}
}

func fsmCsiIgnoreArms() []fsmArm {
	return []fsmArm{
		{label: "C0 exec", covers: c0, next: fsmCsiIgnore,
			act: func(rp *refParser, b byte) { rp.emit(sequence{kind: seqExecute, b: b}) }},
		{label: "swallow 0x20..0x3F", covers: func(b byte) bool { return b >= 0x20 && b <= 0x3F },
			next: fsmCsiIgnore, act: func(*refParser, byte) {}},
		{label: "final → ground (silent)", covers: func(b byte) bool { return b >= 0x40 && b <= 0x7E },
			next: fsmGround, act: func(*refParser, byte) {}},
		{label: "abort CAN/SUB", covers: isCANorSUB,
			next: fsmGround, act: func(rp *refParser, b byte) { rp.emit(sequence{kind: seqExecute, b: b}) }},
		{label: "anywhere ESC", covers: func(b byte) bool { return b == 0x1B },
			next: fsmEscape, act: func(rp *refParser, _ byte) { rp.resetParams() }},
		{label: "ignore 0x7F", covers: func(b byte) bool { return b == 0x7F },
			next: fsmCsiIgnore, act: func(*refParser, byte) {}},
		{label: "anywhere C1+ (no-op stay)", covers: func(b byte) bool { return b >= 0x80 },
			next: fsmCsiIgnore, act: func(*refParser, byte) {}},
	}
}

func fsmDcsEntryArms() []fsmArm {
	return []fsmArm{
		{label: "ignore C0 (DCS entry ignores, no exec)", covers: c0,
			next: fsmDcsEntry, act: func(*refParser, byte) {}},
		{label: "collect 0x20..0x2F", covers: func(b byte) bool { return b >= 0x20 && b <= 0x2F },
			next: fsmDcsIntermediate, act: func(rp *refParser, b byte) { rp.actionCollect(b) }},
		{label: "paramnext digits", covers: func(b byte) bool { return b >= 0x30 && b <= 0x39 },
			next: fsmDcsParam, act: func(rp *refParser, b byte) { rp.accumulateDigit(b) }},
		{label: "subparam 0x3A", covers: func(b byte) bool { return b == 0x3A },
			next: fsmDcsParam, act: func(rp *refParser, _ byte) { rp.extendParam() }},
		{label: "param 0x3B", covers: func(b byte) bool { return b == 0x3B },
			next: fsmDcsParam, act: func(rp *refParser, _ byte) { rp.pushParam() }},
		{label: "private 0x3C..0x3F collect", covers: func(b byte) bool { return b >= 0x3C && b <= 0x3F },
			next: fsmDcsParam, act: func(rp *refParser, b byte) { rp.actionCollect(b) }},
		dcsFinal(),
		{label: "abort CAN/SUB", covers: isCANorSUB,
			next: fsmGround, act: func(rp *refParser, b byte) { rp.emit(sequence{kind: seqExecute, b: b}) }},
		{label: "anywhere ESC", covers: func(b byte) bool { return b == 0x1B },
			next: fsmEscape, act: func(rp *refParser, _ byte) { rp.resetParams() }},
		{label: "ignore 0x7F", covers: func(b byte) bool { return b == 0x7F },
			next: fsmDcsEntry, act: func(*refParser, byte) {}},
		{label: "anywhere C1+ (no-op stay)", covers: func(b byte) bool { return b >= 0x80 },
			next: fsmDcsEntry, act: func(*refParser, byte) {}},
	}
}

func fsmDcsParamArms() []fsmArm {
	return []fsmArm{
		{label: "ignore C0", covers: c0, next: fsmDcsParam, act: func(*refParser, byte) {}},
		{label: "collect 0x20..0x2F", covers: func(b byte) bool { return b >= 0x20 && b <= 0x2F },
			next: fsmDcsIntermediate, act: func(rp *refParser, b byte) { rp.actionCollect(b) }},
		{label: "digits", covers: func(b byte) bool { return b >= 0x30 && b <= 0x39 },
			next: fsmDcsParam, act: func(rp *refParser, b byte) { rp.accumulateDigit(b) }},
		{label: "subparam 0x3A", covers: func(b byte) bool { return b == 0x3A },
			next: fsmDcsParam, act: func(rp *refParser, _ byte) { rp.extendParam() }},
		{label: "param 0x3B", covers: func(b byte) bool { return b == 0x3B },
			next: fsmDcsParam, act: func(rp *refParser, _ byte) { rp.pushParam() }},
		{label: "0x3C..0x3F → ignore state", covers: func(b byte) bool { return b >= 0x3C && b <= 0x3F },
			next: fsmDcsIgnore, act: func(*refParser, byte) {}},
		dcsFinal(),
		{label: "abort CAN/SUB", covers: isCANorSUB,
			next: fsmGround, act: func(rp *refParser, b byte) { rp.emit(sequence{kind: seqExecute, b: b}) }},
		{label: "anywhere ESC", covers: func(b byte) bool { return b == 0x1B },
			next: fsmEscape, act: func(rp *refParser, _ byte) { rp.resetParams() }},
		{label: "ignore 0x7F", covers: func(b byte) bool { return b == 0x7F },
			next: fsmDcsParam, act: func(*refParser, byte) {}},
		{label: "anywhere C1+ (no-op stay)", covers: func(b byte) bool { return b >= 0x80 },
			next: fsmDcsParam, act: func(*refParser, byte) {}},
	}
}

func fsmDcsIntermediateArms() []fsmArm {
	return []fsmArm{
		{label: "ignore C0", covers: c0, next: fsmDcsIntermediate, act: func(*refParser, byte) {}},
		{label: "collect 0x20..0x2F", covers: func(b byte) bool { return b >= 0x20 && b <= 0x2F },
			next: fsmDcsIntermediate, act: func(rp *refParser, b byte) { rp.actionCollect(b) }},
		{label: "0x30..0x3F → ignore state", covers: func(b byte) bool { return b >= 0x30 && b <= 0x3F },
			next: fsmDcsIgnore, act: func(*refParser, byte) {}},
		dcsFinal(),
		{label: "abort CAN/SUB", covers: isCANorSUB,
			next: fsmGround, act: func(rp *refParser, b byte) { rp.emit(sequence{kind: seqExecute, b: b}) }},
		{label: "anywhere ESC", covers: func(b byte) bool { return b == 0x1B },
			next: fsmEscape, act: func(rp *refParser, _ byte) { rp.resetParams() }},
		{label: "ignore 0x7F", covers: func(b byte) bool { return b == 0x7F },
			next: fsmDcsIntermediate, act: func(*refParser, byte) {}},
		{label: "anywhere C1+ (no-op stay)", covers: func(b byte) bool { return b >= 0x80 },
			next: fsmDcsIntermediate, act: func(*refParser, byte) {}},
	}
}

// fsmDcsIgnoreArms: no dedicated handler; only CAN/SUB/ESC escape.
func fsmDcsIgnoreArms() []fsmArm {
	return []fsmArm{
		{label: "abort CAN/SUB", covers: isCANorSUB,
			next: fsmGround, act: func(rp *refParser, b byte) { rp.emit(sequence{kind: seqExecute, b: b}) }},
		{label: "anywhere ESC", covers: func(b byte) bool { return b == 0x1B },
			next: fsmEscape, act: func(rp *refParser, _ byte) { rp.resetParams() }},
		{label: "swallow everything else", covers: func(b byte) bool {
			return !isCANorSUB(b) && b != 0x1B
		},
			next: fsmDcsIgnore, act: func(*refParser, byte) {}},
	}
}

func fsmDcsPassthroughArms() []fsmArm {
	return []fsmArm{
		// advanceDcsPassthrough's first arm; CAN/SUB excluded by its own bounds.
		// 0x80-0xFF is payload (OSC camp, RFC 0052 §2.5): raw 0x9C does not terminate.
		{label: "Put 0x00..0x17,0x19,0x1C..0x7E,0x80..0xFF", covers: func(b byte) bool {
			return b <= 0x17 || b == 0x19 || (b >= 0x1C && b <= 0x7E) || b >= 0x80
		}, next: fsmDcsPassthrough, act: func(rp *refParser, b byte) {
			rp.emit(sequence{kind: seqDcsPut, b: b})
		}},
		{label: "abort CAN/SUB → Unhook+Execute", covers: isCANorSUB,
			next: fsmGround, act: func(rp *refParser, b byte) {
				rp.emit(sequence{kind: seqDcsUnhook})
				rp.emit(sequence{kind: seqExecute, b: b})
			}},
		{label: "ESC → Unhook + Escape", covers: func(b byte) bool { return b == 0x1B },
			next: fsmEscape, act: func(rp *refParser, _ byte) {
				rp.emit(sequence{kind: seqDcsUnhook})
				rp.resetParams()
			}},
		{label: "ignore 0x7F", covers: func(b byte) bool { return b == 0x7F },
			next: fsmDcsPassthrough, act: func(*refParser, byte) {}},
	}
}

func fsmOscArms() []fsmArm {
	// Non-special = all except the ignore class, BEL, CAN, SUB, ESC, 0x3B.
	nonSpecial := func(b byte) bool {
		special := b <= 0x06 || (b >= 0x08 && b <= 0x17) || b == 0x19 ||
			(b >= 0x1C && b <= 0x1F) || b == 0x07 || b == 0x18 || b == 0x1A ||
			b == 0x1B || b == 0x3B
		return !special
	}
	return []fsmArm{
		{label: "ignore control bytes", covers: func(b byte) bool {
			return b <= 0x06 || (b >= 0x08 && b <= 0x17) || b == 0x19 || (b >= 0x1C && b <= 0x1F)
		}, next: fsmOscString, act: func(*refParser, byte) {}},
		{label: "BEL → end, ground", covers: func(b byte) bool { return b == 0x07 },
			next: fsmGround, act: func(rp *refParser, _ byte) { rp.oscEnd(true) }},
		{label: "CAN/SUB → cancel + Execute (ghostty #14812: no dispatch)",
			covers: isCANorSUB,
			next:   fsmGround, act: func(rp *refParser, b byte) {
				rp.oscRaw = nil
				rp.oscRanges = nil
				rp.emit(sequence{kind: seqExecute, b: b})
			}},
		{label: "ESC → end + Escape", covers: func(b byte) bool { return b == 0x1B },
			next: fsmEscape, act: func(rp *refParser, _ byte) {
				rp.oscEnd(false)
				rp.resetParams()
			}},
		{label: "param separator 0x3B", covers: func(b byte) bool { return b == 0x3B },
			next: fsmOscString, act: func(rp *refParser, _ byte) { rp.oscPutParam() }},
		{label: "payload byte", covers: nonSpecial,
			next: fsmOscString, act: func(rp *refParser, b byte) { rp.oscRaw = append(rp.oscRaw, b) }},
	}
}

// fsmOpaqueArms covers SOS/PM/APC; APC PUTS abort byte, SOS/PM not.
func fsmOpaqueArms(k opaqueKind) []fsmArm {
	nonC0 := func(b byte) bool { return !c0(b) && b != 0x18 && b != 0x1A && b != 0x1B && b != 0x07 && b != 0x9C }
	put := func(rp *refParser, b byte) { rp.emit(sequence{kind: seqOpaquePut, okind: k, b: b}) }
	// CAN/SUB: APC drops silently; SOS/PM keep the end+execute shape.
	abort := func(rp *refParser, b byte) {
		if k == opaqueApc {
			rp.emit(sequence{kind: seqExecute, b: b})
			return
		}
		rp.emit(sequence{kind: seqOpaqueEnd, okind: k})
		rp.emit(sequence{kind: seqExecute, b: b})
	}
	stay := map[opaqueKind]fsmState{opaqueSos: fsmSosString, opaquePm: fsmPmString, opaqueApc: fsmApcString}[k]
	// Order mirrors advance{Sos,Pm,Apc}String: 0x07 before C0-ignore.
	return []fsmArm{
		{label: "BEL → End", covers: func(b byte) bool { return b == 0x07 },
			next: fsmGround, act: func(rp *refParser, _ byte) {
				rp.emit(sequence{kind: seqOpaqueEnd, okind: k})
			}},
		{label: "abort CAN/SUB", covers: isCANorSUB,
			next: fsmGround, act: abort},
		{label: "ESC → End + Escape", covers: func(b byte) bool { return b == 0x1B },
			next: fsmEscape, act: func(rp *refParser, _ byte) {
				rp.emit(sequence{kind: seqOpaqueEnd, okind: k})
			}},
		{label: "ignore C0 (BEL handled above)", covers: func(b byte) bool { return c0(b) && b != 0x07 },
			next: stay, act: func(*refParser, byte) {}},
		{label: "8-bit ST → End + ground", covers: func(b byte) bool { return b == 0x9C },
			next: fsmGround, act: func(rp *refParser, _ byte) {
				rp.emit(sequence{kind: seqOpaqueEnd, okind: k})
			}},
		{label: "put >=0x20", covers: nonC0, next: stay, act: put},
	}
}

// csiFinal is the CSI 0x40..0x7E dispatch arm (actionCsiDispatch).
func csiFinal() fsmArm {
	return fsmArm{label: "final 0x40..0x7E", covers: func(b byte) bool { return b >= 0x40 && b <= 0x7E },
		next: fsmGround, act: func(rp *refParser, b byte) {
			if rp.slots >= 32 {
				rp.ignoring = true
			} else {
				rp.pushParam()
			}
			rp.emit(sequence{kind: seqCsi, params: rp.snapshotGroups(), inter: append([]byte(nil), rp.inter...), ignore: rp.ignoring, c: rune(b)})
		}}
}

// dcsFinal is the DCS 0x40..0x7E arm (actionHook: Hook + → passthrough).
func dcsFinal() fsmArm {
	return fsmArm{label: "final 0x40..0x7E → Hook", covers: func(b byte) bool { return b >= 0x40 && b <= 0x7E },
		next: fsmDcsPassthrough, act: func(rp *refParser, b byte) {
			if rp.slots >= 32 {
				rp.ignoring = true
			} else {
				rp.pushParam()
			}
			rp.emit(sequence{kind: seqDcsHook, params: rp.snapshotGroups(), inter: append([]byte(nil), rp.inter...), ignore: rp.ignoring, c: rune(b)})
		}}
}

// oscPayloadVerbatim mirrors the engine's free-text ';' exemption.
func (rp *refParser) oscPayloadVerbatim() bool {
	param := func(i int) string {
		r := rp.oscRanges[i]
		return string(rp.oscRaw[r[0]:r[1]])
	}
	switch len(rp.oscRanges) {
	case 1:
		p := param(0)
		return p == "0" || p == "2" || p == "7"
	case 2:
		return param(0) == "8" || (param(0) == "9" && param(1) != "4")
	case 3:
		return param(0) == "777" && param(1) == "notify"
	}
	return false
}

// oscPutParam records the range of one finished OSC parameter.
func (rp *refParser) oscPutParam() {
	if rp.oscPayloadVerbatim() {
		rp.oscRaw = append(rp.oscRaw, ';')
		return
	}
	rp.oscPushParam()
}

// oscPushParam records one finished OSC parameter.
func (rp *refParser) oscPushParam() {
	idx := len(rp.oscRaw)
	switch {
	case len(rp.oscRanges) == 0:
		rp.oscRanges = append(rp.oscRanges, [2]int{0, idx})
	case len(rp.oscRanges) >= 32:
		return
	default:
		rp.oscRanges = append(rp.oscRanges, [2]int{rp.oscRanges[len(rp.oscRanges)-1][1], idx})
	}
}

// oscEnd finalizes the trailing parameter and dispatches.
func (rp *refParser) oscEnd(bell bool) {
	rp.oscPushParam()
	params := make([][]byte, 0, len(rp.oscRanges))
	for _, r := range rp.oscRanges {
		params = append(params, append([]byte(nil), rp.oscRaw[r[0]:r[1]]...))
	}
	rp.emit(sequence{kind: seqOsc, oscParams: params, bell: bell})
	rp.oscRaw = nil
	rp.oscRanges = nil
}
