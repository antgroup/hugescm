package overlays

// search.go renders the workspace search float: option chips, replace
// fields, globs and the result rows. The scan, replace plan and verbs
// stay in the app; the rows arrive already trimmed.

import (
	"fmt"
	"runtime"
	"strings"

	"github.com/antgroup/hugescm/internal/serow/chrome"
	"github.com/antgroup/hugescm/internal/serow/i18n"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// SearchHost is one frame's search float data and verbs.
type SearchHost struct {
	Open     *ui.Signal[bool]
	Query    *ui.Signal[string]
	Sel      *ui.Signal[int]
	Revealed *ui.Signal[int]
	Scroll   *ui.ScrollState

	ReplaceText *ui.Signal[string]
	Include     *ui.Signal[string]
	Exclude     *ui.Signal[string]
	ChordText   *ui.Signal[bool] // the macOS Option-chord character guard

	// The panel mounts outside the page's rebuild; Ver wakes the two
	// Dynamics (options and results) while the fields stay mounted.
	Ver                         *ui.Signal[uint64]
	MatchCase, WholeWord, Regex func() bool
	Rows                        func() []SearchRow // display-capped and trimmed
	Capped                      func() bool        // the display cap was hit
	Overflow                    func() bool        // the scan itself was capped
	Note, Hint                  func() string
	Summary                     func() string
	History                     func() []string
	Cap                         int

	// Run resets the pick and starts a scan for the query. The flips
	// reset the pick, rerun and repaint.
	Run        func(query string)
	FlipCase   func()
	FlipWord   func()
	FlipRegex  func()
	Pick       func(row SearchRow)
	ReplaceOne func(row SearchRow)
	PlanStart  func()
	OverlayKey func(panel ui.Element) bool
	Close      func()
	AfterClose func()
	Invalidate func()
}

// Search renders the workspace search float.
func Search(ch Chrome, h SearchHost, anchor ui.Rect) {
	tk, sz := ch.Theme, ch.Metrics

	ui.DialogBase(h.Open, func(backdrop, panel ui.Element) {
		backdrop.Style(s.Background(ch.Scrim))
		chrome.FloatPlace(panel, anchor, false, 0)
		if h.OverlayKey(panel) {
			h.Close()
			h.Invalidate()
		}
		chrome.FloatShell(tk, sz, "Workspace search").Style(s.Width(chrome.FloatPanelW), s.Margin(0, 0, 0, 0), s.Gap(sz.Small)).Children(func() {
			in := searchQueryRow(ch, h)
			// Arrows and Enter arrive through the query input, the
			// shared float contract.
			searchQueryKeys(in, h)
			// The query grammar: case, whole word, regex. Each chip re-runs
			// the scan; the globs below narrow the same contract.
			searchOptionRow(ch, h)
			// The replace row: the text to write, and the counted verb.
			searchReplaceRow(ch, h)
			// Glob filters ride under the query: ripgrep -g patterns,
			// comma-separated, empty fields mean no narrowing.
			searchGlobRow(ch, h)
			searchResultsStage(ch, h)
		})
	})
	h.AfterClose()
}

// searchQueryRow draws the query field with its history menu.
func searchQueryRow(ch Chrome, h SearchHost) ui.Element {
	tk, sz := ch.Theme, ch.Metrics
	var in ui.Element
	ui.Row().Style(s.Width(s.Fill), s.NoShrink(true), s.Align(s.Center), s.Gap(sz.XS)).Children(func() {
		in = chrome.FloatSearchField(tk, sz, h.Query, "Search across files", true, true)
		hist := ui.ButtonBase().Key("search-history").
			Style(s.Width(sz.FloatRowH), s.Height(sz.FloatRowH), s.NoShrink(true), s.Align(s.Center), s.Justify(s.Center), s.Radius(sz.StatusRadius), chrome.HoverFace(tk)).Label(i18n.T("Recent searches"))
		hist.Children(func() { chrome.IconEl("clock-05", sz.Icon, tk.Muted) })
		hist.PopoverMenuButton(func(m *ui.Menu) {
			history := h.History()
			if len(history) == 0 {
				m.Item(i18n.T("No recent searches")).Disabled(true)
				return
			}
			for _, q := range history {
				m.Item(q).OnClick(func() {
					h.Query.Set(q)
					h.Run(q)
				})
			}
		}, ui.PopoverMenuButtonOptions{
			// The menu lives inside the search dialog: a click that
			// dismisses it must not reach the backdrop and close the
			// dialog too.
			Placement: ui.Placement{SwallowOutside: true},
		})
	})
	in.OnChange(func() {
		h.Run(h.Query.Get())
	})
	return in
}

// searchQueryKeys routes the query field's keys: the Alt grammar shortcuts
// and the list navigation.
func searchQueryKeys(in ui.Element, h SearchHost) {
	in.OnKey(func(ev ui.KeyEvent) bool {
		if ev.Mods == ui.Alt {
			return searchAltKey(ev, h)
		}
		if ev.Mods != 0 {
			return false
		}
		return searchNavKey(ev, h)
	})
}

// searchAltKey handles the grammar's shortcuts: Alt+C case, Alt+W whole
// word, Alt+R regex, the reference editor's own keys.
func searchAltKey(ev ui.KeyEvent, h SearchHost) bool {
	switch ev.Key {
	case ui.KeyC:
		h.FlipCase()
	case ui.KeyW:
		h.FlipWord()
	case ui.KeyR:
		h.FlipRegex()
	default:
		return false
	}
	if h.ChordText != nil {
		h.ChordText.Set(runtime.GOOS == "darwin")
	}
	h.Invalidate()
	return true
}

// searchNavKey moves the pick and opens the picked match.
func searchNavKey(ev ui.KeyEvent, h SearchHost) bool {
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

// searchOptionRow draws the case, whole-word and regex chips.
func searchOptionRow(ch Chrome, h SearchHost) {
	sz := ch.Metrics
	ui.Dynamic(func() {
		_ = h.Ver.Get()
		ui.Row().Style(s.Width(s.Fill), s.NoShrink(true), s.Align(s.Center), s.Gap(sz.XS)).Children(func() {
			optionChip(ch, "search-case", "Aa",
				"Match case (Alt+C; off follows smart case)", h.MatchCase(), h.FlipCase)
			optionChip(ch, "search-word", "Word",
				"Whole word (Alt+W)", h.WholeWord(), h.FlipWord)
			optionChip(ch, "search-regex", ".*",
				"Regular expression (Alt+R)", h.Regex(), h.FlipRegex)
		})
	})
}

// searchReplaceRow draws the replacement field and the Replace All verb.
func searchReplaceRow(ch Chrome, h SearchHost) {
	tk, sz := ch.Theme, ch.Metrics
	ui.Row().Style(s.Width(s.Fill), s.NoShrink(true), s.Align(s.Center), s.Gap(sz.XS)).Children(func() {
		rin := chrome.FloatField(tk, sz, h.ReplaceText, "Replace with…", true)
		rin.OnChange(func() { h.Invalidate() })
		rin.OnKey(func(ev ui.KeyEvent) bool {
			if ev.Mods == 0 && ev.Key == ui.KeyEnter {
				h.PlanStart()
				return true
			}
			return false
		})
		btn := ui.ButtonBase().Key("search-replace-all").
			Style(s.NoShrink(true), s.Height(sz.FloatRowH), s.Padding(0, sz.Gap, 0, sz.Gap), s.Radius(sz.StatusRadius), chrome.HoverFace(tk)).Label(i18n.T("Replace All"))
		btn.Children(func() {
			i18n.Text("Replace All").Style(s.FontSize(sz.BodySize), s.TextColor(tk.Muted), s.NoShrink(true))
		})
		btn.OnClick(func() {
			h.PlanStart()
		})
	})
}

// searchGlobRow draws the include and exclude glob filters.
func searchGlobRow(ch Chrome, h SearchHost) {
	tk, sz := ch.Theme, ch.Metrics
	ui.Row().Style(s.Width(s.Fill), s.NoShrink(true), s.Align(s.Center), s.Gap(sz.XS)).Children(func() {
		iin := chrome.FloatField(tk, sz, h.Include, "files to include (e.g. *.go)", true)
		iin.OnChange(func() {
			h.Run(h.Query.Get())
		})
		ein := chrome.FloatField(tk, sz, h.Exclude, "files to exclude", true)
		ein.OnChange(func() {
			h.Run(h.Query.Get())
		})
	})
}

// searchResultsStage wraps the results list in its error and loading
// states.
func searchResultsStage(ch Chrome, h SearchHost) {
	tk, sz := ch.Theme, ch.Metrics
	ui.Errored(func(err error, reset func()) {
		ui.Row().Style(s.Gap(sz.Gap), s.Align(s.Center)).Children(func() {
			i18n.Textf("Search failed: %v", err).Style(s.FontSize(sz.BodySize), s.TextColor(tk.Muted), s.Shrink(1), s.MaxLines(2), s.MinWidth(0))
			ui.Button(i18n.T("Retry")).OnClick(reset)
		})
	}, func() {
		ui.Loading(func() {
			i18n.Text("Searching…").Style(s.FontSize(sz.BodySize), s.TextColor(tk.Faint), s.NoShrink(true), s.MaxLines(1))
		}, func() {
			ui.Dynamic(func() {
				_ = h.Ver.Get()
				searchResults(ch, h)
			})
		})
	})
}

// searchResults draws the result rows and their honesty notes.
func searchResults(ch Chrome, h SearchHost) {
	tk, sz := ch.Theme, ch.Metrics
	query := h.Query.Get()
	rows := h.Rows()
	if len(rows) > 0 {
		chrome.CapsTitle(tk, sz, "Matches")
		items := indexedRows(rows)
		lst := ui.List(items, func(it indexed[SearchRow]) string {
			return fmt.Sprintf("search %d %s %d", it.i, it.v.Path, it.v.Line)
		}, func(it indexed[SearchRow], _ ui.ListRow) {
			searchResultRow(ch, h, it, len(items))
		}).RowHeight(sz.FloatRowH).Label("Search results").
			Style(s.Grow(1), s.MaxHeight(float32(CommandCenterRows)*sz.FloatRowH), s.MinHeight(0))
		lst.TrackScroll(h.Scroll)
		revealPick(lst, h.Sel, h.Revealed, h.Scroll, len(items))
	}
	searchResultNotes(ch, h, rows, query)
}

// searchResultRow draws one result: file icon, matched line, location
// and the hover replace verb.
func searchResultRow(ch Chrome, h SearchHost, it indexed[SearchRow], n int) {
	tk, sz := ch.Theme, ch.Metrics
	hit := it.v
	hover := ui.NewSignal(false)
	picked := func() bool { return pickIndex(h.Sel.Peek(), n) == it.i }
	pickedLive := func() bool { return pickIndex(h.Sel.Get(), n) == it.i }
	row := ui.ButtonBase().Key(fmt.Sprintf("search %d %s %d", it.i, hit.Path, hit.Line)).
		Style(s.Width(s.Fill), s.NoShrink(true), s.Height(sz.FloatRowH), s.Radius(sz.SheetRadius)).
		Label(fmt.Sprintf("Match %s:%d", hit.Path, hit.Line+1))
	row.Style(s.Dynamic(func() s.Attr { return chrome.RowFace(tk, pickedLive()) }))
	row.OnHover(hover.Set)
	chrome.RowMarkBound(row, picked, tk, sz)
	row.Tooltip(hit.Path + ":" + fmt.Sprint(hit.Line+1))
	row.Children(func() {
		ui.Row().Style(s.Width(s.Fill), s.Padding(0, sz.Gap, 0, sz.Gap), s.Align(s.Center), s.Gap(sz.XS)).Children(func() {
			chrome.FileIconEl(hit.Path, tk.Dark, sz.Icon, tk.Muted)
			// The code takes the row's room and clips;
			// the location keeps its column.
			ui.Row().Style(s.Grow(1), s.MinWidth(0), s.MinHeight(0), s.Overflow(s.Clip), s.Align(s.Center)).Children(func() {
				lineText(ch, hit.Text, hit.Hits)
			})
			ui.Show(func() bool { return pickedLive() || hover.Get() }, func() {
				rep := ui.ButtonBase().Key(fmt.Sprintf("replace-one %d %s %d", it.i, hit.Path, hit.Line)).
					Style(s.Width(sz.HeadBtn), s.Height(sz.HeadBtn), s.NoShrink(true), s.Align(s.Center), s.Justify(s.Center), s.Radius(sz.RadiusS), chrome.HoverFace(tk)).Label(i18n.T("Replace the first match on this line"))
				rep.Children(func() { chrome.IconEl("edit-02", sz.Icon, tk.Muted) })
				rep.OnClick(func() {
					h.ReplaceOne(hit)
				})
			})
			ui.Text(hit.Location).
				Style(s.FontSize(sz.CapsSize), s.TextColor(tk.Muted), s.NoShrink(true), s.MaxLines(1))
		})
	})
	row.OnClick(func() {
		h.Pick(hit)
	})
}

// searchResultNotes draws the tally, source note, cap and no-match lines.
func searchResultNotes(ch Chrome, h SearchHost, rows []SearchRow, query string) {
	tk, sz := ch.Theme, ch.Metrics
	// The honesty lines: the tally, the source's note, the cap.
	if h.Note() == "" && len(rows) > 0 {
		i18n.Text(h.Summary()).Style(s.FontSize(sz.CapsSize), s.TextColor(tk.Faint), s.NoShrink(true), s.MaxLines(1))
	}
	if h.Note() != "" {
		i18n.Text(h.Note()).Style(s.FontSize(sz.BodySize), s.TextColor(tk.Muted), s.NoShrink(true), s.MaxLines(2))
		if h.Hint() != "" {
			i18n.Text(h.Hint()).Style(s.FontSize(sz.CapsSize), s.TextColor(tk.Faint), s.NoShrink(true), s.MaxLines(2))
		}
	}
	if h.Capped() || h.Overflow() {
		i18n.Text(i18n.Sprintf("Only the first %d matches are shown", h.Cap)).Style(s.FontSize(sz.CapsSize), s.TextColor(tk.Faint), s.NoShrink(true), s.MaxLines(1))
	}
	if h.Note() == "" && len(rows) == 0 && strings.TrimSpace(query) != "" {
		i18n.Text("No matches").Style(s.FontSize(sz.BodySize), s.TextColor(tk.Muted), s.NoShrink(true), s.MaxLines(1))
	}
}
