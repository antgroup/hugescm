package crosswords

import (
	"bytes"
	"strings"
	"testing"

	"github.com/antgroup/hugescm/modules/vt/crosswords/grid"
)

// ghostty_stream_core_parity_test.go - upstream stream_terminal.zig deltas.

// Upstream "render hold fires on sync-output transitions only".
func TestGhosttySyncHoldTerminalOwnedTransitions(t *testing.T) {
	term := newTerm(4, 20, 0)
	advance(term, "\x1b[?2026h") // arm the sync window (live entry path)
	spy := &spyDelegate{}
	term.SetDelegate(spy)

	// upstream answers ?2026s/r immediately; crane save/restores silently and the restore
	// re-arms the armed window through the same interception as ?h/?l.
	feed(term, "\x1b[?2026s\x1b[?2026r")
	if _, pending := term.SyncTimeout(); !pending {
		t.Fatal("?2026s/r must not close the sync window (NB: upstream restore closes hold right away)")
	}
	if len(spy.unknowns) != 0 {
		t.Fatalf("?2026s/r fan-out=%d, want 0 (XTSAVE/XTRESTORE are handled)", len(spy.unknowns))
	}
	// RIS: upstream closes hold immediately; basco keeps the window (NB).
	feed(term, "\x1bc")
	if _, pending := term.SyncTimeout(); !pending {
		t.Fatal("RIS must not close the sync window (NB: upstream full reset closes hold)")
	}
	// upstream closes hold on resize; basco SetSize leaves the window alone.
	term.SetSize(4, 20)
	if _, pending := term.SyncTimeout(); !pending {
		t.Fatal("SetSize must not close the sync window (NB: upstream resize closes hold)")
	}
	// Printing stays clean after the window is stopped.
	term.StopSync()
	feed(term, "K")
	assertRow(t, term, 0, "K", "terminal usable after the RIS/resize round")
}

// Upstream "resize reports/suppresses mode 2048": SetSize is silent.
func TestGhosttyResize2048CanonicalSilence(t *testing.T) {
	term, _, pty := newSpyTerm(24, 80, 0)
	term.SetCellSize(9, 18, 720, 432, 1)
	feed(term, "\x1b[?2048h") // enable reports the already-committed geometry
	pty.Reset()
	term.SetSize(40, 100)
	if got := pty.String(); got != "" {
		t.Fatalf("armed SetSize wrote to the pty: %q (NB: upstream reports \\x1b[48;40;100;…t on resize)", got)
	}
	if got := term.grid.ScreenLines(); got != 40 {
		t.Fatalf("lines after resize=%d, want 40", got)
	}
	if term.scrollStart != 0 || term.scrollEnd != grid.Line(40) {
		t.Fatalf("scroll region after resize=%d..%d, want 0..40 (unconditional reset)", term.scrollStart, term.scrollEnd)
	}
}

// Upstream "DECRQSS/XTGETTCAP without write effect is ignored".
func TestGhosttyDCSReplySeamsWithoutWriter(t *testing.T) {
	term := newTerm(4, 20, 0)             // no pty writer
	feed(term, "\x1bP$qm\x1b\\")          // DECRQSS: silent
	feed(term, "\x1bP+q536D756C78\x1b\\") // XTGETTCAP Smulx: silent
	feed(term, "\x1bP+q536D756C78")       // truncated DCS
	feed(term, "\x1b\\")                  // a closing ST terminates the session
	feed(term, "after")
	assertRow(t, term, 0, "after", "terminal usable after the no-writer DCS round")
	// Answers normally once the writer is reattached (session intact).
	pty := &bytes.Buffer{}
	term.SetPTYWriter(pty)
	feed(term, "\x1bP+q616D\x1b\\")
	if got, want := pty.String(), "\x1bP1+r616D\x1b\\"; got != want {
		t.Fatalf("am with the writer reattached = %q, want %q", got, want)
	}
}

// Upstream "DECRQSS responses" oversized arm: truncate at 16 bytes, nack.
func TestGhosttyDECRQSSOversizedNack(t *testing.T) {
	term, _, pty := newSpyTerm(4, 20, 0)
	feedDCS(t, term, "\x1bP$q"+strings.Repeat("x", 20)+"\x1b\\")
	if got, want := pty.String(), "\x1bP0$r\x1b\\"; got != want {
		t.Fatalf("oversized DECRQSS = %q, want nack %q (basco's current behavior)", got, want)
	}
	pty.Reset()
	feedDCS(t, term, "\x1bP$qm\x1b\\")
	if got, want := pty.String(), "\x1bP1$r0m\x1b\\"; got != want {
		t.Fatalf("m after the oversized round = %q, want %q (next DCS unaffected)", got, want)
	}
}

