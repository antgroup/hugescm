package parser

import (
	"bytes"
	"fmt"
	"testing"
)

// Pins the Williams machine + run paths vs per-byte path + reference.

var oscBytes = []byte{
	0x1B, 0x5D, // Begin OSC
	'2', ';', 'j', 'w', 'i', 'l', 'm', '@', 'j', 'w', 'i', 'l', 'm',
	'-', 'd', 'e', 's', 'k', ':', ' ', '~', '/', 'c', 'o', 'd', 'e',
	'/', 'a', 'l', 'a', 'c', 'r', 'i', 't', 't', 'y', 0x07, // End OSC
}

func TestParseOSC(t *testing.T) {
	d := newDispatcher()
	p := New()
	p.Advance(d, oscBytes)
	if len(d.events) != 1 {
		t.Fatalf("len=%d want 1: %s", len(d.events), seqsString(d.events))
	}
	if d.events[0].kind != seqOsc {
		t.Fatalf("want Osc, got %s", d.events[0])
	}
	want := [][]byte{oscBytes[2:3], oscBytes[4 : len(oscBytes)-1]}
	if !byteSlicesEqual(d.events[0].oscParams, want) {
		t.Fatalf("osc params=%v want %v", d.events[0].oscParams, want)
	}
	if !d.events[0].bell {
		t.Fatal("want bell-terminated")
	}
}

func TestParseEmptyOSC(t *testing.T) {
	d := newDispatcher()
	p := New()
	p.Advance(d, []byte{0x1B, 0x5D, 0x07})
	if len(d.events) != 1 || d.events[0].kind != seqOsc {
		t.Fatalf("want 1 Osc, got %s", seqsString(d.events))
	}
}

func TestParseOSCMaxParams(t *testing.T) {
	params := bytes.Repeat([]byte{';'}, MaxOscParams+1) // cap overflow: clamps
	input := append([]byte{0x1b, ']'}, params...)
	input = append(input, 0x1b) // ST
	d := newDispatcher()
	p := New()
	p.Advance(d, input)
	if len(d.events) != 1 || d.events[0].kind != seqOsc {
		t.Fatalf("want 1 Osc, got %s", seqsString(d.events))
	}
	if len(d.events[0].oscParams) != MaxOscParams {
		t.Fatalf("params len=%d want %d", len(d.events[0].oscParams), MaxOscParams)
	}
	for _, p := range d.events[0].oscParams {
		if len(p) != 0 {
			t.Fatalf("want all-empty params, got %v", d.events[0].oscParams)
		}
	}
}

func TestOSCBellTerminated(t *testing.T) {
	d := newDispatcher()
	p := New()
	p.Advance(d, []byte("\x1b]11;ff/00/ff\x07"))
	if len(d.events) != 1 || d.events[0].kind != seqOsc || !d.events[0].bell {
		t.Fatalf("want 1 bell-terminated Osc, got %s", seqsString(d.events))
	}
}

func TestOSCC0STTerminated(t *testing.T) {
	d := newDispatcher()
	p := New()
	p.Advance(d, []byte("\x1b]11;ff/00/ff\x1b\\"))
	// OSC then the ST's ESC-backslash dispatches as a separate Esc event.
	if len(d.events) != 2 || d.events[0].kind != seqOsc || d.events[0].bell {
		t.Fatalf("want Osc(bell=false) + Esc, got %s", seqsString(d.events))
	}
}

