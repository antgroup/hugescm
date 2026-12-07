package crane

import (
	"fmt"
	"strings"
	"time"

	"github.com/antgroup/hugescm/internal/crane/chrome"
	"github.com/antgroup/hugescm/internal/crane/git"
	"github.com/antgroup/hugescm/internal/crane/i18n"
	"github.com/egoist/mygo/ui"
)

// ---- composer, history, stashes and graph ----

// composer binds the draft and commit button as the list card's foot
// segment.
func (a *App) composer(c *ui.Context, tk theme, sz metrics) {
	t := a.tab()
	if a.repoRoot() == "" {
		return // no repository, no composer
	}
	if t.commitClears() {
		t.commitMsg = "" // the UI thread owns the TextArea binding
	}
	staged := t.stagedSnapshot()
	n := len(staged)
	busy := t.committingNow()
	amending := t.amendingNow()
	label := "Commit"
	switch {
	case busy:
		label = "Committing…"
	case amending:
		label = "Amend commit"
	case n > 0:
		label = i18n.Sprintf("Commit %d file%s", n, plural(n))
	}
	// The box rides its content between four body lines and 40% of the
	// window; the amend header adds a row.
	_, winH := c.Size()
	boxLines := 1 + strings.Count(t.commitMsg, "\n")
	boxH := max(sz.BodyLine*4, min(float32(boxLines+1)*sz.BodyLine+4*sz.Mid, winH*0.4)) +
		// Rent for the button, gaps and breathing.
		sz.PrimaryH + sz.XS + 2*sz.SheetInset
	if t.amendingNow() {
		boxH += sz.RowH + sz.Gap
	}
	// The segment spans the column's full width so the box, rows and washes
	// share one inset; the top margin is the segment breathing.
	ui.Column(c).Height(boxH).Shrink(0).FillWidth().
		Margin(sz.Gap, 0, 0).
		Padding(sz.Gap).Children(func() {
		amending := t.amendingNow()
		if amending {
			// The amend header shows the tip being reworded, even when a
			// History filter hides it from the list.
			short := "———————"
			if tip, ok := t.tipRow(); ok && tip.Hash != "" {
				short = tip.Hash[:min(7, len(tip.Hash))]
			}
			head := ui.Row(c).Shrink(0).FillWidth().AlignItems(ui.Center).
				Gap(sz.Gap).Padding(0, 0, sz.Gap, 0).Children(func() {
				i18n.Textf(c, "Amending %s", short).FontSize(sz.BodySize).
					TextColor(tk.Muted).Shrink(1).MinWidth(0)
				ui.Spacer(c).Grow(1)
				cancel := ui.ButtonBase(c.Key("amend-cancel")).
					Size(sz.HeadBtn, sz.HeadBtn).Shrink(0).Center().
					Radius(sz.RadiusS).Label(i18n.T("Amend cancel"))
				if cancel.Hovered() {
					cancel.Background(tk.Hairline)
				}
				cancel.Children(func() {
					// Use the icon family's X for cancel.
					chrome.IconEl(c, "cancel-01", sz.Icon, tk.Muted)
				})
				if cancel.Clicked() {
					t.cancelAmend()
				}
			})
			_ = head
		}

		// The commit box is an inset sheet; focus adds the accent stroke.
		var draft ui.Element
		box := ui.Column(c).Grow(1).MinHeight(0).FillWidth().
			Radius(sz.SheetRadius).Padding(sz.SheetInset).Gap(sz.XS).
			Label("commit box")
		box.Draw(func(p *ui.Painter, r ui.Rect) {
			p.FillRadii(r, uniCorners(sz.SheetRadius), tk.CodeBg)
			if draft.Focused() {
				p.Stroke(r, tk.AccentBorder, sz.SheetRadius, sz.HairlineW)
			}
		})
		box.Children(func() {
			draft = ui.TextArea(c, &t.commitMsg).
				Label("Commit message").Placeholder(i18n.T("Commit message…"))
			draft.Fill().Grow(1).MinHeight(0).Radius(sz.SheetRadius).
				Background(tk.CodeBg).BorderWidth(0)
			if a.focusComposer {
				a.focusComposer = false
				draft.Focus()
			}
			// No message or no staged change disables the commit button.
			canCommit := !busy && strings.TrimSpace(t.commitMsg) != "" &&
				(amending || n != 0)
			bg, fg := tk.AccentBg, tk.OnAccent
			if !canCommit {
				bg, fg = tk.Sunken, tk.Faint
			}
			btn := ui.ButtonBase(c.Key("commit")).
				FillWidth().Height(sz.PrimaryH).Shrink(0).Center().
				Radius(sz.ControlRadius).Background(bg).Disabled(!canCommit).
				Label("Commit action")
			if !canCommit {
				// A disabled button now carries its reason under the
				// pointer, where the greyed face alone would puzzle.
				reason := "Stage changes to commit"
				switch {
				case busy:
					reason = "A commit is already running"
				case strings.TrimSpace(t.commitMsg) == "":
					reason = "Write a commit message first"
				}
				btn.Tooltip(reason)
			}
			btn.Children(func() {
				i18n.Text(c, label).FontSize(sz.BodySize).FontWeight(600).
					TextColor(fg)
			})
			if btn.Clicked() {
				if amending {
					go t.amendLast(t.commitMsg)
				} else {
					go t.commitStaged(t.commitMsg)
				}
			}
		})

	})
}

