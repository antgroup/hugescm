package parser

// Per-byte advance_* handlers plus run batchers; per-byte = truth.

// anywhere: CAN/SUB aborts to ground after execute; ESC fresh escape.
func (pr *Parser) anywhere(p Perform, b byte) {
	switch b {
	case 0x18, 0x1A:
		p.Execute(b)
		pr.endString()
		pr.state = stateGround
	case 0x1B:
		pr.resetParams()
		pr.endString()
		pr.state = stateEscape
	}
}

// advanceCsiEntry handles CSI entry (first byte after CSI '[').
func (pr *Parser) advanceCsiEntry(p Perform, b byte) {
	switch {
	case b <= 0x17, b == 0x19, b >= 0x1C && b <= 0x1F:
		p.Execute(b)
	case b >= 0x20 && b <= 0x2F:
		pr.actionCollect(b)
		pr.state = stateCsiIntermediate
	case b >= 0x30 && b <= 0x39:
		pr.actionParamnext(b)
		pr.state = stateCsiParam
	case b == 0x3A:
		pr.actionSubparam()
		pr.state = stateCsiParam
	case b == 0x3B:
		pr.actionParam()
		pr.state = stateCsiParam
	case b >= 0x3C && b <= 0x3F:
		pr.actionCollect(b)
		pr.state = stateCsiParam
	case b >= 0x40 && b <= 0x7E:
		pr.actionCsiDispatch(p, b)
	default:
		pr.anywhere(p, b)
	}
}

func (pr *Parser) advanceCsiIgnore(p Perform, b byte) {
	switch {
	case b <= 0x17, b == 0x19, b >= 0x1C && b <= 0x1F:
		p.Execute(b)
	case b >= 0x20 && b <= 0x3F:
		// ignore
	case b >= 0x40 && b <= 0x7E:
		pr.state = stateGround
	case b == 0x7F:
		// ignore
	default:
		pr.anywhere(p, b)
	}
}

func (pr *Parser) advanceCsiIntermediate(p Perform, b byte) {
	switch {
	case b <= 0x17, b == 0x19, b >= 0x1C && b <= 0x1F:
		p.Execute(b)
	case b >= 0x20 && b <= 0x2F:
		pr.actionCollect(b)
	case b >= 0x30 && b <= 0x3F:
		pr.state = stateCsiIgnore
	case b >= 0x40 && b <= 0x7E:
		pr.actionCsiDispatch(p, b)
	default:
		pr.anywhere(p, b)
	}
}

func (pr *Parser) advanceCsiParam(p Perform, b byte) {
	switch {
	case b <= 0x17, b == 0x19, b >= 0x1C && b <= 0x1F:
		p.Execute(b)
	case b >= 0x20 && b <= 0x2F:
		pr.actionCollect(b)
		pr.state = stateCsiIntermediate
	case b >= 0x30 && b <= 0x39:
		pr.actionParamnext(b)
	case b == 0x3A:
		pr.actionSubparam()
	case b == 0x3B:
		pr.actionParam()
	case b >= 0x3C && b <= 0x3F:
		pr.state = stateCsiIgnore
	case b >= 0x40 && b <= 0x7E:
		pr.actionCsiDispatch(p, b)
	case b == 0x7F:
		// ignore
	default:
		pr.anywhere(p, b)
	}
}

// advanceCsiFromEntry drives the CSI body after '[': entry byte, then the param run.
func (pr *Parser) advanceCsiFromEntry(p Perform, b []byte) int {
	if len(b) == 0 {
		return 0
	}
	// Fast common entries: final byte, or a param run led by a digit/separator.
	switch x := b[0]; {
	case x >= 0x40 && x <= 0x7E:
		pr.finalizeParam()
		pr.dispatchCSI(p, x)
		return 1
	case x >= 0x30 && x <= 0x39:
		return pr.advanceCsiSimpleParams(p, b)
	case x == 0x3A:
		pr.actionSubparam()
		pr.state = stateCsiParam
		return 1 + pr.advanceCsiParamRun(p, b[1:])
	case x == 0x3B:
		pr.actionParam()
		pr.state = stateCsiParam
		return 1 + pr.advanceCsiParamRun(p, b[1:])
	}
	pr.advanceCsiEntry(p, b[0])
	if pr.state != stateCsiParam {
		return 1
	}
	return 1 + pr.advanceCsiParamRun(p, b[1:])
}

