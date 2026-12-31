package parser

import (
	"bytes"
	"testing"
)

// osc_buffer_test.go pins the OSC accumulator cap (maxOscBytes) and the oscDispatch outer-params reuse: the cap keeps a hostile OSC from growing the heap without bound while the state machine still consumes, terminates on BEL/ESC/CAN/SUB, and clears; an over-cap sequence dispatches nothing (bytes were dropped mid-payload, no consumer can act on half a payload).

func TestOscBufferPushStopsAtCap(t *testing.T) {
	var b oscBuffer
	for i := range maxOscBytes + 4096 {
		b.push(byte(i))
	}
	if got := b.len(); got != maxOscBytes {
		t.Fatalf("len() = %d, want cap %d", got, maxOscBytes)
	}
	if !b.truncated {
		t.Fatal("truncated not latched after drops at the cap")
	}
	if got := b.slice(0, 1)[0]; got != 0x00 {
		t.Fatalf("first byte = %#x, want 0x00", got)
	}
	if got := b.slice(maxOscBytes-1, maxOscBytes)[0]; got != 0xFF {
		t.Fatalf("last byte = %#x, want 0xFF", got)
	}
	// clear resets the latch along with the payload.
	b.clear()
	if b.truncated {
		t.Fatal("truncated survived clear")
	}
}

func TestOscBufferExtendClampsAtCap(t *testing.T) {
	var b oscBuffer
	b.extendFromSlice(bytes.Repeat([]byte{'A'}, maxOscBytes-10))
	if b.truncated {
		t.Fatal("truncated latched without any drop")
	}
	b.extendFromSlice(bytes.Repeat([]byte{'B'}, 100))
	if got := b.len(); got != maxOscBytes {
		t.Fatalf("len() = %d, want cap %d", got, maxOscBytes)
	}
	if !b.truncated {
		t.Fatal("truncated not latched by the clamped extend")
	}
	if got := b.slice(maxOscBytes-10, maxOscBytes); !bytes.Equal(got, bytes.Repeat([]byte{'B'}, 10)) {
		t.Fatalf("tail = %q, want 10 B's", got)
	}
	// Once at cap, further bulk appends are no-ops (still latched).
	b.extendFromSlice(bytes.Repeat([]byte{'C'}, 32))
	if got := b.len(); got != maxOscBytes {
		t.Fatalf("len after no-op extend = %d, want %d", got, maxOscBytes)
	}
	if !b.truncated {
		t.Fatal("truncated not latched at the cap")
	}
}

// TestOscBufferExtendAcrossPhases drives the bulk path through the inline fill, the heap spill, and the cap, in one accumulation.
func TestOscBufferExtendAcrossPhases(t *testing.T) {
	var b oscBuffer
	chunk := bytes.Repeat([]byte{'A'}, 1<<20)
	for range 10 {
		b.extendFromSlice(chunk)
	}
	if got := b.len(); got != maxOscBytes {
		t.Fatalf("len() = %d, want cap %d", got, maxOscBytes)
	}
	if !b.truncated {
		t.Fatal("truncated not latched after the cap-crossing extends")
	}
	if got := b.slice(0, 1)[0]; got != 'A' {
		t.Fatalf("first byte = %#x, want 'A'", got)
	}
	if got := b.slice(maxOscBytes-1, maxOscBytes)[0]; got != 'A' {
		t.Fatalf("last byte = %#x, want 'A'", got)
	}
}

// TestOscBufferExtendExactFitNotTruncated pins the latch's exactness: an append that consumes exactly the remaining budget drops nothing and must not trip the rejection flag.
func TestOscBufferExtendExactFitNotTruncated(t *testing.T) {
	var b oscBuffer
	b.extendFromSlice(bytes.Repeat([]byte{'A'}, maxOscBytes))
	if got := b.len(); got != maxOscBytes {
		t.Fatalf("len() = %d, want exact cap %d", got, maxOscBytes)
	}
	if b.truncated {
		t.Fatal("exact-fit extend latched truncated")
	}
}

// TestParserOscCapRejectsDispatch runs an over-cap OSC through the full state machine: bytes past the cap are dropped, so oscEnd rejects the sequence — no OscDispatch event at all — but the machine still terminates on every OSC-exit byte and starts the next sequence from a clean accumulator.
func TestParserOscCapRejectsDispatch(t *testing.T) {
	payload := bytes.Repeat([]byte{'A'}, maxOscBytes) // stored payload well past the cap

	for _, term := range []byte{0x07, 0x18, 0x1A} {
		d := newDispatcher()
		pr := New()
		seq := append([]byte("\x1b]52;c"), payload...)
		seq = append(seq, term)
		pr.Advance(d, seq)

		for _, ev := range d.events {
			if ev.kind == seqOsc {
				t.Fatalf("terminal %#x: got an OSC dispatch %+v, want outright rejection", term, ev)
			}
		}
		if term == 0x18 || term == 0x1A {
			// CAN/SUB terminate after execute; everything else stays silent.
			if len(d.events) != 1 || d.events[0].kind != seqExecute || d.events[0].b != term {
				t.Fatalf("terminal %#x: events = %v, want a bare Execute", term, seqsString(d.events))
			}
		} else if len(d.events) != 0 {
			t.Fatalf("BEL terminator: events = %v, want none", seqsString(d.events))
		}

		// The accumulator cleared along with the latch: the next OSC, even at ordinary size, dispatches normally.
		d.events = nil
		pr.Advance(d, []byte("\x1b]2;hi\x07"))
		if len(d.events) != 1 || d.events[0].kind != seqOsc || !d.events[0].bell {
			t.Fatalf("events after rejection = %+v, want one bell-terminated OSC", d.events)
		}
		if got := d.events[0].oscParams; len(got) != 2 || string(got[0]) != "2" || string(got[1]) != "hi" {
			t.Fatalf("params = %q, want [2 hi]", got)
		}
	}

	// ESC-terminated over-cap OSC likewise rejects and the machine resumes in the escape state transparently.
	d := newDispatcher()
	pr := New()
	seq := append([]byte("\x1b]52;c"), payload...)
	seq = append(seq, "\x1b[31mx"...)
	pr.Advance(d, seq)
	if len(d.events) != 2 {
		t.Fatalf("ESC terminator: events = %d, want CSI dispatch + print", len(d.events))
	}
	if d.events[0].kind != seqCsi || d.events[0].c != 'm' {
		t.Fatalf("events[0] = %v, want CSI m", d.events[0])
	}
	if d.events[1].kind != seqPrint || d.events[1].c != 'x' {
		t.Fatalf("events[1] = %v, want Print x", d.events[1])
	}
}

