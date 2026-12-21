package serow

// filestree_key.go — the Files tree's keyboard: the arrows move a cursor,
// Right and Left expand, collapse and walk to the parent, Enter (or the
// platform command with Down) opens, F2 renames and Cmd+Backspace deletes.

import (
	"strings"

	"github.com/egoist/mygo/ui"
)

// treeCursorRow is one flattened row as the arrows see it.
type treeCursorRow struct {
	Path string
	Dir  bool
}

// filesTreeRow wires one rendered row: the pending focus move and the
// key handler. It runs every frame, before the row answers the pointer.
func (a *App) filesTreeRow(t *workspaceTab) func(ui.Element, string, bool) {
	return func(row ui.Element, path string, dir bool) {
		if t.treeCursorFocus && t.treeCursor == path {
			t.treeCursorFocus = false
			// mygo keeps the last input's modality across Focus from code
			// (:focus-visible): a click stays ringless, a key rings.
			t.treeFocusPath = path
			// Remember the row that takes the keyboard now: OnFocus does not
			// fire for a call made while the row is still being built, and a
			// stale path would hand the focus back to an older row on the
			// next rebuild.
			row.Focus() // Focus reveals it, the ScrollIntoView law
		} else if t.treeFocusPath == path && !a.overlayTakesKeyboard() {
			// The row held the keyboard before the view was remade: a remade
			// view holds none, so give it back. Its modality carries over.
			row.Focus()
		}
		row.OnKey(func(ev ui.KeyEvent) bool {
			return a.filesTreeKey(t, ev, path, dir)
		})
	}
}

// filesTreeKey answers one focused row's keys; true means handled.
func (a *App) filesTreeKey(t *workspaceTab, ev ui.KeyEvent, path string, dir bool) bool {
	if t == nil {
		return false
	}
	if a.filesTreeKeyAction(t, ev, path, dir) {
		// The keys remake the view, which would drop the keyboard. Aim the
		// restore at the cursor the action set (a move), never back at the
		// row that happened to own the key.
		t.treeCursorFocus = true
		a.invalidate()
		return true
	}
	return false
}

// filesTreeKeyAction runs one key; true means handled.
func (a *App) filesTreeKeyAction(t *workspaceTab, ev ui.KeyEvent, path string, dir bool) bool {
	switch ev.Mods {
	case 0:
		return a.filesTreePlainKey(t, ev.Key, path, dir)
	case ui.Cmd:
		return a.filesTreeCmdKey(t, ev.Key, path, dir)
	}
	return false
}

// filesTreePlainKey runs an unmodified tree key: the arrows, Enter, F2
// and Escape.
func (a *App) filesTreePlainKey(t *workspaceTab, key ui.Key, path string, dir bool) bool {
	switch key {
	case ui.KeyDown:
		return a.treeMoveCursor(t, path, 1)
	case ui.KeyUp:
		return a.treeMoveCursor(t, path, -1)
	case ui.KeyRight:
		return a.treeCursorRight(t, path, dir)
	case ui.KeyLeft:
		return a.treeCursorLeft(t, path, dir)
	case ui.KeyEnter:
		a.treeActivate(t, path, dir)
		return true
	case ui.KeyF2:
		a.askRename(t, path)
		return true
	case ui.KeyEscape:
		t.clearFilesChoice()
		a.invalidate()
		return true
	}
	return false
}

// filesTreeCmdKey runs a Cmd-keyed tree key: activation, the file verbs
// and select-all.
func (a *App) filesTreeCmdKey(t *workspaceTab, key ui.Key, path string, dir bool) bool {
	switch key {
	case ui.KeyDown:
		a.treeActivate(t, path, dir)
		return true
	case ui.KeyC:
		a.copyFiles(t.filesChoiceRows(path), false)
		return true
	case ui.KeyX:
		a.copyFiles(t.filesChoiceRows(path), true)
		return true
	case ui.KeyV:
		a.pasteInto(t, pasteDir(path, dir))
		return true
	case ui.KeyBackspace:
		a.askDeleteMany(t, t.filesChoiceRows(path))
		return true
	case ui.KeyA:
		a.selectAllFiles(t, path)
		return true
	}
	return false
}

