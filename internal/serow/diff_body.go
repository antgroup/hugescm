package serow

// diff_body.go seats the unified and split diff bodies and their
// loading skeleton.

import (
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/editor"

	"github.com/antgroup/hugescm/internal/serow/chrome"
	"github.com/antgroup/hugescm/internal/serow/files"
	"github.com/antgroup/hugescm/internal/serow/views"
)

// diffBody switches between skeleton, empty states and the diff.
func (a *App) diffBody(t *workspaceTab, path string, mode diffMode, tk theme, sz metrics) {
	ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill), s.Grow(1), s.MinHeight(0)).Children(func() {
		d := t.diffSnapshot()
		want := mode.key(path)
		key, binary := t.diffMeta()
		switch {
		case key != want:
			if failed := t.diffFailedKey(); failed == want {
				chrome.FlatNote(tk, sz, "The diff failed to load", s.Transparent)
				return
			}
			a.diffSkeleton(tk, sz)
		case binary:
			chrome.FlatNote(tk, sz, "Binary file", s.Transparent)
		case d != nil && d.Truncated:
			chrome.FlatNote(tk, sz, "This file is too large to display as a diff", s.Transparent)
		case d == nil || d.NoDifferences():
			// Identical sides carry nothing to stage.
			chrome.FlatNote(tk, sz, "No differences", s.Transparent)
		default:
			a.diffViewer(t, d, key, tk, sz)
		}
	})
}

// diffTabBody renders a diff tab fed by the tab's pinned identity.
func (a *App) diffTabBody(t *workspaceTab, ft *fileTab, tk theme, sz metrics) {
	// A group tab walks its side's whole set; the side itself never
	// follows, and a file that leaves the set yields to its neighbour.
	if ft.group {
		// The tab rides the same working pane card.
		a.workPane(tk, sz, "file diff pane", func() {
			// The face follows a landing through paneVer, re-aiming and
			// re-reading the snapshot in place instead of remaking the page.
			ui.DynamicOn(t.paneVer.Get, func(int) {
				key, paths, _ := t.groupLand(ft)
				path := diffPathOf(key)
				rows := files.MergeChanges(t.stagedSnapshot(), t.unstagedSnapshot())
				if path != "" {
					a.wantDiff(t, path, ft.diffMode)
				}
				if d := t.diffSnapshot(); d != nil && path != "" {
					ft.diffSeat.Ensure(d, key, a.diffSplit)
					if ft.diffSeat.TakeRefreshed() {
						a.invalidate()
					}
					a.applyDiffOptions(ft.diffSeat.State)
				}
				included := path != "" && hasPath(t.stagedSnapshot(), path)
				a.diffHeader(t, ft, path, included, ft.diffMode, rows, tk, sz)
				if path == "" {
					if len(paths) == 0 {
						chrome.EmptyPrompt(tk, sz, "No changes in this group", nil)
					} else {
						a.diffSkeleton(tk, sz)
					}
					return
				}
				a.diffTabPaneBody(t, ft, path, ft.diffMode, tk, sz)
			})
		})
		return
	}
	path := diffPathOf(ft.path)
	// The tab rides the same working pane card.
	a.workPane(tk, sz, "file diff pane", func() {
		ui.DynamicOn(t.paneVer.Get, func(int) {
			// auto keeps following the row's side; the chip pins a mode,
			// which follows the other side when its own vanished with the
			// status — one look per landing, so a mode pinned after it is
			// the user's as is. Re-run here so a landing re-aims in place.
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
			// The header's change lane reads the tab's viewer state, which
			// the body would otherwise make later in this same run: make it
			// first.
			if d := t.diffSnapshot(); d != nil && path != "" {
				ft.diffSeat.Ensure(d, mode.key(path), a.diffSplit)
				if ft.diffSeat.TakeRefreshed() {
					a.invalidate()
				}
				a.applyDiffOptions(ft.diffSeat.State)
			}
			a.diffHeader(t, ft, path, included, mode, rows, tk, sz)
			a.diffTabPaneBody(t, ft, path, mode, tk, sz)
		})
	})
}

// diffTabPaneBody is diffBody's per-tab shape.
func (a *App) diffTabPaneBody(t *workspaceTab, ft *fileTab, path string, mode diffMode, tk theme, sz metrics) {
	ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill), s.Grow(1), s.MinHeight(0)).Children(func() {
		d := t.diffSnapshot()
		key, binary := t.diffMeta()
		want := mode.key(path)
		switch {
		case key != want:
			if failed := t.diffFailedKey(); failed == want {
				chrome.FlatNote(tk, sz, "The diff failed to load", s.Transparent)
				return
			}
			a.diffSkeleton(tk, sz)
		case binary:
			chrome.FlatNote(tk, sz, "Binary file", s.Transparent)
		case d != nil && d.Truncated:
			chrome.FlatNote(tk, sz, "This file is too large to display as a diff", s.Transparent)
		case d == nil || d.NoDifferences():
			chrome.FlatNote(tk, sz, "No differences", s.Transparent)
		default:
			// The same key landing a new pair refreshes the resident viewer
			// in place; a new key makes a fresh one.
			ft.diffSeat.Ensure(d, key, a.diffSplit)
			if ft.diffSeat.TakeRefreshed() {
				a.invalidate()
			}
			a.applyDiffOptions(ft.diffSeat.State)
			// A group review is read-only: its line gutter has no place to
			// stage from a set that may span dozens of files.
			var onStage func(string, editor.DiffLineRange)
			if !ft.group {
				onStage = func(path string, r editor.DiffLineRange) {
					go a.stageLinesPicked(t, path, r)
				}
			}
			var onSelect func(editor.DiffLineRange)
			if !ft.group {
				onSelect = func(r editor.DiffLineRange) {
					a.noteLineSelection(t, key, &ft.diffSeat, r)
				}
			}
			views.DressDiffState(ft.diffSeat.State, key, d, a.codeTheme(tk), diffFont, sz, onStage, onSelect)
			// The clipped wrapper carries the overview lane.
			views.DiffCanvas(ft.diffSeat.State, tk, sz)
		}
	})
}

// diffSkeleton is the busy pane's body.
func (a *App) diffSkeleton(tk theme, sz metrics) {
	ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill), s.Grow(1), s.Padding(sz.Mid, sz.Pad), s.Gap(sz.XS)).Children(func() {
		for i := range 6 {
			w := float32(0.5 + 0.4*float32((i*37)%11)/10)
			ui.Box().Style(s.Height(sz.MonoLine), s.Width(s.Fill), s.NoShrink(true), s.MaxWidth(s.Percent(
				w*100)), s.Background(tk.Hairline), s.Radius(sz.RadiusS))
		}
	})
}
