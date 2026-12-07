package crane

// changes.go — the Changes list's state wiring: the status snapshots, the
// selection and staging verbs. The row anatomy lives in internal/crane/views.

import (
	"path/filepath"
	"strings"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"

	"github.com/antgroup/hugescm/internal/crane/chrome"
	"github.com/antgroup/hugescm/internal/crane/files"
	"github.com/antgroup/hugescm/internal/crane/git"
	"github.com/antgroup/hugescm/internal/crane/i18n"
	"github.com/antgroup/hugescm/internal/crane/views"
)

// ---- changes list ----

// restoreChangesScroll applies the session's saved offset once, as a row.
func (t *workspaceTab) restoreChangesScroll(sz metrics) {
	if t.restoreChangesY < 0 {
		return
	}
	if row := int(t.restoreChangesY / sz.RowH); row > 0 {
		t.changesList.ScrollTo(row, ui.Start)
	}
	// The saved pixel stays for the session's round trip; the list owns
	// the live offset.
	t.changesSc.Y = t.restoreChangesY
	t.restoreChangesY = -1
}

// reviewChangesButton opens a group review of one working-set side.
func (a *App) reviewChangesButton(c *ui.Context, t *workspaceTab, tk theme, sz metrics) {
	staged, unstaged := t.stagedSnapshot(), t.unstagedSnapshot()
	btn := ui.ButtonBase(c.Key("review-changes")).
		Size(sz.HeadBtn, sz.HeadBtn).Shrink(0).Center().
		Radius(sz.RadiusS).Label(i18n.T("Review changes"))
	btn.Background(chrome.HoverFace(btn, btn.Hovered(), tk))
	btn.Children(func() { chrome.IconEl(c, "git-compare", sz.Icon, tk.Muted) })
	btn.PopoverMenuButton(func(m *ui.Menu) {
		if m.Item(i18n.T("Review worktree changes")).Disabled(len(unstaged) == 0).Chosen() {
			a.openGroupDiffTab(t, diffWorktree, "", "")
		}
		if m.Item(i18n.T("Review staged changes")).Disabled(len(staged) == 0).Chosen() {
			a.openGroupDiffTab(t, diffStaged, "", "")
		}
		if m.Item(i18n.T("Review all changes")).Chosen() {
			a.openGroupDiffTab(t, diffAll, "", "")
		}
	})
}

// changesBody lists the working set as directory groups with checkboxes.
func (a *App) changesBody(c *ui.Context, tk theme, sz metrics) {
	t := a.tab()
	loaded := t.statusLoadedNow()
	failed := t.statusFailedNow()
	var rows []git.FileEntry
	if loaded {
		staged, unstaged := t.stagedSnapshot(), t.unstagedSnapshot()
		rows = files.MergeChanges(staged, unstaged)
		// Drop a selection whose file left the status before the empty face
		// returns: an emptied list must not leave the diff pane on a ghost.
		t.dropMissingSelection(staged, unstaged)
		if len(rows) > 0 {
			t.restoreChangesScroll(sz)
		}
	}
	// The multi-row choice follows the working set across refreshes; the
	// view computes each click's set and the tab stores it.
	views.ChangesBody(c, views.ChangesParams{
		Rows: rows, Loaded: loaded, Failed: failed, Busy: t.statusBusyNow(),
		Selected: t.selFile, Filter: &t.filter, OpenDirs: t.openDirs,
		Tree: t.changesTree, Sort: t.changesSort,
		Chosen: t.changesSel,
		Anchor: t.changesAnchor,
		SetChoice: func(chosen map[string]bool, anchor string) {
			t.changesSel, t.changesAnchor = chosen, anchor
			a.invalidate()
		},
		IncludeFlag: t.incFlag, List: &t.changesList,
	}, views.ChangesHost{
		RetryStatus:  func() { go t.loadStatus() },
		CancelStatus: func() { t.cancelStatus() },
		SetDirOpen: func(dir string, open bool) {
			if t.openDirs == nil {
				t.openDirs = map[string]bool{}
			}
			t.openDirs[dir] = open
			a.invalidate()
		},
		Invalidate: a.invalidate,
		ToggleInclude: func(f git.FileEntry, included bool) {
			if included {
				go t.stageFile(f.Path)
			} else {
				go t.unstageFile(f.Path, f.Orig)
			}
		},
		Select: func(f git.FileEntry, included bool) {
			// The pick carries the included state into the diff side.
			t.selFile, t.pickedFile = f.Path, f.Path
			t.selStaged, t.pickedStaged = "", ""
			if included {
				t.selStaged, t.pickedStaged = f.Path, f.Path
			}
			// The row click opens or activates the file's diff tab.
			a.openDiffTab(t, f.Path, included)
			a.invalidate()
		},
		AttachMenu:    a.attachRowMenu,
		AttachDirMenu: a.attachDirMenu,
		Discard:       func(f git.FileEntry) { a.askDiscard(t, f) },
		SetFolderIncluded: func(files []git.FileEntry, included bool) {
			go t.setIncluded(files, included)
		},
		DiscardFolder: func(dir string, files []git.FileEntry) { a.askDiscardMany(t, files) },
	}, a.changesChrome(tk, sz), tk, sz)
}

