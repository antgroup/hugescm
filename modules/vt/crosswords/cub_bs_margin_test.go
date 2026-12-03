package crosswords

import (
	"testing"
)

// cub_bs_margin_test.go — port of the ghostty CUB/BS left-margin clamp (Terminal.zig cursorLeft, commit 53fb05c6e): plain-mode CUB and BS stop at the DECSLRM left margin; a cursor already LEFT of the margin clamps at the screen edge instead.
func TestCubStopsAtLeftMargin(t *testing.T) {
	term := newTerm(5, 5, 0)
	feed(term, slrm(3, 0)) // left margin col 2 (0-based)
	feed(term, cup(0, 3))
	feed(term, "\x1b[100D")
	feed(term, "X")
	if got, want := rowText(term, 0), "  X"; got != want {
		t.Fatalf("CUB must stop at the left margin: got %q, want %q", got, want)
	}
}

func TestCubLeftOfLeftMargin(t *testing.T) {
	term := newTerm(5, 5, 0)
	feed(term, slrm(4, 0)) // left margin col 3 (0-based)
	feed(term, cup(0, 2))  // already left of it
	feed(term, "\x1b[100D")
	feed(term, "X")
	if got, want := rowText(term, 0), "X"; got != want {
		t.Fatalf("CUB left of the margin clamps at the screen edge: got %q, want %q", got, want)
	}
}

func TestBSStopsAtLeftMargin(t *testing.T) {
	term := newTerm(5, 5, 0)
	feed(term, slrm(3, 0))
	feed(term, cup(0, 2))
	feed(term, "\b")
	feed(term, "X")
	if got, want := rowText(term, 0), "  X"; got != want {
		t.Fatalf("BS must stop at the left margin: got %q, want %q", got, want)
	}
}
