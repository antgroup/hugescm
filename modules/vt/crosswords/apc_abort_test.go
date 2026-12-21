package crosswords

import "testing"

// TestCanSubCancelsOSCClipboard — legacy RFC 0013 §1.2 (ghostty #14812 posture): a CAN inside an OSC cancels the command silently. The plain-OSC 52 family was the live hazard: the pre-fix parser dispatched the half-written command at the cancel byte, so a clipboard write landed with its payload never closed. Now: no store, no unknownSeq, and the machine keeps working.
func TestCanSubCancelsOSCClipboard(t *testing.T) {
	term, spy, _ := newSpyTerm(2, 20, 0)
	// CAN in the middle of an OSC 52 store payload (never closed).
	feed(term, "\x1b]52;c;aGVsbG8=\x18")
	if spy.storeT != "" || spy.storeK != 0 {
		t.Fatalf("a cancelled OSC 52 write landed: kind=%v text=%q", spy.storeK, spy.storeT)
	}
	if len(spy.unknowns) != 0 {
		t.Fatalf("cancel leaked unknownSeq: %+v", spy.unknowns)
	}
	// The state machine is clean: a well-formed OSC afterwards still works.
	feed(term, "\x1b]52;c;aGVsbG8=\x07")
	if spy.storeK != ClipboardClipboard || spy.storeT != "hello" {
		t.Fatalf("post-cancel store kind=%v text=%q", spy.storeK, spy.storeT)
	}
	// SUB cancels too; BEL does NOT (it terminates normally).
	spy.storeT = ""
	feed(term, "\x1b]52;c;aGVsbG8=\x1a")
	if spy.storeT != "" {
		t.Fatalf("SUB-cancelled write landed: %q", spy.storeT)
	}
}

// TestCanSubCancelsKittyAPC — the APC half (legacy RFC 0013 §1.2): CAN/SUB drops the half-written kitty command silently — no reply, no store, no unknownSeq (ApcAbort's contract); a BEL-terminated query afterwards still answers.
func TestCanSubCancelsKittyAPC(t *testing.T) {
	term, spy, pty := newSpyTerm(2, 20, 0)
	// a=q query, cancelled before its terminator: nothing may answer.
	feed(term, "\x1b_Gi=31,a=q,f=24,s=10,v=2\x18")
	if got := pty.String(); got != "" {
		t.Fatalf("cancelled APC answered via PTY: %q", got)
	}
	if len(spy.unknowns) != 0 {
		t.Fatalf("cancel leaked unknownSeq: %+v", spy.unknowns)
	}
	// Wipe the graphics store the cancel could never have reached.
	if placed := term.ReadGraphics(); len(placed) != 0 {
		t.Fatalf("cancelled APC stored graphics: %+v", placed)
	}
	// The machine responds normally afterwards (state reset verified).
	feed(term, "\x1b_Gi=31,a=q\x1b\\")
	if pty.String() == "" {
		t.Fatal("a real query after the cancel got no reply")
	}
	// SUB covers the same family.
	pty.Reset()
	feed(term, "\x1b_Gi=31,a=q,f=24,s=10,v=2\x1a")
	if got := pty.String(); got != "" {
		t.Fatalf("SUB-cancelled APC answered: %q", got)
	}
}