func TestParseOSCWithUTF8Arguments(t *testing.T) {
	input := []byte{
		0x0D, 0x1B, 0x5D, 0x32, 0x3B, 0x65, 0x63, 0x68, 0x6F, 0x20, 0x27, 0xC2, 0xAF,
		0x5C, 0x5F, 0x28, 0xE3, 0x83, 0x84, 0x29, 0x5F, 0x2F, 0xC2, 0xAF, 0x27, 0x20,
		0x26, 0x26, 0x20, 0x73, 0x6C, 0x65, 0x65, 0x70, 0x20, 0x31, 0x07,
	}
	d := newDispatcher()
	p := New()
	p.Advance(d, input)
	if len(d.events) != 2 {
		t.Fatalf("len=%d want 2: %s", len(d.events), seqsString(d.events))
	}
	if d.events[0].kind != seqExecute || d.events[0].b != 0x0D {
		t.Fatalf("events[0]=%s want Execute(0x0D)", d.events[0])
	}
	if d.events[1].kind != seqOsc || !d.events[1].bell {
		t.Fatalf("events[1]=%s want bell-terminated Osc", d.events[1])
	}
	want := [][]byte{{'2'}, input[5 : len(input)-1]}
	if !byteSlicesEqual(d.events[1].oscParams, want) {
		t.Fatalf("osc params=%v want %v", d.events[1].oscParams, want)
	}
}

func TestOSCContainingStringTerminator(t *testing.T) {
	input := []byte("\x1b]2;\xe6\x9c\xab\x1b\\")
	d := newDispatcher()
	p := New()
	p.Advance(d, input)
	if len(d.events) != 2 {
		t.Fatalf("len=%d want 2: %s", len(d.events), seqsString(d.events))
	}
	if d.events[0].kind != seqOsc {
		t.Fatalf("want Osc, got %s", d.events[0])
	}
	want := input[4 : len(input)-2]
	if !bytes.Equal(d.events[0].oscParams[1], want) {
		t.Fatalf("osc param[1]=%v want %v", d.events[0].oscParams[1], want)
	}
}

func TestOSCBareC1STInPayloadDoesNotTerminate(t *testing.T) {
	// String-state payload is UTF-8: raw 0x9C is payload, not terminator.
	d := newDispatcher()
	p := New()
	p.Advance(d, []byte("\x1b]2;A\x9cB\x07"))
	if len(d.events) != 1 || d.events[0].kind != seqOsc || !d.events[0].bell {
		t.Fatalf("want 1 bell-terminated Osc, got %s", seqsString(d.events))
	}
	if !bytes.Equal(d.events[0].oscParams[1], []byte("A\x9cB")) {
		t.Fatalf("param[1]=%q want A\x9cB", d.events[0].oscParams[1])
	}
}

func TestOSCFitsInInlineBuffer(t *testing.T) {
	// Stay below oscFixedLen so overflow never grows; BEL is not pushed.
	const numBytes = oscFixedLen - 32
	d := newDispatcher()
	p := New()
	p.Advance(d, []byte("\x1b]52;s"))
	p.Advance(d, bytes.Repeat([]byte{'a'}, numBytes))
	p.Advance(d, []byte{0x07})
	if cap(p.oscRaw.overflow) != 0 {
		t.Fatalf("overflow spilled inline case (cap=%d)", cap(p.oscRaw.overflow))
	}
	if len(d.events) != 1 || d.events[0].kind != seqOsc {
		t.Fatalf("want 1 Osc, got %s", seqsString(d.events))
	}
	if len(d.events[0].oscParams) != 2 {
		t.Fatalf("params len=%d want 2", len(d.events[0].oscParams))
	}
	if !bytes.Equal(d.events[0].oscParams[0], []byte("52")) {
		t.Fatalf("params[0]=%q want 52", d.events[0].oscParams[0])
	}
	wantLen := numBytes + 1 // 's' + numBytes 'a's; BEL terminator not pushed
	if len(d.events[0].oscParams[1]) != wantLen {
		t.Fatalf("params[1] len=%d want %d", len(d.events[0].oscParams[1]), wantLen)
	}
}

