package serow

// diff_header.go draws the diff header: mode/side switch, hunk walker,
// change lane and layout toggle.

import (
	"fmt"
	"strings"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/editor"

	"github.com/antgroup/hugescm/internal/serow/chrome"
	"github.com/antgroup/hugescm/internal/serow/git"
	"github.com/antgroup/hugescm/internal/serow/i18n"
	"github.com/antgroup/hugescm/internal/serow/views"
)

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
func (a *App) diffHeader(t *workspaceTab, ft *fileTab, path string, included bool, mode diffMode, rows []git.FileEntry, tk theme, sz metrics) {
	// A narrow window leaves the header's words no room beside its
	// controls: the comparison side keeps its icon and its accessible
	// label, and the file name shrinks as the rest holds their seats.
	// The label is bound below, so a resize re-fits without a rebuild.
	c := ui.Current()
	name, dir := path, ""
	if i := strings.LastIndexByte(path, '/'); i >= 0 {
		name, dir = path[i+1:], path[:i]
	}
	adds, dels := 0, 0
	if d := t.diffSnapshot(); d != nil && !d.Binary {
		adds, dels = d.Adds, d.Dels
	}
	hdr := ui.Row().Style(s.NoShrink(true), s.Width(s.Fill), s.Height(sz.RowH+2*sz.Gap), s.Align(s.Center), s.Padding(0, sz.Pad, 0, sz.Pad), s.Gap(sz.Gap))
	// Secondary header verbs reveal on hover or focus.
	reveal := true
	hdr.Children(func() {
		if ft != nil && ft.group {
			a.groupDiffHeader(t, ft, path, reveal, tk, sz)
			return
		}
		entry := git.FileEntry{Path: path}
		for _, f := range rows {
			if f.Path == path {
				entry = f
				break
			}
		}
		views.MarkTile(entry, tk, sz)
		ui.Text(name).Style(s.FontSize(sz.BodySize), s.TextColor(tk.Ink), s.FontWeight(600), s.Shrink(1), s.MaxLines(1), s.MinWidth(0))
		if dir != "" {
			ui.Text(dir).Style(s.FontSize(sz.BodySize), s.TextColor(tk.Muted), s.Shrink(1), s.MaxLines(1), s.MinWidth(0))
		}
		ui.Spacer().Style(s.Grow(1))
		// The comparison side cycles in place: the header is too narrow
		// for three chips beside the change lane and the stage switch.
		modeBtn := ui.ButtonBase().Key("diff-mode").
			Style(s.Radius(sz.RadiusS), s.Padding(sz.XS, sz.Gap)).
			Label(i18n.T("Comparison side: ") + i18n.T(mode.label()) + i18n.T("; click to change")).
			Tooltip(i18n.T("Comparison side: click to cycle Worktree, Staged, All"))
		modeBtn.Style(chrome.HoverFace(tk))
		modeBtn.Children(func() {
			ui.Show(func() bool { return c.Size().Get().Width >= 1000 }, func() {
				i18n.Text(mode.label()).Style(s.FontSize(sz.BodySize), s.TextColor(tk.Muted))
			})
			chrome.IconEl("arrow-reload-horizontal", sz.Icon, tk.Faint)
		})
		modeBtn.OnClick(func() {
			a.setDiffMode(ft, t, path, nextDiffMode(mode))
		})
		// The change lane sits left of the tallies.
		st := a.diffHeaderState(t, path, mode)
		a.diffChangeLane(tk, sz, "diff", st, reveal)
		layoutWord := "Split"
		if a.diffSplit {
			layoutWord = "Unified"
		}
		lay := ui.ButtonBase().Key("diff-layout "+layoutWord).
			Style(s.Radius(sz.RadiusS), s.Padding(sz.XS, sz.Gap)).Label(layoutWord)
		lay.Style(chrome.HoverFace(tk))
		lay.Children(func() {
			i18n.Text(layoutWord).Style(s.FontSize(sz.BodySize), s.TextColor(tk.Muted))
		})
		chrome.IntentReveal(lay, reveal)
		lay.OnClick(func() {
			a.toggleDiffLayout(t)
		})
		// The review-options menu yields on narrow headers so the stage
		// switch always keeps its seat.
		ui.Show(func() bool { return c.Size().Get().Width >= 900 }, func() {
			a.diffOptionsButton(t, st, tk, sz)
		})
		// Line discard rides the worktree side alone: staged/all views
		// are unstage-first, and group/commit views are read-only.
		if mode == diffWorktree && (ft == nil || !ft.group) {
			a.discardLinesAction(t, ft, path, st, reveal, tk, sz)
		}
		// The tallies use the mono value voice.
		if adds > 0 {
			i18n.Textf("+%d", adds).Style(s.Font(diffFont), s.FontSize(sz.MonoSize), s.TextColor(tk.Success), s.NoShrink(true))
		}
		if dels > 0 {
			i18n.Textf("−%d", dels).Style(s.Font(diffFont), s.FontSize(sz.MonoSize), s.TextColor(tk.DeleText), s.NoShrink(true))
		}
		// The switch is a word: no staging-honest icon exists.
		verb := "Stage file"
		action := func() { go t.stageFile(path) }
		if included {
			verb, action = "Unstage file", func() { go t.unstageFile(path, entry.Orig) }
		}
		// The key includes the verb so staged and worktree tabs never collide.
		sw := ui.ButtonBase().Key("diff-switch "+verb+path).
			Style(s.Radius(sz.RadiusS), s.Padding(sz.XS, sz.Gap)).Label(verb)
		sw.Style(chrome.HoverFace(tk))
		sw.Children(func() {
			i18n.Text(verb).Style(s.FontSize(sz.BodySize), s.TextColor(tk.Muted))
		})
		chrome.IntentReveal(sw, reveal)
		sw.OnClick(func() {
			action()
		})
	})
	// The header's in-card separator is a drawn hairline.
	ui.Box().Style(s.Height(sz.HairlineW), s.NoShrink(true), s.Width(s.Fill), s.Background(tk.Hairline))
}