// changesChrome is the Changes list's app-side row rendering.
func (a *App) changesChrome(tk theme, sz metrics) views.ChangesChrome {
	return views.ChangesChrome{MonoFont: diffFont}
}

// attachRowMenu gives a changes row copy, stage and discard verbs. A
// right-click inside the row choice acts on every chosen row.
func (a *App) attachRowMenu(row ui.Element, f git.FileEntry, included bool) {
	t := a.tab()
	row.PopoverMenu(func(m *ui.Menu) {
		if rows := t.changeSelRows(f); len(rows) > 1 {
			a.attachBatchMenu(m, t, rows)
			return
		}
		if m.Item(i18n.T("Copy path")).Chosen() {
			a.setClipboardFn(filepath.Join(a.repoRoot(), f.Path))
		}
		if m.Item(i18n.T("Copy relative path")).Chosen() {
			a.setClipboardFn(f.Path)
		}
		m.Separator()
		if included {
			if m.Item(i18n.T("Unstage")).Chosen() {
				go t.unstageFile(f.Path, f.Orig)
			}
		} else {
			if m.Item(i18n.T("Stage")).Chosen() {
				go t.stageFile(f.Path)
			}
		}
		if m.Item(i18n.T("Discard changes…")).Chosen() {
			a.askDiscard(t, f)
		}
	})
}

// changeSelRows reads the row menu's action set: the chosen rows when the
// clicked row is one of them, else that row alone.
func (t *workspaceTab) changeSelRows(f git.FileEntry) []git.FileEntry {
	if t == nil || !t.changesSel[f.Path] {
		return []git.FileEntry{f}
	}
	var rows []git.FileEntry
	for _, r := range files.MergeChanges(t.stagedSnapshot(), t.unstagedSnapshot()) {
		if t.changesSel[r.Path] {
			rows = append(rows, r)
		}
	}
	if len(rows) == 0 {
		return []git.FileEntry{f}
	}
	return rows
}

// attachBatchMenu is the row menu for several chosen rows: copy, stage,
// unstage and discard act on the whole set.
func (a *App) attachBatchMenu(m *ui.Menu, t *workspaceTab, rows []git.FileEntry) {
	if m.Item(i18n.Sprintf("Copy %d paths", len(rows))).Chosen() {
		paths := make([]string, len(rows))
		for i, r := range rows {
			paths[i] = r.Path
		}
		a.setClipboardFn(strings.Join(paths, "\n"))
	}
	m.Separator()
	var stageable, indexed []git.FileEntry
	for _, r := range rows {
		if files.RawMark(r, 1) != ' ' {
			stageable = append(stageable, r)
		}
		if m0 := files.RawMark(r, 0); m0 != ' ' && m0 != '?' && m0 != '!' {
			indexed = append(indexed, r)
		}
	}
	if len(stageable) > 0 {
		if m.Item(i18n.Sprintf("Stage %d %s", len(stageable), plural2(len(stageable), "file", "files"))).Chosen() {
			go t.setIncluded(stageable, true)
		}
	}
	if len(indexed) > 0 {
		if m.Item(i18n.Sprintf("Unstage %d %s", len(indexed), plural2(len(indexed), "file", "files"))).Chosen() {
			go t.setIncluded(indexed, false)
		}
	}
	m.Separator()
	if m.Item(i18n.Sprintf("Discard %d %s…", len(rows), plural2(len(rows), "file", "files"))).Chosen() {
		a.askDiscardMany(t, rows)
	}
}