func TestOSCSpillsToOverflow(t *testing.T) {
	numBytes := oscFixedLen + 512
	d := newDispatcher()
	p := New()
	p.Advance(d, []byte("\x1b]52;s"))
	p.Advance(d, bytes.Repeat([]byte{'a'}, numBytes))
	p.Advance(d, []byte{0x07})
	if len(d.events) != 1 || d.events[0].kind != seqOsc {
		t.Fatalf("want 1 Osc, got %s", seqsString(d.events))
	}
	if len(d.events[0].oscParams) != 2 {
		t.Fatalf("params len=%d want 2", len(d.events[0].oscParams))
	}
	if !bytes.Equal(d.events[0].oscParams[0], []byte("52")) {
		t.Fatalf("params[0]=%q want 52", d.events[0].oscParams[0])
	}
	wantLen := numBytes + 1 // 's' + numBytes 'a's
	if len(d.events[0].oscParams[1]) != wantLen {
		t.Fatalf("params[1] len=%d want %d", len(d.events[0].oscParams[1]), wantLen)
	}
	if d.events[0].oscParams[1][0] != 's' {
		t.Fatalf("params[1][0]=%q want 's'", d.events[0].oscParams[1][0])
	}
	for _, b := range d.events[0].oscParams[1][1:] {
		if b != 'a' {
			t.Fatalf("params[1][1:]=%q want all 'a'", d.events[0].oscParams[1][1:])
		}
	}
}

func TestCSIMaxParams(t *testing.T) {
	params := bytes.Repeat([]byte("1;"), MaxParams-1) // trailing ; implies 0
	input := append([]byte{0x1b, '['}, params...)
	input = append(input, 'p')
	d := newDispatcher()
	p := New()
	p.Advance(d, input)
	if len(d.events) != 1 || d.events[0].kind != seqCsi {
		t.Fatalf("want 1 Csi, got %s", seqsString(d.events))
	}
	if len(d.events[0].params) != MaxParams {
		t.Fatalf("params len=%d want %d", len(d.events[0].params), MaxParams)
	}
	if d.events[0].ignore {
		t.Fatal("want ignore=false")
	}
}

func TestCSIParamsIgnoreLongParams(t *testing.T) {
	params := bytes.Repeat([]byte("1;"), MaxParams) // over cap: ignores
	input := append([]byte{0x1b, '['}, params...)
	input = append(input, 'p')
	d := newDispatcher()
	p := New()
	p.Advance(d, input)
	if len(d.events) != 1 || d.events[0].kind != seqCsi {
		t.Fatalf("want 1 Csi, got %s", seqsString(d.events))
	}
	if len(d.events[0].params) != MaxParams {
		t.Fatalf("params len=%d want %d", len(d.events[0].params), MaxParams)
	}
	if !d.events[0].ignore {
		t.Fatal("want ignore=true")
	}
}

func TestCSIParamsTrailingSemicolon(t *testing.T) {
	d := newDispatcher()
	p := New()
	p.Advance(d, []byte("\x1b[4;m"))
	if len(d.events) != 1 || d.events[0].kind != seqCsi {
		t.Fatalf("want 1 Csi, got %s", seqsString(d.events))
	}
	if !u16SlicesEqual(d.events[0].params, [][]uint16{{4}, {0}}) {
		t.Fatalf("params=%v want [[4],[0]]", d.events[0].params)
	}
}

func TestCSIParamsLeadingSemicolon(t *testing.T) {
	d := newDispatcher()
	p := New()
	p.Advance(d, []byte("\x1b[;4m"))
	if len(d.events) != 1 || d.events[0].kind != seqCsi {
		t.Fatalf("want 1 Csi, got %s", seqsString(d.events))
	}
	if !u16SlicesEqual(d.events[0].params, [][]uint16{{0}, {4}}) {
		t.Fatalf("params=%v want [[0],[4]]", d.events[0].params)
	}
}

