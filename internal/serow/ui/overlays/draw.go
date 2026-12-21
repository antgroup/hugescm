package overlays

// draw.go holds the shared row painting: fuzzy-match highlights, search
// match runs and the query-grammar chip.

import (
	"github.com/antgroup/hugescm/internal/serow/chrome"
	"github.com/antgroup/hugescm/internal/serow/i18n"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// textRuns paints one Command Center segment, highlighting the matched
// runes.
func textRuns(text string, firstRune int, hits []int, base, hi s.Color, size float32) {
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
			ui.Text(string(runes[start:end])).Style(s.FontSize(size), s.TextColor(ink), s.NoShrink(true))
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
func lineText(ch Chrome, text string, hits []int) {
	tk, sz := ch.Theme, ch.Metrics
	if len(hits) == 0 {
		ui.Text(text).Style(s.FontSize(sz.BodySize), s.TextColor(tk.Ink), s.NoShrink(true), s.MaxLines(1))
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
			span.Style = s.TextColor(tk.AccentText)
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
	ui.Spans(spans).Style(s.FontSize(sz.BodySize), s.TextColor(tk.Ink), s.NoShrink(true), s.MaxLines(1))
}

// optionChip is one query-grammar toggle. Flipping it re-runs the scan
// with the new rule; the active chip takes the accent voice and the
// heavier weight, so the state reads in both themes.
func optionChip(ch Chrome, key, label, tip string, on bool, flip func()) {
	tk, sz := ch.Theme, ch.Metrics
	b := ui.ButtonBase().Key(key).Style(s.Height(sz.HeadBtn), s.NoShrink(true), s.Radius(sz.RadiusS), s.Padding(0, sz.Gap, 0, sz.Gap), chrome.RowFace(tk, on)).
		Role(ui.RoleToggleButton).Checked(on).Label(tip)
	b.Tooltip(tip)
	b.Children(func() {
		ink, weight := tk.Muted, 400
		if on {
			ink, weight = tk.AccentText, 600
		}
		i18n.Text(label).Style(s.FontSize(sz.BodySize), s.FontWeight(weight),
			s.TextColor(ink), s.NoShrink(true), s.MaxLines(1))
	})
	b.OnClick(func() {
		flip()
	})
}
