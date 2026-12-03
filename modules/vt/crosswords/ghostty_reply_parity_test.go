package crosswords

import "testing"

// ghostty_reply_parity_test.go — device_status/DA/DECRQM reply-byte deltas (core covered by dsr_test.go; on red fix the code or anchor the NB).

// Upstream device_status.zig "order" — the dispatch table does not cross-wire: param 0 stays silent, each of the five identities takes its own arm.
func TestGhosttyReplyDispatchIntegrity(t *testing.T) {
	term, pty := newTermW(24, 80, 0)
	feed(term, "\x1b[n\x1b[?n") // param 0: neither DSR nor DECXCPR has an arm, stays silent
	if got := pty.String(); got != "" {
		t.Fatalf("param-0 DSR answered: %q", got)
	}
	pty.Reset()
	feed(term, "\x1b[5n\x1b[6n\x1b[?6n\x1b[?996n\x1b[?998n")
	// OK / CPR / XCPR / 996 (unknown scheme, silent) / 998 (no visibility model, silent).
	want := "\x1b[0n\x1b[1;1R\x1b[?1;1R"
	if got := pty.String(); got != want {
		t.Fatalf("dispatch = %q, want %q", got, want)
	}
}

// Upstream device_attributes.zig five forms + "custom response" — NB: basco DA answers fixed constants, params never reshape it (divergence in the ledger).
func TestGhosttyReplyDAParamInvariant(t *testing.T) {
	term, pty := newTermW(24, 80, 0)
	feed(term, "\x1b[1c\x1b[>7c\x1b[=9c")
	want := "\x1b[?62;4;6;22;52c\x1b[>0;1;1c\x1bP!|00000000\x1b\\"
	if got := pty.String(); got != want {
		t.Fatalf("DA param-invariant = %q, want %q", got, want)
	}
}

// Upstream modes.zig "unsupported ANSI modes permanently reset" — basco answers 4 for the untracked family too (esctest/xterm arbitrated; 0 was the old reply).
func TestGhosttyReplyDECRQMAnsiPermanentlyReset(t *testing.T) {
	term, pty := newTermW(24, 80, 0)
	feed(term, "\x1b[1$p\x1b[19$p")
	want := "\x1b[1;4$y\x1b[19;4$y"
	if got := pty.String(); got != want {
		t.Fatalf("ANSI permanently-reset = %q, want %q", got, want)
	}
}

// Upstream modes.zig "Report.encode maximum size" — ?65535/?40 now answer 4 like the rest of the untracked family.
func TestGhosttyReplyDECRQMMaxNumberAndDECCOLM(t *testing.T) {
	term, pty := newTermW(24, 80, 0)
	feed(term, "\x1b[?65535$p\x1b[?40$p")
	want := "\x1b[?65535;4$y\x1b[?40;4$y"
	if got := pty.String(); got != want {
		t.Fatalf("DECRQM max/DECCOLM = %q, want %q", got, want)
	}
}

// Upstream "visibility reports" — NB: basco has no 2033/visibility model, everything stays silent (divergence in the ledger).
func TestGhosttyReplyVisibility2033ArmsDrain(t *testing.T) {
	term, pty := newTermW(24, 80, 0)
	feed(term, "\x1b[?2033h\x1b[?2033l")
	if got := pty.String(); got != "" {
		t.Fatalf("2033 arms answered: %q", got)
	}
	pty.Reset()
	feed(term, "\x1bc\x1b[?998n")
	if got := pty.String(); got != "" {
		t.Fatalf("RIS + ?998n answered: %q", got)
	}
}

// Upstream dcs.zig "XTGETTCAP command" — only ST terminates; BEL is a body put (everything ≤0x17 goes to Put).
func TestGhosttyReplyXTGETTCAPTerminators(t *testing.T) {
	term, pty := newTermW(24, 80, 0)
	// BEL does not terminate the DCS: the key gets polluted, replies stay silent.
	feed(term, "\x1bP+q616D\x07\x1b\\")
	if got := pty.String(); got != "" {
		t.Fatalf("BEL answered mid-body: %q", got)
	}
	// The 8-bit ST no longer terminates (OSC camp, RFC 0052 §2.5): 0x9C is payload,
	// the key is polluted and the request stays unanswered — same as ghostty current.
	pty.Reset()
	feed(term, "\x1bP+q616D\x9c")
	if got := pty.String(); got != "" {
		t.Fatalf("raw 0x9C answered: %q", got)
	}
	pty.Reset()
	feed(term, "\x1b\\")
	if got := pty.String(); got != "" {
		t.Fatalf("polluted key answered: %q", got)
	}
	// The proper two-byte ST form still answers.
	pty.Reset()
	feed(term, "\x1bP+q616D\x1b\\")
	if got := pty.String(); got != "\x1bP1+r616D\x1b\\" {
		t.Fatalf("ESC \\ reply = %q", got)
	}
}
