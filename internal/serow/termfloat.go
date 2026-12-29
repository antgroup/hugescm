package serow

// termfloat.go owns the terminal form's floating pane group: one card
// per tab that rests above the tiled panes, with its own split tree,
// move/resize grips and maximize toggle. The pane tree, pty lifecycle
// and keyboard routing stay in the app; this file only moves leaves
// between the tiled tree and the float group.

import (
	"fmt"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"github.com/antgroup/hugescm/internal/serow/chrome"
	"github.com/antgroup/hugescm/internal/serow/i18n"
	"github.com/antgroup/hugescm/internal/serow/term"
	"github.com/antgroup/hugescm/internal/serow/ui/terminal"
)

const (
	termFloatMinW float32 = 360
	termFloatMinH float32 = 220
)

// termFloatAnimDur times the float card's transitions: raising, docking,
// maximizing, minimizing and restoring glide instead of snapping.
const termFloatAnimDur = 120 * time.Millisecond

// termFloat is one tab's floating pane group.
type termFloat struct {
	id        uint64
	root      *termPane
	focus     *termPane
	pos       *ui.Signal[ui.Point] // top-left in the surface's DIPs
	size      *ui.Signal[ui.Point]
	maximized bool
	minimized bool
	// docking animates a dock-out before the tree folds back.
	docking bool
	// origin is the docked pane's seat when it lifted, so the raise
	// grows from that seat and the dock shrinks back to it.
	origin ui.Rect
	// The card's visible rect glides from animFrom to animTo while
	// animating; animProg (eased 0..1) wakes the card's style binding.
	animFrom, animTo ui.Rect
	animElapsed      time.Duration
	animating        bool
	animProg         *ui.Signal[float32]
	// The split the leaf came out of, so docking puts its tree back in
	// the same direction and ratio when the tiled tree has not changed.
	dockAxis  termAxis
	dockFirst bool
	dockRatio float32
}

// paneInTree reports whether p is a leaf of root.
func paneInTree(root, p *termPane) bool {
	if root == nil || p == nil {
		return false
	}
	if root == p {
		return true
	}
	if root.axis == termAxisLeaf {
		return false
	}
	return paneInTree(root.first, p) || paneInTree(root.second, p)
}

// tabTermLeaves lists every leaf of the active tab: the tiled tree then
// the floating group's tree.
func (a *App) tabTermLeaves() []*termPane {
	out := termLeaves(a.termRoot)
	for _, f := range a.termFloats {
		if f != nil {
			out = append(out, termLeaves(f.root)...)
		}
	}
	return out
}

// termFloatOf returns the float card holding p, if any.
func (a *App) termFloatOf(p *termPane) *termFloat {
	if p == nil {
		return nil
	}
	for _, f := range a.termFloats {
		if f != nil && paneInTree(f.root, p) {
			return f
		}
	}
	return nil
}

// bringTermFloatToFront moves f to the top of the stacking order.
func (a *App) bringTermFloatToFront(f *termFloat) bool {
	if f == nil {
		return false
	}
	for i, g := range a.termFloats {
		if g != f {
			continue
		}
		if i == len(a.termFloats)-1 {
			return false
		}
		a.termFloats = append(append(a.termFloats[:i], a.termFloats[i+1:]...), f)
		return true
	}
	return false
}

// removeTermFloat drops f's card from the tab's stack.
func (a *App) removeTermFloat(f *termFloat) {
	for i, g := range a.termFloats {
		if g == f {
			a.termFloats = append(a.termFloats[:i], a.termFloats[i+1:]...)
			return
		}
	}
}

// firstTabTermLeaf returns the tab's first pane: tiled first, then the
// float cards bottom to top.
func (a *App) firstTabTermLeaf() *termPane {
	if p := firstTermLeaf(a.termRoot); p != nil {
		return p
	}
	for _, f := range a.termFloats {
		if f != nil {
			if p := firstTermLeaf(f.root); p != nil {
				return p
			}
		}
	}
	return nil
}

// termLeafPlacement records the direct parent split a leaf sits in, so a
// dock restores the same axis and ratio.
func termLeafPlacement(root, target *termPane) (axis termAxis, first bool, ratio float32, ok bool) {
	if root == nil || root == target || root.axis == termAxisLeaf {
		return 0, false, 0, false
	}
	if root.first == target {
		return root.axis, true, root.ratio.Peek(), true
	}
	if root.second == target {
		return root.axis, false, root.ratio.Peek(), true
	}
	if axis, first, ratio, ok := termLeafPlacement(root.first, target); ok {
		return axis, first, ratio, true
	}
	return termLeafPlacement(root.second, target)
}

