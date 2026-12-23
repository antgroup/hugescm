package serow

// colors_test.go covers the theme and icon family.

import (
	"image/color"
	"io/fs"
	"math"
	"strings"
	"testing"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"github.com/antgroup/hugescm/internal/icons"
	"github.com/antgroup/hugescm/internal/serow/chrome"
	"github.com/antgroup/hugescm/internal/serow/term"
	"github.com/antgroup/hugescm/internal/serow/views"
	"github.com/antgroup/hugescm/modules/vt"
	"github.com/antgroup/hugescm/modules/vt/crosswords"
	"github.com/antgroup/hugescm/modules/vt/grid"
)

func TestTokens(t *testing.T) {
	dark := tokens(true)
	pins := []struct {
		name string
		c    style.Color
		hex  string
	}{
		{"surface", dark.Surface, "#14171C"},
		{"sunken", dark.Sunken, "#1A1E24"},
		{"sunken2", dark.Sunken2, "#222730"},
		{"codeBg", dark.CodeBg, "#0F1216"},
		{"ink", dark.Ink, "#E7EAEE"},
		{"muted", dark.Muted, "#A5ADB8"},
		{"faint", dark.Faint, "#7C8592"}, // 4.81:1 on the card face
		{"accent", dark.Accent, "#46C2CF"},
		{"accentText", dark.AccentText, "#46C2CF"}, // 8.45:1 on the card
		{"accentBg", dark.AccentBg, "#46C2CF"},
		{"accentBorder", dark.AccentBorder, "#46C2CF"},
		{"onAccent", dark.OnAccent, "#05272B"}, // 7.42:1 on the accent plate
		{"success", dark.Success, "#65B68E"},
		{"deletion", dark.Deletion, "#D67D75"},
		{"floor", dark.Floor, "#0B0D10"},
	}
	for _, tc := range pins {
		if tc.c != style.Hex(tc.hex) {
			t.Errorf("dark %s = %v, want %s", tc.name, tc.c, tc.hex)
		}
	}
	if dark.Hairline != style.Hex("#252B34") {
		t.Errorf("dark hairline = %v", dark.Hairline)
	}
	if dark.HairlineStrong != style.Hex("#354050") {
		t.Errorf("dark hairlineStrong = %v", dark.HairlineStrong)
	}
	// The diff rows' washes sit the status colors over codeBg.
	if dark.DelRowBg == dark.CodeBg || dark.AddRowBg == dark.CodeBg {
		t.Errorf("dark row washes do not wash: %v / %v", dark.DelRowBg, dark.AddRowBg)
	}

	light := tokens(false)
	pins = []struct {
		name string
		c    style.Color
		hex  string
	}{
		{"surface", light.Surface, "#FFFFFF"},
		{"sunken", light.Sunken, "#EEF2F6"},
		{"sunken2", light.Sunken2, "#E5EBF1"},
		{"codeBg", light.CodeBg, "#F1F5F8"},
		{"ink", light.Ink, "#1A2028"},
		{"muted", light.Muted, "#5C6876"},
		{"faint", light.Faint, "#66717E"}, // 4.97:1 on white / 4.53:1 on the inset
		{"accent", light.Accent, "#0E7F8E"},
		{"accentText", light.AccentText, "#0B7684"}, // 4.86:1 on the inset
		{"success", light.Success, "#2F7D57"},
		{"deletion", light.Deletion, "#B34A44"},
		{"deleText", light.DeleText, "#B34A44"}, // 5.28:1 on white
		{"floor", light.Floor, "#E6EAEE"},
	}
	for _, tc := range pins {
		if tc.c != style.Hex(tc.hex) {
			t.Errorf("light %s = %v, want %s", tc.name, tc.c, tc.hex)
		}
	}
	// The light accent is its own plate and edge.
	if light.AccentBg != light.Accent || light.AccentBorder != light.Accent {
		t.Errorf("light accent plate = %v / %v", light.AccentBg, light.AccentBorder)
	}
	if light.Hairline != style.Hex("#D5DCE4") {
		t.Errorf("light hairline = %v", light.Hairline)
	}
	if light.HairlineStrong != style.Hex("#AEB9C6") {
		t.Errorf("light hairlineStrong = %v", light.HairlineStrong)
	}
	// The diff overview's lane: a plate off the code plane, the change
	// lanes in their status voices, and a slider that firms up under the
	// pointer.
	for _, tc := range []struct {
		name string
		tk   theme
	}{{"dark", dark}, {"light", light}} {
		tk := tc.tk
		if tk.DiffOverviewBg == tk.Surface {
			t.Errorf("%s overview plate matches the code plane", tc.name)
		}
		if tk.DiffOverviewRemoved.R <= tk.DiffOverviewRemoved.G ||
			tk.DiffOverviewInserted.G <= tk.DiffOverviewInserted.R {
			t.Errorf("%s overview lanes lost their voices: %v / %v",
				tc.name, tk.DiffOverviewRemoved, tk.DiffOverviewInserted)
		}
		if tk.DiffOverviewSlider.A >= tk.DiffOverviewSliderHover.A ||
			tk.DiffOverviewSliderHover.A >= tk.DiffOverviewSliderActive.A {
			t.Errorf("%s overview slider does not firm up: %d/%d/%d", tc.name,
				tk.DiffOverviewSlider.A, tk.DiffOverviewSliderHover.A, tk.DiffOverviewSliderActive.A)
		}
	}
}

