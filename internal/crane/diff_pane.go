package crane

// diff_pane.go dispatches the Changes, History, Stashes and commit-detail
// faces, and paints the commit card.

import (
	"fmt"

	"github.com/egoist/mygo/ui"

	"github.com/antgroup/hugescm/internal/crane/chrome"
	"github.com/antgroup/hugescm/internal/crane/files"
	"github.com/antgroup/hugescm/internal/crane/git"
	"github.com/antgroup/hugescm/internal/crane/i18n"
	"github.com/antgroup/hugescm/internal/crane/views"
)

// diffFont lives in appearance.go: the code family with the user's font
// in front.

// diffPane dispatches the Changes surface and the per-view panes.
func (a *App) diffPane(c *ui.Context) {
	tk := tokens(c.Theme().Dark)
	sz := sizes()
	t := a.tab()
	if t == nil {
		a.diffPlaceholder(c)
		return
	}
	if t.viewSel == viewStashes {
		a.stashPane(c, tk, sz)
		return
	}
	// The Files view's reader or its file-history lane, selected by state.
	if t.viewSel == viewFiles {
		path, sel, patchOpen := t.fileHistState()
		switch {
		case path == "":
			a.filesPane(c, tk, sz)
		case sel != "" && patchOpen:
			a.fileHistPatchPane(c, t, tk, sz)
		case sel != "":
			a.fileHistCardPane(c, t, tk, sz)
		default:
			a.fileHistListPane(c, t, tk, sz)
		}
		return
	}
	// History and Graph share the detail card keyed by the commit hash.
	if t.viewSel == viewHistory || t.viewSel == viewGraph {
		a.vcsCommitFace(c, t, tk, sz)
		return
	}
	if t.viewSel != viewChanges {
		a.diffPlaceholder(c)
		return
	}
	staged, unstaged := t.stagedSnapshot(), t.unstagedSnapshot()
	rows := files.MergeChanges(staged, unstaged)
	path := t.selFile
	// A selection whose file left the status is no selection; the clean
	// tree falls through to its recent-commits face even when the list
	// column that would have cleared it is collapsed.
	if path != "" && !hasPath(staged, path) && !hasPath(unstaged, path) {
		path = ""
	}
	included := hasPath(staged, path)
	mode := t.fallbackDiffMode(path, staged, unstaged)
	a.wantDiff(t, path, mode)

	// No selection: the empty state speaks inside the working pane card.
	if path == "" {
		// A clean tree shows recent commits; an un-picked tree keeps the note.
		if len(rows) == 0 {
			a.recentMain(c, tk, sz)
			return
		}
		a.workPane(c, tk, sz, "diff pane", func() {
			chrome.EmptyPrompt(c, tk, sz, "No file selected", nil)
		})
		return
	}
	// The diff face is the working pane card with a header and body.
	a.workPane(c, tk, sz, "diff pane", func() {
		a.diffHeader(c, t, nil, path, included, mode, rows, tk, sz)
		a.diffBody(c, t, path, mode, tk, sz)
	})
}

// vcsPane folds the commit views' surface into the full-width VCS face.
func (a *App) vcsPane(c *ui.Context) {
	tk := tokens(c.Theme().Dark)
	sz := sizes()
	t := a.tab()
	if t == nil {
		a.diffPane(c)
		return
	}
	if t.viewSel == viewStashes {
		a.stashPane(c, tk, sz)
		return
	}
	a.vcsCommitFace(c, t, tk, sz)
}

// vcsCommitFace shows the detail card or the opened file's patch.
func (a *App) vcsCommitFace(c *ui.Context, t *workspaceTab, tk theme, sz metrics) {
	card := true
	t.mu.Lock()
	opened, pick, loadedFor := t.selCommitFile, t.selCommit, t.commitFilesLoadedFor
	files := t.commitFiles
	t.mu.Unlock()
	if opened != "" && loadedFor == pick {
		for _, f := range files {
			if f.Path == opened {
				card = false
				break
			}
		}
	}
	if !card {
		a.commitDiffPane(c, t, opened, tk, sz)
		return
	}
	a.historyPane(c, tk, sz)
}