// newTermFloat builds a float group around one leaf, centered in the
// terminal content area.
func (a *App) newTermFloat(root *termPane, axis termAxis, first bool, ratio float32) *termFloat {
	a.mu.Lock()
	winW, winH, bandH := a.termWinW, a.termWinH, a.termBandH
	a.mu.Unlock()
	if winW <= 0 {
		winW = 1000
	}
	if winH <= 0 {
		winH = 700
	}
	if bandH <= 0 {
		bandH = 40
	}
	sz := sizes()
	w := min(max(winW*0.58, 420), 760)
	h := min(max(winH*0.48, 280), 540)
	// A window smaller than the card's minimum still gets a card that
	// fits inside it instead of overflowing the window.
	w = min(w, max(0, winW-2*sz.Gap))
	h = min(h, max(0, winH-bandH-2*sz.Gap))
	stagger := float32(len(a.termFloats)%5) * 24
	x := max(0, min((winW-w)/2+stagger, max(0, winW-w)))
	y := max(bandH, min(bandH+(winH-bandH-h)/2+stagger, max(bandH, winH-h)))
	a.termFloatSeq++
	return &termFloat{
		id:   a.termFloatSeq,
		root: root, focus: root,
		pos:       ui.NewSignal(ui.Point{X: x, Y: y}),
		size:      ui.NewSignal(ui.Point{X: w, Y: h}),
		animProg:  ui.NewSignal(float32(1)),
		dockAxis:  axis,
		dockFirst: first,
		dockRatio: ratio,
	}
}

// togglePaneFloat floats a tiled pane into its own card, or docks the
// card p lives in.
func (a *App) togglePaneFloat(p *termPane) {
	if (a.surface != surfaceTerminal && a.surface != surfaceFull) || p == nil || p.tv == nil {
		return
	}
	if f := a.termFloatOf(p); f != nil {
		a.dockTermFloat(f)
		return
	}
	if len(termLeaves(a.termRoot)) <= 1 {
		return
	}
	a.floatTermPane(p)
}

// floatPaneKey is the float shortcut's frame-key entry.
func (a *App) floatPaneKey() {
	if a.termPaneHasKeys() {
		a.floatFocusedPane()
	}
}

// floatFocusedPane is the shortcut's entry.
func (a *App) floatFocusedPane() {
	if a.surface != surfaceTerminal && a.surface != surfaceFull {
		return
	}
	p := a.focusedTermPane()
	if p == nil {
		return
	}
	a.togglePaneFloat(p)
}

// floatTermPane lifts a tiled leaf into a fresh float card.
func (a *App) floatTermPane(p *termPane) {
	if (a.surface != surfaceTerminal && a.surface != surfaceFull) || p == nil || p.tv == nil {
		return
	}
	if len(termLeaves(a.termRoot)) <= 1 {
		return
	}
	if !paneInTree(a.termRoot, p) {
		return
	}
	if a.termPaneZoom == p {
		a.termPaneZoom = nil
	}
	axis, first, ratio, placed := termLeafPlacement(a.termRoot, p)
	newRoot, _ := removeTermLeaf(a.termRoot, p)
	a.termRoot = newRoot
	if !placed {
		axis, first, ratio = termAxisCols, false, 50
	}
	f := a.newTermFloat(p, axis, first, ratio)
	f.origin = termPaneSeatRect(p, sizes())
	a.termFloats = append(a.termFloats, f)
	from := f.origin
	if from.W <= 0 || from.H <= 0 {
		from = a.termFloatTargetRect(f)
	}
	a.startTermFloatAnim(f, from, a.termFloatTargetRect(f))
	a.termFocus = p
	a.termView = p.tv
	p.tv.FocusCanvas()
	a.wakePersonaBeat()
	a.invalidate()
}

// dockTermFloat folds one float card back into the tiled tree; when the
// card has a source seat it shrinks back to it first.
func (a *App) dockTermFloat(f *termFloat) {
	if f == nil || f.root == nil || f.docking {
		return
	}
	if f.origin.W <= 0 || f.origin.H <= 0 || f.animProg == nil {
		a.dockTermFloatNow(f)
		return
	}
	from := a.termFloatDisplayRect(f)
	f.docking = true
	a.startTermFloatAnim(f, from, f.origin)
	if !f.animating {
		f.docking = false
		a.dockTermFloatNow(f)
	}
}

