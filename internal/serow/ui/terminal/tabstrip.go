package terminal

// tabstrip.go draws the terminal form's session strip: a rounded track
// in the title band, equal-width rounded tabs inside it, a stacked
// persona tile per tab and a trailing plus.

import (
	"math"
	"slices"
	"strconv"
	"unicode/utf8"

	"github.com/antgroup/hugescm/internal/serow/chrome"
	"github.com/antgroup/hugescm/internal/serow/i18n"
	"github.com/antgroup/hugescm/internal/serow/tokens"
	"github.com/egoist/mygo/style"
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
	BG   style.Color
	FG   style.Color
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

	// Editing is the tab index under the inline name editor (-1 when
	// none). EditText is the app's field binding; EditFocus is the
	// one-shot request that focuses and selects the field as it mounts.
	Editing   int
	EditText  *ui.Signal[string]
	EditFocus bool

	NewTab       func()
	Menu         func(m *ui.Menu)
	Activate     func(i int)
	Close        func(i int)
	MoveTab      func(from, to int)
	StartRename  func(i int)
	CommitRename func(i int, text string)
	CancelRename func()
}

// The persona tile (basco's rex-program table): every session in the
// form is a shell, so they share the one green terminal mark by default.
var (
	tileBg = style.Hex("#1d2420")
	tileFg = style.Hex("#5fd38d")
)

const (
	tileSize     float32 = 22
	tileStep     float32 = 5
	tileR        float32 = 6
	tileGlyph    float32 = 12
	tileGap      float32 = 9
	plusSize     float32 = 32
	menuChevronW float32 = 18
)

// TabStrip paints the form's session strip in the title band.
func TabStrip(ch Chrome, h Host) {
	c := ui.Current()
	if len(h.Tabs) == 0 {
		return
	}
	sz := ch.Metrics
	bar := c.TitleBar()
	size := c.Size()
	n := len(h.Tabs)

	// The band holds the track with a 4px breath above and below; a hidden
	// title bar would otherwise leave the strip row shorter than the track.
	ui.Row().Style(
		// The band follows a title bar that lands after the build.
		style.Dynamic(func() style.Attr {
			b := bar.Get()
			l := b.Left
			if l > 0 {
				l += sz.TitlePad
			} else {
				l = sz.Pad
			}
			return style.Of(style.Height(chrome.TabBandHeight(sz, b.Height)), style.Padding(0, max(sz.Pad, b.Right), 0, l))
		}),
		style.NoShrink(true), style.Width(style.Fill), style.Align(style.Center),
	).DragWindow().
		Children(func() {
			// The tabs' geometry follows the title bar and the window's
			// width: compute it in a binding, not once as the strip is made,
			// so a resize or a late title bar re-lays the track.
			ui.Dynamic(func() {
				b0 := bar.Get()
				left := b0.Left
				if left > 0 {
					left += sz.TitlePad
				} else {
					left = sz.Pad
				}
				right := max(sz.Pad, b0.Right)
				winW := size.Get().Width
				// The tabs are equal-width (a tab's width must not follow
				// its title): they hold TabPillMaxW until the band crowds,
				// shrink together down to TabPillMinW, then the track scrolls.
				trailW := plusSize
				if h.Menu != nil {
					trailW += menuChevronW
				}
				room := max(chrome.TabPillMinW+2*chrome.TabTrackPad, winW-left-right-trailW-sz.Gap)
				pillW := min(chrome.TabPillMaxW, max(chrome.TabPillMinW, (room-2*chrome.TabTrackPad)/float32(n)))
				contentW := float32(n)*pillW + 2*chrome.TabTrackPad
				trackW := min(contentW, room)
				tabTrack(ch, h, trackW, pillW)
				ui.Box().Style(style.Width(sz.Gap), style.NoShrink(true))
				newButton(ch, h)
			})
		})
}

// tabTrack paints the rounded shelf and lays the tabs inside it.
func tabTrack(ch Chrome, h Host, trackW, pillW float32) {
	tk := ch.Theme
	fill, edge := trackInk(tk)
	track := ui.Box().Style(style.Width(trackW), style.Height(chrome.TabTrackH), style.NoShrink(true), style.Radius(chrome.TabTrackR), style.Padding(chrome.TabTrackPad)).
		Draw(func(p *ui.Painter, r ui.Rect) {
			p.FillRadii(r, [4]float32{chrome.TabTrackR, chrome.TabTrackR, chrome.TabTrackR, chrome.TabTrackR}, fill)
			p.Border(r, edge, 0.5, chrome.TabTrackR)
		})
	track.Children(func() {
		reveal := *h.Active != *h.Reveal
		revealOff := float32(*h.Active) * pillW
		scroll := ui.ScrollView().Style(style.Direction(style.Horizontal), style.Overflow(style.ScrollX), style.Width(style.Fill), style.Height(style.Fill), style.MinWidth(0)).
			TrackScroll(h.Scroll).Scrollbars(false).
			Draw(func(_ *ui.Painter, r ui.Rect) {
				if !reveal {
					return
				}
				viewW := r.W
				if viewW < pillW || viewW <= 0 {
					viewW = pillW
				}
				h.Scroll.ScrollTo(max(0, revealOff-(viewW-pillW)/2), h.Scroll.Y())
				*h.Reveal = *h.Active
			})
		scroll.Children(func() {
			ui.Row().Style(style.Height(chrome.TabPillH), style.NoShrink(true)).Children(func() {
				for i := range h.Tabs {
					tabPill(ch, h, i, pillW)
				}
			})
		})
	})
}