func TestLongCSIParam(t *testing.T) {
	// parameter is i64::MAX + 1, which saturates u16 to MAX.
	d := newDispatcher()
	p := New()
	p.Advance(d, []byte("\x1b[9223372036854775808m"))
	if len(d.events) != 1 || d.events[0].kind != seqCsi {
		t.Fatalf("want 1 Csi, got %s", seqsString(d.events))
	}
	if !u16SlicesEqual(d.events[0].params, [][]uint16{{0xFFFF}}) {
		t.Fatalf("params=%v want [[65535]]", d.events[0].params)
	}
}

func TestCSIReset(t *testing.T) {
	d := newDispatcher()
	p := New()
	p.Advance(d, []byte("\x1b[3;1\x1b[?1049h"))
	if len(d.events) != 1 || d.events[0].kind != seqCsi {
		t.Fatalf("want 1 Csi, got %s", seqsString(d.events))
	}
	if !bytes.Equal(d.events[0].inter, []byte{'?'}) {
		t.Fatalf("intermediates=%v want '?'", d.events[0].inter)
	}
	if !u16SlicesEqual(d.events[0].params, [][]uint16{{1049}}) {
		t.Fatalf("params=%v want [[1049]]", d.events[0].params)
	}
	if d.events[0].ignore {
		t.Fatal("want ignore=false")
	}
}

func TestCSISubparameters(t *testing.T) {
	d := newDispatcher()
	p := New()
	p.Advance(d, []byte("\x1b[38:2:255:0:255;1m"))
	if len(d.events) != 1 || d.events[0].kind != seqCsi {
		t.Fatalf("want 1 Csi, got %s", seqsString(d.events))
	}
	want := [][]uint16{{38, 2, 255, 0, 255}, {1}}
	if !u16SlicesEqual(d.events[0].params, want) {
		t.Fatalf("params=%v want %v", d.events[0].params, want)
	}
	if len(d.events[0].inter) != 0 || d.events[0].ignore {
		t.Fatalf("inter=%v ignore=%v want empty/false", d.events[0].inter, d.events[0].ignore)
	}
}

func TestDCSMaxParams(t *testing.T) {
	params := bytes.Repeat([]byte("1;"), MaxParams+1)
	input := append([]byte{0x1b, 'P'}, params...)
	input = append(input, 'p')
	d := newDispatcher()
	p := New()
	p.Advance(d, input)
	if len(d.events) != 1 || d.events[0].kind != seqDcsHook {
		t.Fatalf("want 1 DcsHook, got %s", seqsString(d.events))
	}
	if len(d.events[0].params) != MaxParams {
		t.Fatalf("params len=%d want %d", len(d.events[0].params), MaxParams)
	}
	for _, g := range d.events[0].params {
		if !u16SlicesEqual([][]uint16{g}, [][]uint16{{1}}) {
			t.Fatalf("param group=%v want [1]", g)
		}
	}
	if !d.events[0].ignore {
		t.Fatal("want ignore=true")
	}
}

func TestDCSReset(t *testing.T) {
	d := newDispatcher()
	p := New()
	p.Advance(d, []byte("\x1b[3;1\x1bP1$tx\x1b\\"))
	if len(d.events) != 4 {
		t.Fatalf("len=%d want 3: %s", len(d.events), seqsString(d.events))
	}
	if d.events[0].kind != seqDcsHook {
		t.Fatalf("events[0]=%s want DcsHook", d.events[0])
	}
	if !bytes.Equal(d.events[0].inter, []byte{'$'}) {
		t.Fatalf("intermediates=%v want '$'", d.events[0].inter)
	}
	if !u16SlicesEqual(d.events[0].params, [][]uint16{{1}}) {
		t.Fatalf("params=%v want [[1]]", d.events[0].params)
	}
	if d.events[0].ignore {
		t.Fatal("want ignore=false")
	}
	if d.events[1].kind != seqDcsPut || d.events[1].b != 'x' {
		t.Fatalf("events[1]=%s want DcsPut('x')", d.events[1])
	}
	if d.events[2].kind != seqDcsUnhook {
		t.Fatalf("events[2]=%s want DcsUnhook", d.events[2])
	}
	if d.events[3].kind != seqEsc {
		t.Fatalf("events[3]=%s want EscDispatch (ESC \\ after unhook)", d.events[3])
	}
}

