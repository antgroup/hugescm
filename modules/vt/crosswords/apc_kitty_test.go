package crosswords

import (
	"bytes"
	"strings"
	"testing"
)

// apc_kitty_test.go pins the hard cap on the raw APC accumulator (apcBuf): growth stops at apcRawLimit at PUT time — before the body ever reaches parseKittyAPC's base64 decode — and an overflowed body rejects via unknownSeq(KindApc, ...) like other oversized bodies, while the next sequence accumulates normally again.

// TestApcRawAccumulatorHardCap shrinks the MAX_SIZE var to byte scale (same var-shrink trick as the media cap boundary test) so the cap boundary is reachable without a half-gigabyte fixture.
func TestApcRawAccumulatorHardCap(t *testing.T) {
	old := kittyMaxGraphicBytes
	kittyMaxGraphicBytes = 512
	t.Cleanup(func() { kittyMaxGraphicBytes = old })

	term := newTerm(4, 20, 0)
	spy := &spyDelegate{}
	term.SetDelegate(spy)

	// A 'G'-led body far past the cap: puts must stop at exactly apcRawLimit — the buffer must not keep growing with the input.
	term.ApcStart()
	term.ApcPutSlice([]byte("G" + strings.Repeat("QUJD", 8192))) // 32KiB body
	if got := len(term.apcBuf); got != apcRawLimit() {
		t.Fatalf("mid-stream accumulator len = %d, want exactly apcRawLimit %d", got, apcRawLimit())
	}
	term.ApcEnd()
	if got := len(term.apcBuf); got != 0 {
		t.Fatalf("ApcEnd left %d bytes in the accumulator, want drained", got)
	}
	if len(spy.unknowns) != 1 {
		t.Fatalf("want exactly 1 unknown record for the overflowed body, got %d: %+v", len(spy.unknowns), spy.unknowns)
	}
	if rec := spy.unknowns[0]; rec.kind != KindApc || !strings.HasPrefix(rec.name, "APC G") {
		t.Fatalf("overflow record = %+v, want KindApc with an \"APC G\" preview", rec)
	}

	// The overflow must not poison the next sequence: a small legitimate kitty query (a=q) still parses and answers on the PTY.
	var pty bytes.Buffer
	term.SetPTYWriter(&pty)
	term.ApcStart()
	term.ApcPutSlice([]byte("Gi=31,a=q"))
	term.ApcEnd()
	if len(spy.unknowns) != 1 {
		t.Fatalf("legit query after overflow produced unknown records: %+v", spy.unknowns)
	}
	if !bytes.HasPrefix(pty.Bytes(), []byte("\x1b_G")) {
		t.Fatalf("legit query after overflow got no PTY reply, pty=%q", pty.String())
	}

	// ApcPut (the rare per-byte path) is capped by the same ceiling.
	term.ApcStart()
	for i := 0; i < 3*apcRawLimit(); i++ {
		term.ApcPut('A')
	}
	if got := len(term.apcBuf); got != apcRawLimit() {
		t.Fatalf("ApcPut accumulator len = %d, want exactly apcRawLimit %d", got, apcRawLimit())
	}
	term.ApcEnd()
	if len(spy.unknowns) != 2 {
		t.Fatalf("want the second overflow recorded, got %d unknowns: %+v", len(spy.unknowns), spy.unknowns)
	}
}

// TestApcAccumulatorReleasesLargeBacking pins the APC retention cap: a huge body releases its scratch backing on reset.
func TestApcAccumulatorReleasesLargeBacking(t *testing.T) {
	term := newTerm(4, 20, 0)
	term.ApcStart()
	term.ApcPutSlice(bytes.Repeat([]byte{'A'}, apcRetainCap+1))
	term.ApcAbort()
	if term.apcBuf != nil {
		t.Fatalf("oversized APC backing retained cap=%d", cap(term.apcBuf))
	}
	term.ApcStart()
	term.ApcPutSlice([]byte("Gx;"))
	term.ApcAbort()
	if cap(term.apcBuf) == 0 {
		t.Fatal("small APC backing released")
	}
}
