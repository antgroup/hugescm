package crane

// termsplit.go — the terminal's pane tree: leaves are shells, splits are
// percentage splits the user drags. The editor above stays one surface;
// the terminal inside the panel is the only place panes live.

import (
	"math"
	"os"
	"strings"

	"github.com/egoist/mygo/ui"

	"github.com/antgroup/hugescm/internal/crane/term"
)

// termMaxPanes bounds the tree: two levels of splitting are plenty for a
// reviewer's terminals and keep the layout legible.
const termMaxPanes = 4

// termPaneMinDip is the smallest a pane may be dragged to; the split
// keeps the same floor from either edge. A stacked pane also carries its
// head, and the default panel is short: the height floor is lower so two
// panes never overflow the room the panel has.
const (
	termPaneMinDip       = 96
	termPaneMinHeightDip = 48
)

// termAxis is what a split node does; leaves carry termAxisLeaf.
type termAxis uint8

const (
	termAxisLeaf termAxis = iota
	termAxisCols          // side by side, a vertical divider
	termAxisRows          // stacked, a horizontal divider
)

// termPane is one node of the split tree.
type termPane struct {
	id     uint64
	axis   termAxis
	ratio  float32 // the first child's percentage; 50 on a new split
	first  *termPane
	second *termPane
	tv     *term.View
	// history is a saved display a restored leaf has not spawned yet.
	history *term.History
}

// termPaneHasKeys reports whether a terminal pane owns the keyboard, so
// the split chords stay out of the shell's way everywhere else.
func (a *App) termPaneHasKeys(c *ui.Context) bool {
	if !a.termOpen || a.termCollapsed {
		return false
	}
	tv := a.termView
	return tv != nil && c.Focused(tv.Self)
}

// termLeaves lists the leaves in tree order (first before second).
func termLeaves(p *termPane) []*termPane {
	if p == nil {
		return nil
	}
	var out []*termPane
	var walk func(*termPane)
	walk = func(n *termPane) {
		if n == nil {
			return
		}
		if n.axis == termAxisLeaf {
			out = append(out, n)
			return
		}
		walk(n.first)
		walk(n.second)
	}
	walk(p)
	return out
}

// firstTermLeaf returns the tree's first leaf, or nil.
func firstTermLeaf(p *termPane) *termPane {
	leaves := termLeaves(p)
	if len(leaves) == 0 {
		return nil
	}
	return leaves[0]
}

// termPaneIndex is a leaf's position in tree order.
func termPaneIndex(root, target *termPane) int {
	if target == nil {
		return 0
	}
	for i, p := range termLeaves(root) {
		if p == target {
			return i
		}
	}
	return 0
}

// termPaneAt returns the leaf at tree-order index, or the first leaf.
func termPaneAt(root *termPane, idx int) *termPane {
	leaves := termLeaves(root)
	if len(leaves) == 0 {
		return nil
	}
	if idx < 0 || idx >= len(leaves) {
		idx = 0
	}
	return leaves[idx]
}

// replaceTermLeaf replaces target with repl anywhere under root and
// returns the new root (repl itself when target was the root).
func replaceTermLeaf(root, target, repl *termPane) *termPane {
	if root == nil {
		return repl
	}
	if root == target {
		return repl
	}
	if root.axis == termAxisLeaf {
		return root
	}
	root.first = replaceTermLeaf(root.first, target, repl)
	root.second = replaceTermLeaf(root.second, target, repl)
	return root
}

// removeTermLeaf takes target out of the tree, collapsing its parent into
// the sibling. It returns the new root and the sibling that takes the
// room, or root and nil when target was the only leaf.
func removeTermLeaf(root, target *termPane) (*termPane, *termPane) {
	if root == nil {
		return nil, nil
	}
	if root == target {
		return nil, nil
	}
	if root.axis == termAxisLeaf {
		return root, nil
	}
	if root.first == target {
		return root.second, firstTermLeaf(root.second)
	}
	if root.second == target {
		return root.first, firstTermLeaf(root.first)
	}
	var sibling *termPane
	root.first, sibling = removeTermLeaf(root.first, target)
	if sibling != nil {
		return root, sibling
	}
	root.second, sibling = removeTermLeaf(root.second, target)
	return root, sibling
}

