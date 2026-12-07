package crane

// filehist.go renders the Files view's file-history lane: the state
// snapshots, the commit detail card and the app-side chrome. The lane's
// list, rows and patch faces live in internal/crane/views.

import (
	"strings"

	"github.com/egoist/mygo/ui"

	"github.com/antgroup/hugescm/internal/crane/chrome"
	"github.com/antgroup/hugescm/internal/crane/git"
	"github.com/antgroup/hugescm/internal/crane/views"
	"github.com/antgroup/hugescm/internal/diff"
)

// fileHistListPane renders the lane's commit rows.
func (a *App) fileHistListPane(c *ui.Context, t *workspaceTab, tk theme, sz metrics) {
	a.wantFileHistory(t)
	t.mu.Lock()
	path, key := t.fileHistPath, t.treeHead+"\x00"+t.fileHistPath
	landed, failed, sel := t.fileHistKey, t.fileHistFailed, t.fileHistSel
	var rows []git.CommitRow
	if landed == key && landed != "" {
		rows = t.fileHistRows
	}
	t.mu.Unlock()
	// the lane's list rides one resident card; the floor is the window mat
	views.FileHistListPane(c, views.FileHistParams{
		DisplayPath: a.fileHistDisplayPath(c, t, path, tk, sz),
		Rows:        rows, Landed: landed != "", Failed: failed, Selected: sel,
		Margins: a.fileHistMargins(sz),
	}, views.FileHistHost{
		BackToReader: func() {
			t.mu.Lock()
			t.fileHistPath, t.fileHistSel, t.fileHistPatchOpen = "", "", false
			t.mu.Unlock()
			a.invalidate()
		},
		SelectHash: func(hash string) {
			t.mu.Lock()
			t.fileHistSel = hash
			t.fileHistPatchOpen = false
			t.mu.Unlock()
			// the selection write opens the lane's card in place
			a.invalidate()
		},
	}, a.fileHistChrome(t, tk, sz), tk, sz)
}

// fileHistDisplayPath fits the lane head's path to the pane's width.
func (a *App) fileHistDisplayPath(c *ui.Context, t *workspaceTab, path string, tk theme, sz metrics) string {
	winW, _ := c.Size()
	listW := sz.List
	if t.sidebarW > 0 {
		listW = t.sidebarW
	}
	avail := winW - sz.Rail - listW - 64 // the card's own paddings
	budget := max(24, int(avail/(sz.MonoSize*0.6)))
	return midPath(path, budget)
}

// fileHistMargins is the lane's floor-seam margin tuple.
func (a *App) fileHistMargins(sz metrics) [4]float32 {
	return a.faceMargins(sz)
}

// fileHistCardPane renders the picked commit's detail card.
func (a *App) fileHistCardPane(c *ui.Context, t *workspaceTab, tk theme, sz metrics) {
	go t.loadCommitFiles()
	path, sel, patchOpen := t.fileHistState()
	var rows []git.CommitRow
	t.mu.Lock()
	rows = append(rows, t.fileHistRows...)
	files, filesFor := t.commitFiles, t.commitFilesLoadedFor
	t.mu.Unlock()
	var cm git.CommitRow
	found := false
	for _, r := range rows {
		if r.Hash == sel || strings.HasPrefix(r.Hash, sel) {
			cm, found = r, true
			break
		}
	}
	if filesFor != sel {
		files = nil // a stale rows half (selection outpaced the loader)
	}
	// un-picked shows an empty note; picked rides the shared commit card
	if !found {
		chrome.FlatNote(c, "No commit selected", tk.Sunken, tk, sz)
		return
	}
	// the pane card books its own edges
	m := a.fileHistMargins(sz)
	ui.Column(c).Grow(1).MinWidth(0).MinHeight(0).
		Margin(m[0], m[1], m[2], m[3]).Children(func() {
		ui.Column(c).Fill().Grow(1).MinWidth(0).MinHeight(0).
			Children(func() {
				// the stat row opens the lane's narrowed diff in place
				a.commitCardBody(c, cm, files, path,
					func() string {
						if patchOpen {
							return path
						}
						return ""
					}(),
					func(p string) {
						t.mu.Lock()
						t.fileHistPatchOpen = true
						t.mu.Unlock()
						a.invalidate()
					}, tk, sz, &cardBack{label: "Back to the commit list", fn: func() {
						t.mu.Lock()
						t.fileHistSel, t.fileHistPatchOpen = "", false
						t.mu.Unlock()
						a.invalidate()
					}})
			})
	})
}

// fileHistPatchPane renders the watched file's narrowed diff.
func (a *App) fileHistPatchPane(c *ui.Context, t *workspaceTab, tk theme, sz metrics) {
	a.wantFileHistPatch(t)
	// read key fields under the lock so header and snapshot agree
	path, hash, _ := t.fileHistState()
	d := t.fileHistPatchSnapshot()
	views.FileHistPatchPane(c, path, hash, views.FileHistParams{
		Patch:   d,
		Margins: a.fileHistMargins(sz),
	}, views.FileHistHost{
		BackToCard: func() {
			t.mu.Lock()
			t.fileHistPatchOpen = false
			t.mu.Unlock()
			a.invalidate()
		},
	}, a.fileHistChrome(t, tk, sz), tk, sz)
}

// fileHistChrome is the lane's app-side card chrome.
func (a *App) fileHistChrome(t *workspaceTab, tk theme, sz metrics) views.FileHistChrome {
	// The checked-out branch wears the heavier chip weight; read it once
	// for the whole lane.
	branch := t.branchName()
	return views.FileHistChrome{
		MonoFont: diffFont,
		Skeleton: func(c *ui.Context) {
			a.diffSkeleton(c, tk, sz)
		},
		MainTabStrip: func(c *ui.Context) {
			a.mainTabStrip(c, tk, sz)
		},
		RefChips: func(c *ui.Context, refs []git.Ref) {
			refChips(c, refs, branch, tk, sz)
		},
		ChangeLane: func(c *ui.Context, key string, focused bool) {
			a.diffChangeLane(c, tk, sz, key, t.diffStateForKey(key), focused)
		},
		DiffViewer: func(c *ui.Context, d *diff.Pair, key string) {
			a.diffViewer(c, t, d, key, tk, sz)
		},
	}
}
