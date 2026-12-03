package crane

// token.go defines the app's color theme and size sheet.

import (
	"math"
	"time"

	"github.com/egoist/mygo/ui"

	"github.com/antgroup/hugescm/internal/crane/bubble"
	tok "github.com/antgroup/hugescm/internal/crane/tokens"
)

// theme is the app's color tokens (an alias for tokens.Theme).
type theme = tok.Theme

// tokens returns the theme for the window's appearance.
func tokens(dark bool) theme {
	if dark {
		tk := theme{
			Surface:        ui.Hex("#14171C"),
			Sunken:         ui.Hex("#1A1E24"),
			Sunken2:        ui.Hex("#222730"),
			CodeBg:         ui.Hex("#0F1216"),
			Ink:            ui.Hex("#E7EAEE"),
			Muted:          ui.Hex("#A5ADB8"),
			Faint:          ui.Hex("#7C8592"), // clears 4.5:1 on every surface
			Accent:         ui.Hex("#46C2CF"),
			AccentText:     ui.Hex("#46C2CF"),
			AccentBg:       ui.Hex("#46C2CF"),
			OnAccent:       ui.Hex("#05272B"),
			AccentBorder:   ui.Hex("#46C2CF"),
			Success:        ui.Hex("#65B68E"),
			Deletion:       ui.Hex("#D67D75"),
			DeleText:       ui.Hex("#D67D75"),
			Hairline:       ui.Hex("#252B34"),
			HairlineStrong: ui.Hex("#354050"),
			Floor:          ui.Hex("#0B0D10"), // one tier below the card wells
			BlockEdge:      ui.Hex("#252B34"), // a soft lift off the floor
			BadgeInk:       ui.Hex("#A5ADB8"),
			BadgeBg:        ui.Hex("#222730"),
			StripHi:        ui.Hex("#354050"),
			SeamInk:        ui.Hex("#252B34"),
		}
		b := doctorFamilySlots(true)
		tk.FamilyA, tk.FamilyB, tk.FamilyC, tk.FamilyD, tk.FamilyE =
			oklchColor(b[0]), oklchColor(b[1]), oklchColor(b[2]), oklchColor(b[3]), oklchColor(b[4])
		tk.DelRowBg = tk.CodeBg.Mix(tk.Deletion, 0.10)
		tk.AddRowBg = tk.CodeBg.Mix(tk.Success, 0.10)
		tk.TabBand = tk.Sunken
		tk.Dark = dark
		putDiffOverview(&tk)
		return tk
	}
	tk := theme{
		Surface:        ui.Hex("#FFFFFF"),
		Sunken:         ui.Hex("#EEF2F6"),
		Sunken2:        ui.Hex("#E5EBF1"),
		CodeBg:         ui.Hex("#F1F5F8"),
		Ink:            ui.Hex("#1A2028"),
		Muted:          ui.Hex("#5C6876"),
		Faint:          ui.Hex("#66717E"), // clears 4.5:1 on every surface
		Accent:         ui.Hex("#0E7F8E"),
		AccentText:     ui.Hex("#0B7684"),
		AccentBg:       ui.Hex("#0E7F8E"),
		OnAccent:       ui.Hex("#F2FDFE"),
		AccentBorder:   ui.Hex("#0E7F8E"),
		Success:        ui.Hex("#2F7D57"),
		Deletion:       ui.Hex("#B34A44"),
		DeleText:       ui.Hex("#B34A44"),
		Hairline:       ui.Hex("#D5DCE4"),
		HairlineStrong: ui.Hex("#AEB9C6"),
		Floor:          ui.Hex("#E6EAEE"),
		BlockEdge:      ui.Hex("#D5DCE4"),
		BadgeInk:       ui.Hex("#5C6876"),
		BadgeBg:        ui.Hex("#EEF2F6"),
		StripHi:        ui.Hex("#FFFFFF"),
		SeamInk:        ui.Hex("#AEB9C6"),
	}
	b := doctorFamilySlots(false)
	tk.FamilyA, tk.FamilyB, tk.FamilyC, tk.FamilyD, tk.FamilyE =
		oklchColor(b[0]), oklchColor(b[1]), oklchColor(b[2]), oklchColor(b[3]), oklchColor(b[4])
	tk.DelRowBg = tk.CodeBg.Mix(tk.Deletion, 0.10)
	tk.AddRowBg = tk.CodeBg.Mix(tk.Success, 0.10)
	tk.TabBand = tk.Sunken
	tk.Dark = dark
	putDiffOverview(&tk)
	return tk
}

