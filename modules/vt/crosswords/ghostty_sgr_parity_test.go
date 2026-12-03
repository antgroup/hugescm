package crosswords

// ghostty_sgr_parity_test.go — upstream sgr.zig parse matrix + style.zig withAttribute; the C ABI/bit-packing/formatter output family is out of scope (covered by formatter_test.go).

import (
	"testing"

	"github.com/antgroup/hugescm/modules/vt/crosswords/grid"
)

// Upstream: sgr.zig "sgr: Parser" — empty params and short color segments (ESC[m implies unset; RGB missing its third component discards the whole color).
func TestGhosttySGRParserEmptyAndShortColor(t *testing.T) {
	term := newTerm(2, 4, 0)
	feed(term, "\x1b[1;31m")
	feed(term, "\x1b[m")
	if c := template(term); c.Flags != 0 || !c.FG.IsDefault() || !c.BG.IsDefault() {
		t.Fatalf("bare ESC[m template=%+v want all-clear", c)
	}
	feed(term, "\x1b[38;2;44;52m")
	if c := template(term); !c.FG.IsDefault() {
		t.Fatalf("38;2;44;52m fg=%+v want default (missing component discards the whole color)", c)
	}
	feed(term, "\x1b[48;2;44;52m")
	if c := template(term); !c.BG.IsDefault() {
		t.Fatalf("48;2;44;52m bg=%+v want default", c)
	}
}

// Upstream: sgr.zig "sgr: Parser multiple" (after the 0 reset the rest of the sequence keeps applying color).
func TestGhosttySGRParserMultiple(t *testing.T) {
	term := newTerm(1, 4, 0)
	feed(term, "\x1b[1;31m")
	feed(term, "\x1b[0;38;2;40;44;52m")
	c := template(term)
	want := grid.Color{Kind: grid.ColorSpec, R: 40, G: 44, B: 52}
	if c.Flags != 0 || c.FG != want {
		t.Fatalf("0;38;2;40;44;52m template=%+v want reset then fg(40,44,52)", c)
	}
}

// Upstream: sgr.zig "sgr: italic".
func TestGhosttySGRItalic(t *testing.T) {
	term := newTerm(1, 4, 0)
	feed(term, "\x1b[3m")
	if !template(term).Flags.Has(grid.FlagItalic) {
		t.Fatal("3m want italic")
	}
	feed(term, "\x1b[23m")
	if template(term).Flags.Has(grid.FlagItalic) {
		t.Fatal("23m want italic cleared")
	}
}

// Upstream: sgr.zig "sgr: underline styles" (4:0/4:1/4:2/4:4/4:5; 4:3/4/24 covered by sgr_test.go).
func TestGhosttySGRUnderlineStyles(t *testing.T) {
	cases := []struct {
		seq  string
		flag grid.CellFlags
	}{
		{"\x1b[4:2m", grid.FlagDoubleUnderline},
		{"\x1b[4:4m", grid.FlagDottedUnderline},
		{"\x1b[4:5m", grid.FlagDashedUnderline},
		{"\x1b[4:1m", grid.FlagUnderline},
	}
	term := newTerm(1, 4, 0)
	for _, tc := range cases {
		feed(term, tc.seq)
		if !template(term).Flags.Has(tc.flag) {
			t.Fatalf("%s flags=%+v want %v", tc.seq, template(term).Flags, tc.flag)
		}
	}
	feed(term, "\x1b[4:2m\x1b[4:0m")
	if f := template(term).Flags; f&grid.AllUnderlinesMask() != 0 {
		t.Fatalf("4:0m flags=%+v want underlines cleared", f)
	}
}

// Upstream: sgr.zig "sgr: underline style with more" (4:2;1 → double + bold).
func TestGhosttySGRUnderlineStyleWithMore(t *testing.T) {
	term := newTerm(1, 4, 0)
	feed(term, "\x1b[4:2;1m")
	c := template(term)
	if !c.Flags.Has(grid.FlagDoubleUnderline) || !c.Flags.Has(grid.FlagBold) {
		t.Fatalf("4:2;1m flags=%+v want double underline + bold", c.Flags)
	}
}

