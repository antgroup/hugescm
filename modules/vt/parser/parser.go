package parser

import (
	"bytes"
	"log/slog"
	"strconv"
)

// maxIntermediates caps intermediates; past it actionCollect ignores.
const maxIntermediates = 4

// state is the Williams parser state; zero value Ground starts fresh.
type state uint8

const (
	stateGround state = iota
	stateCsiEntry
	stateCsiIgnore
	stateCsiIntermediate
	stateCsiParam
	stateDcsEntry
	stateDcsIgnore
	stateDcsIntermediate
	stateDcsParam
	stateDcsPassthrough
	stateEscape
	stateEscapeIntermediate
	stateOscString
	stateSosString
	stateApcString
	statePmString
)

// oscRange records one OSC parameter's byte span into the OSC accumulator.
type oscRange struct {
	start, end int
}

// Parser is the Paul Williams state machine; callbacks go to a Perform.
type Parser struct {
	state           state
	intermediateBuf [maxIntermediates]byte
	intermediateIdx int
	params          Params
	param           uint16
	oscRaw          oscBuffer
	oscParams       [MaxOscParams]oscRange
	oscNumParams    int

	// oscParamBuf recycles the outer params slice; sub-slices alias oscRaw.
	oscParamBuf [][]byte

	// inOscDispatch arms the re-entry guard; oscReentryWarned is one-shot.
	inOscDispatch    bool
	oscReentryWarned bool

	ignoring       bool
	partialUTF8    [4]byte
	partialUTF8Len int

	// continuation bookkeeping: leading private markers in intermediateBuf and the
	// separator/digits of the current CSI parameter (not yet pushed).
	privateLen     int
	paramHasDigits bool
	pendingSep     byte

	// decodeBuf is reused ground-decode output; empty for pure-ASCII sessions.
	decodeBuf []rune

	// stringRaw reconstructs a pending DCS/SOS/PM/APC sequence; overflow means it cannot be
	// replayed within maxStringContinuationBytes.
	stringRaw      []byte
	stringOverflow bool
}

// New returns a parser in the ground state.
func New() *Parser { return &Parser{} }

// AtGround reports a clean parse boundary: no pending escape sequence and no partial UTF-8 codepoint.
func (pr *Parser) AtGround() bool { return pr.state == stateGround && pr.partialUTF8Len == 0 }

// maxContinuationBytes caps one reconstructed CSI/OSC sequence.
const maxContinuationBytes = 64 << 10

// maxStringContinuationBytes caps one reconstructed DCS/SOS/PM/APC sequence; the cap matches
// the OSC accumulator so a single full-size payload read can still cross a snapshot boundary.
const maxStringContinuationBytes = maxOscBytes

// Continuation returns bytes that put a fresh parser into the same pending state.
func (pr *Parser) Continuation() ([]byte, bool) {
	if pr.partialUTF8Len > 0 {
		out := make([]byte, pr.partialUTF8Len)
		copy(out, pr.partialUTF8[:pr.partialUTF8Len])
		return out, true
	}
	if pr.inStringState() {
		if pr.stringOverflow || len(pr.stringRaw) == 0 || len(pr.stringRaw) > maxStringContinuationBytes {
			return nil, false
		}
		out := make([]byte, len(pr.stringRaw))
		copy(out, pr.stringRaw)
		return out, true
	}
	switch pr.state {
	case stateGround:
		return nil, true
	case stateEscape:
		return []byte{0x1b}, true
	case stateEscapeIntermediate:
		out := []byte{0x1b}
		out = append(out, pr.intermediates()...)
		if pr.ignoring {
			out = append(out, ' ') // one more intermediate reproduces the overflow latch
		}
		return out, true
	case stateCsiEntry:
		if pr.ignoring {
			return nil, false
		}
		out := []byte{0x1b, '['}
		out = append(out, pr.intermediates()...)
		return out, true
	case stateCsiParam:
		if pr.ignoring {
			return nil, false
		}
		out := []byte{0x1b, '['}
		out = append(out, pr.intermediates()...)
		out = pr.params.appendTo(out)
		return pr.appendCurrentParam(out), true
	case stateCsiIntermediate:
		if pr.ignoring {
			return nil, false
		}
		out := []byte{0x1b, '['}
		out = append(out, pr.intermediates()[:pr.privateLen]...)
		out = pr.params.appendTo(out)
		out = pr.appendCurrentParam(out)
		out = append(out, pr.intermediates()[pr.privateLen:]...)
		return out, true
	case stateOscString:
		if pr.oscRaw.len() > maxContinuationBytes {
			return nil, false
		}
		out := []byte{0x1b, ']'}
		last := 0
		for i := range pr.oscNumParams {
			if i != 0 {
				out = append(out, ';')
			}
			r := pr.oscParams[i]
			out = append(out, pr.oscRaw.slice(r.start, r.end)...)
			last = r.end
		}
		if last < pr.oscRaw.len() {
			if pr.oscNumParams != 0 {
				out = append(out, ';')
			}
			out = append(out, pr.oscRaw.slice(last, pr.oscRaw.len())...)
		} else if pr.oscNumParams != 0 {
			// Every completed OSC parameter was terminated by ';'; the pending one may be empty.
			out = append(out, ';')
		}
		if len(out) > maxContinuationBytes {
			return nil, false
		}
		return out, true
	default:
		return nil, false
	}
}