// selectAllFiles chooses every visible tree row; anchor keeps the row
// the keyboard stands on so a following Shift click extends from there.
func (a *App) selectAllFiles(t *workspaceTab, anchor string) {
	if t == nil || len(t.treeOrder) == 0 {
		return
	}
	chosen := make(map[string]bool, len(t.treeOrder))
	for _, r := range t.treeOrder {
		chosen[r.Path] = true
	}
	if !chosen[anchor] {
		anchor = t.treeOrder[0].Path
	}
	a.setFilesChoice(t, chosen, anchor)
}

// treeMoveCursor walks the frame's flattened rows by delta. The stored
// cursor is the origin even when the focused row lagged behind (a move
// past the viewport builds no row to take the focus).
func (a *App) treeMoveCursor(t *workspaceTab, from string, delta int) bool {
	origin := from
	if t.treeCursor != "" && t.treeOrderHas(t.treeCursor) {
		origin = t.treeCursor
	}
	idx := -1
	for i, r := range t.treeOrder {
		if r.Path == origin {
			idx = i
			break
		}
	}
	if idx < 0 {
		return true // the row left the tree mid-key; the next frame settles
	}
	if next := idx + delta; next >= 0 && next < len(t.treeOrder) {
		a.treeSetCursor(t, t.treeOrder[next].Path)
	} else {
		// At the end the cursor can't move, but an arrow still collapses a
		// multi-row choice onto the row the keyboard stands on.
		a.treeSetCursor(t, origin)
	}
	return true
}

// treeCursorRight expands a closed directory, else steps into an open
// one's first child.
func (a *App) treeCursorRight(t *workspaceTab, path string, dir bool) bool {
	if !dir {
		return true
	}
	if !t.treeIsOpen(path) {
		t.treeSetOpen(path, true)
		a.wantTreeDir(t, path)
		a.treeSetCursor(t, path)
		return true
	}
	for i, r := range t.treeOrder {
		if r.Path != path {
			continue
		}
		if i+1 < len(t.treeOrder) && strings.HasPrefix(t.treeOrder[i+1].Path, path+"/") {
			a.treeSetCursor(t, t.treeOrder[i+1].Path)
		}
		break
	}
	return true
}

// treeCursorLeft collapses an open directory, else walks to the parent
// row (top-level rows have none).
func (a *App) treeCursorLeft(t *workspaceTab, path string, dir bool) bool {
	if dir && t.treeIsOpen(path) {
		t.treeSetOpen(path, false)
		a.treeSetCursor(t, path)
		return true
	}
	if parent := parentDir(path); parent != "" {
		a.treeSetCursor(t, parent)
	}
	return true
}

// treeActivate is the row's Enter: a directory toggles, a file opens.
func (a *App) treeActivate(t *workspaceTab, path string, dir bool) {
	a.setFilesChoice(t, map[string]bool{path: true}, path)
	if dir {
		open := !t.treeIsOpen(path)
		t.treeSetOpen(path, open)
		if open {
			a.wantTreeDir(t, path)
		}
		a.treeSetCursor(t, path)
		return
	}
	t.treeCursor = path
	a.filesSelect(t, path)
}

// treeSetCursor parks the keyboard cursor on path and asks the next frame
// to move the focus there. The list scrolls the row into view first: an
// offscreen row is never built, so it could not take the focus. The
// cursor is a choice of one row: arrow navigation replaces a multi-row
// set, as list navigation does everywhere else.
func (a *App) treeSetCursor(t *workspaceTab, path string) {
	if t == nil {
		return
	}
	t.treeCursor, t.treeCursorFocus = path, true
	// The restore target is the cursor from here on: this row takes the
	// keyboard once the frame scrolls it into view and builds it.
	t.treeFocusPath = path
	t.filesSel.Replace(path)
	t.filesAnchor.Set(path)
	for i, r := range t.treeOrder {
		if r.Path == path {
			t.treeSc.ScrollTo(t.treeSc.X(), float32(i)*sizes().RowH)
			break
		}
	}
	a.invalidate()
}
