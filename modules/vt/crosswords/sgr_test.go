package crosswords

import (
	"bytes"
	"strings"
	"testing"

	"github.com/antgroup/hugescm/modules/vt/crosswords/grid"
)

// newTermW returns a Crosswords with a bytes.Buffer PTY writer so write-backs (DA / DSR / DECRQM / XTVERSION) are observable.
func newTermW(rows, cols, scrollback int) (*Crosswords, *bytes.Buffer) {
	t := newTerm(rows, cols, scrollback)
	buf := &bytes.Buffer{}
	t.SetPTYWriter(buf)
	return t, buf
}

// template resolves the live SGR pen (2A: the pending style value — reading the pen never resolves the template's id, which may lag until the next cell materializes).
func template(t *Crosswords) grid.Style {
	return t.grid.PenStyle()
}

func TestSGRReset(t *testing.T) {
	term := newTerm(2, 4, 0)
	feed(term, "\x1b[1;31mA")
	c := template(term)
	if !c.Flags.Has(grid.FlagBold) || c.FG != (grid.Color{Kind: grid.ColorNamed, Named: grid.NamedRed}) {
		t.Fatalf("after SGR 1;31m template=%+v", c)
	}
	feed(term, "\x1b[0m")
	c = template(term)
	if c.Flags != 0 || !c.FG.IsDefault() || !c.BG.IsDefault() {
		t.Fatalf("after SGR 0m template=%+v want all-clear", c)
	}
}

func TestSGRForegroundNamed256(t *testing.T) {
	term := newTerm(1, 4, 0)
	// Semicolon 256-color: 38;5;42 → ColorIndexed 42.
	feed(term, "\x1b[38;5;42m")
	if c := template(term).FG; c.Kind != grid.ColorIndexed || c.Index != 42 {
		t.Fatalf("FG=%+v want Indexed{42}", c)
	}
	// Truecolor: 38;2;255;0;255 → ColorSpec.
	feed(term, "\x1b[38;2;255;0;255m")
	if c := template(term).FG; c != (grid.Color{Kind: grid.ColorSpec, R: 255, G: 0, B: 255}) {
		t.Fatalf("FG=%+v want Spec{255,0,255}", c)
	}
}

func TestSGRColonColor(t *testing.T) {
	term := newTerm(1, 4, 0)
	// Colon truecolor: 38:2:255:0:255 → same as semicolon.
	feed(term, "\x1b[38:2:255:0:255m")
	if c := template(term).FG; c != (grid.Color{Kind: grid.ColorSpec, R: 255, G: 0, B: 255}) {
		t.Fatalf("colon FG=%+v want Spec{255,0,255}", c)
	}
	// Colon 256: 38:5:9 → Indexed 9.
	feed(term, "\x1b[38:5:9m")
	if c := template(term).FG; c.Kind != grid.ColorIndexed || c.Index != 9 {
		t.Fatalf("colon256 FG=%+v want Indexed{9}", c)
	}
}

func TestSGRUnderlineKinds(t *testing.T) {
	term := newTerm(1, 4, 0)
	feed(term, "\x1b[4m")
	if !template(term).Flags.Has(grid.FlagUnderline) {
		t.Fatal("SGR 4m should set FlagUnderline")
	}
	feed(term, "\x1b[4:3m")
	if !template(term).Flags.Has(grid.FlagUndercurl) || template(term).Flags.Has(grid.FlagUnderline) {
		t.Fatalf("SGR 4:3m should swap to Undercurl: %+v", template(term).Flags)
	}
	feed(term, "\x1b[24m") // CancelUnderline
	if template(term).Flags&grid.AllUnderlinesMask() != 0 {
		t.Fatalf("SGR 24m should clear all underlines: %+v", template(term).Flags)
	}
}

func TestSGRPrintCarriesStyle(t *testing.T) {
	term := newTerm(1, 4, 0)
	feed(term, "\x1b[31;4mA")
	cell := term.grid.Row(0).At(0)
	st := term.grid.StyleContent(cell.StyleID())
	if cell.Char() != 'A' || !st.Flags.Has(grid.FlagUnderline) ||
		st.FG != (grid.Color{Kind: grid.ColorNamed, Named: grid.NamedRed}) {
		t.Fatalf("printed cell=%+v style=%+v want A red underlined", cell, st)
	}
}

