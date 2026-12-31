package crosswords

// deccolm_resize_test.go pins DECCOLM's ?40 gate, resize requests and RIS reset request.

import (
	"testing"

	"github.com/antgroup/hugescm/modules/vt/grid"
)

func TestDECCOLMRequiresMode40(t *testing.T) {
	term, spy, pty := newSpyTerm(5, 10, 0)
	feed(term, "\x1b[2;4rAB\x1b[?3h")
	if term.mode.Has(ModeColumn132) {
		t.Fatal("?3h set 132-column mode without ?40")
	}
	if term.grid.CursorPos() != grid.NewPos(0, 2) {
		t.Fatalf("cursor moved: %v", term.grid.CursorPos())
	}
	if len(spy.resizes) != 0 {
		t.Fatalf("?3h without ?40 requested resize: %+v", spy.resizes)
	}
	feed(term, "\x1b[?3$p")
	if got, want := pty.String(), "\x1b[?3;2$y"; got != want {
		t.Fatalf("DECRQM ?3 = %q, want %q", got, want)
	}
}

func TestDECCOLMMode40RequestsResize(t *testing.T) {
	term, spy, pty := newSpyTerm(5, 10, 0)
	feed(term, "AB\x1b[?40h\x1b[?3h")
	if got := term.Format(FormatOptionsPlain()); got != "" {
		t.Fatalf("DECCOLM left %q, want empty", got)
	}
	if pos := term.grid.CursorPos(); pos.Row != 0 || pos.Col != 0 {
		t.Fatalf("DECCOLM cursor = %v, want home", pos)
	}
	if !term.mode.Has(ModeColumn132) {
		t.Fatal("DECCOLM did not record 132 columns")
	}
	feed(term, "\x1b[?40$p\x1b[?3$p")
	if got, want := pty.String(), "\x1b[?40;1$y\x1b[?3;1$y"; got != want {
		t.Fatalf("DECRQM ?40/?3 = %q, want %q", got, want)
	}
	feed(term, "\x1b[?3l")
	if len(spy.resizes) != 2 || spy.resizes[0] != (ResizeRequest{Rows: 0, Columns: 132}) || spy.resizes[1] != (ResizeRequest{Rows: 0, Columns: 80}) {
		t.Fatalf("resize requests = %+v, want 132 then 80 columns", spy.resizes)
	}
}

func TestRISRequests80AfterDECCOLM(t *testing.T) {
	term, spy, _ := newSpyTerm(5, 10, 0)
	feed(term, "\x1b[?40h\x1b[?3h\x1bc")
	if len(spy.resizes) != 2 || spy.resizes[1] != (ResizeRequest{Rows: 0, Columns: 80}) {
		t.Fatalf("RIS resize requests = %+v, want DECCOLM 132 then RIS 80", spy.resizes)
	}
	if term.mode.Has(ModeEnableMode3 | ModeColumn132) {
		t.Fatal("RIS left ?40 or 132-column mode set")
	}
}
