package serow

// termsplit.go — the terminal's pane tree: leaves are shells, splits are
// percentage splits the user drags. The editor above stays one surface;
// the terminal inside the panel is the only place panes live.

import (
	"math"
	"os"
	"strings"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"github.com/antgroup/hugescm/internal/serow/tasks"
	"github.com/antgroup/hugescm/internal/serow/term"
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
	id      uint64
	axis    termAxis
	ratio   *ui.Signal[float32] // the first child's percentage; 50 on a new split
	first   *termPane
	second  *termPane
	tv      *term.View
	profile string // the named profile the leaf was spawned with; "" = default
	// startDir pins the directory a leaf spawned for a directory-history
	// pick starts in; "" keeps the usual start-dir policy.
	startDir string
	// history is a saved display a restored leaf has not spawned yet.
	history *term.History
	// resume is an OSC 7577 record a restored leaf has not spawned yet.
	resume *resumeRecord
	// task makes this leaf a task terminal running a resolved command.
	task *tasks.Spec
	// scan collects problemMatcher hits from the task's output; nil for
	// plain shells and tasks without matchers.
	scan *tasks.ProblemScanner
}

// termPaneHasKeys reports whether a terminal pane owns the keyboard, so
// the split chords stay out of the shell's way everywhere else.
func (a *App) termPaneHasKeys() bool {
	if !a.termOpen || a.termCollapsed {
		return false
	}
	tv := a.termView
	return tv != nil && tv.Self.Focused()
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
	for _, q := range a.tabTermLeaves() {
		if q.tv != nil && q != p {
			q.tv.DropCanvasFocus()
		}
	}
	a.termFocus = p
	a.termView = p.tv
	if f := a.termFloatOf(p); f != nil {
		f.focus = p
		a.bringTermFloatToFront(f)
	}
	p.tv.FocusCanvas()
	a.wakePersonaBeat()
	a.invalidate()
}

// splitTermPane divides one leaf, spawning the new shell according to
// the split_cwd policy. The new pane takes the keyboard.
func (a *App) splitTermPane(p *termPane, axis termAxis) {
	a.splitTermPaneWithProfile(p, axis, "")
}

// splitTermPaneWithProfile is splitTermPane for a named profile ("" =
// the effective default).
func (a *App) splitTermPaneWithProfile(p *termPane, axis termAxis, profile string) {
	a.splitTermPaneAtDir(p, axis, profile, "")
}

// splitTermPaneAtDir divides one leaf, spawning the new shell in dir
// when it names one ("" keeps the split_cwd policy). The new pane takes
// the keyboard.
func (a *App) splitTermPaneAtDir(p *termPane, axis termAxis, profile, dir string) {
	if p == nil || p.tv == nil || axis == termAxisLeaf {
		return
	}
	if len(a.tabTermLeaves()) >= termMaxPanes {
		return
	}
	resolveDir := dir
	if resolveDir == "" {
		resolveDir = a.splitStartDir(p)
	}
	leaf := &termPane{id: a.nextTermPaneID(), profile: profile, startDir: dir}
	leaf.tv = a.newTermViewWithProfile(resolveDir, nil, nil, profile)
	leaf.tv.Restart = func() { a.restartTermPane(leaf) }
	split := &termPane{id: a.nextTermPaneID(), axis: axis, ratio: ui.NewSignal[float32](50), first: p, second: leaf}
	if f := a.termFloatOf(p); f != nil {
		f.root = replaceTermLeaf(f.root, p, split)
	} else {
		a.termRoot = replaceTermLeaf(a.termRoot, p, split)
		// Splitting the zoomed pane leaves the zoom, as the split picker
		// would: both fresh panes show.
		a.termPaneZoom = nil
	}
	a.setTermFocus(leaf)
	a.invalidate()
}

// splitFocusedPane is the head buttons' and shortcuts' entry.
func (a *App) splitFocusedPane(axis termAxis) {
	a.splitFocusedPaneWithProfile(axis, "")
}

