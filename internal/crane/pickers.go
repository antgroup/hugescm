package crane

import (
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/antgroup/hugescm/internal/crane/chrome"
	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
)

// ---- branch picker, repo chooser and recents ----

// branchPicker is the branch widget's popover: filter, create row and
// the local branch list.
func (a *App) branchPicker(c *ui.Context, anchor ui.Element) {
	t := a.tab()
	// The panel grows upward from the status bar item, one xs step clear.
	ui.DialogBase(c, &a.branchPickerOpen, func(backdrop, panel ui.Element) {
		backdrop.Background(scrimInk)
		tk := tokens(c.Theme().Dark)
		sz := sizes()
		floatPlace(c, panel, anchor, true, sz.XS)
		t.mu.Lock()
		rows := append([]string(nil), t.branches...)
		t.mu.Unlock()
		current := t.branchName()
		list := floatFilter(rows, a.branchQuery)
		// A failed walk still answers the current branch; no dead picker.
		// The unborn/detached sentinels are not branches and cannot be
		// switched to, so they never become a row.
		if len(list) == 0 && strings.TrimSpace(a.branchQuery) == "" &&
			current != "" && !placeholderBranch(current) {
			list = []string{current}
		}
		// Create only for a typed name no local branch owns.
		query := strings.TrimSpace(a.branchQuery)
		canCreate := query != ""
		if canCreate {
			if slices.Contains(rows, query) {
				canCreate = false
			}
		}
		// Keep the pick within the narrowed list.
		if a.bpSel >= len(list) {
			a.bpSel = len(list) - 1
		}
		if a.bpSel < 0 {
			a.bpSel = 0
		}
		floatShell(c, tk, sz, "Branch picker").Width(floatPanelW).
			Gap(sz.Small).Children(func() {
			// The filter names both verbs; a change resets the pick and reveal.
			_, in := floatSearch(c, tk, sz, &a.branchQuery,
				"Switch or type to create a branch…")
			in.OnChange(func() {
				a.bpSel = 0
				a.bpRevealed = -1
				a.invalidate()
			})
			// Upstream drift in the status bar's arrow vocabulary.
			if upstream, ahead, behind, ok := t.branchSync(); ok {
				ui.Row(c).Shrink(0).FillWidth().Padding(sz.XS, sz.Gap).
					AlignItems(ui.Center).Gap(sz.XS).
					Label(fmt.Sprintf("%d ahead, %d behind %s", ahead, behind, upstream)).
					Children(func() {
						ui.Text(c, upstream).FontSize(sz.BodySize).
							TextColor(tk.Muted).Shrink(1).MaxLines(1).MinWidth(0)
						if ahead == 0 && behind == 0 {
							ui.Text(c, "up to date").FontSize(sz.BodySize).
								TextColor(tk.Faint).Shrink(0)
							return
						}
						if ahead > 0 {
							ui.Text(c, fmt.Sprintf("↑%d", ahead)).Font(diffFont).
								FontSize(sz.MonoSize).TextColor(tk.Muted).Shrink(0)
						}
						if behind > 0 {
							ui.Text(c, fmt.Sprintf("↓%d", behind)).Font(diffFont).
								FontSize(sz.MonoSize).TextColor(tk.Muted).Shrink(0)
						}
					})
			}
			// Arrows and Enter arrive through the filter input.
			sel := a.bpSel
			n := len(list)
			in.HandleInput(func(ev ui.InputEvent) bool {
				if ev.Kind != ui.InputKeyDown {
					return false
				}
				// Ctrl+Enter creates even when branches match; Enter switches.
				if ev.Key == ui.KeyEnter && ev.Mods&(ui.Ctrl|ui.Super) != 0 && canCreate {
					a.branchPickerOpen = false
					go t.createBranch(query)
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
					a.bpSel = sel
					a.invalidate()
					return true
				case ui.KeyUp:
					if sel > 0 {
						sel--
					}
					a.bpSel = sel
					a.invalidate()
					return true
				case ui.KeyEnter:
					if sel >= 0 && sel < n {
						name := list[sel]
						a.branchPickerOpen = false
						a.pickBranch(name) // the dirty gate
					} else if canCreate {
						// A no-match query: the create row is the
						// only answer, so Enter takes it.
						a.branchPickerOpen = false
						go t.createBranch(query)
					}
					return true
				}
				return false
			})
			// The create row sits above the list; click or Enter creates it.
			if canCreate {
				create := ui.ButtonBase(c.Key("branch-create")).FillWidth().
					Shrink(0).Height(sz.FloatRowH).Radius(sz.SheetRadius).
					Label("Create branch " + query)
				create.Background(chrome.RowFace(create, false, tk))
				create.Children(func() {
					ui.Row(c).FillWidth().PaddingX(sz.Gap).
						AlignItems(ui.Center).Gap(sz.XS).Children(func() {
						chrome.IconEl(c, "git-branch", sz.Icon, tk.Muted)
						ui.Text(c, "Create branch").FontSize(sz.BodySize).
							TextColor(tk.Ink).Shrink(0)
						ui.Text(c, query).FontSize(sz.BodySize).
							TextColor(tk.AccentText).
							Shrink(1).MaxLines(1).MinWidth(0)
					})
				})
				if create.Clicked() {
					a.branchPickerOpen = false
					go t.createBranch(query)
				}
			}
			// A no-match query's create row is the whole answer.
			if len(list) == 0 && canCreate {
				return
			}
			// The local branches under a scroll capped at the Command Center's
			// row budget; the picked row is revealed once per pick change.
			ui.Scroll(c).Grow(1).MaxHeight(float32(ccRowsVisible) * sz.FloatRowH).
				MinHeight(0).TrackScroll(&a.bpListSc).
				Label("Branch list").Children(func() {
				ui.Column(c).FillWidth().Children(func() {
					// Remote branches wait for a listing verb; both backends list locals only.
					capsTitle(c, tk, sz, "Local Branches")
					// One xs step under the section head; the rows themselves
					// keep the CC's exact 36 pitch (no inter-row gap).
					ui.Box(c).Height(sz.XS).Shrink(0)
					// The honest empty-result line; the empty query is covered above.
					if len(list) == 0 {
						note := "No branches match"
						if current != "" && placeholderBranch(current) {
							// Detached or unborn HEAD: name the state instead of
							// pretending a branch row is missing.
							note = "No branch — " + current
						}
						ui.Text(c, note).FontSize(sz.BodySize).
							TextColor(tk.Muted).Shrink(0).MaxLines(1).
							Margin(0, 0, 0, sz.Gap)
					}
					for i, name := range list {
						row := name
						isCurrent := row == current
						picked := i == a.bpSel
						// The row leads with the branch icon and checks the current branch;
						// the current branch is never Disabled, whose dim would lie.
						btn := ui.ButtonBase(c.Key("branch " + row)).
							FillWidth().Shrink(0).Height(sz.FloatRowH).Radius(sz.SheetRadius)
						btn.Background(chrome.RowFace(btn, isCurrent || picked, tk))
						chrome.RowMark(btn, isCurrent || picked, tk, sz)
						// A pick change reveals its row once; manual scrolling is never hijacked.
						if picked && a.bpRevealed != i {
							btn.ScrollIntoView()
							a.bpRevealed = i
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
									ui.Text(c, "✓").FontSize(sz.BodySize).
										TextColor(tk.Ink).Shrink(0)
								}
							})
						})
						if btn.Clicked() {
							a.branchPickerOpen = false
							a.pickBranch(row)
						}
					}
				})
			})
		})
	})
}