// dockTermFloatNow performs the tree merge behind the dock.
func (a *App) dockTermFloatNow(f *termFloat) {
	if f == nil || f.root == nil {
		return
	}
	if a.termRoot == nil {
		a.termRoot = f.root
	} else {
		axis := f.dockAxis
		if axis != termAxisCols && axis != termAxisRows {
			axis = termAxisCols
		}
		ratio := f.dockRatio
		if ratio <= 0 || ratio >= 100 {
			ratio = 50
		}
		first, second := a.termRoot, f.root
		if f.dockFirst {
			first, second = f.root, a.termRoot
		}
		a.termRoot = &termPane{
			id: a.nextTermPaneID(), axis: axis,
			ratio: ui.NewSignal[float32](ratio),
			first: first, second: second,
		}
	}
	a.removeTermFloat(f)
	if a.termFocus == nil || a.termFocus.tv == nil {
		if p := a.firstTabTermLeaf(); p != nil {
			a.termFocus = p
			a.termView = p.tv
		}
	}
	if a.termFocus != nil && a.termFocus.tv != nil {
		a.termFocus.tv.FocusCanvas()
	}
	a.wakePersonaBeat()
	a.invalidate()
}

// toggleTermFloatMaximize flips the float card between its rect and the
// terminal content area; maximizing lifts a minimized card.
func (a *App) toggleTermFloatMaximize(f *termFloat) {
	if f == nil || f.docking {
		return
	}
	from := a.termFloatDisplayRect(f)
	f.maximized = !f.maximized
	if f.maximized {
		f.minimized = false
	}
	a.startTermFloatAnim(f, from, a.termFloatTargetRect(f))
	a.invalidate()
}

// toggleTermFloatMinimize folds the float card down to its head bar, or
// restores the card's rect; minimizing lifts a maximized card.
func (a *App) toggleTermFloatMinimize(f *termFloat) {
	if f == nil || f.docking {
		return
	}
	from := a.termFloatDisplayRect(f)
	f.minimized = !f.minimized
	if f.minimized {
		f.maximized = false
	}
	a.startTermFloatAnim(f, from, a.termFloatTargetRect(f))
	a.invalidate()
}

// workbenchFloats renders the workbench's float cards over the window
// while its terminal panel is open, unfolded and not on the diagnostics page.
func (a *App) workbenchFloats(tk theme, sz metrics, hidden bool) {
	if a.surface != surfaceFull || !a.termOpen || a.termCollapsed || hidden {
		return
	}
	a.terminalFloats(tk, sz)
}

// terminalFloats renders the tab's float cards bottom to top over the
// tiled surface.
func (a *App) terminalFloats(tk theme, sz metrics) {
	for _, f := range a.termFloats {
		if f != nil && f.root != nil {
			a.termFloatCard(f, tk, sz)
		}
	}
}

// termFloatCard renders one float card.
func (a *App) termFloatCard(f *termFloat, tk theme, sz metrics) {
	if f == nil || f.root == nil {
		return
	}
	leaves := termLeaves(f.root)
	if len(leaves) == 0 {
		return
	}
	c := ui.Current()
	sizeR := c.Size()
	bar := c.TitleBar()
	win := func() (float32, float32) {
		s := sizeR.Peek()
		return s.Width, s.Height
	}
	// The card wears its shell's paper and a foreground rim: quieter
	// when another pane holds the focus, bolder when the card does.
	paper, rim := tk.Surface, tk.HairlineStrong
	if leaf := firstTermLeaf(f.root); leaf != nil && leaf.tv != nil {
		paper = leaf.tv.Theme.BG
		rim = leaf.tv.Theme.FG.Alpha(0.22)
		if a.termFocus != nil && paneInTree(f.root, a.termFocus) {
			rim = leaf.tv.Theme.FG.Alpha(0.38)
		}
	}
	card := ui.Column().Key(fmt.Sprintf("term-float-%d", f.id)).Label(i18n.T("Floated terminal pane")).
		Style(
			s.Position(s.Absolute),
			s.Background(paper),
			s.BorderWidth(sz.HairlineW),
			s.BorderColor(rim),
			s.Radius(sz.SheetRadius),
			s.Overflow(s.Clip),
			s.Dynamic(func() s.Attr {
				winSize := sizeR.Get()
				bh := chrome.TabBandHeight(sz, bar.Get().Height)
				r := termFloatCardRect(f, f.pos.Get(), f.size.Get(), winSize.Width, winSize.Height, bh, sz)
				if prog := f.animProg.Get(); f.animating {
					r = termFloatLerpRect(f.animFrom, f.animTo, prog)
				}
				return s.Of(s.Left(r.X), s.Top(r.Y), s.Width(r.W), s.Height(r.H))
			}),
		)
	card = chrome.FloatShadow(card, tk.Dark)
	card.Children(func() {
		ui.Row().Style(s.Grow(1), s.Width(s.Fill), s.MinWidth(0), s.MinHeight(0)).Children(func() {
			if f.minimized {
				// The folded card shows its active leaf's head only.
				leaf := f.focus
				if leaf == nil || !paneInTree(f.root, leaf) {
					leaf = firstTermLeaf(f.root)
				}
				if leaf != nil {
					a.termFloatFace(leaf, f, tk, sz, true)
				}
				return
			}
			a.termFloatFaces(f.root, f, tk, sz)
		})
		if !f.maximized && !f.minimized {
			for _, e := range []floatEdge{floatEdgeN, floatEdgeS, floatEdgeE, floatEdgeW, floatEdgeNW, floatEdgeNE, floatEdgeSW, floatEdgeSE} {
				a.floatResizeGrip(e, f, win)
			}
		}
	})
}

