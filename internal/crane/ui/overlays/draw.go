package overlays

// draw.go holds the shared row painting: fuzzy-match highlights, search
// match runs and the query-grammar chip.

import (
	"github.com/antgroup/hugescm/internal/crane/chrome"
	"github.com/antgroup/hugescm/internal/crane/i18n"
	"github.com/egoist/mygo/ui"
)

// textRuns paints one Command Center segment, highlighting the matched
// runes.
func textRuns(c *ui.Context, text string, firstRune int, hits []int, base, hi ui.Color, size float32) {
	m := map[int]bool{}
	for _, h := range hits {
		if h >= firstRune {
			m[h-firstRune] = true
		}
	}
	runes := []rune(text)
	on := m[0]
	start := 0
	flush := func(end int) {
		if end > start {
			ink := base
			if on {
				ink = hi
			}
			i18n.Text(c, string(runes[start:end])).FontSize(size).TextColor(ink).Shrink(0)
		}
	}
	for i := range runes {
		if n := m[i]; n != on {
			flush(i)
			start, on = i, n
		}
	}
	flush(len(runes))
}

// lineText paints a matched search line as one rich text, so the spaces
// between highlighted runs survive; the match runs take the accent
// voice the Command Center's fuzzy hits use.
func lineText(c *ui.Context, ch Chrome, text string, hits []int) {
	tk, sz := ch.Theme, ch.Metrics
	if len(hits) == 0 {
		ui.Text(c, text).FontSize(sz.BodySize).TextColor(tk.Ink).
			Shrink(0).MaxLines(1)
		return
	}
	on := make(map[int]bool, len(hits))
	for _, h := range hits {
		on[h] = true
	}
	runes := []rune(text)
	spans := make([]ui.Span, 0, 8)
	start, mark := 0, on[0]
	flush := func(end int) {
		if end <= start {
			return
		}
		span := ui.Span{Text: string(runes[start:end])}
		if mark {
			span.Color = tk.AccentText
		}
		spans = append(spans, span)
	}
	for i := 1; i < len(runes); i++ {
		if on[i] != mark {
			flush(i)
			start, mark = i, on[i]
		}
	}
	flush(len(runes))
	ui.RichText(c, spans...).FontSize(sz.BodySize).TextColor(tk.Ink).
		Shrink(0).MaxLines(1)
}

// optionChip is one query-grammar toggle. Flipping it re-runs the scan
// with the new rule; the active chip takes the accent voice and the
// heavier weight, so the state reads in both themes.
func optionChip(c *ui.Context, ch Chrome, key, label, tip string, on bool, flip func()) {
	tk, sz := ch.Theme, ch.Metrics
	b := ui.ButtonBase(c.Key(key)).Height(sz.HeadBtn).Shrink(0).
		Radius(sz.RadiusS).PaddingX(sz.Gap).
		Role(ui.RoleToggleButton).Checked(on).Label(tip)
	b.Background(chrome.RowFace(b, on, tk))
	b.Tooltip(tip)
	b.Children(func() {
		ink, weight := tk.Muted, 400
		if on {
			ink, weight = tk.AccentText, 600
		}
		i18n.Text(c, label).FontSize(sz.BodySize).FontWeight(weight).
			TextColor(ink).Shrink(0).MaxLines(1)
	})
	if b.Clicked() {
		flip()
	}
}
