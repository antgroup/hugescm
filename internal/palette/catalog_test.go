package palette

// catalog_test.go pins the embedded theme catalog and the light optimizer.

import (
	"fmt"
	"io/fs"
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"
	toml "github.com/pelletier/go-toml/v2"
)

var (
	colorCursorA = ui.RGBA(0, 0, 0, 0.45).A
	colorSelA    = ui.RGBA(0, 0, 0, 0.35).A
)

// TestTerminalThemeAssets walks the embedded catalog: every file parses
// with a label, all 21 slots (#rrggbb), and a name = file stem; the
// names list stays sorted and holds default.
func TestTerminalThemeAssets(t *testing.T) {
	cat := catalogData()
	if len(cat.names) < 8 {
		t.Fatalf("catalog holds %d themes, want the curated set (>= 8)", len(cat.names))
	}
	if !Known("default") {
		t.Fatal("the catalog misses default")
	}
	for i := 1; i < len(cat.names); i++ {
		if cat.names[i-1] >= cat.names[i] {
			t.Fatalf("catalog names not sorted at %d: %v", i, cat.names)
		}
	}
	for _, name := range cat.names {
		th := cat.byName[name]
		if th.Name != name {
			t.Errorf("theme %s carries name %q", name, th.Name)
		}
		if th.BG == (ui.Color{}) || th.FG == (ui.Color{}) || th.Cursor == (ui.Color{}) || th.Sel == (ui.Color{}) {
			t.Errorf("theme %s misses a base slot: %+v", name, th)
		}
		for i, c := range th.ANSI {
			if c == (ui.Color{}) {
				t.Errorf("theme %s: ansi slot %d is zero", name, i)
			}
		}
		// the alphas: the loader applies the pane's own translucency
		// (0.45 cursor, 0.35 selection) — the same values the crafted
		// presets carried.
		if th.Cursor.A != colorCursorA {
			t.Errorf("theme %s cursor alpha = %v, want alphaByte(0.45)", name, th.Cursor.A)
		}
		// A #rrggbbaa selection (rex-light's wash tint) spells its own
		// alpha — the constant 0.35 belongs to the six-digit themes.
		if th.SelDeclared {
			continue
		}
		if th.Sel.A != colorSelA {
			t.Errorf("theme %s selection alpha = %v, want alphaByte(0.35)", name, th.Sel.A)
		}
	}
}

// rawAccent reads one asset's cursorAccent slot (the hex without #) —
// the slot rides the completeness gate but not the Theme value.
func rawAccent(t *testing.T, name string) string {
	body, err := themeAssets.ReadFile("themes/" + name + ".toml")
	if err != nil {
		t.Fatalf("asset %s: %v", name, err)
	}
	var sheet themeTOML
	if err := toml.Unmarshal(body, &sheet); err != nil {
		t.Fatal(err)
	}
	return strings.TrimPrefix(sheet.CursorAccent, "#")
}

// TestTerminalThemePortAudit pins the three crafted presets' exact hex
// against what colors.go carried: bg/fg/cursor/cursorAccent/selection
// bases and all 16 ansi stops — the colors.go→TOML move must be
// value-for-value, the accent's own slot included.
func TestTerminalThemePortAudit(t *testing.T) {
	hex := func(c ui.Color) string { return fmt.Sprintf("%02x%02x%02x", c.R, c.G, c.B) }
	stops := func(th Theme) string {
		parts := make([]string, 16)
		for i, c := range th.ANSI {
			parts[i] = hex(c)
		}
		return strings.Join(parts, ",")
	}
	cases := []struct {
		name, bg, fg, cursor, accent, sel, ansi string
	}{
		{"default", "1e1e1e", "cccccc", "aeafad", "1e1e1e", "4074e4",
			"1e1e1e,f14c4c,11a74c,f9a710,4074e4,3b8eea,23a5a5,a5a5a5," +
				"666666,ff735c,22c55e,ffc66e,5c8aff,9c7abd,38b8b8,eaeaea"},
		{"solarized-dark", "002b36", "93a1a1", "93a1a1", "002b36", "268bd2",
			"073642,dc322f,859900,b58900,268bd2,d33682,2aa198,eee8d5," +
				"002b36,cb4b16,586e75,657b83,839496,6c71c4,93a1a1,fdf6e3"},
		{"one-dark", "282c34", "abb2bf", "528bff", "282c34", "3e4451",
			"282c34,e06c75,98c379,e5c07b,61afef,c678dd,56b6c2,abb2bf," +
				"5c6370,e06c75,98c379,e5c07b,61afef,c678dd,56b6c2,ffffff"},
	}
	for _, tc := range cases {
		th := ByName(tc.name)
		if th.Name != tc.name {
			t.Fatalf("theme %s missing", tc.name)
		}
		if hex(th.BG) != tc.bg {
			t.Errorf("%s bg = %s, want %s", tc.name, hex(th.BG), tc.bg)
		}
		if hex(th.FG) != tc.fg {
			t.Errorf("%s fg = %s, want %s", tc.name, hex(th.FG), tc.fg)
		}
		if hex(th.Cursor) != tc.cursor {
			t.Errorf("%s cursor = %s, want %s", tc.name, hex(th.Cursor), tc.cursor)
		}
		if got := rawAccent(t, tc.name); got != tc.accent {
			t.Errorf("%s cursorAccent = %s, want %s", tc.name, got, tc.accent)
		}
		if hex(th.Sel) != tc.sel {
			t.Errorf("%s selection = %s, want %s", tc.name, hex(th.Sel), tc.sel)
		}
		if got := stops(th); got != tc.ansi {
			t.Errorf("%s ansi drift:\n got %s\nwant %s", tc.name, got, tc.ansi)
		}
	}
}

