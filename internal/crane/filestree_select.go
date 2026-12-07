package crane

// filestree_select.go — the Files tree's multi-row choice. The view folds
// one click's modifiers into a path set (Ctrl/Cmd toggles, Shift extends
// from the anchor over the visible rows); the tab stores that set and the
// row verbs read it back. The grammar mirrors the Changes list's.

import "sort"

// setFilesChoice stores one click's set.
func (a *App) setFilesChoice(t *workspaceTab, chosen map[string]bool, anchor string) {
	if t == nil {
		return
	}
	if len(chosen) == 0 {
		chosen = nil
	}
	t.filesSel, t.filesAnchor = chosen, anchor
	a.invalidate()
}

// filesChoiceRows reads a row verb's action set: the chosen paths when
// path is one of them, else path alone. Visible rows come first in tree
// order; chosen rows a collapsed directory hides follow in lexical order.
// A chosen directory covers its chosen children, so a batch verb never
// names a path twice over.
func (t *workspaceTab) filesChoiceRows(path string) []string {
	if t == nil || path == "" {
		return nil
	}
	if !t.filesSel[path] {
		return []string{path}
	}
	seen := make(map[string]bool, len(t.filesSel))
	var rows []string
	covered := func(p string) bool {
		for q := parentDir(p); q != ""; q = parentDir(q) {
			if t.filesSel[q] {
				return true
			}
		}
		return false
	}
	add := func(p string) {
		if p == "" || seen[p] || !t.filesSel[p] || covered(p) {
			return
		}
		seen[p] = true
		rows = append(rows, p)
	}
	for _, r := range t.treeOrder {
		add(r.Path)
	}
	var hidden []string
	for p := range t.filesSel {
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
	if t == nil || len(t.filesSel) == 0 {
		return
	}
	t.mu.Lock()
	ix := t.treeIndex
	t.mu.Unlock()
	if ix == nil || ix == t.filesPruned {
		return
	}
	t.filesPruned = ix
	for p := range t.filesSel {
		if !ix.Has(p) {
			delete(t.filesSel, p)
		}
	}
	// The anchor may sit outside the set on purpose (a Ctrl-click that
	// toggles the anchor off keeps it for the next Shift range), so only
	// a path the index no longer holds drops it.
	if t.filesAnchor != "" && !ix.Has(t.filesAnchor) {
		t.filesAnchor = ""
	}
	if len(t.filesSel) == 0 {
		t.filesSel = nil
	}
}

// clearFilesChoice drops the whole choice after a verb consumed it.
func (t *workspaceTab) clearFilesChoice() {
	if t == nil {
		return
	}
	t.filesSel, t.filesAnchor = nil, ""
}