// putDiffOverview derives the diff overview's lane from the theme's
// status voices: a sunken plate, the two change lanes at the diff's
// washes, and a muted slider that firms up under the pointer.
func putDiffOverview(tk *theme) {
	// Dark needs the deeper well to read as a lane beside the code plane;
	// light's shelf is already a step off the white face.
	tk.DiffOverviewBg = tk.Sunken
	if tk.Dark {
		tk.DiffOverviewBg = tk.Sunken2
	}
	tk.DiffOverviewRemoved = tk.Deletion.Alpha(0.45)
	tk.DiffOverviewInserted = tk.Success.Alpha(0.45)
	tk.DiffOverviewSlider = tk.Muted.Alpha(0.30)
	tk.DiffOverviewSliderHover = tk.Muted.Alpha(0.45)
	tk.DiffOverviewSliderActive = tk.Muted.Alpha(0.60)
}

// oklchColor converts an OKLCH triple to sRGB.
func oklchColor(c bubble.OKColor) ui.Color {
	r, g, b := c.RGB()
	to8 := func(v float64) uint8 {
		return uint8(math.Round(v * 255))
	}
	return ui.RGB(to8(r), to8(g), to8(b))
}

// oklchFromColor converts an sRGB color to OKLCH.
func oklchFromColor(c ui.Color) bubble.OKColor {
	lin := func(v uint8) float64 {
		s := float64(v) / 255
		if s <= 0.04045 {
			return s / 12.92
		}
		return math.Pow((s+0.055)/1.055, 2.4)
	}
	r, g, b := lin(c.R), lin(c.G), lin(c.B)
	l := 0.4122214708*r + 0.5363325363*g + 0.0514459929*b
	m := 0.2119034982*r + 0.6806995451*g + 0.1073969566*b
	s := 0.0883024619*r + 0.2817188376*g + 0.6299787005*b
	l_, m_, s_ := math.Cbrt(l), math.Cbrt(m), math.Cbrt(s)
	L := 0.2104542553*l_ + 0.7936177850*m_ - 0.0040720468*s_
	a := 1.9779984951*l_ - 2.4285922050*m_ + 0.4505937099*s_
	bb := 0.0259040371*l_ + 0.7827717662*m_ - 0.8086757660*s_
	h := math.Atan2(bb, a) * 180 / math.Pi
	if h < 0 {
		h += 360
	}
	return bubble.OKColor{L: L, C: math.Sqrt(a*a + bb*bb), H: h}
}

// doctorFamilySlots returns the doctor map's five family hues.
func doctorFamilySlots(dark bool) [5]bubble.OKColor {
	l, c := 0.72, 0.09
	if !dark {
		l, c = 0.79, 0.07
	}
	return [5]bubble.OKColor{
		{L: l, C: c, H: 250},
		{L: l, C: c, H: 220},
		{L: l, C: c - 0.01, H: 180},
		{L: l, C: c, H: 280},
		{L: l, C: c - 0.02, H: 300},
	}
}

// graphLaneColors returns the History/Graph lane colors.
func graphLaneColors(tk theme) []ui.Color {
	l, c := 0.74, 0.08
	if !tk.Dark {
		l, c = 0.52, 0.09
	}
	return []ui.Color{
		oklchColor(bubble.OKColor{L: l, C: c, H: 245}),
		oklchColor(bubble.OKColor{L: l, C: c - 0.01, H: 285}),
		oklchColor(bubble.OKColor{L: l, C: c - 0.02, H: 320}),
		tk.Muted,
	}
}

// doctorBubbleTheme builds the doctor map's theme.
func doctorBubbleTheme(dark bool) bubble.Theme {
	tk := tokens(dark)
	slots := doctorFamilySlots(dark)
	return bubble.Theme{
		Families: slots[:],
		Hidden:   oklchFromColor(tk.Muted),
		Small:    oklchFromColor(tk.Faint),
	}
}

// stripRowHeight is the title strip's row height.
func stripRowHeight(sz metrics, barH float32) float32 {
	return max(sz.Strip, barH-sz.HairlineW)
}

// metrics is the size sheet, in logical pixels (an alias for tokens.Metrics).
type metrics = tok.Metrics

// the type sheet's aspect ratios, kept from the designed 12/18 body and
// the diff's 11/20 row rhythm
const (
	bodyLineRatio = 1.5
	monoLineRatio = 20.0 / 11.0
)

