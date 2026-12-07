package crane

// filestree.go — the Files view's tree column: the lazy listings and the
// flatten walk live here; the row anatomy and empty voices live in
// internal/crane/views.

import (
	"github.com/egoist/mygo/ui"

	"github.com/antgroup/hugescm/internal/crane/git"
	"github.com/antgroup/hugescm/internal/crane/views"
	"github.com/antgroup/hugescm/internal/tree"
)

// ---- the Files view's tree column ----

// filesRow is one flattened tree row (the view package's shape).
type filesRow = views.TreeRow

// filesBody renders the working tree, one listing per open directory
// served from the shared worktree index.
func (a *App) filesBody(c *ui.Context, tk theme, sz metrics) {
	t := a.tab()
	a.wantTreeDir(t, "")
	rows, loaded, busy, _ := t.treeListing("")
	marks := newTreeMarks(t.treeStatusSnapshots())
	var flat []filesRow
	if !busy && (!loaded || len(rows) > 0) {
		t.flattenTree("", rows, 0, &flat)
		for i := range flat {
			marks.mark(&flat[i])
		}
		t.treeOrder = t.treeOrder[:0]
		for _, r := range flat {
			t.treeOrder = append(t.treeOrder, treeCursorRow{Path: r.Path, Dir: r.Dir})
		}
		if t.treeCursor != "" && !t.treeOrderHas(t.treeCursor) {
			t.treeCursor = "" // the row left the tree (closed, renamed, gone)
		}
		t.pruneFilesChoice()
		// Every open directory earns its listing; wantTreeDir caches answers.
		for _, r := range flat {
			if r.Dir && t.treeIsOpen(r.Path) {
				a.wantTreeDir(t, r.Path)
			}
		}
		t.restoreFilesScroll(sz, loaded)
	}
	views.TreeBody(c, flat, loaded, busy, &t.treeList, a.filesTreeHost(t), a.filesTreeChrome(tk, sz), tk, sz)
}

// restoreFilesScroll applies the session's saved offset once, as a row.
func (t *workspaceTab) restoreFilesScroll(sz metrics, ready bool) {
	if !ready || t.restoreFilesY < 0 {
		return
	}
	if row := int(t.restoreFilesY / sz.RowH); row > 0 {
		t.treeList.ScrollTo(row, ui.Start)
	}
	// The saved pixel stays for the session's round trip; the list owns
	// the live offset.
	t.treeSc.Y = t.restoreFilesY
	t.restoreFilesY = -1
}

// flattenTree folds open directories' listings into render rows.
func (t *workspaceTab) flattenTree(prefix string, entries []git.TreeEntry, level int, out *[]filesRow) {
	if t == nil {
		return
	}
	tree.Flatten(prefix, entries, level,
		t.treeListing,
		func(dir string) bool { return t.treeOpenDirs[dir] },
		t.treeSetOpen,
		func(r tree.Row) {
			*out = append(*out, filesRow{
				Path: r.Path, Name: r.Name, Dir: r.Dir,
				Sparse: r.Sparse, Level: r.Level, Busy: r.Busy,
			})
		})
}

// treeIsOpen reads the open-directory map.
func (f *filesState) treeIsOpen(dir string) bool {
	if f == nil {
		return false
	}
	return f.treeOpenDirs[dir]
}

// treeSetOpen writes the map, lazily allocating it.
func (f *filesState) treeSetOpen(dir string, open bool) {
	if f == nil {
		return
	}
	if f.treeOpenDirs == nil {
		f.treeOpenDirs = map[string]bool{}
	}
	f.treeOpenDirs[dir] = open
}

// treeOrderHas reports whether path is one of the frame's rows.
func (t *workspaceTab) treeOrderHas(path string) bool {
	for _, r := range t.treeOrder {
		if r.Path == path {
			return true
		}
	}
	return false
}

// filesTreeHost carries the tree's verbs into the view package.
func (a *App) filesTreeHost(t *workspaceTab) views.TreeHost {
	return views.TreeHost{
		Selected: t.selPath,
		Cursor:   t.treeCursor,
		Open:     t.treeIsOpen,
		SetOpen: func(path string, open bool) {
			t.treeSetOpen(path, open)
			t.treeCursor = path
			a.invalidate()
		},
		WantDir: func(path string) { a.wantTreeDir(t, path) },
		Select: func(path string) {
			t.treeCursor = path
			a.filesSelect(t, path)
		},
		Pin: func(path string) {
			t.treeCursor = path
			a.pinFileTab(t, path)
		},
		Chosen:     t.filesSel,
		Anchor:     t.filesAnchor,
		SetChoice:  func(chosen map[string]bool, anchor string) { a.setFilesChoice(t, chosen, anchor) },
		AttachMenu: a.attachFilesMenu,
		Row:        a.filesTreeRow(t),
	}
}

// filesSelect aims the reader and the code tab at a picked file. Every
// pick keeps its own tab: browsing the tree never replaces an open file.
func (a *App) filesSelect(t *workspaceTab, path string) {
	if t == nil {
		return
	}
	a.parkReaderEdits(t, path)
	t.mu.Lock()
	moved := t.selPath != path
	t.selPath = path
	if moved {
		t.fileHistPath, t.fileHistSel, t.fileHistPatchOpen = "", "", false
	}
	t.mu.Unlock()
	// The tree click opens (or re-activates) the file's own tab; a double
	// click is the same explicit open.
	a.openCodeTabAt(t, path, false)
	// The tree keeps the keyboard: browsing with the arrows must not hand
	// the pen to the editor and strand the next key there.
	if ft := t.activeFileTab(); ft != nil && ft.path == path {
		ft.focusEd = false
	}
	a.invalidate()
}

// filesTreeChrome is the tree's app-side row rendering.
func (a *App) filesTreeChrome(tk theme, sz metrics) views.TreeChrome {
	return views.TreeChrome{MonoFont: diffFont}
}
