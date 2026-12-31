package palette

import (
	"testing"

	"github.com/antgroup/hugescm/modules/vt"
	"github.com/antgroup/hugescm/modules/vt/crosswords"
	"github.com/antgroup/hugescm/modules/vt/grid"
	"github.com/egoist/mygo/style"
)

func TestThemeLightDark(t *testing.T) {
	if dark := ByName("one-dark"); !dark.IsDark() || dark.IsLight() {
		t.Errorf("one-dark IsLight=%v IsDark=%v", dark.IsLight(), dark.IsDark())
	}
	if light := ByName("one-light"); !light.IsLight() || light.IsDark() {
		t.Errorf("one-light IsLight=%v IsDark=%v", light.IsLight(), light.IsDark())
	}
}

func TestResolveColor(t *testing.T) {
	th := ByName("one-dark")
	rs := vt.NewRenderState(nil)
	cases := []struct {
		name string
		c    grid.Color
		isFG bool
		want style.Color
	}{
		{"default fg", grid.Color(0), true, th.FG},
		{"default bg", grid.Color(0), false, th.BG},
		{"named fg", grid.NamedColorOf(grid.NamedForeground), true, th.FG},
		{"named bg", grid.NamedColorOf(grid.NamedBackground), false, th.BG},
		{"ansi red", grid.NamedColorOf(grid.NamedRed), true, th.ANSI[1]},
		{"bright black", grid.NamedColorOf(grid.NamedLightBlack), true, th.ANSI[8]},
		{"bright white", grid.NamedColorOf(grid.NamedLightWhite), true, th.ANSI[15]},
		{"light foreground", grid.NamedColorOf(grid.NamedLightForeground), true, th.ANSI[15]},
		{"indexed ansi", grid.IndexedColor(4), true, th.ANSI[4]},
		{"indexed cube", grid.IndexedColor(196), true, style.RGB(255, 0, 0)},
		{"spec", grid.RGBColor(1, 2, 3), true, style.RGB(1, 2, 3)},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := th.ResolveColor(tc.c, tc.isFG, rs); got != tc.want {
				t.Errorf("ResolveColor(%+v) = %v, want %v", tc.c, got, tc.want)
			}
		})
	}
	if got := th.ResolveColor(grid.NamedColorOf(grid.NamedColor(999)), true, rs); got != th.FG {
		t.Errorf("unknown named color = %v, want default fg", got)
	}
	if got := PaletteSpecial(nil, th.FG, grid.NamedForeground); got != th.FG {
		t.Errorf("PaletteSpecial(nil) = %v, want fallback", got)
	}
	if got := PaletteSpecial(rs, th.FG, grid.NamedForeground); got != th.FG {
		t.Errorf("PaletteSpecial(no override) = %v, want fallback", got)
	}
}

func TestIndexedColor(t *testing.T) {
	th := ByName("one-dark")
	if got := IndexedColor(th, 2); got != th.ANSI[2] {
		t.Errorf("IndexedColor(2) = %v, want ANSI[2]", got)
	}
	cases := []struct {
		i       int
		r, g, b uint8
	}{
		{16, 0, 0, 0},
		{21, 0, 0, 255},
		{196, 255, 0, 0},
		{231, 255, 255, 255},
		{232, 8, 8, 8},
		{255, 238, 238, 238},
	}
	for _, tc := range cases {
		got := IndexedColor(th, tc.i)
		if got.R != tc.r || got.G != tc.g || got.B != tc.b {
			t.Errorf("IndexedColor(%d) = %d,%d,%d, want %d,%d,%d", tc.i, got.R, got.G, got.B, tc.r, tc.g, tc.b)
		}
	}
}