func TestModeInsert(t *testing.T) {
	term, _ := newTermW(1, 6, 0)
	// "AB" → A(0,0) B(0,1), cursor at col2. BS back to col1 (B's cell), enter insert mode, print X → B shifts right to col2, X at col1 → "AXB ".
	feed(term, "AB\x08\x1b[4hX")
	if got := string(rowRunes(term, 0)); got != "AXB   " {
		t.Fatalf("insert-mode print = %q want 'AXB   '", got)
	}
	feed(term, "\x1b[4l") // leave insert → full damage set
	if !term.fullDamage {
		t.Fatal("leaving insert mode should set fullDamage")
	}
}

func TestModeLineWrapOff(t *testing.T) {
	// 2 rows × 3 cols, default LineWrap ON.
	term := newTerm(2, 3, 0)
	if !term.mode.Has(ModeLineWrap) {
		t.Fatal("default LineWrap should be on")
	}
	feed(term, "\x1b[?7l") // turn wrap off
	if term.mode.Has(ModeLineWrap) {
		t.Fatal("?7l should clear LineWrap")
	}
	// ABC fits (3 chars, 3 cols). D exceeds: with wrap off the last cell is overwritten, no wrap to row1.
	feed(term, "ABCD")
	if got := string(rowRunes(term, 0)); got != "ABD" {
		t.Fatalf("wrap-off = %q want 'ABD' (D overwrote C)", got)
	}
	if got := strings.TrimRight(string(rowRunes(term, 1)), " "); got != "" {
		t.Fatalf("row1 should be blank, got %q", got)
	}
}

func TestModeOrigin(t *testing.T) {
	term := newTerm(4, 8, 0)
	if term.mode.Has(ModeOrigin) {
		t.Fatal("default Origin off")
	}
	feed(term, "\x1b[?6h") // origin on
	if !term.mode.Has(ModeOrigin) {
		t.Fatal("?6h should set Origin")
	}
	// With scroll region [1,3) and origin on, CUP row1 col1 maps to scrollStart+0 = row1. Set region first then goto.
	feed(term, "\x1b[2;3r") // region rows 2-3 (1-based) → [1,3)
	feed(term, "\x1b[1;1H")
	pos := term.grid.CursorPos()
	if pos.Row != 1 || pos.Col != 0 {
		t.Fatalf("origin-mode CUP 1;1 +region[2,3] → cursor=%v want (1,0)", pos)
	}
}

func TestModeShowCursorToggle(t *testing.T) {
	term := newTerm(1, 4, 0)
	if !term.mode.Has(ModeShowCursor) {
		t.Fatal("default ShowCursor on")
	}
	feed(term, "\x1b[?25l")
	if term.mode.Has(ModeShowCursor) {
		t.Fatal("?25l should clear ShowCursor")
	}
	feed(term, "\x1b[?25h")
	if !term.mode.Has(ModeShowCursor) {
		t.Fatal("?25h should set ShowCursor")
	}
}

func TestAltScreenRoundTrip(t *testing.T) {
	// Primary content survives a round-trip into/out of the alt screen; a write on the alt screen must not land on the primary.
	term := newTerm(2, 4, 0)
	feed(term, "AB\r\nCD")
	if term.mode.Has(ModeAltScreen) {
		t.Fatal("alt screen should be off by default")
	}
	feed(term, "\x1b[?1049h") // enter alt
	if !term.mode.Has(ModeAltScreen) {
		t.Fatal("?1049h should set AltScreen")
	}
	feed(term, "\x1b[HXY")    // home + write on the (blank) alt screen
	feed(term, "\x1b[?1049l") // leave alt → restore primary
	if term.mode.Has(ModeAltScreen) {
		t.Fatal("?1049l should clear AltScreen")
	}
	assertRow(t, term, 0, "AB", "primary row0 survives")
	assertRow(t, term, 1, "CD", "primary row1 survives")
}

func TestDA1(t *testing.T) {
	term, buf := newTermW(2, 4, 0)
	feed(term, "\x1b[c")
	if got := buf.String(); got != "\x1b[?62;4;6;22;52c" {
		t.Fatalf("DA1 = %q want %q", got, "\x1b[?62;4;6;22;52c")
	}
}

