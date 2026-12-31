package crosswords

import "testing"

// scroll_margin_cursor_test.go — CUU/CUD/CNL/CPL stop at the scroll margins the cursor starts on/inside of (xterm), and CBT drops a pending wrap.

func TestCUUCCUDStopAtScrollMargins(t *testing.T) {
	cases := []struct {
		name string
		in   string
		want gridPos
	}{
		{"cuu inside region stops at top", "\x1b[2;4r\x1b[3;1HA\x1b[5A", gridPos{1, 1}},
		{"cuu above region reaches screen top", "\x1b[3;5r\x1b[2;1H\x1b[10A", gridPos{0, 0}},
		{"cuu below region stops at top margin", "\x1b[2;3r\x1b[5;1H\x1b[10A", gridPos{1, 0}},
		{"cud inside region stops at bottom", "\x1b[1;3rA\x1b[10B", gridPos{2, 1}},
		{"cud below region reaches screen bottom", "\x1b[1;3r\x1b[4;1H\x1b[10B", gridPos{4, 0}},
		{"cud above region stops at bottom margin", "\x1b[3;4r\x1b[1;1H\x1b[10B", gridPos{3, 0}},
		{"cnl above region stops at bottom margin", "\x1b[3;4r\x1b[1;1H\x1b[10E", gridPos{3, 0}},
		{"cpl below region stops at top margin", "\x1b[2;3r\x1b[5;3H\x1b[10F", gridPos{1, 0}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			term := newTerm(5, 5, 0)
			feed(term, tc.in)
			pos := term.grid.CursorPos()
			if got := (gridPos{int(pos.Row), int(pos.Col)}); got != tc.want {
				t.Fatalf("%s: cursor=%v, want %v", tc.name, got, tc.want)
			}
		})
	}
}

type gridPos struct{ row, col int }

func TestBackwardTabDropsPendingWrap(t *testing.T) {
	term := newTerm(2, 10, 0)
	feed(term, "ABCDEFGHIJ") // fills row 0; cursor parks at col 9 with a pending wrap
	pos := term.grid.CursorPos()
	if int(pos.Col) != 9 || !term.grid.CursorShouldWrap() {
		t.Fatalf("setup: cursor=%v shouldWrap=%v, want col 9 armed", pos, term.grid.CursorShouldWrap())
	}
	feed(term, "\x1b[Z")
	if term.grid.CursorShouldWrap() {
		t.Fatal("CBT left the pending wrap armed")
	}
	if got := term.grid.CursorPos(); got.Row != 0 || int(got.Col) != 8 {
		t.Fatalf("CBT parked at %v, want row 0 col 8", got)
	}
}