// Upstream "SGR with several attributes interns one style".
func TestGhosttySGRMultiAttrInternsOneStyle(t *testing.T) {
	term := newTerm(4, 40, 0)
	feed(term, "\x1b[31mA") // warm-up
	base := term.grid.StyleTableLen()
	feed(term, "\x1b[0;1;3;4;38;2;10;20;30;48;5;200mBC")
	if got := term.grid.StyleTableLen(); got != base+1 {
		t.Fatalf("table length after the multi-attribute burst=%d, want %d (one intern)", got, base+1)
	}
	st := term.grid.StyleContent(term.grid.CursorTemplate().StyleID())
	if !st.Flags.Has(grid.FlagBold) || !st.Flags.Has(grid.FlagItalic) || !st.Flags.Has(grid.FlagUnderline) {
		t.Fatalf("burst style flags=%+v, want bold+italic+underline", st.Flags)
	}
	if st.FG != (grid.Color{Kind: grid.ColorSpec, R: 10, G: 20, B: 30}) {
		t.Fatalf("burst FG=%+v, want rgb(10,20,30)", st.FG)
	}
	if st.BG != (grid.Color{Kind: grid.ColorIndexed, Index: 200}) {
		t.Fatalf("burst BG=%+v, want palette(200)", st.BG)
	}
	id := term.grid.CursorTemplate().StyleID()
	for _, col := range []int{1, 2} {
		if got := cellAt(term, 0, grid.Column(col)).StyleID(); got != id {
			t.Fatalf("BC cell(%d) style id=%d, want the pen's %d", col, got, id)
		}
	}
	// A keeps its own red; the two ids do not bleed into each other.
	if a := cellAt(term, 0, grid.Column(0)).StyleID(); a == id {
		t.Fatal("cell A picked up the burst style id")
	}
	if got := term.grid.StyleContent(cellAt(term, 0, grid.Column(0)).StyleID()).FG; got != (grid.Color{Kind: grid.ColorNamed, Named: grid.NamedRed}) {
		t.Fatalf("cell A FG=%+v, want red", got)
	}
	// re-sending the burst reuses the id; the table does not grow.
	feed(term, "\x1b[0;1;3;4;38;2;10;20;30;48;5;200m")
	feed(term, "D")
	if got := term.grid.StyleTableLen(); got != base+1 {
		t.Fatalf("re-sent burst interns again: table length=%d, want %d (the same value does not grow the table)", got, base+1)
	}
	if got := cellAt(term, 0, grid.Column(3)).StyleID(); got != id {
		t.Fatalf("cell D style id=%d, want reused %d", got, id)
	}
	// back to default: style 0, in-use entries are not freed.
	feed(term, "\x1b[1;0mE")
	if got := cellAt(term, 0, grid.Column(4)).StyleID(); got != 0 {
		t.Fatalf("cell E style id=%d, want 0 (default pen)", got)
	}
	if got := term.grid.StyleTableLen(); got != base+1 {
		t.Fatalf("table length after reset=%d, want %d (in-use entries are not freed)", got, base+1)
	}
}

// upstream: continuation rebuilds standard stream, no dup effects.
func TestGhosttySplitChunksNoDuplicateEffects(t *testing.T) {
	term, d, pty := newCountingTerm(4, 20)
	segs := []string{
		"A\n\x07",                // print + LF + bell
		"\x1b]2;ti", "tle\x1b\\", // OSC 2 split across chunks
		"\x1b[5", "n", // DSR split across chunks
		"\x1b]9;bo", "dy\x1b\\", // OSC 9 split across chunks
		"\x1b]52;c;aGk=\x1b\\", // OSC 52 store
	}
	for _, s := range segs {
		term.Advance([]byte(s))
	}
	if d.calls != 1 {
		t.Fatalf("title fan-out=%d, want 1 (no duplicates across chunks)", d.calls)
	}
	if !d.bell {
		t.Fatal("BEL did not fan out (or a duplicate got lost)")
	}
	if got := strings.Count(pty.String(), "\x1b[0n"); got != 1 {
		t.Fatalf("DSR reply count=%d, want 1", got)
	}
	if d.notifyT != "" || d.notifyB != "body" {
		t.Fatalf("notification title=%q body=%q, want empty title/body", d.notifyT, d.notifyB)
	}
	feed(term, "Z")
	assertRow(t, term, 1, " Z", "terminal usable after the chunked round (LF keeps the column)")
}

// Upstream "charsets": G0 DEC special, locking shifts, ASCII reset.
func TestGhosttyCharsetsG0DecSpecial(t *testing.T) {
	term := newTerm(2, 10, 0)
	feed(term, "\x1b(0`")
	assertRow(t, term, 0, "◆", "G0 DEC special ` → ◆")
	feed(term, "\x1b(Ba")
	assertRow(t, term, 0, "◆a", "prints normally after the ASCII reset")
}

// Upstream "modes"+"full reset": ?7l/?7h wrap; RIS resets cursor/region.
func TestGhosttyModesWraparoundAndFullReset(t *testing.T) {
	term := newTerm(4, 20, 0)
	if !term.mode.Has(ModeLineWrap) {
		t.Fatal("wraparound should default to on")
	}
	feed(term, "\x1b[?7l")
	if term.mode.Has(ModeLineWrap) {
		t.Fatal("?7l did not clear wraparound")
	}
	feed(term, "\x1b[?7h")
	if !term.mode.Has(ModeLineWrap) {
		t.Fatal("?7h did not set wraparound")
	}
	feed(term, "\x1b[2;3r\x1b[?7l\x1b]2;t\x07\x1bc")
	if term.scrollStart != 0 || term.scrollEnd != grid.Line(4) {
		t.Fatalf("scroll region after RIS=%d..%d, want 0..4", term.scrollStart, term.scrollEnd)
	}
	if !term.mode.Has(ModeLineWrap) {
		t.Fatal("RIS did not reset wraparound")
	}
	if term.title != "" {
		t.Fatalf("RIS did not clear the title: %q", term.title)
	}
	if p := term.grid.CursorPos(); p.Row != 0 || p.Col != 0 {
		t.Fatalf("cursor after RIS=%v, want (0,0)", p)
	}
}
