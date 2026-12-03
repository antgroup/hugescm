package parser

import (
	"fmt"
	"math/rand"
	"testing"
	"unsafe"
)

// Differential: single-pass advanceGround vs retired two-pass reference.

// refEv is one recorded callback; payloads copied (views die with call).
type refEv struct {
	kind   string
	r      rune
	s      string
	cps    []rune
	b      byte
	bs     []byte
	bell   bool
	ignore bool
	params [][]uint16
}

// refRecorder implements Perform, recording every callback with copies.
type refRecorder struct{ evs []refEv }

func (rec *refRecorder) Print(c rune)      { rec.evs = append(rec.evs, refEv{kind: "print", r: c}) }
func (rec *refRecorder) PrintStr(s string) { rec.evs = append(rec.evs, refEv{kind: "printstr", s: s}) }
func (rec *refRecorder) PrintCodepoints(cps []rune) {
	rec.evs = append(rec.evs, refEv{kind: "printcps", cps: append([]rune(nil), cps...)})
}
func (rec *refRecorder) Execute(b byte) { rec.evs = append(rec.evs, refEv{kind: "exec", b: b}) }
func (rec *refRecorder) Hook(_ *Params, is []byte, ignore bool, action rune) {
	ev := refEv{kind: "hook", ignore: ignore, b: byte(action), bs: append([]byte(nil), is...)}
	rec.evs = append(rec.evs, ev)
}
func (rec *refRecorder) Put(b byte) { rec.evs = append(rec.evs, refEv{kind: "put", b: b}) }
func (rec *refRecorder) PutSlice(bs []byte) {
	rec.evs = append(rec.evs, refEv{kind: "putslice", bs: append([]byte(nil), bs...)})
}
func (rec *refRecorder) Unhook() { rec.evs = append(rec.evs, refEv{kind: "unhook"}) }
func (rec *refRecorder) OscDispatch(ps [][]byte, bell bool) {
	ev := refEv{kind: "osc", bell: bell}
	for _, x := range ps {
		ev.bs = append(ev.bs, 0xFE)
		ev.bs = append(ev.bs, append([]byte(nil), x...)...)
	}
	rec.evs = append(rec.evs, ev)
}
func (rec *refRecorder) CsiDispatch(ps *Params, is []byte, ignore bool, action rune) {
	ev := refEv{kind: "csi", ignore: ignore, b: byte(action), bs: append([]byte(nil), is...)}
	for _, g := range ps.Groups() {
		ev.params = append(ev.params, append([]uint16(nil), g...))
	}
	rec.evs = append(rec.evs, ev)
}
func (rec *refRecorder) EscDispatch(is []byte, ignore bool, b byte) {
	rec.evs = append(rec.evs, refEv{kind: "esc", ignore: ignore, b: b, bs: append([]byte(nil), is...)})
}
func (rec *refRecorder) SosStart()     { rec.evs = append(rec.evs, refEv{kind: "sosstart"}) }
func (rec *refRecorder) SosPut(b byte) { rec.evs = append(rec.evs, refEv{kind: "put", b: b}) }
func (rec *refRecorder) SosPutSlice(bs []byte) {
	rec.evs = append(rec.evs, refEv{kind: "putslice", bs: append([]byte(nil), bs...)})
}
func (rec *refRecorder) SosEnd()      { rec.evs = append(rec.evs, refEv{kind: "end"}) }
func (rec *refRecorder) PmStart()     { rec.evs = append(rec.evs, refEv{kind: "pmstart"}) }
func (rec *refRecorder) PmPut(b byte) { rec.evs = append(rec.evs, refEv{kind: "put", b: b}) }
func (rec *refRecorder) PmPutSlice(bs []byte) {
	rec.evs = append(rec.evs, refEv{kind: "putslice", bs: append([]byte(nil), bs...)})
}
func (rec *refRecorder) PmEnd()        { rec.evs = append(rec.evs, refEv{kind: "end"}) }
func (rec *refRecorder) ApcStart()     { rec.evs = append(rec.evs, refEv{kind: "apcstart"}) }
func (rec *refRecorder) ApcPut(b byte) { rec.evs = append(rec.evs, refEv{kind: "put", b: b}) }
func (rec *refRecorder) ApcPutSlice(bs []byte) {
	rec.evs = append(rec.evs, refEv{kind: "putslice", bs: append([]byte(nil), bs...)})
}
func (rec *refRecorder) ApcEnd()   { rec.evs = append(rec.evs, refEv{kind: "end"}) }
func (rec *refRecorder) ApcAbort() { rec.evs = append(rec.evs, refEv{kind: "apcabort"}) }