// termFloatFaces renders a float group's split tree.
func (a *App) termFloatFaces(p *termPane, f *termFloat, tk theme, sz metrics) {
	if p == nil {
		return
	}
	limits := ui.SplitLimits{FirstMin: termPaneMinDip, SecondMin: termPaneMinDip}
	switch p.axis {
	case termAxisCols:
		ui.SplitPercent(p.ratio,
			func() { a.termFloatFaces(p.first, f, tk, sz) },
			func() { a.termFloatFaces(p.second, f, tk, sz) },
		).Limits(limits).Style(s.Height(s.Fill), s.Grow(1), s.MinWidth(0), s.MinHeight(0))
	case termAxisRows:
		ui.SplitVerticalPercent(p.ratio,
			func() { a.termFloatFaces(p.first, f, tk, sz) },
			func() { a.termFloatFaces(p.second, f, tk, sz) },
		).Limits(ui.SplitLimits{FirstMin: termPaneMinHeightDip, SecondMin: termPaneMinHeightDip}).
			Style(s.Height(s.Fill), s.Grow(1), s.MinWidth(0), s.MinHeight(0))
	default:
		a.termFloatFace(p, f, tk, sz, false)
	}
}

// termFloatFace renders one leaf inside a float group: a flush paper
// whose head carries the split, float, maximize, search and close verbs
// and drags the card by its identity area.
func (a *App) termFloatFace(p *termPane, f *termFloat, tk theme, sz metrics, folded bool) {
	tv := p.tv
	if tv == nil {
		return
	}
	tv.SetChrome(term.Chrome{
		Accent: tk.Accent, AccentBorder: tk.AccentBorder, HairlineStrong: tk.HairlineStrong,
		BlockRadius: sz.BlockRadius, HairlineW: sz.HairlineW,
		OpenURL: a.openExternalURL,
	})
	tv.SetCanvasRadius(0)
	ch := terminal.Chrome{Theme: tk, Metrics: sz}
	body := func() { tv.View().Style(s.Width(s.Fill), s.Height(s.Fill)) }
	per := a.panePersona(tv)
	focused := a.termFocus == p || (a.termFocus == nil && firstTermLeaf(f.root) == p)
	focusFloat := func() {
		lp := f.focus
		if lp == nil || lp.tv == nil || !paneInTree(f.root, lp) {
			lp = firstTermLeaf(f.root)
		}
		if lp != nil {
			a.setTermFocus(lp)
		}
	}
	terminal.SplitPane(ch, terminal.PaneHost{
		ID: p.id, Icon: per.icon, IconInk: per.ink,
		Name: a.paneName(tv), Dir: a.paneDir(tv),
		Paper: tv.Theme.BG, Ink: tv.Theme.FG,
		Focused: focused, Exited: tv.Exited.Load(), Exit: tv.ExitMark(),
		CanSplit:   len(a.tabTermLeaves()) < termMaxPanes && !f.maximized,
		SearchOpen: tv.SearchOpenNow,
		Flush:      true, Floated: true, Maximized: f.maximized,
		Folded: folded, Minimized: f.minimized,
		Keys: terminal.PaneKeys{
			SplitRight: a.keyHint("split_right"),
			SplitDown:  a.keyHint("split_down"),
			Float:      a.keyHint("float_pane"),
			Zoom:       a.keyHint("zoom_pane"),
			Search:     a.keyHint("terminal_search"),
			Close:      a.keyHint("close_pane"),
		},
		Body: body,
		Find: func(anchor ui.Element) {
			a.termSearchFloat(tk, sz, tv, anchor, sz.HeadBtn)
		},
		SplitRight:     func() { a.splitTermPane(p, termAxisCols) },
		SplitDown:      func() { a.splitTermPane(p, termAxisRows) },
		ToggleFloat:    func() { focusFloat(); a.dockTermFloat(f) },
		ToggleMaximize: func() { focusFloat(); a.toggleTermFloatMaximize(f) },
		ToggleMinimize: func() { focusFloat(); a.toggleTermFloatMinimize(f) },
		DragHeader: func(el ui.Element) ui.Element {
			return a.floatDragHeader(el, f, p, winSizeOf(ui.Current()))
		},
		ToggleSearch: func() {
			a.setTermFocus(p)
			if tv.SearchOpenNow() {
				tv.CloseSearch()
			} else {
				tv.OpenSearch()
			}
		},
		Close:   func() { a.closeTermPane(p) },
		Restart: func() { a.restartTermPane(p) },
	})
}