func TestParseDCS(t *testing.T) {
	d := newDispatcher()
	p := New()
	p.Advance(d, []byte("\x1bP0;1|17/ab\x1b\\"))
	want := []sequence{
		{kind: seqDcsHook, params: [][]uint16{{0}, {1}}, c: '|'},
		{kind: seqDcsPut, b: '1'},
		{kind: seqDcsPut, b: '7'},
		{kind: seqDcsPut, b: '/'},
		{kind: seqDcsPut, b: 'a'},
		{kind: seqDcsPut, b: 'b'},
		{kind: seqDcsUnhook},
		{kind: seqEsc, b: '\\'},
	}
	assertSeqs(t, d.events, want, "parse_dcs")
}

func TestIntermediateResetOnDCSExit(t *testing.T) {
	d := newDispatcher()
	p := New()
	p.Advance(d, []byte("\x1bP=1sZZZ\x1b+\\"))
	// Hook, three Puts, ESC ends passthrough, '+' collected, '\\' dispatches.
	if len(d.events) != 6 {
		t.Fatalf("len=%d want 6: %s", len(d.events), seqsString(d.events))
	}
	if d.events[5].kind != seqEsc || !bytes.Equal(d.events[5].inter, []byte{'+'}) {
		t.Fatalf("events[5]=%s want Esc(inter='+')", d.events[5])
	}
}

func TestEscReset(t *testing.T) {
	d := newDispatcher()
	p := New()
	p.Advance(d, []byte("\x1b[3;1\x1b(A"))
	if len(d.events) != 1 || d.events[0].kind != seqEsc {
		t.Fatalf("want 1 Esc, got %s", seqsString(d.events))
	}
	if !bytes.Equal(d.events[0].inter, []byte{'('}) || d.events[0].b != 'A' || d.events[0].ignore {
		t.Fatalf("Esc(inter=%v ignore=%v byte=%q) want '(' / false / 'A'", d.events[0].inter, d.events[0].ignore, string(rune(d.events[0].b)))
	}
}

func TestEscResetIntermediates(t *testing.T) {
	d := newDispatcher()
	p := New()
	p.Advance(d, []byte("\x1b[?2004l\x1b#8"))
	want := []sequence{
		{kind: seqCsi, params: [][]uint16{{2004}}, inter: []byte{'?'}, c: 'l'},
		{kind: seqEsc, inter: []byte{'#'}, b: '8'},
	}
	assertSeqs(t, d.events, want, "esc_reset_intermediates")
}

func TestParamsBufferFilledWithSubparam(t *testing.T) {
	// 32 ':' fill buffer with subparam 0; final 'x' dispatches ignoring.
	input := append([]byte{0x1b, '['}, bytes.Repeat([]byte{':'}, 32)...)
	input = append(input, 'x', 0x1b)
	d := newDispatcher()
	p := New()
	p.Advance(d, input)
	if len(d.events) != 1 || d.events[0].kind != seqCsi {
		t.Fatalf("want 1 Csi, got %s", seqsString(d.events))
	}
	if len(d.events[0].inter) != 0 {
		t.Fatalf("intermediates=%v want empty", d.events[0].inter)
	}
	want := [][]uint16{make([]uint16, 32)}
	if !u16SlicesEqual(d.events[0].params, want) {
		t.Fatalf("params=%v want one group of 32 zeros", d.events[0].params)
	}
	if d.events[0].c != 'x' {
		t.Fatalf("action=%q want 'x'", string(d.events[0].c))
	}
	if !d.events[0].ignore {
		t.Fatal("want ignore=true")
	}
}