func TestSizes(t *testing.T) {
	sz := sizes()
	// The shipped scale: HIG Body 13 with its 1.5× line, the 11/20 code
	// voice, and the title two points over the body.
	if sz.BodySize != 13 || sz.BodyLine != 20 || sz.MonoSize != 11 || sz.MonoLine != 20 {
		t.Errorf("type sizes = %v/%v/%v/%v", sz.BodySize, sz.BodyLine, sz.MonoSize, sz.MonoLine)
	}
	if sz.TitleSize != 15 {
		t.Errorf("titleSize = %v", sz.TitleSize)
	}
	// The size sheet: tool row 32, rail 48, rows 22, pad 8.
	if sz.Strip != 24 || sz.Rail != 40 || sz.RowH != 29 || sz.Pad != 8 {
		t.Errorf("structural = strip %v rail %v rowH %v pad %v", sz.Strip, sz.Rail, sz.RowH, sz.Pad)
	}
	// The three radius tiers: 2, 4 and the tab's top-only 6.
	if sz.RadiusS != 6 || sz.RadiusM != 8 || sz.RadiusL != 12 || sz.CardRadius != 12 {
		t.Errorf("radii = %v/%v/%v/%v", sz.RadiusS, sz.RadiusM, sz.RadiusL, sz.CardRadius)
	}
	// The tab chip's full-height face uses a 16px leading pad.
	if sz.TabChipPad != 16 || sz.TabMin != 96 || sz.TabMax != 220 ||
		sz.TabChipH != 39 || sz.TabRowH != 39 {
		t.Errorf("tab chip = pad %v min %v max %v h %v row %v",
			sz.TabChipPad, sz.TabMin, sz.TabMax, sz.TabChipH, sz.TabRowH)
	}
	// The card grammar: card 12, paper 8, control 6, float 14;
	// head 40 with 8/12 insets, paper inset 8, status card 9.
	if sz.SheetRadius != 8 || sz.ControlRadius != 6 || sz.FloatRadius != 14 ||
		sz.CardHead != 40 || sz.CardHeadLeft != 8 || sz.CardHeadRight != 12 ||
		sz.SheetInset != 8 || sz.StatusRadius != 9 ||
		sz.FloatRowH != 36 || sz.FloatCaps != 9.5 || sz.CardCaps != 10 {
		t.Errorf("v4 card tokens = %v/%v/%v head %v (%v/%v) inset %v status %v float %v/%v card-caps %v",
			sz.SheetRadius, sz.ControlRadius, sz.FloatRadius, sz.CardHead,
			sz.CardHeadLeft, sz.CardHeadRight, sz.SheetInset, sz.StatusRadius,
			sz.FloatRowH, sz.FloatCaps, sz.CardCaps)
	}
	if sz.RailBtn != 40 || sz.RailIcon != 20 || sz.TabAnim != 140 {
		t.Errorf("rail/tab = %v/%v/%v", sz.RailBtn, sz.RailIcon, sz.TabAnim)
	}
	if sz.HeaderH != 40 || sz.StatusH != 30 || sz.TermHeadH != 33 || sz.LetterSpace != 0.8 {
		t.Errorf("new bands = %v/%v/%v/%v", sz.HeaderH, sz.StatusH, sz.TermHeadH, sz.LetterSpace)
	}
	// The content breathing knobs remain the tuning site.
	if sz.ContentPad != 16 || sz.ContentGap != 12 || sz.ReadingInset != 8 {
		t.Errorf("content breathing = pad %v gap %v inset %v", sz.ContentPad, sz.ContentGap, sz.ReadingInset)
	}
	// The pure spacing tokens ride the 4-grid.
	if sz.SectionPad != 8 || sz.Mid != 12 || sz.Small != 8 ||
		sz.TitlePad != 12 || sz.TermGripY != 4 {
		t.Errorf("spacing grid = sectionPad %v mid %v small %v titlePad %v gripY %v",
			sz.SectionPad, sz.Mid, sz.Small, sz.TitlePad, sz.TermGripY)
	}
	// Retired anatomy tokens stay out of the compile.
	if sz.ListMin != 240 || sz.ListMax != 360 {
		t.Errorf("list bounds = %v..%v", sz.ListMin, sz.ListMax)
	}
}