// nextTermPaneID hands every leaf and split a stable key for the frame.
func (a *App) nextTermPaneID() uint64 {
	a.termPaneSeq++
	return a.termPaneSeq
}

// focusedTermPane returns the leaf that owns the keyboard, if any.
func (a *App) focusedTermPane() *termPane {
	if a.termFocus == nil || a.termFocus.tv == nil {
		return nil
	}
	return a.termFocus
}

// setTermFocus hands the keyboard to a leaf. Another pane's pending
// hand-off is retired first: the newest request is the one that lands.
func (a *App) setTermFocus(p *termPane) {
	if p == nil || p.tv == nil {
		return
	}
	for _, q := range termLeaves(a.termRoot) {
		if q.tv != nil && q != p {
			q.tv.DropCanvasFocus()
		}
	}
	a.termFocus = p
	a.termView = p.tv
	p.tv.FocusCanvas()
	a.wakePersonaBeat()
	a.invalidate()
}

// splitTermPane divides one leaf, spawning the new shell in its cwd.
// The new pane takes the keyboard.
func (a *App) splitTermPane(p *termPane, axis termAxis) {
	if p == nil || p.tv == nil || axis == termAxisLeaf {
		return
	}
	if len(termLeaves(a.termRoot)) >= termMaxPanes {
		return
	}
	dir := p.tv.Cwd()
	leaf := &termPane{id: a.nextTermPaneID()}
	leaf.tv = a.newTermView(dir, nil)
	leaf.tv.Restart = func() { a.restartTermPane(leaf) }
	split := &termPane{id: a.nextTermPaneID(), axis: axis, ratio: 50, first: p, second: leaf}
	a.termRoot = replaceTermLeaf(a.termRoot, p, split)
	a.setTermFocus(leaf)
	a.invalidate()
}

// splitFocusedPane is the head buttons' and shortcuts' entry.
func (a *App) splitFocusedPane(axis termAxis) {
	if !a.termOpen || a.termCollapsed {
		return
	}
	a.splitTermPane(a.focusedTermPane(), axis)
}

// closeTermPane closes one pane. Its shell is killed; the last pane's
// close folds the panel instead, keeping the shell as the panel close
// always has.
func (a *App) closeTermPane(p *termPane) {
	if p == nil || p.tv == nil {
		return
	}
	if len(termLeaves(a.termRoot)) <= 1 {
		// In the terminal form the pane tree belongs to a tab: closing the
		// last pane ends that tab, and the last tab closes the window.
		if a.surface == surfaceTerminal {
			a.closeTermTab(a.termTabActive)
			return
		}
		a.termOpen = false
		a.termZoom = false
		a.termCollapsed = false
		a.focusComposer = true
		a.invalidate()
		return
	}
	wasFocus := a.termFocus == p
	old := p.tv
	old.Close()
	a.forgetTermTab(old)
	root, sibling := removeTermLeaf(a.termRoot, p)
	a.termRoot = root
	if sibling == nil {
		// Defensive: an emptied tree behaves like the last-pane case.
		a.termRoot = nil
		a.termFocus, a.termView = nil, nil
		return
	}
	if wasFocus || a.termFocus == p || a.termFocus == nil {
		a.termFocus = sibling
		a.termView = sibling.tv
		if sibling.tv != nil {
			sibling.tv.FocusCanvas()
		}
	} else if a.termFocus != nil && a.termFocus.tv != nil {
		// The close glyph took the keyboard; hand it back to the pane the
		// user was working in.
		a.termFocus.tv.FocusCanvas()
	}
	a.wakePersonaBeat()
	a.invalidate()
}

// closeFocusedPane is the shortcut's entry.
func (a *App) closeFocusedPane() {
	if !a.termOpen || a.termCollapsed {
		return
	}
	a.closeTermPane(a.focusedTermPane())
}

