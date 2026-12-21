package serow

// compare.go paints the reference comparison tab: the changed-file list
// and the picked file's read-only diff face.

import (
	"strings"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/editor"

	"github.com/antgroup/hugescm/internal/diff"
	"github.com/antgroup/hugescm/internal/serow/chrome"
	"github.com/antgroup/hugescm/internal/serow/git"
	"github.com/antgroup/hugescm/internal/serow/i18n"
	"github.com/antgroup/hugescm/internal/serow/views"
)

// compareView is one frame's snapshot of the comparison state, read
// under workspaceTab.mu.
type compareView struct {
	base, head           string
	baseLabel, headLabel string
	key                  string
	files                []git.CompareFile
	filesLoaded          bool
	filesFailed          bool
	sel                  string
	patch                *diff.Pair
	patchKey             string
	patchFailedKey       string
	patchLoaded          bool
	patchFailed          bool
}

// compareDiffKey names one picked file's viewer state; the "C:" prefix
// yields the path to the language lookup.
func compareDiffKey(path string) string { return "C:" + path }

// compareView snapshots the comparison state for one frame.
func (t *workspaceTab) compareView() compareView {
	t.mu.Lock()
	defer t.mu.Unlock()
	key := compareCacheKey(t.cmpBase, t.cmpHead)
	return compareView{
		base: t.cmpBase, head: t.cmpHead,
		baseLabel: t.cmpBaseLabel, headLabel: t.cmpHeadLabel,
		key:            key,
		files:          append([]git.CompareFile(nil), t.cmpFiles...),
		filesLoaded:    t.cmpFilesKey == key,
		filesFailed:    t.cmpFilesFailed,
		sel:            t.cmpSel,
		patch:          t.cmpPatch,
		patchKey:       t.cmpPatchKey,
		patchFailedKey: t.cmpPatchFailed,
	}
}

// compareTabBody renders the compare tab: the file list until a row is
// picked, then that file's diff.
func (a *App) compareTabBody(t *workspaceTab, ft *fileTab, tk theme, sz metrics) {
	go t.loadCompareFiles()
	v := t.compareView()
	wantPatchKey := comparePatchCacheKey(v.base, v.head, v.sel)
	v.patchLoaded = v.patchKey == wantPatchKey && v.patch != nil
	v.patchFailed = !v.patchLoaded && v.sel != "" && v.patchFailedKey == wantPatchKey
	if v.sel != "" {
		go t.loadComparePatch()
		if v.patchLoaded {
			diffKey := compareDiffKey(v.sel)
			ft.diffSeat.Ensure(v.patch, diffKey, a.diffSplit)
			if ft.diffSeat.TakeRefreshed() {
				a.invalidate()
			}
			a.applyDiffOptions(ft.diffSeat.State)
		}
	}
	paneName := "compare pane"
	if v.sel != "" {
		paneName = "compare diff pane"
	}
	a.workPane(tk, sz, paneName, func() {
		if v.sel == "" {
			a.compareListFace(t, v, tk, sz)
			return
		}
		a.compareDiffFace(t, ft, v, tk, sz)
	})
}

// compareListFace is the changed-file list with its summary.
func (a *App) compareListFace(t *workspaceTab, v compareView, tk theme, sz metrics) {
	chrome.CardHead(tk, sz, diffFont, "Compare", v.baseLabel+" ← "+v.headLabel, nil)
	if !v.filesLoaded {
		if v.filesFailed {
			chrome.RetryPrompt(tk, sz, "Could not compare these revisions", "compare-retry", func() {
				t.retryCompare()
			})
			return
		}
		a.diffSkeleton(tk, sz)
		return
	}
	if len(v.files) == 0 {
		chrome.EmptyPrompt(tk, sz, "No differences", nil)
		return
	}
	a.compareSummary(v.files, tk, sz)
	sc := faceScroll(&t.cmpSc, &t.cmpScFor, v.key)
	files := v.files
	lst := ui.List(func() []git.CompareFile { return files },
		func(f git.CompareFile) string { return f.Path },
		func(f git.CompareFile, _ ui.ListRow) {
			a.compareFileRow(t, f, tk, sz)
		})
	lst.RowHeight(sz.RowH).KeepOffset(true).TrackScroll(sc).Style(s.Grow(1), s.MinHeight(0))
}