// tabPill paints one session: tile, label and close chip on a rounded
// rectangle. The active tab lifts off the track with a soft shadow.
func tabPill(ch Chrome, h Host, i int, w float32) {
	tk, sz := ch.Theme, ch.Metrics
	active := i == *h.Active
	tab := h.Tabs[i]
	label := tab.Label
	editing := h.EditText != nil && h.Editing == i
	hover := ui.NewSignal(false)
	pill := ui.ButtonBase().Key("termtab-"+strconv.Itoa(i)).
		Style(style.Width(w), style.Height(chrome.TabPillH), style.NoShrink(true), style.Radius(chrome.TabPillR),
			style.Hover(style.Background(pillHover(tk)))).
		Role(ui.RoleTab).AccessSelected(active).Label(label)
	pill.OnHover(hover.Set)
	press := &tabPress{}
	pill.OnPointer(press.pointer(h, i, w))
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
		if active {
			// Two stacked shadows, near + far, as basco's top selection pill.
			near, far := float32(0.12), float32(0.07)
			if tk.Dark {
				near, far = 0.30, 0.20
			}
			p.Shadow(r, chrome.TabPillR, 0, 1, 2, 0, style.RGBA(0, 0, 0, near))
			p.Shadow(r, chrome.TabPillR, 0, 2, 8, 0, style.RGBA(0, 0, 0, far))
			p.FillRadii(r, [4]float32{chrome.TabPillR, chrome.TabPillR, chrome.TabPillR, chrome.TabPillR}, pillActive(tk))
		}
	})
	pill.Children(func() {
		if editing {
			tabRenameField(ch, h, i)
			return
		}
		ui.Row().Style(style.Width(style.Fill), style.Height(style.Fill), style.Align(style.Center), style.Padding(0, chrome.TabPillPadR, 0, chrome.TabPillPadL)).Children(func() {
			// A split tab stacks up to three persona tiles, focused first.
			pers := tab.Personas
			slotW := tileSize + tileStep*float32(len(pers)-1)
			personaTile(tk, pers, slotW)
			ui.Box().Style(style.Width(tileGap), style.NoShrink(true))
			budget := w - chrome.TabPillPadL - chrome.TabPillPadR - slotW - tileGap - sz.TabCloseHit
			if fitted := chrome.FitLabel(chrome.TextMeasurer{}, label, sz.TabText, budget); fitted != "" {
				ui.Text(fitted).Style(style.FontSize(sz.TabText), style.FontWeight(500), style.TextColor(tk.Ink), style.Shrink(1), style.MaxLines(1), style.MinWidth(0), style.Ellipsis("…"))
			}
			ui.Spacer().Style(style.Grow(1))
			closed := false
			x := ui.ButtonBase().Key("termtab-close-"+strconv.Itoa(i)).
				Style(style.Width(sz.TabCloseHit), style.Height(sz.TabCloseHit), style.NoShrink(true), style.Align(style.Center), style.Justify(style.Center), style.Radius(sz.RadiusS), chrome.HoverFace(tk)).
				Label(i18n.T("Close ") + label)
			x.Children(func() {
				icon := chrome.IconEl("cancel-01", sz.TabClose, style.Transparent)
				icon.Style(style.Dynamic(func() style.Attr {
					if active || hover.Get() {
						return style.TextColor(tk.Muted)
					}
					return style.TextColor(style.Transparent)
				}))
			})
			x.OnClick(func() {
				closed = true
				h.Close(i)
			})
			pill.OnClick(func() {
				if !closed && !press.dragged && !editing {
					h.Activate(i)
				}
			})
		})
	})
}

// tabRenameField mounts the inline name editor inside the pill. Enter
// submits, Escape cancels, and losing focus commits the typed text.
func tabRenameField(ch Chrome, h Host, i int) {
	tk, sz := ch.Theme, ch.Metrics
	ui.Row().Style(style.Width(style.Fill), style.Height(style.Fill), style.Align(style.Center), style.Padding(0, chrome.TabPillPadR, 0, chrome.TabPillPadL)).Children(func() {
		var in ui.Element
		var input *ui.TextInputElement
		chrome.InputFace(tk, sz, func() bool { return in.Focused() }).
			Style(style.Height(sz.InputH), style.Grow(1), style.MinWidth(0)).
			Children(func() {
				input = ui.TextInput(h.EditText)
				input.Placeholder(i18n.T("Tab name"))
				input.Label(i18n.T("Rename terminal tab"))
				in = input.Style(style.Width(style.Fill), style.MinWidth(0), style.Height(sz.InputH), style.MinHeight(sz.InputH), style.MaxHeight(sz.InputH), style.Radius(sz.RadiusS), style.Background(tk.Sunken), style.BorderWidth(0), style.FontSize(sz.TabText))
				if h.EditFocus {
					input.AutoFocus()
					input.SetTextSelection(0, utf8.RuneCountInString(h.EditText.Peek()))
				}
				if h.CommitRename != nil {
					input.OnSubmit(func() { h.CommitRename(i, h.EditText.Peek()) })
					input.OnFocus(func(on bool) {
						if !on {
							h.CommitRename(i, h.EditText.Peek())
						}
					})
				}
				if h.CancelRename != nil {
					input.OnTextKey(func(k ui.TextKey) bool {
						if k.Key == ui.KeyEscape {
							h.CancelRename()
							return true
						}
						return false
					})
				}
			})
	})
}