// expectOpaqueSequence builds the expected SOS/PM/APC events and compares.
func expectOpaqueSequence(t *testing.T, input []byte, kind opaqueKind, payload []byte, trailer []sequence) {
	t.Helper()
	expected := []sequence{{kind: seqOpaqueStart, okind: kind}}
	for _, b := range payload {
		expected = append(expected, sequence{kind: seqOpaquePut, okind: kind, b: b})
	}
	expected = append(expected, sequence{kind: seqOpaqueEnd, okind: kind})
	expected = append(expected, trailer...)

	d := newDispatcher()
	p := New()
	p.Advance(d, input)
	assertSeqs(t, d.events, expected, fmt.Sprintf("opaque %v", kind))
}

var stEscTrailer = []sequence{{kind: seqEsc, inter: []byte{}, b: 0x5C}}

func TestSOSC0STTerminated(t *testing.T) {
	expectOpaqueSequence(t, []byte("\x1bXTest\x20\xFF;xyz\x1b\\"), opaqueSos, []byte("Test\x20\xFF;xyz"), stEscTrailer)
}
func TestSOSBellTerminated(t *testing.T) {
	expectOpaqueSequence(t, []byte("\x1bXTest\x20\xFF;xyz\x07"), opaqueSos, []byte("Test\x20\xFF;xyz"), nil)
}
func TestSOSC1STTerminated(t *testing.T) {
	expectOpaqueSequence(t, []byte("\x1bXTest\x9c"), opaqueSos, []byte("Test"), nil)
}
func TestSOSEmpty(t *testing.T) {
	expectOpaqueSequence(t, []byte("\x1bX\x1b\\"), opaqueSos, nil, stEscTrailer)
}
func TestPMC0STTerminated(t *testing.T) {
	expectOpaqueSequence(t, []byte("\x1b^Test\x20\xFF;xyz\x1b\\"), opaquePm, []byte("Test\x20\xFF;xyz"), stEscTrailer)
}
func TestPMBellTerminated(t *testing.T) {
	expectOpaqueSequence(t, []byte("\x1b^Test\x20\xFF;xyz\x07"), opaquePm, []byte("Test\x20\xFF;xyz"), nil)
}
func TestPMC1STTerminated(t *testing.T) {
	expectOpaqueSequence(t, []byte("\x1b^Test\x9c"), opaquePm, []byte("Test"), nil)
}
func TestPMEmpty(t *testing.T) {
	expectOpaqueSequence(t, []byte("\x1b^\x1b\\"), opaquePm, nil, stEscTrailer)
}
func TestAPCC0STTerminated(t *testing.T) {
	expectOpaqueSequence(t, []byte("\x1b_Test\x20\xFF;xyz\x1b\\"), opaqueApc, []byte("Test\x20\xFF;xyz"), stEscTrailer)
}
func TestAPCC1STTerminated(t *testing.T) {
	expectOpaqueSequence(t, []byte("\x1b_Test\x9c"), opaqueApc, []byte("Test"), nil)
}
func TestAPCBellTerminated(t *testing.T) {
	expectOpaqueSequence(t, []byte("\x1b_Test\x20\xFF;xyz\x07"), opaqueApc, []byte("Test\x20\xFF;xyz"), nil)
}
func TestAPCEmpty(t *testing.T) {
	expectOpaqueSequence(t, []byte("\x1b_\x1b\\"), opaqueApc, nil, stEscTrailer)
}

func TestParseKittyAPC(t *testing.T) {
	d := newDispatcher()
	p := New()
	p.Advance(d, []byte("\x1b_Gf=24,s=10,v=20;Zm9v\x1b\\"))
	payload := []byte("Gf=24,s=10,v=20;Zm9v")
	want := []sequence{{kind: seqOpaqueStart, okind: opaqueApc}}
	for _, b := range payload {
		want = append(want, sequence{kind: seqOpaquePut, okind: opaqueApc, b: b})
	}
	want = append(want, sequence{kind: seqOpaqueEnd, okind: opaqueApc}, sequence{kind: seqEsc, inter: []byte{}, b: '\\'})
	assertSeqs(t, d.events, want, "parse_kitty_apc")
}

