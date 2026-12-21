package serow

// navigation.go implements the editor's back/forward visit stack: each
// stop names a file and the caret it held, so a jump into a definition
// can return exactly where the reader stood.

import (
	"strings"

	"github.com/egoist/mygo/ui"
)

// navVisit is one place the reader stood.
type navVisit struct {
	path      string
	external  bool
	line, col int
	utf16     bool // col is a UTF-16 column from an LSP location
	scrollY   float64
}

// navHistory is the visit stack. next counts the entries behind the
// cursor: entries[next-1] is where the reader stands now, and browsing
// back leaves the forward entries in place until a new open truncates
// them.
type navHistory struct {
	entries []navVisit
	next    int
}

// sameNavDoc reports whether two visits name the same document.
func sameNavDoc(a, b navVisit) bool {
	return a.path == b.path && a.external == b.external
}

// open records a new stop; reopening the current document keeps its
// place (a cursor update lands through cursor instead).
func (h *navHistory) open(v navVisit) {
	if v.path == "" {
		return
	}
	if h.next > 0 && sameNavDoc(h.entries[h.next-1], v) {
		return
	}
	h.entries = append(h.entries[:h.next], v)
	h.next++
}

// cursor refreshes the current stop's caret after the reader moves.
func (h *navHistory) cursor(v navVisit) {
	if h.next > 0 && h.next <= len(h.entries) && sameNavDoc(h.entries[h.next-1], v) {
		h.entries[h.next-1] = v
	}
}

// canMove reports whether a step of delta has a stop.
func (h *navHistory) canMove(delta int) bool {
	next := h.next + delta
	return next >= 1 && next <= len(h.entries)
}

// move steps the stack and returns the stop.
func (h *navHistory) move(delta int) (navVisit, bool) {
	if !h.canMove(delta) {
		return navVisit{}, false
	}
	h.next += delta
	return h.entries[h.next-1], true
}

// relocate rewrites the stack after a rename or move.
func (h *navHistory) relocate(change func(string) string) {
	for i := range h.entries {
		h.entries[i].path = change(h.entries[i].path)
	}
}

// removeUnder drops stops at or below a deleted path.
func (h *navHistory) removeUnder(path string) {
	under := func(p string) bool { return p == path || strings.HasPrefix(p, path+"/") }
	kept := h.entries[:0]
	next := 0
	for i, v := range h.entries {
		if under(v.path) {
			continue
		}
		kept = append(kept, v)
		if i < h.next {
			next++
		}
	}
	h.entries = kept
	h.next = min(next, len(h.entries))
}

// navHere reads the active code tab's caret, if it has one.
func (t *workspaceTab) navHere() (navVisit, bool) {
	ft := t.activeFileTab()
	if ft == nil || ft.kind != fileCode {
		return navVisit{}, false
	}
	v := navVisit{path: ft.path, external: ft.external}
	if ft.ed != nil && !ft.external {
		pos := ui.Untrack(ft.ed.CursorPos)
		v.line, v.col = pos.Line, pos.Col
		v.scrollY = ui.Untrack(ft.ed.ScrollY)
	}
	return v, true
}

// rememberNavCursor refreshes the current stop before the reader leaves.
func (a *App) rememberNavCursor(t *workspaceTab) {
	if t == nil {
		return
	}
	if v, ok := t.navHere(); ok {
		t.nav.cursor(v)
	}
}

// recordNavOpen pushes the active code tab onto the visit stack.
func (a *App) recordNavOpen(t *workspaceTab) {
	if t == nil {
		return
	}
	if v, ok := t.navHere(); ok {
		t.nav.open(v)
	}
}

// navMove steps the visit stack and reopens the stop without recording
// a new one.
func (a *App) navMove(delta int) {
	t := a.tab()
	if t == nil {
		return
	}
	a.rememberNavCursor(t)
	v, ok := t.nav.move(delta)
	if !ok {
		return
	}
	a.navJump(t, v)
	a.invalidate()
}

// navJump opens a visit's document and parks its caret.
func (a *App) navJump(t *workspaceTab, v navVisit) {
	if t == nil || v.path == "" {
		return
	}
	if v.external {
		ft := a.openExternalTab(t, v.path)
		if ft == nil {
			return
		}
		ft.pendingGoto = &editorRestore{line: v.line, col: v.col, utf16: v.utf16}
		ft.focusEd = true
		return
	}
	a.openCodeTabAt(t, v.path, false)
	ft := t.activeFileTab()
	if ft == nil || ft.kind != fileCode || ft.path != v.path {
		return
	}
	ft.pendingGoto = &editorRestore{line: v.line, col: v.col, utf16: v.utf16}
	ft.focusEd = true
}
