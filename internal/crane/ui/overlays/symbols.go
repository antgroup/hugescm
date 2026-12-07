package overlays

// symbols.go renders Go to Symbol: the float over the tool row's search
// field. The LSP request, the row filtering and the jump stay in the
// app; the rows arrive already filtered and capped.

import (
	"fmt"
	"strings"

	"github.com/antgroup/hugescm/internal/crane/chrome"
	"github.com/antgroup/hugescm/internal/crane/i18n"
	"github.com/egoist/mygo/ui"
)

// SymbolHost is one frame's symbol picker data and verbs.
type SymbolHost struct {
	Open        *bool
	Query       *string
	Sel         *int
	Revealed    *int
	Scroll      *ui.ScrollState
	Rows        []SymbolRow
	Title       string
	Placeholder string
	NoMatch     string
	ShowMeta    bool
	Loading     bool
	Note, Hint  string
	Capped      bool
	Cap         int

	OverlayKey func(panel ui.Element) bool
	Close      func()
	RunQuery   func(query string)
	Pick       func(row SymbolRow)
	AfterClose func()
	Invalidate func()
}

// Symbols renders the Go to Symbol float over the tool row's search
// field.
func Symbols(c *ui.Context, ch Chrome, h SymbolHost, anchor ui.Element) {
	tk, sz := ch.Theme, ch.Metrics
	rows := h.Rows
	sel := *h.Sel
	if sel >= len(rows) {
		sel = len(rows) - 1
	}
	if sel < 0 {
		sel = 0
	}

	ui.DialogBase(c, h.Open, func(backdrop, panel ui.Element) {
		backdrop.Background(ch.Scrim)
		// The panel covers the anchor: one search box on screen.
		chrome.FloatPlace(c, panel, anchor, false, 0)
		if h.OverlayKey(panel) {
			h.Close()
			h.Invalidate()
		}
		chrome.FloatShell(c, tk, sz, "Go to symbols").Width(chrome.FloatPanelW).
			Margin(0, 0, 0, 0).Gap(sz.Small).Children(func() {
			_, in := chrome.FloatSearch(c, tk, sz, h.Query, h.Placeholder)
			in.OnChange(func() {
				*h.Sel = 0
				*h.Revealed = -1
				h.RunQuery(*h.Query)
				h.Invalidate()
			})
			// Arrows and Enter arrive through the filter input, the
			// shared float contract.
			n := len(rows)
			in.HandleInput(func(ev ui.InputEvent) bool {
				if ev.Kind != ui.InputKeyDown || ev.Mods != 0 {
					return false
				}
				switch ev.Key {
				case ui.KeyDown:
					if sel < n-1 {
						*h.Sel = sel + 1
					}
					h.Invalidate()
					return true
				case ui.KeyUp:
					if sel > 0 {
						*h.Sel = sel - 1
					}
					h.Invalidate()
					return true
				case ui.KeyEnter:
					if sel >= 0 && sel < n {
						h.Pick(rows[sel])
					}
					return true
				}
				return false
			})

			if len(rows) > 0 {
				chrome.CapsTitle(c, tk, sz, h.Title)
				ui.Scroll(c).Grow(1).
					MaxHeight(float32(CommandCenterRows) * sz.FloatRowH).
					MinHeight(0).TrackScroll(h.Scroll).
					Label("Symbol list").Children(func() {
					ui.Column(c).FillWidth().Children(func() {
						for i, e := range rows {
							picked := i == sel
							row := ui.ButtonBase(c.Key(fmt.Sprintf("symbol %d %s %d", i, e.Name, e.Line))).
								FillWidth().Shrink(0).Height(sz.FloatRowH).
								Radius(sz.SheetRadius).Label(i18n.T("Symbol ") + e.Name)
							row.Background(chrome.RowFace(row, picked, tk))
							chrome.RowMark(row, picked, tk, sz)
							if picked && *h.Revealed != i {
								row.ScrollIntoView()
								*h.Revealed = i
							}
							if e.Detail != "" {
								row.Tooltip(e.Detail)
							}
							row.Children(func() {
								ui.Row(c).FillWidth().PaddingX(sz.Gap).
									AlignItems(ui.Center).Gap(sz.XS).Children(func() {
									chrome.IconEl(c, "document-code", sz.Icon, tk.Muted)
									// The tree's nesting reads as an indent
									// slot; the name keeps ink, the kind is
									// faint meta.
									if e.Depth > 0 {
										ui.Box(c).Width(float32(min(e.Depth, 4)) * sz.Gap).
											Shrink(0)
									}
									i18n.Text(c, e.Name).FontSize(sz.BodySize).
										TextColor(tk.Ink).Shrink(1).MaxLines(1).MinWidth(0)
									ui.Spacer(c).Grow(1)
									if h.ShowMeta && e.Meta != "" {
										i18n.Text(c, e.Meta).FontSize(sz.CapsSize).
											TextColor(tk.Muted).Shrink(1).MaxLines(1).
											MinWidth(0)
									}
									if e.Kind != "" {
										i18n.Text(c, e.Kind).FontSize(sz.CapsSize).
											TextColor(tk.Faint).Shrink(0).MaxLines(1)
									}
								})
							})
							if row.Clicked() {
								h.Pick(e)
							}
						}
					})
				})
			}

			// The honesty lines: a live request, a missing server, an
			// empty file, an empty filter, and the row cap.
			if h.Loading {
				i18n.Text(c, "Loading symbols…").FontSize(sz.BodySize).
					TextColor(tk.Faint).Shrink(0).MaxLines(1)
			}
			if h.Note != "" {
				i18n.Text(c, h.Note).FontSize(sz.BodySize).
					TextColor(tk.Muted).Shrink(0).MaxLines(2)
				if h.Hint != "" {
					i18n.Text(c, h.Hint).FontSize(sz.CapsSize).
						TextColor(tk.Faint).Shrink(0).MaxLines(2)
				}
			}
			if h.Capped {
				note := i18n.Sprintf("Only the first %d symbols are shown", h.Cap)
				if strings.TrimSpace(*h.Query) != "" {
					note = i18n.Sprintf("Only the first %d matches are shown", h.Cap)
				}
				i18n.Text(c, note).FontSize(sz.CapsSize).TextColor(tk.Faint).
					Shrink(0).MaxLines(1)
			}
			if !h.Loading && h.Note == "" && len(rows) == 0 {
				i18n.Text(c, h.NoMatch).FontSize(sz.BodySize).TextColor(tk.Muted).
					Shrink(0).MaxLines(1)
			}
		})
	})
	// Esc/backdrop close the dialog without running a verb: cancel any
	// request and clear the rows so the next open starts clean.
	h.AfterClose()
}
