package views

// tabs.go — the main pane's file-tab strip: the shelf ink, the scrolling
// seat layout, the per-seat chip anatomy and the reveal-once rule. The
// app pre-measures each seat's label/width (its fonts and fit rules) and
// passes the verbs through TabHost.

import (
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"github.com/antgroup/hugescm/internal/serow/chrome"
	"github.com/antgroup/hugescm/internal/serow/i18n"
	"github.com/antgroup/hugescm/internal/serow/tokens"
)

// Tab is one pre-measured tab seat.
type Tab struct {
	Ident  string
	Label  string  // the accessible label
	Fitted string  // the visible, fitted text
	W      float32 // the seat's chip width
	Dirty  bool
}

// TabStripParams are the strip's per-frame facts.
type TabStripParams struct {
	Tabs     []Tab
	Active   int
	Revealed *int // the last revealed seat; updated when the reveal runs
	Scroll   *ui.ScrollState
	// Trailing, when set, renders at the row's far edge after the tabs:
	// a per-file verb such as the markdown preview toggle.
	Trailing func()
}

// TabStripHost carries the strip's verbs.
type TabStripHost struct {
	Activate func(i int)
	Close    func(i int)
	// Menu fills a tab's context menu; nil leaves no menu.
	Menu func(i int, m *ui.Menu)
}

// TabSlot carries one file tab chip's label, active state and hover.
// Exported for the app's synthetic anatomy probes.
type TabSlot struct {
	Label      string
	Active     bool
	Hover      bool
	LeftEdge   bool    // first seat meets the card's corner
	Face, Ring s.Color // the active face's fill and ring
	HoverWash  s.Color // the inactive chip's hover wash
}

// TabFaceRect returns the seat's visible face: its full height.
func TabFaceRect(seat ui.Rect, sz tokens.Metrics) ui.Rect {
	return ui.Rect{
		X: seat.X,
		Y: seat.Y + seat.H - sz.TabChipH,
		W: seat.W,
		H: sz.TabChipH,
	}
}

// PaintTabSlot paints one tab face: active ring and dot, or hover wash.
// The first seat fuses left into the card's concentric corner.
func PaintTabSlot(p *ui.Painter, seat ui.Rect, s TabSlot, tk tokens.Theme, sz tokens.Metrics) {
	r := TabFaceRect(seat, sz)
	radii := func(tl float32) [4]float32 {
		return [4]float32{tl, sz.SheetRadius, 0, 0}
	}
	if s.Active {
		padL := sz.HairlineW
		if s.LeftEdge {
			// Fuse left to the card edge with a concentric top-left arc.
			r.X -= sz.HairlineW
			r.W += sz.HairlineW
			padL = 0
		}
		tl := sz.SheetRadius
		if s.LeftEdge {
			tl = sz.BlockRadius - sz.HairlineW
		}
		p.FillRadii(r, radii(tl), s.Ring)
		// Inset the face on the ringed sides and leave the bottom open.
		p.FillRadii(ui.Rect{
			X: r.X + padL, Y: r.Y + sz.HairlineW,
			W: r.W - padL - sz.HairlineW, H: r.H - sz.HairlineW,
		}, radii(tl-padL), s.Face)
	} else if s.Hover {
		if s.LeftEdge {
			r.X -= sz.HairlineW
			r.W += sz.HairlineW
		}
		p.FillRadii(r, radii(sz.SheetRadius), s.HoverWash)
	}
}