func TestDA1LegacyZ(t *testing.T) {
	// ESC Z is the legacy DA1 query form; reply matches CSI c.
	term, buf := newTermW(2, 4, 0)
	feed(term, "\x1bZ")
	if got := buf.String(); got != "\x1b[?62;4;6;22;52c" {
		t.Fatalf("ESC Z DA1 = %q", got)
	}
}

func TestDA2(t *testing.T) {
	term, buf := newTermW(2, 4, 0)
	feed(term, "\x1b[>c")
	got := buf.String()
	want := "\x1b[>0;" + itoaU16(uint16(versionNumber(CrosswordsVersion))) + ";1c"
	if got != want {
		t.Fatalf("DA2 = %q want %q", got, want)
	}
}

func TestDSRCursorPosition(t *testing.T) {
	term, buf := newTermW(5, 10, 0)
	feed(term, "\x1b[3;5H") // CUP → (2,4)
	buf.Reset()
	feed(term, "\x1b[6n")
	if got := buf.String(); got != "\x1b[3;5R" {
		t.Fatalf("DSR 6 = %q want '\x1b[3;5R'", got)
	}
	buf.Reset()
	feed(term, "\x1b[5n")
	if got := buf.String(); got != "\x1b[0n" {
		t.Fatalf("DSR 5 = %q want '\x1b[0n'", got)
	}
}

func TestXTVERSION(t *testing.T) {
	term, buf := newTermW(2, 4, 0)
	feed(term, "\x1b[>q")
	want := "\x1bP>|crane " + CrosswordsVersion + "\x1b\\"
	if got := buf.String(); got != want {
		t.Fatalf("XTVERSION = %q want %q", got, want)
	}
}

func TestDECRQM(t *testing.T) {
	term, buf := newTermW(2, 4, 0)
	// Default: LineWrap set, Origin reset, SyncUpdate reset.
	feed(term, "\x1b[?7$p")
	if got := buf.String(); got != "\x1b[?7;1$y" {
		t.Fatalf("DECRQM ?7 (set) = %q want '\x1b[?7;1$y'", got)
	}
	buf.Reset()
	feed(term, "\x1b[?6$p") // Origin default reset
	if got := buf.String(); got != "\x1b[?6;2$y" {
		t.Fatalf("DECRQM ?6 (reset) = %q want '\x1b[?6;2$y'", got)
	}
	buf.Reset()
	feed(term, "\x1b[?2026$p") // SyncUpdate reset (no BSU window armed)
	if got := buf.String(); got != "\x1b[?2026;2$y" {
		t.Fatalf("DECRQM ?2026 = %q want '\x1b[?2026;2$y'", got)
	}
	buf.Reset()
	feed(term, "\x1b[?3$p") // ColumnMode → reset (the DECCOLM selection reports now)
	if got := buf.String(); got != "\x1b[?3;2$y" {
		t.Fatalf("DECRQM ?3 = %q want '\x1b[?3;2$y'", got)
	}
}

func TestVersionNumberFolding(t *testing.T) {
	for in, want := range map[string]int{
		"0.0.1":         1,
		"0.0.1-nightly": 1,
		"0.1.2-nightly": 102,
		"1.2.3":         10203,
	} {
		if got := versionNumber(in); got != want {
			t.Errorf("versionNumber(%q)=%d want %d", in, got, want)
		}
	}
}

func TestDECSCUSR(t *testing.T) {
	term := newTerm(1, 4, 0)
	if term.cursorShape != CursorShapeBlock {
		t.Fatalf("default cursor shape = %v want Block", term.cursorShape)
	}
	feed(term, "\x1b[3 q") // Underline, blinking
	if term.cursorShape != CursorShapeUnderline || !term.blinkingCursor {
		t.Fatalf("DECSCUSR 3 = shape=%v blink=%v want Underline/true", term.cursorShape, term.blinkingCursor)
	}
	feed(term, "\x1b[5 q") // Beam, blinking (odd = blinking)
	if term.cursorShape != CursorShapeBeam || !term.blinkingCursor {
		t.Fatalf("DECSCUSR 5 = shape=%v blink=%v want Beam/true", term.cursorShape, term.blinkingCursor)
	}
	feed(term, "\x1b[0 q") // default, not blinking
	if term.cursorShape != CursorShapeBlock || term.blinkingCursor {
		t.Fatalf("DECSCUSR 0 = shape=%v blink=%v want Block/false", term.cursorShape, term.blinkingCursor)
	}
}
