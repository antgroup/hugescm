package terminal

// tabstrip.go draws the terminal form's session strip: a rounded
// stadium track in the title band, equal-width pills inside it, a
// stacked persona tile per pill and a trailing plus.

import (
	"slices"
	"strconv"

	"github.com/antgroup/hugescm/internal/crane/chrome"
	"github.com/antgroup/hugescm/internal/crane/i18n"
	"github.com/antgroup/hugescm/internal/crane/tokens"
	"github.com/egoist/mygo/ui"
)

// Chrome is the app-side rendering the strip rides on.
type Chrome struct {
	Theme   tokens.Theme
	Metrics tokens.Metrics
}

// Persona is one shell mark in a tab's tile stack.
type Persona struct {
	Icon string
	BG   ui.Color
	FG   ui.Color
}

// Tab is one session's strip row.
type Tab struct {
	Label    string
	Personas []Persona
}

// Host is one frame's strip data, state pointers and verbs.
type Host struct {
	Tabs   []Tab
	Active *int
	Scroll *ui.ScrollState
	Reveal *int

	NewTab   func()
	Activate func(i int)
	Close    func(i int)
}

// The persona tile (basco's rex-program table): every session in the
// form is a shell, so they share the one green terminal mark by default.
var (
	tileBg = ui.Hex("#1d2420")
	tileFg = ui.Hex("#5fd38d")
)

const (
	tileSize  float32 = 22
	tileStep  float32 = 5
	tileR     float32 = 6
	tileGlyph float32 = 12
	tileGap   float32 = 9
	plusSize  float32 = 32
)

// TabStrip paints the form's session strip in the title band.
func TabStrip(c *ui.Context, ch Chrome, h Host) {
	if len(h.Tabs) == 0 {
		return
	}
	sz := ch.Metrics
	bar := c.TitleBar()
	left := bar.Left
	if left > 0 {
		left += sz.TitlePad
	} else {
		left = sz.Pad
	}
	right := max(sz.Pad, bar.Right)
	winW, _ := c.Size()
	n := len(h.Tabs)

	// The pills are equal-width (a tab's width must not follow its title):
	// they hold TabPillMaxW until the band crowds, shrink together down to
	// TabPillMinW, then the track scrolls.
	room := max(chrome.TabPillMinW+2*chrome.TabTrackPad, winW-left-right-plusSize-sz.Gap)
	pillW := min(chrome.TabPillMaxW, max(chrome.TabPillMinW, (room-2*chrome.TabTrackPad)/float32(n)))
	contentW := float32(n)*pillW + 2*chrome.TabTrackPad
	trackW := min(contentW, room)

	// The band holds the track with a 4px breath above and below; a hidden
	// title bar would otherwise leave the strip row shorter than the track.
	bandH := chrome.TabBandHeight(sz, bar.Height)

	ui.Row(c).Height(bandH).Shrink(0).FillWidth().
		AlignItems(ui.Center).Padding(0, right, 0, left).DragWindow().
		Children(func() {
			tabTrack(c, ch, h, trackW, pillW)
			ui.Box(c).Width(sz.Gap).Shrink(0)
			newButton(c, ch, h)
		})
}

// tabTrack paints the stadium and lays the pills inside it.
func tabTrack(c *ui.Context, ch Chrome, h Host, trackW, pillW float32) {
	tk := ch.Theme
	fill, edge := trackInk(tk)
	track := ui.Box(c).Width(trackW).Height(chrome.TabTrackH).Shrink(0).
		Radius(chrome.TabTrackR).Padding(chrome.TabTrackPad).
		Draw(func(p *ui.Painter, r ui.Rect) {
			p.FillRadii(r, [4]float32{chrome.TabTrackR, chrome.TabTrackR, chrome.TabTrackR, chrome.TabTrackR}, fill)
			p.Stroke(r, edge, chrome.TabTrackR, 0.5)
		})
	track.Children(func() {
		reveal := *h.Active != *h.Reveal
		revealOff := float32(*h.Active) * pillW
		scroll := ui.ScrollHorizontal(c).Fill().MinWidth(0).
			TrackScroll(h.Scroll).Scrollbars(false).
			Draw(func(_ *ui.Painter, r ui.Rect) {
				if !reveal {
					return
				}
				viewW := r.W
				if viewW < pillW || viewW <= 0 {
					viewW = pillW
				}
				h.Scroll.X = max(0, revealOff-(viewW-pillW)/2)
				*h.Reveal = *h.Active
			})
		scroll.Children(func() {
			ui.Row(c).Height(chrome.TabPillH).Shrink(0).Children(func() {
				for i := range h.Tabs {
					tabPill(c, ch, h, i, pillW)
				}
			})
		})
	})
}