// advanceGroundRef: retired two-pass impl, kept verbatim for parity.
func (pr *Parser) advanceGroundRef(p Perform, bytes []byte) int {
	numBytes := len(bytes)
	plainChars := numBytes
	if idx := bytesIndexByteEsc(bytes); idx >= 0 {
		plainChars = idx
	}

	if plainChars == 0 {
		pr.state = stateEscape
		pr.resetParams()
		return 1
	}

	hasTrailingEsc := plainChars < numBytes
	prefix := bytes[:plainChars]

	processLen := plainChars
	if !hasTrailingEsc {
		processLen = trimValidPartialUTF8(prefix)
	}

	pr.groundDispatchRef(p, prefix[:processLen])

	if processLen < plainChars {
		partial := prefix[processLen:]
		dstStart := pr.partialUTF8Len
		dstEnd := dstStart + len(partial)
		copy(pr.partialUTF8[dstStart:dstEnd], partial)
		pr.partialUTF8Len = dstEnd
		return numBytes
	}

	if hasTrailingEsc {
		pr.state = stateEscape
		pr.resetParams()
		return plainChars + 1
	}
	return numBytes
}

// groundDispatchRef is the retired per-run dispatcher, verbatim.
func (pr *Parser) groundDispatchRef(p Perform, bytes []byte) {
	i := 0
	for i < len(bytes) {
		b := bytes[i]

		if b >= 0x20 && b <= 0x7E {
			end := i + findNonPrintable(bytes[i:])
			if end < len(bytes) && bytes[end] >= 0xC2 {
				if end-1 > i {
					p.PrintStr(unsafe.String(&bytes[i], end-1-i))
				}
				i = pr.decodeMultibyteRunRef(p, bytes, end-1)
				continue
			}
			p.PrintStr(unsafe.String(&bytes[i], end-i))
			i = end
		} else if b < 0x80 {
			p.Execute(b)
			i++
		} else if b <= 0x9F {
			p.Execute(b)
			i++
		} else {
			i = pr.decodeMultibyteRunRef(p, bytes, i)
		}
	}
}

// decodeMultibyteRunRef is the retired chunk-bounded decode, verbatim.
func (pr *Parser) decodeMultibyteRunRef(p Perform, bytes []byte, start int) int {
	end := min(start+decodeChunk, len(bytes))
	if end < len(bytes) {
		probe := end
		for end > start && (bytes[end]&0xC0) == 0x80 {
			end--
		}
		if end == start {
			end = probe
		}
	}
	pr.decodeCodepoints(bytes[start:end])
	dispatchCodepoints(p, pr.decodeBuf)
	return end
}

// groundDrive replays the Advance state loop with ground handler injected.
func groundDrive(pr *Parser, p Perform, bytes []byte, ground func(*Parser, Perform, []byte) int) {
	i := 0
	if pr.partialUTF8Len != 0 {
		i += pr.advancePartialUTF8(p, bytes)
	}
	for i != len(bytes) {
		switch pr.state {
		case stateGround:
			i += ground(pr, p, bytes[i:])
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
			pr.changeState(p, bytes[i])
			i++
		}
	}
}

