package serow

import (
	"fmt"
	"strings"
	"sync/atomic"
	"time"

	"github.com/antgroup/hugescm/internal/serow/chrome"
	"github.com/antgroup/hugescm/internal/serow/git"
	"github.com/antgroup/hugescm/internal/serow/i18n"
	"github.com/antgroup/hugescm/internal/serow/views"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// ---- composer, history, stashes and graph ----

// stashMenuButton is the Changes head's stash entry and its options
// menu: the default sweeps untracked files too, and the menu says so.
func (a *App) stashMenuButton(t *workspaceTab, tk theme, sz metrics) {
	btn := ui.ButtonBase().Key("stash-menu").
		Style(s.Width(sz.HeadBtn), s.Height(sz.HeadBtn), s.NoShrink(true), s.Align(s.Center), s.Justify(s.Center), s.Radius(sz.RadiusS)).
		Label(i18n.T("Stash changes"))
	btn.Style(chrome.HoverFace(tk))
	btn.Tooltip(i18n.T("Stash changes"))
	btn.Children(func() { chrome.IconEl("archive-02", sz.Icon, tk.Muted) })
	btn.PopoverMenuButton(func(m *ui.Menu) { a.buildStashMenu(t, m) })
}

// buildStashMenu fills the stash options menu, hiding verbs the
// backend's capability bits do not claim.
func (a *App) buildStashMenu(t *workspaceTab, m *ui.Menu) {
	b := t.remoteBackend()
	if b == nil {
		return
	}
	if b.CanStashCreate() {
		m.Item(i18n.T("Stash all changes (including untracked)")).OnClick(func() { go t.stashAll() })
		if b.CanStashStagedOnly() {
			m.Item(i18n.T("Stash staged changes only")).OnClick(func() { go t.stashStaged() })
		}
		if b.CanStashMessage() {
			m.Item(i18n.T("Stash with message…")).OnClick(func() { a.openStashPrompt() })
		}
	}
	if b.CanStashDrop() {
		m.Separator()
		m.Item(i18n.T("Drop all stashes…")).Disabled(len(t.stashesSnapshot()) == 0).OnClick(func() {
			a.askDropAllStashes()
		})
	}
}

// stashesDropAllButton is the Stashes head's drop-all verb, reachable
// even when the working tree is clean and the Changes menu is hidden.
func (a *App) stashesDropAllButton(t *workspaceTab, tk theme, sz metrics) {
	b := t.remoteBackend()
	if b == nil || !b.CanStashDrop() {
		return
	}
	btn := ui.ButtonBase().Key("stash-drop-all").
		Style(s.Width(sz.HeadBtn), s.Height(sz.HeadBtn), s.NoShrink(true), s.Align(s.Center), s.Justify(s.Center), s.Radius(sz.RadiusS)).
		Label(i18n.T("Drop all stashes"))
	btn.Style(chrome.HoverFace(tk))
	btn.Tooltip(i18n.T("Drop all stashes"))
	btn.Children(func() { chrome.IconEl("delete-put-back", sz.Icon, tk.Muted) })
	btn.OnClick(func() { a.askDropAllStashes() })
}

// lastCommitStrip shows the history's newest commit as the Changes foot.
func (a *App) lastCommitStrip(tk theme, sz metrics) {
	c := ui.Current()
	t := a.tab()
	cm, hasTip := t.tipRow()
	// Debug probe for the strip's measured extent.
	if debugLogWanted() {
		winH := c.Size().Peek().Height
		debugLog("strip probe: winH=%.1f rowH=%.1f mid=%.1f bodyLine=%.1f monoLine=%.1f",
			winH, sz.RowH, sz.Mid, sz.BodyLine, sz.MonoLine)
	}
	ui.Row().Style(s.NoShrink(true), s.Width(s.Fill), s.Align(s.Center), s.Gap(sz.Gap), s.Padding(sz.Gap, sz.Pad, sz.Mid)).Children(func() {
		if !hasTip {
			note := "No commits yet"
			if t.historyFailedNow() {
				note = "History could not be read"
			}
			ui.Column().Style(s.Grow(1), s.MinWidth(0)).Children(func() {
				i18n.Text(note).Style(s.FontSize(sz.BodySize), s.TextColor(tk.Muted))
			})
			return
		}
		// LAST COMMIT: small-caps label, subject, then hash and author in
		// two tones.
		ui.Column().Style(s.Grow(1), s.MinWidth(0)).Children(func() {
			i18n.Text("LAST COMMIT").Style(s.FontSize(sz.CapsSize), s.FontWeight(600), s.LetterSpacing(0.10*sz.CapsSize), s.TextColor(tk.Faint))
			ui.Text(cm.Message).Style(s.FontSize(sz.BodySize), s.TextColor(tk.Ink), s.Shrink(1), s.MaxLines(1), s.MinWidth(0))
			ui.Row().Style(s.NoShrink(true), s.Align(s.Center), s.Gap(sz.XS)).Children(func() {
				ui.Text(cm.Hash[:min(7, len(cm.Hash))]).Style(s.Font(diffFont), s.FontSize(sz.MonoSize), s.TextColor(tk.Muted))
				i18n.Textf("%s · %s", cm.Author, views.ShortAgo(cm.When)).Style(s.FontSize(sz.CapsSize), s.TextColor(tk.Faint), s.Shrink(1), s.MaxLines(1), s.MinWidth(0))
			})
		})
		// The tip verbs; each reads the backend's capability bits.
		b := t.backend
		if b != nil && b.CanAmend() && !t.amendingNow() {
			amend := ui.ButtonBase().Key("strip-amend").Style(s.Width(sz.HeadBtn), s.Height(sz.HeadBtn), s.NoShrink(true), s.Align(s.Center), s.Justify(s.Center), s.Radius(sz.RadiusS), s.Hover(s.Background(tk.Hairline))).Label(i18n.T("Amend"))
			// The wash chases; the edit glyph joins the icon family.
			amend.Style(chrome.HoverFace(tk))
			amend.Children(func() {
				chrome.IconEl("edit-02", sz.Icon, tk.Muted)
			})
			amend.OnClick(func() {
				t.beginAmend()
			})
		}
		// Amend mode hides Undo so the pointer cannot target the parent.
		if b != nil && b.CanUndo() && t.undoable() && !t.amendingNow() {
			undo := ui.ButtonBase().Key("strip-undo").Style(s.Width(sz.HeadBtn), s.Height(sz.HeadBtn), s.NoShrink(true), s.Align(s.Center), s.Justify(s.Center), s.Radius(sz.RadiusS), s.Hover(s.Background(tk.Hairline))).Label(i18n.T("Undo last commit"))
			undo.Style(chrome.HoverFace(tk))
			undo.Children(func() {
				// The backward arrow joins the icon family.
				chrome.IconEl("arrow-turn-backward", sz.Icon, tk.Muted)
			})
			undo.OnClick(func() {
				a.askUndo(cm.Message, cm.Hash)
			})
		}
	})
}

// laneState carries the History and Stash lists' published rows: a
// landing moves them on the frame, so a refresh updates the list in
// place instead of remaking the page.
type laneState struct {
	commitsOut                    *ui.Signal[[]git.CommitRow]
	historyBusyOut, historyEndOut *ui.Signal[bool]
	historyCountOut               *ui.Signal[int]
	stashesOut                    *ui.Signal[[]git.StashRow]
	graphItemsOut                 *ui.Signal[[]graphItem]
	syncOut                       *ui.Signal[git.Upstream]
	// remoteOut names the in-flight remote verb ("" when idle): the
	// status chip's spinner and the cancel verb follow it in place.
	remoteOut       *ui.Signal[string]
	stashCountOut   *ui.Signal[int]
	statusRowsOut   *ui.Signal[[]git.FileEntry]
	statusCountsOut *ui.Signal[[2]int]
	statusBusyOut   *ui.Signal[bool]
	// treeMarksOut is the Files tree's status decoration: a landing sets
	// it so the rows repaint their marks in place, never remaking the
	// tree under a press.
	treeMarksOut *ui.Signal[*treeMarks]
	// paneHeld parks a shown preview/diff landing until a frame has seen the
	// pointer up: its Dynamic remount would take the element hearing it.
	// paneWait is the frame between the landing and that verdict, so a
	// press that arrives with the landing is drawn first.
	paneHeld bool
	paneWait bool
	// diagnosticsHeld parks a diagnostics sweep landing the same way: a check's
	// landing must not remake the findings under a click.
	diagnosticsHeld bool
	diagnosticsWait bool
	// paneVer stamps a reader-doc or diff landing: a preview or diff tab
	// keys a DynamicOn on it so its face repaints in place. Code tabs and
	// the Files reader keep the full rebuild (their status-bar facts read
	// the doc at build time), so publishPane invalidates for them.
	paneVer *ui.Signal[int]
	// commitVer stamps a commit detail landing (changeset or patch): the
	// History card and the file-history card key a DynamicOn on it, so a
	// background read repaints the card without remaking the page.
	commitVer *ui.Signal[int]
	// The branch picker's listing: a landing publishes the ordered names
	// and HEAD's cached name, so an open picker follows them in place
	// instead of remaking the page.
	branchesOut *ui.Signal[[]string]
	branchOut   *ui.Signal[string]
	// remotesOut/tagsOut publish the picker's remote branches and tags.
	remotesOut *ui.Signal[[]git.RemoteBranch]
	tagsOut    *ui.Signal[[]git.TagInfo]

	// The lanes' own selections and the History search field. The field
	// is UI-thread only; the search gen orders its debounce.
	selCommit        string
	selCommitFile    string // the detail card's opened file
	selStash         int
	selStashID       string
	historyFilter    *ui.Signal[string]
	historySearchGen atomic.Uint64
}

// historyBody lists commits newest first. The list is virtual and pages
// as it nears its end; the filter row re-aims the walk.
func (a *App) historyBody(tk theme, sz metrics) {
	t := a.tab()
	// The list follows the published rows: a refresh updates it in place.
	// Before the first publish (a restored tab mounted before a window)
	// the snapshot stands in.
	items := func() []git.CommitRow {
		rows := t.commitsOut.Get()
		if len(rows) == 0 {
			rows = t.commitsSnapshot()
		}
		return rows
	}
	commits := t.commitsOut.Peek()
	if len(commits) == 0 {
		commits = t.commitsSnapshot()
	}
	loaded, _ := t.historyStates()
	query := strings.TrimSpace(t.historyFilter.Peek())
	if loaded || query != "" {
		a.historyFilterRow(t, tk, sz)
	}
	if len(commits) == 0 {
		if t.historyFailedNow() {
			// The column keeps the fact; the main pane carries the retry.
			chrome.EmptyPrompt(tk, sz, "Could not read the history", nil)
			return
		}
		if query != "" {
			note := "No commits match"
			if busy, _ := t.historyPageNow(); busy {
				note = "Searching…"
			}
			chrome.EmptyPrompt(tk, sz, note, nil)
			return
		}
		note := "Loading history…"
		if loaded {
			// Status fact only; the main pane carries the action.
			note = "No commits yet"
		}
		chrome.EmptyPrompt(tk, sz, note, nil)
		return
	}
	t.restoreHistoryScroll(sz)
	// The checked-out branch wears the heavier chip weight; read it once
	// for the whole list.
	branch := t.branchName()
	// Infinite scroll: the list asks for the next page as the rows in
	// view come near the end.
	lst := ui.List(items, func(cm git.CommitRow) string { return cm.Hash }, func(cm git.CommitRow, lr ui.ListRow) {
		// The row picks its commit for the surface's detail card.
		picked := t.selCommit == cm.Hash
		row := ui.ButtonBase().Key("commit "+cm.Hash).
			Style(s.Height(sz.RowH), s.Width(s.Fill), s.NoShrink(true), s.Radius(sz.RadiusS), s.Padding(0, sz.Gap, 0, sz.Gap), s.Gap(sz.Gap), s.Align(s.Center))
		row.Style(chrome.RowFace(tk, picked))
		chrome.RowMark(row, picked, tk, sz)
		row.Children(func() {
			refChips(cm.Refs, branch, tk, sz)
			// The subject owns the row with a 120px floor; a chip row lowers it
			// to 100 so the time cell still fits.
			floor := float32(120)
			if len(cm.Refs) > 0 {
				floor = 100
			}
			ui.Text(cm.Message).Style(s.FontSize(sz.BodySize), s.TextColor(tk.Ink), s.Shrink(1), s.MaxLines(1), s.MinWidth(floor), s.Ellipsis("…"))
			ui.Spacer().Style(s.Grow(1))
			// The hash yields before the subject's floor; rows with chips drop it.
			if len(cm.Refs) == 0 {
				ui.Text(cm.Hash[:min(7, len(cm.Hash))]).
					Style(s.Font(diffFont), s.FontSize(sz.MonoSize), s.TextColor(tk.Faint), s.NoShrink(true))
			}
			// The time cell is fixed-width and right-aligned so it never clips.
			ui.Text(views.ShortAgo(cm.When)).
				Style(s.Font(diffFont), s.FontSize(sz.MonoSize), s.TextColor(tk.Faint), s.SingleLine(true), s.Width(sz.TimeCol), s.TextAlign(s.End), s.NoShrink(true))
		})
		row.OnClick(func() {
			t.selCommit = cm.Hash
			// A moved pick closes the opened file pane.
			if t.selCommitFile != "" {
				t.selCommitFile = ""
			}
			// The pick alone swaps the VCS face; no tab opens.
			a.invalidate()
		})
		row.PopoverMenu(func(m *ui.Menu) {
			a.commitRowMenu(m, t, cm)
		})
	})
	lst.NearEnd(4).EndReached(func(int) { go t.loadHistoryPage() })
	lst.RowHeight(sz.RowH).KeepOffset(true).TrackScroll(&t.historySc).Style(s.Grow(1), s.MinHeight(0))
	a.historyFoot(t, tk, sz)
}

// historySearchDelay debounces the filter row: the walk runs once the
// typing stops, not once per keystroke.
const historySearchDelay = 250 * time.Millisecond

// historyFilterRow is the History search field. Esc clears it.
func (a *App) historyFilterRow(t *workspaceTab, tk theme, sz metrics) {
	ui.Row().Style(s.NoShrink(true), s.Width(s.Fill), s.Padding(sz.XS, sz.Pad, 0, sz.Pad)).Children(func() {
		var in ui.Element
		filterSig := t.historyFilter
		chrome.InputFace(tk, sz, func() bool { return in.Focused() }).
			Style(s.Height(sz.InputH), s.NoShrink(true)).
			Children(func() {
				in = ui.TextInput(filterSig).
					Placeholder(i18n.T("Search history")).Label("Search history").
					Style(s.Width(s.Fill), s.Height(s.Fill), s.Radius(sz.RadiusS), s.Background(tk.Sunken), s.BorderWidth(0))
			})
		in.OnChange(func() {
			// The gen orders the debounce: only the last keystroke's
			// timer reloads the walk.
			gen := t.historySearchGen.Add(1)
			q := strings.TrimSpace(filterSig.Peek())
			time.AfterFunc(historySearchDelay, func() {
				if t.historySearchGen.Load() == gen {
					t.reloadHistory(q)
				}
			})
			a.invalidate()
		})
		in.OnKey(func(ev ui.KeyEvent) bool {
			if ev.Key == ui.KeyEscape {
				t.historySearchGen.Add(1)
				filterSig.Set("")
				t.historyFilter.Set("")
				go t.reloadHistory("")
				a.invalidate()
				return true
			}
			return false
		})
	})
}

// historyFoot is the list's paging fact: loading more, or how many
// matches a search landed. It reads the published facts, so a page's
// landing updates the note without remaking the page.
func (a *App) historyFoot(t *workspaceTab, tk theme, sz metrics) {
	ui.Dynamic(func() {
		busy := t.historyBusyOut.Get()
		end := t.historyEndOut.Get()
		count := t.historyCountOut.Get()
		query := strings.TrimSpace(t.historyFilter.Get())
		var note string
		switch {
		case busy:
			note = "Loading more…"
		case end && query != "":
			note = i18n.Sprintf("%d results", count)
		}
		if note == "" {
			return
		}
		i18n.Text(note).Style(s.FontSize(sz.CapsSize), s.TextColor(tk.Faint), s.Padding(sz.XS, sz.Pad), s.NoShrink(true))
	})
}

// restoreHistoryScroll applies the session's saved offset once, as a
// row: the virtual list keeps its place by rows, not pixels.
func (t *workspaceTab) restoreHistoryScroll(sz metrics) {
	if t.restoreHistoryY < 0 {
		return
	}
	t.historySc.ScrollTo(ui.Untrack(t.historySc.X), t.restoreHistoryY)
	t.restoreHistoryY = -1
}

// restoreGraphScroll is restoreHistoryScroll for the Graph list.
func (t *workspaceTab) restoreGraphScroll(sz metrics) {
	if t.restoreGraphY < 0 {
		return
	}
	t.graphSc.ScrollTo(ui.Untrack(t.graphSc.X), t.restoreGraphY)
	t.restoreGraphY = -1
}

// stashesBody lists stash entries newest first.
func (a *App) stashesBody(tk theme, sz metrics) {
	t := a.tab()
	// The list follows the published rows; a quiet refresh updates it in
	// place. Before the first publish the snapshot stands in.
	items := func() []git.StashRow {
		rows := t.stashesOut.Get()
		if len(rows) == 0 {
			rows = t.stashesSnapshot()
		}
		return rows
	}
	rows := t.stashesOut.Peek()
	if len(rows) == 0 {
		rows = t.stashesSnapshot()
	}
	if len(rows) == 0 {
		// The column keeps the fact; the main pane carries the action.
		chrome.EmptyPrompt(tk, sz, "No stashes", nil)
		return
	}
	t.restoreListScroll(&t.restoreStashesY, &t.stashSc, true)
	lst := ui.List(items, func(sr git.StashRow) string { return sr.HashHex }, func(sr git.StashRow, lr ui.ListRow) {
		// The row picks itself for the diff pane; its menu carries the verbs.
		picked := t.pickedStash() == sr.Index
		row := ui.ButtonBase().Key(fmt.Sprintf("stash %d", sr.Index)).
			Style(s.Height(sz.RowH), s.Width(s.Fill), s.NoShrink(true), s.Radius(sz.RadiusS), s.Padding(0, sz.Gap, 0, sz.Gap), s.Gap(sz.Gap), s.Align(s.Center))
		row.Style(chrome.RowFace(tk, picked))
		chrome.RowMark(row, picked, tk, sz)
		row.Children(func() {
			// The reference is data in mono faint, not a verb.
			i18n.Textf("stash@{%d}", sr.Index).Style(s.Font(diffFont), s.FontSize(sz.MonoSize), s.TextColor(tk.Faint), s.NoShrink(true))
			ui.Text(sr.Message).Style(s.FontSize(sz.BodySize), s.TextColor(tk.Ink), s.Shrink(1), s.MaxLines(1), s.MinWidth(120))
			// The author yields; the picked patch's header carries it.
			ui.Spacer().Style(s.Grow(1))
			ui.Text(views.ShortAgo(sr.When)).
				Style(s.Font(diffFont), s.FontSize(sz.MonoSize), s.TextColor(tk.Faint), s.SingleLine(true), s.Width(sz.TimeCol), s.TextAlign(s.End), s.NoShrink(true))
		})
		row.OnClick(func() {
			// Lock the write like the reads; the content id keeps the
			// pick across reorders and the session.
			t.mu.Lock()
			t.selStash, t.selStashID = sr.Index, sr.HashHex
			t.stashFailed = ""
			t.mu.Unlock()
			a.invalidate()
			go t.loadStashDiff(sr.Index)
		})
		row.PopoverMenu(func(m *ui.Menu) {
			m.Item(i18n.T("Apply")).OnClick(func() {
				go t.stashApplyApply(sr.Index, false)
			})
			m.Item(i18n.T("Pop")).OnClick(func() {
				go t.stashApplyApply(sr.Index, true)
			})
			m.Separator()
			m.Item(i18n.T("Drop…")).OnClick(func() {
				a.mu.Lock()
				a.confirm.drop.Set(true)
				a.confirm.dropName = fmt.Sprintf("stash@{%d}", sr.Index)
				a.confirm.dropIdx = sr.Index
				a.mu.Unlock()
				a.invalidate()
			})
		})
	})
	lst.RowHeight(sz.RowH).KeepOffset(true).TrackScroll(&t.stashSc).Style(s.Grow(1), s.MinHeight(0))
}

// refChips paints a commit's decorations in the History list: branches
// in the text-safe accent, tags in the meta voice. headBranch names the
// checked-out branch, which wears the heavier weight.
func refChips(refs []git.Ref, headBranch string, tk theme, sz metrics) {
	refChipsIn(refs, tk.AccentText, headBranch, tk, sz)
}

// refChipsIn paints chips in one branch voice (the Graph passes its lane
// color); a tag always takes the meta voice, so it never reads as a
// branch. Each chip is capped at refChipMax so the subject's floor
// survives.
func refChipsIn(refs []git.Ref, branchVoice s.Color, headBranch string, tk theme, sz metrics) {
	for i, ref := range refs {
		if i >= 3 {
			break
		}
		fitted := tabLabelFit(chrome.TextMeasurer{}, ref.Name, sz.BodySize, sz.RefChipMax)
		if fitted == "" {
			continue
		}
		color, weight := branchVoice, 400
		switch {
		case ref.Kind == git.RefTag:
			color = tk.Muted
		case headBranch != "" && ref.Name == headBranch:
			weight = 600
		}
		ui.Text(fitted).Style(s.FontSize(sz.BodySize), s.FontWeight(s.Weight(weight)), s.TextColor(color), s.NoShrink(true), s.MaxLines(1))
	}
}

// graphLaneInk holds one graph row's painter constants.
type graphLaneInk struct {
	colors          []s.Color
	stride          float32
	stroke          float32
	dot             float32
	rowH            float32
	surface, sunken s.Color
	head, picked    bool
}

// drawGraphLane paints one commit row's lane head on the row's own
// painter: inherited verticals, the below-verticals, the parent arcs and
// the commit dot. The tip's row wears a ring and a punch.
func drawGraphLane(p *ui.Painter, r ui.Rect, row graphRow, in graphLaneInk) {
	dotY := r.Y + in.rowH/2
	drawLaneTopVerticals(p, r, row, in, dotY)
	drawLaneBelowVerticals(p, r, row, in, dotY)
	drawLaneParentEdges(p, r, row, in, dotY)
	// The commit dot; the tip's row wears a ring and a punch.
	if in.laneFits(r, row.lane) {
		r0 := in.dot
		if in.head {
			r0 = in.dot + 2.2
		}
		p.Fill(ui.Rect{X: in.laneX(r, row.lane) - r0, Y: dotY - r0,
			W: r0 * 2, H: r0 * 2}, in.colors[row.lane%len(in.colors)], r0)
		if in.head {
			punch := in.surface
			if in.picked {
				punch = in.sunken
			}
			p.Fill(ui.Rect{X: in.laneX(r, row.lane) - in.dot, Y: dotY - in.dot,
				W: in.dot * 2, H: in.dot * 2}, punch, in.dot)
		}
	}
}

// laneX is one lane's x anchor on the row.
func (in graphLaneInk) laneX(r ui.Rect, l int) float32 {
	return r.X + 3 + float32(l)*in.stride
}

// laneFits reports whether a lane's anchor and dot fit the row's capped
// zone.
func (in graphLaneInk) laneFits(r ui.Rect, l int) bool {
	x := in.laneX(r, l)
	return x <= r.X+r.W && x+in.dot <= r.X+r.W
}

// drawLaneTopVerticals paints the inherited lanes above the commit dot.
func drawLaneTopVerticals(p *ui.Painter, r ui.Rect, row graphRow, in graphLaneInk, dotY float32) {
	for l := 0; l < row.lanes && l < len(row.topHashes); l++ {
		if row.topHashes[l] == "" || !in.laneFits(r, l) {
			continue
		}
		x := in.laneX(r, l)
		p.StrokePolyline([][2]float32{{x, r.Y}, {x, dotY}}, in.stroke, in.colors[l%len(in.colors)])
	}
}

// drawLaneBelowVerticals paints the lanes below the dot; a lane claimed
// by this row starts at the row's bottom, where the parent arc lands.
func drawLaneBelowVerticals(p *ui.Painter, r ui.Rect, row graphRow, in graphLaneInk, dotY float32) {
	for l := 0; l < row.lanes && l < len(row.afterHashes); l++ {
		if row.afterHashes[l] == "" || !in.laneFits(r, l) {
			continue
		}
		carried := l < len(row.topHashes) && row.topHashes[l] != ""
		if !carried && l != row.lane {
			continue
		}
		x := in.laneX(r, l)
		p.StrokePolyline([][2]float32{{x, dotY}, {x, r.Y + r.H}}, in.stroke, in.colors[l%len(in.colors)])
	}
}

// drawLaneParentEdges paints one cubic from the dot to each joined lane,
// with vertical tangents at both ends.
func drawLaneParentEdges(p *ui.Painter, r ui.Rect, row graphRow, in graphLaneInk, dotY float32) {
	dy := r.Y + r.H - dotY
	midY := dotY + dy/2
	for _, k := range row.links {
		if k == row.lane || k < 0 || k >= row.lanes || !in.laneFits(r, k) || !in.laneFits(r, row.lane) {
			continue
		}
		srcX, dstX := in.laneX(r, row.lane), in.laneX(r, k)
		p.StrokePath((&ui.Path{}).
			MoveTo(srcX, dotY).
			CubeTo(srcX, midY, dstX, midY, dstX, r.Y+r.H),
			in.stroke, in.colors[k%len(in.colors)])
	}
}

// graphBody is the lane view: each commit a row with its lane drawing on
// the row's own painter.
func (a *App) graphBody(tk theme, sz metrics) {
	t := a.tab()
	commits, g := t.graphSnapshot()
	loaded, _ := t.historyStates()
	if loaded || strings.TrimSpace(t.historyFilter.Peek()) != "" {
		a.historyFilterRow(t, tk, sz)
	}
	if len(commits) == 0 {
		if t.historyFailedNow() {
			// The column keeps the fact; the main pane carries the retry.
			chrome.EmptyPrompt(tk, sz, "Could not read the history", nil)
			return
		}
		if strings.TrimSpace(t.historyFilter.Peek()) != "" {
			note := "No commits match"
			if busy, _ := t.historyPageNow(); busy {
				note = "Searching…"
			}
			chrome.EmptyPrompt(tk, sz, note, nil)
			return
		}
		note := "Loading history…"
		if loaded {
			note = "No commits yet"
		}
		chrome.EmptyPrompt(tk, sz, note, nil)
		return
	}
	laneColors := graphLaneColors(tk)
	laneStride := float32(9)
	laneInk := float32(1.4)
	dotR := float32(2.6)
	// HEAD is the walk's tip, which a search can push out of view; the
	// ring and label follow the hash, never the first visible row.
	tip, tipOK := t.tipRow()
	tipHash := ""
	if tipOK {
		tipHash = tip.Hash
	}
	branch := t.branchName()
	// The lane head widens with the lanes but never past zoneMax, so the
	// subject keeps its room.
	zoneMax := float32(96)
	zoneW := min(zoneMax, max(float32(24), float32(g[0].lanes)*laneStride+6))
	t.restoreGraphScroll(sz)
	// The list follows the published commit/layout pairs: a refresh
	// updates the lanes in place. Before the first publish the frame's
	// snapshot stands in.
	items := func() []graphItem {
		rows := t.graphItemsOut.Get()
		if len(rows) == 0 {
			cs, gs := t.graphSnapshot()
			rows = make([]graphItem, len(cs))
			for i := range cs {
				if i < len(gs) {
					rows[i] = graphItem{cm: cs[i], gr: gs[i]}
				}
			}
		}
		return rows
	}
	// Infinite scroll shares History's pager.
	lst := ui.List(items, func(it graphItem) string { return it.cm.Hash }, func(it graphItem, lr ui.ListRow) {
		cm, row := it.cm, it.gr
		picked := t.selCommit == cm.Hash
		head := tipHash != "" && cm.Hash == tipHash
		// The text half is exactly History's chain; only the lane head differs.
		rowEl := ui.ButtonBase().Key("graph "+cm.Hash).
			Style(s.Height(sz.RowH), s.Width(s.Fill), s.NoShrink(true), s.Radius(sz.RadiusS), s.Padding(0, sz.Gap, 0, sz.Gap), s.Gap(sz.Gap))
		rowEl.Style(chrome.RowFace(tk, picked))
		chrome.RowMark(rowEl, picked, tk, sz)
		// Build the zone inside the row so its elements attach to the row.
		rowEl.Children(func() {
			rowEl.Draw(func(p *ui.Painter, r ui.Rect) {
				debugLog("graph row %q subjLen=%d zoneW=%.1f rowRect=%.1f x %.1f",
					cm.Hash[:min(7, len(cm.Hash))], len(cm.Message), zoneW, r.W, r.H)
			})
			zone := ui.Box().Style(s.Width(zoneW), s.Height(sz.RowH), s.NoShrink(true))
			zone.Draw(func(p *ui.Painter, r ui.Rect) {
				drawGraphLane(p, r, row, graphLaneInk{
					colors: laneColors, stride: laneStride, stroke: laneInk, dot: dotR,
					rowH: sz.RowH, surface: tk.Surface, sunken: tk.Sunken,
					head: head, picked: picked,
				})
			})
			// The HEAD pointer speaks its own small-caps label, as git's
			// decoration does; the checked-out branch then wears the
			// heavier chip weight.
			if head {
				i18n.Text("HEAD").Style(s.FontSize(sz.CapsSize), s.FontWeight(600), s.LetterSpacing(0.10*sz.CapsSize), s.TextColor(tk.Muted), s.NoShrink(true))
			}
			// The chips speak the lane's color; tags take the meta voice.
			refChipsIn(cm.Refs, laneColors[row.lane%len(laneColors)], branch, tk, sz)
			// History's chain minus the hash; the subject floor is 40 so the date
			// cell never clips.
			ui.Text(cm.Message).Style(s.FontSize(sz.BodySize), s.TextColor(tk.Ink), s.Shrink(1), s.MaxLines(1), s.MinWidth(40))
			ui.Spacer().Style(s.Grow(1))
			ui.Text(views.ShortAgo(cm.When)).
				Style(s.Font(diffFont), s.FontSize(sz.MonoSize), s.TextColor(tk.Faint), s.SingleLine(true), s.Width(sz.TimeCol), s.TextAlign(s.End), s.NoShrink(true))
		})
		rowEl.OnClick(func() {
			t.selCommit = cm.Hash
			// A moved pick closes the opened file pane.
			if t.selCommitFile != "" {
				t.selCommitFile = ""
			}
			// The pick swaps the VCS face in place; no tab opens.
			a.invalidate()
		})
		rowEl.PopoverMenu(func(m *ui.Menu) {
			a.commitRowMenu(m, t, cm)
		})
	})
	lst.NearEnd(4).EndReached(func(int) { go t.loadHistoryPage() })
	lst.RowHeight(sz.RowH).KeepOffset(true).TrackScroll(&t.graphSc).Style(s.Grow(1), s.MinHeight(0))
	a.historyFoot(t, tk, sz)
}