// Upstream: sgr.zig "sgr: underline style with too many colons" — NB: ghostty discards the whole group as unknown; basco keeps sub-param 2 (verdict in the ledger).
func TestGhosttySGRUnderlineStyleTooManyColons(t *testing.T) {
	term := newTerm(1, 4, 0)
	feed(term, "\x1b[4:2:3;1m")
	c := template(term)
	if !c.Flags.Has(grid.FlagDoubleUnderline) || !c.Flags.Has(grid.FlagBold) {
		t.Fatalf("4:2:3;1m flags=%+v want basco's current behavior: double underline + bold", c.Flags)
	}
}

// Upstream: sgr.zig "sgr: blink" — NB: basco has no blink bit (flashing belongs to the renderer), 5/6/25 are all no-ops.
func TestGhosttySGRBlink(t *testing.T) {
	term := newTerm(1, 4, 0)
	feed(term, "\x1b[5m\x1b[6m\x1b[25m")
	if c := template(term); c.Flags != 0 {
		t.Fatalf("blink burst flags=%+v want 0 (basco has no blink bit)", c.Flags)
	}
}

// Upstream: sgr.zig "sgr: inverse".
func TestGhosttySGRInverse(t *testing.T) {
	term := newTerm(1, 4, 0)
	feed(term, "\x1b[7m")
	if !template(term).Flags.Has(grid.FlagInverse) {
		t.Fatal("7m want inverse")
	}
	feed(term, "\x1b[27m")
	if template(term).Flags.Has(grid.FlagInverse) {
		t.Fatal("27m want inverse cleared")
	}
}

// Upstream: sgr.zig "sgr: strikethrough".
func TestGhosttySGRStrikethrough(t *testing.T) {
	term := newTerm(1, 4, 0)
	feed(term, "\x1b[9m")
	if !template(term).Flags.Has(grid.FlagStrikeout) {
		t.Fatal("9m want strikeout")
	}
	feed(term, "\x1b[29m")
	if template(term).Flags.Has(grid.FlagStrikeout) {
		t.Fatal("29m want strikeout cleared")
	}
}

// Upstream: sgr.zig "sgr: invisible".
func TestGhosttySGRInvisible(t *testing.T) {
	term := newTerm(1, 4, 0)
	feed(term, "\x1b[8m")
	if !template(term).Flags.Has(grid.FlagHide) {
		t.Fatal("8m want hidden")
	}
	feed(term, "\x1b[28m")
	if template(term).Flags.Has(grid.FlagHide) {
		t.Fatal("28m want hidden cleared")
	}
}

// Upstream: sgr.zig "sgr: 8 color" (31/43/90/103, including the bright segment).
func TestGhosttySGREightColor(t *testing.T) {
	term := newTerm(1, 4, 0)
	feed(term, "\x1b[31m")
	if c := template(term).FG; c != (grid.Color{Kind: grid.ColorNamed, Named: grid.NamedRed}) {
		t.Fatalf("31m fg=%+v want red", c)
	}
	feed(term, "\x1b[43m")
	if c := template(term).BG; c != (grid.Color{Kind: grid.ColorNamed, Named: grid.NamedYellow}) {
		t.Fatalf("43m bg=%+v want yellow", c)
	}
	feed(term, "\x1b[90m")
	if c := template(term).FG; c != (grid.Color{Kind: grid.ColorNamed, Named: grid.NamedLightBlack}) {
		t.Fatalf("90m fg=%+v want bright black", c)
	}
	feed(term, "\x1b[103m")
	if c := template(term).BG; c != (grid.Color{Kind: grid.ColorNamed, Named: grid.NamedLightYellow}) {
		t.Fatalf("103m bg=%+v want bright yellow", c)
	}
}

// Upstream: sgr.zig "sgr: 256 color" (38;5;161 + 48;5;236; the style rides on the cells even in a two-column narrow grid).
func TestGhosttySGR256Color(t *testing.T) {
	term := newTerm(1, 4, 0)
	feed(term, "\x1b[38;5;161;48;5;236m")
	c := template(term)
	if c.FG != (grid.Color{Kind: grid.ColorIndexed, Index: 161}) {
		t.Fatalf("38;5;161 fg=%+v want Indexed{161}", c.FG)
	}
	if c.BG != (grid.Color{Kind: grid.ColorIndexed, Index: 236}) {
		t.Fatalf("48;5;236 bg=%+v want Indexed{236}", c.BG)
	}
	narrow := newTerm(1, 2, 0)
	feed(narrow, "\x1b[38;5;161mAB")
	if got := narrow.Format(FormatOptionsPlain()); got != "AB" {
		t.Fatalf("narrow plain=%q want AB", got)
	}
	for col, ch := range "AB" {
		cell := narrow.grid.Row(grid.Line(0)).At(grid.Column(col))
		if cell.Char() != ch {
			t.Fatalf("narrow (0,%d)=%q want %q", col, cell.Char(), ch)
		}
		if st := narrow.grid.StyleContent(cell.StyleID()); st.FG != (grid.Color{Kind: grid.ColorIndexed, Index: 161}) {
			t.Fatalf("narrow (0,%d) fg=%+v want Indexed{161}", col, st.FG)
		}
	}
}

