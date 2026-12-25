package overlays

// symbols.go renders Go to Symbol: the float over the tool row's search
// field. The LSP request, the row filtering and the jump stay in the
// app; the rows arrive already filtered and capped.

import (
	"fmt"
	"strings"

	"github.com/antgroup/hugescm/internal/serow/chrome"
	"github.com/antgroup/hugescm/internal/serow/i18n"
	"github.com/antgroup/hugescm/internal/serow/tokens"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// SymbolHost is the picker's signals, data getters and verbs. The panel
// mounts outside the page's rebuild; a landing bumps Ver and the list
// re-reads the getters in a small Dynamic, leaving the search field (and
// its keyboard) mounted.
type SymbolHost struct {
	Open        *ui.Signal[bool]
	Query       *ui.Signal[string]
	Sel         *ui.Signal[int]
	Revealed    *ui.Signal[int]
	Scroll      *ui.ScrollState
	Ver         *ui.Signal[uint64]
	Rows        func() []SymbolRow
	Title       func() string
	Placeholder func() string
	NoMatch     func() string
	ShowMeta    func() bool
	Note, Hint  func() string
	Capped      func() bool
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
func Symbols(ch Chrome, h SymbolHost, anchor ui.Rect) {
	tk, sz := ch.Theme, ch.Metrics

	ui.DialogBase(h.Open, func(backdrop, panel ui.Element) {
		backdrop.Style(s.Background(ch.Scrim))
		// The panel covers the anchor: one search box on screen.
		chrome.FloatPlace(panel, anchor, false, 0)
		if h.OverlayKey(panel) {
			h.Close()
			h.Invalidate()
		}
		chrome.FloatShell(tk, sz, "Go to symbols").Style(s.Width(chrome.FloatPanelW), s.Margin(0, 0, 0, 0), s.Gap(sz.Small)).Children(func() {
			in := chrome.FloatSearch(tk, sz, h.Query, h.Placeholder())
			in.OnChange(func() {
				h.Sel.Set(0)
				h.Revealed.Set(-1)
				h.RunQuery(h.Query.Get())
				h.Invalidate()
			})
			// Arrows and Enter arrive through the filter input, the
			// shared float contract. The rows are read at key time, so a
			// landing under the field is never acted on from a stale row.
			in.OnKey(symbolsKeys(h))

			ui.Errored(func(err error, reset func()) {
				ui.Row().Style(s.Gap(sz.Gap), s.Align(s.Center)).Children(func() {
					i18n.Textf("Symbol lookup failed: %v", err).Style(s.FontSize(sz.BodySize), s.TextColor(tk.Muted), s.Shrink(1), s.MaxLines(2), s.MinWidth(0))
					ui.Button(i18n.T("Retry")).OnClick(reset)
				})
			}, func() {
				ui.Loading(func() {
					i18n.Text("Loading symbols…").Style(s.FontSize(sz.BodySize), s.TextColor(tk.Faint), s.NoShrink(true), s.MaxLines(1))
				}, func() {
					ui.Dynamic(func() {
						_ = h.Ver.Get()
						query := h.Query.Get()
						rows := h.Rows()
						if len(rows) > 0 {
							symbolsRows(tk, sz, h, rows)
						}
						symbolsNotes(tk, sz, h, rows, query)
					})
				})
			})
		})
	})
	// Esc/backdrop close the dialog without running a verb: cancel any
	// request and clear the rows so the next open starts clean.
	h.AfterClose()
}

// symbolsKeys is the filter input's arrow and Enter contract.
func symbolsKeys(h SymbolHost) func(ui.KeyEvent) bool {
	return func(ev ui.KeyEvent) bool {
		if ev.Mods != 0 {
			return false
		}
		rows := h.Rows()
		n := len(rows)
		sel := h.Sel.Get()
		switch ev.Key {
		case ui.KeyDown:
			if sel < n-1 {
				h.Sel.Set(sel + 1)
			}
			h.Invalidate()
			return true
		case ui.KeyUp:
			if sel > 0 {
				h.Sel.Set(sel - 1)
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
	}
}

// symbolsRows paints the capped symbol list with its pick marker.
func symbolsRows(tk tokens.Theme, sz tokens.Metrics, h SymbolHost, rows []SymbolRow) {
	chrome.CapsTitle(tk, sz, h.Title())
	items := indexedRows(rows)
	lst := ui.List(items, func(it indexed[SymbolRow]) string {
		return fmt.Sprintf("symbol %d %s %d", it.i, it.v.Name, it.v.Line)
	}, func(it indexed[SymbolRow], _ ui.ListRow) {
		symbolRow(tk, sz, h, it, len(items))
	}).RowHeight(sz.FloatRowH).Label("Symbol list").
		Style(s.Grow(1), s.MaxHeight(float32(CommandCenterRows)*sz.FloatRowH), s.MinHeight(0))
	lst.TrackScroll(h.Scroll)
	revealPick(lst, h.Sel, h.Revealed, h.Scroll, len(items))
}

// symbolRow paints one symbol row.
func symbolRow(tk tokens.Theme, sz tokens.Metrics, h SymbolHost, it indexed[SymbolRow], n int) {
	e := it.v
	picked := func() bool { return pickIndex(h.Sel.Peek(), n) == it.i }
	pickedLive := func() bool { return pickIndex(h.Sel.Get(), n) == it.i }
	row := ui.ButtonBase().Key(fmt.Sprintf("symbol %d %s %d", it.i, e.Name, e.Line)).
		Style(s.Width(s.Fill), s.NoShrink(true), s.Height(sz.FloatRowH), s.Radius(sz.SheetRadius)).Label(i18n.T("Symbol ") + e.Name)
	row.Style(s.Dynamic(func() s.Attr { return chrome.RowFace(tk, pickedLive()) }))
	chrome.RowMarkBound(row, picked, tk, sz)
	if e.Detail != "" {
		row.Tooltip(e.Detail)
	}
	row.Children(func() {
		ui.Row().Style(s.Width(s.Fill), s.Padding(0, sz.Gap, 0, sz.Gap), s.Align(s.Center), s.Gap(sz.XS)).Children(func() {
			chrome.IconEl("document-code", sz.Icon, tk.Muted)
			// The tree's nesting reads as an indent
			// slot; the name keeps ink, the kind is
			// faint meta.
			if e.Depth > 0 {
				ui.Box().Style(s.Width(float32(min(e.Depth, 4))*sz.Gap), s.NoShrink(true))
			}
			ui.Text(e.Name).Style(s.FontSize(sz.BodySize), s.TextColor(tk.Ink), s.Shrink(1), s.MaxLines(1), s.MinWidth(0))
			ui.Spacer().Style(s.Grow(1))
			if h.ShowMeta() && e.Meta != "" {
				ui.Text(e.Meta).Style(s.FontSize(sz.CapsSize), s.TextColor(tk.Muted), s.Shrink(1), s.MaxLines(1), s.MinWidth(0))
			}
			if e.Kind != "" {
				i18n.Text(e.Kind).Style(s.FontSize(sz.CapsSize), s.TextColor(tk.Faint), s.NoShrink(true), s.MaxLines(1))
			}
		})
	})
	row.OnClick(func() {
		h.Pick(e)
	})
}

// symbolsNotes paints the honesty lines: a missing server, an empty
// file, an empty filter and the row cap.
func symbolsNotes(tk tokens.Theme, sz tokens.Metrics, h SymbolHost, rows []SymbolRow, query string) {
	if h.Note() != "" {
		i18n.Text(h.Note()).Style(s.FontSize(sz.BodySize), s.TextColor(tk.Muted), s.NoShrink(true), s.MaxLines(2))
		if h.Hint() != "" {
			i18n.Text(h.Hint()).Style(s.FontSize(sz.CapsSize), s.TextColor(tk.Faint), s.NoShrink(true), s.MaxLines(2))
		}
	}
	if h.Capped() {
		note := i18n.Sprintf("Only the first %d symbols are shown", h.Cap)
		if strings.TrimSpace(query) != "" {
			note = i18n.Sprintf("Only the first %d matches are shown", h.Cap)
		}
		i18n.Text(note).Style(s.FontSize(sz.CapsSize), s.TextColor(tk.Faint), s.NoShrink(true), s.MaxLines(1))
	}
	if h.Note() == "" && len(rows) == 0 {
		i18n.Text(h.NoMatch()).Style(s.FontSize(sz.BodySize), s.TextColor(tk.Muted), s.NoShrink(true), s.MaxLines(1))
	}
}