func TestAppTheme(t *testing.T) {
	dark := appTheme(true)
	if !dark.Dark {
		t.Errorf("dark theme says light")
	}
	tk := tokens(true)
	// The window floor uses the floor token.
	if dark.Background != tk.Floor {
		t.Errorf("dark Background = %v", dark.Background)
	}
	if dark.Surface != tk.Surface || dark.SurfaceHover == dark.Surface || dark.SurfacePressed == dark.Surface {
		t.Errorf("dark surfaces = %v / %v / %v", dark.Surface, dark.SurfaceHover, dark.SurfacePressed)
	}
	if dark.Border != tk.Hairline || dark.Text != tk.Ink || dark.TextMuted != tk.Muted {
		t.Errorf("dark chrome = %v / %v / %v", dark.Border, dark.Text, dark.TextMuted)
	}
	if dark.Accent != tk.Accent || dark.AccentHover == dark.Accent || dark.AccentPressed == dark.Accent {
		t.Errorf("dark accent = %v / %v / %v", dark.Accent, dark.AccentHover, dark.AccentPressed)
	}
	if dark.Danger != tk.Deletion || dark.Success != tk.Success {
		t.Errorf("dark status colors = %v / %v", dark.Danger, dark.Success)
	}
	if dark.Selection.A != style.RGBA(0, 0, 0, 0.35).A {
		t.Errorf("dark Selection = %v", dark.Selection)
	}
	// The dark accent is bright: text on it is not white.
	if got := dark.AccentText; got.R > 60 {
		t.Errorf("dark AccentText = %v, want dark ink", got)
	}

	light := appTheme(false)
	if light.Dark {
		t.Errorf("light theme says dark")
	}
	tkl := tokens(false)
	if light.Background != tkl.Floor || light.Text != tkl.Ink || light.Accent != tkl.Accent {
		t.Errorf("light theme = %v / %v / %v", light.Background, light.Text, light.Accent)
	}
	if got := light.AccentText; got != style.Hex("#ffffff") {
		t.Errorf("light AccentText = %v", got)
	}
}

func TestTerminalPaletteStaysDark(t *testing.T) {
	// The terminal theme is per instance and never shared.
	def := term.ThemeByName("default")
	tva := &term.View{Theme: def}
	tvb := &term.View{Theme: term.ThemeByName("solarized-dark")}
	rs := &vt.RenderState{}
	defFG := tva.ResolveColor(grid.Color{Kind: grid.ColorDefault}, true, rs)
	if defFG != style.RGB(0xcc, 0xcc, 0xcc) {
		t.Errorf("default resolveColor drifted: %v", defFG)
	}
	solFG := tvb.ResolveColor(grid.Color{Kind: grid.ColorDefault}, true, rs)
	if solFG != style.RGB(0x93, 0xa1, 0xa1) {
		t.Errorf("solarized resolveColor answered default's: %v", solFG)
	}
	defIdx := tva.ResolveColor(grid.Color{Kind: grid.ColorIndexed, Index: 4}, true, rs)
	solIdx := tvb.ResolveColor(grid.Color{Kind: grid.ColorIndexed, Index: 4}, true, rs)
	if defIdx == solIdx {
		t.Errorf("the two instances share color state: %v", defIdx)
	}
}

