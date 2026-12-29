package serow

// changes.go — the Changes list's state wiring: the status snapshots, the
// selection and staging verbs. The row anatomy lives in internal/serow/views.

import (
	"path/filepath"
	"strings"

	"github.com/egoist/mygo"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"github.com/antgroup/hugescm/internal/serow/chrome"
	"github.com/antgroup/hugescm/internal/serow/files"
	"github.com/antgroup/hugescm/internal/serow/git"
	"github.com/antgroup/hugescm/internal/serow/i18n"
	"github.com/antgroup/hugescm/internal/serow/views"
)

// ---- changes list ----

// restoreChangesScroll applies the session's saved offset once, as a row.
func (t *workspaceTab) restoreChangesScroll(sz metrics) {
	if t.restoreChangesY < 0 {
		return
	}
	t.changesSc.ScrollTo(ui.Untrack(t.changesSc.X), t.restoreChangesY)
	t.restoreChangesY = -1
}

// reviewChangesButton opens a group review of one working-set side.
func (a *App) reviewChangesButton(t *workspaceTab, tk theme, sz metrics) {
	staged, unstaged := t.stagedSnapshot(), t.unstagedSnapshot()
	btn := ui.ButtonBase().Key("review-changes").Style(s.Width(sz.HeadBtn), s.Height(sz.HeadBtn)).Style(s.NoShrink(true), s.Align(s.Center), s.Justify(s.Center), s.Radius(sz.RadiusS), s.HitSlop(4)).Label(i18n.T("Review changes"))
	btn.Style(chrome.HoverFace(tk))
	btn.Children(func() { chrome.IconEl("git-compare", sz.Icon, tk.Muted) })
	btn.PopoverMenuButton(func(m *ui.Menu) {
		m.Item(i18n.T("Review worktree changes")).Disabled(len(unstaged) == 0).OnClick(func() {
			a.openGroupDiffTab(t, diffWorktree, "", "")
		})
		m.Item(i18n.T("Review staged changes")).Disabled(len(staged) == 0).OnClick(func() {
			a.openGroupDiffTab(t, diffStaged, "", "")
		})
		m.Item(i18n.T("Review all changes")).OnClick(func() {
			a.openGroupDiffTab(t, diffAll, "", "")
		})
	})
}

// changesBody lists the working set as directory groups with checkboxes.
func (a *App) changesBody(tk theme, sz metrics) {
	t := a.tab()
	loaded := t.statusLoadedNow()
	failed := t.statusFailedNow()
	var rows []git.FileEntry
	if loaded {
		staged, unstaged := t.stagedSnapshot(), t.unstagedSnapshot()
		rows = files.MergeChanges(staged, unstaged)
		if len(rows) > 0 {
			t.restoreChangesScroll(sz)
		}
	}
	// The multi-row choice follows the working set across refreshes; the
	// view computes each click's set and the tab stores it.
	views.ChangesBody(views.ChangesParams{
		Rows: rows, Loaded: loaded, Failed: failed, Busy: t.statusBusyOut,
		RowsOut: func() []git.FileEntry {
			rows := t.statusRowsOut.Get()
			if len(rows) == 0 {
				rows = files.MergeChanges(t.stagedSnapshot(), t.unstagedSnapshot())
			}
			return rows
		},
		Selected: t.selFile, Filter: t.filter, OpenDirs: t.openDirs,
		Tree: t.changesTree, Sort: t.changesSort,
		Chosen:      t.changesSel,
		Anchor:      t.changesAnchor,
		IncludeFlag: t.incFlag,
		Scroll:      &t.changesSc,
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
			// A conflict row is resolved by its editor's Mark resolved:
			// staging it here would declare marker text resolved, and an
			// unstage would reset git's unmerged stages to ours.
			if t.conflictPath(f.Path) {
				a.openCodeTab(t, f.Path)
				a.toast("info", "Resolve conflicts in their editor first")
				return
			}
			if included {
				go t.stageFile(f.Path)
			} else {
				go t.unstageFile(f.Path, f.Orig)
			}
		},
		Select: func(f git.FileEntry, included bool) {
			// A conflict row opens the resolver, not a marker diff.
			if t.conflictPath(f.Path) {
				a.openCodeTab(t, f.Path)
				return
			}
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
		m.Item(i18n.T("Copy path")).OnClick(func() {
			a.setClipboardFn(filepath.Join(a.repoRoot(), f.Path))
		})
		m.Item(i18n.T("Copy relative path")).OnClick(func() {
			a.setClipboardFn(f.Path)
		})
		m.Separator()
		if included {
			m.Item(i18n.T("Unstage")).OnClick(func() {
				go t.unstageFile(f.Path, f.Orig)
			})
		} else {
			m.Item(i18n.T("Stage")).OnClick(func() {
				go t.stageFile(f.Path)
			})
		}
		m.Item(i18n.T("Discard changes…")).OnClick(func() {
			a.askDiscard(t, f)
		})
		if untrackedRow(f) {
			m.Separator()
			m.Item(i18n.T("Add to .gitignore")).OnClick(func() {
				go t.addToGitignore(strings.TrimSuffix(f.Path, "/"), strings.HasSuffix(f.Path, "/"))
			})
		}
	})
}

