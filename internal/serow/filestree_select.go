package serow

// filestree_select.go — the Files tree's multi-row choice. The view folds
// one click's modifiers into a path set (Ctrl/Cmd toggles, Shift extends
// from the anchor over the visible rows); the tab stores that set and the
// row verbs read it back. The grammar mirrors the Changes list's.

import "sort"

// setFilesChoice stores one click's set. Both are signals: the chosen
// rows repaint in place, so the page (and any open menu) stands.
func (a *App) setFilesChoice(t *workspaceTab, chosen map[string]bool, anchor string) {
	if t == nil || t.filesSel == nil {
		return
	}
	keys := make([]string, 0, len(chosen))
	for p, on := range chosen {
		if on {
			keys = append(keys, p)
		}
	}
	t.filesSel.Replace(keys...)
	t.filesAnchor.Set(anchor)
}

// filesChoiceRows reads a row verb's action set: the chosen paths when
// path is one of them, else path alone. Visible rows come first in tree
// order; chosen rows a collapsed directory hides follow in lexical order.
// A chosen directory covers its chosen children, so a batch verb never
// names a path twice over.
func (t *workspaceTab) filesChoiceRows(path string) []string {
	if t == nil || path == "" || t.filesSel == nil {
		return nil
	}
	if !t.filesSel.PeekHas(path) {
		return []string{path}
	}
	seen := make(map[string]bool, t.filesSel.PeekLen())
	var rows []string
	covered := func(p string) bool {
		for q := parentDir(p); q != ""; q = parentDir(q) {
			if t.filesSel.PeekHas(q) {
				return true
			}
		}
		return false
	}
	add := func(p string) {
		if p == "" || seen[p] || !t.filesSel.PeekHas(p) || covered(p) {
			return
		}
		seen[p] = true
		rows = append(rows, p)
	}
	for _, r := range t.treeOrder {
		add(r.Path)
	}
	var hidden []string
	for _, p := range t.filesSel.PeekKeys() {
		if !seen[p] {
			hidden = append(hidden, p)
		}
	}
	sort.Strings(hidden)
	for _, p := range hidden {
		add(p)
	}
	return rows
}

// pruneFilesChoice drops chosen rows the worktree index no longer holds,
// so a batch verb never acts on a path that left the tree. It runs only
// once per index snapshot; before an index lands the choices stand as
// made.
func (t *workspaceTab) pruneFilesChoice() {
	if t == nil || t.filesSel == nil || t.filesSel.PeekLen() == 0 {
		return
	}
	t.mu.Lock()
	ix := t.treeIndex
	t.mu.Unlock()
	if ix == nil || ix == t.filesPruned {
		return
	}
	t.filesPruned = ix
	for _, p := range t.filesSel.PeekKeys() {
		if !ix.Has(p) {
			t.filesSel.Delete(p)
		}
	}
	// The anchor may sit outside the set on purpose (a Ctrl-click that
	// toggles the anchor off keeps it for the next Shift range), so only
	// a path the index no longer holds drops it.
	if anchor := t.filesAnchor.Peek(); anchor != "" && !ix.Has(anchor) {
		t.filesAnchor.Set("")
	}
}

// clearFilesChoice drops the whole choice after a verb consumed it.
func (t *workspaceTab) clearFilesChoice() {
	if t == nil || t.filesSel == nil {
		return
	}
	t.filesSel.Clear()
	t.filesAnchor.Set("")
}
