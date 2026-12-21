package serow

// recent_main.go paints the clean tree's RECENT COMMITS face.

import (
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"github.com/antgroup/hugescm/internal/serow/chrome"
	"github.com/antgroup/hugescm/internal/serow/i18n"
	"github.com/antgroup/hugescm/internal/serow/views"
)

// recentMain is the clean tree's face: the recent commits.
func (a *App) recentMain(tk theme, sz metrics) {
	t := a.tab()
	a.workPane(tk, sz, "recent pane", func() {
		ui.Row().Style(s.NoShrink(true), s.Width(s.Fill), s.Align(s.Center), s.Height(sz.HeaderH), s.Padding(0, sz.Pad)).Children(func() {
			i18n.Text("RECENT COMMITS").Style(s.FontSize(sz.CapsSize), s.FontWeight(600), s.LetterSpacing(0.10*sz.CapsSize), s.TextColor(tk.Ink), s.NoShrink(true))
		})
		if t == nil {
			chrome.FlatNote(tk, sz, "No repository open", s.Transparent)
			return
		}
		t.mu.Lock()
		loaded, rows := t.historyLoaded, t.graphData.c
		t.mu.Unlock()
		if t.historyFailedNow() {
			// A failed walk is not an empty history; retry in place.
			chrome.RetryPrompt(tk, sz, "Could not read the history",
				"recent-history-retry", func() { go t.loadHistory() })
			return
		}
		if !loaded {
			chrome.FlatNote(tk, sz, "Reading history…", s.Transparent)
			return
		}
		if len(rows) == 0 {
			// The main area says what to do about the empty history.
			chrome.FlatNote(tk, sz, "Make the first commit", s.Transparent)
			return
		}
		ui.Column().Style(s.Width(s.Fill), s.Padding(0, 0, 0, 0)).Children(func() {
			for i, r := range rows {
				if i >= 5 {
					break
				}
				sub := r.Message
				// One subject line with the meta voice under it; the short
				// hash keeps each row's stable identity at the right edge.
				ui.Column().Style(s.Width(s.Fill), s.Padding(2*sz.XS, sz.Pad), s.Gap(sz.XS)).Children(func() {
					ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(sz.Gap)).Children(func() {
						ui.Text(sub).Style(s.FontSize(sz.BodySize), s.TextColor(tk.Ink), s.MaxLines(1), s.MinWidth(0), s.Shrink(1), s.Ellipsis("…"))
						ui.Spacer().Style(s.Grow(1))
						ui.Text(r.Hash[:min(7, len(r.Hash))]).Style(s.Font(diffFont), s.FontSize(sz.MonoSize), s.TextColor(tk.Faint), s.NoShrink(true))
					})
					i18n.Textf("%v · %v", r.Author, views.ShortAgo(r.When)).Style(s.FontSize(sz.CapsSize), s.TextColor(tk.Faint), s.NoShrink(true))
				})
			}
		})
	})
}
