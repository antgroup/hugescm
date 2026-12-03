package parser

import (
	"bytes"
	"fmt"
	"strings"
	"testing"
)

// The reference parser's inline tests, translated table-driven; they are the ground truth for the Williams state machine, and the random-splits-vs-whole equivalence discipline guards the batched run paths against the per-byte path.

// opaqueKind tags the SOS/PM/APC opaque-string event variants.
type opaqueKind uint8

const (
	opaqueSos opaqueKind = iota
	opaquePm
	opaqueApc
)

// seqKind tags the recorded event variants — one per Perform callback.
type seqKind uint8

const (
	seqOsc seqKind = iota
	seqCsi
	seqEsc
	seqDcsHook
	seqDcsPut
	seqPrint
	seqExecute
	seqOpaqueStart
	seqOpaquePut
	seqOpaqueEnd
	seqDcsUnhook
)

// sequence is the test Dispatcher's recording of one Perform callback; cases that don't use a field leave it zero, and seqEqual does the deep comparison the Rust derive gives the enum.
type sequence struct {
	kind seqKind
	// CSI / DcsHook: each parameter's subparameter groups, copied. OSC: raw param byte-slices, copied.
	params    [][]uint16
	oscParams [][]byte
	inter     []byte // CSI/Esc/DcsHook intermediates
	ignore    bool   // CSI/Esc
	bell      bool   // OSC
	c         rune   // CSI/DcsHook action char, or Print char
	b         byte   // Esc/Execute/DcsPut/OpaquePut byte
	okind     opaqueKind
}

// dispatcher records every Perform callback as a sequence; it embeds PerformDefaults so the bulk methods forward to the overridden single-byte methods via Self — it implements only the single-byte prints/puts and the dispatches.
type dispatcher struct {
	PerformDefaults
	events []sequence
}

func newDispatcher() *dispatcher {
	d := &dispatcher{}
	d.Self = d
	return d
}

func (d *dispatcher) Print(c rune)   { d.events = append(d.events, sequence{kind: seqPrint, c: c}) }
func (d *dispatcher) Execute(b byte) { d.events = append(d.events, sequence{kind: seqExecute, b: b}) }
func (d *dispatcher) Unhook()        { d.events = append(d.events, sequence{kind: seqDcsUnhook}) }
func (d *dispatcher) EscDispatch(inter []byte, ignore bool, b byte) {
	d.events = append(d.events, sequence{kind: seqEsc, inter: append([]byte(nil), inter...), ignore: ignore, b: b})
}
func (d *dispatcher) CsiDispatch(params *Params, inter []byte, ignore bool, c rune) {
	// Groups aliases the parser's reused backing array — copy each group so later dispatches don't mutate the recorded value.
	var groups [][]uint16
	for _, g := range params.Groups() {
		groups = append(groups, append([]uint16(nil), g...))
	}
	d.events = append(d.events, sequence{
		kind: seqCsi, params: groups, inter: append([]byte(nil), inter...), ignore: ignore, c: c,
	})
}
func (d *dispatcher) Hook(params *Params, inter []byte, ignore bool, c rune) {
	var groups [][]uint16
	for _, g := range params.Groups() {
		groups = append(groups, append([]uint16(nil), g...))
	}
	d.events = append(d.events, sequence{
		kind: seqDcsHook, params: groups, inter: append([]byte(nil), inter...), ignore: ignore, c: c,
	})
}
func (d *dispatcher) Put(b byte) { d.events = append(d.events, sequence{kind: seqDcsPut, b: b}) }
func (d *dispatcher) OscDispatch(params [][]byte, bell bool) {
	var ps [][]byte
	for _, p := range params {
		ps = append(ps, append([]byte(nil), p...))
	}
	d.events = append(d.events, sequence{kind: seqOsc, oscParams: ps, bell: bell})
}
func (d *dispatcher) SosStart() {
	d.events = append(d.events, sequence{kind: seqOpaqueStart, okind: opaqueSos})
}
func (d *dispatcher) SosPut(b byte) {
	d.events = append(d.events, sequence{kind: seqOpaquePut, okind: opaqueSos, b: b})
}
func (d *dispatcher) SosEnd() {
	d.events = append(d.events, sequence{kind: seqOpaqueEnd, okind: opaqueSos})
}
func (d *dispatcher) PmStart() {
	d.events = append(d.events, sequence{kind: seqOpaqueStart, okind: opaquePm})
}
func (d *dispatcher) PmPut(b byte) {
	d.events = append(d.events, sequence{kind: seqOpaquePut, okind: opaquePm, b: b})
}
func (d *dispatcher) PmEnd() {
	d.events = append(d.events, sequence{kind: seqOpaqueEnd, okind: opaquePm})
}
func (d *dispatcher) ApcStart() {
	d.events = append(d.events, sequence{kind: seqOpaqueStart, okind: opaqueApc})
}
func (d *dispatcher) ApcPut(b byte) {
	d.events = append(d.events, sequence{kind: seqOpaquePut, okind: opaqueApc, b: b})
}
func (d *dispatcher) ApcEnd() {
	d.events = append(d.events, sequence{kind: seqOpaqueEnd, okind: opaqueApc})
}

