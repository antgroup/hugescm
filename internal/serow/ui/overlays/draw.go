package overlays

// draw.go holds the shared row painting: fuzzy-match highlights, search
// match runs and the query-grammar chip.

import (
	"github.com/antgroup/hugescm/internal/serow/chrome"
	"github.com/antgroup/hugescm/internal/serow/i18n"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// indexed pairs a flat list row with its display position: the virtual
// list keys rows by the filtered order, and the pick is an index.
type indexed[T any] struct {
	i int
	v T
}

// indexedRows numbers rows for a flat overlay list.
func indexedRows[T any](rows []T) []indexed[T] {
	out := make([]indexed[T], len(rows))
	for i, v := range rows {
		out[i] = indexed[T]{i: i, v: v}
	}
	return out
}

// pickIndex clamps a pick signal's value to a list of n rows.
func pickIndex(sel, n int) int {
	if sel >= n {
		sel = n - 1
	}
	if sel < 0 {
		sel = 0
	}
	return sel
}

// revealPick scrolls a flat overlay list to its picked row once per pick
// or query change. A reset Revealed (-1) returns the list to the top
// (over any restored scroll offset); a plain rebuild that leaves the
// pick and Revealed alone keeps the manual scroll where it was.
func revealPick[T any, K comparable](lst *ui.ListElement[T, K], sel, revealed *ui.Signal[int], scroll *ui.ScrollState, n int) {
	ui.Effect(func() {
		pick := pickIndex(sel.Get(), n)
		if revealed.Peek() == pick {
			return
		}
		revealed.OwnedWrite().Set(pick)
		if pick == 0 && scroll != nil {
			scroll.ScrollTo(0, 0)
		}
		lst.ScrollTo(pick, 0)
	})
}

// matchSpans splits text into runs, coloring the runes hits marks
// (shifted by firstRune when text is part of a longer path).
func matchSpans(text string, firstRune int, hits []int, hi s.Color) []ui.Span {
	on := make(map[int]bool, len(hits))
	for _, h := range hits {
		if h >= firstRune {
			on[h-firstRune] = true
		}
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
			span.Style = s.TextColor(hi)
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
	return spans
}

// textRuns paints one Command Center segment, highlighting the matched
// runes.
func textRuns(text string, firstRune int, hits []int, base, hi s.Color, size float32) {
	ui.Spans(matchSpans(text, firstRune, hits, hi)).Style(s.FontSize(size), s.TextColor(base), s.NoShrink(true))
}

// lineText paints a matched search line as one rich text, so the spaces
// between highlighted runs survive; the match runs take the accent
// voice the Command Center's fuzzy hits use.
func lineText(ch Chrome, text string, hits []int) {
	tk, sz := ch.Theme, ch.Metrics
	ui.Spans(matchSpans(text, 0, hits, tk.AccentText)).Style(s.FontSize(sz.BodySize), s.TextColor(tk.Ink), s.NoShrink(true), s.MaxLines(1))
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