// untrackedRow reports a working-set row git reports as untracked.
func untrackedRow(f git.FileEntry) bool {
	return files.RawMark(f, 1) == '?'
}

// changeSelRows reads the row menu's action set: the chosen rows when the
// clicked row is one of them, else that row alone.
func (t *workspaceTab) changeSelRows(f git.FileEntry) []git.FileEntry {
	if t == nil || t.changesSel == nil || !t.changesSel.PeekHas(f.Path) {
		return []git.FileEntry{f}
	}
	var rows []git.FileEntry
	files.WalkChanges(t.stagedSnapshot(), t.unstagedSnapshot(), func(path string, a, b byte, orig string) {
		if !t.changesSel.PeekHas(path) {
			return
		}
		marks := [2]byte{a, b}
		rows = append(rows, git.FileEntry{Path: path, Marks: string(marks[:]), Orig: orig})
	})
	if len(rows) == 0 {
		return []git.FileEntry{f}
	}
	return rows
}

// attachBatchMenu is the row menu for several chosen rows: copy, stage,
// unstage and discard act on the whole set.
func (a *App) attachBatchMenu(m *ui.Menu, t *workspaceTab, rows []git.FileEntry) {
	m.Item(i18n.Sprintf("Copy %d paths", len(rows))).OnClick(func() {
		paths := make([]string, len(rows))
		for i, r := range rows {
			paths[i] = r.Path
		}
		a.setClipboardFn(strings.Join(paths, "\n"))
	})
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
		m.Item(i18n.Sprintf("Stage %d %s", len(stageable), pluralWord(len(stageable), "file", "files"))).OnClick(func() {
			go t.setIncluded(stageable, true)
		})
	}
	if len(indexed) > 0 {
		m.Item(i18n.Sprintf("Unstage %d %s", len(indexed), pluralWord(len(indexed), "file", "files"))).OnClick(func() {
			go t.setIncluded(indexed, false)
		})
	}
	var untracked []git.FileEntry
	for _, r := range rows {
		if untrackedRow(r) {
			untracked = append(untracked, r)
		}
	}
	if len(untracked) > 0 {
		m.Separator()
		m.Item(i18n.Sprintf("Add %d %s to .gitignore", len(untracked), pluralWord(len(untracked), "file", "files"))).OnClick(func() {
			go t.addToGitignoreRows(untracked)
		})
	}
	m.Separator()
	m.Item(i18n.Sprintf("Discard %d %s…", len(rows), pluralWord(len(rows), "file", "files"))).OnClick(func() {
		a.askDiscardMany(t, rows)
	})
}

// changesViewButton opens the Changes list's layout and order menu.
func (a *App) changesViewButton(t *workspaceTab, tk theme, sz metrics) {
	btn := ui.ButtonBase().Key("changes-view").Style(s.Width(sz.HeadBtn), s.Height(sz.HeadBtn)).Style(s.NoShrink(true), s.Align(s.Center), s.Justify(s.Center), s.Radius(sz.RadiusS), s.HitSlop(4)).Label(i18n.T("Changes view options"))
	btn.Style(chrome.HoverFace(tk))
	btn.Children(func() { chrome.IconEl("arrow-up-down", sz.Icon, tk.Muted) })
	btn.PopoverMenuButton(func(m *ui.Menu) {
		m.Item(i18n.T("Tree view")).Checked(t.changesTree).OnClick(func() {
			t.changesTree = true
			a.invalidate()
		})
		m.Item(i18n.T("Flat view")).Checked(!t.changesTree).OnClick(func() {
			t.changesTree = false
			a.invalidate()
		})
		m.Separator()
		for i, name := range []string{"Sort by path", "Sort by name", "Sort by status"} {
			order := views.ChangeSort(i)
			m.Item(name).Checked(t.changesSort == order).OnClick(func() {
				t.changesSort = order
				a.invalidate()
			})
		}
		m.Separator()
		m.Item(i18n.T("Expand all folders")).OnClick(func() {
			t.openDirs = nil
			a.invalidate()
		})
		m.Item(i18n.T("Collapse all folders")).OnClick(func() {
			t.openDirs = collapseChangesDirs(t)
			a.invalidate()
		})
	})
}