// lastCommitStrip shows the history's newest commit as the Changes foot.
func (a *App) lastCommitStrip(c *ui.Context, tk theme, sz metrics) {
	t := a.tab()
	cm, hasTip := t.tipRow()
	// Debug probe for the strip's measured extent.
	if debugLogWanted() {
		_, winH := c.Size()
		debugLog("strip probe: winH=%.1f rowH=%.1f mid=%.1f bodyLine=%.1f monoLine=%.1f",
			winH, sz.RowH, sz.Mid, sz.BodyLine, sz.MonoLine)
	}
	ui.Row(c).Shrink(0).FillWidth().AlignItems(ui.Center).
		Padding(sz.Gap, sz.Pad, sz.Mid).Gap(sz.Gap).Children(func() {
		if !hasTip {
			note := "No commits yet"
			if t.historyFailedNow() {
				note = "History could not be read"
			}
			ui.Column(c).Grow(1).MinWidth(0).Children(func() {
				i18n.Text(c, note).FontSize(sz.BodySize).
					TextColor(tk.Muted)
			})
			return
		}
		// LAST COMMIT: small-caps label, subject, then hash and author in
		// two tones.
		ui.Column(c).Grow(1).MinWidth(0).Children(func() {
			i18n.Text(c, "LAST COMMIT").FontSize(sz.CapsSize).
				FontWeight(600).LetterSpacing(0.10 * sz.CapsSize).
				TextColor(tk.Faint)
			ui.Text(c, cm.Message).FontSize(sz.BodySize).
				TextColor(tk.Ink).Shrink(1).MaxLines(1).MinWidth(0)
			ui.Row(c).Shrink(0).AlignItems(ui.Center).Gap(sz.XS).Children(func() {
				ui.Text(c, cm.Hash[:min(7, len(cm.Hash))]).Font(diffFont).
					FontSize(sz.MonoSize).TextColor(tk.Muted)
				i18n.Textf(c, "%s · %s", cm.Author, shortAgo(cm.When)).
					FontSize(sz.CapsSize).TextColor(tk.Faint).Shrink(1).
					MaxLines(1).MinWidth(0)
			})
		})
		// The tip verbs; each reads the backend's capability bits.
		b := t.backend
		if b != nil && b.CanAmend() && !t.amendingNow() {
			amend := ui.ButtonBase(c.Key("strip-amend")).
				Size(sz.HeadBtn, sz.HeadBtn).Shrink(0).Center().
				Radius(sz.RadiusS).Label(i18n.T("Amend"))
			// The wash chases; the edit glyph joins the icon family.
			amend.Background(chrome.HoverFace(amend, amend.Hovered(), tk))
			amend.Children(func() {
				chrome.IconEl(c, "edit-02", sz.Icon, tk.Muted)
			})
			if amend.Clicked() {
				t.beginAmend()
			}
		}
		// Amend mode hides Undo so the pointer cannot target the parent.
		if b != nil && b.CanUndo() && t.undoable() && !t.amendingNow() {
			undo := ui.ButtonBase(c.Key("strip-undo")).
				Size(sz.HeadBtn, sz.HeadBtn).Shrink(0).Center().
				Radius(sz.RadiusS).Label(i18n.T("Undo last commit"))
			undo.Background(chrome.HoverFace(undo, undo.Hovered(), tk))
			undo.Children(func() {
				// The backward arrow joins the icon family.
				chrome.IconEl(c, "arrow-turn-backward", sz.Icon, tk.Muted)
			})
			if undo.Clicked() {
				a.askUndo(cm.Message, cm.Hash)
			}
		}
	})
}