// Upstream: sgr.zig "sgr: 256 color underline" (58;5;9).
func TestGhosttySGR256UnderlineColor(t *testing.T) {
	term := newTerm(1, 4, 0)
	feed(term, "\x1b[58;5;9m")
	if c := template(term).UnderlineColor; c != (grid.Color{Kind: grid.ColorIndexed, Index: 9}) {
		t.Fatalf("58;5;9 underline-color=%+v want Indexed{9}", c)
	}
}

// Upstream: sgr.zig "sgr: 24-bit bg color" (48:2:1:2:3 colon form).
func TestGhosttySGR24BitBGColon(t *testing.T) {
	term := newTerm(1, 4, 0)
	feed(term, "\x1b[48:2:1:2:3m")
	if c := template(term).BG; c != (grid.Color{Kind: grid.ColorSpec, R: 1, G: 2, B: 3}) {
		t.Fatalf("48:2:1:2:3 bg=%+v want rgb(1,2,3)", c)
	}
}

// Upstream: sgr.zig "sgr: underline color" (both colon forms, with and without a colorspace).
func TestGhosttySGRUnderlineColorColon(t *testing.T) {
	term := newTerm(1, 4, 0)
	want := grid.Color{Kind: grid.ColorSpec, R: 1, G: 2, B: 3}
	feed(term, "\x1b[58:2:1:2:3m")
	if c := template(term).UnderlineColor; c != want {
		t.Fatalf("58:2:1:2:3=%+v want rgb(1,2,3)", c)
	}
	feed(term, "\x1b[58:2:0:1:2:3m") // the colorspace id is skipped
	if c := template(term).UnderlineColor; c != want {
		t.Fatalf("58:2:0:1:2:3=%+v want rgb(1,2,3)", c)
	}
}

// Upstream: sgr.zig "sgr: reset underline color" (59).
func TestGhosttySGRResetUnderlineColor(t *testing.T) {
	term := newTerm(1, 4, 0)
	feed(term, "\x1b[58:2:1:2:3m\x1b[59m")
	if c := template(term).UnderlineColor; !c.IsDefault() {
		t.Fatalf("59m underline-color=%+v want default", c)
	}
}

// Upstream: sgr.zig "sgr: direct color fg/bg missing color" — EOF-short params are a crash-free no-op.
func TestGhosttySGRDirectColorMissing(t *testing.T) {
	term := newTerm(1, 4, 0)
	feed(term, "\x1b[38;5m\x1b[48;5m")
	if c := template(term); !c.FG.IsDefault() || !c.BG.IsDefault() {
		t.Fatalf("38;5/48;5 template=%+v want no-op", c)
	}
}

// Upstream: sgr.zig "sgr: direct fg/bg/underline ignore optional color space" — the colon form skips the colorspace id, the semicolon form does not.
func TestGhosttySGRColonColorSpace(t *testing.T) {
	term := newTerm(1, 4, 0)
	skip := grid.Color{Kind: grid.ColorSpec, R: 1, G: 2, B: 3}
	raw := grid.Color{Kind: grid.ColorSpec, R: 0, G: 1, B: 2}
	feed(term, "\x1b[38:2:0:1:2:3m")
	if c := template(term).FG; c != skip {
		t.Fatalf("38:2:0:1:2:3 fg=%+v want rgb(1,2,3)", c)
	}
	feed(term, "\x1b[48:2:0:1:2:3m")
	if c := template(term).BG; c != skip {
		t.Fatalf("48:2:0:1:2:3 bg=%+v want rgb(1,2,3)", c)
	}
	feed(term, "\x1b[58:2:0:1:2:3m")
	if c := template(term).UnderlineColor; c != skip {
		t.Fatalf("58:2:0:1:2:3=%+v want rgb(1,2,3)", c)
	}
	feed(term, "\x1b[38;2;0;1;2;3m")
	if c := template(term).FG; c != raw {
		t.Fatalf("38;2;0;1;2;3 fg=%+v want rgb(0,1,2)", c)
	}
	feed(term, "\x1b[48;2;0;1;2;3m")
	if c := template(term).BG; c != raw {
		t.Fatalf("48;2;0;1;2;3 bg=%+v want rgb(0,1,2)", c)
	}
	feed(term, "\x1b[58;2;0;1;2;3m")
	if c := template(term).UnderlineColor; c != raw {
		t.Fatalf("58;2;0;1;2;3=%+v want rgb(0,1,2)", c)
	}
}

