package crane

// diff_body.go seats the unified and split diff bodies and their
// loading skeleton.

import (
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/editor"

	"github.com/antgroup/hugescm/internal/crane/chrome"
	"github.com/antgroup/hugescm/internal/crane/files"
	"github.com/antgroup/hugescm/internal/crane/views"
)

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
	// A group tab walks its side's whole set; the side itself never
	// follows, and a file that leaves the set yields to its neighbour.
	if ft.group {
		key, paths, _ := t.groupLand(ft)
		path := diffPathOf(key)
		rows := files.MergeChanges(t.stagedSnapshot(), t.unstagedSnapshot())
		if path != "" {
			a.wantDiff(t, path, ft.diffMode)
		}
		included := path != "" && hasPath(t.stagedSnapshot(), path)
		// The tab rides the same working pane card.
		a.workPane(c, tk, sz, "file diff pane", func() {
			a.diffHeader(c, t, ft, path, included, ft.diffMode, rows, tk, sz)
			if path == "" {
				if len(paths) == 0 {
					chrome.EmptyPrompt(c, tk, sz, "No changes in this group", nil)
				} else {
					a.diffSkeleton(c, tk, sz)
				}
				return
			}
			a.diffTabPaneBody(c, t, ft, path, ft.diffMode, tk, sz)
		})
		return
	}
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
	rows := files.MergeChanges(staged, unstaged)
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
			// A group review is read-only: its line gutter has no place to
			// stage from a set that may span dozens of files.
			var onStage func(string, editor.DiffLineRange)
			if !ft.group {
				onStage = func(path string, r editor.DiffLineRange) {
					go a.stageLinesPicked(t, path, r)
				}
			}
			views.DressDiffState(ft.diff, key, d, a.codeTheme(c, tk), diffFont, sz, onStage)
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