// historyBody lists commits newest first. The list is virtual and pages
// as it nears its end; the filter row re-aims the walk.
func (a *App) historyBody(c *ui.Context, tk theme, sz metrics) {
	t := a.tab()
	commits := t.commitsSnapshot()
	loaded, _ := t.historyStates()
	query := strings.TrimSpace(t.historyFilter)
	if loaded || query != "" {
		a.historyFilterRow(c, t, tk, sz)
	}
	if len(commits) == 0 {
		if t.historyFailedNow() {
			// The column keeps the fact; the main pane carries the retry.
			chrome.EmptyPrompt(c, tk, sz, "Could not read the history", nil)
			return
		}
		if query != "" {
			note := "No commits match"
			if busy, _ := t.historyPageNow(); busy {
				note = "Searching…"
			}
			chrome.EmptyPrompt(c, tk, sz, note, nil)
			return
		}
		note := "Loading history…"
		if loaded {
			// Status fact only; the main pane carries the action.
			note = "No commits yet"
		}
		chrome.EmptyPrompt(c, tk, sz, note, nil)
		return
	}
	t.restoreHistoryScroll(sz)
	// The checked-out branch wears the heavier chip weight; read it once
	// for the whole list.
	branch := t.branchName()
	// Infinite scroll: the list asks for the next page as the rows in
	// view come near the end.
	t.historyList.NearEnd = 4
	t.historyList.EndReached = func(int) { go t.loadHistoryPage() }
	ui.List(c, &t.historyList, len(commits), func(i int) {
		cm := commits[i]
		// The row picks its commit for the surface's detail card.
		picked := t.selCommit == cm.Hash
		row := ui.ButtonBase(c.Key("commit " + cm.Hash)).
			Height(sz.RowH).FillWidth().Shrink(0).
			Radius(sz.RadiusS).PaddingX(sz.Gap).Gap(sz.Gap).
			AlignItems(ui.Center)
		row.Background(chrome.RowFace(row, picked, tk))
		chrome.RowMark(row, picked, tk, sz)
		row.Children(func() {
			refChips(c, cm.Refs, branch, tk, sz)
			// The subject owns the row with a 120px floor; a chip row lowers it
			// to 100 so the time cell still fits.
			floor := float32(120)
			if len(cm.Refs) > 0 {
				floor = 100
			}
			ui.Text(c, cm.Message).FontSize(sz.BodySize).
				TextColor(tk.Ink).Shrink(1).MaxLines(1).
				MinWidth(floor).Ellipsis("…")
			ui.Spacer(c).Grow(1)
			// The hash yields before the subject's floor; rows with chips drop it.
			if len(cm.Refs) == 0 {
				ui.Text(c, cm.Hash[:min(7, len(cm.Hash))]).
					Font(diffFont).FontSize(sz.MonoSize).
					TextColor(tk.Faint).Shrink(0)
			}
			// The time cell is fixed-width and right-aligned so it never clips.
			ui.Text(c, shortAgo(cm.When)).
				Font(diffFont).FontSize(sz.MonoSize).
				TextColor(tk.Faint).SingleLine().
				Width(sz.TimeCol).TextAlign(ui.End).Shrink(0)
		})
		if row.Clicked() {
			t.selCommit = cm.Hash
			// A moved pick closes the opened file pane.
			if t.selCommitFile != "" {
				t.selCommitFile = ""
			}
			// The pick alone swaps the VCS face; no tab opens.
			a.invalidate()
		}
	}).Grow(1).MinHeight(0)
	a.historyFoot(c, t, tk, sz)
}

// historySearchDelay debounces the filter row: the walk runs once the
// typing stops, not once per keystroke.
const historySearchDelay = 250 * time.Millisecond