// forgetTermTab drops a closed shell from the roster and the persona map.
func (a *App) forgetTermTab(tv *term.View) {
	a.personaMu.Lock()
	delete(a.personas, tv)
	a.personaMu.Unlock()
	for i, t := range a.termTabs {
		if t == tv {
			a.termTabs = append(a.termTabs[:i], a.termTabs[i+1:]...)
			return
		}
	}
}

// moveTermFocus walks the keyboard to the nearest pane in a direction.
// Direction is (-1,0), (1,0), (0,-1) or (0,1).
func (a *App) moveTermFocus(dx, dy int) {
	cur := a.focusedTermPane()
	if cur == nil {
		return
	}
	from := cur.tv.LastRect
	if from.W <= 0 || from.H <= 0 {
		return
	}
	cx, cy := from.X+from.W/2, from.Y+from.H/2
	var best *termPane
	bestDist := float64(math.MaxFloat32)
	for _, p := range termLeaves(a.termRoot) {
		if p == cur || p.tv == nil {
			continue
		}
		r := p.tv.LastRect
		if r.W <= 0 || r.H <= 0 {
			continue
		}
		x, y := r.X+r.W/2, r.Y+r.H/2
		switch {
		case dx > 0:
			if x <= cx || r.Y+r.H <= from.Y || r.Y >= from.Y+from.H {
				continue
			}
		case dx < 0:
			if x >= cx || r.Y+r.H <= from.Y || r.Y >= from.Y+from.H {
				continue
			}
		case dy > 0:
			if y <= cy || r.X+r.W <= from.X || r.X >= from.X+from.W {
				continue
			}
		case dy < 0:
			if y >= cy || r.X+r.W <= from.X || r.X >= from.X+from.W {
				continue
			}
		default:
			return
		}
		d := float64((x-cx)*(x-cx) + (y-cy)*(y-cy))
		if d < bestDist {
			bestDist = d
			best = p
		}
	}
	if best != nil {
		a.setTermFocus(best)
	}
}

// syncTermFocus notices which pane's canvas owns the keyboard after a
// click and makes it the app's focused pane.
func (a *App) syncTermFocus(c *ui.Context) {
	for _, p := range termLeaves(a.termRoot) {
		if p.tv != nil && c.Focused(p.tv.Self) {
			a.termFocus = p
			a.termView = p.tv
			return
		}
	}
}

// termPaneFaces renders a split tree into the panel's remaining room.
func (a *App) termPaneFaces(c *ui.Context, p *termPane, tk theme, sz metrics) {
	if p == nil {
		return
	}
	limits := ui.SplitLimits{FirstMin: termPaneMinDip, SecondMin: termPaneMinDip}
	switch p.axis {
	case termAxisCols:
		ui.SplitPercent(c, &p.ratio,
			func() { a.termPaneFaces(c, p.first, tk, sz) },
			func() { a.termPaneFaces(c, p.second, tk, sz) },
		).SplitLimits(limits).SplitGap(sz.Gap).FillHeight().Grow(1).MinWidth(0).MinHeight(0)
	case termAxisRows:
		ui.SplitVerticalPercent(c, &p.ratio,
			func() { a.termPaneFaces(c, p.first, tk, sz) },
			func() { a.termPaneFaces(c, p.second, tk, sz) },
		).SplitLimits(ui.SplitLimits{FirstMin: termPaneMinHeightDip, SecondMin: termPaneMinHeightDip}).
			SplitGap(sz.Gap).FillHeight().Grow(1).MinWidth(0).MinHeight(0)
	default:
		a.termPaneFace(c, p, tk, sz)
	}
}

// paneDirLabel is the head's directory fact: the shell's last reported
// cwd, or the directory it started in, with home folded to ~.
func paneDirLabel(tv *term.View) string {
	dir := tv.Cwd()
	if dir == "" {
		dir = tv.StartDir()
	}
	return foldHome(dir)
}

// foldHome shortens a path under the user's home to ~.
func foldHome(dir string) string {
	if dir == "" {
		return ""
	}
	if home, err := os.UserHomeDir(); err == nil && home != "" {
		if dir == home {
			return "~"
		}
		if strings.HasPrefix(dir, home+string(os.PathSeparator)) {
			return "~" + dir[len(home):]
		}
	}
	return dir
}
