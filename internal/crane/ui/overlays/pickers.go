package overlays

// pickers.go renders the branch picker and the recent-repositories menu.
// The branch list, the repo history and the verbs stay in the app.

import (
	"fmt"
	"strings"

	"github.com/antgroup/hugescm/internal/crane/chrome"
	"github.com/antgroup/hugescm/internal/crane/i18n"
	"github.com/egoist/mygo/ui"
)

// BranchPickerHost is one frame's branch picker data and verbs.
type BranchPickerHost struct {
	Open     *bool
	Query    *string
	Sel      *int
	Revealed *int
	Scroll   *ui.ScrollState

	Rows []string // already filtered by the query
	// Current and CurrentPlaceholder describe HEAD; an unborn/detached
	// sentinel is not a branch and cannot be switched to.
	Current            string
	CurrentPlaceholder bool
	CanCreate          bool
	Sync               Sync

	Create     func(query string)
	Pick       func(name string)
	Invalidate func()
}

// BranchPicker is the branch widget's popover: filter, create row and
// the local branch list.
func BranchPicker(c *ui.Context, ch Chrome, h BranchPickerHost, anchor ui.Element) {
	tk, sz := ch.Theme, ch.Metrics
	// The panel grows upward from the status bar item, one xs step clear.
	ui.DialogBase(c, h.Open, func(backdrop, panel ui.Element) {
		backdrop.Background(ch.Scrim)
		chrome.FloatPlace(c, panel, anchor, true, sz.XS)
		rows := h.Rows
		current := h.Current
		// Keep the pick within the narrowed list.
		if *h.Sel >= len(rows) {
			*h.Sel = len(rows) - 1
		}
		if *h.Sel < 0 {
			*h.Sel = 0
		}
		chrome.FloatShell(c, tk, sz, "Branch picker").Width(chrome.FloatPanelW).
			Gap(sz.Small).Children(func() {
			// The filter names both verbs; a change resets the pick and reveal.
			_, in := chrome.FloatSearch(c, tk, sz, h.Query,
				"Switch or type to create a branch…")
			in.OnChange(func() {
				*h.Sel = 0
				*h.Revealed = -1
				h.Invalidate()
			})
			// Upstream drift in the status bar's arrow vocabulary.
			if h.Sync.OK {
				upstream, ahead, behind := h.Sync.Upstream, h.Sync.Ahead, h.Sync.Behind
				ui.Row(c).Shrink(0).FillWidth().Padding(sz.XS, sz.Gap).
					AlignItems(ui.Center).Gap(sz.XS).
					Label(fmt.Sprintf("%d ahead, %d behind %s", ahead, behind, upstream)).
					Children(func() {
						ui.Text(c, upstream).FontSize(sz.BodySize).
							TextColor(tk.Muted).Shrink(1).MaxLines(1).MinWidth(0)
						if ahead == 0 && behind == 0 {
							i18n.Text(c, "up to date").FontSize(sz.BodySize).
								TextColor(tk.Faint).Shrink(0)
							return
						}
						if ahead > 0 {
							i18n.Text(c, fmt.Sprintf("↑%d", ahead)).Font(ch.MonoFont).
								FontSize(sz.MonoSize).TextColor(tk.Muted).Shrink(0)
						}
						if behind > 0 {
							i18n.Text(c, fmt.Sprintf("↓%d", behind)).Font(ch.MonoFont).
								FontSize(sz.MonoSize).TextColor(tk.Muted).Shrink(0)
						}
					})
			}
			// Arrows and Enter arrive through the filter input.
			sel := *h.Sel
			n := len(rows)
			query := strings.TrimSpace(*h.Query)
			canCreate := h.CanCreate
			in.HandleInput(func(ev ui.InputEvent) bool {
				if ev.Kind != ui.InputKeyDown {
					return false
				}
				// Ctrl+Enter creates even when branches match; Enter switches.
				if ev.Key == ui.KeyEnter && ev.Mods&(ui.Ctrl|ui.Super) != 0 && canCreate {
					*h.Open = false
					h.Create(query)
					return true
				}
				if ev.Mods != 0 {
					return false
				}
				switch ev.Key {
				case ui.KeyDown:
					if sel < n-1 {
						sel++
					}
					*h.Sel = sel
					h.Invalidate()
					return true
				case ui.KeyUp:
					if sel > 0 {
						sel--
					}
					*h.Sel = sel
					h.Invalidate()
					return true
				case ui.KeyEnter:
					if sel >= 0 && sel < n {
						name := rows[sel]
						*h.Open = false
						h.Pick(name) // the dirty gate
					} else if canCreate {
						// A no-match query: the create row is the
						// only answer, so Enter takes it.
						*h.Open = false
						h.Create(query)
					}
					return true
				}
				return false
			})
			// The create row sits above the list; click or Enter creates it.
			if canCreate {
				create := ui.ButtonBase(c.Key("branch-create")).FillWidth().
					Shrink(0).Height(sz.FloatRowH).Radius(sz.SheetRadius).
					Label(i18n.T("Create branch ") + query)
				create.Background(chrome.RowFace(create, false, tk))
				create.Children(func() {
					ui.Row(c).FillWidth().PaddingX(sz.Gap).
						AlignItems(ui.Center).Gap(sz.XS).Children(func() {
						chrome.IconEl(c, "git-branch", sz.Icon, tk.Muted)
						i18n.Text(c, "Create branch").FontSize(sz.BodySize).
							TextColor(tk.Ink).Shrink(0)
						ui.Text(c, query).FontSize(sz.BodySize).
							TextColor(tk.AccentText).
							Shrink(1).MaxLines(1).MinWidth(0)
					})
				})
				if create.Clicked() {
					*h.Open = false
					h.Create(query)
				}
			}
			// A no-match query's create row is the whole answer.
			if len(rows) == 0 && canCreate {
				return
			}
			// The local branches under a scroll capped at the Command Center's
			// row budget; the picked row is revealed once per pick change.
			ui.Scroll(c).Grow(1).MaxHeight(float32(CommandCenterRows) * sz.FloatRowH).
				MinHeight(0).TrackScroll(h.Scroll).
				Label("Branch list").Children(func() {
				ui.Column(c).FillWidth().Children(func() {
					// Remote branches wait for a listing verb; both backends list locals only.
					chrome.CapsTitle(c, tk, sz, "Local Branches")
					// One xs step under the section head; the rows themselves
					// keep the CC's exact 36 pitch (no inter-row gap).
					ui.Box(c).Height(sz.XS).Shrink(0)
					// The honest empty-result line; the empty query is covered above.
					if len(rows) == 0 {
						note := "No branches match"
						if current != "" && h.CurrentPlaceholder {
							// Detached or unborn HEAD: name the state instead of
							// pretending a branch row is missing.
							note = "No branch — " + current
						}
						i18n.Text(c, note).FontSize(sz.BodySize).
							TextColor(tk.Muted).Shrink(0).MaxLines(1).
							Margin(0, 0, 0, sz.Gap)
					}
					for i, row := range rows {
						isCurrent := row == current
						picked := i == *h.Sel
						// The row leads with the branch icon and checks the current branch;
						// the current branch is never Disabled, whose dim would lie.
						btn := ui.ButtonBase(c.Key("branch " + row)).
							FillWidth().Shrink(0).Height(sz.FloatRowH).Radius(sz.SheetRadius)
						btn.Background(chrome.RowFace(btn, isCurrent || picked, tk))
						chrome.RowMark(btn, isCurrent || picked, tk, sz)
						// A pick change reveals its row once; manual scrolling is never hijacked.
						if picked && *h.Revealed != i {
							btn.ScrollIntoView()
							*h.Revealed = i
						}
						btn.Children(func() {
							ui.Row(c).FillWidth().PaddingX(sz.Gap).
								AlignItems(ui.Center).Gap(sz.XS).Children(func() {
								chrome.IconEl(c, "git-branch", sz.Icon, tk.Muted)
								// The current branch keeps ink; accent is not a list-row voice.
								ui.Text(c, row).FontSize(sz.BodySize).
									TextColor(tk.Ink).
									Shrink(1).MaxLines(1).MinWidth(0)
								if isCurrent {
									i18n.Text(c, "✓").FontSize(sz.BodySize).
										TextColor(tk.Ink).Shrink(0)
								}
							})
						})
						if btn.Clicked() {
							*h.Open = false
							h.Pick(row)
						}
					}
				})
			})
		})
	})
}

