package views

// diffoverview.go — the diff's right-hand overview: two lanes mapping
// every change onto the whole file, and a slider that scrolls the viewer
// without taking its keyboard.

import (
	"math"
	"sort"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/editor"

	"github.com/antgroup/hugescm/internal/serow/chrome"
	"github.com/antgroup/hugescm/internal/serow/i18n"
	"github.com/antgroup/hugescm/internal/serow/tokens"
)

// diffLaneWidth is one change lane's width; the overview is two lanes,
// removed on the left and inserted on the right.
const diffLaneWidth = 15

// DiffOverviewW is the overview's width, in DIPs.
const DiffOverviewW = 2 * diffLaneWidth

// DiffCanvas builds the DiffView with its overview lane at the right,
// inside the card face. Scrolling the overview never takes the viewer's
// keyboard.
func DiffCanvas(st *editor.DiffState, tk tokens.Theme, sz tokens.Metrics) ui.Element {
	return chrome.FaceBodyClipped(sz, func() {
		ui.Row().Style(s.Width(s.Fill), s.Height(s.Fill), s.Grow(1), s.MinHeight(0), s.Overflow(s.Clip)).Children(func() {
			body := editor.DiffView(st).Style(s.Width(s.Fill), s.Grow(1), s.MinWidth(0), s.Height(s.Fill))
			bodyW := ui.NewSignal(float32(0))
			ui.AfterFrame(func() {
				if w := body.Bounds().W; w > 0 && w != bodyW.Peek() {
					bodyW.Set(w)
				}
			})
			// The find/go-to bar floats over the diff's top right; the
			// overview yields to it while it is open (its column stays so
			// the diff never reflows) and returns when the bar closes.
			ui.Show(func() bool { return st.BarOpen() }, func() {
				ui.Box().Style(s.Width(DiffOverviewW), s.NoShrink(true), s.Height(s.Fill), s.Background(tk.DiffOverviewBg))
			}, func() {
				track := ui.Box().Style(s.Width(DiffOverviewW), s.NoShrink(true), s.Height(s.Fill), s.Overflow(s.Clip), s.Background(tk.DiffOverviewBg)).KeepFocus().
					Role(ui.RoleScroll).Label(i18n.T("diff overview"))
				// DiffState.OnView runs as a frame lays the diff out with
				// its view elsewhere: keep the slider in step with the
				// editor's scroll by repainting this track alone. Once
				// this track leaves (find bar open, panel unmounted) the
				// callback becomes a no-op so the state never repaints a
				// detached element.
				released := false
				ui.OnCleanup(func() { released = true })
				st.OnView = func() {
					if !released {
						track.Repaint()
					}
				}
				ruler := &diffOverview{diff: st}
				hoverY := ui.NewSignal(float32(-1))
				track.OnPointerMove(func(_, y float32) {
					hoverY.Set(y)
					if ruler.dragging {
						bar := ruler.bar
						bar.Offset = float32(st.ScrollY())
						st.SetScrollY(float64(bar.OffsetAt(y - ruler.grab)))
					}
				})
				track.OnHover(func(in bool) {
					if !in {
						hoverY.Set(-1)
					}
				})
				track.Draw(func(p *ui.Painter, r ui.Rect) {
					ruler.draw(p, r, bodyW.Peek(), hoverY.Peek(), tk)
				})
				track.OnScroll(func(ev ui.ScrollEvent) bool {
					before := st.ScrollY()
					st.SetScrollY(before + float64(ev.DY))
					return st.ScrollY() != before
				})
				track.OnPointer(func(ev ui.PointerEvent) {
					bar := ruler.bar
					bar.Offset = float32(st.ScrollY())
					switch ev.Kind {
					case ui.PointerPress:
						if ev.Button != 0 || !bar.Scrolls() {
							return
						}
						top, length := bar.Thumb()
						ruler.grab = ev.Y - top
						if ruler.grab < 0 || ruler.grab >= length {
							ruler.grab = length / 2
						}
						ruler.dragging = true
						st.SetScrollY(float64(bar.OffsetAt(ev.Y - ruler.grab)))
					case ui.PointerRelease:
						ruler.dragging = false
					}
				})
			})
		})
	}).Style(s.Width(s.Fill), s.Grow(1), s.MinHeight(0))
}

// overviewLayout is what the projected marks were built against: a
// change to any of it re-projects them.
type overviewLayout struct {
	oldVersion, newVersion      uint64
	mode                        editor.DiffLayout
	width, height, split, scale float32
	rowHeight, content          float64
	wrap, comparing             bool
}

// overviewSpan is one change's band in the track, from its top to its
// bottom, in DIPs.
type overviewSpan struct{ top, bottom float32 }

type diffOverview struct {
	diff     *editor.DiffState
	layout   overviewLayout
	marks    [2][]overviewSpan
	bar      ui.Scrollbar
	dragging bool
	grab     float32
}