// splitFocusedPaneWithProfile is splitFocusedPane with a named profile.
func (a *App) splitFocusedPaneWithProfile(axis termAxis, profile string) {
	if !a.termOpen || a.termCollapsed {
		return
	}
	a.splitTermPaneWithProfile(a.focusedTermPane(), axis, profile)
}

// closeTermPane closes one pane. Its shell is killed; the last pane's
// close folds the panel instead, keeping the shell as the panel close
// always has.
func (a *App) closeTermPane(p *termPane) {
	if p == nil || p.tv == nil {
		return
	}
	if len(a.tabTermLeaves()) <= 1 {
		if p.task != nil && a.surface != surfaceTerminal {
			a.discardLastTaskPane(p)
			return
		}
		a.closeLastTermPane()
		return
	}
	if p.task != nil {
		if a.taskTab != nil {
			a.clearTaskState()
		} else if a.Host != nil {
			a.Host.removeTaskRun(a, p)
		}
	}
	wasFocus := a.termFocus == p
	if a.termPaneZoom == p {
		a.termPaneZoom = nil
	}
	old := p.tv
	old.Close()
	a.forgetTermTab(old)
	if f := a.termFloatOf(p); f != nil {
		a.closeFloatingTermPane(p, f, wasFocus)
		return
	}
	root, sibling := removeTermLeaf(a.termRoot, p)
	a.termRoot = root
	if a.termPaneZoom != nil && !paneInTree(a.termRoot, a.termPaneZoom) {
		a.termPaneZoom = nil
	}
	if root == nil {
		// A float card still holds the tab's panes.
		if next := a.firstTabTermLeaf(); next != nil {
			a.focusAfterTermPaneClose(wasFocus, p, next)
		} else {
			a.termFocus, a.termView = nil, nil
		}
		a.wakePersonaBeat()
		a.invalidate()
		return
	}
	a.focusAfterTermPaneClose(wasFocus, p, sibling)
	a.wakePersonaBeat()
	a.invalidate()
}

// closeLastTermPane handles the last pane's close: the terminal form
// ends its tab, the workbench folds its panel instead.
func (a *App) closeLastTermPane() {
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
}

// discardLastTaskPane closes the workbench's last remaining pane when it
// is a task: the shell is killed, the task registration dropped, and the
// panel folded away.
func (a *App) discardLastTaskPane(p *termPane) {
	if p == nil {
		return
	}
	old := p.tv
	p.tv = nil
	if old != nil {
		old.Close()
		a.forgetTermTab(old)
	}
	if a.Host != nil {
		a.Host.removeTaskRun(a, p)
	}
	if f := a.termFloatOf(p); f != nil {
		a.removeTermFloat(f)
	} else {
		a.termRoot = nil
		a.termFocus, a.termView = nil, nil
	}
	a.termPaneZoom = nil
	if len(a.tabTermLeaves()) == 0 {
		a.termRoot, a.termFocus, a.termView = nil, nil, nil
		a.termFloats = nil
		a.termOpen, a.termZoom, a.termCollapsed = false, false, false
		a.focusComposer = true
	}
	a.wakePersonaBeat()
	a.invalidate()
}

// closeFloatingTermPane removes p from its float card, dropping an empty
// card and keeping the focus on a surviving sibling.
func (a *App) closeFloatingTermPane(p *termPane, f *termFloat, wasFocus bool) {
	root, sibling := removeTermLeaf(f.root, p)
	f.root = root
	if root == nil {
		a.removeTermFloat(f)
		a.focusAfterTermPaneClose(wasFocus, p, a.firstTabTermLeaf())
	} else {
		if f.focus == p || !paneInTree(root, f.focus) {
			f.focus = sibling
		}
		a.focusAfterTermPaneClose(wasFocus, p, sibling)
	}
	a.wakePersonaBeat()
	a.invalidate()
}