// RecentsHost is one frame's recent-repositories menu data and verbs.
type RecentsHost struct {
	Open     *bool
	Query    *string
	Sel      *int
	Revealed *int
	Scroll   *ui.ScrollState

	Roots   []Recent // already filtered by the query
	Current string
	Visible int

	Pick       func(root string)
	Choose     func()
	Invalidate func()
}

// Recents draws the recents menu: filter, rows, divider and the
// directory chooser footer. Rows use the selector family's one-line
// grammar — icon slot, name, then the parent directory as meta — so the
// full path's tail never repeats the name.
func Recents(c *ui.Context, ch Chrome, h RecentsHost, anchor ui.Element) {
	tk, sz := ch.Theme, ch.Metrics
	ui.DialogBase(c, h.Open, func(backdrop, panel ui.Element) {
		backdrop.Background(ch.Scrim)
		// The item sits at the window's bottom edge, so the panel grows
		// upward, one xs step clear of the trigger.
		chrome.FloatPlace(c, panel, anchor, true, sz.XS)
		roots := h.Roots
		current := h.Current
		// Keep the pick inside the narrowed list.
		if *h.Sel >= len(roots) {
			*h.Sel = len(roots) - 1
		}
		if *h.Sel < 0 {
			*h.Sel = 0
		}
		// The shared float width; one gap step separates search, list and
		// footer, the branch picker's own rhythm.
		chrome.FloatShell(c, tk, sz, "Recent repositories").Width(chrome.FloatPanelW).
			Gap(sz.Small).Children(func() {
			_, in := chrome.FloatSearch(c, tk, sz, h.Query, "Filter repositories")
			in.OnChange(func() {
				*h.Sel = 0
				*h.Revealed = -1
				h.Invalidate()
			})
			// Arrows and Enter arrive through the filter input, the same
			// contract the branch picker and the Command Center share.
			sel := *h.Sel
			n := len(roots)
			in.HandleInput(func(ev ui.InputEvent) bool {
				if ev.Kind != ui.InputKeyDown || ev.Mods != 0 {
					return false
				}
				switch ev.Key {
				case ui.KeyDown:
					if sel < n-1 {
						sel++
					}
					*h.Sel = sel
					h.Invalidate()
					return true
				case ui.KeyUp:
					if sel > 0 {
						sel--
					}
					*h.Sel = sel
					h.Invalidate()
					return true
				case ui.KeyEnter:
					if sel >= 0 && sel < n {
						*h.Open = false
						h.Pick(roots[sel].Root)
					}
					return true
				}
				return false
			})
			shown := 0
			shownEarly := len(roots)
			if shownEarly > 0 {
				// Eight rows are the menu's budget; the list scrolls past
				// them and the picked row is revealed once per pick change.
				ui.Scroll(c).Grow(1).MaxHeight(float32(h.Visible) * sz.FloatRowH).
					MinHeight(0).TrackScroll(h.Scroll).
					Label("Recent repositories list").Children(func() {
					ui.Column(c).FillWidth().Children(func() {
						for i, rec := range roots {
							if i >= h.Visible {
								break
							}
							shown++
							isCurrent := rec.Root == current
							picked := i == sel
							row := ui.ButtonBase(c.Key("recent-" + rec.Root)).
								FillWidth().Shrink(0).Height(sz.FloatRowH).
								Radius(sz.SheetRadius).
								Label(i18n.T("Recent ") + rec.Root)
							row.Background(chrome.RowFace(row, isCurrent || picked, tk))
							chrome.RowMark(row, isCurrent || picked, tk, sz)
							if picked && *h.Revealed != i {
								row.ScrollIntoView()
								*h.Revealed = i
							}
							row.Children(func() {
								ui.Row(c).FillWidth().PaddingX(sz.Gap).
									AlignItems(ui.Center).Gap(sz.XS).Children(func() {
									chrome.IconEl(c, "folder-01", sz.Icon, tk.Muted)
									ui.Text(c, rec.Name).FontSize(sz.BodySize).
										TextColor(tk.Ink).Shrink(1).MaxLines(1).
										MinWidth(0).Ellipsis("…")
									ui.Spacer(c).Grow(1)
									// The parent directory distinguishes two
									// same-named repositories; the name already
									// carries the path's tail.
									ui.Text(c, rec.Parent).Font(ch.MonoFont).
										FontSize(sz.MonoSize).TextColor(tk.Muted).
										Shrink(1).MaxLines(1).MinWidth(0).
										TruncateMiddle()
									// The current mark owns a fixed trailing slot so
									// every row's meta column stays flush.
									mark := ""
									if isCurrent {
										mark = "✓"
									}
									ui.Text(c, mark).FontSize(sz.BodySize).
										TextColor(tk.Ink).Width(sz.Icon).
										TextAlign(ui.Center).Shrink(0)
								})
							})
							if row.Clicked() {
								*h.Open = false
								h.Pick(rec.Root)
							}
						}
					})
				})
			}
			// The honest empty states: a filter with no answer, and a
			// history that never had one.
			if shown == 0 {
				note := "No recent repositories"
				if strings.TrimSpace(*h.Query) != "" {
					note = "No repositories match"
				}
				i18n.Text(c, note).FontSize(sz.BodySize).TextColor(tk.Muted).
					Shrink(0).MaxLines(1).Margin(0, 0, 0, sz.Gap)
			}
			if shown > 0 && shown < shownEarly {
				i18n.Textf(c, "… %d older", shownEarly-shown).
					FontSize(sz.BodySize).TextColor(tk.Faint).
					Margin(sz.Gap/2, 0, 0, sz.Gap)
			}
			if shown > 0 {
				ui.Divider(c)
			}
			// The chooser is the menu's footer row in the same grammar.
			chooser := ui.ButtonBase(c.Key("choose-directory")).
				FillWidth().Shrink(0).Height(sz.FloatRowH).Radius(sz.SheetRadius)
			chooser.Background(chrome.RowFace(chooser, false, tk))
			chooser.Children(func() {
				ui.Row(c).FillWidth().PaddingX(sz.Gap).
					AlignItems(ui.Center).Gap(sz.XS).Children(func() {
					chrome.IconEl(c, "folder-01", sz.Icon, tk.Muted)
					i18n.Text(c, "Choose directory…").FontSize(sz.BodySize).
						TextColor(tk.Ink).Shrink(0).MaxLines(1)
				})
			})
			if chooser.Clicked() {
				*h.Open = false
				h.Choose()
			}
		})
	})
}
