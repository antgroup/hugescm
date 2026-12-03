package crane

// diff.go implements the diff surface: headers, bodies and the shared
// file readers.

import (
	"fmt"
	"path/filepath"
	"strings"

	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/editor"
	"github.com/egoist/mygo/ui/markdown"

	"github.com/antgroup/hugescm/internal/crane/chrome"
	"github.com/antgroup/hugescm/internal/crane/views"
)

// diffFont lives in appearance.go: the code family with the user's font
// in front.

func init() {
	// Install the surface slot; mainPane owns it after setup.
	shellSlots.surface = func(c *ui.Context) { app.mainPane(c) }
}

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
	rows := mergeChanges(staged, unstaged)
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
		dirty = len(mergeChanges(t.stagedSnapshot(), t.unstagedSnapshot())) > 0
	}
	a.workPane(c, tk, sz, "stash pane", func() {
		ui.Column(c).Fill().Grow(1).MinHeight(0).Center().
			Padding(sz.Mid, sz.Pad).Children(func() {
			// One column on the pane's centre line.
			ui.Column(c).AlignItems(ui.Center).Gap(sz.Gap).Children(func() {
				chrome.IconEl(c, "archive-02", sz.Icon, tk.Faint)
				ui.Text(c, "No stashes yet").FontSize(sz.BodySize).
					TextColor(tk.Muted).TextAlign(ui.Center)
				switch {
				case dirty:
					// The dirty tree's one verb; the button's own face carries it.
					btn := ui.ButtonBase(c.Key("stashes-empty-stash")).
						Height(sz.PrimaryH).Shrink(0).Center().
						Radius(sz.RadiusS).Background(tk.AccentBg).
						BorderWidth(sz.HairlineW).BorderColor(tk.AccentBorder).
						Padding(0, sz.Mid).Label("Stash changes")
					btn.Children(func() {
						ui.Text(c, "Stash changes").FontSize(sz.BodySize).
							TextColor(tk.OnAccent)
					})
					if btn.Clicked() {
						go t.stashAll()
					}
				case canStash:
					// The clean tree's reason for the missing verb.
					ui.Text(c, "Working tree clean").FontSize(sz.BodySize).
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
	var picked *stashRow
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
		Background(tk.Floor).Label("stash card floor").Children(func() {
		ui.Column(c).Grow(1).MinWidth(0).MinHeight(0).
			Margin(sz.SeamTop, sz.WindowRim, a.faceBottomRim(sz), a.paneLeftRim(sz)).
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
									ui.Textf(c, "%s · %s", relTime(picked.When),
										picked.When.Format("Jan 2, 2006 15:04")).FontSize(sz.BodySize).
										TextColor(tk.Muted).Shrink(1).MaxLines(1).MinWidth(0)
								})
							if len(files) > 0 {
								ui.Row(c).Shrink(0).FillWidth().Gap(sz.Gap).
									AlignItems(ui.Center).Children(func() {
									ui.Textf(c, "%d file%s changed", len(files),
										map[bool]string{true: "", false: "s"}[len(files) == 1]).
										FontSize(sz.BodySize).TextColor(tk.Muted).Shrink(0)
									if adds > 0 {
										ui.Textf(c, "+%d", adds).Font(diffFont).FontSize(sz.MonoSize).
											TextColor(tk.Success).Shrink(0)
									}
									if dels > 0 {
										ui.Textf(c, "−%d", dels).Font(diffFont).FontSize(sz.MonoSize).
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
												ui.Textf(c, "Binary — no text shown").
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
	var files []commitFile // a copy under one lock: the card renders outside it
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
		Background(tk.Floor).Label("history card floor").Children(func() {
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
		// The seam wrapper carries the chromeEdge rim; the left edge follows
		// paneLeftRim.
		ui.Column(c).Grow(1).MinWidth(0).MinHeight(0).
			Margin(sz.SeamTop, sz.WindowRim, a.faceBottomRim(sz), a.paneLeftRim(sz)).
			Children(openCard)
	})
}

// commitCard renders the commit detail card, shared with the file-history
// lane.
func (a *App) commitCard(c *ui.Context, cm commitRow, files []commitFile, picked bool, watched string, pickedPath string, openFile func(path string), tk theme, sz metrics, back *cardBack) {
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
func (a *App) commitCardBody(c *ui.Context, cm commitRow, files []commitFile, watched string, pickedPath string, openFile func(path string), tk theme, sz metrics, back *cardBack) {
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
		Background(tk.Floor).Label("commit patch floor").Children(func() {
		ui.Column(c).Grow(1).MinWidth(0).MinHeight(0).
			Margin(sz.SeamTop, sz.WindowRim, a.faceBottomRim(sz), a.paneLeftRim(sz)).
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
								ui.Textf(c, "+%d", d.Adds).Font(diffFont).FontSize(sz.MonoSize).
									TextColor(tk.Success).Shrink(0)
							}
							if d.Dels > 0 {
								ui.Textf(c, "−%d", d.Dels).Font(diffFont).FontSize(sz.MonoSize).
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

// wantDiff keeps the loaded diff aimed at the selection's mode.
func (a *App) wantDiff(t *workspaceTab, path string, mode diffMode) {
	if path == "" {
		return
	}
	want := mode.key(path)
	key, _ := t.diffMeta()
	if key == want || t.diffBusyNow() {
		return
	}
	if failed := t.diffFailedKey(); failed == want && a.errMsg() != "" {
		return
	}
	go t.loadDiff(path, mode)
}

// diffHeader renders the patch title row, tallies and stage switch.
func (a *App) diffHeader(c *ui.Context, t *workspaceTab, ft *fileTab, path string, included bool, mode diffMode, rows []fileEntry, tk theme, sz metrics) {
	name, dir := path, ""
	if i := strings.LastIndexByte(path, '/'); i >= 0 {
		name, dir = path[i+1:], path[:i]
	}
	adds, dels := 0, 0
	if d := t.diffSnapshot(); d != nil && !d.Binary {
		adds, dels = d.Adds, d.Dels
	}
	hdr := ui.Row(c).Shrink(0).FillWidth().
		Height(sz.RowH + 2*sz.Gap).AlignItems(ui.Center).
		PaddingX(sz.Pad).Gap(sz.Gap)
	// Secondary header verbs reveal on hover or focus.
	reveal := hdr.Hovered() || hdr.FocusWithin()
	hdr.Children(func() {
		entry := fileEntry{Path: path}
		for _, f := range rows {
			if f.Path == path {
				entry = f
				break
			}
		}
		views.MarkTile(c, entry, tk, sz)
		ui.Text(c, name).FontSize(sz.BodySize).TextColor(tk.Ink).
			FontWeight(600).Shrink(1).MaxLines(1).MinWidth(0)
		if dir != "" {
			ui.Text(c, dir).FontSize(sz.BodySize).TextColor(tk.Muted).
				Shrink(1).MaxLines(1).MinWidth(0)
		}
		ui.Spacer(c).Grow(1)
		// The comparison side cycles in place: the header is too narrow
		// for three chips beside the change lane and the stage switch.
		modeBtn := ui.ButtonBase(c.Key("diff-mode")).
			Radius(sz.RadiusS).Padding(sz.XS, sz.Gap).
			Label("Comparison side: " + mode.label() + "; click to change").
			Tooltip("Comparison side: click to cycle Worktree, Staged, All")
		modeBtn.Background(chrome.HoverFace(modeBtn, modeBtn.Hovered(), tk))
		modeBtn.Children(func() {
			ui.Text(c, mode.label()).FontSize(sz.BodySize).TextColor(tk.Muted)
			chrome.IconEl(c, "arrow-reload-horizontal", sz.Icon, tk.Faint)
		})
		if modeBtn.Clicked() {
			a.setDiffMode(ft, t, path, nextDiffMode(mode))
		}
		// The change lane sits left of the tallies.
		st := a.diffHeaderState(t, path, mode)
		a.diffChangeLane(c, tk, sz, "diff", st, reveal)
		layoutWord := "Split"
		if a.diffSplit {
			layoutWord = "Unified"
		}
		lay := ui.ButtonBase(c.Key("diff-layout "+layoutWord)).
			Radius(sz.RadiusS).Padding(sz.XS, sz.Gap).Label(layoutWord)
		lay.Background(chrome.HoverFace(lay, lay.Hovered(), tk))
		lay.Children(func() {
			ui.Text(c, layoutWord).FontSize(sz.BodySize).TextColor(tk.Muted)
		})
		intentReveal(lay, reveal)
		if lay.Clicked() {
			a.toggleDiffLayout(t)
		}
		// The tallies use the mono value voice.
		if adds > 0 {
			ui.Textf(c, "+%d", adds).Font(diffFont).FontSize(sz.MonoSize).
				TextColor(tk.Success).Shrink(0)
		}
		if dels > 0 {
			ui.Textf(c, "−%d", dels).Font(diffFont).FontSize(sz.MonoSize).
				TextColor(tk.DeleText).Shrink(0)
		}
		// The switch is a word: no staging-honest icon exists.
		verb := "Stage file"
		action := func() { go t.stageFile(path) }
		if included {
			verb, action = "Unstage file", func() { go t.unstageFile(path, entry.Orig) }
		}
		// The key includes the verb so staged and worktree tabs never collide.
		sw := ui.ButtonBase(c.Key("diff-switch "+verb+path)).
			Radius(sz.RadiusS).Padding(sz.XS, sz.Gap).Label(verb)
		sw.Background(chrome.HoverFace(sw, sw.Hovered(), tk))
		sw.Children(func() {
			ui.Text(c, verb).FontSize(sz.BodySize).TextColor(tk.Muted)
		})
		intentReveal(sw, reveal)
		if sw.Clicked() {
			action()
		}
	})
	// The header's in-card separator is a drawn hairline.
	ui.Box(c).Height(sz.HairlineW).Shrink(0).FillWidth().Background(tk.Hairline)
}

// diffHeaderState resolves the viewer the header's controls act on.
func (a *App) diffHeaderState(t *workspaceTab, path string, mode diffMode) *editor.DiffState {
	if t == nil {
		return nil
	}
	if ft := t.activeFileTab(); ft != nil && ft.kind == fileDiff {
		if ft.diff != nil && ft.diffFor == t.diffSnapshot() {
			return ft.diff
		}
		return nil
	}
	if t.diffListKey == mode.key(path) {
		return t.diffEd
	}
	return nil
}

// fallbackDiffMode resolves the Changes surface's mode: auto follows the
// row's side, a new selection forgets the previous explicit choice, and a
// pinned side that vanished with the status follows the surviving one —
// one look per landing.
func (t *workspaceTab) fallbackDiffMode(path string, staged, unstaged []fileEntry) diffMode {
	if t == nil {
		return diffAuto.resolve(hasPath(staged, path))
	}
	gen := t.statusGenNow()
	if t.diffModePath != path {
		t.diffMode, t.diffModePath = diffAuto, path
		t.diffFollowGen = gen
	}
	if t.diffFollowGen != gen {
		prevStaged, prevUnstaged := t.prevStatusSnapshots()
		t.diffMode = followDiffMode(prevStaged, prevUnstaged, staged, unstaged, path, t.diffMode)
		t.diffFollowGen = gen
	}
	return t.diffMode.resolve(hasPath(staged, path))
}

// setDiffMode pins one surface's comparison side; the tab carries its
// own, the tab-less Changes surface keeps the choice for its selection.
func (a *App) setDiffMode(ft *fileTab, t *workspaceTab, path string, mode diffMode) {
	if t == nil {
		return
	}
	if ft != nil {
		ft.diffMode = mode
	} else {
		t.diffMode, t.diffModePath = mode, path
	}
	a.invalidate()
}

// diffChangeLane draws the change count and prev/next chevrons.
func (a *App) diffChangeLane(c *ui.Context, tk theme, sz metrics, key string, st *editor.DiffState, reveal bool) {
	if st == nil {
		return
	}
	hunks := len(st.Hunks())
	if hunks == 0 {
		return
	}
	word := "changes"
	if hunks == 1 {
		word = "change"
	}
	ui.Textf(c, "%d %s", hunks, word).Font(diffFont).
		FontSize(sz.MonoSize).TextColor(tk.Muted).Shrink(0)
	prev := diffGhostButton(c, tk, sz, key+"-prev-change",
		"Previous change", "chevron-up")
	intentReveal(prev, reveal)
	if prev.Clicked() {
		a.walkDiffHunk(st, hunks, -1)
	}
	next := diffGhostButton(c, tk, sz, key+"-next-change",
		"Next change", "chevron-down")
	intentReveal(next, reveal)
	if next.Clicked() {
		a.walkDiffHunk(st, hunks, 1)
	}
}

// diffStateForKey returns the fallback viewer only while it holds the
// key.
func (t *workspaceTab) diffStateForKey(key string) *editor.DiffState {
	if t == nil || t.diffListKey != key {
		return nil
	}
	return t.diffEd
}

// diffGhostButton is the header's 22px ghost chevron.
func diffGhostButton(c *ui.Context, tk theme, sz metrics, key, label, iconName string) ui.Element {
	b := ui.ButtonBase(c.Key(key)).Size(sz.HeadBtn, sz.HeadBtn).Shrink(0).
		Center().Radius(sz.RadiusS).Label(label)
	b.Background(chrome.HoverFace(b, b.Hovered(), tk))
	b.Children(func() { chrome.IconEl(c, iconName, sz.Icon, tk.Muted) })
	return b
}

// walkDiffHunk moves to the neighbouring change; dir is -1 or 1.
func (a *App) walkDiffHunk(st *editor.DiffState, hunks, dir int) {
	i, inside := st.CurrentHunk()
	switch {
	case i < 0:
		i = 0
	case dir > 0:
		i++
	case inside:
		i--
	}
	i = max(0, min(i, hunks-1))
	st.GoToHunk(i)
	a.invalidate()
}

// toggleDiffLayout flips Unified/Split and re-lays live viewers.
func (a *App) toggleDiffLayout(t *workspaceTab) {
	a.diffSplit = !a.diffSplit
	layout := editor.DiffUnified
	if a.diffSplit {
		layout = editor.DiffSplit
	}
	if t != nil {
		if t.diffEd != nil {
			t.diffEd.Layout = layout
		}
		if ft := t.activeFileTab(); ft != nil && ft.kind == fileDiff && ft.diff != nil {
			ft.diff.Layout = layout
		}
	}
	a.invalidate()
}

// diffBody switches between skeleton, empty states and the diff.
func (a *App) diffBody(c *ui.Context, t *workspaceTab, path string, mode diffMode, tk theme, sz metrics) {
	ui.Column(c).Fill().Grow(1).MinHeight(0).Children(func() {
		d := t.diffSnapshot()
		want := mode.key(path)
		key, binary := t.diffMeta()
		switch {
		case key != want:
			if failed := t.diffFailedKey(); failed == want {
				chrome.FlatNote(c, "The diff failed to load", ui.Transparent, tk, sz)
				return
			}
			a.diffSkeleton(c, tk, sz)
		case binary:
			chrome.FlatNote(c, "Binary file", ui.Transparent, tk, sz)
		case d != nil && d.Truncated:
			chrome.FlatNote(c, "This file is too large to display as a diff", ui.Transparent, tk, sz)
		case d == nil || d.NoDifferences():
			// Identical sides carry nothing to stage.
			chrome.FlatNote(c, "No differences", ui.Transparent, tk, sz)
		default:
			a.diffViewer(c, t, d, key, tk, sz)
		}
	})
}

// diffTabBody renders a diff tab fed by the tab's pinned identity.
func (a *App) diffTabBody(c *ui.Context, t *workspaceTab, ft *fileTab, tk theme, sz metrics) {
	path := diffPathOf(ft.path)
	// auto keeps following the row's side; the chip pins a mode, which
	// follows the other side when its own vanished with the status — one
	// look per landing, so a mode pinned after it is the user's as is.
	staged, unstaged := t.stagedSnapshot(), t.unstagedSnapshot()
	prevStaged, prevUnstaged := t.prevStatusSnapshots()
	if gen := t.statusGenNow(); ft.followGen != gen {
		ft.diffMode = followDiffMode(prevStaged, prevUnstaged, staged, unstaged, path, ft.diffMode)
		ft.followGen = gen
	}
	included := hasPath(staged, path)
	mode := ft.diffMode.resolve(included)
	a.wantDiff(t, path, mode)
	rows := mergeChanges(staged, unstaged)
	// The tab rides the same working pane card.
	a.workPane(c, tk, sz, "file diff pane", func() {
		a.diffHeader(c, t, ft, path, included, mode, rows, tk, sz)
		a.diffTabPaneBody(c, t, ft, path, mode, tk, sz)
	})
}

// diffTabPaneBody is diffBody's per-tab shape.
func (a *App) diffTabPaneBody(c *ui.Context, t *workspaceTab, ft *fileTab, path string, mode diffMode, tk theme, sz metrics) {
	ui.Column(c).Fill().Grow(1).MinHeight(0).Children(func() {
		d := t.diffSnapshot()
		key, binary := t.diffMeta()
		want := mode.key(path)
		switch {
		case key != want:
			if failed := t.diffFailedKey(); failed == want {
				chrome.FlatNote(c, "The diff failed to load", ui.Transparent, tk, sz)
				return
			}
			a.diffSkeleton(c, tk, sz)
		case binary:
			chrome.FlatNote(c, "Binary file", ui.Transparent, tk, sz)
		case d != nil && d.Truncated:
			chrome.FlatNote(c, "This file is too large to display as a diff", ui.Transparent, tk, sz)
		case d == nil || d.NoDifferences():
			chrome.FlatNote(c, "No differences", ui.Transparent, tk, sz)
		default:
			// Rebuild the tab's viewer when the landed pair changes.
			if ft.diff == nil || ft.diffFor != d {
				ft.diffFor = d
				ft.diff = views.NewDiffState(d, path, a.diffSplit)
			}
			views.DressDiffState(ft.diff, key, d, a.codeTheme(c, tk), diffFont, sz,
				func(path string, r editor.DiffLineRange) {
					go a.stageLinesPicked(t, path, r)
				})
			// The clipped wrapper carries the overview lane.
			views.DiffCanvas(c, ft.diff, tk, sz)
		}
	})
}

// diffSkeleton is the busy pane's body.
func (a *App) diffSkeleton(c *ui.Context, tk theme, sz metrics) {
	ui.Column(c).Fill().Grow(1).Padding(sz.Mid, sz.Pad).Gap(sz.XS).Children(func() {
		for i := range 6 {
			w := float32(0.5 + 0.4*float32((i*37)%11)/10)
			ui.Box(c).Height(sz.MonoLine).FillWidth().Shrink(0).
				MaxWidthPercent(w * 100).Background(tk.Hairline).Radius(sz.RadiusS)
		}
	})
}

// ---- the Files reader ----

// midPath keeps the first and last segments and folds the middle.
func midPath(p string, maxChars int) string {
	if maxChars <= 0 || len(p) <= maxChars {
		return p
	}
	first, last := p, p
	if before, _, ok := strings.Cut(p, "/"); ok {
		first = before
	}
	if i := strings.LastIndexByte(p, '/'); i >= 0 {
		last = p[i+1:]
	}
	return first + "/…/" + last
}

// filesPane shows the committed blob's reader.
func (a *App) filesPane(c *ui.Context, tk theme, sz metrics) {
	t := a.tab()
	path := t.selPath
	head, unborn, headBusy := t.treeHeadState()
	a.wantTreeHead(t)
	a.wantReader(t, path)
	doc := t.readerSnapshot(head, path)
	busy := t.readerBusyNow()

	// No pick: the empty voice inside the working pane card.
	if path == "" {
		rows, loaded, _, _ := t.treeListing("")
		emptyTree := loaded && len(rows) == 0
		if unborn && emptyTree {
			// The main pane speaks the next step; the list column keeps the fact.
			a.workPane(c, tk, sz, "reader pane", func() {
				chrome.EmptyPrompt(c, tk, sz, "Make the first commit",
					func() { a.emptyOpenChanges(c, t, tk, sz) })
			})
		} else {
			a.workPane(c, tk, sz, "reader pane", func() {
				chrome.EmptyPrompt(c, tk, sz, "No file selected", nil)
			})
		}
		return
	}
	// The reader rides the working pane card; the header moved to the status
	// bar and tab row.
	a.workPane(c, tk, sz, "reader pane", func() {
		a.readerBody(c, t, path, head, doc, busy, unborn, headBusy, tk, sz)
	})
}

// codeTabBody is a code tab's content face with its own editor state.
func (a *App) codeTabBody(c *ui.Context, t *workspaceTab, ft *fileTab, tk theme, sz metrics) {
	if ft.external {
		a.externalTabBody(c, t, ft, tk, sz)
		return
	}
	path := ft.path
	// A flush that rewrote this file asks the face to rebuild from the
	// re-read doc; the flag keeps every editor write on the UI thread.
	t.reloadFlushedTab(ft)
	// A first edit pins a preview seat: browsing must not overwrite it.
	pinDirtyPreview(ft)
	header, unborn, headBusy := t.treeHeadState()
	a.wantTreeHead(t)
	// Aim the reader cache at the tab's path; a dirty reader buffer on a
	// different file flushes before it loses its aim.
	a.parkReaderEdits(t, path)
	t.mu.Lock()
	if t.selPath != path {
		t.selPath = path
	}
	t.mu.Unlock()
	a.wantReader(t, path)
	doc := t.readerSnapshot(header, path)
	busy := t.readerBusyNow()

	// A deleted file still has its recovered draft: build the editor from
	// the draft alone so the user can see it, and let the save recreate
	// the file instead of raising a stale-baseline conflict.
	if doc == nil && ft.ed == nil && ft.pendingDraft != nil && header != "" && !unborn && !busy &&
		t.readerFailedKey() == readerKey(header, path) {
		text := *ft.pendingDraft
		ft.pendingDraft, ft.pendingBase = nil, ""
		// Set on an empty buffer is the edit that makes the recovered
		// text dirty against the zero save baseline.
		buf := editor.NewBuffer("")
		buf.Set(text)
		buf.SetLanguage(editor.LanguageFor(path))
		ft.ed = &editor.State{Buffer: buf}
		ft.edKey = readerKey(header, path)
		ft.base = missingStamp
		if ft.draftCaret != nil {
			ft.ed.GoTo(editor.Pos{Line: ft.draftCaret.line, Col: ft.draftCaret.col})
			ft.ed.SetScrollY(float64(ft.draftCaret.scrollY))
			ft.draftCaret = nil
		}
	}

	// The code tab rides the same working pane card.
	a.workPane(c, tk, sz, "reader pane", func() {
		views.DocView(c, doc, views.Params{
			Path: path, Head: header, Busy: busy, Unborn: unborn, HeadBusy: headBusy,
			HeadFailed: t.treeHeadFailedNow(),
			EdState:    &ft.ed, EdKey: &ft.edKey, Saved: &ft.savedVer, Focus: &ft.focusEd,
			OnHover:      func(r editor.HoverRequest) { a.codeHover(t, path, r) },
			OnDefinition: func(off int) { a.codeDefinition(t, path, off) },
			OnReferences: func(off int) { a.codeReferences(t, path, off) },
		}, a.filesChrome(c, t, tk, sz), tk, sz)
		// A Go to Symbol caret move waits for the editor the frame built.
		t.applyPendingGoto(ft)
		// The caret line's blame rides the tab's own editor state.
		a.blameTick(t, path, header, ft.ed, codeBlameCan(doc, ft, header, path))
		t.noteFileBase(ft, doc)
		t.applyFileDraft(ft)
	})
}

// previewTabBody renders the markdown preview from the live source
// buffer, else the loaded doc.
func (a *App) previewTabBody(c *ui.Context, t *workspaceTab, ft *fileTab, tk theme, sz metrics) {
	path := ft.path
	if text, ok := t.sourceBufferText(path); ok {
		a.workPane(c, tk, sz, "reader pane", func() {
			a.readerMarkdownText(c, t, text, tk, sz)
		})
		return
	}
	header, unborn, headBusy := t.treeHeadState()
	a.wantTreeHead(t)
	a.parkReaderEdits(t, path)
	t.mu.Lock()
	if t.selPath != path {
		t.selPath = path
	}
	t.mu.Unlock()
	a.wantReader(t, path)
	doc := t.readerSnapshot(header, path)
	busy := t.readerBusyNow()
	a.workPane(c, tk, sz, "reader pane", func() {
		views.DocView(c, doc, views.Params{
			Path: path, Head: header, Busy: busy, Unborn: unborn, HeadBusy: headBusy,
			HeadFailed: t.treeHeadFailedNow(), Preview: true,
		}, a.filesChrome(c, t, tk, sz), tk, sz)
	})
}

// sourceBufferText returns the open source tab's buffer for path.
func (t *workspaceTab) sourceBufferText(path string) (string, bool) {
	t.mu.Lock()
	defer t.mu.Unlock()
	for i := range t.openFiles {
		ft := &t.openFiles[i]
		if ft.kind != fileCode || ft.path != path {
			continue
		}
		if ft.ed != nil {
			return ft.ed.Buffer.String(), true
		}
		// A restored draft whose source tab has not been built yet still
		// feeds the preview; the source applies it on activation.
		if ft.pendingDraft != nil {
			return *ft.pendingDraft, true
		}
	}
	return "", false
}

// readerBody is the fallback reader over the tab's single cache.
func (a *App) readerBody(c *ui.Context, t *workspaceTab, path, head string, doc *readerDoc, busy, unborn, headBusy bool, tk theme, sz metrics) {
	// A deleted file still has its recovered reader draft: build the
	// editor from it so the user can see and save the text.
	if doc == nil && t.readerEditor == nil && t.pendingReaderDraft != nil &&
		t.pendingReaderPath == path && head != "" && !unborn && !busy &&
		t.readerFailedKey() == readerKey(head, path) {
		text := *t.pendingReaderDraft
		t.pendingReaderDraft, t.pendingReaderBase = nil, ""
		buf := editor.NewBuffer("")
		buf.Set(text)
		buf.SetLanguage(editor.LanguageFor(path))
		t.readerEditor = &editor.State{Buffer: buf}
		t.readerListKey = readerKey(head, path)
		t.readerBase, t.readerBaseKey = missingStamp, t.readerListKey
	}
	views.DocView(c, doc, views.Params{
		Path: path, Head: head, Busy: busy, Unborn: unborn, HeadBusy: headBusy,
		HeadFailed: t.treeHeadFailedNow(),
		Preview:    doc != nil && doc.Markdown,
		EdState:    &t.readerEditor, EdKey: &t.readerListKey, Saved: &t.readerSavedVer,
		OnHover: func(r editor.HoverRequest) {
			if t.readerEditor != nil {
				a.requestHover(t, path, t.readerEditor, r)
			}
		},
		OnDefinition: func(off int) {
			if t.readerEditor != nil {
				a.requestDefinition(t, path, t.readerEditor, off)
			}
		},
		OnReferences: func(off int) {
			if t.readerEditor != nil {
				a.requestReferences(t, path, t.readerEditor, off)
			}
		},
	}, a.filesChrome(c, t, tk, sz), tk, sz)
	// The caret line's blame rides the editor state DocView just built.
	a.blameTick(t, path, head, t.readerEditor, readerBlameCan(t, doc, head, path))
	t.noteReaderBase(doc)
	t.applyReaderDraftTo(path, t.readerListKey)
}

// ctxOpenURL opens a link through the captured frame services.
func (a *App) ctxOpenURL(url string) {
	a.svcMu.Lock()
	f := a.svc.openURL
	a.svcMu.Unlock()
	if f != nil {
		f(url)
	}
}

// readerMarkdownText is the preview's one builder.
func (a *App) readerMarkdownText(c *ui.Context, t *workspaceTab, text string, tk theme, sz metrics) {
	a.mu.Lock()
	if a.mdOptions == nil || a.mdDark != c.Theme().Dark {
		a.mdOptions = &markdown.Options{
			Theme:  readerMdTheme(c.Theme(), tk, sz),
			OnLink: a.mdLink,
		}
		// YAML/TOML front matter reads as its own collapsed block instead
		// of a rule and a heading; the parser only takes a closed fence.
		a.mdOptions.EnableFrontmatter()
		a.mdDark = c.Theme().Dark
	}
	opts := a.mdOptions
	a.mu.Unlock()
	ui.Column(c).Fill().Grow(1).MinHeight(0).Children(func() {
		ui.Scroll(c).Fill().Grow(1).MinHeight(0).Children(func() {
			// The markdown face uses the same breathing as the editor faces.
			chrome.FaceBody(c, sz, func() {
				markdown.View(c, text, opts)
			})
		})
	})
}

// readerMdTheme re-feeds the reader's type, code and ink slots.
func readerMdTheme(th *ui.Theme, tk theme, sz metrics) *markdown.Theme {
	mt := markdown.DefaultTheme(th)
	// The reader uses the app's body size and line ratio; headings scale
	// from it.
	mt.FontSize = sz.BodySize
	mt.LineHeight = sz.BodyLine / sz.BodySize
	// Code uses the editor's mono family and line ratio.
	mt.CodeFont = diffFont
	mt.CodeSize = sz.MonoSize / sz.BodySize
	mt.CodeLineHeight = sz.MonoLine / sz.MonoSize
	// Both code washes cite the codeBg token directly.
	mt.CodeBackground = tk.CodeBg
	mt.CodeBlockBackground = tk.CodeBg
	return mt
}

// mdLink opens schemes in the system and relative paths in the reader.
func (a *App) mdLink(url string) {
	if url == "" || strings.HasPrefix(url, "#") {
		return // heading jumps are not wired yet
	}
	if scheme, _, ok := strings.Cut(url, ":"); ok {
		switch strings.ToLower(scheme) {
		case "http", "https", "mailto":
			a.ctxOpenURL(url)
		}
		return // other schemes do nothing
	}
	// A file-relative link may carry an anchor; the path is what opens.
	if i := strings.IndexByte(url, '#'); i >= 0 {
		url = url[:i]
	}
	if url == "" {
		return
	}
	t := a.tab()
	if t == nil {
		return
	}
	// The preview tab owns the link while it is the face. Its source may
	// be live (no reader doc), so the tab's path is the reliable base.
	base, inTab := "", false
	if ft := t.activeFileTab(); ft != nil && ft.kind == filePreview {
		base, inTab = ft.path, true
	}
	if base == "" {
		t.mu.Lock()
		if d := t.readerDoc; d != nil {
			base = d.Path
		}
		t.mu.Unlock()
	}
	if base == "" {
		return // nothing to resolve against
	}
	// Resolve relative paths against the doc's directory. A link that
	// climbs out of the repository does nothing.
	target := filepath.Clean(filepath.Join(filepath.Dir(base), url))
	if repoPathEscapes(target) {
		return
	}
	if inTab {
		// VS Code's preview follows a relative link into its own file tab:
		// an open target is reused, and markdown keeps its source+preview
		// pair. The Files reader keeps its selection face instead.
		a.openCodeTab(t, target)
		return
	}
	a.parkReaderEdits(t, target)
	t.mu.Lock()
	moved := t.selPath != target
	t.selPath = target
	if moved {
		t.fileHistPath, t.fileHistSel, t.fileHistPatchOpen = "", "", false
	}
	t.mu.Unlock()
	a.invalidate()
}

// recentMain is the clean tree's face: the recent commits.
func (a *App) recentMain(c *ui.Context, tk theme, sz metrics) {
	t := a.tab()
	a.workPane(c, tk, sz, "recent pane", func() {
		ui.Row(c).Shrink(0).FillWidth().AlignItems(ui.Center).
			Height(sz.HeaderH).Padding(0, sz.Pad).Children(func() {
			ui.Text(c, "RECENT COMMITS").FontSize(sz.CapsSize).
				FontWeight(600).LetterSpacing(0.10 * sz.CapsSize).
				TextColor(tk.Ink).Shrink(0)
		})
		if t == nil {
			chrome.FlatNote(c, "No repository open", ui.Transparent, tk, sz)
			return
		}
		t.mu.Lock()
		loaded, rows := t.historyLoaded, t.graphData.c
		t.mu.Unlock()
		if t.historyFailedNow() {
			// A failed walk is not an empty history; retry in place.
			chrome.RetryPrompt(c, tk, sz, "Could not read the history",
				"recent-history-retry", func() { go t.loadHistory() })
			return
		}
		if !loaded {
			chrome.FlatNote(c, "Reading history…", ui.Transparent, tk, sz)
			return
		}
		if len(rows) == 0 {
			// The main area says what to do about the empty history.
			chrome.FlatNote(c, "Make the first commit", ui.Transparent, tk, sz)
			return
		}
		ui.Column(c).FillWidth().Padding(0, 0, 0, 0).Children(func() {
			for i, r := range rows {
				if i >= 5 {
					break
				}
				sub := r.Message
				// One subject line with the meta voice under it; the short
				// hash keeps each row's stable identity at the right edge.
				ui.Column(c).FillWidth().Padding(2*sz.XS, sz.Pad).Gap(sz.XS).Children(func() {
					ui.Row(c).FillWidth().AlignItems(ui.Center).Gap(sz.Gap).Children(func() {
						ui.Text(c, sub).FontSize(sz.BodySize).TextColor(tk.Ink).
							MaxLines(1).MinWidth(0).Shrink(1).Ellipsis("…")
						ui.Spacer(c).Grow(1)
						ui.Text(c, r.Hash[:min(7, len(r.Hash))]).Font(diffFont).
							FontSize(sz.MonoSize).TextColor(tk.Faint).Shrink(0)
					})
					ui.Textf(c, "%v · %v", r.Author, shortAgo(r.When)).
						FontSize(sz.CapsSize).TextColor(tk.Faint).Shrink(0)
				})
			}
		})
	})
}

// hoverMarkdown renders a language server's Markdown hover inside the
// editor card, using the reader's markdown theme.
func (a *App) hoverMarkdown(c *ui.Context, text string) {
	tk := tokens(c.Theme().Dark)
	sz := sizes()
	opts := &markdown.Options{Theme: readerMdTheme(c.Theme(), tk, sz)}
	ui.Column(c).MaxWidth(720).Children(func() {
		markdown.View(c, text, opts)
	})
}