// groupDiffHeader is the group tab's title row: the current file, its
// place in the set, and the walk between files. The comparison side is
// the tab's identity, so it has no cycle chip and no stage switch.
func (a *App) groupDiffHeader(t *workspaceTab, ft *fileTab, path string, reveal bool, tk theme, sz metrics) {
	paths := t.groupDiffPaths(ft.diffMode, ft.groupPrefix)
	idx := -1
	for i, p := range paths {
		if p == path {
			idx = i
			break
		}
	}
	chrome.IconEl("git-compare", sz.Icon, tk.Muted)
	name, dir := path, ""
	if i := strings.LastIndexByte(path, '/'); i >= 0 {
		name, dir = path[i+1:], path[:i]
	}
	if path == "" {
		name = "No changes in this group"
	}
	ui.Text(name).Style(s.FontSize(sz.BodySize), s.TextColor(tk.Ink), s.FontWeight(600), s.Shrink(1), s.MaxLines(1), s.MinWidth(0))
	if dir != "" {
		ui.Text(dir).Style(s.FontSize(sz.BodySize), s.TextColor(tk.Muted), s.Shrink(1), s.MaxLines(1), s.MinWidth(0))
	}
	// The position chip opens the whole set; the chevrons step it.
	place := ui.ButtonBase().Key("group-place").
		Style(s.NoShrink(true), s.Radius(sz.RadiusS), s.Padding(sz.XS, sz.Gap)).
		Label(i18n.T("Group file: ") + fmt.Sprint(idx+1) + i18n.T(" of ") + fmt.Sprint(len(paths)))
	place.Style(chrome.HoverFace(tk))
	place.Children(func() {
		i18n.Textf("%d / %d", max(idx+1, 0), len(paths)).Style(s.Font(diffFont), s.FontSize(sz.MonoSize), s.TextColor(tk.Muted))
		chrome.IconEl("chevron-down", sz.Icon, tk.Faint)
	})
	place.PopoverMenuButton(func(m *ui.Menu) {
		for i, p := range paths {
			m.Item(p).Checked(i == idx).OnClick(func() {
				ft.path = ft.diffMode.key(p)
				ft.groupIndex = i
				a.invalidate()
			})
		}
	})
	prev := diffGhostButton(tk, sz, "group-prev", "Previous file", "chevron-left").
		Disabled(idx <= 0)
	chrome.IntentReveal(prev, reveal)
	if idx > 0 {
		prev.OnClick(func() {
			ft.path = ft.diffMode.key(paths[idx-1])
			ft.groupIndex = idx - 1
			a.invalidate()
		})
	}
	next := diffGhostButton(tk, sz, "group-next", "Next file", "chevron-right").
		Disabled(idx < 0 || idx+1 >= len(paths))
	chrome.IntentReveal(next, reveal)
	if idx >= 0 && idx+1 < len(paths) {
		next.OnClick(func() {
			ft.path = ft.diffMode.key(paths[idx+1])
			ft.groupIndex = idx + 1
			a.invalidate()
		})
	}
	ui.Spacer().Style(s.Grow(1))
	if path != "" {
		st := a.diffHeaderState(t, path, ft.diffMode)
		a.diffChangeLane(tk, sz, "group-diff", st, reveal)
	}
	layoutWord := "Split"
	if a.diffSplit {
		layoutWord = "Unified"
	}
	lay := ui.ButtonBase().Key("group-layout "+layoutWord).
		Style(s.Radius(sz.RadiusS), s.Padding(sz.XS, sz.Gap)).Label(layoutWord)
	lay.Style(chrome.HoverFace(tk))
	lay.Children(func() {
		i18n.Text(layoutWord).Style(s.FontSize(sz.BodySize), s.TextColor(tk.Muted))
	})
	chrome.IntentReveal(lay, reveal)
	lay.OnClick(func() {
		a.toggleDiffLayout(t)
	})
	ui.Show(func() bool { return ui.Current().Size().Get().Width >= 900 }, func() {
		a.diffOptionsButton(t, a.diffHeaderState(t, path, ft.diffMode), tk, sz)
	})
	adds, dels := 0, 0
	if d := t.diffSnapshot(); d != nil && !d.Binary {
		adds, dels = d.Adds, d.Dels
	}
	if adds > 0 {
		i18n.Textf("+%d", adds).Style(s.Font(diffFont), s.FontSize(sz.MonoSize), s.TextColor(tk.Success), s.NoShrink(true))
	}
	if dels > 0 {
		i18n.Textf("−%d", dels).Style(s.Font(diffFont), s.FontSize(sz.MonoSize), s.TextColor(tk.DeleText), s.NoShrink(true))
	}
}

