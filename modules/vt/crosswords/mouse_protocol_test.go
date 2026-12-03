package crosswords

import (
	"testing"
)

// X10 mouse mode (private mode 9) displaces the other reporting protocols: ?9h sets X10 + MOUSE_MODE; ?1000h supersedes X10; ?9h re-displaces 1000; ?9l clears MOUSE_MODE entirely.
func TestX10MouseModeDisplacesTheOtherProtocols(t *testing.T) {
	term := newTerm(10, 10, 10)
	feed(term, "\x1b[?9h")
	if !term.mode.Has(ModeMouseReportX10) || term.mode&ModeMouse == 0 {
		t.Fatalf("?9h: X10=%v MOUSE_MODE intersect=%v", term.mode.Has(ModeMouseReportX10), term.mode&ModeMouse != 0)
	}
	feed(term, "\x1b[?1000h")
	if term.mode.Has(ModeMouseReportX10) || !term.mode.Has(ModeMouseReportClick) {
		t.Fatal("?1000h did not supersede X10 with click reporting")
	}
	feed(term, "\x1b[?9h")
	if !term.mode.Has(ModeMouseReportX10) || term.mode.Has(ModeMouseReportClick) {
		t.Fatal("?9h did not re-displace 1000")
	}
	feed(term, "\x1b[?9l")
	if term.mode&ModeMouse != 0 {
		t.Fatal("?9l left MOUSE_MODE intersecting")
	}
}

// Resetting one protocol while another is active turns reporting off: the four are one setting and a reset cannot name a protocol to fall back to.

// Resetting one protocol while another is active turns reporting off: the four are one setting and a reset cannot name a protocol to fall back to.
func TestResettingAnyMouseProtocolClearsReporting(t *testing.T) {
	sets := []string{"\x1b[?9h", "\x1b[?1000h", "\x1b[?1002h", "\x1b[?1003h"}
	resets := []string{"\x1b[?9l", "\x1b[?1000l", "\x1b[?1002l", "\x1b[?1003l"}
	for _, set := range sets {
		for _, reset := range resets {
			term := newTerm(10, 10, 10)
			feed(term, set)
			if term.mode&ModeMouse == 0 {
				t.Fatalf("%q did not turn reporting on", set)
			}
			feed(term, reset)
			if term.mode&ModeMouse != 0 {
				t.Fatalf("%q left reporting on after %q", reset, set)
			}
		}
	}
}

// DECRQM answers for X10 (mode 9): 2 (reset) before ?9h, 1 (set) after.

// DECRQM answers for X10 (mode 9): 2 (reset) before ?9h, 1 (set) after.
func TestX10MouseModeAnswersDECRQM(t *testing.T) {
	term, _, pty := newSpyTerm(10, 10, 10)
	feed(term, "\x1b[?9$p")
	if got := pty.String(); got != "\x1b[?9;2$y" {
		t.Fatalf("DECRQM ?9 reset reply=%q want %q", got, "\x1b[?9;2$y")
	}
	pty.Reset()
	feed(term, "\x1b[?9h\x1b[?9$p")
	if got := pty.String(); got != "\x1b[?9;1$y" {
		t.Fatalf("DECRQM ?9 set reply=%q want %q", got, "\x1b[?9;1$y")
	}
}

// DECSET ?2027 (grapheme cluster processing): default-on, DECRST/DECSET round-trip, named-mode resolution, shared across screens, RIS restores the default-on (the consumer-opt-out-survives-RIS sub-assertion is dropped — basco has no persistent consumer config knob; RIS always restores ModeDefault where ?2027 is on).
