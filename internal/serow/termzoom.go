package serow

// termzoom.go owns the docked pane's maximize state: the focused tiled
// pane fills the tiled area, its siblings wait hidden in the tree, and a
// second toggle restores the split. Floating panes maximize their card
// through termfloat instead.

// zoomedTermPane returns the active tab's zoomed tiled pane when it still
// belongs to the tiled tree.
func (a *App) zoomedTermPane() *termPane {
	if a.termPaneZoom != nil && paneInTree(a.termRoot, a.termPaneZoom) {
		return a.termPaneZoom
	}
	return nil
}

// toggleTermPaneZoom fills the tiled area with p, or restores the split.
// A lone tiled pane has no split to fill and stays put.
func (a *App) toggleTermPaneZoom(p *termPane) {
	if p == nil || p.tv == nil || !paneInTree(a.termRoot, p) {
		return
	}
	if a.zoomedTermPane() == p {
		a.termPaneZoom = nil
		a.invalidate()
		return
	}
	if len(termLeaves(a.termRoot)) <= 1 {
		return
	}
	a.termPaneZoom = p
	a.setTermFocus(p)
}

// zoomFocusedPane is the zoom shortcut's entry: a floating pane toggles
// its card's maximize, a docked pane toggles the pane zoom.
func (a *App) zoomFocusedPane() {
	if !a.termOpen || a.termCollapsed {
		return
	}
	p := a.focusedTermPane()
	if p == nil {
		return
	}
	if f := a.termFloatOf(p); f != nil {
		a.toggleTermFloatMaximize(f)
		return
	}
	a.toggleTermPaneZoom(p)
}