// sizes returns the size sheet.
func sizes() metrics {
	return metrics{
		BodySize:   uiPt,
		BodyLine:   float32(math.Round(float64(uiPt) * bodyLineRatio)),
		MonoSize:   codePt,
		MonoLine:   float32(math.Round(float64(codePt) * monoLineRatio)),
		TitleSize:  uiPt + 2,
		StatusText: uiPt + 1,
		Strip:      24,
		TitlePad:   12,
		Rail:       40,
		List:       292,
		SeamTop:    0,

		RadiusS:     6,
		RadiusM:     8,
		RadiusL:     12,
		BlockRadius: 12,
		ChromeEdge:  8,
		WindowRim:   0,

		TabChipPad:   16,
		TabMin:       96,
		TabMax:       220,
		TabChipH:     39,
		TabRowH:      39,
		TabAvatar:    16,
		TabBadge:     18,
		TabBadgeText: 10,
		TabClose:     13,
		TabCloseHit:  22,
		TabText:      12.5,
		TabBlock:     24,
		CardRadius:   12,
		ListMin:      240,
		ListMax:      360,
		RailBtn:      40,
		RailIcon:     20,
		RailTile:     32,
		Icon:         16,
		CapsSize:     11,
		CapsLine:     17,
		InputH:       26,
		HeadBtn:      22,
		HeaderH:      40,
		FileHeadH:    40,
		WordmarkSize: 20,
		BannerPad:    16,
		StatusH:      30,
		TermHeadH:    33,
		TermHDefault: 232,
		TermMin:      120,

		Pad:         8,
		SectionPad:  8,
		Gap:         8,
		Mid:         12,
		Small:       8,
		XS:          4,
		RailPad:     4,
		RailGap:     4,
		RowH:        29,
		LetterSpace: 0.8,
		Check:       16,
		Avatar:      10,
		HairlineW:   1,
		RowMinVis:   56,
		TimeCol:     56, // "May 29" at the mono size; 44 wrapped it
		TabAnim:     140,

		SheetRadius:   8,
		ControlRadius: 6,
		FloatRadius:   14,
		CardHead:      40,
		CardHeadLeft:  8,
		CardHeadRight: 12,
		SheetInset:    8,
		StatusRadius:  9,

		ContentPad:   16,
		ContentGap:   12,
		ReadingInset: 8,

		FloatRowH: 36,
		FloatCaps: 9.5,
		CardCaps:  10,
		CardMeta:  10.5,
		CardGhost: 26,
		TermGripW: 22,
		TermGripH: 2,
		TermGripY: 4,
		PrimaryH:  28,

		RefChipMax: 96,
	}
}

// windowCornerDIP is the window's own corner radius in DIPs: the root
// plate's large radius. Linux cuts a transparent window to it, since the
// window manager rounds no undecorated window.
func windowCornerDIP() int { return int(math.Round(float64(sizes().RadiusL))) }

// appTheme derives a mygo theme from the app's tokens.
func appTheme(dark bool) *ui.Theme {
	if dark {
		th := *ui.DarkTheme()
		th.Font = uiFontStack
		putTheme(&th, tokens(true))
		th.AccentText = th.Background
		return &th
	}
	th := *ui.LightTheme()
	th.Font = uiFontStack
	putTheme(&th, tokens(false))
	th.AccentText = ui.Hex("#FFFFFF")
	return &th
}

// putTheme writes the theme into a stock theme.
func putTheme(th *ui.Theme, tk theme) {
	th.Background = tk.Floor
	th.Surface = tk.Surface
	th.SurfaceHover = tk.Surface.Mix(tk.Ink, 0.04)
	th.SurfacePressed = tk.Surface.Mix(tk.Ink, 0.08)
	th.Border = tk.Hairline
	th.Text = tk.Ink
	th.TextMuted = tk.Muted
	th.Accent = tk.Accent
	th.AccentHover = tk.Accent.Mix(tk.Ink, 0.08)
	th.AccentPressed = tk.Accent.Mix(tk.Ink, 0.16)
	th.Danger = tk.Deletion
	th.Success = tk.Success
	th.Selection = tk.Accent.Alpha(0.35)
	th.Focus = tk.Accent
}

// scrimInk is the float backdrop's wash.
var scrimInk = ui.RGBA(5, 7, 9, 0.46)

// the motion tokens
// segThumbAnim slides a segmented control's thumb between its seats:
// quick enough to feel direct, eased so the arrival does not snap.
var segThumbAnim = ui.Animation{Duration: 160 * time.Millisecond, Ease: ui.EaseOut}

// intentReveal shows a secondary control only on hover or focus. The
// hidden control still takes input: a verb that ignores input can never
// hold the keyboard, so its own focus could never reveal it.
func intentReveal(e ui.Element, reveal bool) {
	if reveal {
		e.Opacity(1)
		return
	}
	e.Opacity(0)
}