// TabStrip renders the open-file set as full-height, shrink-to-fit tab
// faces that scroll once they outgrow the row.
func TabStrip(p TabStripParams, h TabStripHost, tk tokens.Theme, sz tokens.Metrics) {
	ui.Row().Style(s.Height(sz.TabRowH), s.NoShrink(true), s.Width(s.Fill), s.Align(s.End)).
		Role(ui.RoleTabList). // the file tabs are a tablist (access.go:47)
		Draw(func(painter *ui.Painter, r ui.Rect) {
			// Paint the shelf ink in a Draw so the plate's rounded corner survives;
			// bottom corners stay square and a hairline separates the faces.
			painter.FillRadii(r, [4]float32{sz.BlockRadius - sz.HairlineW, sz.BlockRadius - sz.HairlineW, 0, 0}, tk.TabBand)
			// A 1px bottom line separates the shelf from the file head; active
			// faces paint over their own span.
			painter.Fill(ui.Rect{X: r.X, Y: r.Y + r.H - sz.HairlineW, W: r.W, H: sz.HairlineW}, tk.Hairline, 0)
		}).
		Children(func() {
			// The strip scrolls when the set outgrows it; the active seat is revealed
			// once per activation from the Draw's real viewport.
			revealIdx, revealOff, revealW := -1, float32(0), float32(0)
			// A trailing verb keeps its seat: the strip yields to it and
			// scrolls inside what is left.
			scroll := ui.ScrollView().Style(s.Direction(s.Horizontal), s.Overflow(s.ScrollX))
			if p.Trailing != nil {
				scroll = scroll.Style(s.Grow(1), s.MinWidth(0))
			} else {
				scroll = scroll.Style(s.Width(s.Fill))
			}
			strip := scroll.Style(s.Height(s.Fill), s.MinWidth(0)).TrackScroll(p.Scroll).Scrollbars(false).
				Role(ui.RoleTabList).
				Draw(func(_ *ui.Painter, r ui.Rect) {
					// Reveal the active seat here, where the viewport rect is real.
					revealTab(p, r, revealIdx, revealOff, revealW)
				})
			strip.Children(func() {
				// Hand the reveal scalars to the Draw, which knows the real viewport.
				revealIdx, revealOff, revealW = tabStripSeats(p, h, tk, sz)
			})
			if p.Trailing != nil {
				ui.Box().Style(s.Width(sz.XS), s.NoShrink(true))
				ui.Row().Style(s.Height(sz.TabRowH), s.NoShrink(true), s.Align(s.Center)).
					Children(p.Trailing)
				ui.Box().Style(s.Width(sz.Gap), s.NoShrink(true))
			}
		})
}

// revealTab scrolls the active seat into the strip's real viewport once
// per activation.
func revealTab(p TabStripParams, r ui.Rect, idx int, off, w float32) {
	if idx < 0 || p.Active == *p.Revealed {
		return
	}
	viewW := r.W
	if viewW < w || viewW <= 0 {
		viewW = w
	}
	p.Scroll.ScrollTo(max(0, off-(viewW-w)/2), p.Scroll.Y())
	*p.Revealed = p.Active
}

// tabStripSeats lays the seats in strip order and returns the active
// seat's index, offset and width for the reveal.
func tabStripSeats(p TabStripParams, h TabStripHost, tk tokens.Theme, sz tokens.Metrics) (int, float32, float32) {
	// No leading inset: the first seat opens at the card's content line;
	// n freezes the pass against a mid-frame close.
	var walkX, actOff, actW float32
	actIdx := -1
	for i, n := 0, len(p.Tabs); i < n; i++ {
		if i >= len(p.Tabs) {
			break
		}
		tab := &p.Tabs[i]
		active := i == p.Active
		if active {
			actIdx, actOff, actW = i, walkX, tab.W
		}
		walkX += tab.W + sz.XS
		fileTabSlot(p, h, tab, i, active, tk, sz)
		// 4px gap between chips.
		ui.Box().Style(s.Width(sz.XS), s.NoShrink(true))
	}
	return actIdx, actOff, actW
}

