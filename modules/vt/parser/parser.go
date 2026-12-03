package parser

import "log/slog"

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

	// decodeBuf is reused ground-decode output; empty for pure-ASCII sessions.
	decodeBuf []rune
}

// New returns a parser in the ground state.
func New() *Parser { return &Parser{} }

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
		panic("parser: changeState called in ground state")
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
}

// warnOscReentry logs once; log not panic, terminal must not crash.
func (pr *Parser) warnOscReentry() {
	if pr.oscReentryWarned {
		return
	}
	pr.oscReentryWarned = true
	slog.Warn("crane: parser: Perform.OscDispatch re-entered Advance; nested chunk parsed in an isolated frame, nested dispatch got a private params slice")
}

// resetParams clears params, intermediates, ignoring; CSI/DCS entry + ESC.
func (pr *Parser) resetParams() {
	pr.intermediateIdx = 0
	pr.ignoring = false
	pr.param = 0
	pr.params.Clear()
}

// actionCsiDispatch finalizes and dispatches; param pushed before.
func (pr *Parser) actionCsiDispatch(p Perform, b byte) {
	if pr.params.IsFull() {
		pr.ignoring = true
	} else {
		pr.params.push(pr.param)
	}
	p.CsiDispatch(&pr.params, pr.intermediates(), pr.ignoring, rune(b))
	pr.state = stateGround
}

// actionHook finalizes DCS dispatch: push param, Hook, passthrough.
func (pr *Parser) actionHook(p Perform, b byte) {
	if pr.params.IsFull() {
		pr.ignoring = true
	} else {
		pr.params.push(pr.param)
	}
	p.Hook(&pr.params, pr.intermediates(), pr.ignoring, rune(b))
	pr.state = stateDcsPassthrough
}

// actionCollect stores an intermediate byte; full slot sets ignoring.
func (pr *Parser) actionCollect(b byte) {
	if pr.intermediateIdx == maxIntermediates {
		pr.ignoring = true
	} else {
		pr.intermediateBuf[pr.intermediateIdx] = b
		pr.intermediateIdx++
	}
}

// actionSubparam advances to the next subparameter (':' separator).
func (pr *Parser) actionSubparam() {
	if pr.params.IsFull() {
		pr.ignoring = true
	} else {
		pr.params.extend(pr.param)
		pr.param = 0
	}
}

// actionParam advances to the next top-level parameter (';' separator).
func (pr *Parser) actionParam() {
	if pr.params.IsFull() {
		pr.ignoring = true
	} else {
		pr.params.push(pr.param)
		pr.param = 0
	}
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
}

// actionOscPutParam records one OSC parameter span and advances the slot.
func (pr *Parser) actionOscPutParam() {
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
	pr.actionOscPutParam()
	pr.oscDispatch(p, b)
	pr.oscRaw.clear()
	pr.oscNumParams = 0
}

// oscAbort cancels the accumulator without dispatch (CAN/SUB drops).
func (pr *Parser) oscAbort() {
	pr.oscRaw.clear()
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