// groundStateSnapshot captures dispatch-relevant state for diff reports.
func groundStateSnapshot(pr *Parser) string {
	return fmt.Sprintf("state=%d stash=%d % x", pr.state, pr.partialUTF8Len, pr.partialUTF8[:pr.partialUTF8Len])
}

// TestGroundRefDifferential compares both paths on streams + shapes.
func TestGroundRefDifferential(t *testing.T) {
	fixed := [][]byte{
		{0x20, 0x1B},
		{0x1B},
		{0xE4, 0xB8},
		{0xE4, 0xB8, 0x1B},
		{0xE4, 0xB8, 0xAD, 0x1B, 'x'},
		{'a', 0xE4, 0xB8, 0xAD, 'b'},
		{'1', 0xEF, 0xB8, 0x8F, 0x20, 0xE2, 0x83, 0xA3},
		{0xC0, 0x80, 0x1B},
		{0xF5, 'a', 0x1B},
		{0x7F, 0x9C, 0xE3, 0x81, 0x82},
		{0xE3, 0x81, 0x81, 0x82},
		{0x20, 0xE4, 0xB8, 0xAD, 0x1B, 0x5B, 0x33, 0x31, 0x6D},
		// Back-to-back CSIs in one chunk: the fusion must match return-per-CSI.
		{0x1B, '[', '3', '1', 'm', 0x1B, '[', '0', 'm', 'x'},
		{0x1B, '[', '3', '8', ';', '2', ';', '1', ';', '2', ';', '3', 'm', 'A', 0x1B, '[', '4', '8', ';', '5', ';', '2', '0', '0', 'm', 'B'},
		{0x1B, '[', '3', '1', 0x18, 0x1B, '[', '3', '2', 'm'},
		{0x1B, '[', '?', '2', '5', 'l', 0x1B, '[', '?', '2', '5', 'h', 'x'},
	}
	for _, stream := range fixed {
		for _, chunk := range []int{1, 2, len(stream)} {
			diffGround(t, stream, chunk)
		}
	}

	// Oversized no-ESC runs exercise the 4096 backoff and probe fallback.
	mb := make([]byte, 0, 6000)
	for len(mb) < 4995 {
		mb = append(mb, 0xE4, 0xB8, 0xAD)
	}
	mb = append(mb, 0xF0, 0x9F, 0x98)
	for _, chunk := range []int{len(mb), 4096, 999} {
		diffGround(t, mb, chunk)
	}

	rng := rand.New(rand.NewSource(20261030))
	alphabet := make([]byte, 0, 96)
	for b := byte(0x20); b < 0x7F; b++ {
		alphabet = append(alphabet, b, b)
	}
	alphabet = append(alphabet, 0x1B, 0x1B, 0x1B)
	alphabet = append(alphabet, []byte{0x09, 0x0A, 0x0D, 0x07, 0x18, 0x1A, 0x7F}...)
	for b := byte(0x80); b <= 0xBF; b++ {
		alphabet = append(alphabet, b)
	}
	alphabet = append(alphabet, []byte{0xC0, 0xC1, 0xC2, 0xC3, 0xE0, 0xE4, 0xED, 0xF0, 0xF4, 0xF5, 0xFF}...)
	for range 400 {
		stream := make([]byte, 1+rng.Intn(200))
		for k := range stream {
			stream[k] = alphabet[rng.Intn(len(alphabet))]
		}
		switch rng.Intn(6) {
		case 0:
			stream = append(stream, 0xE4, 0xB8, 0xAD)
		case 1:
			stream = append(stream, 0xE4, 0xB8)
		case 2:
			stream = append(stream, 0xF0, 0x9F, 0x98, 0x80)
		case 3:
			stream = append(stream, 0xF0, 0x9F)
		case 4:
			stream = append(stream, 0xEF, 0xB8, 0x8F)
		}
		chunks := []int{len(stream)}
		switch rng.Intn(3) {
		case 0:
			chunks = []int{2}
		case 1:
			chunks = []int{1}
		case 2:
			chunks = []int{3 + rng.Intn(len(stream))}
		}
		for _, chunk := range chunks {
			diffGround(t, stream, chunk)
		}
	}
}

