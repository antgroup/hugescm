package overlays

// search.go renders the workspace search float: option chips, replace
// fields, globs and the result rows. The scan, replace plan and verbs
// stay in the app; the rows arrive already trimmed.

import (
	"fmt"
	"runtime"
	"strings"

	"github.com/antgroup/hugescm/internal/crane/chrome"
	"github.com/antgroup/hugescm/internal/crane/i18n"
	"github.com/antgroup/hugescm/internal/icons"
	"github.com/egoist/mygo/ui"
)

// SearchHost is one frame's search float data and verbs.
type SearchHost struct {
	Open     *bool
	Query    *string
	Sel      *int
	Revealed *int
	Scroll   *ui.ScrollState

	ReplaceText *string
	Include     *string
	Exclude     *string
	ChordText   *bool // the macOS Option-chord character guard

	MatchCase, WholeWord, Regex bool
	Rows                        []SearchRow // already display-capped and trimmed
	Capped                      bool        // the display cap was hit
	Overflow                    bool        // the scan itself was capped
	Loading                     bool
	Note, Hint                  string
	Summary                     string
	History                     []string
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
func Search(c *ui.Context, ch Chrome, h SearchHost, anchor ui.Element) {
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
		chrome.FloatPlace(c, panel, anchor, false, 0)
		if h.OverlayKey(panel) {
			h.Close()
			h.Invalidate()
		}
		chrome.FloatShell(c, tk, sz, "Workspace search").Width(chrome.FloatPanelW).
			Margin(0, 0, 0, 0).Gap(sz.Small).Children(func() {
			var in ui.Element
			ui.Row(c).FillWidth().Shrink(0).AlignItems(ui.Center).Gap(sz.XS).Children(func() {
				_, in = chrome.FloatSearchField(c, tk, sz, h.Query, "Search across files", true, true)
				hist := ui.ButtonBase(c.Key("search-history")).
					Size(sz.FloatRowH, sz.FloatRowH).Shrink(0).Center().
					Radius(sz.StatusRadius).Label(i18n.T("Recent searches"))
				hist.Background(chrome.HoverFace(hist, hist.Hovered(), tk))
				hist.Children(func() { chrome.IconEl(c, "clock-05", sz.Icon, tk.Muted) })
				hist.PopoverMenuButton(func(m *ui.Menu) {
					if len(h.History) == 0 {
						m.Item(i18n.T("No recent searches")).Disabled(true)
						return
					}
					for _, q := range h.History {
						if m.Item(q).Chosen() {
							*h.Query = q
							h.Run(q)
						}
					}
				})
			})
			in.OnChange(func() {
				h.Run(*h.Query)
			})
			// Arrows and Enter arrive through the query input, the
			// shared float contract.
			n := len(rows)
			in.HandleInput(func(ev ui.InputEvent) bool {
				// An Option chord types a character on macOS after its key,
				// even when the key was taken (mygo's InputText contract):
				// the toggle already acted on the chord, so the character
				// must not land in the query.
				if ev.Kind == ui.InputText {
					if *h.ChordText {
						*h.ChordText = false
						return true
					}
					return false
				}
				*h.ChordText = false
				if ev.Kind != ui.InputKeyDown {
					return false
				}
				// The grammar's shortcuts: Alt+C case, Alt+W whole word,
				// Alt+R regex, the reference editor's own keys.
				if ev.Mods == ui.Alt {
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
					*h.ChordText = runtime.GOOS == "darwin"
					h.Invalidate()
					return true
				}
				if ev.Mods != 0 {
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

			// The query grammar: case, whole word, regex. Each chip re-runs
			// the scan; the globs below narrow the same contract.
			ui.Row(c).FillWidth().Shrink(0).AlignItems(ui.Center).
				Gap(sz.XS).Children(func() {
				optionChip(c, ch, "search-case", "Aa",
					"Match case (Alt+C; off follows smart case)", h.MatchCase, h.FlipCase)
				optionChip(c, ch, "search-word", "Word",
					"Whole word (Alt+W)", h.WholeWord, h.FlipWord)
				optionChip(c, ch, "search-regex", ".*",
					"Regular expression (Alt+R)", h.Regex, h.FlipRegex)
			})

			// The replace row: the text to write, and the counted verb.
			ui.Row(c).FillWidth().Shrink(0).AlignItems(ui.Center).
				Gap(sz.XS).Children(func() {
				_, rin := chrome.FloatField(c, tk, sz, h.ReplaceText, "Replace with…", true)
				rin.OnChange(func() { h.Invalidate() })
				rin.HandleInput(func(ev ui.InputEvent) bool {
					if ev.Kind == ui.InputKeyDown && ev.Mods == 0 && ev.Key == ui.KeyEnter {
						h.PlanStart()
						return true
					}
					return false
				})
				btn := ui.ButtonBase(c.Key("search-replace-all")).
					Shrink(0).Height(sz.FloatRowH).PaddingX(sz.Gap).
					Radius(sz.StatusRadius).Label(i18n.T("Replace All"))
				btn.Background(chrome.HoverFace(btn, btn.Hovered(), tk))
				btn.Children(func() {
					i18n.Text(c, "Replace All").FontSize(sz.BodySize).
						TextColor(tk.Muted).Shrink(0)
				})
				if btn.Clicked() {
					h.PlanStart()
				}
			})

			// Glob filters ride under the query: ripgrep -g patterns,
			// comma-separated, empty fields mean no narrowing.
			ui.Row(c).FillWidth().Shrink(0).AlignItems(ui.Center).
				Gap(sz.XS).Children(func() {
				_, iin := chrome.FloatField(c, tk, sz, h.Include, "files to include (e.g. *.go)", true)
				iin.OnChange(func() {
					h.Run(*h.Query)
				})
				_, ein := chrome.FloatField(c, tk, sz, h.Exclude, "files to exclude", true)
				ein.OnChange(func() {
					h.Run(*h.Query)
				})
			})

			if len(rows) > 0 {
				chrome.CapsTitle(c, tk, sz, "Matches")
				ui.Scroll(c).Grow(1).
					MaxHeight(float32(CommandCenterRows) * sz.FloatRowH).
					MinHeight(0).TrackScroll(h.Scroll).
					Label("Search results").Children(func() {
					ui.Column(c).FillWidth().Children(func() {
						for i, hit := range rows {
							picked := i == sel
							row := ui.ButtonBase(c.Key(fmt.Sprintf("search %d %s %d", i, hit.Path, hit.Line))).
								FillWidth().Shrink(0).Height(sz.FloatRowH).
								Radius(sz.SheetRadius).
								Label(fmt.Sprintf("Match %s:%d", hit.Path, hit.Line+1))
							row.Background(chrome.RowFace(row, picked, tk))
							chrome.RowMark(row, picked, tk, sz)
							if picked && *h.Revealed != i {
								row.ScrollIntoView()
								*h.Revealed = i
							}
							row.Tooltip(hit.Path + ":" + fmt.Sprint(hit.Line+1))
							row.Children(func() {
								ui.Row(c).FillWidth().PaddingX(sz.Gap).
									AlignItems(ui.Center).Gap(sz.XS).Children(func() {
									chrome.IconEl(c, icons.Slot(hit.Path), sz.Icon, tk.Muted)
									// The code takes the row's room and clips;
									// the location keeps its column.
									ui.Row(c).Grow(1).MinWidth(0).MinHeight(0).Clip().
										AlignItems(ui.Center).Children(func() {
										lineText(c, ch, hit.Text, hit.Hits)
									})
									if picked || row.Hovered() {
										rep := ui.ButtonBase(c.Key(fmt.Sprintf("replace-one %d %s %d", i, hit.Path, hit.Line))).
											Size(sz.HeadBtn, sz.HeadBtn).Shrink(0).Center().
											Radius(sz.RadiusS).Label(i18n.T("Replace the first match on this line"))
										rep.Background(chrome.HoverFace(rep, rep.Hovered(), tk))
										rep.Children(func() { chrome.IconEl(c, "edit-02", sz.Icon, tk.Muted) })
										if rep.Clicked() {
											h.ReplaceOne(hit)
										}
									}
									ui.Text(c, hit.Location).
										FontSize(sz.CapsSize).TextColor(tk.Muted).
										Shrink(0).MaxLines(1)
								})
							})
							if row.Clicked() {
								h.Pick(hit)
							}
						}
					})
				})
			}

			// The honesty lines: a live scan, its tally, the source's note, the cap.
			if h.Loading {
				i18n.Text(c, "Searching…").FontSize(sz.BodySize).
					TextColor(tk.Faint).Shrink(0).MaxLines(1)
			}
			if !h.Loading && h.Note == "" && len(rows) > 0 {
				i18n.Text(c, h.Summary).FontSize(sz.CapsSize).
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
			if h.Capped || h.Overflow {
				i18n.Text(c, i18n.Sprintf("Only the first %d matches are shown", h.Cap)).
					FontSize(sz.CapsSize).TextColor(tk.Faint).Shrink(0).MaxLines(1)
			}
			if !h.Loading && h.Note == "" && len(rows) == 0 &&
				strings.TrimSpace(*h.Query) != "" {
				i18n.Text(c, "No matches").FontSize(sz.BodySize).
					TextColor(tk.Muted).Shrink(0).MaxLines(1)
			}
		})
	})
	h.AfterClose()
}