// TestTerminalThemePortedAssets pins the ported assets' heads
// (bg/fg) to the upstream bytes.
func TestTerminalThemePortedAssets(t *testing.T) {
	heads := map[string][3]string{
		"gruvbox-dark":     {"282828", "ebdbb2", "282828"},
		"dracula":          {"282a36", "f8f8f2", "282a36"},
		"tokyo-night":      {"1a1b26", "c0caf5", "1a1b26"},
		"nord":             {"2e3440", "d8dee0", "2e3440"},
		"catppuccin-mocha": {"1e1e2e", "cdd6f4", "1e1e2e"},
		// The light halves of the ported catalog: byte-verbatim copies.
		"one-light":        {"fafafa", "383a42", "fafafa"},
		"solarized-light":  {"fdf6e3", "657b83", "fdf6e3"},
		"catppuccin-latte": {"eff1f5", "4c4f69", "eff1f5"},
		"rex-light":        {"ffffff", "2a2d31", "fbfbfb"}, // the background alpha is the card fill
	}
	for name, want := range heads {
		th := ByName(name)
		if th.Name != name {
			t.Fatalf("theme %s missing from the catalog", name)
		}
		bg := fmt.Sprintf("%02x%02x%02x", th.BG.R, th.BG.G, th.BG.B)
		fg := fmt.Sprintf("%02x%02x%02x", th.FG.R, th.FG.G, th.FG.B)
		if bg != want[0] || fg != want[1] {
			t.Errorf("%s bg/fg = %s/%s, want %s/%s", name, bg, fg, want[0], want[1])
		}
		if got := rawAccent(t, name); got != want[2] {
			t.Errorf("%s cursorAccent = %s, want %s", name, got, want[2])
		}
	}
}

// TestTerminalThemeUnknownFallsBack: a config word outside the catalog
// answers default, and the clamp helper mirrors it. (The struct now
// carries the optimizer's cache maps — compare the identity fields.)
func TestTerminalThemeUnknownFallsBack(t *testing.T) {
	d := ByName("default")
	same := func(a, b Theme) bool {
		return a.Name == b.Name && a.BG == b.BG && a.FG == b.FG
	}
	for _, word := range []string{"", "wobbly", "Default"} {
		if th := ByName(word); !same(th, d) {
			t.Errorf("unknown %q answered %+v, want default", word, th)
		}
	}
	if !Known("one-dark") {
		t.Errorf("the catalog lost one-dark")
	}
	if Known("wobbly") {
		t.Errorf("the catalog claims wobbly")
	}
}

// TestTerminalThemeFilesParseRaw re-decodes every embedded file.
func TestTerminalThemeFilesParseRaw(t *testing.T) {
	err := fs.WalkDir(themeAssets, "themes", func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() || !strings.HasSuffix(p, ".toml") {
			return nil
		}
		body, rerr := themeAssets.ReadFile(p)
		if rerr != nil {
			return rerr
		}
		name := strings.TrimSuffix(strings.TrimPrefix(p, "themes/"), ".toml")
		th, perr := parseThemeTOML(name, body)
		if perr != nil {
			t.Errorf("%s: %v", p, perr)
			return nil
		}
		if th.Name != name {
			t.Errorf("%s: name = %q", p, th.Name)
		}
		return nil
	})
	if err != nil {
		t.Fatalf("asset walk: %v", err)
	}
}