// Upstream: sgr.zig "sgr: underline, bg, and fg" (semicolon flow through the underline/fg/bg families).
func TestGhosttySGRUnderlineFgBg(t *testing.T) {
	term := newTerm(1, 4, 0)
	feed(term, "\x1b[4;38;2;255;247;219;48;2;242;93;147;4m")
	c := template(term)
	if !c.Flags.Has(grid.FlagUnderline) ||
		c.FG != (grid.Color{Kind: grid.ColorSpec, R: 255, G: 247, B: 219}) ||
		c.BG != (grid.Color{Kind: grid.ColorSpec, R: 242, G: 93, B: 147}) {
		t.Fatalf("template=%+v want underline + fg(255,247,219) + bg(242,93,147)", c)
	}
}

// Upstream: sgr.zig "sgr: kakoune input" (ESC[0:4:3;38;2;175;175;215;58:2:0:190:80:70m).
func TestGhosttySGRKakoune(t *testing.T) {
	term := newTerm(1, 4, 0)
	feed(term, "\x1b[0;4:3;38;2;175;175;215;58:2:0:190:80:70m")
	c := template(term)
	if c.Flags != grid.FlagUndercurl ||
		c.FG != (grid.Color{Kind: grid.ColorSpec, R: 175, G: 175, B: 215}) ||
		c.UnderlineColor != (grid.Color{Kind: grid.ColorSpec, R: 190, G: 80, B: 70}) {
		t.Fatalf("kakoune template=%+v want reset+curly+fg(175,175,215)+ul(190,80,70)", c)
	}
}

// Upstream: sgr.zig "sgr: kakoune input issue underline, fg, and bg" (#5930).
func TestGhosttySGRKakouneUnderlineFgBg(t *testing.T) {
	term := newTerm(1, 4, 0)
	feed(term, "\x1b[4:3;38;2;51;51;51;48;2;170;170;170;58;2;255;97;136m")
	c := template(term)
	if !c.Flags.Has(grid.FlagUndercurl) ||
		c.FG != (grid.Color{Kind: grid.ColorSpec, R: 51, G: 51, B: 51}) ||
		c.BG != (grid.Color{Kind: grid.ColorSpec, R: 170, G: 170, B: 170}) ||
		c.UnderlineColor != (grid.Color{Kind: grid.ColorSpec, R: 255, G: 97, B: 136}) {
		t.Fatalf("kakoune#5930 template=%+v want curly+fg/bg/underline triple", c)
	}
}

// Upstream: sgr.zig "sgr: underline colon with trailing separator and short slice" (AFL id:000021).
func TestGhosttySGRAFLTrailingColon(t *testing.T) {
	term := newTerm(1, 4, 0)
	feed(term, "\x1b[58:4:m")
	if c := template(term); !c.UnderlineColor.IsDefault() {
		t.Fatalf("58:4:m underline-color=%+v want no-op", c.UnderlineColor)
	}
}

// Upstream: sgr.zig "sgr: unsupported with colon" (ESC[0:4;1m — a colon-led group is a no-op, remaining params still apply).
func TestGhosttySGRUnsupportedColonHead(t *testing.T) {
	term := newTerm(1, 4, 0)
	feed(term, "\x1b[0:4;1m")
	if !template(term).Flags.Has(grid.FlagBold) {
		t.Fatal("0:4;1m want bold")
	}
}

// Upstream: sgr.zig "sgr: unsupported with multiple colon" (ESC[0:4:2;1m).
func TestGhosttySGRUnsupportedMultipleColon(t *testing.T) {
	term := newTerm(1, 4, 0)
	feed(term, "\x1b[0:4:2;1m")
	if !template(term).Flags.Has(grid.FlagBold) {
		t.Fatal("0:4:2;1m want bold")
	}
}