// diffHeaderState resolves the viewer the header's controls act on.
func (a *App) diffHeaderState(t *workspaceTab, path string, mode diffMode) *editor.DiffState {
	if t == nil {
		return nil
	}
	if ft := t.activeFileTab(); ft != nil && ft.kind == fileDiff {
		if ft.diffSeat.State != nil && ft.diffSeat.Pair == t.diffSnapshot() {
			return ft.diffSeat.State
		}
		return nil
	}
	if t.diffSeat.Key == mode.key(path) && t.diffSeat.State != nil {
		if d := t.diffSnapshot(); d != nil && t.diffSeat.Pair == d {
			return t.diffSeat.State
		}
	}
	return nil
}

// fallbackDiffMode resolves the Changes surface's mode: auto follows the
// row's side, a new selection forgets the previous explicit choice, and a
// pinned side that vanished with the status follows the surviving one —
// one look per landing.
func (t *workspaceTab) fallbackDiffMode(path string, staged, unstaged []git.FileEntry) diffMode {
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
func (a *App) diffChangeLane(tk theme, sz metrics, key string, st *editor.DiffState, reveal bool) {
	if st == nil {
		return
	}
	hunks := len(ui.Untrack(st.Hunks))
	if hunks == 0 {
		return
	}
	word := "changes"
	if hunks == 1 {
		word = "change"
	}
	i18n.Textf("%d %s", hunks, word).Style(s.Font(diffFont), s.FontSize(sz.MonoSize), s.TextColor(tk.Muted), s.NoShrink(true))
	prev := diffGhostButton(tk, sz, key+"-prev-change",
		"Previous change", "chevron-up")
	chrome.IntentReveal(prev, reveal)
	prev.OnClick(func() {
		a.walkDiffHunk(st, hunks, -1)
	})
	next := diffGhostButton(tk, sz, key+"-next-change",
		"Next change", "chevron-down")
	chrome.IntentReveal(next, reveal)
	next.OnClick(func() {
		a.walkDiffHunk(st, hunks, 1)
	})
}

// diffStateForKey returns the fallback viewer only while it holds the
// key.
func (t *workspaceTab) diffStateForKey(key string) *editor.DiffState {
	if t == nil || t.diffSeat.Key != key {
		return nil
	}
	return t.diffSeat.State
}

// applyDiffOptions copies the session's review options onto one viewer.
func (a *App) applyDiffOptions(st *editor.DiffState) {
	if st != nil {
		st.IgnoreWhitespace = a.diffIgnoreWhitespace
	}
}

// diffOptionsButton opens the diff review options: whitespace-insensitive
// comparison and the expand/collapse unchanged toggle.
func (a *App) diffOptionsButton(t *workspaceTab, st *editor.DiffState, tk theme, sz metrics) ui.Element {
	btn := ui.ButtonBase().Key("diff-options").
		Style(s.Width(sz.HeadBtn), s.Height(sz.HeadBtn), s.NoShrink(true), s.Align(s.Center), s.Justify(s.Center), s.Radius(sz.RadiusS)).
		Label(i18n.T("Diff options"))
	btn.Style(chrome.HoverFace(tk))
	btn.Children(func() { chrome.IconEl("arrow-up-down", sz.Icon, tk.Muted) })
	btn.PopoverMenuButton(func(m *ui.Menu) {
		m.Item(i18n.T("Ignore whitespace")).Checked(a.diffIgnoreWhitespace).OnClick(func() {
			a.setDiffIgnoreWhitespace(!a.diffIgnoreWhitespace)
		})
		m.Separator()
		expanded := st != nil && ui.Untrack(st.Expanded)
		if expanded {
			m.Item(i18n.T("Collapse unchanged")).OnClick(func() {
				if st != nil {
					st.CollapseAll()
					a.invalidate()
				}
			})
		} else {
			m.Item(i18n.T("Expand unchanged")).OnClick(func() {
				if st != nil {
					st.ExpandAll()
					a.invalidate()
				}
			})
		}
	})
	return btn
}

// setDiffIgnoreWhitespace flips the whitespace review option and updates
// every live viewer of the active tab.
func (a *App) setDiffIgnoreWhitespace(on bool) {
	a.diffIgnoreWhitespace = on
	if t := a.tab(); t != nil {
		a.applyDiffOptions(t.diffSeat.State)
		if ft := t.activeFileTab(); ft != nil && (ft.kind == fileDiff || ft.kind == fileCompare) {
			a.applyDiffOptions(ft.diffSeat.State)
		}
	}
	a.invalidate()
}

// diffGhostButton is the header's 22px ghost chevron.
func diffGhostButton(tk theme, sz metrics, key, label, iconName string) ui.Element {
	b := ui.ButtonBase().Key(key).Style(s.Width(sz.HeadBtn), s.Height(sz.HeadBtn), s.NoShrink(true), s.Align(s.Center), s.Justify(s.Center), s.Radius(sz.RadiusS), s.HitSlop(4)).Label(label)
	b.Style(chrome.HoverFace(tk))
	b.Children(func() { chrome.IconEl(iconName, sz.Icon, tk.Muted) })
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
		if t.diffSeat.State != nil {
			t.diffSeat.State.Layout = layout
		}
		if ft := t.activeFileTab(); ft != nil && (ft.kind == fileDiff || ft.kind == fileCompare) && ft.diffSeat.State != nil {
			ft.diffSeat.State.Layout = layout
		}
	}
	a.invalidate()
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