// pickBranch switches at once on a clean tree, else opens the stash
// confirm; snapshots land before the merge.
func (a *App) pickBranch(name string) {
	t := a.tab()
	if t == nil || placeholderBranch(name) || name == t.branchName() {
		return
	}
	staged := t.stagedSnapshot()
	unstaged := t.unstagedSnapshot()
	dirty := len(mergeChanges(staged, unstaged))
	if dirty > 0 {
		a.mu.Lock()
		a.confirmSwitchBranch = name
		a.confirmSwitchCount = dirty
		a.confirmSwitch = true
		a.mu.Unlock()
		a.invalidate()
		return
	}
	go t.checkoutBranch(name)
}

// chooseRepoDialog opens the native chooser and opens the answer as the
// window's repository.
func (a *App) chooseRepoDialog() {
	paths, err := mygo.Dialog.Open(mygo.OpenDialogOptions{
		Directory:   true,
		Title:       "Open a repository",
		DefaultPath: a.repoRoot(),
	})
	if err != nil || len(paths) == 0 {
		return
	}
	a.requestOpenTab(paths[0])
}

// recentsSnapshot copies the recent-repository list for a frame.
func (a *App) recentsSnapshot() []string {
	a.mu.Lock()
	defer a.mu.Unlock()
	return append([]string(nil), a.recentRepos...)
}

// recentsVisible caps the menu at eight rows.
const recentsVisible = 8