// focusAfterTermPaneClose hands the keyboard to sibling when the closed
// pane held it (or focus was empty), else keeps the current pane's canvas
// focused.
func (a *App) focusAfterTermPaneClose(wasFocus bool, closed, sibling *termPane) {
	if sibling != nil && sibling.tv != nil && (wasFocus || a.termFocus == closed || a.termFocus == nil) {
		a.termFocus = sibling
		a.termView = sibling.tv
		sibling.tv.FocusCanvas()
	} else if a.termFocus != nil && a.termFocus.tv != nil {
		a.termFocus.tv.FocusCanvas()
	}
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
	if tv != nil && tv.ResumeID != "" {
		a.resumeDrop(tv.ResumeID)
	}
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
	if a.zoomedTermPane() != nil {
		return // a zoomed pane alone owns the tiled area
	}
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
	for _, p := range a.tabTermLeaves() {
		if p == cur || p.tv == nil {
			continue
		}
		r := p.tv.LastRect
		if r.W <= 0 || r.H <= 0 || !paneInDirection(from, r, dx, dy) {
			continue
		}
		x, y := r.X+r.W/2, r.Y+r.H/2
		if d := float64((x-cx)*(x-cx) + (y-cy)*(y-cy)); d < bestDist {
			bestDist = d
			best = p
		}
	}
	if best != nil {
		a.setTermFocus(best)
	}
}

// paneInDirection reports whether r lies in the direction (dx,dy) from
// from, inside the band the walk allows.
func paneInDirection(from, r ui.Rect, dx, dy int) bool {
	cx, cy := from.X+from.W/2, from.Y+from.H/2
	x, y := r.X+r.W/2, r.Y+r.H/2
	switch {
	case dx > 0:
		return x > cx && r.Y+r.H > from.Y && r.Y < from.Y+from.H
	case dx < 0:
		return x < cx && r.Y+r.H > from.Y && r.Y < from.Y+from.H
	case dy > 0:
		return y > cy && r.X+r.W > from.X && r.X < from.X+from.W
	case dy < 0:
		return y < cy && r.X+r.W > from.X && r.X < from.X+from.W
	}
	return false
}

// syncTermFocus notices which pane's canvas owns the keyboard after a
// click and makes it the app's focused pane.
func (a *App) syncTermFocus() {
	for _, p := range a.tabTermLeaves() {
		if p.tv != nil && p.tv.Self.Focused() {
			a.termFocus = p
			a.termView = p.tv
			if f := a.termFloatOf(p); f != nil {
				f.focus = p
				if len(a.termFloats) == 0 || a.termFloats[len(a.termFloats)-1] != f {
					a.bringTermFloatToFront(f)
					a.invalidate()
				}
			}
			return
		}
	}
}

// termPaneFaces renders a split tree into the panel's remaining room.
func (a *App) termPaneFaces(p *termPane, tk theme, sz metrics) {
	if p == nil {
		return
	}
	limits := ui.SplitLimits{FirstMin: termPaneMinDip, SecondMin: termPaneMinDip}
	switch p.axis {
	case termAxisCols:
		ui.SplitPercent(p.ratio,
			func() { a.termPaneFaces(p.first, tk, sz) },
			func() { a.termPaneFaces(p.second, tk, sz) },
		).Limits(limits).Gap(sz.Gap).Style(s.Height(s.Fill), s.Grow(1), s.MinWidth(0), s.MinHeight(0))
	case termAxisRows:
		ui.SplitVerticalPercent(p.ratio,
			func() { a.termPaneFaces(p.first, tk, sz) },
			func() { a.termPaneFaces(p.second, tk, sz) },
		).Limits(ui.SplitLimits{FirstMin: termPaneMinHeightDip, SecondMin: termPaneMinHeightDip}).
			Gap(sz.Gap).Style(s.Height(s.Fill), s.Grow(1), s.MinWidth(0), s.MinHeight(0))
	default:
		a.termPaneFace(p, tk, sz)
	}
}

// paneDirLabel is the head's directory fact: the shell's last reported
// cwd, or the directory it started in, with home folded to ~.
func paneDirLabel(tv *term.View) string {
	dir := tv.CWD()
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