// diffGround runs one stream through both parsers and fails on divergence.
func diffGround(t *testing.T, stream []byte, chunk int) {
	t.Helper()
	newRec, refRec := &refRecorder{}, &refRecorder{}
	newPr, refPr := New(), New()
	for lo := 0; lo < len(stream); lo += chunk {
		hi := min(lo+chunk, len(stream))
		groundDrive(newPr, newRec, stream[lo:hi], (*Parser).advanceGround)
		groundDrive(refPr, refRec, stream[lo:hi], (*Parser).advanceGroundRef)
	}
	if snap := groundStateSnapshot(newPr); snap != groundStateSnapshot(refPr) {
		t.Fatalf("state divergence: input %q chunk %d\n new %s\n ref %s", stream, chunk, snap, groundStateSnapshot(refPr))
	}
	if len(newRec.evs) != len(refRec.evs) {
		t.Fatalf("trace length %d != %d: input %q chunk %d\n new: %s\n ref: %s",
			len(newRec.evs), len(refRec.evs), stream, chunk, fmtTraces(newRec.evs), fmtTraces(refRec.evs))
	}
	for k := range newRec.evs {
		if !evEqual(newRec.evs[k], refRec.evs[k]) {
			t.Fatalf("event #%d diverges: input %q chunk %d\n new: %s\n ref: %s",
				k, stream, chunk, fmtEv(newRec.evs[k]), fmtEv(refRec.evs[k]))
		}
	}
}

func evEqual(a, b refEv) bool {
	if a.kind != b.kind || a.r != b.r || a.s != b.s || a.b != b.b || a.bell != b.bell || a.ignore != b.ignore {
		return false
	}
	if string(a.cps) != string(b.cps) {
		return false
	}
	if len(a.cps) != len(b.cps) {
		return false
	}
	for i := range a.cps {
		if a.cps[i] != b.cps[i] {
			return false
		}
	}
	if len(a.bs) != len(b.bs) {
		return false
	}
	for i := range a.bs {
		if a.bs[i] != b.bs[i] {
			return false
		}
	}
	if len(a.params) != len(b.params) {
		return false
	}
	for i := range a.params {
		if len(a.params[i]) != len(b.params[i]) {
			return false
		}
		for j := range a.params[i] {
			if a.params[i][j] != b.params[i][j] {
				return false
			}
		}
	}
	return true
}

func fmtTraces(events []refEv) string {
	out := ""
	for i := range events {
		if i > 0 {
			out += ", "
		}
		out += fmtEv(events[i])
	}
	return out
}

func fmtEv(e refEv) string {
	switch e.kind {
	case "printstr":
		return fmt.Sprintf("PrintStr(%q)", e.s)
	case "printcps":
		return fmt.Sprintf("PrintCodepoints(%q)", string(e.cps))
	case "print":
		return fmt.Sprintf("Print(%q)", e.r)
	case "exec":
		return fmt.Sprintf("Execute(%#02x)", e.b)
	case "csi":
		return fmt.Sprintf("CsiDispatch(params=%v inter=% x ignore=%v final=%q)", e.params, e.bs, e.ignore, e.b)
	case "esc":
		return fmt.Sprintf("EscDispatch(inter=% x ignore=%v b=%#02x)", e.bs, e.ignore, e.b)
	case "osc":
		return fmt.Sprintf("OscDispatch(% x bell=%v)", e.bs, e.bell)
	case "hook":
		return fmt.Sprintf("Hook(params-n/a inter=% x ignore=%v action=%q)", e.bs, e.ignore, e.b)
	default:
		return fmt.Sprintf("%s(b=%#02x bs=% x)", e.kind, e.b, e.bs)
	}
}