// inStringState reports a DCS/SOS/PM/APC sequence still open.
func (pr *Parser) inStringState() bool {
	switch pr.state {
	case stateDcsEntry, stateDcsIgnore, stateDcsIntermediate, stateDcsParam, stateDcsPassthrough,
		stateSosString, statePmString, stateApcString:
		return true
	default:
		return false
	}
}

// collectingString reports states whose syntax bytes are appended in changeState.
func (pr *Parser) collectingString() bool {
	switch pr.state {
	case stateDcsEntry, stateDcsIgnore, stateDcsIntermediate, stateDcsParam:
		return true
	default:
		return false
	}
}

// beginString starts one raw reconstruction from its ESC introducer.
func (pr *Parser) beginString(kind byte) {
	pr.stringRaw = append(pr.stringRaw[:0], 0x1b, kind)
	pr.stringOverflow = false
}

// appendStringByte appends one sequence byte unless the reconstruction cap was hit.
func (pr *Parser) appendStringByte(b byte) {
	pr.appendStringBytes([]byte{b})
}

func (pr *Parser) appendStringBytes(b []byte) {
	if pr.stringOverflow || len(b) == 0 {
		return
	}
	if len(pr.stringRaw)+len(b) > maxStringContinuationBytes {
		pr.stringOverflow = true
		return
	}
	pr.stringRaw = append(pr.stringRaw, b...)
}

// endString drops the reconstruction when the sequence terminates or aborts.
func (pr *Parser) endString() {
	pr.stringRaw = nil
	pr.stringOverflow = false
}

// appendCurrentParam renders the not-yet-pushed CSI parameter and its separator.
func (pr *Parser) appendCurrentParam(dst []byte) []byte {
	if !pr.params.IsEmpty() {
		sep := pr.pendingSep
		if sep == 0 {
			sep = ';'
		}
		if pr.paramHasDigits || pr.pendingSep != 0 {
			dst = append(dst, sep)
		}
	}
	if pr.paramHasDigits {
		dst = strconv.AppendUint(dst, uint64(pr.param), 10)
	}
	return dst
}