// TestTerminalThemes pins the three presets and the clamp: the config
// word resolves to a whole theme, anything unknown answers default.
func TestTerminalThemes(t *testing.T) {
	def := term.ThemeByName("default")
	if def.BG != style.RGB(0x1e, 0x1e, 0x1e) || def.FG != style.RGB(0xcc, 0xcc, 0xcc) {
		t.Errorf("default theme drifted: %v / %v", def.BG, def.FG)
	}
	if got := term.ThemeByName("solarized-dark"); got.BG != style.RGB(0x00, 0x2b, 0x36) {
		t.Errorf("solarized-dark bg = %v", got.BG)
	}
	if got := term.ThemeByName("one-dark"); got.FG != style.RGB(0xab, 0xb2, 0xbf) {
		t.Errorf("one-dark fg = %v", got.FG)
	}
	if got := term.ThemeByName("nonsense"); got.Name != "default" {
		t.Errorf("unknown theme word = %s, want the default", got.Name)
	}
}

// TestOSC11DynamicBackground checks the program-set background override.
func TestOSC11DynamicBackground(t *testing.T) {
	e := vt.NewEngine(vt.DefaultSurfaceDelegate{})
	surf, err := e.CreateSurface(&vt.SurfaceDesc{Cols: 8, Rows: 4, Scrollback: 20})
	if err != nil {
		t.Fatalf("CreateSurface: %v", err)
	}
	surf.SetCellSize(8, 16, 64, 64, 1)
	surf.Inject([]byte("\x1b]11;rgb:11/22/33\x07"))
	rs := surf.NewRenderState()
	rs.Update()

	th := term.ThemeByName("default")
	want := style.RGB(0x11, 0x22, 0x33)
	if got := term.PaletteSpecial(rs, th.BG, grid.NamedBackground); got != want {
		t.Errorf("override bg = %v, want %v", got, want)
	}
	if got := th.ResolveColor(grid.Color{Kind: grid.ColorDefault}, false, rs); got != want {
		t.Errorf("default bg under override = %v, want %v", got, want)
	}
	if got := th.ResolveColor(grid.Color{Kind: grid.ColorNamed, Named: grid.NamedBackground}, false, rs); got != want {
		t.Errorf("NamedBackground under override = %v, want %v", got, want)
	}
	// No override for the fg: the theme value answers.
	if got := th.ResolveColor(grid.Color{Kind: grid.ColorDefault}, true, rs); got != th.FG {
		t.Errorf("default fg = %v, want the theme's %v", got, th.FG)
	}

	// A reset drops the override: the theme value answers again.
	surf.Inject([]byte("\x1b]111\x07"))
	rs.Update()
	if got := term.PaletteSpecial(rs, th.BG, grid.NamedBackground); got != th.BG {
		t.Errorf("post-reset bg = %v, want the theme's %v", got, th.BG)
	}

	// The query readback (no override): the resolver echoes the theme's
	// own bg for slot 257.
	tv := &term.View{Theme: th}
	c := tv.ColorSlotResolver(int(grid.NamedBackground))
	if c == nil || c.R != 0x1e || c.G != 0x1e || c.B != 0x1e {
		t.Errorf("resolver slot 257 = %+v, want the default theme bg", c)
	}
}