// TestParserOscExactCapFits pins the boundary: an OSC whose stored payload lands on exactly maxOscBytes drops nothing and must still dispatch — the rejection only applies to sequences that actually lost bytes.
func TestParserOscExactCapFits(t *testing.T) {
	d := newDispatcher()
	pr := New()
	// ESC ] is not stored and ';' is not stored; "\x1b]52;c" stores "52" (2) plus what follows the ';' in param 1. Stored total = 3 + len(payload).
	payload := bytes.Repeat([]byte{'A'}, maxOscBytes-3)
	seq := append([]byte("\x1b]52;c"), payload...)
	seq = append(seq, 0x07)
	pr.Advance(d, seq)

	if len(d.events) != 1 {
		t.Fatalf("events = %d, want exactly one OSC dispatch", len(d.events))
	}
	ev := d.events[0]
	if ev.kind != seqOsc || !ev.bell {
		t.Fatalf("event = %+v, want bell-terminated OSC", ev)
	}
	if string(ev.oscParams[0]) != "52" {
		t.Fatalf("param0 = %q, want \"52\"", ev.oscParams[0])
	}
	// Param 1 spans "c" + payload, truncated to fit the cap: maxOscBytes-2.
	if got, want := len(ev.oscParams[1]), maxOscBytes-2; got != want {
		t.Fatalf("param1 len = %d, want %d", got, want)
	}

	// One byte more over that boundary loses a byte and dispatches nothing.
	d = newDispatcher()
	pr = New()
	payload = bytes.Repeat([]byte{'A'}, maxOscBytes-2)
	seq = append([]byte("\x1b]52;c"), payload...)
	seq = append(seq, 0x07)
	pr.Advance(d, seq)
	if len(d.events) != 0 {
		t.Fatalf("events = %v, want rejection once a byte is dropped", seqsString(d.events))
	}
}

// oscReuseRecorder records outer-slice identity across OscDispatch calls; unlike dispatcher it must NOT copy the params — the point is to observe the parser's slice reuse and the aliasing contract.
type oscReuseRecorder struct {
	PerformDefaults
	caps    []int
	firstEl []*[]byte
	keep    [][][]byte
}

func (r *oscReuseRecorder) OscDispatch(params [][]byte, bell bool) {
	r.caps = append(r.caps, cap(params))
	if len(params) > 0 {
		r.firstEl = append(r.firstEl, &params[0])
	} else {
		r.firstEl = append(r.firstEl, nil)
	}
	r.keep = append(r.keep, params)
}

// TestOscDispatchReusesParamsSlice proves the outer [][]byte is recycled: the second dispatch keeps the first dispatch's backing, and — because the outer slice is shared — the second dispatch overwrites the first's recorded element 0. The inner sub-slices still alias oscRaw as before.
func TestOscDispatchReusesParamsSlice(t *testing.T) {
	rec := &oscReuseRecorder{}
	rec.Self = rec
	pr := New()
	pr.Advance(rec, []byte("\x1b]1;a;b;c;d\x07")) // 5 params
	pr.Advance(rec, []byte("\x1b]1;x\x07"))       // 2 params

	if len(rec.caps) != 2 {
		t.Fatalf("dispatches = %d, want 2", len(rec.caps))
	}
	if rec.caps[0] < 5 {
		t.Fatalf("first cap = %d, want >= 5", rec.caps[0])
	}
	if rec.caps[1] < rec.caps[0] {
		t.Fatalf("second cap = %d, want >= first cap %d (slice not reused)", rec.caps[1], rec.caps[0])
	}
	if rec.firstEl[0] == nil || rec.firstEl[0] != rec.firstEl[1] {
		t.Fatal("second dispatch allocated a new outer backing array")
	}
	if got := string(rec.keep[0][0]); got != "1" {
		t.Fatalf("rec.keep[0][0] = %q, want overwritten to \"1\"", got)
	}
}

// TestOscBufferClearReleasesLargeOverflow pins the retention cap: modest spills stay for reuse, oversized ones release their backing.
func TestOscBufferClearReleasesLargeOverflow(t *testing.T) {
	var b oscBuffer
	b.extendFromSlice(bytes.Repeat([]byte{'a'}, oscFixedLen*2))
	if b.clear() {
		t.Fatal("modest overflow reported trimmed")
	}
	if cap(b.overflow) == 0 {
		t.Fatal("modest overflow capacity was released")
	}
	b.extendFromSlice(bytes.Repeat([]byte{'b'}, oscRetainCap+1))
	if !b.clear() {
		t.Fatal("oversized overflow did not report trimmed")
	}
	if b.overflow != nil {
		t.Fatalf("oversized overflow retained cap=%d", cap(b.overflow))
	}
}