// Advance runs bytes through the machine; OscDispatch must not re-enter.
func (pr *Parser) Advance(p Perform, bytes []byte) {
	i := 0

	// Re-entry: isolate the parse frame; defer restores the outer state.
	if pr.inOscDispatch {
		frame := pr.stashFrame()
		pr.enterNestedFrame()
		defer pr.restoreFrame(frame)
		pr.warnOscReentry()
	}

	// Handle partial codepoints from a previous Advance call.
	if pr.partialUTF8Len != 0 {
		i += pr.advancePartialUTF8(p, bytes)
	}

	for i != len(bytes) {
		switch pr.state {
		case stateGround:
			i += pr.advanceGround(p, bytes[i:])
		case stateCsiParam:
			i += pr.advanceCsiParamRun(p, bytes[i:])
		case stateOscString:
			i += pr.advanceOscStringRun(p, bytes[i:])
		case stateApcString:
			i += pr.advanceApcStringRun(p, bytes[i:])
		case stateSosString:
			i += pr.advanceSosStringRun(p, bytes[i:])
		case statePmString:
			i += pr.advancePmStringRun(p, bytes[i:])
		case stateDcsPassthrough:
			i += pr.advanceDcsPassthroughRun(p, bytes[i:])
		default:
			// Inlining gives worse codegen; keep per-byte path in changeState.
			pr.changeState(p, bytes[i])
			i++
		}
	}
}

// changeState dispatches one byte to the current state's per-byte handler.
func (pr *Parser) changeState(p Perform, b byte) {
	if pr.collectingString() {
		pr.appendStringByte(b)
	}
	switch pr.state {
	case stateCsiEntry:
		pr.advanceCsiEntry(p, b)
	case stateCsiIgnore:
		pr.advanceCsiIgnore(p, b)
	case stateCsiIntermediate:
		pr.advanceCsiIntermediate(p, b)
	case stateCsiParam:
		pr.advanceCsiParam(p, b)
	case stateDcsEntry:
		pr.advanceDcsEntry(p, b)
	case stateDcsIgnore:
		pr.anywhere(p, b)
	case stateDcsIntermediate:
		pr.advanceDcsIntermediate(p, b)
	case stateDcsParam:
		pr.advanceDcsParam(p, b)
	case stateDcsPassthrough:
		pr.advanceDcsPassthrough(p, b)
	case stateEscape:
		pr.advanceEsc(p, b)
	case stateEscapeIntermediate:
		pr.advanceEscIntermediate(p, b)
	case stateOscString:
		pr.advanceOscString(p, b)
	case stateSosString:
		pr.advanceSosString(p, b)
	case stateApcString:
		pr.advanceApcString(p, b)
	case statePmString:
		pr.advancePmString(p, b)
	case stateGround:
		slog.Warn("serow: parser: changeState called in ground state; byte dropped")
	}
}

// intermediates returns the collected bytes for the current sequence.
func (pr *Parser) intermediates() []byte { return pr.intermediateBuf[:pr.intermediateIdx] }

// reentryFrame snapshots parse state across a re-entrant Advance.
type reentryFrame struct {
	state           state
	intermediateBuf [maxIntermediates]byte
	intermediateIdx int
	params          Params
	param           uint16
	oscRaw          oscBuffer
	oscParams       [MaxOscParams]oscRange
	oscNumParams    int
	ignoring        bool
	partialUTF8     [4]byte
	partialUTF8Len  int
	privateLen      int
	paramHasDigits  bool
	pendingSep      byte
	stringRaw       []byte
	stringOverflow  bool
}

func (pr *Parser) stashFrame() reentryFrame {
	return reentryFrame{
		state:           pr.state,
		intermediateBuf: pr.intermediateBuf,
		intermediateIdx: pr.intermediateIdx,
		params:          pr.params,
		param:           pr.param,
		oscRaw:          pr.oscRaw,
		oscParams:       pr.oscParams,
		oscNumParams:    pr.oscNumParams,
		ignoring:        pr.ignoring,
		partialUTF8:     pr.partialUTF8,
		partialUTF8Len:  pr.partialUTF8Len,
		privateLen:      pr.privateLen,
		paramHasDigits:  pr.paramHasDigits,
		pendingSep:      pr.pendingSep,
		stringRaw:       pr.stringRaw,
		stringOverflow:  pr.stringOverflow,
	}
}

// enterNestedFrame resets live state to a fresh stream and accumulator.
func (pr *Parser) enterNestedFrame() {
	pr.state = stateGround
	pr.ignoring = false
	pr.param = 0
	pr.params.Clear()
	pr.intermediateIdx = 0
	pr.oscRaw = oscBuffer{}
	pr.oscNumParams = 0
	pr.partialUTF8Len = 0
	pr.privateLen = 0
	pr.paramHasDigits = false
	pr.pendingSep = 0
	pr.stringRaw = nil
	pr.stringOverflow = false
}