// advanceCsiSimpleParams parses a digits-only CSI parameter run; entry follows resetParams.
func (pr *Parser) advanceCsiSimpleParams(p Perform, b []byte) int {
	n := len(b)
	params := &pr.params
	plen := 0
	param := uint32(0)
	hasDigits := false
	sep := pr.pendingSep
	i := 0
	for {
		if i >= n {
			if plen >= MaxParams {
				return pr.csiSimpleGeneric(p, b)
			}
			params.count = plen
			pr.param = uint16(param)
			pr.paramHasDigits = hasDigits
			pr.pendingSep = sep
			pr.state = stateCsiParam
			return n
		}
		c := b[i]
		if c >= '0' && c <= '9' {
			hasDigits = true
			param = uint32(c - '0')
			i++
			for {
				if i >= n {
					if plen >= MaxParams {
						return pr.csiSimpleGeneric(p, b)
					}
					params.count = plen
					pr.param = uint16(param)
					pr.paramHasDigits = hasDigits
					pr.pendingSep = sep
					pr.state = stateCsiParam
					return n
				}
				c = b[i]
				d := c - '0'
				if d > 9 {
					break
				}
				param = param*10 + uint32(d)
				if param > 0xFFFF {
					param = 0xFFFF
					i++
					for {
						if i >= n {
							if plen >= MaxParams {
								return pr.csiSimpleGeneric(p, b)
							}
							params.count = plen
							pr.param = uint16(param)
							pr.paramHasDigits = hasDigits
							pr.pendingSep = sep
							pr.state = stateCsiParam
							return n
						}
						if b[i]-'0' > 9 {
							break
						}
						i++
					}
					c = b[i]
					break
				}
				i++
			}
		}
		if c == ';' {
			// hasSubparams is false here: ':' leaves the loop before it can set the flag.
			// The masked slot is throwaway past MaxParams; the full-cap check below replays generically.
			params.params[plen&(MaxParams-1)] = uint16(param)
			plen++
			param = 0
			hasDigits = false
			sep = ';'
			i++
			continue
		}
		if plen >= MaxParams {
			return pr.csiSimpleGeneric(p, b)
		}
		if c >= 0x40 && c <= 0x7E {
			pr.param = uint16(param)
			pr.paramHasDigits = hasDigits
			params.params[plen] = uint16(param)
			params.count = plen + 1
			pr.dispatchCSI(p, c)
			return i + 1
		}
		params.count = plen
		pr.param = uint16(param)
		pr.paramHasDigits = hasDigits
		pr.pendingSep = sep
		pr.state = stateCsiParam
		return i + pr.advanceCsiParamRun(p, b[i:])
	}
}

// csiSimpleGeneric replays the run through the per-byte truth after a full-params overflow.
func (pr *Parser) csiSimpleGeneric(p Perform, b []byte) int {
	pr.params.Clear()
	pr.param = 0
	pr.paramHasDigits = false
	pr.pendingSep = 0
	pr.state = stateCsiEntry
	pr.advanceCsiEntry(p, b[0])
	if pr.state != stateCsiParam {
		return 1
	}
	return 1 + pr.advanceCsiParamRun(p, b[1:])
}

// advanceCsiParamRun batches digit runs to skip per-byte dispatch.
func (pr *Parser) advanceCsiParamRun(p Perform, b []byte) int {
	n := len(b)
	i := 0
	for i < n {
		x := b[i]
		if d := x - '0'; d <= 9 {
			if pr.params.IsFull() {
				pr.ignoring = true
				i++
				continue
			}
			param := uint32(pr.param)*10 + uint32(d)
			i++
			for i < n {
				e := b[i] - '0'
				if e > 9 {
					break
				}
				if param <= 0xFFFF {
					param = param*10 + uint32(e)
				}
				i++
			}
			if param > 0xFFFF {
				param = 0xFFFF
			}
			pr.param = uint16(param)
			pr.paramHasDigits = true
			continue
		}
		switch x {
		case ';':
			pr.actionParam()
			i++
		case ':':
			pr.actionSubparam()
			i++
		default:
			if x >= 0x40 && x <= 0x7E {
				pr.finalizeParam()
				pr.dispatchCSI(p, x)
				return i + 1
			}
			pr.advanceCsiParam(p, x)
			i++
			if pr.state != stateCsiParam {
				return i
			}
		}
	}
	return i
}

func (pr *Parser) advanceDcsEntry(p Perform, b byte) {
	switch {
	case b <= 0x17, b == 0x19, b >= 0x1C && b <= 0x1F:
		// DCS entry ignores C0 controls (unlike CSI entry, which executes them).
	case b >= 0x20 && b <= 0x2F:
		pr.actionCollect(b)
		pr.state = stateDcsIntermediate
	case b >= 0x30 && b <= 0x39:
		pr.actionParamnext(b)
		pr.state = stateDcsParam
	case b == 0x3A:
		pr.actionSubparam()
		pr.state = stateDcsParam
	case b == 0x3B:
		pr.actionParam()
		pr.state = stateDcsParam
	case b >= 0x3C && b <= 0x3F:
		pr.actionCollect(b)
		pr.state = stateDcsParam
	case b >= 0x40 && b <= 0x7E:
		pr.actionHook(p, b)
	case b == 0x7F:
		// ignore
	default:
		pr.anywhere(p, b)
	}
}

