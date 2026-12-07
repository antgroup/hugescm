package crane

// termsession.go maps the live pane tree to the session schema and back.
// The leaves carry no identity across runs: tree order is what pairs them
// with the terminal-history side file.

import (
	"github.com/antgroup/hugescm/internal/session"
)

// termPaneToSession persists the tree's shape; shells and scrollback ride
// the terminal-history side file.
func termPaneToSession(p *termPane) *session.TermPane {
	if p == nil {
		return nil
	}
	if p.axis == termAxisLeaf {
		return &session.TermPane{}
	}
	first := termPaneToSession(p.first)
	second := termPaneToSession(p.second)
	if first == nil || second == nil {
		// A split never carries one child; collapse defensively.
		if first != nil {
			return first
		}
		return second
	}
	axis := "columns"
	if p.axis == termAxisRows {
		axis = "rows"
	}
	return &session.TermPane{Axis: axis, Ratio: p.ratio, First: first, Second: second}
}

// termPaneFromSession rebuilds the tree with unspawned leaves; the next
// panel frame builds their shells and replays the saved displays.
func termPaneFromSession(p *session.TermPane) *termPane {
	if p == nil {
		return nil
	}
	if p.Axis != "columns" && p.Axis != "rows" {
		return &termPane{axis: termAxisLeaf}
	}
	first := termPaneFromSession(p.First)
	second := termPaneFromSession(p.Second)
	if first == nil {
		return second
	}
	if second == nil {
		return first
	}
	axis := termAxisCols
	if p.Axis == "rows" {
		axis = termAxisRows
	}
	return &termPane{axis: axis, ratio: p.Ratio, first: first, second: second}
}

// snapshotTermPanes records the tree and focus index into a session.
func (a *App) snapshotTermPanes(d *sessionData) {
	if a.termRoot == nil {
		return
	}
	tree := termPaneToSession(a.termRoot)
	if tree == nil {
		return
	}
	focus := termPaneIndex(a.termRoot, a.termFocus)
	d.TermPanes = tree
	d.TermFocus = focus
	// Keep the legacy counters truthful for older readers.
	d.TermTabs = len(termLeaves(a.termRoot))
	d.TermTab = focus
}

// restoreTermPanes rebuilds the saved tree; the shells spawn when the
// panel first renders.
func (a *App) restoreTermPanes(d sessionData) {
	root := termPaneFromSession(d.TermPanes)
	if root == nil {
		return
	}
	a.termRoot = root
	a.termFocus = termPaneAt(root, d.TermFocus)
	a.termView = nil
}
