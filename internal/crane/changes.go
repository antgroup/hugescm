package crane

// changes.go — the Changes list's state wiring: the status snapshots, the
// selection and staging verbs. The row anatomy lives in internal/crane/views.

import (
	"path/filepath"
	"strings"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"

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

// changesBody lists the working set as directory groups with checkboxes.
func (a *App) changesBody(c *ui.Context, tk theme, sz metrics) {
	t := a.tab()
	loaded := t.statusLoadedNow()
	failed := t.statusFailedNow()
	var rows []fileEntry
	if loaded {
		staged, unstaged := t.stagedSnapshot(), t.unstagedSnapshot()
		rows = mergeChanges(staged, unstaged)
		// Drop a selection whose file left the status before the empty face
		// returns: an emptied list must not leave the diff pane on a ghost.
		t.dropMissingSelection(staged, unstaged)
		if len(rows) > 0 {
			t.restoreChangesScroll(sz)
		}
	}
	views.ChangesBody(c, views.ChangesParams{
		Rows: rows, Loaded: loaded, Failed: failed,
		Selected: t.selFile, Filter: &t.filter, OpenDirs: t.openDirs,
		IncludeFlag: t.incFlag, List: &t.changesList,
	}, views.ChangesHost{
		RetryStatus: func() { go t.loadStatus() },
		SetDirOpen: func(dir string, open bool) {
			if t.openDirs == nil {
				t.openDirs = map[string]bool{}
			}
			t.openDirs[dir] = open
			a.invalidate()
		},
		Invalidate: a.invalidate,
		ToggleInclude: func(f fileEntry, included bool) {
			if included {
				go t.stageFile(f.Path)
			} else {
				go t.unstageFile(f.Path, f.Orig)
			}
		},
		Select: func(f fileEntry, included bool) {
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
		AttachMenu: a.attachRowMenu,
	}, a.changesChrome(tk, sz), tk, sz)
}

// changesChrome is the Changes list's app-side row rendering.
func (a *App) changesChrome(tk theme, sz metrics) views.ChangesChrome {
	return views.ChangesChrome{MonoFont: diffFont}
}

// attachRowMenu gives a changes row copy, stage and discard verbs.
func (a *App) attachRowMenu(row ui.Element, f fileEntry, included bool) {
	t := a.tab()
	row.PopoverMenu(func(m *ui.Menu) {
		if m.Item("Copy path").Chosen() {
			a.setClipboardFn(filepath.Join(a.repoRoot(), f.Path))
		}
		if m.Item("Copy relative path").Chosen() {
			a.setClipboardFn(f.Path)
		}
		m.Separator()
		if included {
			if m.Item("Unstage").Chosen() {
				go t.unstageFile(f.Path, f.Orig)
			}
		} else {
			if m.Item("Stage").Chosen() {
				go t.stageFile(f.Path)
			}
		}
		if m.Item("Discard changes…").Disabled(strings.Contains(f.Marks, "?")).Chosen() {
			a.askDiscard(f.Path, f.Orig, included)
		}
	})
}

// attachFilesMenu gives a tree row its copy and file-operation verbs.
func (a *App) attachFilesMenu(row ui.Element, path string, dir bool) {
	t := a.tab()
	row.PopoverMenu(func(m *ui.Menu) {
		if m.Item("Copy path").Chosen() {
			a.setClipboardFn(filepath.Join(a.repoRoot(), path))
		}
		if m.Item("Copy relative path").Chosen() {
			a.setClipboardFn(path)
		}
		m.Separator()
		if m.Item("Cut").Chosen() {
			a.copyFiles([]string{path}, true)
		}
		if m.Item("Copy").Chosen() {
			a.copyFiles([]string{path}, false)
		}
		// Paste shows only for a payload this repository can take, as the
		// reference explorer's menu does.
		if _, ok := a.clipboardFile(); ok {
			if m.Item("Paste").Chosen() {
				a.pasteInto(t, pasteDir(path, dir))
			}
		}
		m.Separator()
		if dir {
			if m.Item("New File…").Chosen() {
				a.askNewFile(t, path)
			}
			if m.Item("New Folder…").Chosen() {
				a.askNewFolder(t, path)
			}
			m.Separator()
		}
		if m.Item("Rename…").Chosen() {
			a.askRename(t, path)
		}
		if m.Item("Duplicate").Chosen() {
			a.askDuplicate(t, path)
		}
		if m.Item("Move…").Chosen() {
			a.askMove(t, path)
		}
		m.Separator()
		if m.Item("Reveal in file manager").Chosen() {
			mygo.Shell.ShowItemInFolder(filepath.Join(a.repoRoot(), path))
		}
		if m.Item("Open in Terminal").Chosen() {
			a.openInTerminal(path, dir)
		}
		if !dir && a.pathHasStatus(t, path) {
			if m.Item("Open Changes").Chosen() {
				a.openPathChanges(t, path)
			}
		}
		m.Separator()
		if m.Item("Delete…").Chosen() {
			a.askDelete(t, path)
		}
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