// compareSummary prints the changed-file count and line totals.
func (a *App) compareSummary(rows []git.CompareFile, tk theme, sz metrics) {
	adds, dels := 0, 0
	for _, f := range rows {
		adds, dels = adds+f.Adds, dels+f.Dels
	}
	ui.Row().Style(s.NoShrink(true), s.Width(s.Fill), s.Padding(sz.Gap, sz.Pad, sz.XS, sz.Pad), s.Gap(sz.Gap), s.Align(s.Center)).Children(func() {
		i18n.Textf("%d file%s changed", len(rows), pluralSuffix(len(rows))).Style(s.FontSize(sz.BodySize), s.TextColor(tk.Muted), s.NoShrink(true))
		if adds > 0 {
			i18n.Textf("+%d", adds).Style(s.Font(diffFont), s.FontSize(sz.MonoSize), s.TextColor(tk.Success), s.NoShrink(true))
		}
		if dels > 0 {
			i18n.Textf("−%d", dels).Style(s.Font(diffFont), s.FontSize(sz.MonoSize), s.TextColor(tk.DeleText), s.NoShrink(true))
		}
	})
}

// compareFileRow draws one changed file: mark, rename source, path and
// counts; a click opens its diff.
func (a *App) compareFileRow(t *workspaceTab, f git.CompareFile, tk theme, sz metrics) {
	row := ui.ButtonBase().Key("compare-file "+f.Path).
		Style(s.Height(sz.RowH), s.Width(s.Fill), s.NoShrink(true), s.Radius(sz.RadiusS), s.Padding(0, sz.Gap, 0, sz.Gap), s.Gap(sz.Gap), s.Align(s.Center))
	row.Style(chrome.RowFace(tk, false))
	row.Children(func() {
		views.MarkTile(git.FileEntry{Path: f.Path, Marks: f.Mark}, tk, sz)
		if f.Old != "" {
			i18n.Textf("%s →", f.Old).Style(s.FontSize(sz.BodySize), s.TextColor(tk.Faint), s.Shrink(1), s.MaxLines(1), s.MinWidth(0))
		}
		ui.Text(f.Path).Style(s.Font(diffFont), s.FontSize(sz.MonoSize), s.TextColor(tk.Ink), s.Shrink(1), s.MaxLines(1), s.MinWidth(40))
		ui.Spacer().Style(s.Grow(1))
		if f.Adds > 0 {
			i18n.Textf("+%d", f.Adds).Style(s.Font(diffFont), s.FontSize(sz.MonoSize), s.TextColor(tk.Success), s.NoShrink(true))
		}
		if f.Dels > 0 {
			i18n.Textf("−%d", f.Dels).Style(s.Font(diffFont), s.FontSize(sz.MonoSize), s.TextColor(tk.DeleText), s.NoShrink(true))
		}
	})
	row.OnClick(func() {
		t.selectCompareFile(f.Path)
		a.invalidate()
	})
}

// compareDiffFace is the picked file's read-only diff card.
func (a *App) compareDiffFace(t *workspaceTab, ft *fileTab, v compareView, tk theme, sz metrics) {
	idx := -1
	var row git.CompareFile
	for i, f := range v.files {
		if f.Path == v.sel {
			idx, row = i, f
			break
		}
	}
	if idx < 0 {
		row = git.CompareFile{Path: v.sel}
	}
	diffKey := compareDiffKey(v.sel)
	a.compareDiffHeader(t, ft, v, row, idx, diffKey, tk, sz)
	ui.Box().Style(s.Height(sz.HairlineW), s.NoShrink(true), s.Width(s.Fill), s.Background(tk.Hairline))
	ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill), s.Grow(1), s.MinHeight(0)).Children(func() {
		switch {
		case v.patchFailed:
			chrome.FlatNote(tk, sz, "The diff failed to load", s.Transparent)
		case !v.patchLoaded:
			a.diffSkeleton(tk, sz)
		case v.patch.Truncated:
			chrome.FlatNote(tk, sz, "This file is too large to display as a diff", s.Transparent)
		case v.patch.Binary:
			chrome.FlatNote(tk, sz, "Binary file", s.Transparent)
		case v.patch.NoDifferences():
			chrome.FlatNote(tk, sz, "No differences", s.Transparent)
		default:
			views.DressDiffState(ft.diffSeat.State, diffKey, v.patch, a.codeTheme(tk), diffFont, sz, nil, nil)
			views.DiffCanvas(ft.diffSeat.State, tk, sz)
		}
	})
}

