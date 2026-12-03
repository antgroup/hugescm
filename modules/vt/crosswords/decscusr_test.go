package crosswords

import "testing"

// scusrWant asserts the live cursor shape/blink pair after a DECSCUSR feed.
func scusrWant(t *testing.T, term *Crosswords, shape CursorShape, blink bool, msg string) {
	t.Helper()
	if got := term.CursorShape(); got != shape {
		t.Fatalf("%s: cursor shape = %v, want %v", msg, got, shape)
	}
	if term.blinkingCursor != blink {
		t.Fatalf("%s: cursor blink = %v, want %v", msg, term.blinkingCursor, blink)
	}
}

// Ghostty "stream: DECSCUSR" verbatim: an id-less `SP q` resets to the default style, `1 q` is a blinking block, and the invalid `? 0 q` prefix form is ignored by the handler (state unchanged).
func TestDecscusrStreamSpaceFinal(t *testing.T) {
	term := newTerm(24, 80, 0)

	feed(term, "\x1b[ q") // no param → DECSCUSR 0 semantics
	scusrWant(t, term, CursorShapeBlock, false, "SP q with no param resets to default")

	feed(term, "\x1b[1 q")
	scusrWant(t, term, CursorShapeBlock, true, "DECSCUSR 1 → blinking block")

	// Ghostty: "Invalid and ignored by the handler" — the `?`-paramed form must not touch shape or blink (the `CSI ? 0 q` clamp).
	feed(term, "\x1b[?0 q")
	scusrWant(t, term, CursorShapeBlock, true, "CSI ? 0 SP q is ignored")
}

// Ghostty "stream: DECSCUSR without space": `CSI q` and `CSI 1q` (no SPACE intermediate) do not reach the cursor-style handler. Asserted here as "current shape/blink survive" from a distinct non-default state, which is the basco-shape of ghostty's null-handler assertion.
func TestDecscusrWithoutSpaceIgnored(t *testing.T) {
	term := newTerm(24, 80, 0)
	feed(term, "\x1b[5 q") // beam + blink, a non-default state to disturb
	scusrWant(t, term, CursorShapeBeam, true, "beam set before the no-space probes")

	feed(term, "\x1b[q")
	scusrWant(t, term, CursorShapeBeam, true, "bare CSI q (no space) is ignored")

	feed(term, "\x1b[1q")
	scusrWant(t, term, CursorShapeBeam, true, "CSI 1q (no space) is ignored")
}

// The full xterm DECSCUSR shape matrix: odd ids blink, even ids are steady. (Ghostty only names .default/.blinking_block in stream.zig; ids 2-6 follow the standard xterm mapping.)
func TestDecscusrShapeMatrix(t *testing.T) {
	for _, tc := range []struct {
		id    string
		shape CursorShape
		blink bool
	}{
		{"1", CursorShapeBlock, true},
		{"2", CursorShapeBlock, false},
		{"3", CursorShapeUnderline, true},
		{"4", CursorShapeUnderline, false},
		{"5", CursorShapeBeam, true},
		{"6", CursorShapeBeam, false},
	} {
		term := newTerm(24, 80, 0)
		term.blinkingCursor = true // a set id must overwrite whatever blink state
		feed(term, "\x1b["+tc.id+" q")
		scusrWant(t, term, tc.shape, tc.blink, "DECSCUSR "+tc.id+" q")
	}
}

// DECSCUSR 0 is the reset: back to the configured default shape with blink OFF — even when the current style was a blinking non-default one. Parameter 0 arrives either explicit (`0 q`) or elided (` q`).
func TestDecscusrZeroResetsToDefault(t *testing.T) {
	term := newTerm(24, 80, 0)
	for _, seq := range []string{"\x1b[0 q", "\x1b[ q"} {
		feed(term, "\x1b[5 q\x1b[4 q") // parked on a non-default steady style
		feed(term, seq)
		scusrWant(t, term, CursorShapeBlock, false, "DECSCUSR 0 via "+seq+" resets default")
	}
}

// Invalid ids (>= 7) and the invalid `?0` param form are full no-ops against a live non-default style — no shape write and no blink write (the handler arm returns untouched; the printf `\033[7 q` guard).
func TestDecscusrInvalidIdsAreNoOps(t *testing.T) {
	for _, id := range []string{"7", "9", "?0"} {
		term := newTerm(24, 80, 0)
		feed(term, "\x1b[5 q") // beam + blink
		feed(term, "\x1b["+id+" q")
		scusrWant(t, term, CursorShapeBeam, true, "DECSCUSR "+id+" q is a no-op")
	}
}

