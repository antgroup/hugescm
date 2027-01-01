package chrome

// tabband.go holds the tab band's shared geometry and the label fitter
// both the file tab strip and the terminal session strip use.

import (
	"github.com/antgroup/hugescm/internal/serow/tokens"
	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// The tab band's geometry: the rounded track and the pills inside it.
const (
	TabTrackH   float32 = 32
	TabTrackR   float32 = 8
	TabTrackPad float32 = 2
	TabPillH    float32 = 28
	TabPillR    float32 = 8
	TabPillMinW float32 = 140 // leaves ~60px of label beside a three-tile stack
	TabPillMaxW float32 = 214
	TabPillPadL float32 = 6
	TabPillPadR float32 = 10
	// TabBandMinH is the title band's floor: the track plus its breathing.
	TabBandMinH float32 = TabTrackH + 8
)

// StripRowHeight is the title strip's row height for a title bar.
func StripRowHeight(sz tokens.Metrics, barH float32) float32 {
	return max(sz.Strip, barH-sz.HairlineW)
}

// TabBandHeight is the tab band's height: the track plus its breathing,
// or the title bar's row when that is taller.
func TabBandHeight(sz tokens.Metrics, barH float32) float32 {
	return max(StripRowHeight(sz, barH), TabBandMinH)
}

// TabBandSlack is the air the band keeps between the track and its lower
// edge. A face below the band may borrow it as top breathing instead of
// paying the full pad again.
func TabBandSlack(sz tokens.Metrics, barH float32) float32 {
	return max(0, (TabBandHeight(sz, barH)-TabTrackH)/2)
}

// Measurer is the width measurer both build and paint passes share.
type Measurer interface {
	MeasureText(width float32, spans ...ui.Span) (float32, float32)
}

// TextMeasurer measures labels through the shared shaper.
type TextMeasurer struct{}

// MeasureText shapes the first span's text, the only one the bands use.
func (TextMeasurer) MeasureText(width float32, spans ...ui.Span) (float32, float32) {
	if len(spans) == 0 {
		return 0, 0
	}
	l := ui.ShapeText(spans[0].Text, spans[0].Style, width)
	return l.Width, l.Height
}

// FitLabel clips a label to the room it is given.
func FitLabel(m Measurer, s string, size, maxW float32) string {
	if maxW <= 0 {
		return ""
	}
	// measure at a no-wrap width so a wrappable label cannot fake a fit
	if w, _ := m.MeasureText(1e5, ui.Span{Text: s, Style: style.Of(style.FontSize(size), style.FontWeight(500))}); w <= maxW {
		return s
	}
	runes := []rune(s)
	for len(runes) > 0 {
		runes = runes[:len(runes)-1]
		cand := string(runes) + "…"
		if w, _ := m.MeasureText(1e5, ui.Span{Text: cand, Style: style.Of(style.FontSize(size), style.FontWeight(500))}); w <= maxW {
			return cand
		}
	}
	return ""
}