// changesViewButton opens the Changes list's layout and order menu.
func (a *App) changesViewButton(c *ui.Context, t *workspaceTab, tk theme, sz metrics) {
	btn := ui.ButtonBase(c.Key("changes-view")).
		Size(sz.HeadBtn, sz.HeadBtn).Shrink(0).Center().
		Radius(sz.RadiusS).Label(i18n.T("Changes view options"))
	btn.Background(chrome.HoverFace(btn, btn.Hovered(), tk))
	btn.Children(func() { chrome.IconEl(c, "arrow-up-down", sz.Icon, tk.Muted) })
	btn.PopoverMenuButton(func(m *ui.Menu) {
		if m.Item(i18n.T("Tree view")).Checked(t.changesTree).Chosen() {
			t.changesTree = true
			a.invalidate()
		}
		if m.Item(i18n.T("Flat view")).Checked(!t.changesTree).Chosen() {
			t.changesTree = false
			a.invalidate()
		}
		m.Separator()
		for i, name := range []string{"Sort by path", "Sort by name", "Sort by status"} {
			if m.Item(name).Checked(t.changesSort == i).Chosen() {
				t.changesSort = i
				a.invalidate()
			}
		}
		m.Separator()
		if m.Item(i18n.T("Expand all folders")).Chosen() {
			t.openDirs = nil
			a.invalidate()
		}
		if m.Item(i18n.T("Collapse all folders")).Chosen() {
			t.openDirs = collapseChangesDirs(t)
			a.invalidate()
		}
	})
}

// collapseChangesDirs closes every folder the working set mentions, so
// the list shows its top-level groups alone.
func collapseChangesDirs(t *workspaceTab) map[string]bool {
	if t == nil {
		return map[string]bool{}
	}
	closed := map[string]bool{}
	for _, f := range files.MergeChanges(t.stagedSnapshot(), t.unstagedSnapshot()) {
		dir := filepath.Dir(f.Path)
		if dir == "." || dir == "/" {
			closed["(root)"] = false
			continue
		}
		for dir != "." && dir != "/" {
			closed[dir] = false
			dir = filepath.Dir(dir)
		}
	}
	return closed
}

// attachDirMenu gives a directory group its folder-wide verbs: review,
// stage, unstage and discard everything under it.
func (a *App) attachDirMenu(row ui.Element, dir string, files []git.FileEntry) {
	t := a.tab()
	if t == nil || len(files) == 0 {
		return
	}
	scope := dir
	if dir == "(root)" {
		scope = ""
	}
	row.PopoverMenu(func(m *ui.Menu) {
		if m.Item(i18n.T("Open changes in folder")).Chosen() {
			// The group tab lands on the side's first file; a folder's
			// collected rows are not ordered, so name none.
			a.openGroupDiffTab(t, diffAll, "", scope)
		}
		m.Separator()
		if m.Item(i18n.T("Stage all in folder")).Chosen() {
			go t.setIncluded(files, true)
		}
		if m.Item(i18n.T("Unstage all in folder")).Disabled(!hasIndexSide(files)).Chosen() {
			go t.setIncluded(files, false)
		}
		m.Separator()
		if m.Item(i18n.T("Discard all in folder…")).Chosen() {
			a.askDiscardMany(t, files)
		}
	})
}

// hasIndexSide reports whether any row carries an index change.
func hasIndexSide(rows []git.FileEntry) bool {
	for _, f := range rows {
		if files.RawMark(f, 0) != ' ' && files.RawMark(f, 0) != '?' && files.RawMark(f, 0) != '!' {
			return true
		}
	}
	return false
}

// attachFilesMenu gives a tree row its copy and file-operation verbs.
// The menu resolves the choice when it opens: a row outside the set
// resets it first, as Finder does, and a row inside a multi-row set
// speaks for the whole set.
func (a *App) attachFilesMenu(row ui.Element, path string, dir bool) {
	row.PopoverMenu(func(m *ui.Menu) {
		t := a.tab()
		if t == nil {
			return
		}
		if !t.filesSel[path] {
			a.setFilesChoice(t, map[string]bool{path: true}, path)
		}
		if rows := t.filesChoiceRows(path); len(rows) > 1 {
			a.filesBatchItems(m, t, path, dir, rows)
			return
		}
		a.filesSingleItems(m, t, path, dir)
	})
}