// tabPress tracks one pill's press: a middle press closes the tab, a
// primary drag reorders it on release by the vertical slot the pointer
// landed on.
type tabPress struct {
	dragging bool
	dragged  bool
	startX   float32
}

func (p *tabPress) pointer(h Host, i int, w float32) func(ui.PointerEvent) {
	return func(ev ui.PointerEvent) {
		if h.EditText != nil && h.Editing == i {
			return
		}
		switch ev.Kind {
		case ui.PointerPress:
			if ev.Button == 2 {
				h.Close(i)
				return
			}
			if ev.Button != 0 {
				return
			}
			// A double click opens the inline name editor.
			if ev.Clicks >= 2 && h.StartRename != nil {
				h.StartRename(i)
				return
			}
			if h.MoveTab == nil {
				return
			}
			p.dragging = true
			p.startX = ev.Window.X
		case ui.PointerRelease, ui.PointerCancel:
			if !p.dragging {
				return
			}
			p.dragging = false
			if ev.Kind == ui.PointerCancel || h.MoveTab == nil {
				return
			}
			to := i + int(math.Round(float64((ev.Window.X-p.startX)/w)))
			to = max(0, min(len(h.Tabs)-1, to))
			if to != i {
				p.dragged = true
				h.MoveTab(i, to)
			}
		}
	}
}

// personaTile paints the tab's persona stack: the focused pane's tile in
// front at the left, deeper panes peeking to the right in five-pixel steps.
// A whisper rim separates stacked tiles and keeps a dark shell tile legible.
func personaTile(tk tokens.Theme, pers []Persona, w float32) {
	rim := style.RGBA(255, 255, 255, 0.95)
	if tk.Dark {
		rim = style.RGBA(255, 255, 255, 0.22)
	}
	ui.Box().Style(style.Width(w), style.Height(tileSize), style.NoShrink(true)).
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
				p.Border(tile, rim, 1, tileR)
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

// newButton is the track's trailing plus and its menu chevron: the plus
// opens a fresh tab directly, the chevron opens the terminal menu.
func newButton(ch Chrome, h Host) {
	tk, sz := ch.Theme, ch.Metrics
	ui.Row().Style(style.Height(plusSize), style.NoShrink(true), style.Align(style.Center)).Children(func() {
		btn := ui.ButtonBase().Key("term-tab-new").
			Style(style.Width(plusSize), style.Height(plusSize), style.NoShrink(true), style.Align(style.Center), style.Justify(style.Center), style.Radius(chrome.TabTrackR), chrome.HoverFace(tk)).Label(i18n.T("New terminal tab"))
		btn.Children(func() { chrome.IconEl("plus-sign", sz.Icon, tk.Muted) })
		btn.OnClick(func() {
			h.NewTab()
		})
		if h.Menu != nil {
			label := i18n.T("Terminal menu")
			menu := ui.ButtonBase().Key("term-tab-menu").
				Style(style.Width(menuChevronW), style.Height(plusSize), style.NoShrink(true), style.Align(style.Center), style.Justify(style.Center), style.Radius(chrome.TabTrackR), chrome.HoverFace(tk)).Label(label)
			menu.Tooltip(label)
			menu.Children(func() { chrome.IconEl("chevron-down", sz.Icon, tk.Muted) })
			menu.PopoverMenuButton(func(m *ui.Menu) { h.Menu(m) })
		}
	})
}

// trackInk is the stadium's fill and its half-pixel rim: a whisper above
// the window fog in both polarities.
func trackInk(tk tokens.Theme) (fill, edge style.Color) {
	if tk.Dark {
		return tk.Sunken, tk.Sunken2
	}
	return tk.Sunken.Mix(tk.Surface, 0.35), tk.Surface
}

// pillActive is the lifted selection face: paper in light, a white wash
// in dark (no opaque white pill on a dark track).
func pillActive(tk tokens.Theme) style.Color {
	if tk.Dark {
		return tk.Ink.Alpha(0.14)
	}
	return tk.Surface
}

// pillHover is the resting pill's hover wash (basco's rexHover).
func pillHover(tk tokens.Theme) style.Color {
	if tk.Dark {
		return tk.Ink.Alpha(0.08)
	}
	return tk.Ink.Alpha(0.06)
}