// stashEmptyFace is the stashes view's empty face: the view's glyph,
// the fact, and — while the tree is dirty — the one action.
func (a *App) stashEmptyFace(c *ui.Context, t *workspaceTab, tk theme, sz metrics) {
	b := t.backend
	canStash := b != nil && b.CanStashCreate()
	dirty := false
	if canStash {
		dirty = len(files.MergeChanges(t.stagedSnapshot(), t.unstagedSnapshot())) > 0
	}
	a.workPane(c, tk, sz, "stash pane", func() {
		ui.Column(c).Fill().Grow(1).MinHeight(0).Center().
			Padding(sz.Mid, sz.Pad).Children(func() {
			// One column on the pane's centre line.
			ui.Column(c).AlignItems(ui.Center).Gap(sz.Gap).Children(func() {
				chrome.IconEl(c, "archive-02", sz.Icon, tk.Faint)
				i18n.Text(c, "No stashes yet").FontSize(sz.BodySize).
					TextColor(tk.Muted).TextAlign(ui.Center)
				switch {
				case dirty:
					// The dirty tree's one verb; the button's own face carries it.
					btn := ui.ButtonBase(c.Key("stashes-empty-stash")).
						Height(sz.PrimaryH).Shrink(0).Center().
						Radius(sz.RadiusS).Background(tk.AccentBg).
						BorderWidth(sz.HairlineW).BorderColor(tk.AccentBorder).
						Padding(0, sz.Mid).Label(i18n.T("Stash changes"))
					btn.Children(func() {
						i18n.Text(c, "Stash changes").FontSize(sz.BodySize).
							TextColor(tk.OnAccent)
					})
					if btn.Clicked() {
						go t.stashAll()
					}
				case canStash:
					// The clean tree's reason for the missing verb.
					i18n.Text(c, "Working tree clean").FontSize(sz.BodySize).
						TextColor(tk.Faint).TextAlign(ui.Center)
				}
			})
		})
	})
}

// stashPane shows the picked stash's title and per-file viewers.
func (a *App) stashPane(c *ui.Context, tk theme, sz metrics) {
	t := a.tab()
	rows := t.stashesSnapshot()
	// No stashes: the empty face carries the action; the column keeps the fact.
	if len(rows) == 0 {
		a.stashEmptyFace(c, t, tk, sz)
		return
	}
	a.wantStashDiff(t)
	var picked *git.StashRow
	for i := range rows {
		if rows[i].Index == t.pickedStash() {
			picked = &rows[i]
			break
		}
	}
	// No pick: the note speaks inside the working pane card; the face has
	// no head.
	if picked == nil {
		a.workPane(c, tk, sz, "stash pane", func() {
			chrome.EmptyPrompt(c, tk, sz, "No stash selected", nil)
		})
		return
	}
	// The stash face is one card over the floor; the caller wrapper carries
	// the rim seams.
	ui.Column(c).Fill().Grow(1).MinWidth(0).MinHeight(0).
		Background(tk.Floor).Label(i18n.T("stash card floor")).Children(func() {
		a.faceMargin(ui.Column(c).Grow(1).MinWidth(0).MinHeight(0), sz).
			Children(func() {
				chrome.BlockShell(c, tk, sz, "stash card").Fill().Grow(1).MinWidth(0).MinHeight(0).Children(func() {
					// The card head carries the stash identity and its reference.
					ref := fmt.Sprintf("stash@{%d}", picked.Index)
					chrome.CardHead(c, diffFont, tk, sz, "Stash", ref, func(ui.Element) {
						chrome.GhostIconBtn(c, tk, sz, "copy-stash", "Copy stash reference", "clipboard-copy",
							func() { a.setClipboardFn(ref) })
					})
					adds, dels := t.stashCountsSnapshot()
					k := t.stashDiffMeta()
					want := ref
					files := t.stashFilesSnapshot()
					ui.Column(c).Fill().Grow(1).MinHeight(0).Children(func() {
						// The body speaks the subject, author, clocks and changeset count.
						ui.Column(c).FillWidth().Shrink(0).Padding(sz.ContentPad, sz.Pad).Gap(sz.ContentGap).Children(func() {
							ui.Text(c, picked.Message).FontSize(sz.TitleSize).FontWeight(600).
								TextColor(tk.Ink).Shrink(1).MaxLines(2).MinWidth(0)
							ui.Row(c).Shrink(0).FillWidth().AlignItems(ui.Center).Gap(sz.XS).
								Children(func() {
									initial := " "
									if r := []rune(picked.Author); len(r) > 0 {
										initial = string(r[:1])
									}
									ui.Box(c).Width(sz.TabAvatar).Height(sz.TabAvatar).
										Radius(sz.RadiusS).Shrink(0).Background(tk.Sunken2).
										Children(func() {
											ui.Text(c, initial).FontSize(sz.BodySize).
												TextColor(tk.Muted).TextAlign(ui.Center)
										})
									ui.Text(c, picked.Author).FontSize(sz.BodySize).
										TextColor(tk.Ink).Shrink(0)
									i18n.Textf(c, "%s · %s", relTime(picked.When),
										picked.When.Format("Jan 2, 2006 15:04")).FontSize(sz.BodySize).
										TextColor(tk.Muted).Shrink(1).MaxLines(1).MinWidth(0)
								})
							if len(files) > 0 {
								ui.Row(c).Shrink(0).FillWidth().Gap(sz.Gap).
									AlignItems(ui.Center).Children(func() {
									i18n.Textf(c, "%d file%s changed", len(files),
										plural(len(files))).
										FontSize(sz.BodySize).TextColor(tk.Muted).Shrink(0)
									if adds > 0 {
										i18n.Textf(c, "+%d", adds).Font(diffFont).FontSize(sz.MonoSize).
											TextColor(tk.Success).Shrink(0)
									}
									if dels > 0 {
										i18n.Textf(c, "−%d", dels).Font(diffFont).FontSize(sz.MonoSize).
											TextColor(tk.DeleText).Shrink(0)
									}
								})
							}
						})
						ui.Column(c).Fill().Grow(1).MinHeight(0).Children(func() {
							switch {
							case t.stashFailedNow() == want:
								// The latch names the read that failed; retry here
								// rather than letting every frame re-aim it.
								chrome.RetryPrompt(c, tk, sz, "Could not read the stash diff",
									fmt.Sprintf("stash-retry-%d", picked.Index),
									func() { go t.loadStashDiff(picked.Index) })
							case t.stashBusyNow() || k != want:
								a.diffSkeleton(c, tk, sz)
							case len(files) == 0:
								chrome.FlatNote(c, "No differences", ui.Transparent, tk, sz)
							default:
								// The scroll face rounds its rows at the card radius.
								ui.Scroll(c).FillWidth().Fill().Grow(1).MinHeight(0).Radius(sz.BlockRadius).Children(func() {
									ui.Column(c).FillWidth().Gap(sz.ContentGap).Padding(sz.Mid, sz.Pad).Children(func() {
										for _, s := range files {
											// Each file block gets its own name head above the diff.
											a.stashFileHead(c, s, tk, sz)
											if s.Binary {
												// The head named the path; keep only the binary verdict.
												i18n.Textf(c, "Binary — no text shown").
													Font(diffFont).FontSize(sz.MonoSize).TextColor(tk.Muted)
												continue
											}
											a.stashDiffViewer(c, t, s, tk, sz)
										}
									})
								})
							}
						})
					})
				})
			})
	})
}

