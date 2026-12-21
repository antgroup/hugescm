package serow

// token.go defines the app's color theme and size sheet.

import (
	"math"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"github.com/antgroup/hugescm/internal/serow/bubble"
	tok "github.com/antgroup/hugescm/internal/serow/tokens"
)

// theme is the app's color tokens (an alias for tokens.Theme).
type theme = tok.Theme

// tokens returns the theme for the window's appearance.
func tokens(dark bool) theme {
	if dark {
		tk := theme{
			Surface:        s.Hex("#14171C"),
			Sunken:         s.Hex("#1A1E24"),
			Sunken2:        s.Hex("#222730"),
			CodeBg:         s.Hex("#0F1216"),
			Ink:            s.Hex("#E7EAEE"),
			Muted:          s.Hex("#A5ADB8"),
			Faint:          s.Hex("#7C8592"), // clears 4.5:1 on every surface
			Accent:         s.Hex("#46C2CF"),
			AccentText:     s.Hex("#46C2CF"),
			AccentBg:       s.Hex("#46C2CF"),
			OnAccent:       s.Hex("#05272B"),
			AccentBorder:   s.Hex("#46C2CF"),
			Success:        s.Hex("#65B68E"),
			Deletion:       s.Hex("#D67D75"),
			DeleText:       s.Hex("#D67D75"),
			Hairline:       s.Hex("#252B34"),
			HairlineStrong: s.Hex("#354050"),
			Floor:          s.Hex("#0B0D10"), // one tier below the card wells
			BlockEdge:      s.Hex("#252B34"), // a soft lift off the floor
			BadgeInk:       s.Hex("#A5ADB8"),
			BadgeBg:        s.Hex("#222730"),
			StripHi:        s.Hex("#354050"),
			SeamInk:        s.Hex("#252B34"),
		}
		b := diagnosticsFamilySlots(true)
		tk.FamilyA, tk.FamilyB, tk.FamilyC, tk.FamilyD, tk.FamilyE =
			b[0].Style(), b[1].Style(), b[2].Style(), b[3].Style(), b[4].Style()
		tk.DelRowBg = tk.CodeBg.Mix(tk.Deletion, 0.10)
		tk.AddRowBg = tk.CodeBg.Mix(tk.Success, 0.10)
		tk.MergeCurrentBg = tk.CodeBg.Mix(tk.Success, 0.16)
		tk.MergeIncomingBg = tk.CodeBg.Mix(tk.Accent, 0.16)
		tk.MergeCurrentHot = tk.CodeBg.Mix(tk.Success, 0.30)
		tk.MergeIncomingHot = tk.CodeBg.Mix(tk.Accent, 0.30)
		tk.TabBand = tk.Sunken
		tk.Dark = dark
		putDiffOverview(&tk)
		return tk
	}
	tk := theme{
		Surface:        s.Hex("#FFFFFF"),
		Sunken:         s.Hex("#EEF2F6"),
		Sunken2:        s.Hex("#E5EBF1"),
		CodeBg:         s.Hex("#F1F5F8"),
		Ink:            s.Hex("#1A2028"),
		Muted:          s.Hex("#5C6876"),
		Faint:          s.Hex("#66717E"), // clears 4.5:1 on every surface
		Accent:         s.Hex("#0E7F8E"),
		AccentText:     s.Hex("#0B7684"),
		AccentBg:       s.Hex("#0E7F8E"),
		OnAccent:       s.Hex("#F2FDFE"),
		AccentBorder:   s.Hex("#0E7F8E"),
		Success:        s.Hex("#2F7D57"),
		Deletion:       s.Hex("#B34A44"),
		DeleText:       s.Hex("#B34A44"),
		Hairline:       s.Hex("#D5DCE4"),
		HairlineStrong: s.Hex("#AEB9C6"),
		Floor:          s.Hex("#E6EAEE"),
		BlockEdge:      s.Hex("#D5DCE4"),
		BadgeInk:       s.Hex("#5C6876"),
		BadgeBg:        s.Hex("#EEF2F6"),
		StripHi:        s.Hex("#FFFFFF"),
		SeamInk:        s.Hex("#AEB9C6"),
	}
	b := diagnosticsFamilySlots(false)
	tk.FamilyA, tk.FamilyB, tk.FamilyC, tk.FamilyD, tk.FamilyE =
		b[0].Style(), b[1].Style(), b[2].Style(), b[3].Style(), b[4].Style()
	tk.DelRowBg = tk.CodeBg.Mix(tk.Deletion, 0.10)
	tk.AddRowBg = tk.CodeBg.Mix(tk.Success, 0.10)
	tk.MergeCurrentBg = tk.CodeBg.Mix(tk.Success, 0.16)
	tk.MergeIncomingBg = tk.CodeBg.Mix(tk.Accent, 0.16)
	tk.MergeCurrentHot = tk.CodeBg.Mix(tk.Success, 0.30)
	tk.MergeIncomingHot = tk.CodeBg.Mix(tk.Accent, 0.30)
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

// diagnosticsFamilySlots returns the diagnostics map's five family hues.
func diagnosticsFamilySlots(dark bool) [5]bubble.OKColor {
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
func graphLaneColors(tk theme) []s.Color {
	l, c := 0.74, 0.08
	if !tk.Dark {
		l, c = 0.52, 0.09
	}
	return []s.Color{
		bubble.OKColor{L: l, C: c, H: 245}.Style(),
		bubble.OKColor{L: l, C: c - 0.01, H: 285}.Style(),
		bubble.OKColor{L: l, C: c - 0.02, H: 320}.Style(),
		tk.Muted,
	}
}

// diagnosticsBubbleTheme builds the diagnostics map's theme.
func diagnosticsBubbleTheme(dark bool) bubble.Theme {
	tk := tokens(dark)
	slots := diagnosticsFamilySlots(dark)
	return bubble.Theme{
		Families: slots[:],
		Hidden:   bubble.OKColorFromStyle(tk.Muted),
		Small:    bubble.OKColorFromStyle(tk.Faint),
	}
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
	th.AccentText = s.Hex("#FFFFFF")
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
var scrimInk = s.RGBA(5, 7, 9, 0.46)
