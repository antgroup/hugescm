package crosswords

import (
	"strings"
	"testing"

	"github.com/antgroup/hugescm/modules/vt/crosswords/grid"
)

// xtgettcap_anchor_test.go — the behavioral half of the XTGETTCAP audit: every high-frequency capability in xtgettcapTable is pinned by exercising the REAL sequence and asserting the terminal's REAL behavior. If a capability is ever removed or regresses, these fail BEFORE the table starts advertising something crane no longer does (the table alone cannot know). Entries not pinned here fall under either the xtgettcap wire tests (xtgettcap_test.go) or existing behavior tests elsewhere (underlines: sgr_test.go; alt screen / line wrap: modes tests; the table's own ordering: TestXTGETTCAPTableInvariant).

func TestCapAnchorSync2026(t *testing.T) {
	// Sync's DECSET ?2026 arm/ESU really gates presentation (terminal_sync.go).
	term := newTerm(2, 12, 0)
	advance(term, "\x1b[?2026h")
	advance(term, "AB")
	if got := strings.TrimSpace(string(rowRunes(term, 0))); got != "" {
		t.Fatalf("?2026 arm did not buffer: %q", got)
	}
	advance(term, "\x1b[?2026l")
	assertRow(t, term, 0, "AB", "?2026 ESU flush")
}

func TestCapAnchorDirectColor(t *testing.T) {
	// Tc/RGB (SGR 38;2/48;2) and Co (38;5) land on the template as real colors.
	term, _, _ := newSpyTerm(2, 8, 0)
	feed(term, "\x1b[48;2;10;20;30;38;5;196;4:3;58;2;1;2;3m")
	st := term.grid.PenStyle()
	if st.BG != (grid.Color{Kind: grid.ColorSpec, R: 10, G: 20, B: 30}) {
		t.Fatalf("48;2 bg = %+v", st.BG)
	}
	if st.FG != (grid.Color{Kind: grid.ColorIndexed, Index: 196}) {
		t.Fatalf("38;5 fg = %+v", st.FG)
	}
	// Su/Smulx (4:3 curl) and Setulc (58) ride the same template.
	if st.Flags&grid.FlagUndercurl == 0 {
		t.Fatal("4:3 did not set FlagUndercurl")
	}
	if st.UnderlineColor != (grid.Color{Kind: grid.ColorSpec, R: 1, G: 2, B: 3}) {
		t.Fatalf("58 underline color = %+v", st.UnderlineColor)
	}
}

func TestCapAnchorBoldDim(t *testing.T) {
	// bold (SGR 1) / dim (SGR 2) + their joint cancel (22).
	term, _, _ := newSpyTerm(2, 8, 0)
	feed(term, "\x1b[1;2m")
	if f := term.grid.PenStyle().Flags; f&(grid.FlagBold|grid.FlagDim) != grid.FlagBold|grid.FlagDim {
		t.Fatalf("1;2 flags = %+v", f)
	}
	feed(term, "\x1b[22m")
	if f := term.grid.PenStyle().Flags; f&(grid.FlagBold|grid.FlagDim) != 0 {
		t.Fatalf("22 left bold/dim: %+v", f)
	}
}

func TestCapAnchorCbtBackTab(t *testing.T) {
	// cbt/kcbt (CSI Z) steps back to the previous tab stop.
	term, _, _ := newSpyTerm(2, 24, 0)
	feed(term, "\x1b[13G") // 0-indexed col 12
	if col := term.grid.CursorPos().Col; col != 12 {
		t.Fatalf("goto col 12: %d", col)
	}
	feed(term, "\x1b[Z") // previous stop (default 8s) → col 8.
	if col := term.grid.CursorPos().Col; col != 8 {
		t.Fatalf("back-tab landed at %d, want 8", col)
	}
}

func TestCapAnchorIndnScrollUp(t *testing.T) {
	// indn (CSI S) scrolls the content up, blanks in at the bottom (the direction ghostty's indn = CSI Ps S and xterm's SU agree on).
	term := newTerm(3, 8, 0)
	feed(term, "aa\r\nbb\r\ncc\x1b[1S")
	assertRow(t, term, 0, "bb", "CSI S moved content up")
	assertRow(t, term, 1, "cc", "CSI S second row")
	assertRow(t, term, 2, "", "CSI S blank bottom row")
}

func TestCapAnchorDecscusrSsSe(t *testing.T) {
	// Ss (DECSCUSR Ps SP q) sets shape+blink; Se (Ps=0) resets both.
	term, _, _ := newSpyTerm(2, 8, 0)
	feed(term, "\x1b[3 q") // Ss: blinking underline.
	if term.cursorShape != CursorShapeUnderline || !term.blinkingCursor {
		t.Fatalf("Ps=3 shape=%v blink=%v", term.cursorShape, term.blinkingCursor)
	}
	feed(term, "\x1b[6 q") // Ss: steady beam.
	if term.cursorShape != CursorShapeBeam || term.blinkingCursor {
		t.Fatalf("Ps=6 shape=%v blink=%v", term.cursorShape, term.blinkingCursor)
	}
	feed(term, "\x1b[0 q") // Se: reset to the configured default.
	if term.cursorShape != CursorShapeBlock || term.blinkingCursor {
		t.Fatalf("Ps=0 reset shape=%v blink=%v", term.cursorShape, term.blinkingCursor)
	}
}

func TestCapAnchorFocusReporting(t *testing.T) {
	// fe/fd (DECSET ?1004) arm the ModeFocusInOut gate the kxIN/kxOUT replies (the FocusReport producer) key off.
	term, _, _ := newSpyTerm(2, 8, 0)
	if term.mode.Has(ModeFocusInOut) {
		t.Fatal("?1004 on by default")
	}
	feed(term, "\x1b[?1004h")
	if !term.mode.Has(ModeFocusInOut) {
		t.Fatal("fe did not arm ?1004")
	}
	feed(term, "\x1b[?1004l")
	if term.mode.Has(ModeFocusInOut) {
		t.Fatal("fd did not clear ?1004")
	}
}

func TestCapAnchorXT_DA1_XTVERSION(t *testing.T) {
	// XT (DA1) answers the tcell-probed attribute list; XR (XTVERSION) answers the name report.
	term, _, pty := newSpyTerm(2, 8, 0)
	feed(term, "\x1b[c")
	if got, want := pty.String(), "\x1b[?62;4;6;22;52c"; got != want {
		t.Fatalf("DA1 = %q, want %q", got, want)
	}
	pty.Reset()
	feed(term, "\x1b[>0q")
	if got, want := pty.String(), "\x1bP>|crane "+CrosswordsVersion+"\x1b\\"; got != want {
		t.Fatalf("XTVERSION = %q, want %q", got, want)
	}
}

func TestCapAnchorMs_OSC52(t *testing.T) {
	// Ms (OSC 52) really stores the clipboard payload through the delegate (base64("hello"), BEL-terminated; a store never answers back).
	term, spy, pty := newSpyTerm(2, 8, 0)
	feed(term, "\x1b]52;c;aGVsbG8=\x07")
	if got := pty.String(); got != "" {
		t.Fatalf("OSC 52 store wrote a reply: %q", got)
	}
	if spy.storeK != ClipboardClipboard || spy.storeT != "hello" {
		t.Fatalf("OSC 52 store kind=%v text=%q", spy.storeK, spy.storeT)
	}
}