// historyPane shows the picked commit's detail card, shared with the
// file-history lane.
func (a *App) historyPane(c *ui.Context, tk theme, sz metrics) {
	t := a.tab()
	// No commits: the face speaks the state and offers the next step.
	loaded, has := t.historyStates()
	if !has {
		if t.historyFailedNow() {
			a.workPane(c, tk, sz, "history pane", func() {
				chrome.RetryPrompt(c, tk, sz, "Could not read the history",
					"history-pane-retry", func() { go t.loadHistory() })
			})
			return
		}
		note := "Reading history…"
		var action func()
		if loaded {
			// The main pane speaks the next step; the list column keeps the fact.
			note = "Make the first commit"
			action = func() { a.emptyOpenChanges(c, t, tk, sz) }
		}
		a.workPane(c, tk, sz, "history pane", func() {
			chrome.EmptyPrompt(c, tk, sz, note, action)
		})
		return
	}
	go t.loadCommitFiles() // the build must not sit on the backend IO; the loader invalidates
	cm, picked := t.commitByHash(t.selCommit)
	var files []git.CommitFile // a copy under one lock: the card renders outside it
	var filesFor string
	t.mu.Lock()
	files, filesFor = t.commitFiles, t.commitFilesLoadedFor
	t.mu.Unlock()
	// Debug probe for the card's measured extent.
	if tv := a.termView; debugLogWanted() && picked && tv != nil {
		debugLog("card files: n=%d fresh=%v rowH=%.1f listH=%.1f dip=%.1fx%.1f fontPt=%.1f bodySize=%.1f monoSize=%.1f",
			len(files), filesFor == cm.Hash, sz.RowH, min(float32(len(files))*sz.RowH, 220),
			tv.CellDipW, tv.CellDipH, tv.FontPt, sz.BodySize, sz.MonoSize)
	}
	if filesFor != cm.Hash && picked {
		files = nil // a stale rows half (selection outpaced the loader)
	}
	// The back ghost keys on an explicit pick, not the auto-picked tip.
	chained := t.selCommit != ""
	// The floor wrapper carries the rim seams; the card floats over the mat.
	ui.Column(c).Fill().Grow(1).MinWidth(0).MinHeight(0).
		Background(tk.Floor).Label(i18n.T("history card floor")).Children(func() {
		// The card's open-in-place verb; the head mounts only while a chain
		// holds.
		openCard := func() {
			var back *cardBack
			if chained {
				back = &cardBack{label: "Back to the commit list", fn: func() {
					// The pick's clear is the way back; opened files go with it.
					t.mu.Lock()
					t.selCommit, t.selCommitFile = "", ""
					t.mu.Unlock()
					a.invalidate()
				}}
			}
			a.commitCard(c, cm, files, picked, "", t.selCommitFile,
				func(p string) {
					t.mu.Lock()
					// A file click is a pick too: pin the auto-reposed commit first.
					if t.selCommit == "" {
						t.selCommit = cm.Hash
					}
					t.selCommitFile = p
					t.mu.Unlock()
					a.invalidate()
				}, tk, sz, back)
		}
		// The seam wrapper carries the working face's outer rims.
		a.faceMargin(ui.Column(c).Grow(1).MinWidth(0).MinHeight(0), sz).
			Children(openCard)
	})
}

