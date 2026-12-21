package serow

// diff_pane.go dispatches the Changes, History, Stashes and commit-detail
// faces, and paints the commit card.

import (
	"fmt"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"github.com/antgroup/hugescm/internal/serow/chrome"
	"github.com/antgroup/hugescm/internal/serow/files"
	"github.com/antgroup/hugescm/internal/serow/git"
	"github.com/antgroup/hugescm/internal/serow/i18n"
	"github.com/antgroup/hugescm/internal/serow/views"
)

// diffFont lives in appearance.go: the code family with the user's font
// in front.

// diffPane dispatches the Changes surface and the per-view panes.
func (a *App) diffPane() {
	c := ui.Current()
	tk := tokens(bodyDark(c))
	sz := sizes()
	t := a.tab()
	if t == nil {
		a.diffPlaceholder()
		return
	}
	if t.viewSel == viewStashes {
		a.stashPane(tk, sz)
		return
	}
	// The Files view's reader or its file-history lane, selected by state.
	if t.viewSel == viewFiles {
		path, sel, patchOpen := t.fileHistState()
		switch {
		case path == "":
			a.filesPane(tk, sz)
		case sel != "" && patchOpen:
			a.fileHistPatchPane(t, tk, sz)
		case sel != "":
			a.fileHistCardPane(t, tk, sz)
		default:
			a.fileHistListPane(t, tk, sz)
		}
		return
	}
	// History and Graph share the detail card keyed by the commit hash.
	if t.viewSel == viewHistory || t.viewSel == viewGraph {
		a.vcsCommitFace(t, tk, sz)
		return
	}
	if t.viewSel != viewChanges {
		a.diffPlaceholder()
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

	// No selection: the empty state speaks inside the working pane card.
	if path == "" {
		// A clean tree shows recent commits; an un-picked tree keeps the note.
		if len(rows) == 0 {
			a.recentMain(tk, sz)
			return
		}
		a.workPane(tk, sz, "diff pane", func() {
			chrome.EmptyPrompt(tk, sz, "No file selected", nil)
		})
		return
	}
	// The diff face is the working pane card with a header and body; a
	// diff landing repaints it through paneVer.
	a.workPane(tk, sz, "diff pane", func() {
		ui.DynamicOn(t.paneVer.Get, func(int) {
			a.changesDiffFace(t, tk, sz)
		})
	})
}

// changesDiffFace paints the picked working-set diff; it reruns on
// paneVer so a landing re-aims and repaints in place.
func (a *App) changesDiffFace(t *workspaceTab, tk theme, sz metrics) {
	staged, unstaged := t.stagedSnapshot(), t.unstagedSnapshot()
	rows := files.MergeChanges(staged, unstaged)
	path := t.selFile
	if path != "" && !hasPath(staged, path) && !hasPath(unstaged, path) {
		path = ""
	}
	if path == "" {
		chrome.EmptyPrompt(tk, sz, "No file selected", nil)
		return
	}
	included := hasPath(staged, path)
	mode := t.fallbackDiffMode(path, staged, unstaged)
	a.wantDiff(t, path, mode)
	// The header's change lane reads the viewer state, which the body
	// would otherwise make later in this same frame: make it first so
	// one frame shows the lane and the body it counts.
	if d := t.diffSnapshot(); d != nil {
		t.diffSeat.Ensure(d, mode.key(path), a.diffSplit)
		if t.diffSeat.TakeRefreshed() {
			a.invalidate()
		}
		a.applyDiffOptions(t.diffSeat.State)
	}
	a.diffHeader(t, nil, path, included, mode, rows, tk, sz)
	a.diffBody(t, path, mode, tk, sz)
}

// vcsPane folds the commit views' surface into the full-width VCS face.
func (a *App) vcsPane() {
	c := ui.Current()
	tk := tokens(bodyDark(c))
	sz := sizes()
	t := a.tab()
	if t == nil {
		a.diffPane()
		return
	}
	if t.viewSel == viewStashes {
		a.stashPane(tk, sz)
		return
	}
	a.vcsCommitFace(t, tk, sz)
}

// vcsCommitFace shows the detail card or the opened file's patch.
func (a *App) vcsCommitFace(t *workspaceTab, tk theme, sz metrics) {
	t.ensureHistorySignals()
	ui.DynamicOn(t.commitVer.Get, func(int) {
		a.vcsCommitFaceBody(t, tk, sz)
	})
}

// vcsCommitFaceBody is vcsCommitFace's body, rebuilt in place by a
// commit-detail landing.
func (a *App) vcsCommitFaceBody(t *workspaceTab, tk theme, sz metrics) {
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
		a.commitDiffPane(t, opened, tk, sz)
		return
	}
	a.historyPane(tk, sz)
}