func (pr *Parser) restoreFrame(f reentryFrame) {
	pr.state = f.state
	pr.intermediateBuf = f.intermediateBuf
	pr.intermediateIdx = f.intermediateIdx
	pr.params = f.params
	pr.param = f.param
	pr.oscRaw = f.oscRaw
	pr.oscParams = f.oscParams
	pr.oscNumParams = f.oscNumParams
	pr.ignoring = f.ignoring
	pr.partialUTF8 = f.partialUTF8
	pr.partialUTF8Len = f.partialUTF8Len
	pr.privateLen = f.privateLen
	pr.paramHasDigits = f.paramHasDigits
	pr.pendingSep = f.pendingSep
	pr.stringRaw = f.stringRaw
	pr.stringOverflow = f.stringOverflow
}

// warnOscReentry logs once; log not panic, terminal must not crash.
func (pr *Parser) warnOscReentry() {
	if pr.oscReentryWarned {
		return
	}
	pr.oscReentryWarned = true
	slog.Warn("serow: parser: Perform.OscDispatch re-entered Advance; nested chunk parsed in an isolated frame, nested dispatch got a private params slice")
}

// resetParams clears params, intermediates, ignoring; CSI/DCS entry + ESC.
func (pr *Parser) resetParams() {
	pr.intermediateIdx = 0
	pr.ignoring = false
	pr.param = 0
	pr.params.Clear()
	pr.privateLen = 0
	pr.paramHasDigits = false
	pr.pendingSep = 0
}

// actionCsiDispatch finalizes and dispatches; param pushed before.
func (pr *Parser) actionCsiDispatch(p Perform, b byte) {
	pr.finalizeParam()
	pr.dispatchCSI(p, b)
}

func (pr *Parser) dispatchCSI(p Perform, b byte) {
	p.CsiDispatch(&pr.params, pr.intermediates(), pr.ignoring, rune(b))
	pr.state = stateGround
}

// actionHook finalizes DCS dispatch: push param, Hook, passthrough.
func (pr *Parser) actionHook(p Perform, b byte) {
	pr.finalizeParam()
	p.Hook(&pr.params, pr.intermediates(), pr.ignoring, rune(b))
	pr.state = stateDcsPassthrough
}

// finalizeParam pushes the pending parameter unless the table is full.
func (pr *Parser) finalizeParam() {
	if pr.params.IsFull() {
		pr.ignoring = true
	} else {
		pr.params.push(pr.param)
	}
}

// actionCollect stores an intermediate byte; full slot sets ignoring.
func (pr *Parser) actionCollect(b byte) {
	if pr.intermediateIdx == maxIntermediates {
		pr.ignoring = true
		return
	}
	if pr.intermediateIdx == pr.privateLen && (pr.state == stateCsiEntry || pr.state == stateCsiParam) && b >= 0x3C && b <= 0x3F {
		pr.privateLen++
	}
	pr.intermediateBuf[pr.intermediateIdx] = b
	pr.intermediateIdx++
}

// actionSubparam advances to the next subparameter (':' separator).
func (pr *Parser) actionSubparam() {
	if pr.params.IsFull() {
		pr.ignoring = true
		return
	}
	pr.params.extend(pr.param)
	pr.param = 0
	pr.paramHasDigits = false
	pr.pendingSep = ':'
}

// actionParam advances to the next top-level parameter (';' separator).
func (pr *Parser) actionParam() {
	if pr.params.IsFull() {
		pr.ignoring = true
		return
	}
	pr.params.push(pr.param)
	pr.param = 0
	pr.paramHasDigits = false
	pr.pendingSep = ';'
}

// actionParamnext keeps accumulating digits into the current parameter.
func (pr *Parser) actionParamnext(b byte) {
	if pr.params.IsFull() {
		pr.ignoring = true
		return
	}
	if pr.param == 0xFFFF {
		return
	}
	p := min(uint32(pr.param)*10+uint32(b-'0'), 0xFFFF)
	pr.param = uint16(p)
	pr.paramHasDigits = true
}