// TestSpecialColorSelection pins the OSC 17 store: an override re-tints
// the drag's wash, a reset restores the theme's, and the render gap for
// OSC 19 is honest (stored, not painted).
func TestSpecialColorSelection(t *testing.T) {
	tv := &term.View{Theme: term.ThemeByName("default")}
	tv.ApplySpecialColor(vt.SpecialColorAction{Kind: vt.SpecialHighlightBackground, Set: true,
		Color: crosswords.ColorRGB{R: 0x44, G: 0x55, B: 0x66}})
	if got := tv.SelPaint(); got != (style.RGB(0x44, 0x55, 0x66)) {
		t.Errorf("override wash = %v, want #445566", got)
	}
	tv.ApplySpecialColor(vt.SpecialColorAction{Kind: vt.SpecialHighlightBackground})
	if got := tv.SelPaint(); got != tv.Theme.Sel {
		t.Errorf("post-reset wash = %v, want the theme's %v", got, tv.Theme.Sel)
	}
	tv.ApplySpecialColor(vt.SpecialColorAction{Kind: vt.SpecialHighlightForeground, Set: true,
		Color: crosswords.ColorRGB{R: 1, G: 2, B: 3}})
	if tv.OscSelFG == nil {
		t.Error("OSC 19 override not stored (query readback completeness)")
	}
}