func TestParseKittyAPCDispatchParams(t *testing.T) {
	// Commas are not separators; only ';' splits payload from control.
	d := newDispatcher()
	p := New()
	p.Advance(d, []byte("\x1b_Gf=32,s=10,v=20;AQIDBA==\x1b\\"))
	found := false
	for _, e := range d.events {
		if e.kind == seqOpaqueEnd && e.okind == opaqueApc {
			found = true
		}
	}
	if !found {
		t.Fatalf("no APC end event: %s", seqsString(d.events))
	}
}

func TestUnicode(t *testing.T) {
	d := newDispatcher()
	p := New()
	p.Advance(d, []byte("\xF0\x9F\x8E\x89_\xF0\x9F\xA6\x80\xF0\x9F\xA6\x80_\xF0\x9F\x8E\x89"))
	want := []sequence{
		{kind: seqPrint, c: '🎉'}, {kind: seqPrint, c: '_'},
		{kind: seqPrint, c: '🦀'}, {kind: seqPrint, c: '🦀'},
		{kind: seqPrint, c: '_'}, {kind: seqPrint, c: '🎉'},
	}
	assertSeqs(t, d.events, want, "unicode")
}

func TestInvalidUTF8(t *testing.T) {
	d := newDispatcher()
	p := New()
	p.Advance(d, []byte("a\xEF\xBCb"))
	want := []sequence{{kind: seqPrint, c: 'a'}, {kind: seqPrint, c: '�'}, {kind: seqPrint, c: 'b'}}
	assertSeqs(t, d.events, want, "invalid_utf8")
}

func TestPartialUTF8(t *testing.T) {
	d := newDispatcher()
	p := New()
	input := []byte("\xF0\x9F\x9A\x80")
	p.Advance(d, input[:1])
	p.Advance(d, input[1:2])
	p.Advance(d, input[2:3])
	p.Advance(d, input[3:])
	want := []sequence{{kind: seqPrint, c: '🚀'}}
	assertSeqs(t, d.events, want, "partial_utf8")
}

func TestPartialUTF8SeparatingUTF8(t *testing.T) {
	d := newDispatcher()
	p := New()
	input := []byte("\xC4\xB8\xF0\x9F\x8E\x89")
	p.Advance(d, input[:1])
	p.Advance(d, input[1:])
	want := []sequence{{kind: seqPrint, c: 'ĸ'}, {kind: seqPrint, c: '🎉'}}
	assertSeqs(t, d.events, want, "partial_utf8_separating_utf8")
}

func TestPartialInvalidUTF8(t *testing.T) {
	d := newDispatcher()
	p := New()
	input := []byte("a\xEF\xBCb")
	p.Advance(d, input[:1])
	p.Advance(d, input[1:2])
	p.Advance(d, input[2:3])
	p.Advance(d, input[3:])
	want := []sequence{{kind: seqPrint, c: 'a'}, {kind: seqPrint, c: '�'}, {kind: seqPrint, c: 'b'}}
	assertSeqs(t, d.events, want, "partial_invalid_utf8")
}

func TestPartialInvalidUTF8Split(t *testing.T) {
	d := newDispatcher()
	p := New()
	input := []byte("\xE4\xBF\x99\xB5")
	p.Advance(d, input[:2])
	p.Advance(d, input[2:])
	want := []sequence{{kind: seqPrint, c: '俙'}, {kind: seqPrint, c: '�'}}
	assertSeqs(t, d.events, want, "partial_invalid_utf8_split")
}

// Partial completion must dispatch every complete codepoint.
func TestPartialUTF8SpillConsumedWithoutPrint(t *testing.T) {
	d := newDispatcher()
	p := New()
	input := []byte("é1日")
	p.Advance(d, input[:1])
	p.Advance(d, input[1:])
	want := []sequence{
		{kind: seqPrint, c: 'é'}, {kind: seqPrint, c: '1'}, {kind: seqPrint, c: '日'},
	}
	assertSeqs(t, d.events, want, "partial_utf8_spill_without_print")
}