// winSizeOf captures the live window size for pointer handlers.
func winSizeOf(c *ui.Context) func() (float32, float32) {
	sizeR := c.Size()
	return func() (float32, float32) {
		s := sizeR.Peek()
		return s.Width, s.Height
	}
}

// floatDragHeader makes a pane head drag the float card; a press on a
// head button hits the button, not the head. DragAxis claims both axes
// so a touch drag moves the card instead of panning what surrounds it.
func (a *App) floatDragHeader(el ui.Element, f *termFloat, p *termPane, win func() (float32, float32)) ui.Element {
	var dragging bool
	var start, base ui.Point
	return el.DragAxis().OnPointer(func(ev ui.PointerEvent) {
		switch ev.Kind {
		case ui.PointerPress:
			if ev.Button != 0 || f.docking {
				return
			}
			if p != nil && p.tv != nil && a.termFocus != p {
				a.setTermFocus(p)
			} else if a.bringTermFloatToFront(f) {
				a.invalidate()
			}
			if ev.Clicks >= 2 {
				a.toggleTermFloatMaximize(f)
				return
			}
			if f.maximized {
				return
			}
			stopTermFloatAnim(f)
			dragging = true
			start, base = ev.Window, f.pos.Peek()
		case ui.PointerMove:
			if !dragging || f.maximized {
				return
			}
			winW, winH := win()
			dim := f.size.Peek()
			h := dim.Y
			if f.minimized {
				h = sizes().HeadBtn + 2*sizes().HairlineW
			}
			w := min(dim.X, max(0, winW))
			x := base.X + ev.Window.X - start.X
			y := base.Y + ev.Window.Y - start.Y
			x = max(0, min(x, max(0, winW-w)))
			y = max(0, min(y, max(0, winH-h)))
			f.pos.Set(ui.Point{X: x, Y: y})
		case ui.PointerRelease, ui.PointerCancel:
			dragging = false
		}
	})
}

// floatEdge names one resize edge or corner of the float card.
type floatEdge uint8

const (
	floatEdgeN floatEdge = iota
	floatEdgeS
	floatEdgeE
	floatEdgeW
	floatEdgeNW
	floatEdgeNE
	floatEdgeSW
	floatEdgeSE
)

// dragAxes is the edge's resize direction: one axis on straight
// edges, both on corners, matching what resizeFloatBox reads.
func (e floatEdge) dragAxes() []s.Axis {
	switch e {
	case floatEdgeN, floatEdgeS:
		return []s.Axis{s.Vertical}
	case floatEdgeE, floatEdgeW:
		return []s.Axis{s.Horizontal}
	default:
		return nil
	}
}

func (e floatEdge) name() string {
	switch e {
	case floatEdgeN:
		return "n"
	case floatEdgeS:
		return "s"
	case floatEdgeE:
		return "e"
	case floatEdgeW:
		return "w"
	case floatEdgeNW:
		return "nw"
	case floatEdgeNE:
		return "ne"
	case floatEdgeSW:
		return "sw"
	}
	return "se"
}