// commitCard renders the commit detail card, shared with the file-history
// lane.
func (a *App) commitCard(c *ui.Context, cm git.CommitRow, files []git.CommitFile, picked bool, watched string, pickedPath string, openFile func(path string), tk theme, sz metrics, back *cardBack) {
	// Un-picked: the empty state inside the working pane card.
	if !picked {
		a.workPane(c, tk, sz, "history pane", func() {
			chrome.EmptyPrompt(c, tk, sz, "No commit selected", nil)
		})
		return
	}
	a.commitCardBody(c, cm, files, watched, pickedPath, openFile, tk, sz, back)
}

// commitCardBody renders the picked card: subject, author, body and
// changeset. The card itself lives in internal/crane/views.
func (a *App) commitCardBody(c *ui.Context, cm git.CommitRow, files []git.CommitFile, watched string, pickedPath string, openFile func(path string), tk theme, sz metrics, back *cardBack) {
	var vb *views.CardBack
	if back != nil {
		vb = &views.CardBack{Label: back.label, Fn: back.fn}
	}
	views.CommitCard(c, cm, files, watched, pickedPath, openFile, a.commitCardChrome(tk, sz), tk, sz, vb)
}

// commitCardChrome is the commit card's app-side chrome.
func (a *App) commitCardChrome(tk theme, sz metrics) views.CommitCardChrome {
	return views.CommitCardChrome{
		MonoFont: diffFont,
		MainTabStrip: func(c *ui.Context) {
			a.mainTabStrip(c, tk, sz)
		},
		Copy: a.setClipboardFn,
	}
}

// commitDiffPane shows the opened file's read-only commit patch.
func (a *App) commitDiffPane(c *ui.Context, t *workspaceTab, path string, tk theme, sz metrics) {
	a.wantCommitPatch(t)
	hash := t.selCommitShort()
	d := t.commitPatchSnapshot()
	// The floor wrapper carries the rim seams; the patch card rides above
	// it.
	ui.Column(c).Fill().Grow(1).MinWidth(0).MinHeight(0).
		Background(tk.Floor).Label(i18n.T("commit patch floor")).Children(func() {
		a.faceMargin(ui.Column(c).Grow(1).MinWidth(0).MinHeight(0), sz).
			Children(func() {
				chrome.BlockShell(c, tk, sz, "commit patch card").Fill().Grow(1).MinWidth(0).MinHeight(0).Children(func() {
					// The patch head carries the identity and the change lane.
					id := hash
					if path != "" {
						id = hash + " · " + path
					}
					chrome.CardHead(c, diffFont, tk, sz, "Patch", id, func(head ui.Element) {
						// The patch head shares the change lane with the Changes face.
						a.diffChangeLane(c, tk, sz, "commit-patch",
							t.diffStateForKey("commit"+t.selCommit+"\x00"+t.selCommitFile),
							head.Hovered() || head.FocusWithin())
						if d != nil && !d.Binary {
							if d.Adds > 0 {
								i18n.Textf(c, "+%d", d.Adds).Font(diffFont).FontSize(sz.MonoSize).
									TextColor(tk.Success).Shrink(0)
							}
							if d.Dels > 0 {
								i18n.Textf(c, "−%d", d.Dels).Font(diffFont).FontSize(sz.MonoSize).
									TextColor(tk.DeleText).Shrink(0)
							}
						}
						chrome.GhostIconBtn(c, tk, sz, "detail-back", "Back to detail", "chevron-left",
							func() {
								t.mu.Lock()
								t.selCommitFile = ""
								t.mu.Unlock()
								a.invalidate()
							})
					})
					ui.Column(c).Fill().Grow(1).MinHeight(0).Children(func() {
						d := t.commitPatchSnapshot()
						switch {
						case d == nil:
							a.diffSkeleton(c, tk, sz)
						case d.Truncated:
							chrome.FlatNote(c, "This file is too large to display as a diff", ui.Transparent, tk, sz)
						case d.Binary:
							chrome.FlatNote(c, "Binary file", ui.Transparent, tk, sz)
						case d.NoDifferences():
							chrome.FlatNote(c, "No differences", ui.Transparent, tk, sz)
						default:
							a.diffViewer(c, t, d, "commit"+t.selCommit+"\x00"+t.selCommitFile, tk, sz)
						}
					})
				})
			})
	})
}