// draw paints the two change lanes and the slider. marks stay put while
// the layout is unchanged, so the projection runs only on resizes and
// text edits.
func (o *diffOverview) draw(p *ui.Painter, r ui.Rect, width, hoverY float32, tk tokens.Theme) {
	diff := o.diff
	if diff == nil || diff.New == nil || diff.Old == nil {
		return
	}
	view := diff.ViewportHeight()
	if view <= 0 || r.H <= 0 {
		return
	}
	lineHeight := diff.LineHeight
	if lineHeight <= 0 {
		lineHeight = 1.5
	}
	scale := p.Scale()
	rowHeight := math.Round(float64(diff.Font.Size*lineHeight*scale)) / float64(scale)
	content := diff.LineTop(editor.DiffNew, diff.New.LineCount())
	if diff.ScrollPastEnd {
		content += view - rowHeight
	}
	content = max(view, content)
	layout := overviewLayout{
		oldVersion: ui.Untrack(diff.Old.Version), newVersion: ui.Untrack(diff.New.Version), mode: diff.Layout, wrap: diff.Wrap,
		width: width, height: r.H, split: diff.SplitPercent, scale: scale, rowHeight: rowHeight,
		content: content, comparing: ui.Untrack(diff.Comparing),
	}
	if layout != o.layout {
		o.layout = layout
		o.project(diff)
	}
	for lane, c := range []s.Color{tk.DiffOverviewRemoved, tk.DiffOverviewInserted} {
		for _, mark := range o.marks[lane] {
			p.Fill(ui.Rect{
				X: r.X + float32(lane)*diffLaneWidth, Y: r.Y + mark.top,
				W: diffLaneWidth, H: mark.bottom - mark.top,
			}, c, 0)
		}
	}
	o.bar = ui.Scrollbar{
		Box: ui.Rect{H: r.H}, View: float32(view), Content: float32(content), Offset: float32(diff.ScrollY()),
		Style: ui.ScrollbarStyle{Flush: true, MinLength: 20},
	}
	if !o.bar.Scrolls() {
		// Nothing to scroll: a full-height thumb would only wash the
		// change marks it cannot move.
		return
	}
	top, length := o.bar.Thumb()
	c := tk.DiffOverviewSlider
	if o.dragging {
		c = tk.DiffOverviewSliderActive
	} else if hoverY >= top && hoverY < top+length {
		c = tk.DiffOverviewSliderHover
	}
	p.Fill(ui.Rect{X: r.X, Y: r.Y + top, W: r.W, H: length}, c, 0)
}

// project maps every hunk onto both lanes.
func (o *diffOverview) project(diff *editor.DiffState) {
	for i := range o.marks {
		o.marks[i] = o.marks[i][:0]
	}
	for _, h := range ui.Untrack(diff.Hunks) {
		o.mark(diff, editor.DiffOld, h.OldStart, h.OldEnd, h.NewStart, h.NewEnd)
		o.mark(diff, editor.DiffNew, h.NewStart, h.NewEnd, h.OldStart, h.OldEnd)
	}
}

// mark projects one side's changed lines, start to end, onto its lane.
func (o *diffOverview) mark(diff *editor.DiffState, side editor.DiffSide, start, end, otherStart, otherEnd int) {
	if start == end {
		return
	}
	l := o.layout
	first := diff.LineTop(side, start)
	bottom := first + float64(end-start)*l.rowHeight
	if l.wrap {
		// Wrapped rows are not one row per line: read the tops back.
		bottom = diff.LineTop(side, end)
		if l.mode == editor.DiffUnified && side == editor.DiffOld {
			bottom = diff.LineTop(editor.DiffNew, otherStart)
		} else if l.mode == editor.DiffSplit && otherEnd-otherStart > end-start {
			// The next unchanged line includes the alignment gap below
			// the shorter side. Stop at the first unpaired row across it.
			other := editor.DiffNew
			if side == editor.DiffNew {
				other = editor.DiffOld
			}
			last := diff.LineTop(side, end-1)
			next := sort.Search(otherEnd-otherStart, func(i int) bool {
				return diff.LineTop(other, otherStart+i) > last
			})
			if next < otherEnd-otherStart {
				bottom = min(bottom, diff.LineTop(other, otherStart+next))
			}
		}
	}
	span := o.span(first, bottom, l.height, l.content)
	// Tiny, adjacent changes share pixels. Paint each pixel only once so
	// overlapping translucent marks retain the theme's color.
	marks := o.marks[side]
	if n := len(marks); n > 0 && marks[n-1].bottom >= span.top {
		marks[n-1].bottom = max(marks[n-1].bottom, span.bottom)
		return
	}
	o.marks[side] = append(marks, span)
}

// span scales a change's content range to a band of the track, at least
// four DIPs high so that a single changed line still reads, and keeps it
// inside the track.
func (o *diffOverview) span(first, bottom float64, height float32, content float64) overviewSpan {
	factor := float64(height) / content
	center := float32((first + bottom) * factor / 2)
	h := min(height, max(4, float32((bottom-first)*factor)))
	top := max(0, min(center-h/2, height-h))
	return overviewSpan{top, top + h}
}