// compareDiffHeader is the diff face's title row: back to the list, the
// picked file, its position in the set, change lane, layout and counts.
func (a *App) compareDiffHeader(t *workspaceTab, ft *fileTab, v compareView, row git.CompareFile, idx int, diffKey string, tk theme, sz metrics) {
	reveal := true
	hdr := ui.Row().Style(s.NoShrink(true), s.Width(s.Fill), s.Height(sz.RowH+2*sz.Gap), s.Align(s.Center), s.Padding(0, sz.Pad, 0, sz.Pad), s.Gap(sz.Gap))
	hdr.Children(func() {
		back := ui.ButtonBase().Key("compare-back").
			Style(s.Width(sz.HeadBtn), s.Height(sz.HeadBtn), s.NoShrink(true), s.Align(s.Center), s.Justify(s.Center), s.Radius(sz.RadiusS)).
			Label(i18n.T("Back to comparison"))
		back.Style(chrome.HoverFace(tk))
		back.Children(func() { chrome.IconEl("chevron-left", sz.Icon, tk.Muted) })
		back.OnClick(func() {
			t.selectCompareFile("")
			a.invalidate()
		})
		chrome.IconEl("git-compare", sz.Icon, tk.Muted)
		if row.Mark != "" {
			views.MarkTile(git.FileEntry{Path: row.Path, Marks: row.Mark}, tk, sz)
		}
		a.compareDiffTitle(row, tk, sz)
		ui.Spacer().Style(s.Grow(1))
		if len(v.files) > 0 && idx >= 0 {
			a.compareFileNav(t, v, idx, reveal, tk, sz)
		}
		var st *editor.DiffState
		if v.patchLoaded && ft.diffSeat.Key == diffKey {
			st = ft.diffSeat.State
			a.diffChangeLane(tk, sz, "compare-diff", st, reveal)
		}
		a.compareDiffControls(t, st, v, reveal, tk, sz)
	})
}

// compareDiffTitle prints the picked file's rename source, name and
// directory.
func (a *App) compareDiffTitle(row git.CompareFile, tk theme, sz metrics) {
	if row.Old != "" {
		i18n.Textf("%s →", row.Old).Style(s.FontSize(sz.BodySize), s.TextColor(tk.Faint), s.Shrink(1), s.MaxLines(1), s.MinWidth(0))
	}
	name, dir := row.Path, ""
	if i := strings.LastIndexByte(row.Path, '/'); i >= 0 {
		name, dir = row.Path[i+1:], row.Path[:i]
	}
	ui.Text(name).Style(s.FontSize(sz.BodySize), s.TextColor(tk.Ink), s.FontWeight(600), s.Shrink(1), s.MaxLines(1), s.MinWidth(0))
	if dir != "" {
		ui.Text(dir).Style(s.FontSize(sz.BodySize), s.TextColor(tk.Muted), s.Shrink(1), s.MaxLines(1), s.MinWidth(0))
	}
}

// compareFileNav is the position readout and the previous/next file
// chevrons.
func (a *App) compareFileNav(t *workspaceTab, v compareView, idx int, reveal bool, tk theme, sz metrics) {
	i18n.Textf("%d / %d", idx+1, len(v.files)).Style(s.Font(diffFont), s.FontSize(sz.MonoSize), s.TextColor(tk.Muted), s.NoShrink(true))
	prev := diffGhostButton(tk, sz, "compare-prev-file", "Previous file", "chevron-left").Disabled(idx <= 0)
	chrome.IntentReveal(prev, reveal)
	if idx > 0 {
		prev.OnClick(func() {
			t.selectCompareFile(v.files[idx-1].Path)
			a.invalidate()
		})
	}
	next := diffGhostButton(tk, sz, "compare-next-file", "Next file", "chevron-right").Disabled(idx+1 >= len(v.files))
	chrome.IntentReveal(next, reveal)
	if idx+1 < len(v.files) {
		next.OnClick(func() {
			t.selectCompareFile(v.files[idx+1].Path)
			a.invalidate()
		})
	}
}

// compareDiffControls is the layout toggle, options button and total
// tallies.
func (a *App) compareDiffControls(t *workspaceTab, st *editor.DiffState, v compareView, reveal bool, tk theme, sz metrics) {
	layoutWord := "Split"
	if a.diffSplit {
		layoutWord = "Unified"
	}
	lay := ui.ButtonBase().Key("compare-layout "+layoutWord).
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
		a.diffOptionsButton(t, st, tk, sz)
	})
	adds, dels := 0, 0
	if v.patchLoaded && v.patch != nil && !v.patch.Binary {
		adds, dels = v.patch.Adds, v.patch.Dels
	}
	if adds > 0 {
		i18n.Textf("+%d", adds).Style(s.Font(diffFont), s.FontSize(sz.MonoSize), s.TextColor(tk.Success), s.NoShrink(true))
	}
	if dels > 0 {
		i18n.Textf("−%d", dels).Style(s.Font(diffFont), s.FontSize(sz.MonoSize), s.TextColor(tk.DeleText), s.NoShrink(true))
	}
}