func (pr *Parser) advanceDcsIntermediate(p Perform, b byte) {
	switch {
	case b <= 0x17, b == 0x19, b >= 0x1C && b <= 0x1F:
		// ignore
	case b >= 0x20 && b <= 0x2F:
		pr.actionCollect(b)
	case b >= 0x30 && b <= 0x3F:
		pr.state = stateDcsIgnore
	case b >= 0x40 && b <= 0x7E:
		pr.actionHook(p, b)
	case b == 0x7F:
		// ignore
	default:
		pr.anywhere(p, b)
	}
}

func (pr *Parser) advanceDcsParam(p Perform, b byte) {
	switch {
	case b <= 0x17, b == 0x19, b >= 0x1C && b <= 0x1F:
		// ignore
	case b >= 0x20 && b <= 0x2F:
		pr.actionCollect(b)
		pr.state = stateDcsIntermediate
	case b >= 0x30 && b <= 0x39:
		pr.actionParamnext(b)
	case b == 0x3A:
		pr.actionSubparam()
	case b == 0x3B:
		pr.actionParam()
	case b >= 0x3C && b <= 0x3F:
		pr.state = stateDcsIgnore
	case b >= 0x40 && b <= 0x7E:
		pr.actionHook(p, b)
	case b == 0x7F:
		// ignore
	default:
		pr.anywhere(p, b)
	}
}

// advanceDcsPassthrough feeds Hook; ESC/CAN/SUB unhook. 0x20-0xFF is payload
// including raw 0x9C — the OSC-camp shape ghostty uses (RFC 0052 §2.5 decision;
// the vte 8-bit-ST divergence is closed).
func (pr *Parser) advanceDcsPassthrough(p Perform, b byte) {
	switch {
	case b <= 0x17, b == 0x19, b >= 0x1C && b <= 0x7E, b >= 0x80:
		pr.appendStringByte(b)
		p.Put(b)
	case b == 0x18, b == 0x1A:
		p.Unhook()
		p.Execute(b)
		pr.endString()
		pr.state = stateGround
	case b == 0x1B:
		p.Unhook()
		pr.resetParams()
		pr.endString()
		pr.state = stateEscape
	case b == 0x7F:
		// ignore
	default:
		// ignore
	}
}

// advanceEsc routes ESC + one byte: dispatch or CSI/DCS/OSC/SOS/PM/APC.
func (pr *Parser) advanceEsc(p Perform, b byte) {
	switch {
	case b <= 0x17, b == 0x19, b >= 0x1C && b <= 0x1F:
		p.Execute(b)
	case b >= 0x20 && b <= 0x2F:
		pr.actionCollect(b)
		pr.state = stateEscapeIntermediate
	case b >= 0x30 && b <= 0x4F:
		p.EscDispatch(pr.intermediates(), pr.ignoring, b)
		pr.state = stateGround
	case b == 0x50: // DCS introducer
		pr.resetParams()
		pr.beginString('P')
		pr.state = stateDcsEntry
	case b >= 0x51 && b <= 0x57:
		p.EscDispatch(pr.intermediates(), pr.ignoring, b)
		pr.state = stateGround
	case b == 0x58: // SOS introducer
		p.SosStart()
		pr.beginString('X')
		pr.state = stateSosString
	case b >= 0x59 && b <= 0x5A:
		p.EscDispatch(pr.intermediates(), pr.ignoring, b)
		pr.state = stateGround
	case b == 0x5B: // CSI introducer
		pr.resetParams()
		pr.state = stateCsiEntry
	case b == 0x5C:
		p.EscDispatch(pr.intermediates(), pr.ignoring, b)
		pr.state = stateGround
	case b == 0x5D: // OSC introducer; osc_end clears between sequences.
		pr.state = stateOscString
	case b == 0x5E: // PM introducer
		p.PmStart()
		pr.beginString('^')
		pr.state = statePmString
	case b == 0x5F: // APC introducer
		p.ApcStart()
		pr.beginString('_')
		pr.state = stateApcString
	case b >= 0x60 && b <= 0x7E:
		p.EscDispatch(pr.intermediates(), pr.ignoring, b)
		pr.state = stateGround
	case b == 0x18, b == 0x1A: // anywhere: abort to ground
		p.Execute(b)
		pr.state = stateGround
	case b == 0x1B:
		// ESC re-entry: stay in escape (explicit no-op).
	default:
		// no-op
	}
}

func (pr *Parser) advanceEscIntermediate(p Perform, b byte) {
	switch {
	case b <= 0x17, b == 0x19, b >= 0x1C && b <= 0x1F:
		p.Execute(b)
	case b >= 0x20 && b <= 0x2F:
		pr.actionCollect(b)
	case b >= 0x30 && b <= 0x7E:
		p.EscDispatch(pr.intermediates(), pr.ignoring, b)
		pr.state = stateGround
	case b == 0x7F:
		// ignore
	default:
		pr.anywhere(p, b)
	}
}