// TestTabSlotAnatomy paints the tab chip anatomy on a synthetic canvas.
func TestTabSlotAnatomy(t *testing.T) {
	tk := tokens(true)
	sz := sizes()
	var row, act, ina, hov ui.Rect
	var runMid float32                  // "one.go"'s measured run
	var longFit, shortFit string        // the ceiling cut's label
	midLabel := "medium-length-name.go" // run + pad + the × reserve
	longLabel := "a-very-long-file-name-that-outgrows-the-ceiling-chip-go-with-room-to-spare.txt"
	view := func() {
		ui.Box().Style(style.Height(sz.TabRowH), style.Width(1200)).Draw(func(p *ui.Painter, r ui.Rect) {
			// The chips sit on the band's floor at the content inset.
			p.Fill(ui.Rect{X: r.X, Y: r.Y, W: r.W, H: r.H}, tk.Sunken, 0)
			row = r
			x := r.X + sz.Pad
			// The active chip: a mid-length label — the run + the 12px
			// pad + the ×'s 20px hit and its 4px breaths, inside both
			// clamps. The run is measured here straight off the Painter
			// (no-wrap width), so the width assert reads the formula,
			// not fileTabChip's own echo.
			runMid, _ = chrome.TextMeasurer{}.MeasureText(1e5, ui.Span{Text: midLabel, Style: style.Of(style.FontSize(sz.TabText), style.FontWeight(500))})
			aw, afit := fileTabChip(chrome.TextMeasurer{}, midLabel, sz)
			act = fileTabChipRect(row, x, aw, sz)
			// The synthetic chips feed the settled face colors straight:
			// the row's animated chase is the row's business, the painter
			// under test only consumes the anatomy it is given.
			views.PaintTabSlot(p, act, views.TabSlot{Label: afit, Active: true,
				Face: tk.Surface, Ring: tk.HairlineStrong}, tk, sz)
			x += aw + sz.XS
			// The inactive chip: a tiny label — the 96px floor speaks.
			iw, ifit := fileTabChip(chrome.TextMeasurer{}, "x", sz)
			ina = fileTabChipRect(row, x, iw, sz)
			views.PaintTabSlot(p, ina, views.TabSlot{Label: ifit}, tk, sz)
			shortFit = ifit
			x += iw + sz.XS
			// The ceiling chip: a label wider than 180px (220 minus
			// pad and the × reserve) takes the "…" cut inside the
			// 220px chip.
			hw, hfit := fileTabChip(chrome.TextMeasurer{}, longLabel, sz)
			hov = fileTabChipRect(row, x, hw, sz)
			longFit = hfit
			views.PaintTabSlot(p, hov, views.TabSlot{Label: hfit}, tk, sz)
		})
	}
	tr := ui.NewTester(view, float32(1200), float32(int(sz.TabRowH)))
	tr.SetDark(true)
	pump(tr, 10) // the faces chase 120ms — sample settled
	img := tr.Image()
	// The shrink-to-fit sheet: the active chip at its measured run plus
	// pad and the × reserve, the tiny one at the 96 floor, the long one
	// at the 220 ceiling with its "…" cut (the budget = 220−12−4−20−4
	// clears the ×); the 28px chip band seated on the stage's top under
	// one hairlineW (the D7 seat — the paper edge, not a centered
	// inset); the 4px gap between the chips.
	chipReserve := sz.TabChipPad + 2*sz.XS + sz.TabCloseHit
	if act.W != runMid+chipReserve || act.H != sz.TabRowH ||
		ina.W != sz.TabMin || hov.W != sz.TabMax {
		t.Fatalf("chip widths drifted: act=%v ina=%v hov=%v (run %v)", act, ina, hov, runMid)
	}
	if longFit == longLabel || !strings.HasSuffix(longFit, "…") || shortFit != "x" {
		t.Errorf("the labels' fits drifted: floor %q ceiling %q", shortFit, longFit)
	}
	// The D7 seat: the chips book one hairlineW below the stage's top
	// edge (the card's paper edge) — not the inset-4 centering this
	// test once asserted off the old helper formula.
	if act.Y != row.Y+sz.HairlineW ||
		ina.X != act.X+act.W+sz.XS || hov.X != ina.X+ina.W+sz.XS {
		t.Fatalf("chip band/gap drifted: act=%v ina=%v hov=%v row=%v", act, ina, hov, row)
	}
	// The quiet band faces around the chips keep their air.
	for _, at := range [][2]int{{4, 1}, {int(act.X) - 1, 17}} {
		if got := img.RGBAAt(at[0], at[1]); !pxIs(got, tk.Sunken) {
			t.Errorf("band broke at %v: %v, want sunken %v", at, got, tk.Sunken)
		}
	}
	// The active chip uses the surface fill and four-corner ring.
	actT := views.TabFaceRect(act, sz)
	inaT := views.TabFaceRect(ina, sz)
	hovT := views.TabFaceRect(hov, sz)
	midY, cx := int(actT.Y+actT.H/2), int(actT.X+actT.W/2)
	// Unhinted Linux text metrics leave the chip's measured width
	// fractional. The painter snaps a fill's edges to whole pixels
	// (rounding each edge), so sample the pixels the snapped face
	// actually covers rather than truncating a DIP coordinate.
	leftPx := func(r ui.Rect) int { return int(math.Round(float64(r.X))) }
	rightPx := func(r ui.Rect) int { return int(math.Round(float64(r.X+r.W))) - 1 }
	if got := img.RGBAAt(cx, int(actT.Y+actT.H)-4); !pxIs(got, tk.Surface) {
		t.Errorf("active face = %v, want surface %v", got, tk.Surface)
	}
	// The merge corners read per side on the stage band.
	for _, at := range [][2]int{{leftPx(actT), int(actT.Y)},
		{rightPx(actT), int(actT.Y)}} {
		if got := img.RGBAAt(at[0], at[1]); !pxIs(got, tk.Sunken) {
			t.Errorf("active corner not rounded at %v: %v, want the stage band %v", at, got, tk.Sunken)
		}
	}
	for _, at := range [][2]int{{leftPx(actT), int(actT.Y + actT.H - 1)},
		{rightPx(actT), int(actT.Y + actT.H - 1)}} {
		// The side ring runs the tongue's full height — the bottom CORNER
		// pixels wear it; the merge's openness lives in the bottom MID.
		got := img.RGBAAt(at[0], at[1])
		if pxIs(got, tk.Surface) || pxIs(got, tk.Sunken) {
			t.Errorf("active corner lost the side ring at %v: %v", at, got)
		}
	}
	if got := img.RGBAAt(int(actT.X+actT.W/2), int(actT.Y+actT.H)-2); !pxIs(got, tk.Surface) {
		t.Errorf("the bottom edge is not open at the chip's mid: %v, want the face's surface %v", got, tk.Surface)
	}
	// The active chip's column continues to the band's bottom edge.
	if got := img.RGBAAt(int(actT.X+actT.W/2), int(row.Y+row.H-2)); !pxIs(got, tk.Surface) {
		t.Errorf("the bridge broke: %v, want the face's surface flowing to the band's edge", got)
	}
	if got := img.RGBAAt(int(actT.X+actT.W)+2, int(row.Y+row.H-2)); !pxIs(got, tk.Sunken) {
		t.Errorf("the shelf beside the bridge broke: %v, want sunken %v", got, tk.Sunken)
	}
	// The ring rides the tongue's outer pixel columns, the surface inset
	// one hairline inside it. v4: the bottom edge is OPEN (the face merges
	// into the card), so the ring samples the two sides and the top only.
	for _, at := range [][2]int{{leftPx(actT), midY},
		{rightPx(actT), midY},
		{cx, int(actT.Y)}} {
		if got := img.RGBAAt(at[0], at[1]); !washedOver(got, tk.Sunken) {
			t.Errorf("active ring at %v = %v, want the band washed", at, got)
		}
	}
	if got := img.RGBAAt(leftPx(actT)+1, midY); !pxIs(got, tk.Surface) {
		t.Errorf("active inner face = %v, want surface %v", got, tk.Surface)
	}
	if got := img.RGBAAt(cx, int(actT.Y)); pxIs(got, tk.Accent) || pxIs(got, tk.Sunken) {
		t.Errorf("active top edge = %v, want the ring — the accent line retired", got)
	}
	// The active label rides ink; the inactive chip stays transparent.
	if got := img.RGBAAt(int(inaT.X+inaT.W/2), midY); !pxIs(got, tk.Sunken) {
		t.Errorf("inactive face = %v, want the transparent band %v", got, tk.Sunken)
	}
	if got := img.RGBAAt(int(inaT.X), int(inaT.Y)); !pxIs(got, tk.Sunken) {
		t.Errorf("inactive corner not rounded: %v, want the band", got)
	}
	// The CEILING chip: the "…" cut's own face stays the band's — a
	// transparent chip is transparent however long its label was.
	if got := img.RGBAAt(int(hovT.X+hovT.W/2), midY); !pxIs(got, tk.Sunken) {
		t.Errorf("ceiling chip face = %v, want the transparent band %v", got, tk.Sunken)
	}
}