// stashEmptyFace is the stashes view's empty face: the view's glyph,
// the fact, and — while the tree is dirty — the one action.
func (a *App) stashEmptyFace(t *workspaceTab, tk theme, sz metrics) {
	b := t.backend
	canStash := b != nil && b.CanStashCreate()
	dirty := false
	if canStash {
		dirty = len(files.MergeChanges(t.stagedSnapshot(), t.unstagedSnapshot())) > 0
	}
	a.workPane(tk, sz, "stash pane", func() {
		ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill), s.Grow(1), s.MinHeight(0), s.Align(s.Center), s.Justify(s.Center), s.Padding(sz.Mid, sz.Pad)).Children(func() {
			// One column on the pane's centre line.
			ui.Column().Style(s.Align(s.Center), s.Gap(sz.Gap)).Children(func() {
				chrome.IconEl("archive-02", sz.Icon, tk.Faint)
				i18n.Text("No stashes yet").Style(s.FontSize(sz.BodySize), s.TextColor(tk.Muted), s.TextAlign(s.Center))
				switch {
				case dirty:
					// The dirty tree's one verb; the button's own face carries it.
					btn := ui.ButtonBase().Key("stashes-empty-stash").
						Style(s.Height(sz.PrimaryH), s.NoShrink(true), s.Align(s.Center), s.Justify(s.Center), s.Radius(sz.RadiusS), s.Background(tk.AccentBg), s.BorderWidth(sz.HairlineW), s.BorderColor(tk.AccentBorder), s.Padding(0, sz.Mid)).Label(i18n.T("Stash changes"))
					btn.Children(func() {
						i18n.Text("Stash changes").Style(s.FontSize(sz.BodySize), s.TextColor(tk.OnAccent))
					})
					btn.OnClick(func() {
						go t.stashAll()
					})
				case canStash:
					// The clean tree's reason for the missing verb.
					i18n.Text("Working tree clean").Style(s.FontSize(sz.BodySize), s.TextColor(tk.Faint), s.TextAlign(s.Center))
				}
			})
		})
	})
}

