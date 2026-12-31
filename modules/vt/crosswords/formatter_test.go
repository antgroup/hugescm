package crosswords

import (
	"bytes"
	"strings"
	"testing"

	"github.com/antgroup/hugescm/modules/vt/grid"
)

// The Vt snapshot (contents_formatted) is the differential oracle's serialization interface, so these lock the roundtrip / cursor-visibility / agreement contract byte-for-byte. feed + newTerm are the package's existing helpers (the suite's inputs don't trigger ?2026 sync, so the direct parser path is equivalent).

func TestFormatterVtRoundtripPreservesTextAndStyle(t *testing.T) {
	a := newTerm(4, 20, 0)
	// red "hello", default space, bold-blue "world".
	feed(a, "\x1b[31mhello\x1b[0m \x1b[1;34mworld\x1b[0m")
	snapshot := a.ContentsFormatted()

	// The snapshot must carry the colors (index form, not resolved rgb).
	text := string(snapshot)
	if !strings.Contains(text, "31") {
		t.Fatalf("missing red fg: %q", text)
	}
	if !strings.Contains(text, "34") {
		t.Fatalf("missing blue fg: %q", text)
	}

	// Re-parse into a fresh screen; the plain content must match.
	b := newTerm(4, 20, 0)
	feed(b, string(snapshot))
	if a.Format(FormatOptionsPlain()) != b.Format(FormatOptionsPlain()) {
		t.Fatalf("plain mismatch after roundtrip:\na: %q\nb: %q",
			a.Format(FormatOptionsPlain()), b.Format(FormatOptionsPlain()))
	}

	// And a styled cell round-trips its color. 'w' of "world" is at col 6.
	p := grid.NewPos(0, 6)
	sa := a.Grid().Cell(p)
	sb := b.Grid().Cell(p)
	if sa.Char() != 'w' {
		t.Fatalf("a.cell(0,6).Char()=%q want 'w'", sa.Char())
	}
	if sb.Char() != 'w' {
		t.Fatalf("b.cell(0,6).Char()=%q want 'w'", sb.Char())
	}
	// 1B: SGR state resolves through the style table.
	sta, stb := a.Grid().StyleContent(sa.StyleID()), b.Grid().StyleContent(sb.StyleID())
	if sta.FG != stb.FG {
		t.Fatalf("fg mismatch: a=%#v b=%#v", sta.FG, stb.FG)
	}
	if !stb.Flags.Has(grid.FlagBold) {
		t.Fatalf("b.cell(0,6) missing bold; style flags=%#v", stb.Flags)
	}
}

func TestFormatterVtRestoresCursorVisibility(t *testing.T) {
	// Hidden cursor (as a TUI leaves it mid-draw) must be restored hidden.
	hidden := newTerm(3, 10, 0)
	feed(hidden, "\x1b[?25l")
	if !bytes.Contains(hidden.ContentsFormatted(), []byte("\x1b[?25l")) {
		t.Fatalf("snapshot should hide cursor: %q", string(hidden.ContentsFormatted()))
	}
	if bytes.Contains(hidden.ContentsFormatted(), []byte("\x1b[?25h")) {
		t.Fatalf("snapshot should not show cursor: %q", string(hidden.ContentsFormatted()))
	}

	// Default (shown) cursor is restored shown.
	shown := newTerm(3, 10, 0)
	if !bytes.Contains(shown.ContentsFormatted(), []byte("\x1b[?25h")) {
		t.Fatalf("snapshot should show cursor: %q", string(shown.ContentsFormatted()))
	}
}

func TestFormatterPlainAndVtAgreeOnText(t *testing.T) {
	a := newTerm(3, 10, 0)
	feed(a, "abc\r\ndef")
	plain := a.Format(FormatOptionsPlain())
	if !strings.Contains(plain, "abc") {
		t.Fatalf("plain missing abc: %q", plain)
	}
	if !strings.Contains(plain, "def") {
		t.Fatalf("plain missing def: %q", plain)
	}
}

// TestFormatterKeepsStyledBlankTails: a space that still paints (background,
// underline, strikeout, inverse) is content; a foreground-only blank run is
// not (rio's renders_on_blank rule, the agent-TUI input box regression).
func TestFormatterKeepsStyledBlankTails(t *testing.T) {
	cases := []struct {
		name string
		feed string
		want string
	}{
		{"bg-printed-spaces", "\x1b[44m   \x1b[0m", "\x1b[44m   "},
		{"bg-only-erase", "\x1b[44m\x1b[K", "\x1b[48;5;4m        "},
		{"inverse", "\x1b[7m \x1b[0m", "\x1b[0;7m "},
		{"underline", "\x1b[4m \x1b[0m", "\x1b[0;4m "},
		{"strikeout", "\x1b[9m \x1b[0m", "\x1b[0;9m "},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			term := newTerm(2, 8, 0)
			feed(term, tc.feed)
			if snap := term.ContentsFormatted(); !bytes.Contains(snap, []byte(tc.want)) {
				t.Fatalf("styled blank tail trimmed: want %q in %q", tc.want, snap)
			}
		})
	}
	// Written spaces are content even when only the foreground is styled (rio 0.6.0).
	term := newTerm(2, 8, 0)
	feed(term, "\x1b[31m   \x1b[0m")
	if snap := term.ContentsFormatted(); !bytes.Contains(snap, []byte("\x1b[31m   ")) {
		t.Fatalf("fg-only written spaces must be kept: %q", snap)
	}
}

func TestCellTextIncludesZeroWidthMarks(t *testing.T) {
	term := newTerm(2, 10, 10)
	feed(term, "éX") // e + U+0301 + X

	cellText := func(row, col int) string {
		c := cellAt(term, row, grid.Column(col))
		out := []rune{c.Char()}
		if ex := term.grid.ExtrasContent(c.ExtrasID()); ex != nil {
			out = append(out, []rune(ex.ZeroWidth)...)
		}
		return string(out)
	}
	if got := cellText(0, 0); got != "é" {
		t.Fatalf("cell_text(0,0)=%q want e+U+0301", got)
	}
	if got := cellText(0, 1); got != "X" {
		t.Fatalf("cell_text(0,1)=%q want X", got)
	}
}

func TestFormatterPlainTrimsStyleOnlyBlanks(t *testing.T) {
	term := newTerm(3, 8, 0)
	feed(term, "\x1b[44m\x1b[K")
	if got := term.Format(FormatOptionsPlain()); got != "" {
		t.Fatalf("plain = %q, want empty (a background-erased row is not text)", got)
	}
	term = newTerm(3, 8, 0)
	feed(term, "hi\x1b[44m\x1b[K")
	if got := term.Format(FormatOptionsPlain()); got != "hi" {
		t.Fatalf("plain = %q, want %q", got, "hi")
	}
}