// historyFilterRow is the History search field. Esc clears it.
func (a *App) historyFilterRow(c *ui.Context, t *workspaceTab, tk theme, sz metrics) {
	ui.Row(c).Shrink(0).FillWidth().Padding(sz.XS, sz.Pad, 0, sz.Pad).Children(func() {
		var in ui.Element
		chrome.InputFace(c, func() bool { return in.Focused() }, tk, sz).
			Height(sz.InputH).Shrink(0).
			Children(func() {
				in = ui.TextInput(c, &t.historyFilter).
					Label("Search history").Placeholder(i18n.T("Search history")).
					Fill().Radius(sz.RadiusS).Background(tk.Sunken).BorderWidth(0)
			})
		in.OnChange(func() {
			// The gen orders the debounce: only the last keystroke's
			// timer reloads the walk.
			gen := t.historySearchGen.Add(1)
			q := strings.TrimSpace(t.historyFilter)
			time.AfterFunc(historySearchDelay, func() {
				if t.historySearchGen.Load() == gen {
					t.reloadHistory(q)
				}
			})
			a.invalidate()
		})
		in.HandleInput(func(ev ui.InputEvent) bool {
			if ev.Kind == ui.InputKeyDown && ev.Key == ui.KeyEscape {
				t.historySearchGen.Add(1)
				t.historyFilter = ""
				go t.reloadHistory("")
				a.invalidate()
				return true
			}
			return false
		})
	})
}

// historyFoot is the list's paging fact: loading more, or how many
// matches a search landed.
func (a *App) historyFoot(c *ui.Context, t *workspaceTab, tk theme, sz metrics) {
	busy, end := t.historyPageNow()
	query := strings.TrimSpace(t.historyFilter)
	var note string
	switch {
	case busy:
		note = "Loading more…"
	case end && query != "":
		note = i18n.Sprintf("%d results", len(t.commitsSnapshot()))
	}
	if note == "" {
		return
	}
	i18n.Text(c, note).FontSize(sz.CapsSize).TextColor(tk.Faint).
		Padding(sz.XS, sz.Pad).Shrink(0)
}

// restoreHistoryScroll applies the session's saved offset once, as a
// row: the virtual list keeps its place by rows, not pixels.
func (t *workspaceTab) restoreHistoryScroll(sz metrics) {
	if t.restoreHistoryY < 0 {
		return
	}
	if row := int(t.restoreHistoryY / sz.RowH); row > 0 {
		t.historyList.ScrollTo(row, ui.Start)
	}
	// Keep the saved pixel for the session's round trip; the list owns
	// the live offset.
	t.historySc.Y = t.restoreHistoryY
	t.restoreHistoryY = -1
}

// restoreGraphScroll is restoreHistoryScroll for the Graph list.
func (t *workspaceTab) restoreGraphScroll(sz metrics) {
	if t.restoreGraphY < 0 {
		return
	}
	if row := int(t.restoreGraphY / sz.RowH); row > 0 {
		t.graphList.ScrollTo(row, ui.Start)
	}
	t.graphSc.Y = t.restoreGraphY
	t.restoreGraphY = -1
}

// stashesBody lists stash entries newest first.
func (a *App) stashesBody(c *ui.Context, tk theme, sz metrics) {
	t := a.tab()
	rows := t.stashesSnapshot()
	if len(rows) == 0 {
		// The column keeps the fact; the main pane carries the action.
		chrome.EmptyPrompt(c, tk, sz, "No stashes", nil)
		return
	}
	t.restoreListScroll(&t.restoreStashesY, &t.stashSc, true)
	ui.Scroll(c).Grow(1).MinHeight(0).TrackScroll(&t.stashSc).Children(func() {
		ui.Column(c).FillWidth().Children(func() {
			for _, s := range rows {
				// The row picks itself for the diff pane; its menu carries the verbs.
				picked := t.pickedStash() == s.Index
				row := ui.ButtonBase(c.Key(fmt.Sprintf("stash %d", s.Index))).
					Height(sz.RowH).FillWidth().Shrink(0).
					Radius(sz.RadiusS).PaddingX(sz.Gap).Gap(sz.Gap).
					AlignItems(ui.Center)
				row.Background(chrome.RowFace(row, picked, tk))
				chrome.RowMark(row, picked, tk, sz)
				row.Children(func() {
					// The reference is data in mono faint, not a verb.
					i18n.Textf(c, "stash@{%d}", s.Index).Font(diffFont).
						FontSize(sz.MonoSize).TextColor(tk.Faint).Shrink(0)
					ui.Text(c, s.Message).FontSize(sz.BodySize).
						TextColor(tk.Ink).Shrink(1).MaxLines(1).
						MinWidth(120)
					// The author yields; the picked patch's header carries it.
					ui.Spacer(c).Grow(1)
					ui.Text(c, shortAgo(s.When)).
						Font(diffFont).FontSize(sz.MonoSize).
						TextColor(tk.Faint).SingleLine().
						Width(sz.TimeCol).TextAlign(ui.End).Shrink(0)
				})
				if row.Clicked() {
					// Lock the write like the reads; the content id keeps the
					// pick across reorders and the session.
					t.mu.Lock()
					t.selStash, t.selStashID = s.Index, s.HashHex
					t.stashFailed = ""
					t.mu.Unlock()
					a.invalidate()
					go t.loadStashDiff(s.Index)
				}
				row.PopoverMenu(func(m *ui.Menu) {
					if m.Item(i18n.T("Apply")).Chosen() {
						go t.stashApplyApply(s.Index, false)
					}
					if m.Item(i18n.T("Pop")).Chosen() {
						go t.stashApplyApply(s.Index, true)
					}
					m.Separator()
					if m.Item(i18n.T("Drop…")).Chosen() {
						a.mu.Lock()
						a.confirmDrop = true
						a.confirmDropName = fmt.Sprintf("stash@{%d}", s.Index)
						a.confirmDropIdx = s.Index
						a.mu.Unlock()
						a.invalidate()
					}
				})
			}
		})
	})
}

