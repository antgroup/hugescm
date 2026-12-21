package serow

// filehist.go renders the Files view's file-history lane: the state
// snapshots, the commit detail card and the app-side chrome. The lane's
// list, rows and patch faces live in internal/serow/views.

import (
	"strings"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"github.com/antgroup/hugescm/internal/diff"
	"github.com/antgroup/hugescm/internal/serow/chrome"
	"github.com/antgroup/hugescm/internal/serow/git"
	"github.com/antgroup/hugescm/internal/serow/views"
)

// fileHistListPane renders the lane's commit rows.
func (a *App) fileHistListPane(t *workspaceTab, tk theme, sz metrics) {
	a.wantFileHistory(t)
	t.mu.Lock()
	path, key, sel := t.fileHistPath, t.treeHead+"\x00"+t.fileHistPath, t.fileHistSel
	t.mu.Unlock()
	// A moved file opens its history at the head; the list keeps its
	// place across selection and walk landings.
	listSc := faceScroll(&t.fileHistListSc, &t.fileHistListFor, path)
	// the lane's list rides one resident card; the floor is the window mat
	views.FileHistListPane(views.FileHistParams{
		DisplayPath: a.fileHistDisplayPath(t, path, tk, sz),
		Selected:    sel,
		Scroll:      listSc,
		Margins:     a.fileHistMargins(sz),
		// The lane binds its async walk to this tab's cache: a landed
		// walk resolves before the first read, later ones through the
		// source as the loader posts them, and unmount releases it.
		BindWalk: func(src *ui.AsyncSource[views.FileHistWalk]) func() {
			t.mu.Lock()
			hit, ok := t.fileHistWalkHit(key)
			t.fileHistWalkSrc, t.fileHistWalkSrcKey = src, key
			t.mu.Unlock()
			if ok {
				src.Resolve(hit)
			}
			return func() {
				t.mu.Lock()
				if t.fileHistWalkSrc == src {
					t.fileHistWalkSrc, t.fileHistWalkSrcKey = nil, ""
				}
				t.mu.Unlock()
			}
		},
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
func (a *App) fileHistDisplayPath(t *workspaceTab, path string, tk theme, sz metrics) string {
	c := ui.Current()
	// A width budget read once: the lane remakes on card changes, and a
	// resize re-fits the head on the next one.
	winW := c.Size().Peek().Width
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
func (a *App) fileHistCardPane(t *workspaceTab, tk theme, sz metrics) {
	go t.loadCommitFiles()
	t.ensureHistorySignals()
	// The card's head consumes the frame-local tab-row handoff; capture
	// it before the dynamic body (which builds after this frame's body
	// returns) and hand it over for each in-place rebuild.
	slot := a.tabRowSlot
	if slot != nil {
		a.tabRowSlot = nil
	}
	ui.DynamicOn(t.commitVer.Get, func(int) {
		a.tabRowSlot = slot
		a.fileHistCardPaneBody(t, tk, sz)
		a.tabRowSlot = nil
	})
}

// fileHistCardPaneBody is fileHistCardPane's body, rebuilt in place by
// a commit-detail landing.
func (a *App) fileHistCardPaneBody(t *workspaceTab, tk theme, sz metrics) {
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
		chrome.FlatNote(tk, sz, "No commit selected", tk.Sunken)
		return
	}
	// the pane card books its own edges
	m := a.fileHistMargins(sz)
	cardSc := faceScroll(&t.fileHistCardSc, &t.fileHistCardFor, cm.Hash+"\x00"+path)
	ui.Column().Style(s.Grow(1), s.MinWidth(0), s.MinHeight(0), s.Margin(m[0], m[1], m[2], m[3])).Children(func() {
		ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill), s.Grow(1), s.MinWidth(0), s.MinHeight(0)).
			Children(func() {
				// the stat row opens the lane's narrowed diff in place
				a.commitCardBody(cm, files, path,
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
					}}, cardSc)
			})
	})
}

// fileHistPatchPane renders the watched file's narrowed diff.
func (a *App) fileHistPatchPane(t *workspaceTab, tk theme, sz metrics) {
	a.wantFileHistPatch(t)
	// read key fields under the lock so header and snapshot agree
	path, hash, _ := t.fileHistState()
	d := t.fileHistPatchSnapshot()
	views.FileHistPatchPane(path, hash, views.FileHistParams{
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
		Skeleton: func() {
			a.diffSkeleton(tk, sz)
		},
		MainTabStrip: func() {
			a.mainTabStrip(tk, sz)
		},
		RefChips: func(refs []git.Ref) {
			refChips(refs, branch, tk, sz)
		},
		ChangeLane: func(key string, focused bool) {
			a.diffChangeLane(tk, sz, key, t.diffStateForKey(key), focused)
		},
		DiffViewer: func(d *diff.Pair, key string) {
			a.diffViewer(t, d, key, tk, sz)
		},
	}
}
