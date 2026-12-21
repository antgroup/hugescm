package serow

// termfloatgeom.go holds the float card's geometry, clamping and
// frame-clock animation: the visible rect for each state and the short
// glide between them.

import (
	"github.com/egoist/mygo/ui"

	"github.com/antgroup/hugescm/internal/serow/chrome"
)

// recordTermMetrics caches the window bounds and tab-band height for the
// float card geometry and animations.
func (a *App) recordTermMetrics(c *ui.Context, dark bool, sz metrics) {
	win := c.Size().Peek()
	a.mu.Lock()
	a.dark = dark
	a.termWinW, a.termWinH = win.Width, win.Height
	a.termBandH = chrome.TabBandHeight(sz, c.TitleBar().Peek().Height)
	a.mu.Unlock()
}

// termPaneSeatRect is a pane's whole paper (head plus canvas) where it
// sat before lifting, in window DIPs; the raise and dock animations use
// it as the seat they grow from and shrink back to.
func termPaneSeatRect(p *termPane, sz metrics) ui.Rect {
	if p == nil || p.tv == nil {
		return ui.Rect{}
	}
	r := p.tv.LastRect
	if r.W <= 0 || r.H <= 0 {
		return ui.Rect{}
	}
	return ui.Rect{X: r.X, Y: max(0, r.Y-sz.HeadBtn), W: r.W, H: r.H + sz.HeadBtn}
}

// termFloatMetrics reads the last terminal surface's bounds with the
// defaults newTermFloat uses when a test never painted one.
func (a *App) termFloatMetrics() (winW, winH, bandH float32) {
	a.mu.Lock()
	winW, winH, bandH = a.termWinW, a.termWinH, a.termBandH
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
	return winW, winH, bandH
}

// termFloatTargetRect is the card's resting rect for its current state.
func (a *App) termFloatTargetRect(f *termFloat) ui.Rect {
	winW, winH, bandH := a.termFloatMetrics()
	return termFloatCardRect(f, f.pos.Peek(), f.size.Peek(), winW, winH, bandH, sizes())
}

// termFloatDisplayRect is the rect the card shows this frame: the
// interpolated one while it glides, else the resting target.
func (a *App) termFloatDisplayRect(f *termFloat) ui.Rect {
	if f == nil {
		return ui.Rect{}
	}
	if f.animating {
		return termFloatLerpRect(f.animFrom, f.animTo, f.animProg.Peek())
	}
	return a.termFloatTargetRect(f)
}

// startTermFloatAnim glides the card from from to to; an empty travel
// ends the animation at once.
func (a *App) startTermFloatAnim(f *termFloat, from, to ui.Rect) {
	if f == nil || f.animProg == nil {
		return
	}
	if from == to {
		f.animating = false
		f.animProg.Set(1)
		return
	}
	f.animFrom, f.animTo = from, to
	f.animElapsed = 0
	f.animating = true
	f.animProg.Set(0)
}

// stopTermFloatAnim snaps a gliding card to its target, as a drag begins.
func stopTermFloatAnim(f *termFloat) {
	if f == nil || !f.animating {
		return
	}
	f.animating = false
	if f.animProg != nil {
		f.animProg.Set(1)
	}
}

// tickTermFloat glides the card's rect each frame and lands a pending
// dock when the shrink reaches its seat.
func (a *App) tickTermFloat(fr ui.Frame, c *ui.Context) {
	if len(a.termFloats) == 0 {
		return
	}
	win := c.Size().Peek()
	for _, f := range append([]*termFloat(nil), a.termFloats...) {
		clampTermFloat(f, win.Width, win.Height)
		if f == nil || !f.animating {
			continue
		}
		f.animElapsed += fr.Delta
		if f.animElapsed >= termFloatAnimDur {
			f.animating = false
			f.animProg.Set(1)
			if f.docking {
				f.docking = false
				a.dockTermFloatNow(f)
			}
			continue
		}
		if !f.docking {
			// A window resize mid-glide retargets the resting rect.
			f.animTo = a.termFloatTargetRect(f)
		}
		p := float32(f.animElapsed) / float32(termFloatAnimDur)
		u := 1 - p
		f.animProg.Set(1 - u*u*u)
	}
}

// termFloatLerpRect interpolates two card rects.
func termFloatLerpRect(a, b ui.Rect, t float32) ui.Rect {
	return ui.Rect{
		X: a.X + (b.X-a.X)*t,
		Y: a.Y + (b.Y-a.Y)*t,
		W: a.W + (b.W-a.W)*t,
		H: a.H + (b.H-a.H)*t,
	}
}

// termFloatCardRect is the float card's visible rect in the surface's
// DIPs: the stored rect clamped to the window, the minimized head bar,
// or the maximized content area. It reads state without writing it.
func termFloatCardRect(f *termFloat, pos, dim ui.Point, winW, winH, bandH float32, sz metrics) ui.Rect {
	if f.maximized {
		m := sz.Gap
		return ui.Rect{X: m, Y: bandH + m, W: max(0, winW-2*m), H: max(0, winH-bandH-2*m)}
	}
	w, h := dim.X, dim.Y
	if f.minimized {
		// A minimized float is its head bar; the stored size keeps the
		// expanding seat for the restore.
		h = sz.HeadBtn + 2*sz.HairlineW
	}
	w = min(w, max(0, winW))
	x := max(0, min(pos.X, max(0, winW-w)))
	y := max(0, min(pos.Y, max(0, winH-h)))
	return ui.Rect{X: x, Y: y, W: w, H: h}
}

// clampTermFloat writes the window's bounds back into the float card's
// stored rect: a shrinking window pulls the card and its size inside,
// and a window below the card's minimum lets it shrink to fit.
func clampTermFloat(f *termFloat, winW, winH float32) {
	if f == nil {
		return
	}
	pos, dim := f.pos.Peek(), f.size.Peek()
	w := min(max(dim.X, termFloatMinW), max(0, winW))
	h := min(max(dim.Y, termFloatMinH), max(0, winH))
	if w != dim.X || h != dim.Y {
		f.size.Set(ui.Point{X: w, Y: h})
	}
	x := max(0, min(pos.X, max(0, winW-w)))
	y := max(0, min(pos.Y, max(0, winH-h)))
	if x != pos.X || y != pos.Y {
		f.pos.Set(ui.Point{X: x, Y: y})
	}
}