// actionOscPutParam splits at an OSC ';' unless the payload family keeps semicolons verbatim.
func (pr *Parser) actionOscPutParam() {
	if pr.oscPayloadVerbatim() {
		pr.oscRaw.push(';')
		return
	}
	pr.pushOscParam()
}

// oscPayloadVerbatim reports whether a ';' belongs to the last param instead of splitting (rio/ghostty free-text families).
func (pr *Parser) oscPayloadVerbatim() bool {
	param := func(i int) []byte {
		r := pr.oscParams[i]
		return pr.oscRaw.slice(r.start, r.end)
	}
	switch pr.oscNumParams {
	case 1:
		p := param(0)
		return bytes.Equal(p, []byte("0")) || bytes.Equal(p, []byte("2")) || bytes.Equal(p, []byte("7"))
	case 2:
		return bytes.Equal(param(0), []byte("8")) ||
			(bytes.Equal(param(0), []byte("9")) && !bytes.Equal(param(1), []byte("4")))
	case 3:
		return bytes.Equal(param(0), []byte("777")) && bytes.Equal(param(1), []byte("notify"))
	}
	return false
}

// pushOscParam records one OSC parameter span and advances the slot.
func (pr *Parser) pushOscParam() {
	idx := pr.oscRaw.len()
	paramIdx := pr.oscNumParams
	switch {
	case paramIdx == 0:
		pr.oscParams[paramIdx] = oscRange{0, idx}
	case paramIdx >= MaxOscParams:
		return
	default:
		// Start where the previous parameter ended.
		pr.oscParams[paramIdx] = oscRange{pr.oscParams[paramIdx-1].end, idx}
	}
	pr.oscNumParams++
}

// actionOscPut appends a payload byte to the OSC accumulator.
func (pr *Parser) actionOscPut(b byte) { pr.oscRaw.push(b) }

// oscEnd finalizes trailing param, dispatches; b is the terminator.
func (pr *Parser) oscEnd(p Perform, b byte) {
	pr.pushOscParam()
	pr.oscDispatch(p, b)
	if pr.oscRaw.clear() && !pr.inOscDispatch {
		clear(pr.oscParamBuf)
	}
	pr.oscNumParams = 0
}

// oscAbort cancels the accumulator without dispatch (CAN/SUB drops).
func (pr *Parser) oscAbort() {
	if pr.oscRaw.clear() && !pr.inOscDispatch {
		clear(pr.oscParamBuf)
	}
	pr.oscNumParams = 0
}

// oscDispatch: sliced params alias buf (copy); truncated dropped.
func (pr *Parser) oscDispatch(p Perform, b byte) {
	if pr.oscRaw.truncated {
		return
	}
	if pr.inOscDispatch {
		// Nested dispatch: fresh privately-copied params, outer buf untouched.
		params := make([][]byte, 0, pr.oscNumParams)
		for i := 0; i < pr.oscNumParams; i++ {
			r := pr.oscParams[i]
			params = append(params, pr.oscRaw.copyRange(r.start, r.end))
		}
		p.OscDispatch(params, b == 0x07)
		return
	}
	pr.inOscDispatch = true
	params := pr.oscParamBuf[:0]
	for i := 0; i < pr.oscNumParams; i++ {
		r := pr.oscParams[i]
		params = append(params, pr.oscRaw.slice(r.start, r.end))
	}
	pr.oscParamBuf = params
	p.OscDispatch(params, b == 0x07)
	pr.inOscDispatch = false
}

// satMulU16 multiplies with 0xFFFF saturation (u16::saturating_mul).
func satMulU16(a, b uint16) uint16 {
	r := uint32(a) * uint32(b)
	if r > 0xFFFF {
		return 0xFFFF
	}
	return uint16(r)
}

// satAddU16 adds with 0xFFFF saturation (u16::saturating_add).
func satAddU16(a, b uint16) uint16 {
	r := uint32(a) + uint32(b)
	if r > 0xFFFF {
		return 0xFFFF
	}
	return uint16(r)
}