// TestLightOptBake pins the light-theme optimizer's verdicts: dark
// themes bake byte-identical (the luminance gate), a light theme's soft
// inks clear 4.5:1 against their own background, pure black folds to
// soft black, the wash eases only when the theme didn't declare its
// own alpha, and the per-cell truecolor optimizer preserves a
// comfortably-contrasted fg while lifting a too-close one.
func TestLightOptBake(t *testing.T) {
	// Dark byte-identity: the bake adds nothing over the raw palette.
	darkRaw := ByName("one-dark")
	darkBaked := darkRaw
	darkBaked.ApplyLightOpt(true)
	if darkRaw.FG != darkBaked.FG || darkRaw.ANSI[4] != darkBaked.ANSI[4] || darkRaw.Sel != darkBaked.Sel {
		t.Errorf("the dark bake moved colors: fg %v→%v sel %v→%v", darkRaw.FG, darkBaked.FG, darkRaw.Sel, darkBaked.Sel)
	}

	// A light theme: every fg slot that survives clears its own bg.
	light := ByName("one-light")
	light.ApplyLightOpt(true)
	bg := lighten(light.BG)
	for i, ink := range light.ANSI {
		if r := contrastRatio(lighten(ink), bg); r < 4.5 && r != 0 {
			t.Errorf("baked ansi[%d] ratio %.2f under 4.5", i, r)
		}
	}
	if r := contrastRatio(lighten(light.FG), bg); r < 4.5 {
		t.Errorf("baked fg ratio %.2f under 4.5", r)
	}
	// one-light's ink is near-black: it must fold to soft black
	// (#1f2328), not stay #000.
	if light.FG == ui.RGB(0, 0, 0) {
		t.Errorf("the pure-black ink did not fold to soft black")
	}

	// The declared wash: rex-light's #rrggbbaa selection rides through,
	// and the bake leaves the author's alpha alone.
	rex := ByName("rex-light")
	if rex.BG.A == 255 {
		t.Errorf("rex-light's card-fill alpha never landed: %v", rex.BG)
	}
	if !rex.SelDeclared {
		t.Fatalf("rex-light's declared selection alpha was not marked")
	}
	rexBaked := rex
	rexBaked.ApplyLightOpt(true)
	if rexBaked.Sel != rex.Sel {
		t.Errorf("the bake overrode a declared wash: %v → %v", rex.Sel, rexBaked.Sel)
	}

	// The truecolor optimizer: a comfortable fg rides untouched, a
	// near-invisible fg lifts, and pure black folds to soft black.
	if !light.TrueOptActive() {
		t.Fatal("the truecolor pass never armed on a light theme")
	}
	keepers := ui.RGB(0x40, 0x40, 0x40) // comfortably dark on fafafa
	if _, ok := light.AdaptTruecolorFg(keepers, light.BG, false); ok {
		t.Errorf("a ≥4.5 fg was rewritten")
	}
	faint := ui.RGB(0xdd, 0xdd, 0xcc) // ~1.2:1 — under the 2.5 keep-exact floor
	if nudged, ok := light.AdaptTruecolorFg(faint, light.BG, false); !ok || nudged == faint {
		t.Errorf("a sub-floor fg was left alone (%v — %v)", nudged, ok)
	}
	// A middling 4.13 fg rides the keep-exact escape (>= 2.5 is kept).
	middling := ui.RGB(0x77, 0x77, 0x66)
	if nudged, ok := light.AdaptTruecolorFg(middling, light.BG, false); ok {
		t.Errorf("a keep-exact middle fg was rewritten (%v)", nudged)
	}
	if nudged, ok := light.AdaptTruecolorFg(ui.RGB(0, 0, 0), light.BG, false); !ok || nudged == ui.RGB(0, 0, 0) {
		t.Errorf("pure black did not fold to soft black (%v)", nudged)
	}
	if _, ok := light.AdaptTruecolorFg(ui.RGB(0xff, 0xff, 0xff), light.BG, false); !ok {
		t.Errorf("a pure-white fg got no verdict at all")
	}
}
