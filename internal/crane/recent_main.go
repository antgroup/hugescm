package crane

// recent_main.go paints the clean tree's RECENT COMMITS face.

import (
	"github.com/egoist/mygo/ui"

	"github.com/antgroup/hugescm/internal/crane/chrome"
	"github.com/antgroup/hugescm/internal/crane/i18n"
)

// recentMain is the clean tree's face: the recent commits.
func (a *App) recentMain(c *ui.Context, tk theme, sz metrics) {
	t := a.tab()
	a.workPane(c, tk, sz, "recent pane", func() {
		ui.Row(c).Shrink(0).FillWidth().AlignItems(ui.Center).
			Height(sz.HeaderH).Padding(0, sz.Pad).Children(func() {
			i18n.Text(c, "RECENT COMMITS").FontSize(sz.CapsSize).
				FontWeight(600).LetterSpacing(0.10 * sz.CapsSize).
				TextColor(tk.Ink).Shrink(0)
		})
		if t == nil {
			chrome.FlatNote(c, "No repository open", ui.Transparent, tk, sz)
			return
		}
		t.mu.Lock()
		loaded, rows := t.historyLoaded, t.graphData.c
		t.mu.Unlock()
		if t.historyFailedNow() {
			// A failed walk is not an empty history; retry in place.
			chrome.RetryPrompt(c, tk, sz, "Could not read the history",
				"recent-history-retry", func() { go t.loadHistory() })
			return
		}
		if !loaded {
			chrome.FlatNote(c, "Reading history…", ui.Transparent, tk, sz)
			return
		}
		if len(rows) == 0 {
			// The main area says what to do about the empty history.
			chrome.FlatNote(c, "Make the first commit", ui.Transparent, tk, sz)
			return
		}
		ui.Column(c).FillWidth().Padding(0, 0, 0, 0).Children(func() {
			for i, r := range rows {
				if i >= 5 {
					break
				}
				sub := r.Message
				// One subject line with the meta voice under it; the short
				// hash keeps each row's stable identity at the right edge.
				ui.Column(c).FillWidth().Padding(2*sz.XS, sz.Pad).Gap(sz.XS).Children(func() {
					ui.Row(c).FillWidth().AlignItems(ui.Center).Gap(sz.Gap).Children(func() {
						ui.Text(c, sub).FontSize(sz.BodySize).TextColor(tk.Ink).
							MaxLines(1).MinWidth(0).Shrink(1).Ellipsis("…")
						ui.Spacer(c).Grow(1)
						ui.Text(c, r.Hash[:min(7, len(r.Hash))]).Font(diffFont).
							FontSize(sz.MonoSize).TextColor(tk.Faint).Shrink(0)
					})
					i18n.Textf(c, "%v · %v", r.Author, shortAgo(r.When)).
						FontSize(sz.CapsSize).TextColor(tk.Faint).Shrink(0)
				})
			}
		})
	})
}
