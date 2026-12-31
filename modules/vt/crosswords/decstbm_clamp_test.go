package crosswords

import "testing"

// decstbm_clamp_test.go — DECSTBM clamps each endpoint before rejecting a degenerate region, so an out-of-range bottom can never collapse the region to zero height (which also made KSS1 snapshots self-reject).

func TestDECSTBMOutOfRangeNeverZeroHeight(t *testing.T) {
	cases := []struct {
		seq           string
		wantStart     int
		wantEnd       int
		wantUnchanged bool
	}{
		{"\x1b[30;40r", 0, 4, true}, // both past bottom -> reject, keep full screen
		{"\x1b[0;0r", 0, 4, false},  // defaults -> full screen
		{"\x1b[3;99r", 2, 4, false}, // bottom clamps to 4 -> [2,4)
		{"\x1b[99;1r", 0, 4, true},  // top >= bottom after clamp -> reject
		{"\x1b[2;2r", 0, 4, true},   // single-line region rejected by existing posture
		{"\x1b[1;3r", 0, 3, false},  // valid partial region
	}
	for _, tc := range cases {
		term := newTerm(4, 10, 0)
		feed(term, "\x1b[2;2r") // start from a non-default region
		beforeStart, beforeEnd := term.scrollStart, term.scrollEnd
		feed(term, tc.seq)
		if tc.wantUnchanged {
			if term.scrollStart != beforeStart || term.scrollEnd != beforeEnd {
				t.Fatalf("%q changed region to [%d,%d), want unchanged [%d,%d)", tc.seq, term.scrollStart, term.scrollEnd, beforeStart, beforeEnd)
			}
		} else if int(term.scrollStart) != tc.wantStart || int(term.scrollEnd) != tc.wantEnd {
			t.Fatalf("%q region = [%d,%d), want [%d,%d)", tc.seq, term.scrollStart, term.scrollEnd, tc.wantStart, tc.wantEnd)
		}
		if term.scrollStart < 0 || term.scrollStart >= term.scrollEnd || int(term.scrollEnd) > term.grid.ScreenLines() {
			t.Fatalf("%q left invalid region [%d,%d) for %d rows", tc.seq, term.scrollStart, term.scrollEnd, term.grid.ScreenLines())
		}
		blob, ok := term.EncodeStateBinary()
		if !ok {
			t.Fatalf("%q EncodeStateBinary refused", tc.seq)
		}
		dst := New(4, 10, 0, CursorShapeBlock)
		if err := dst.ApplyStateBinary(blob); err != nil {
			t.Fatalf("%q ApplyStateBinary: %v", tc.seq, err)
		}
	}
}