// Upstream: sgr.zig "sgr: direct fg colon with too many colons" — NB: basco handleColonRGB heuristically takes rgb(1,2,3) via the len>4 rule (verdict in the ledger).
func TestGhosttySGRDirectColonTooMany(t *testing.T) {
	term := newTerm(1, 4, 0)
	feed(term, "\x1b[38:2:0:1:2:3:4;1m")
	c := template(term)
	if c.FG != (grid.Color{Kind: grid.ColorSpec, R: 1, G: 2, B: 3}) || !c.Flags.Has(grid.FlagBold) {
		t.Fatalf("38:2:0:1:2:3:4;1m template=%+v want basco's current behavior: rgb(1,2,3)+bold", c)
	}
}

// Upstream: sgr.zig "sgr: direct fg colon with colorspace and extra param" (ESC[38:2:0:1:2:3;1m).
func TestGhosttySGRDirectColonColorSpaceExtra(t *testing.T) {
	term := newTerm(1, 4, 0)
	feed(term, "\x1b[38:2:0:1:2:3;1m")
	c := template(term)
	if c.FG != (grid.Color{Kind: grid.ColorSpec, R: 1, G: 2, B: 3}) || !c.Flags.Has(grid.FlagBold) {
		t.Fatalf("38:2:0:1:2:3;1m template=%+v want rgb(1,2,3)+bold", c)
	}
}

// Upstream: sgr.zig "sgr: direct fg colon no colorspace and extra param" (ESC[38:2:1:2:3;1m).
func TestGhosttySGRDirectColonNoColorSpaceExtra(t *testing.T) {
	term := newTerm(1, 4, 0)
	feed(term, "\x1b[38:2:1:2:3;1m")
	c := template(term)
	if c.FG != (grid.Color{Kind: grid.ColorSpec, R: 1, G: 2, B: 3}) || !c.Flags.Has(grid.FlagBold) {
		t.Fatalf("38:2:1:2:3;1m template=%+v want rgb(1,2,3)+bold", c)
	}
}

// Upstream: sgr.zig next() cases 21/53/55/font family — NB: basco's 21 clears bold, 53/55 are no-ops with no bit (verdict in the ledger).
func TestGhosttySGRTerminalDivergences(t *testing.T) {
	term := newTerm(1, 4, 0)
	feed(term, "\x1b[1m\x1b[21m")
	if template(term).Flags.Has(grid.FlagBold) {
		t.Fatal("21m want bold cleared (basco's current behavior)")
	}
	if f := template(term).Flags; f&grid.FlagDoubleUnderline != 0 {
		t.Fatal("21m must not map to double underline (NB, recorded in the ledger)")
	}
	feed(term, "\x1b[53m\x1b[55m")
	if c := template(term); c.Flags != 0 {
		t.Fatalf("53/55m flags=%+v want no-op (basco has no overline bit)", c.Flags)
	}
	feed(term, "\x1b[10m\x1b[11m\x1b[14m")
	if c := template(term); c.Flags != 0 {
		t.Fatalf("font-select burst flags=%+v want no-op", c.Flags)
	}
}

// Upstream style.zig "reset_bold clears bold and faint only" + the sgr.zig reset branch — 39 clears fg only.
func TestGhosttySGRResetLayering(t *testing.T) {
	term := newTerm(1, 4, 0)
	feed(term, "\x1b[1;3;2;31;43m")
	if c := template(term); !c.Flags.Has(grid.FlagBold) || !c.Flags.Has(grid.FlagItalic) || !c.Flags.Has(grid.FlagDim) {
		t.Fatalf("setup flags=%+v", c.Flags)
	}
	feed(term, "\x1b[22m")
	if c := template(term); c.Flags.Has(grid.FlagBold) || c.Flags.Has(grid.FlagDim) || !c.Flags.Has(grid.FlagItalic) {
		t.Fatalf("22m flags=%+v want bold/dim cleared, italic kept", c.Flags)
	}
	feed(term, "\x1b[39m")
	if c := template(term); !c.FG.IsDefault() || c.BG != (grid.Color{Kind: grid.ColorNamed, Named: grid.NamedYellow}) {
		t.Fatalf("39m fg=%+v bg=%+v want fg default, bg yellow kept", c.FG, c.BG)
	}
}