// stashPane shows the picked stash's title and per-file viewers.
func (a *App) stashPane(tk theme, sz metrics) {
	t := a.tab()
	rows := t.stashesSnapshot()
	// No stashes: the empty face carries the action; the column keeps the fact.
	if len(rows) == 0 {
		a.stashEmptyFace(t, tk, sz)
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
		a.workPane(tk, sz, "stash pane", func() {
			chrome.EmptyPrompt(tk, sz, "No stash selected", nil)
		})
		return
	}
	// The stash face is one card over the floor; the caller wrapper carries
	// the rim seams.
	key := picked.HashHex
	if key == "" {
		key = fmt.Sprintf("stash@{%d}", picked.Index)
	}
	cardSc := faceScroll(&t.stashCardSc, &t.stashCardFor, key)
	ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill), s.Grow(1), s.MinWidth(0), s.MinHeight(0), s.Background(tk.Floor)).Label(i18n.T("stash card floor")).Children(func() {
		a.faceMargin(ui.Column().Style(s.Grow(1), s.MinWidth(0), s.MinHeight(0)), sz).
			Children(func() {
				chrome.BlockShell(tk, sz, "stash card").Style(s.Width(s.Fill), s.Height(s.Fill), s.Grow(1), s.MinWidth(0), s.MinHeight(0)).Children(func() {
					// The card head carries the stash identity and its reference.
					ref := fmt.Sprintf("stash@{%d}", picked.Index)
					chrome.CardHead(tk, sz, diffFont, "Stash", ref, func(ui.Element) {
						chrome.GhostIconBtn(tk, sz, "copy-stash", "Copy stash reference", "clipboard-copy",
							func() { a.setClipboardFn(ref) })
					})
					adds, dels := t.stashCountsSnapshot()
					k := t.stashDiffMeta()
					want := ref
					files := t.stashFilesSnapshot()
					ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill), s.Grow(1), s.MinHeight(0)).Children(func() {
						// The body speaks the subject, author, clocks and changeset count.
						ui.Column().Style(s.Width(s.Fill), s.NoShrink(true), s.Padding(sz.ContentPad, sz.Pad), s.Gap(sz.ContentGap)).Children(func() {
							ui.Text(picked.Message).Style(s.FontSize(sz.TitleSize), s.FontWeight(600), s.TextColor(tk.Ink), s.Shrink(1), s.MaxLines(2), s.MinWidth(0))
							ui.Row().Style(s.NoShrink(true), s.Width(s.Fill), s.Align(s.Center), s.Gap(sz.XS)).
								Children(func() {
									initial := " "
									if r := []rune(picked.Author); len(r) > 0 {
										initial = string(r[:1])
									}
									ui.Box().Style(s.Width(sz.TabAvatar), s.Height(sz.TabAvatar), s.Radius(sz.RadiusS), s.NoShrink(true), s.Background(tk.Sunken2)).
										Children(func() {
											ui.Text(initial).Style(s.FontSize(sz.BodySize), s.TextColor(tk.Muted), s.TextAlign(s.Center))
										})
									ui.Text(picked.Author).Style(s.FontSize(sz.BodySize), s.TextColor(tk.Ink), s.NoShrink(true))
									i18n.Textf("%s · %s", relTime(picked.When),
										picked.When.Format("Jan 2, 2006 15:04")).Style(s.FontSize(sz.BodySize), s.TextColor(tk.Muted), s.Shrink(1), s.MaxLines(1), s.MinWidth(0))
								})
							if len(files) > 0 {
								ui.Row().Style(s.NoShrink(true), s.Width(s.Fill), s.Gap(sz.Gap), s.Align(s.Center)).Children(func() {
									i18n.Textf("%d file%s changed", len(files),
										pluralSuffix(len(files))).Style(s.FontSize(sz.BodySize), s.TextColor(tk.Muted), s.NoShrink(true))
									if adds > 0 {
										i18n.Textf("+%d", adds).Style(s.Font(diffFont), s.FontSize(sz.MonoSize), s.TextColor(tk.Success), s.NoShrink(true))
									}
									if dels > 0 {
										i18n.Textf("−%d", dels).Style(s.Font(diffFont), s.FontSize(sz.MonoSize), s.TextColor(tk.DeleText), s.NoShrink(true))
									}
								})
							}
						})
						ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill), s.Grow(1), s.MinHeight(0)).Children(func() {
							switch {
							case t.stashFailedNow() == want:
								// The latch names the read that failed; retry here
								// rather than letting every frame re-aim it.
								chrome.RetryPrompt(tk, sz, "Could not read the stash diff",
									fmt.Sprintf("stash-retry-%d", picked.Index),
									func() { go t.loadStashDiff(picked.Index) })
							case t.stashBusyNow() || k != want:
								a.diffSkeleton(tk, sz)
							case len(files) == 0:
								chrome.FlatNote(tk, sz, "No differences", s.Transparent)
							default:
								// The scroll face rounds its rows at the card radius.
								ui.ScrollView().Style(s.Width(s.Fill), s.Height(s.Fill), s.Grow(1), s.MinHeight(0), s.Radius(sz.BlockRadius)).TrackScroll(cardSc).Children(func() {
									ui.Column().Style(s.Width(s.Fill), s.Gap(sz.ContentGap), s.Padding(sz.Mid, sz.Pad)).Children(func() {
										for _, sf := range files {
											// Each file block gets its own name head above the diff.
											a.stashFileHead(sf, tk, sz)
											if sf.Binary {
												// The head named the path; keep only the binary verdict.
												i18n.Textf("Binary — no text shown").Style(s.Font(diffFont), s.FontSize(sz.MonoSize), s.TextColor(tk.Muted))
												continue
											}
											a.stashDiffViewer(t, sf, tk, sz)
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
func (a *App) historyPane(tk theme, sz metrics) {
	t := a.tab()
	// No commits: the face speaks the state and offers the next step.
	loaded, has := t.historyStates()
	if !has {
		if t.historyFailedNow() {
			a.workPane(tk, sz, "history pane", func() {
				chrome.RetryPrompt(tk, sz, "Could not read the history",
					"history-pane-retry", func() { go t.loadHistory() })
			})
			return
		}
		note := "Reading history…"
		var action func()
		if loaded {
			// The main pane speaks the next step; the list column keeps the fact.
			note = "Make the first commit"
			action = func() { a.emptyOpenChanges(t, tk, sz) }
		}
		a.workPane(tk, sz, "history pane", func() {
			chrome.EmptyPrompt(tk, sz, note, action)
		})
		return
	}
	go t.loadCommitFiles() // the build must not sit on the backend IO; the loader invalidates
	cm, picked := t.commitByHash(t.selCommit)
	var cardSc *ui.ScrollState
	if picked {
		cardSc = faceScroll(&t.commitCardSc, &t.commitCardFor, cm.Hash)
	}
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
	ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill), s.Grow(1), s.MinWidth(0), s.MinHeight(0), s.Background(tk.Floor)).Label(i18n.T("history card floor")).Children(func() {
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
			a.commitCard(cm, files, picked, "", t.selCommitFile,
				func(p string) {
					t.mu.Lock()
					// A file click is a pick too: pin the auto-reposed commit first.
					if t.selCommit == "" {
						t.selCommit = cm.Hash
					}
					t.selCommitFile = p
					t.mu.Unlock()
					a.invalidate()
				}, tk, sz, back, cardSc)
		}
		// The seam wrapper carries the working face's outer rims.
		a.faceMargin(ui.Column().Style(s.Grow(1), s.MinWidth(0), s.MinHeight(0)), sz).
			Children(openCard)
	})
}

// commitCard renders the commit detail card, shared with the file-history
// lane.
func (a *App) commitCard(cm git.CommitRow, files []git.CommitFile, picked bool, watched string, pickedPath string, openFile func(path string), tk theme, sz metrics, back *cardBack, sc *ui.ScrollState) {
	// Un-picked: the empty state inside the working pane card.
	if !picked {
		a.workPane(tk, sz, "history pane", func() {
			chrome.EmptyPrompt(tk, sz, "No commit selected", nil)
		})
		return
	}
	a.commitCardBody(cm, files, watched, pickedPath, openFile, tk, sz, back, sc)
}

// commitCardBody renders the picked card: subject, author, body and
// changeset. The card itself lives in internal/serow/views.
func (a *App) commitCardBody(cm git.CommitRow, files []git.CommitFile, watched string, pickedPath string, openFile func(path string), tk theme, sz metrics, back *cardBack, sc *ui.ScrollState) {
	var vb *views.CardBack
	if back != nil {
		vb = &views.CardBack{Label: back.label, Fn: back.fn}
	}
	ch := a.commitCardChrome(tk, sz)
	ch.Scroll = sc
	views.CommitCard(cm, files, watched, pickedPath, openFile, ch, tk, sz, vb)
}

// commitCardChrome is the commit card's app-side chrome.
func (a *App) commitCardChrome(tk theme, sz metrics) views.CommitCardChrome {
	return views.CommitCardChrome{
		MonoFont: diffFont,
		MainTabStrip: func() {
			a.mainTabStrip(tk, sz)
		},
		Copy: a.setClipboardFn,
	}
}

// commitDiffPane shows the opened file's read-only commit patch.
func (a *App) commitDiffPane(t *workspaceTab, path string, tk theme, sz metrics) {
	a.wantCommitPatch(t)
	hash := t.selCommitShort()
	d := t.commitPatchSnapshot()
	// The floor wrapper carries the rim seams; the patch card rides above
	// it.
	ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill), s.Grow(1), s.MinWidth(0), s.MinHeight(0), s.Background(tk.Floor)).Label(i18n.T("commit patch floor")).Children(func() {
		a.faceMargin(ui.Column().Style(s.Grow(1), s.MinWidth(0), s.MinHeight(0)), sz).
			Children(func() {
				chrome.BlockShell(tk, sz, "commit patch card").Style(s.Width(s.Fill), s.Height(s.Fill), s.Grow(1), s.MinWidth(0), s.MinHeight(0)).Children(func() {
					// The patch head carries the identity and the change lane.
					id := hash
					if path != "" {
						id = hash + " · " + path
					}
					chrome.CardHead(tk, sz, diffFont, "Patch", id, func(head ui.Element) {
						// The patch head shares the change lane with the Changes face.
						a.diffChangeLane(tk, sz, "commit-patch",
							t.diffStateForKey("commit"+t.selCommit+"\x00"+t.selCommitFile),
							true)
						if d != nil && !d.Binary {
							if d.Adds > 0 {
								i18n.Textf("+%d", d.Adds).Style(s.Font(diffFont), s.FontSize(sz.MonoSize), s.TextColor(tk.Success), s.NoShrink(true))
							}
							if d.Dels > 0 {
								i18n.Textf("−%d", d.Dels).Style(s.Font(diffFont), s.FontSize(sz.MonoSize), s.TextColor(tk.DeleText), s.NoShrink(true))
							}
						}
						chrome.GhostIconBtn(tk, sz, "detail-back", "Back to detail", "chevron-left",
							func() {
								t.mu.Lock()
								t.selCommitFile = ""
								t.mu.Unlock()
								a.invalidate()
							})
					})
					ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill), s.Grow(1), s.MinHeight(0)).Children(func() {
						d := t.commitPatchSnapshot()
						switch {
						case d == nil:
							a.diffSkeleton(tk, sz)
						case d.Truncated:
							chrome.FlatNote(tk, sz, "This file is too large to display as a diff", s.Transparent)
						case d.Binary:
							chrome.FlatNote(tk, sz, "Binary file", s.Transparent)
						case d.NoDifferences():
							chrome.FlatNote(tk, sz, "No differences", s.Transparent)
						default:
							a.diffViewer(t, d, "commit"+t.selCommit+"\x00"+t.selCommitFile, tk, sz)
						}
					})
				})
			})
	})
}