// pxIs reports whether the sampled pixel is the opaque token color —
// RGBAAt reads image/color's premultiplied RGBA, an opaque token's
// channels read back verbatim.
func pxIs(c color.RGBA, want style.Color) bool {
	return c.R == want.R && c.G == want.G && c.B == want.B
}

// washedOver reports whether the sampled pixel reads as base toward
// white — the washes and hairline strokes are alpha blends the
// rasterizer may place in another space than sRGB, so the check stays
// relational (every channel at or above base's, the red edge strictly
// brighter, nothing saturated).
func washedOver(c color.RGBA, base style.Color) bool {
	hr, hg, hb := int(base.R), int(base.G), int(base.B)
	r, g, b := int(c.R), int(c.G), int(c.B)
	return r > hr && g >= hg && b >= hb && r-hr < 128 && (r != 255 || g != 255 || b != 255)
}

// washedUnder is the light hairlines' relational answer: the hairline
// blends toward ink, so every channel sits at or below the base's, the
// red edge strictly below — washedOver's mirror toward black.
func washedUnder(c color.RGBA, base style.Color) bool {
	hr, hg, hb := int(base.R), int(base.G), int(base.B)
	r, g, b := int(c.R), int(c.G), int(c.B)
	return r < hr && g <= hg && b <= hb && hr-r < 128 && (r != 0 || g != 0 || b != 0)
}

// wantIcons is the closed vendored set — only the slots the shell names.
var wantIcons = map[string]bool{
	"alert-02":                true,
	"archive-02":              true,
	"arrow-expand-02":         true,
	"arrow-shrink-01":         true,
	"arrow-left-01":           true,
	"arrow-reload-horizontal": true,
	"arrow-right-01":          true,
	"arrow-turn-backward":     true,
	"arrow-up-down":           true,
	"book-02":                 true,
	"chevron-down":            true,
	"chevron-left":            true,
	"chevron-right":           true,
	"chevron-up":              true,
	"cancel-01":               true,
	"clipboard-copy":          true,
	"clock-05":                true,
	"command-line":            true,
	"delete-put-back":         true,
	"document-code":           true,
	"edit-02":                 true,
	"file-02":                 true,
	"file-archive":            true,
	"file-code":               true,
	"folder-01":               true,
	"folder-open":             true,
	"float-pane":              true,
	"git-branch":              true,
	"git-compare":             true,
	"heart-pulse":             true,
	"image-01":                true,
	"info":                    true,
	"keyboard":                true,
	"layout-2-column":         true,
	"layout-2-row":            true,
	"minus-sign":              true,
	"plus-sign":               true,
	"search-01":               true,
	"settings-01":             true,
}