// collapseChangesDirs closes every folder the working set mentions, so
// the list shows its top-level groups alone.
func collapseChangesDirs(t *workspaceTab) map[string]bool {
	if t == nil {
		return map[string]bool{}
	}
	closed := map[string]bool{}
	for _, sec := range [][]git.FileEntry{t.stagedSnapshot(), t.unstagedSnapshot()} {
		for _, f := range sec {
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
		m.Item(i18n.T("Open changes in folder")).OnClick(func() {
			// The group tab lands on the side's first file; a folder's
			// collected rows are not ordered, so name none.
			a.openGroupDiffTab(t, diffAll, "", scope)
		})
		m.Separator()
		m.Item(i18n.T("Stage all in folder")).OnClick(func() {
			go t.setIncluded(files, true)
		})
		m.Item(i18n.T("Unstage all in folder")).Disabled(!hasIndexSide(files)).OnClick(func() {
			go t.setIncluded(files, false)
		})
		m.Separator()
		m.Item(i18n.T("Discard all in folder…")).OnClick(func() {
			a.askDiscardMany(t, files)
		})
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
		if t.filesSel == nil || !t.filesSel.PeekHas(path) {
			// Quiet: the menu is opening in this build; a rebuild now
			// would take it down. Signals repaint the rows instead.
			t.filesSel.Replace(path)
			t.filesAnchor.Set(path)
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
	m.Item(i18n.T("Copy path")).OnClick(func() {
		a.setClipboardFn(filepath.Join(a.repoRoot(), path))
	})
	m.Item(i18n.T("Copy relative path")).OnClick(func() {
		a.setClipboardFn(path)
	})
	m.Separator()
	m.Item(i18n.T("Cut")).OnClick(func() {
		a.copyFiles([]string{path}, true)
	})
	m.Item(i18n.T("Copy")).OnClick(func() {
		a.copyFiles([]string{path}, false)
	})
	// Paste shows only for a payload this repository can take, as the
	// reference explorer's menu does.
	if _, ok := a.clipboardFile(); ok {
		m.Item(i18n.T("Paste")).OnClick(func() {
			a.pasteInto(t, pasteDir(path, dir))
		})
	}
	m.Separator()
	if dir {
		m.Item(i18n.T("New File…")).OnClick(func() {
			a.askNewFile(t, path)
		})
		m.Item(i18n.T("New Folder…")).OnClick(func() {
			a.askNewFolder(t, path)
		})
		m.Separator()
	}
	m.Item(i18n.T("Rename…")).OnClick(func() {
		a.askRename(t, path)
	})
	m.Item(i18n.T("Duplicate")).OnClick(func() {
		a.askDuplicate(t, path)
	})
	m.Item(i18n.T("Move…")).OnClick(func() {
		a.askMove(t, path)
	})
	m.Separator()
	m.Item(i18n.T("Reveal in file manager")).OnClick(func() {
		mygo.Shell.ShowItemInFolder(filepath.Join(a.repoRoot(), path))
	})
	m.Item(i18n.T("Open in Terminal")).OnClick(func() {
		a.openInTerminal(path, dir)
	})
	if !dir && a.pathHasStatus(t, path) {
		m.Item(i18n.T("Open Changes")).OnClick(func() {
			a.openPathChanges(t, path)
		})
	}
	m.Separator()
	m.Item(i18n.T("Add to .gitignore")).OnClick(func() {
		go t.addToGitignore(path, dir)
	})
	m.Separator()
	m.Item(i18n.T("Delete…")).OnClick(func() {
		a.askDelete(t, path)
	})
}

// filesBatchItems is the tree row menu for several chosen rows:
// path copy, the transfer verbs and delete act on the whole set. The
// single-row verbs (rename, move, duplicate, create) have no batch
// meaning and stay out.
func (a *App) filesBatchItems(m *ui.Menu, t *workspaceTab, path string, dir bool, rows []string) {
	n := len(rows)
	items := pluralWord(n, "item", "items")
	m.Item(i18n.Sprintf("Copy %d paths", n)).OnClick(func() {
		abs := make([]string, len(rows))
		for i, p := range rows {
			abs[i] = filepath.Join(a.repoRoot(), p)
		}
		a.setClipboardFn(strings.Join(abs, "\n"))
	})
	m.Separator()
	m.Item(i18n.Sprintf("Cut %d %s", n, items)).OnClick(func() {
		a.copyFiles(rows, true)
	})
	m.Item(i18n.Sprintf("Copy %d %s", n, items)).OnClick(func() {
		a.copyFiles(rows, false)
	})
	if _, ok := a.clipboardFile(); ok {
		m.Item(i18n.T("Paste")).OnClick(func() {
			a.pasteInto(t, pasteDir(path, dir))
		})
	}
	m.Separator()
	m.Item(i18n.Sprintf("Delete %d %s…", n, items)).OnClick(func() {
		a.askDeleteMany(t, rows)
	})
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
