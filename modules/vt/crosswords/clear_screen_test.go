package crosswords

import "testing"

func TestClearScreenHomeClearsPendingWrap(t *testing.T) {
	term := newTerm(4, 5, 10)
	feed(term, "abcde")
	if !term.grid.CursorShouldWrap() {
		t.Fatal("expected pending wrap after filling the last column")
	}
	term.ClearScreenHome()
	if term.grid.CursorShouldWrap() {
		t.Fatal("ClearScreenHome left a pending wrap")
	}
	feed(term, "X")
	if pos := term.grid.CursorPos(); pos.Row != 0 || pos.Col != 1 {
		t.Fatalf("cursor=%v want (0,1)", pos)
	}
}

func TestClearScrollbackWhileAltScreenActive(t *testing.T) {
	term := newTerm(4, 5, 10)
	feed(term, "a\r\nb\r\nc\r\nd\r\ne\r\nf")
	if term.mainGrid.HistorySize() == 0 {
		t.Fatal("expected scrollback before switching screens")
	}
	feed(term, "\x1b[?1049h")
	term.ClearScrollback()
	if got := term.mainGrid.HistorySize(); got != 0 {
		t.Fatalf("main history=%d want 0", got)
	}
	feed(term, "\x1b[?1049l")
	if got := term.mainGrid.HistorySize(); got != 0 {
		t.Fatalf("main history after switching back=%d want 0", got)
	}
}