// codiconIcons names the vendored glyphs that come from VS Code's
// Codicons set (CC BY 4.0) instead of the hugeicons stroke family; each
// carries its own license header and 16×16 currentColor frame.
var codiconIcons = map[string]bool{
	"float-pane": true,
}

func TestIconsAreVendored(t *testing.T) {
	entries, err := fs.ReadDir(chrome.IconFS, "icons")
	if err != nil {
		t.Fatalf("icons embed: %v", err)
	}
	seen := map[string]bool{}
	for _, e := range entries {
		name := strings.TrimSuffix(e.Name(), ".svg")
		seen[name] = true
		if !wantIcons[name] {
			t.Errorf("unexpected icon %q — add it to wantIcons deliberately (the vendored set is the slots the shell names)", name)
		}
		body, err := chrome.IconFS.ReadFile("icons/" + e.Name())
		if err != nil {
			t.Errorf("%s: read: %v", name, err)
			continue
		}
		s := string(body)
		if codiconIcons[name] {
			if !strings.Contains(s, `@license Codicons`) {
				t.Errorf("%s: missing the Codicons license header", name)
			}
			if !strings.Contains(s, `viewBox="0 0 16 16"`) || !strings.Contains(s, `fill="currentColor"`) {
				t.Errorf("%s: not the codicons 16×16 currentColor frame", name)
			}
		} else {
			if !strings.Contains(s, `width="24"`) || !strings.Contains(s, `height="24"`) ||
				!strings.Contains(s, `viewBox="0 0 24 24"`) {
				t.Errorf("%s: not the hugeicons 24×24 frame", name)
			}
			if !strings.Contains(s, `fill="none"`) {
				t.Errorf("%s: fill must be none (hugeicons stroke variant)", name)
			}
			if strings.Contains(s, "currentColor") {
				t.Errorf("%s: currentColor is not the hugeicons asset — the stroke is #141B34 (mygo repaints it)", name)
			}
			if got, want := strings.Count(s, `stroke="#141B34"`), strings.Count(s, `stroke="`); got != want {
				t.Errorf("%s: %d/%d strokes are #141B34 — every stroke must be the hugeicons ink", name, got, want)
			}
			if got, want := strings.Count(s, `stroke-width="1.5"`), strings.Count(s, `stroke-width="`); got != want {
				t.Errorf("%s: %d/%d stroke widths are 1.5 — the family's weight is one", name, got, want)
			}
		}
		if chrome.Icon(name) == nil {
			t.Errorf("%s: ui.ParseSVG rejected the asset", name)
		}
	}
	for name := range wantIcons {
		if !seen[name] {
			t.Errorf("missing icon %q — the shell names it but icons/%s.svg is absent", name, name)
		}
	}
}

// TestIconSlotsExist keeps the data-driven slots honest: a missing name
// silently renders a Spacer, which reads as a blank column, not an error.
func TestIconSlotsExist(t *testing.T) {
	for _, rv := range railViews {
		if chrome.Icon(rv.icon) == nil {
			t.Errorf("rail view %v names missing icon %q", rv.kind, rv.icon)
		}
	}
	for ext, slot := range icons.Extensions {
		if chrome.Icon(slot) == nil {
			t.Errorf("file extension %q names missing icon %q", ext, slot)
		}
	}
	for _, slot := range []string{"alert-02", "clipboard-copy", "chevron-down", "chevron-left", "chevron-right", "chevron-up"} {
		if chrome.Icon(slot) == nil {
			t.Errorf("shell literal names missing icon %q", slot)
		}
	}
}