// C1 control split across Advances must Execute like steady-state path.
func TestPartialUTF8C1ExecuteAcrossChunks(t *testing.T) {
	d := newDispatcher()
	p := New()
	input := []byte("\xC2\x85")
	p.Advance(d, input[:1])
	p.Advance(d, input[1:])
	want := []sequence{{kind: seqExecute, b: 0x85}}
	assertSeqs(t, d.events, want, "partial_utf8_c1_execute_across_chunks")
}

func TestPartialUTF8IntoEsc(t *testing.T) {
	d := newDispatcher()
	p := New()
	p.Advance(d, []byte("\xD8\x1b012"))
	want := []sequence{
		{kind: seqPrint, c: '�'},
		{kind: seqEsc, inter: []byte{}, b: '0'},
		{kind: seqPrint, c: '1'},
		{kind: seqPrint, c: '2'},
	}
	assertSeqs(t, d.events, want, "partial_utf8_into_esc")
}

func TestC1s(t *testing.T) {
	d := newDispatcher()
	p := New()
	p.Advance(d, []byte("\x00\x1f\x80\x90\x98\x9b\x9c\x9d\x9e\x9fa"))
	want := []sequence{
		{kind: seqExecute, b: 0}, {kind: seqExecute, b: 31},
		{kind: seqExecute, b: 128}, {kind: seqExecute, b: 144},
		{kind: seqExecute, b: 152}, {kind: seqExecute, b: 155},
		{kind: seqExecute, b: 156}, {kind: seqExecute, b: 157},
		{kind: seqExecute, b: 158}, {kind: seqExecute, b: 159},
		{kind: seqPrint, c: 'a'},
	}
	assertSeqs(t, d.events, want, "c1s")
}

func TestExecuteAnywhere(t *testing.T) {
	d := newDispatcher()
	p := New()
	p.Advance(d, []byte("\x18\x1a"))
	want := []sequence{{kind: seqExecute, b: 0x18}, {kind: seqExecute, b: 0x1A}}
	assertSeqs(t, d.events, want, "execute_anywhere")
}

// TestDCSPassthroughUTF8Payload pins the OSC-camp DCS shape (RFC 0052 §2.5, ghostty
// parse_table 0x80-0xFF payload): UTF-8 bytes ride through as Put, raw 0x9C included;
// only ESC/CAN/SUB leave the state.
func TestDCSPassthroughUTF8Payload(t *testing.T) {
	d := newDispatcher()
	p := New()
	p.Advance(d, []byte("\x1bPq\x00dc3 9c\x1b\\"))
	d2 := newDispatcher()
	p2 := New()
	// "Ü" = C3 9C rides as two Puts; "tail" stays inside the string state.
	p2.Advance(d2, []byte("\x1bPq Ü tail\x1b\\"))
	if len(d2.events) == 0 {
		t.Fatal("no hook")
	}
	puts := 0
	sawHigh := false
	for _, e := range d2.events {
		if e.kind == seqDcsPut {
			puts++
			if e.b >= 0x80 {
				sawHigh = true
			}
		}
	}
	if !sawHigh || puts != len(" Ü tail") {
		t.Fatalf("high-byte payload lost: puts=%d sawHigh=%v (%s)", puts, sawHigh, seqsString(d2.events))
	}
	// A raw 0x9C must NOT end the string state.
	d3 := newDispatcher()
	p3 := New()
	p3.Advance(d3, []byte("\x1bPqA\x9cB\x1b\\"))
	if len(d3.events) != 6 { // Hook, A, 0x9C, B, Unhook, Esc
		t.Fatalf("0x9c mishandled: %s", seqsString(d3.events))
	}
}