func (pr *Parser) advanceOscString(p Perform, b byte) {
	switch {
	case b <= 0x06, b >= 0x08 && b <= 0x17, b == 0x19, b >= 0x1C && b <= 0x1F:
		// ignore control bytes
	case b == 0x07:
		pr.oscEnd(p, b)
		pr.state = stateGround
	case b == 0x18, b == 0x1A:
		// CAN/SUB drops the half-written OSC, no dispatch; C0 executes.
		pr.oscAbort()
		p.Execute(b)
		pr.state = stateGround
	case b == 0x1B:
		pr.oscEnd(p, b)
		pr.resetParams()
		pr.state = stateEscape
	case b == 0x3B:
		pr.actionOscPutParam()
	default:
		pr.actionOscPut(b)
	}
}

// advanceOscStringRun appends the payload span via extendFromSlice.
func (pr *Parser) advanceOscStringRun(p Perform, b []byte) int {
	n := findOscBoundary(b)
	if n != 0 {
		pr.oscRaw.extendFromSlice(b[:n])
	}
	if n == len(b) {
		return n
	}
	pr.advanceOscString(p, b[n])
	return n + 1
}

type stringKind uint8

const (
	stringApc stringKind = iota
	stringSos
	stringPm
)

// advanceStringLike handles the APC/SOS/PM C0 and terminator rules shared by the three strings.
func (pr *Parser) advanceStringLike(p Perform, b byte, kind stringKind) {
	switch {
	case b == 0x07:
		pr.endStringKind(p, kind)
		pr.endString()
		pr.state = stateGround
	case b == 0x18, b == 0x1A:
		// CAN/SUB cancels: APC aborts without an end event; SOS/PM end normally; C0 executes.
		if kind == stringApc {
			p.ApcAbort()
		} else {
			pr.endStringKind(p, kind)
		}
		p.Execute(b)
		pr.endString()
		pr.state = stateGround
	case b == 0x1B:
		pr.endStringKind(p, kind)
		pr.endString()
		pr.state = stateEscape
	case b == 0x9C:
		// 8-bit ST terminates like the two-byte form (vte and ghostty agree).
		pr.endStringKind(p, kind)
		pr.endString()
		pr.state = stateGround
	case b >= 0x20:
		pr.appendStringByte(b)
		switch kind {
		case stringApc:
			p.ApcPut(b)
		case stringSos:
			p.SosPut(b)
		case stringPm:
			p.PmPut(b)
		}
	}
}

func (pr *Parser) endStringKind(p Perform, kind stringKind) {
	switch kind {
	case stringApc:
		p.ApcEnd()
	case stringSos:
		p.SosEnd()
	case stringPm:
		p.PmEnd()
	}
}

func (pr *Parser) advanceApcString(p Perform, b byte) { pr.advanceStringLike(p, b, stringApc) }

func (pr *Parser) advanceSosString(p Perform, b byte) { pr.advanceStringLike(p, b, stringSos) }

func (pr *Parser) advancePmString(p Perform, b byte) { pr.advanceStringLike(p, b, stringPm) }

// advanceStringRun batches one APC/SOS/PM payload run.
func (pr *Parser) advanceStringRun(p Perform, b []byte, kind stringKind) int {
	n := findStringC0(b)
	if n != 0 {
		pr.appendStringBytes(b[:n])
		switch kind {
		case stringApc:
			p.ApcPutSlice(b[:n])
		case stringSos:
			p.SosPutSlice(b[:n])
		case stringPm:
			p.PmPutSlice(b[:n])
		}
	}
	if n == len(b) {
		return n
	}
	pr.advanceStringLike(p, b[n], kind)
	return n + 1
}

func (pr *Parser) advanceApcStringRun(p Perform, b []byte) int {
	return pr.advanceStringRun(p, b, stringApc)
}

func (pr *Parser) advanceSosStringRun(p Perform, b []byte) int {
	return pr.advanceStringRun(p, b, stringSos)
}

func (pr *Parser) advancePmStringRun(p Perform, b []byte) int {
	return pr.advanceStringRun(p, b, stringPm)
}

// advanceDcsPassthroughRun batches a DCS passthrough run (sixel payloads).
func (pr *Parser) advanceDcsPassthroughRun(p Perform, b []byte) int {
	n := findDcsBoundary(b)
	if n != 0 {
		pr.appendStringBytes(b[:n])
		p.PutSlice(b[:n])
	}
	if n == len(b) {
		return n
	}
	pr.advanceDcsPassthrough(p, b[n])
	return n + 1
}