func TestColorSlots(t *testing.T) {
	th := ByName("one-dark")
	for slot, want := range map[int]style.Color{
		0:                              th.ANSI[0],
		15:                             th.ANSI[15],
		int(grid.NamedForeground):      th.FG,
		int(grid.NamedBackground):      th.BG,
		int(grid.NamedCursor):          th.Cursor,
		int(grid.NamedLightForeground): th.ANSI[15],
	} {
		got := th.ColorSlot(slot)
		if got == nil || got.R != want.R || got.G != want.G || got.B != want.B {
			t.Errorf("ColorSlot(%d) = %+v, want %+v", slot, got, want)
		}
	}
	if got := th.ColorSlot(16); got == nil {
		t.Error("ColorSlot(16) returned nil")
	} else if want := IndexedColor(th, 16); got.R != want.R || got.G != want.G || got.B != want.B {
		t.Errorf("ColorSlot(16) = %+v, want indexed %+v", got, want)
	}
	if got := th.ColorSlot(-1); got != nil {
		t.Errorf("ColorSlot(-1) = %+v, want nil", got)
	}
	if got := th.ColorSlot(999); got != nil {
		t.Errorf("ColorSlot(999) = %+v, want nil", got)
	}

	if got := th.SpecialColor(crosswords.SpecialHighlightBackground); got == nil || *got != (crosswords.ColorRGB{R: th.Sel.R, G: th.Sel.G, B: th.Sel.B}) {
		t.Errorf("highlight background = %+v", got)
	}
	if got := th.SpecialColor(crosswords.SpecialHighlightForeground); got == nil || *got != (crosswords.ColorRGB{R: th.FG.R, G: th.FG.G, B: th.FG.B}) {
		t.Errorf("highlight foreground = %+v", got)
	}
	if got := th.SpecialColor(crosswords.SpecialCursorText); got == nil || *got != (crosswords.ColorRGB{R: th.BG.R, G: th.BG.G, B: th.BG.B}) {
		t.Errorf("cursor text fallback = %+v, want background", got)
	}
	th.CursorAccent = style.RGB(1, 2, 3)
	if got := th.SpecialColor(crosswords.SpecialCursorText); got == nil || *got != (crosswords.ColorRGB{R: 1, G: 2, B: 3}) {
		t.Errorf("cursor text = %+v, want 1/2/3", got)
	}
	if got := th.SpecialColor(crosswords.SpecialColor(99)); got != nil {
		t.Errorf("unknown special color = %+v, want nil", got)
	}
}

func TestNames(t *testing.T) {
	names := Names()
	if len(names) < 8 || names[0] != "catppuccin-latte" {
		t.Fatalf("Names = %v", names)
	}
	for i := 1; i < len(names); i++ {
		if names[i-1] >= names[i] {
			t.Fatalf("Names not sorted at %d: %v", i, names)
		}
	}
	found := false
	for _, name := range names {
		if name == "default" {
			found = true
		}
	}
	if !found {
		t.Errorf("Names lacks default: %v", names)
	}
}

func TestParseThemeTOMLRejectsBadSheets(t *testing.T) {
	valid := `
label = "Bad"
background = "#000000"
foreground = "#ffffff"
cursor = "#ffffff"
cursorAccent = "#000000"
selection = "#333333"
black = "#000000"
red = "#ff0000"
green = "#00ff00"
yellow = "#ffff00"
blue = "#0000ff"
magenta = "#ff00ff"
cyan = "#00ffff"
white = "#ffffff"
brightBlack = "#666666"
brightRed = "#ff6666"
brightGreen = "#66ff66"
brightYellow = "#ffff66"
brightBlue = "#6666ff"
brightMagenta = "#ff66ff"
brightCyan = "#66ffff"
brightWhite = "#ffffff"
`
	cases := []struct {
		name string
		body string
	}{
		{"empty sheet", ""},
		{"unknown field", valid + "\nextra = \"x\"\n"},
		{"missing slot", "label = \"Bad\"\nbackground = \"#000000\"\n"},
		{"invalid hex", replaceOnce(valid, "#ff0000", "red")},
		{"short hex", replaceOnce(valid, "#000000", "#000")},
		{"blank label", replaceOnce(valid, `label = "Bad"`, `label = "   "`)},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if _, err := parseThemeTOML("bad", []byte(tc.body)); err == nil {
				t.Fatalf("parseThemeTOML accepted %s", tc.name)
			}
		})
	}
	th, err := parseThemeTOML("good", []byte(valid))
	if err != nil {
		t.Fatalf("valid sheet rejected: %v", err)
	}
	if th.Name != "good" || th.Label != "Bad" || th.FG.R != 0xff || th.BG.R != 0 {
		t.Errorf("parsed theme = %+v", th)
	}
}

func replaceOnce(s, old, new string) string {
	for i := 0; i+len(old) <= len(s); i++ {
		if s[i:i+len(old)] == old {
			return s[:i] + new + s[i+len(old):]
		}
	}
	return s
}
