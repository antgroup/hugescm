package serow

// termsession.go maps the live pane tree to the session schema and back.
// The leaves carry no identity across runs: tree order is what pairs them
// with the terminal-history side file.

import (
	"github.com/egoist/mygo/ui"

	"github.com/antgroup/hugescm/internal/session"
)

// termPaneToSession persists the tree's shape; shells and scrollback ride
// the terminal-history side file. Transient task leaves are omitted and
// their parents collapse back onto the surviving shell.
func termPaneToSession(p *termPane) *session.TermPane {
	if p == nil {
		return nil
	}
	if p.axis == termAxisLeaf {
		if p.task != nil {
			return nil
		}
		return &session.TermPane{Profile: p.profile}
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
	return &session.TermPane{Axis: axis, Ratio: p.ratio.Peek(), First: first, Second: second}
}

// persistentTermLeaves lists the tree's leaves that belong in saved
// sessions: task terminal panes are transient.
func persistentTermLeaves(root *termPane) []*termPane {
	leaves := termLeaves(root)
	out := make([]*termPane, 0, len(leaves))
	for _, p := range leaves {
		if p.task == nil {
			out = append(out, p)
		}
	}
	return out
}

// termPaneFromSession rebuilds the tree with unspawned leaves; the next
// panel frame builds their shells and replays the saved displays.
func termPaneFromSession(p *session.TermPane) *termPane {
	if p == nil {
		return nil
	}
	if p.Axis != "columns" && p.Axis != "rows" {
		return &termPane{axis: termAxisLeaf, profile: p.Profile}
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
	return &termPane{axis: axis, ratio: ui.NewSignal(p.Ratio), first: first, second: second}
}

// snapshotTermPanes records the current tree and every parked
// repository's tree into a session.
func (a *App) snapshotTermPanes(d *session.Data) {
	repos := make(map[string]session.TermTree, len(a.termRepos)+1)
	if a.termRoot != nil || len(a.termFloats) > 0 {
		order, tree := mergedTermFloatLeaves(a.termRoot, a.termFloats)
		if tree != nil {
			focus := termLeafOrderIndex(order, a.termFocus)
			d.TermPanes = tree
			d.TermFocus = focus
			// Keep the legacy counters truthful for older readers.
			d.TermTabs = len(order)
			d.TermTab = focus
			repos[a.repoRoot()] = session.TermTree{Panes: tree, Focus: focus}
		}
	}
	for root, st := range a.termRepos {
		if st == nil || (st.root == nil && len(st.floats) == 0) {
			continue
		}
		if _, ok := repos[root]; ok {
			continue
		}
		order, tree := mergedTermFloatLeaves(st.root, st.floats)
		if tree != nil {
			repos[root] = session.TermTree{Panes: tree, Focus: termLeafOrderIndex(order, st.focus)}
		}
	}
	if len(repos) > 0 {
		d.TermRepos = repos
	}
}

// restoreTermPanes rebuilds every repository's saved tree; the active
// repository's tree goes live and the rest park until that repository is
// opened. The shells spawn when a panel first renders.
func (a *App) restoreTermPanes(d session.Data, sessionRepo string) {
	a.termRepos = nil
	if len(d.TermRepos) > 0 {
		a.termRepos = make(map[string]*termRepoState, len(d.TermRepos))
		for root, tree := range d.TermRepos {
			if p := termPaneFromSession(tree.Panes); p != nil {
				a.termRepos[root] = &termRepoState{root: p, focus: termPaneAt(p, tree.Focus)}
			}
		}
	}
	// Legacy sessions and the current-repository copy older readers use.
	legacyRoot := sessionRepo
	if legacyRoot == "" {
		legacyRoot = a.repoRoot()
	}
	if p := termPaneFromSession(d.TermPanes); p != nil {
		if a.termRepos == nil {
			a.termRepos = make(map[string]*termRepoState, 1)
		}
		if _, ok := a.termRepos[legacyRoot]; !ok {
			a.termRepos[legacyRoot] = &termRepoState{root: p, focus: termPaneAt(p, d.TermFocus)}
		}
	}
	active := a.repoRoot()
	st := a.termRepos[active]
	if st == nil {
		a.termRoot, a.termFocus, a.termView = nil, nil, nil
		return
	}
	delete(a.termRepos, active)
	a.termRoot, a.termFocus = st.root, st.focus
	if a.termFocus == nil {
		a.termFocus = firstTermLeaf(a.termRoot)
	}
	if a.termFocus != nil {
		a.termView = a.termFocus.tv
	}
}