// fileTabSlot renders one file tab chip.
func fileTabSlot(p TabStripParams, h TabStripHost, tab *Tab, i int, active bool, tk tokens.Theme, sz tokens.Metrics) {
	slotHover := ui.NewSignal(false)
	slot := ui.ButtonBase().Key("ftab "+tab.Ident).
		Style(s.Height(sz.TabRowH), s.Width(tab.W), s.NoShrink(true)).
		Role(ui.RoleTab).AccessSelected(active).Label(tab.Label)
	slot.OnHover(slotHover.Set)
	if h.Menu != nil {
		slot.PopoverMenu(func(m *ui.Menu) { h.Menu(i, m) })
	}
	// A Draw does not track: follow the hover with an effect
	// that repaints the seat, and read it with Peek below.
	ui.Effect(func() { slotHover.Get(); slot.Repaint() })
	slot.Draw(func(painter *ui.Painter, r ui.Rect) {
		// Faces read their colors directly; a chase can freeze on theme flips.
		actTarget, ringTarget, washTarget := s.Transparent, s.Transparent, s.Transparent
		if active {
			actTarget, ringTarget = tk.Surface, tk.Hairline
		} else if slotHover.Peek() {
			// Hover one grade louder than its ground, never the hairline dose.
			washTarget = tk.Sunken2
		}
		PaintTabSlot(painter, r, TabSlot{
			Label: tab.Fitted, Active: active, Hover: slotHover.Peek(),
			LeftEdge:  i == 0,
			Face:      actTarget,
			Ring:      ringTarget,
			HoverWash: washTarget,
		}, tk, sz)
	})
	// The middle click closes the tab; Clicked counts only buttons 0 and 1.
	slot.OnPointer(func(ev ui.PointerEvent) {
		if ev.Kind == ui.PointerRelease && ev.Button == 2 {
			h.Close(i)
		}
	})
	slot.Children(func() {
		// Content rides the full-height face and centers in it.
		ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Padding(sz.TabRowH-sz.TabChipH, 0, 0, 0)).Children(func() {
			// A 15px leading pad holds the accent dot's runway; the active tab
			// adds a 5px accent dot.
			ui.Box().Style(s.Width(sz.Small), s.NoShrink(true))
			if active {
				ui.Box().Style(s.Width(5), s.Height(5), s.NoShrink(true), s.Radius(2.5), s.Background(tk.Accent))
				ui.Box().Style(s.Width(sz.XS), s.NoShrink(true))
			} else {
				ui.Box().Style(s.Width(9), s.NoShrink(true))
			}
			if tab.Fitted != "" {
				ink := tk.Faint
				if active {
					ink = tk.Ink
				}
				ui.Text(tab.Fitted).Style(s.FontSize(sz.TabText), s.FontWeight(500), s.TextColor(ink), s.Shrink(1), s.MaxLines(1), s.MinWidth(0))
			}
			ui.Spacer().Style(s.Grow(1))
			// The close glyph shows on the active tab and on hover; clicking it
			// closes without activating the tab.
			closed := false
			fileTabCloseButton(h, tab, i, active, slotHover, tk, sz, &closed)
			// A 4px breath after the hit.
			ui.Box().Style(s.Width(sz.XS), s.NoShrink(true))
			slot.OnClick(func() {
				if !closed {
					h.Activate(i)
				}
			})
		})
	})
}

// fileTabCloseButton renders one file tab's close glyph and marks closed
// when it takes the click.
func fileTabCloseButton(h TabStripHost, tab *Tab, i int, active bool, slotHover *ui.Signal[bool], tk tokens.Theme, sz tokens.Metrics, closed *bool) {
	xHover := ui.NewSignal(false)
	x := ui.ButtonBase().Key("ftab-close "+tab.Ident).
		Style(s.Width(sz.TabCloseHit), s.Height(sz.TabCloseHit), s.NoShrink(true), s.Align(s.Center), s.Justify(s.Center), s.Radius(sz.RadiusS), s.HitSlop(4, 3, 4, 3)).
		Label(i18n.T("Close ") + tab.Label)
	x.OnHover(xHover.Set)
	// The close is a ghost control with the hairline hover wash.
	x.Style(chrome.HoverFace(tk))
	x.Children(func() {
		ui.Show(func() bool { return tab.Dirty && !slotHover.Get() && !xHover.Get() }, func() {
			ui.Box().Style(s.Width(5), s.Height(5), s.NoShrink(true), s.Radius(2.5), s.Background(tk.Muted))
		}, func() {
			// The ink follows the hovers through a binding: the
			// Show's else branch is not rebuilt when only a hover
			// signal moves, so reading them here would freeze it.
			ui.Dynamic(func() {
				ink := s.Transparent
				if active || slotHover.Get() || xHover.Get() {
					ink = tk.Muted
				}
				chrome.IconEl("cancel-01", sz.Icon, ink)
			})
		})
	})
	x.OnClick(func() {
		*closed = true
		h.Close(i)
	})
}
