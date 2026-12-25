package overlays

// codeactions.go renders the code-action menu at the caret: a filter
// field for the keyboard, and the actions the server offered for the
// position. The actions and their edits stay in the app.

import (
	"fmt"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"github.com/antgroup/hugescm/internal/serow/chrome"
	"github.com/antgroup/hugescm/internal/serow/i18n"
)

// codeActionsW is the menu's width: a title fits, kept off the window's
// edges by the placement.
const codeActionsW float32 = 420

// codeActionRows caps the visible rows; the list scrolls under it.
const codeActionRows = 8

// CodeActionsHost is one frame's code-action menu data and verbs.
type CodeActionsHost struct {
	Open     *ui.Signal[bool]
	Query    *ui.Signal[string]
	Sel      *ui.Signal[int]
	Revealed *ui.Signal[int]
	Scroll   *ui.ScrollState

	// Rows is the titles matching the query, read at paint and key time
	// so an answer that lands under the field paints in place.
	Rows       func() []string
	Pick       func(index int)
	Invalidate func()
}

// CodeActions draws the code-action menu anchored at the caret.
func CodeActions(ch Chrome, h CodeActionsHost, anchor ui.Rect) {
	tk, sz := ch.Theme, ch.Metrics
	ui.DialogBase(h.Open, func(backdrop, panel ui.Element) {
		backdrop.Style(s.Background(ch.Scrim))
		chrome.FloatPlace(panel, anchor, false, sz.XS)
		chrome.FloatShell(tk, sz, "Code actions").Style(s.Width(codeActionsW), s.Gap(sz.Small)).Children(func() {
			in := chrome.FloatSearch(tk, sz, h.Query, "Filter code actions…")
			in.OnChange(func() {
				h.Sel.Set(0)
				h.Revealed.Set(-1)
				h.Invalidate()
			})
			// Arrows and Enter arrive through the filter input; the rows
			// are read at key time so a landing is never picked stale.
			in.OnKey(func(ev ui.KeyEvent) bool {
				if ev.Mods != 0 {
					return false
				}
				switch ev.Key {
				case ui.KeyDown:
					if sel, n := h.Sel.Get(), len(h.Rows()); sel < n-1 {
						h.Sel.Set(sel + 1)
					}
					h.Invalidate()
					return true
				case ui.KeyUp:
					if sel := h.Sel.Get(); sel > 0 {
						h.Sel.Set(sel - 1)
					}
					h.Invalidate()
					return true
				case ui.KeyEnter:
					if sel := h.Sel.Get(); sel >= 0 && sel < len(h.Rows()) {
						index := sel
						h.Open.Set(false)
						h.Pick(index)
					}
					return true
				}
				return false
			})
			ui.Dynamic(func() {
				rows := h.Rows()
				if len(rows) == 0 {
					i18n.Text("No actions match").Style(s.FontSize(sz.BodySize), s.TextColor(tk.Muted), s.NoShrink(true), s.MaxLines(1), s.Margin(0, 0, 0, sz.Gap))
					return
				}
				items := indexedRows(rows)
				lst := ui.List(items, func(it indexed[string]) string {
					return fmt.Sprintf("code-action %d %s", it.i, it.v)
				}, func(it indexed[string], _ ui.ListRow) {
					codeActionRow(ch, h, it, len(items))
				}).RowHeight(sz.FloatRowH).Label("Code action list").
					Style(s.Grow(1), s.MaxHeight(float32(codeActionRows)*sz.FloatRowH), s.MinHeight(0))
				lst.TrackScroll(h.Scroll)
				revealPick(lst, h.Sel, h.Revealed, h.Scroll, len(items))
			})
		})
	})
}

// codeActionRow draws one code-action row with its pick marker.
func codeActionRow(ch Chrome, h CodeActionsHost, it indexed[string], n int) {
	tk, sz := ch.Theme, ch.Metrics
	picked := func() bool { return pickIndex(h.Sel.Peek(), n) == it.i }
	pickedLive := func() bool { return pickIndex(h.Sel.Get(), n) == it.i }
	btn := ui.ButtonBase().Key(fmt.Sprintf("code-action %d %s", it.i, it.v)).
		Style(s.Width(s.Fill), s.NoShrink(true), s.Height(sz.FloatRowH), s.Radius(sz.SheetRadius))
	btn.Style(s.Dynamic(func() s.Attr { return chrome.RowFace(tk, pickedLive()) }))
	chrome.RowMarkBound(btn, picked, tk, sz)
	btn.Children(func() {
		ui.Row().Style(s.Width(s.Fill), s.Padding(0, sz.Gap, 0, sz.Gap), s.Align(s.Center)).Children(func() {
			i18n.Text(it.v).Style(s.FontSize(sz.BodySize), s.TextColor(tk.Ink), s.Shrink(1), s.MaxLines(1), s.MinWidth(0))
		})
	})
	btn.OnClick(func() {
		h.Open.Set(false)
		h.Pick(it.i)
	})
}
