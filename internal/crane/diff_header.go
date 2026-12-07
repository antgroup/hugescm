package crane

// diff_header.go draws the diff header: mode/side switch, hunk walker,
// change lane and layout toggle.

import (
	"fmt"
	"strings"

	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/editor"

	"github.com/antgroup/hugescm/internal/crane/chrome"
	"github.com/antgroup/hugescm/internal/crane/git"
	"github.com/antgroup/hugescm/internal/crane/i18n"
	"github.com/antgroup/hugescm/internal/crane/views"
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
func (a *App) diffHeader(c *ui.Context, t *workspaceTab, ft *fileTab, path string, included bool, mode diffMode, rows []git.FileEntry, tk theme, sz metrics) {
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
		if ft != nil && ft.group {
			a.groupDiffHeader(c, t, ft, path, reveal, tk, sz)
			return
		}
		entry := git.FileEntry{Path: path}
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
			Label(i18n.T("Comparison side: ") + i18n.T(mode.label()) + i18n.T("; click to change")).
			Tooltip(i18n.T("Comparison side: click to cycle Worktree, Staged, All"))
		modeBtn.Background(chrome.HoverFace(modeBtn, modeBtn.Hovered(), tk))
		modeBtn.Children(func() {
			i18n.Text(c, mode.label()).FontSize(sz.BodySize).TextColor(tk.Muted)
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
			i18n.Text(c, layoutWord).FontSize(sz.BodySize).TextColor(tk.Muted)
		})
		intentReveal(lay, reveal)
		if lay.Clicked() {
			a.toggleDiffLayout(t)
		}
		// The tallies use the mono value voice.
		if adds > 0 {
			i18n.Textf(c, "+%d", adds).Font(diffFont).FontSize(sz.MonoSize).
				TextColor(tk.Success).Shrink(0)
		}
		if dels > 0 {
			i18n.Textf(c, "−%d", dels).Font(diffFont).FontSize(sz.MonoSize).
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
			i18n.Text(c, verb).FontSize(sz.BodySize).TextColor(tk.Muted)
		})
		intentReveal(sw, reveal)
		if sw.Clicked() {
			action()
		}
	})
	// The header's in-card separator is a drawn hairline.
	ui.Box(c).Height(sz.HairlineW).Shrink(0).FillWidth().Background(tk.Hairline)
}

// groupDiffHeader is the group tab's title row: the current file, its
// place in the set, and the walk between files. The comparison side is
// the tab's identity, so it has no cycle chip and no stage switch.
func (a *App) groupDiffHeader(c *ui.Context, t *workspaceTab, ft *fileTab, path string, reveal bool, tk theme, sz metrics) {
	paths := t.groupDiffPaths(ft.diffMode, ft.groupPrefix)
	idx := -1
	for i, p := range paths {
		if p == path {
			idx = i
			break
		}
	}
	chrome.IconEl(c, "git-compare", sz.Icon, tk.Muted)
	name, dir := path, ""
	if i := strings.LastIndexByte(path, '/'); i >= 0 {
		name, dir = path[i+1:], path[:i]
	}
	if path == "" {
		name = "No changes in this group"
	}
	ui.Text(c, name).FontSize(sz.BodySize).TextColor(tk.Ink).
		FontWeight(600).Shrink(1).MaxLines(1).MinWidth(0)
	if dir != "" {
		ui.Text(c, dir).FontSize(sz.BodySize).TextColor(tk.Muted).
			Shrink(1).MaxLines(1).MinWidth(0)
	}
	// The position chip opens the whole set; the chevrons step it.
	place := ui.ButtonBase(c.Key("group-place")).
		Shrink(0).Radius(sz.RadiusS).Padding(sz.XS, sz.Gap).
		Label(i18n.T("Group file: ") + fmt.Sprint(idx+1) + i18n.T(" of ") + fmt.Sprint(len(paths)))
	place.Background(chrome.HoverFace(place, place.Hovered(), tk))
	place.Children(func() {
		i18n.Textf(c, "%d / %d", max(idx+1, 0), len(paths)).Font(diffFont).
			FontSize(sz.MonoSize).TextColor(tk.Muted)
		chrome.IconEl(c, "chevron-down", sz.Icon, tk.Faint)
	})
	place.PopoverMenuButton(func(m *ui.Menu) {
		for i, p := range paths {
			if m.Item(p).Checked(i == idx).Chosen() {
				ft.path = ft.diffMode.key(p)
				ft.groupIndex = i
				a.invalidate()
			}
		}
	})
	prev := diffGhostButton(c, tk, sz, "group-prev", "Previous file", "chevron-left").
		Disabled(idx <= 0)
	intentReveal(prev, reveal)
	if prev.Clicked() && idx > 0 {
		ft.path = ft.diffMode.key(paths[idx-1])
		ft.groupIndex = idx - 1
		a.invalidate()
	}
	next := diffGhostButton(c, tk, sz, "group-next", "Next file", "chevron-right").
		Disabled(idx < 0 || idx+1 >= len(paths))
	intentReveal(next, reveal)
	if next.Clicked() && idx >= 0 && idx+1 < len(paths) {
		ft.path = ft.diffMode.key(paths[idx+1])
		ft.groupIndex = idx + 1
		a.invalidate()
	}
	ui.Spacer(c).Grow(1)
	if path != "" {
		st := a.diffHeaderState(t, path, ft.diffMode)
		a.diffChangeLane(c, tk, sz, "group-diff", st, reveal)
	}
	layoutWord := "Split"
	if a.diffSplit {
		layoutWord = "Unified"
	}
	lay := ui.ButtonBase(c.Key("group-layout "+layoutWord)).
		Radius(sz.RadiusS).Padding(sz.XS, sz.Gap).Label(layoutWord)
	lay.Background(chrome.HoverFace(lay, lay.Hovered(), tk))
	lay.Children(func() {
		i18n.Text(c, layoutWord).FontSize(sz.BodySize).TextColor(tk.Muted)
	})
	intentReveal(lay, reveal)
	if lay.Clicked() {
		a.toggleDiffLayout(t)
	}
	adds, dels := 0, 0
	if d := t.diffSnapshot(); d != nil && !d.Binary {
		adds, dels = d.Adds, d.Dels
	}
	if adds > 0 {
		i18n.Textf(c, "+%d", adds).Font(diffFont).FontSize(sz.MonoSize).
			TextColor(tk.Success).Shrink(0)
	}
	if dels > 0 {
		i18n.Textf(c, "−%d", dels).Font(diffFont).FontSize(sz.MonoSize).
			TextColor(tk.DeleText).Shrink(0)
	}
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
	i18n.Textf(c, "%d %s", hunks, word).Font(diffFont).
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