// tabPill paints one session: tile, label and close chip on a rounded
// face. The active pill lifts off the track with a soft shadow.
func tabPill(c *ui.Context, ch Chrome, h Host, i int, w float32) {
	tk, sz := ch.Theme, ch.Metrics
	active := i == *h.Active
	tab := h.Tabs[i]
	label := tab.Label
	pill := ui.ButtonBase(c.Key("termtab-" + strconv.Itoa(i))).
		Width(w).Height(chrome.TabPillH).Shrink(0).Radius(chrome.TabPillR).
		Role(ui.RoleTab).AccessSelected(active).Label(label)
	pill.Draw(func(p *ui.Painter, r ui.Rect) {
		// Neighbour separators skip both sides of the active pill (basco's
		// top band rides ::after on the following pill).
		if i > 0 && !active && i-1 != *h.Active {
			sep := tk.Ink.Alpha(0.13)
			if tk.Dark {
				sep = tk.Ink.Alpha(0.14)
			}
			p.Fill(ui.Rect{X: r.X, Y: r.Y + (r.H-16)/2, W: 1, H: 16}, sep, 0)
		}
		switch {
		case active:
			// Two stacked shadows, near + far, as basco's top selection pill.
			near, far := float32(0.12), float32(0.07)
			if tk.Dark {
				near, far = 0.30, 0.20
			}
			p.Shadow(r, chrome.TabPillR, 0, 1, 2, 0, ui.RGBA(0, 0, 0, near))
			p.Shadow(r, chrome.TabPillR, 0, 2, 8, 0, ui.RGBA(0, 0, 0, far))
			p.FillRadii(r, [4]float32{chrome.TabPillR, chrome.TabPillR, chrome.TabPillR, chrome.TabPillR}, pillActive(tk))
		case pill.Hovered():
			p.FillRadii(r, [4]float32{chrome.TabPillR, chrome.TabPillR, chrome.TabPillR, chrome.TabPillR}, pillHover(tk))
		}
	})
	pill.Children(func() {
		ui.Row(c).Fill().AlignItems(ui.Center).
			Padding(0, chrome.TabPillPadR, 0, chrome.TabPillPadL).Children(func() {
			// A split tab stacks up to three persona tiles, focused first.
			pers := tab.Personas
			slotW := tileSize + tileStep*float32(len(pers)-1)
			personaTile(c, tk, pers, slotW)
			ui.Box(c).Width(tileGap).Shrink(0)
			budget := w - chrome.TabPillPadL - chrome.TabPillPadR - slotW - tileGap - sz.TabCloseHit
			if fitted := chrome.FitLabel(c, label, sz.TabText, budget); fitted != "" {
				ui.Text(c, fitted).FontSize(sz.TabText).FontWeight(500).
					TextColor(tk.Ink).Shrink(1).MaxLines(1).MinWidth(0).Ellipsis("…")
			}
			ui.Spacer(c).Grow(1)
			closed := false
			hovered := pill.Hovered()
			x := ui.ButtonBase(c.Key("termtab-close-"+strconv.Itoa(i))).
				Size(sz.TabCloseHit, sz.TabCloseHit).Shrink(0).
				Center().Radius(sz.RadiusS).Label(i18n.T("Close ") + label)
			x.Background(chrome.HoverFace(x, x.Hovered(), tk))
			xInk := ui.Transparent
			if active || hovered || x.Hovered() {
				xInk = tk.Muted
			}
			x.Children(func() {
				chrome.IconEl(c, "cancel-01", sz.TabClose, xInk)
			})
			if x.Clicked() && (active || hovered || x.Hovered()) {
				closed = true
				h.Close(i)
			}
			if pill.Clicked() && !closed {
				h.Activate(i)
			}
		})
	})
}

// personaTile paints the tab's persona stack: the focused pane's tile in
// front at the left, deeper panes peeking to the right in five-pixel steps.
// A whisper rim separates stacked tiles and keeps a dark shell tile legible.
func personaTile(c *ui.Context, tk tokens.Theme, pers []Persona, w float32) {
	rim := ui.RGBA(255, 255, 255, 0.95)
	if tk.Dark {
		rim = ui.RGBA(255, 255, 255, 0.22)
	}
	ui.Box(c).Width(w).Height(tileSize).Shrink(0).
		Draw(func(p *ui.Painter, r ui.Rect) {
			for d, per := range slices.Backward(pers) {

				bg, fg := per.BG, per.FG
				if bg.A == 0 {
					bg = tileBg
				}
				if fg.A == 0 {
					fg = tileFg
				}
				x := r.X + float32(d)*tileStep
				tile := ui.Rect{X: x, Y: r.Y, W: tileSize, H: tileSize}
				p.FillRadii(tile, [4]float32{tileR, tileR, tileR, tileR}, bg)
				p.Stroke(tile, rim, tileR, 1)
				if s := chrome.PersonaIcon(per.Icon); s != nil {
					glyph := ui.Rect{
						X: x + (tileSize-tileGlyph)/2, Y: r.Y + (tileSize-tileGlyph)/2,
						W: tileGlyph, H: tileGlyph,
					}
					p.Icon(s, glyph, fg)
				}
			}
		})
}

// newButton is the track's trailing plus.
func newButton(c *ui.Context, ch Chrome, h Host) {
	tk, sz := ch.Theme, ch.Metrics
	btn := ui.ButtonBase(c.Key("term-tab-new")).
		Size(plusSize, plusSize).Shrink(0).Center().
		Radius(chrome.TabTrackR).Label(i18n.T("New terminal tab"))
	btn.Background(chrome.HoverFace(btn, btn.Hovered(), tk))
	btn.Children(func() { chrome.IconEl(c, "plus-sign", sz.Icon, tk.Muted) })
	if btn.Clicked() {
		h.NewTab()
	}
}

// trackInk is the stadium's fill and its half-pixel rim: a whisper above
// the window fog in both polarities.
func trackInk(tk tokens.Theme) (fill, edge ui.Color) {
	if tk.Dark {
		return tk.Sunken, tk.Sunken2
	}
	return tk.Sunken.Mix(tk.Surface, 0.35), tk.Surface
}

// pillActive is the lifted selection face: paper in light, a white wash
// in dark (no opaque white pill on a dark track).
func pillActive(tk tokens.Theme) ui.Color {
	if tk.Dark {
		return tk.Ink.Alpha(0.14)
	}
	return tk.Surface
}

// pillHover is the resting pill's hover wash (basco's rexHover).
func pillHover(tk tokens.Theme) ui.Color {
	if tk.Dark {
		return tk.Ink.Alpha(0.08)
	}
	return tk.Ink.Alpha(0.06)
}