// filesSingleItems is one row's menu.
func (a *App) filesSingleItems(m *ui.Menu, t *workspaceTab, path string, dir bool) {
	if m.Item(i18n.T("Copy path")).Chosen() {
		a.setClipboardFn(filepath.Join(a.repoRoot(), path))
	}
	if m.Item(i18n.T("Copy relative path")).Chosen() {
		a.setClipboardFn(path)
	}
	m.Separator()
	if m.Item(i18n.T("Cut")).Chosen() {
		a.copyFiles([]string{path}, true)
	}
	if m.Item(i18n.T("Copy")).Chosen() {
		a.copyFiles([]string{path}, false)
	}
	// Paste shows only for a payload this repository can take, as the
	// reference explorer's menu does.
	if _, ok := a.clipboardFile(); ok {
		if m.Item(i18n.T("Paste")).Chosen() {
			a.pasteInto(t, pasteDir(path, dir))
		}
	}
	m.Separator()
	if dir {
		if m.Item(i18n.T("New File…")).Chosen() {
			a.askNewFile(t, path)
		}
		if m.Item(i18n.T("New Folder…")).Chosen() {
			a.askNewFolder(t, path)
		}
		m.Separator()
	}
	if m.Item(i18n.T("Rename…")).Chosen() {
		a.askRename(t, path)
	}
	if m.Item(i18n.T("Duplicate")).Chosen() {
		a.askDuplicate(t, path)
	}
	if m.Item(i18n.T("Move…")).Chosen() {
		a.askMove(t, path)
	}
	m.Separator()
	if m.Item(i18n.T("Reveal in file manager")).Chosen() {
		mygo.Shell.ShowItemInFolder(filepath.Join(a.repoRoot(), path))
	}
	if m.Item(i18n.T("Open in Terminal")).Chosen() {
		a.openInTerminal(path, dir)
	}
	if !dir && a.pathHasStatus(t, path) {
		if m.Item(i18n.T("Open Changes")).Chosen() {
			a.openPathChanges(t, path)
		}
	}
	m.Separator()
	if m.Item(i18n.T("Delete…")).Chosen() {
		a.askDelete(t, path)
	}
}

// filesBatchItems is the tree row menu for several chosen rows:
// path copy, the transfer verbs and delete act on the whole set. The
// single-row verbs (rename, move, duplicate, create) have no batch
// meaning and stay out.
func (a *App) filesBatchItems(m *ui.Menu, t *workspaceTab, path string, dir bool, rows []string) {
	n := len(rows)
	items := plural2(n, "item", "items")
	if m.Item(i18n.Sprintf("Copy %d paths", n)).Chosen() {
		abs := make([]string, len(rows))
		for i, p := range rows {
			abs[i] = filepath.Join(a.repoRoot(), p)
		}
		a.setClipboardFn(strings.Join(abs, "\n"))
	}
	m.Separator()
	if m.Item(i18n.Sprintf("Cut %d %s", n, items)).Chosen() {
		a.copyFiles(rows, true)
	}
	if m.Item(i18n.Sprintf("Copy %d %s", n, items)).Chosen() {
		a.copyFiles(rows, false)
	}
	if _, ok := a.clipboardFile(); ok {
		if m.Item(i18n.T("Paste")).Chosen() {
			a.pasteInto(t, pasteDir(path, dir))
		}
	}
	m.Separator()
	if m.Item(i18n.Sprintf("Delete %d %s…", n, items)).Chosen() {
		a.askDeleteMany(t, rows)
	}
}

// pathHasStatus reports a working-set entry for path.
func (a *App) pathHasStatus(t *workspaceTab, path string) bool {
	staged, unstaged := t.treeStatusSnapshots()
	return hasPath(staged, path) || hasPath(unstaged, path)
}

// openPathChanges opens the diff tab on the side that holds the change:
// the worktree's while it has one, else the index's.
func (a *App) openPathChanges(t *workspaceTab, path string) {
	staged, unstaged := t.treeStatusSnapshots()
	a.openDiffTab(t, path, hasPath(staged, path) && !hasPath(unstaged, path))
}
