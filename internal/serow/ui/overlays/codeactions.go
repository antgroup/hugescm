package overlays

// codeactions.go renders the code-action menu at the caret: a filter
// field for the keyboard, and the actions the server offered for the
// position. The actions and their edits stay in the app.

import (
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
			_, in := chrome.FloatSearch(tk, sz, h.Query, "Filter code actions…")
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
				sel := h.Sel.Get()
				if sel >= len(rows) {
					sel = len(rows) - 1
				}
				if sel < 0 {
					sel = 0
				}
				ui.ScrollView().Style(s.Grow(1), s.MaxHeight(float32(codeActionRows)*sz.FloatRowH), s.MinHeight(0)).
					TrackScroll(h.Scroll).Label("Code action list").Children(func() {
					ui.Column().Style(s.Width(s.Fill)).Children(func() {
						if len(rows) == 0 {
							i18n.Text("No actions match").Style(s.FontSize(sz.BodySize), s.TextColor(tk.Muted), s.NoShrink(true), s.MaxLines(1), s.Margin(0, 0, 0, sz.Gap))
							return
						}
						for i, row := range rows {
							picked := i == sel
							btn := ui.ButtonBase().Key("code-action "+row).
								Style(s.Width(s.Fill), s.NoShrink(true), s.Height(sz.FloatRowH), s.Radius(sz.SheetRadius), chrome.RowFace(tk, picked))
							chrome.RowMark(btn, picked, tk, sz)
							// A pick change reveals its row once; manual
							// scrolling is never hijacked.
							if picked && h.Revealed.Peek() != i {
								h.Scroll.ScrollTo(ui.Untrack(h.Scroll.X), float32(i)*sz.FloatRowH)
								h.Revealed.OwnedWrite().Set(i)
							}
							btn.Children(func() {
								ui.Row().Style(s.Width(s.Fill), s.Padding(0, sz.Gap, 0, sz.Gap), s.Align(s.Center)).Children(func() {
									i18n.Text(row).Style(s.FontSize(sz.BodySize), s.TextColor(tk.Ink), s.Shrink(1), s.MaxLines(1), s.MinWidth(0))
								})
							})
							btn.OnClick(func() {
								h.Open.Set(false)
								h.Pick(i)
							})
						}
					})
				})
			})
		})
	})
}