// TestSetCursorShapeLive pins the host-facing setter: it changes the
// live glyph and the default DECSCUSR 0 resets to.
func TestSetCursorShapeLive(t *testing.T) {
	term := newTerm(6, 20, 100)
	term.SetCursorShape(CursorShapeUnderline)
	scusrWant(t, term, CursorShapeUnderline, false, "host setter is live")
	feed(term, "\x1b[ q")
	scusrWant(t, term, CursorShapeUnderline, false, "DECSCUSR 0 resets to the host default")
}

// A multi-parameter DECSCUSR reads only the FIRST parameter group (xterm Ps shape): `CSI 2;1 q` is id 2 (block, steady), not id 1.
func TestDecscusrMultiParamTakesFirst(t *testing.T) {
	term := newTerm(24, 80, 0)
	feed(term, "\x1b[1 q\x1b[2;1 q")
	scusrWant(t, term, CursorShapeBlock, false, "CSI 2;1 SP q takes the first param")
}

// The DECRQSS dual entry: every DECSCUSR write must be readable back through `DCS $ q q ST` as `CSI Ps SP q` (blink → odd id, steady → even id), and reset/invalid writes don't invent a style. (dcs_decrqss_test.go already covers the default `2 q` and steady-underline `4 q` arms; the blinking and reset arms below complete ghostty's readback contract.)
func TestDecscusrDECRQSSReadback(t *testing.T) {
	for _, tc := range []struct {
		set  string // DECSCUSR applied before the readback; "" = fresh terminal
		want string // `DCS 1 $ r {n} q ST`
	}{
		{"", "\x1bP1$r2 q\x1b\\"}, // default block, steady
		{"\x1b[1 q", "\x1bP1$r1 q\x1b\\"},
		{"\x1b[3 q", "\x1bP1$r3 q\x1b\\"},
		{"\x1b[5 q", "\x1bP1$r5 q\x1b\\"},
		{"\x1b[6 q", "\x1bP1$r6 q\x1b\\"},
		// Reset to the configured default reads as the default id.
		{"\x1b[5 q\x1b[0 q", "\x1bP1$r2 q\x1b\\"},
	} {
		term, _, pty := newSpyTerm(24, 80, 0)
		if tc.set != "" {
			feed(term, tc.set)
		}
		pty.Reset()
		feedDCS(t, term, "\x1bP$q q\x1b\\")
		if got := pty.String(); got != tc.want {
			t.Fatalf("DECRQSS q after %q: reply %q, want %q", tc.set, got, tc.want)
		}
	}
}

func TestDECSCUSRInvalidPsIsNoOp(t *testing.T) {
	term := newTerm(2, 8, 0)
	feed(term, "\x1b[?12l") // blink OFF via DECSET 12 reset
	if term.blinkingCursor {
		t.Fatal("setup: blink should be off after ?12l")
	}

	// Invalid ids (7 = the reported live repro; 9; 0-prefixed garbage).
	feed(term, "\x1b[7 q")
	if term.blinkingCursor {
		t.Fatal("invalid DECSCUSR 7 flipped blinkingCursor on")
	}
	if term.cursorShape != CursorShapeBlock {
		t.Fatalf("invalid DECSCUSR 7 moved the shape to %v", term.cursorShape)
	}
	feed(term, "\x1b[9 q")
	if term.blinkingCursor || term.cursorShape != CursorShapeBlock {
		t.Fatalf("invalid DECSCUSR 9 changed state: shape=%v blink=%v", term.cursorShape, term.blinkingCursor)
	}

	// The valid set still lands (shape + blink parity together).
	feed(term, "\x1b[5 q") // beam, blinking
	if term.cursorShape != CursorShapeBeam || !term.blinkingCursor {
		t.Fatalf("DECSCUSR 5 = %v blink=%v, want beam+blinking", term.cursorShape, term.blinkingCursor)
	}
	feed(term, "\x1b[6 q") // beam, steady
	if term.cursorShape != CursorShapeBeam || term.blinkingCursor {
		t.Fatalf("DECSCUSR 6 = %v blink=%v, want beam+steady", term.cursorShape, term.blinkingCursor)
	}
	feed(term, "\x1b[1 q") // block, blinking
	if term.cursorShape != CursorShapeBlock || !term.blinkingCursor {
		t.Fatalf("DECSCUSR 1 = %v blink=%v, want block+blinking", term.cursorShape, term.blinkingCursor)
	}
	feed(term, "\x1b[0 q") // default shape + blink reset
	if term.cursorShape != term.defaultCursorShape || term.blinkingCursor {
		t.Fatalf("DECSCUSR 0 = %v blink=%v, want default+steady", term.cursorShape, term.blinkingCursor)
	}
}