// refChips paints a commit's decorations in the History list: branches
// in the text-safe accent, tags in the meta voice. headBranch names the
// checked-out branch, which wears the heavier weight.
func refChips(c *ui.Context, refs []git.Ref, headBranch string, tk theme, sz metrics) {
	refChipsIn(c, refs, tk.AccentText, headBranch, tk, sz)
}

// refChipsIn paints chips in one branch voice (the Graph passes its lane
// color); a tag always takes the meta voice, so it never reads as a
// branch. Each chip is capped at refChipMax so the subject's floor
// survives.
func refChipsIn(c *ui.Context, refs []git.Ref, branchVoice ui.Color, headBranch string, tk theme, sz metrics) {
	for i, ref := range refs {
		if i >= 3 {
			break
		}
		fitted := tabLabelFit(c, ref.Name, sz.BodySize, sz.RefChipMax)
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
		ui.Text(c, fitted).FontSize(sz.BodySize).FontWeight(weight).
			TextColor(color).Shrink(0).MaxLines(1)
	}
}

// graphBody is the lane view: each commit a row with its lane drawing on
// the row's own painter.
func (a *App) graphBody(c *ui.Context, tk theme, sz metrics) {
	t := a.tab()
	commits, g := t.graphSnapshot()
	loaded, _ := t.historyStates()
	if loaded || strings.TrimSpace(t.historyFilter) != "" {
		a.historyFilterRow(c, t, tk, sz)
	}
	if len(commits) == 0 {
		if t.historyFailedNow() {
			// The column keeps the fact; the main pane carries the retry.
			chrome.EmptyPrompt(c, tk, sz, "Could not read the history", nil)
			return
		}
		if strings.TrimSpace(t.historyFilter) != "" {
			note := "No commits match"
			if busy, _ := t.historyPageNow(); busy {
				note = "Searching…"
			}
			chrome.EmptyPrompt(c, tk, sz, note, nil)
			return
		}
		note := "Loading history…"
		if loaded {
			note = "No commits yet"
		}
		chrome.EmptyPrompt(c, tk, sz, note, nil)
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
	// Infinite scroll shares History's pager.
	t.graphList.NearEnd = 4
	t.graphList.EndReached = func(int) { go t.loadHistoryPage() }
	ui.List(c, &t.graphList, len(commits), func(i int) {
		cm := commits[i]

		// graphData pairs the layout walk with the rows.
		if i >= len(g) {
			return
		}
		row := g[i]
		picked := t.selCommit == cm.Hash
		head := tipHash != "" && cm.Hash == tipHash
		// The text half is exactly History's chain; only the lane head differs.
		rowEl := ui.ButtonBase(c.Key("graph " + cm.Hash)).
			Height(sz.RowH).FillWidth().Shrink(0).
			Radius(sz.RadiusS).PaddingX(sz.Gap).Gap(sz.Gap)
		rowEl.Background(chrome.RowFace(rowEl, picked, tk))
		chrome.RowMark(rowEl, picked, tk, sz)
		// Build the zone inside the row so its elements attach to the row.
		rowEl.Children(func() {
			rowEl.Draw(func(p *ui.Painter, r ui.Rect) {
				debugLog("graph row %q subjLen=%d zoneW=%.1f rowRect=%.1f x %.1f",
					cm.Hash[:min(7, len(cm.Hash))], len(cm.Message), zoneW, r.W, r.H)
			})
			zone := ui.Box(c).Width(zoneW).Height(sz.RowH).Shrink(0)
			zone.Draw(func(p *ui.Painter, r ui.Rect) {
				laneX := func(l int) float32 {
					return r.X + 3 + float32(l)*laneStride
				}
				// Skip lanes the capped zone cannot show.
				fits := func(x float32) bool { return x <= r.X+r.W }
				laneFits := func(l int) bool {
					return fits(laneX(l)) && fits(laneX(l)+dotR)
				}
				dotY := r.Y + sz.RowH/2
				// Verticals from inherited lanes.
				for l := 0; l < row.lanes && l < len(row.topHashes); l++ {
					if row.topHashes[l] == "" || !laneFits(l) {
						continue
					}
					x := laneX(l)
					p.StrokePolyline([][2]float32{{x, r.Y}, {x, dotY}}, laneInk, laneColors[l%len(laneColors)])
				}
				// Verticals below; a lane claimed by this row starts at the row's
				// bottom, where the parent arc lands.
				for l := 0; l < row.lanes && l < len(row.afterHashes); l++ {
					if row.afterHashes[l] == "" || !laneFits(l) {
						continue
					}
					carried := l < len(row.topHashes) && row.topHashes[l] != ""
					if !carried && l != row.lane {
						continue
					}
					x := laneX(l)
					p.StrokePolyline([][2]float32{{x, dotY}, {x, r.Y + r.H}}, laneInk, laneColors[l%len(laneColors)])
				}
				// Parent edges: one cubic from the dot to the joined lane, with
				// vertical tangents at both ends.
				dy := r.Y + r.H - dotY
				midY := dotY + dy/2
				for _, k := range row.links {
					if k == row.lane || k < 0 || k >= row.lanes || !laneFits(k) || !laneFits(row.lane) {
						continue
					}
					srcX, dstX := laneX(row.lane), laneX(k)
					p.StrokePath((&ui.Path{}).
						MoveTo(srcX, dotY).
						CubeTo(srcX, midY, dstX, midY, dstX, r.Y+r.H),
						laneInk, laneColors[k%len(laneColors)])
				}
				// The commit dot; the tip's row wears a ring and a punch.
				if laneFits(row.lane) {
					r0 := dotR
					if head {
						r0 = dotR + 2.2
					}
					p.Fill(ui.Rect{X: laneX(row.lane) - r0, Y: dotY - r0,
						W: r0 * 2, H: r0 * 2}, laneColors[row.lane%len(laneColors)], r0)
					if head {
						punch := tk.Surface
						if picked {
							punch = tk.Sunken
						} else if rowEl.Hovered() {
							punch = tk.Sunken2
						}
						p.Fill(ui.Rect{X: laneX(row.lane) - dotR, Y: dotY - dotR,
							W: dotR * 2, H: dotR * 2}, punch, dotR)
					}
				}
			})
			// The HEAD pointer speaks its own small-caps label, as git's
			// decoration does; the checked-out branch then wears the
			// heavier chip weight.
			if head {
				i18n.Text(c, "HEAD").FontSize(sz.CapsSize).FontWeight(600).
					LetterSpacing(0.10 * sz.CapsSize).TextColor(tk.Muted).Shrink(0)
			}
			// The chips speak the lane's color; tags take the meta voice.
			refChipsIn(c, cm.Refs, laneColors[row.lane%len(laneColors)], branch, tk, sz)
			// History's chain minus the hash; the subject floor is 40 so the date
			// cell never clips.
			ui.Text(c, cm.Message).FontSize(sz.BodySize).
				TextColor(tk.Ink).Shrink(1).MaxLines(1).MinWidth(40)
			ui.Spacer(c).Grow(1)
			ui.Text(c, shortAgo(cm.When)).
				Font(diffFont).FontSize(sz.MonoSize).
				TextColor(tk.Faint).SingleLine().
				Width(sz.TimeCol).TextAlign(ui.End).Shrink(0)
		})
		if rowEl.Clicked() {
			t.selCommit = cm.Hash
			// A moved pick closes the opened file pane.
			if t.selCommitFile != "" {
				t.selCommitFile = ""
			}
			// The pick swaps the VCS face in place; no tab opens.
			a.invalidate()
		}
	}).Grow(1).MinHeight(0)
	a.historyFoot(c, t, tk, sz)
}