// floatEdgeAttrs lays one edge or corner grip on the card.
func floatEdgeAttrs(edge floatEdge, thickness, corner float32) []s.Attr {
	attrs := []s.Attr{s.Position(s.Absolute)}
	switch edge {
	case floatEdgeN:
		attrs = append(attrs, s.Top(0), s.Left(corner), s.Right(corner), s.Height(thickness), s.Cursor(s.CursorResizeNS))
	case floatEdgeS:
		attrs = append(attrs, s.Bottom(0), s.Left(corner), s.Right(corner), s.Height(thickness), s.Cursor(s.CursorResizeNS))
	case floatEdgeE:
		attrs = append(attrs, s.Right(0), s.Top(corner), s.Bottom(corner), s.Width(thickness), s.Cursor(s.CursorResizeEW))
	case floatEdgeW:
		attrs = append(attrs, s.Left(0), s.Top(corner), s.Bottom(corner), s.Width(thickness), s.Cursor(s.CursorResizeEW))
	case floatEdgeNW:
		attrs = append(attrs, s.Left(0), s.Top(0), s.Width(corner), s.Height(corner), s.Cursor(s.CursorResizeNWSE))
	case floatEdgeNE:
		attrs = append(attrs, s.Right(0), s.Top(0), s.Width(corner), s.Height(corner), s.Cursor(s.CursorResizeNESW))
	case floatEdgeSW:
		attrs = append(attrs, s.Left(0), s.Bottom(0), s.Width(corner), s.Height(corner), s.Cursor(s.CursorResizeNESW))
	case floatEdgeSE:
		attrs = append(attrs, s.Right(0), s.Bottom(0), s.Width(corner), s.Height(corner), s.Cursor(s.CursorResizeNWSE))
	}
	return attrs
}

// resizeFloatBox applies one resize drag to the card's base rect,
// clamping it to the window and its minimum size.
func resizeFloatBox(edge floatEdge, basePos, baseSize ui.Point, dx, dy, winW, winH float32) (ui.Point, ui.Point) {
	pos, dim := basePos, baseSize
	if edge == floatEdgeW || edge == floatEdgeNW || edge == floatEdgeSW {
		right := basePos.X + baseSize.X
		minW := min(termFloatMinW, right)
		pos.X = max(0, min(basePos.X+dx, right-minW))
		dim.X = right - pos.X
	}
	if edge == floatEdgeE || edge == floatEdgeNE || edge == floatEdgeSE {
		room := max(0, winW-basePos.X)
		minW := min(termFloatMinW, room)
		dim.X = max(minW, min(baseSize.X+dx, room))
	}
	if edge == floatEdgeN || edge == floatEdgeNW || edge == floatEdgeNE {
		bottom := basePos.Y + baseSize.Y
		minH := min(termFloatMinH, bottom)
		pos.Y = max(0, min(basePos.Y+dy, bottom-minH))
		dim.Y = bottom - pos.Y
	}
	if edge == floatEdgeS || edge == floatEdgeSW || edge == floatEdgeSE {
		room := max(0, winH-basePos.Y)
		minH := min(termFloatMinH, room)
		dim.Y = max(minH, min(baseSize.Y+dy, room))
	}
	return pos, dim
}

// floatResizeGrip adds one invisible resize zone along the card's edge.
func (a *App) floatResizeGrip(edge floatEdge, f *termFloat, win func() (float32, float32)) {
	const thickness float32 = 6
	const corner float32 = 12
	var active bool
	var start, basePos, baseSize ui.Point
	box := ui.Box().Key(fmt.Sprintf("term-float-grip-%d-%s", f.id, edge.name())).
		Style(floatEdgeAttrs(edge, thickness, corner)...).
		DragAxis(edge.dragAxes()...)
	box.OnPointer(func(ev ui.PointerEvent) {
		switch ev.Kind {
		case ui.PointerPress:
			if ev.Button != 0 || f.maximized || f.docking {
				return
			}
			if a.bringTermFloatToFront(f) {
				a.invalidate()
			}
			stopTermFloatAnim(f)
			active = true
			start, basePos, baseSize = ev.Window, f.pos.Peek(), f.size.Peek()
		case ui.PointerMove:
			if !active || f.maximized {
				return
			}
			winW, winH := win()
			pos, dim := resizeFloatBox(edge, basePos, baseSize,
				ev.Window.X-start.X, ev.Window.Y-start.Y, winW, winH)
			f.pos.Set(pos)
			f.size.Set(dim)
		case ui.PointerRelease, ui.PointerCancel:
			active = false
		}
	})
}