// recentsPopover draws the recents menu: filter, rows, divider and the
// directory chooser footer. Rows use the selector family's one-line
// grammar — icon slot, name, then the parent directory as meta — so the
// full path's tail never repeats the name.
func (a *App) recentsPopover(c *ui.Context, anchor ui.Element) {
	ui.DialogBase(c, &a.recentsOpen, func(backdrop, panel ui.Element) {
		backdrop.Background(scrimInk)
		tk := tokens(c.Theme().Dark)
		sz := sizes()
		// The item sits at the window's bottom edge, so the panel grows
		// upward, one xs step clear of the trigger.
		floatPlace(c, panel, anchor, true, sz.XS)
		recents := filterRecents(a.recentsSnapshot(), strings.TrimSpace(a.recentsQuery))
		current := a.repoRoot()
		q := strings.TrimSpace(a.recentsQuery)
		// Keep the pick inside the narrowed list.
		if a.recentsSel >= len(recents) {
			a.recentsSel = len(recents) - 1
		}
		if a.recentsSel < 0 {
			a.recentsSel = 0
		}
		// The shared float width; one gap step separates search, list and
		// footer, the branch picker's own rhythm.
		floatShell(c, tk, sz, "Recent repositories").Width(floatPanelW).
			Gap(sz.Small).Children(func() {
			_, in := floatSearch(c, tk, sz, &a.recentsQuery, "Filter repositories")
			in.OnChange(func() {
				a.recentsSel = 0
				a.recentsRevealed = -1
				a.invalidate()
			})
			// Arrows and Enter arrive through the filter input, the same
			// contract the branch picker and the Command Center share.
			sel := a.recentsSel
			n := len(recents)
			in.HandleInput(func(ev ui.InputEvent) bool {
				if ev.Kind != ui.InputKeyDown || ev.Mods != 0 {
					return false
				}
				switch ev.Key {
				case ui.KeyDown:
					if sel < n-1 {
						sel++
					}
					a.recentsSel = sel
					a.invalidate()
					return true
				case ui.KeyUp:
					if sel > 0 {
						sel--
					}
					a.recentsSel = sel
					a.invalidate()
					return true
				case ui.KeyEnter:
					if sel >= 0 && sel < n {
						a.recentsOpen = false
						a.requestOpenTab(recents[sel])
					}
					return true
				}
				return false
			})
			shown := 0
			shownEarly := len(recents)
			if shownEarly > 0 {
				// Eight rows are the menu's budget; the list scrolls past
				// them and the picked row is revealed once per pick change.
				ui.Scroll(c).Grow(1).MaxHeight(float32(recentsVisible) * sz.FloatRowH).
					MinHeight(0).TrackScroll(&a.recentsSc).
					Label("Recent repositories list").Children(func() {
					ui.Column(c).FillWidth().Children(func() {
						for i, root := range recents {
							if i >= recentsVisible {
								break
							}
							shown++
							rootPath := root
							isCurrent := rootPath == current
							picked := i == sel
							row := ui.ButtonBase(c.Key("recent-" + rootPath)).
								FillWidth().Shrink(0).Height(sz.FloatRowH).
								Radius(sz.SheetRadius).
								Label("Recent " + rootPath)
							row.Background(chrome.RowFace(row, isCurrent || picked, tk))
							chrome.RowMark(row, isCurrent || picked, tk, sz)
							if picked && a.recentsRevealed != i {
								row.ScrollIntoView()
								a.recentsRevealed = i
							}
							row.Children(func() {
								ui.Row(c).FillWidth().PaddingX(sz.Gap).
									AlignItems(ui.Center).Gap(sz.XS).Children(func() {
									chrome.IconEl(c, "folder-01", sz.Icon, tk.Muted)
									ui.Text(c, filepath.Base(rootPath)).FontSize(sz.BodySize).
										TextColor(tk.Ink).Shrink(1).MaxLines(1).
										MinWidth(0).Ellipsis("…")
									ui.Spacer(c).Grow(1)
									// The parent directory distinguishes two
									// same-named repositories; the name already
									// carries the path's tail.
									ui.Text(c, tildeParent(rootPath)).Font(diffFont).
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
								a.recentsOpen = false
								a.requestOpenTab(rootPath)
							}
						}
					})
				})
			}
			// The honest empty states: a filter with no answer, and a
			// history that never had one.
			if shown == 0 {
				note := "No recent repositories"
				if q != "" {
					note = "No repositories match"
				}
				ui.Text(c, note).FontSize(sz.BodySize).TextColor(tk.Muted).
					Shrink(0).MaxLines(1).Margin(0, 0, 0, sz.Gap)
			}
			if shown > 0 && shown < shownEarly {
				ui.Textf(c, "… %d older", shownEarly-shown).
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
					ui.Text(c, "Choose directory…").FontSize(sz.BodySize).
						TextColor(tk.Ink).Shrink(0).MaxLines(1)
				})
			})
			if chooser.Clicked() {
				a.recentsOpen = false
				a.chooseRepoDialog()
			}
		})
	})
}

// filterRecents narrows the recent repositories by the name the row
// leads with AND the path it shows: a parent segment the user can see
// must not empty the menu.
func filterRecents(recents []string, q string) []string {
	if q == "" {
		return recents
	}
	kept := make([]string, 0, len(recents))
	for _, root := range recents {
		if fuzzyMatch(filepath.Base(root), q) != nil || fuzzyMatch(root, q) != nil {
			kept = append(kept, root)
		}
	}
	return kept
}

// tildeParent names a repository's parent directory for the picker's
// meta voice, abbreviating the home directory and keeping both ends
// when the row truncates it.
func tildeParent(root string) string {
	parent := filepath.Dir(root)
	if home, err := os.UserHomeDir(); err == nil && home != "" {
		if rel, err := filepath.Rel(home, parent); err == nil && rel != ".." &&
			!strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
			if rel == "." {
				return "~"
			}
			return "~/" + filepath.ToSlash(rel)
		}
	}
	return parent
}
