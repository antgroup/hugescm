package views

// tabs.go — the main pane's file-tab strip: the shelf ink, the scrolling
// seat layout, the per-seat chip anatomy and the reveal-once rule. The
// app pre-measures each seat's label/width (its fonts and fit rules) and
// passes the verbs through TabHost.

import (
	"github.com/egoist/mygo/ui"

	"github.com/antgroup/hugescm/internal/crane/chrome"
	"github.com/antgroup/hugescm/internal/crane/i18n"
	"github.com/antgroup/hugescm/internal/crane/tokens"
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
}

// TabSlot carries one file tab chip's label, active state and hover.
// Exported for the app's synthetic anatomy probes.
type TabSlot struct {
	Label      string
	Active     bool
	Hover      bool
	LeftEdge   bool     // first seat meets the card's corner
	Face, Ring ui.Color // the active face's fill and ring
	HoverWash  ui.Color // the inactive chip's hover wash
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
func TabStrip(c *ui.Context, p TabStripParams, h TabStripHost, tk tokens.Theme, sz tokens.Metrics) {
	ui.Row(c).Height(sz.TabRowH).Shrink(0).FillWidth().
		// The shelf ink steps off the plane; every seat spans the full height
		// and the first active seat carries the card's concentric arc.
		AlignItems(ui.End).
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
			scroll := ui.ScrollHorizontal(c)
			if p.Trailing != nil {
				scroll = scroll.Grow(1).MinWidth(0)
			} else {
				scroll = scroll.FillWidth()
			}
			strip := scroll.FillHeight().
				MinWidth(0).TrackScroll(p.Scroll).Scrollbars(false).
				Role(ui.RoleTabList).
				Draw(func(painter *ui.Painter, r ui.Rect) {
					// Reveal the active seat here, where the viewport rect is real.
					if revealIdx < 0 || p.Active == *p.Revealed {
						return
					}
					viewW := r.W
					if viewW < revealW || viewW <= 0 {
						viewW = revealW
					}
					p.Scroll.X = max(0, revealOff-(viewW-revealW)/2)
					*p.Revealed = p.Active
				})
			strip.Children(func() {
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
					slot := ui.ButtonBase(c.Key("ftab " + tab.Ident)).
						Height(sz.TabRowH).Width(tab.W).Shrink(0).
						Role(ui.RoleTab).AccessSelected(active).Label(tab.Label)
					slot.Draw(func(painter *ui.Painter, r ui.Rect) {
						// Faces read their colors directly; a chase can freeze on theme flips.
						actTarget, ringTarget, washTarget := ui.Transparent, ui.Transparent, ui.Transparent
						if active {
							actTarget, ringTarget = tk.Surface, tk.Hairline
						} else if slot.Hovered() {
							// Hover one grade louder than its ground, never the hairline dose.
							washTarget = tk.Sunken2
						}
						PaintTabSlot(painter, r, TabSlot{
							Label: tab.Fitted, Active: active, Hover: slot.Hovered(),
							LeftEdge:  i == 0,
							Face:      actTarget,
							Ring:      ringTarget,
							HoverWash: washTarget,
						}, tk, sz)
					})
					// The middle click closes the tab; Clicked counts only buttons 0 and 1.
					slot.HandleInput(func(ev ui.InputEvent) bool {
						if ev.Kind != ui.InputPointerUp || ev.Button != 2 {
							return false
						}
						h.Close(i)
						return true
					})
					slot.Children(func() {
						// Content rides the full-height face and centers in it.
						ui.Row(c).FillWidth().AlignItems(ui.Center).
							Padding(sz.TabRowH-sz.TabChipH, 0, 0, 0).Children(func() {
							// A 15px leading pad holds the accent dot's runway; the active tab
							// adds a 5px accent dot.
							ui.Box(c).Width(sz.Small).Shrink(0)
							if active {
								ui.Box(c).Size(5, 5).Shrink(0).Radius(2.5).
									Background(tk.Accent)
								ui.Box(c).Width(sz.XS).Shrink(0)
							} else {
								ui.Box(c).Width(9).Shrink(0)
							}
							if tab.Fitted != "" {
								ink := tk.Faint
								if active {
									ink = tk.Ink
								}
								ui.Text(c, tab.Fitted).FontSize(sz.TabText).FontWeight(500).
									TextColor(ink).Shrink(1).MaxLines(1).MinWidth(0)
							}
							ui.Spacer(c).Grow(1)
							// The close glyph shows on the active tab and on hover; clicking it
							// closes without activating the tab.
							closed := false
							x := ui.ButtonBase(c.Key("ftab-close "+tab.Ident)).
								Size(sz.TabCloseHit, sz.TabCloseHit).Shrink(0).
								Center().Radius(sz.RadiusS).
								Label(i18n.T("Close ") + tab.Label)
							// The close is a ghost control with the hairline hover wash.
							x.Background(chrome.HoverFace(x, x.Hovered(), tk))
							hovered := slot.Hovered() || x.Hovered()
							xInk := ui.Transparent
							switch {
							case active:
								xInk = tk.Ink
							case hovered:
								xInk = tk.Muted
							}
							x.Children(func() {
								// A dirty tab shows a small muted dot in place of the × until hover.
								if tab.Dirty && !hovered {
									// The dirty dot is 5px and muted: a status, not an accent.
									ui.Box(c).Size(5, 5).Shrink(0).
										Radius(2.5).Background(tk.Muted)
									return
								}
								// Use the icon family's X for close.
								chrome.IconEl(c, "cancel-01", sz.Icon, xInk)
							})
							// A 4px breath after the hit.
							ui.Box(c).Width(sz.XS).Shrink(0)
							if x.Clicked() && (active || hovered) {
								closed = true
								h.Close(i)
							}
							if slot.Clicked() && !closed {
								h.Activate(i)
							}
						})
					})
					// 4px gap between chips.
					ui.Box(c).Width(sz.XS).Shrink(0)
				}
				// Hand the reveal scalars to the Draw, which knows the real viewport.
				revealIdx, revealOff, revealW = actIdx, actOff, actW
				// The shelf runs to the card's right edge.
			})
			if p.Trailing != nil {
				ui.Box(c).Width(sz.XS).Shrink(0)
				ui.Row(c).Height(sz.TabRowH).Shrink(0).AlignItems(ui.Center).
					Children(p.Trailing)
				ui.Box(c).Width(sz.Gap).Shrink(0)
			}
		})
}