func seqEqual(a, b sequence) bool {
	if a.kind != b.kind {
		return false
	}
	switch a.kind {
	case seqOsc:
		return byteSlicesEqual(a.oscParams, b.oscParams) && a.bell == b.bell
	case seqCsi:
		return u16SlicesEqual(a.params, b.params) && bytes.Equal(a.inter, b.inter) && a.ignore == b.ignore && a.c == b.c
	case seqEsc:
		return bytes.Equal(a.inter, b.inter) && a.ignore == b.ignore && a.b == b.b
	case seqDcsHook:
		return u16SlicesEqual(a.params, b.params) && bytes.Equal(a.inter, b.inter) && a.ignore == b.ignore && a.c == b.c
	case seqDcsPut:
		return a.b == b.b
	case seqPrint:
		return a.c == b.c
	case seqExecute:
		return a.b == b.b
	case seqOpaqueStart:
		return a.okind == b.okind
	case seqOpaquePut:
		return a.okind == b.okind && a.b == b.b
	case seqOpaqueEnd:
		return a.okind == b.okind
	case seqDcsUnhook:
		return true
	}
	return false
}

func seqsEqual(a, b []sequence) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if !seqEqual(a[i], b[i]) {
			return false
		}
	}
	return true
}

func byteSlicesEqual(a, b [][]byte) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if !bytes.Equal(a[i], b[i]) {
			return false
		}
	}
	return true
}

func u16SlicesEqual(a, b [][]uint16) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if len(a[i]) != len(b[i]) {
			return false
		}
		for j := range a[i] {
			if a[i][j] != b[i][j] {
				return false
			}
		}
	}
	return true
}

func (s sequence) String() string {
	switch s.kind {
	case seqOsc:
		return fmt.Sprintf("Osc(%v, bell=%v)", s.oscParams, s.bell)
	case seqCsi:
		return fmt.Sprintf("Csi(%v, %v, ignore=%v, %q)", s.params, s.inter, s.ignore, string(s.c))
	case seqEsc:
		return fmt.Sprintf("Esc(%v, ignore=%v, %q)", s.inter, s.ignore, string(rune(s.b)))
	case seqDcsHook:
		return fmt.Sprintf("DcsHook(%v, %v, ignore=%v, %q)", s.params, s.inter, s.ignore, string(s.c))
	case seqDcsPut:
		return fmt.Sprintf("DcsPut(%q)", string(rune(s.b)))
	case seqPrint:
		return fmt.Sprintf("Print(%q:%U)", string(s.c), s.c)
	case seqExecute:
		return fmt.Sprintf("Execute(%d)", s.b)
	case seqOpaqueStart:
		return fmt.Sprintf("%vStart", s.okind)
	case seqOpaquePut:
		return fmt.Sprintf("%vPut(%q)", s.okind, string(rune(s.b)))
	case seqOpaqueEnd:
		return fmt.Sprintf("%vEnd", s.okind)
	case seqDcsUnhook:
		return "DcsUnhook"
	}
	return "?"
}

func (k opaqueKind) String() string {
	switch k {
	case opaqueSos:
		return "Sos"
	case opaquePm:
		return "Pm"
	case opaqueApc:
		return "Apc"
	}
	return "?"
}

func seqsString(s []sequence) string {
	var b strings.Builder
	b.WriteByte('[')
	for i, e := range s {
		if i > 0 {
			b.WriteString(", ")
		}
		b.WriteString(e.String())
	}
	b.WriteByte(']')
	return b.String()
}

// assertSeqs is the table-test helper that asserts the whole dispatched slice, printing both sides on failure.
func assertSeqs(t *testing.T, got, want []sequence, msg string) {
	t.Helper()
	if !seqsEqual(got, want) {
		t.Fatalf("%s:\n got %s\nwant %s", msg, seqsString(got), seqsString(want))
	}
}
