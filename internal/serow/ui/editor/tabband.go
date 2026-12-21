package editor

// tabband.go draws the editor form's top band: the open files as chips
// in the title band, each with the accent dot of the active seat and a
// dirty dot in the close slot until hover. The app measures nothing here;
// labels fit against the chip's own bounds.

import (
	"github.com/antgroup/hugescm/internal/serow/chrome"
	"github.com/antgroup/hugescm/internal/serow/i18n"
	"github.com/antgroup/hugescm/internal/serow/tokens"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// Chrome is the app-side rendering the band rides on.
type Chrome struct {
	Theme   tokens.Theme
	Metrics tokens.Metrics
}

// Tab is one open file's chip. The dirty mark is the save baseline's
// display: the app computes it, the band paints it.
type Tab struct {
	Ident string
	Label string // the accessible label
	Dirty bool
	// Markdown and PreviewLabel enable the rendered-preview verb on the
	// chip's context menu; PreviewLabel is the app's current verb wording.
	Markdown     bool
	PreviewLabel string
}

// Host is one frame's band data, state pointers and verbs.
type Host struct {
	Tabs   []Tab
	Active *int
	Scroll *ui.ScrollState
	Reveal *int

	NewFile            func()
	Activate           func(i int)
	Close              func(i int)
	TogglePreview      func(i int)
	CanOpenInNewWindow func(i int) bool
	OpenInNewWindow    func(i int)
}

// TabBand renders the chip row in the title-bar band, past the window
// controls. Chips take their label's width, clamped to the tab bounds,
// and the row scrolls once the set outgrows it.
func TabBand(ch Chrome, h Host) {
	c := ui.Current()
	if len(h.Tabs) == 0 {
		return
	}
	sz := ch.Metrics
	bar := c.TitleBar()
	n := len(h.Tabs)
	gap := sz.XS

	// Each chip takes its label's width, as the workbench's file tabs do;
	// the row scrolls once the set outgrows it.
	widths := make([]float32, n)
	fitted := make([]string, n)
	contentW := float32(n-1) * gap
	for i := range h.Tabs {
		widths[i], fitted[i] = tabWidth(chrome.TextMeasurer{}, h.Tabs[i].Label, sz)
		contentW += widths[i]
	}

	ui.Row().Style(
		// The band follows a title bar that lands after the build.
		s.Dynamic(func() s.Attr {
			b := bar.Get()
			return s.Of(s.Height(chrome.TabBandHeight(sz, b.Height)), s.Padding(0, max(sz.Pad, b.Right), 0, tabLeft(sz, b)))
		}),
		s.NoShrink(true), s.Width(s.Fill), s.Align(s.Center),
	).DragWindow().
		Children(func() {
			tabRow(c, ch, h, bar, contentW, widths, fitted, gap)
			ui.Box().Style(s.Width(sz.Gap), s.NoShrink(true))
			plus := ui.ButtonBase().Key("edtab-new").
				Style(s.Width(sz.HeadBtn), s.Height(sz.HeadBtn), s.NoShrink(true), s.Align(s.Center), s.Justify(s.Center), s.Radius(sz.RadiusS), chrome.HoverFace(ch.Theme)).
				Label(i18n.T("New file"))
			plus.Children(func() { chrome.IconEl("plus-sign", sz.Icon, ch.Theme.Muted) })
			if h.NewFile != nil {
				plus.OnClick(h.NewFile)
			}
		})
}

// tabLeft is the band's clearance from the window's left edge: the
// traffic lights' room plus a pad on macOS, else the plain pad.
func tabLeft(sz tokens.Metrics, b ui.TitleBar) float32 {
	if b.Left > 0 {
		return b.Left + sz.TitlePad
	}
	return sz.Pad
}

// tabRoom is the row's visible width: the window less both clearances
// and the new-file button, collapsed to the shortest chip's seat. It
// reads the window size and title bar in the element's binding, so a
// resize re-fits the row without a page rebuild.
func tabRoom(c *ui.Context, sz tokens.Metrics, bar ui.Reader[ui.TitleBar], contentW float32) float32 {
	b := bar.Get()
	room := max(sz.TabMin, c.Size().Get().Width-tabLeft(sz, b)-max(sz.Pad, b.Right)-(sz.Gap+sz.HeadBtn))
	return min(contentW, room)
}

// tabWidth measures one chip by its own label, as the workbench's file
// tabs do. The lead holds the accent dot's runway and the trailing seat
// the close glyph; a name past the ceiling is fitted.
func tabWidth(m chrome.Measurer, label string, sz tokens.Metrics) (w float32, fitted string) {
	fixed := chrome.TabPillPadL + sz.Small + 9 + sz.XS + sz.TabCloseHit + chrome.TabPillPadR
	run, _ := m.MeasureText(1e5, ui.Span{Text: label, Style: s.Of(s.FontSize(sz.TabText), s.FontWeight(500))})
	if natural := fixed + run; natural <= sz.TabMax {
		return max(natural, sz.TabMin), label
	}
	return sz.TabMax, chrome.FitLabel(m, label, sz.TabText, sz.TabMax-fixed)
}

// tabRow lays the chips and scrolls the active one into view. The chips
// sit on the window chrome; there is no stadium plate.
func tabRow(c *ui.Context, ch Chrome, h Host, bar ui.Reader[ui.TitleBar], contentW float32, widths []float32, fitted []string, gap float32) {
	sz := ch.Metrics
	reveal := *h.Active != *h.Reveal
	scroll := ui.ScrollView().Style(s.Direction(s.Horizontal), s.Overflow(s.ScrollX),
		s.Width(func() float32 { return tabRoom(c, sz, bar, contentW) }),
		s.Height(chrome.TabPillH), s.NoShrink(true), s.MinWidth(0)).
		TrackScroll(h.Scroll).Scrollbars(false).
		Draw(func(_ *ui.Painter, r ui.Rect) {
			if !reveal || len(widths) == 0 {
				return
			}
			active := *h.Active
			if active < 0 || active >= len(widths) {
				active = 0
			}
			revealOff := float32(0)
			for i := 0; i < active; i++ {
				revealOff += widths[i] + gap
			}
			activeW := widths[active]
			viewW := r.W
			if viewW < activeW || viewW <= 0 {
				viewW = activeW
			}
			h.Scroll.ScrollTo(max(0, revealOff-(viewW-activeW)/2), h.Scroll.Y())
			*h.Reveal = *h.Active
		})
	scroll.Children(func() {
		ui.Row().Style(s.Height(chrome.TabPillH), s.NoShrink(true), s.Gap(gap)).Children(func() {
			for i := range widths {
				tabChip(ch, h, i, widths[i], fitted[i])
			}
		})
	})
}

// tabChip paints one file as the workbench's chip: the active tab lifts
// on the window plane with a hairline ring, the rest stay flat until
// hovered. The close slot shows a muted dirty dot until the chip is
// hovered.
func tabChip(ch Chrome, h Host, i int, w float32, fitted string) {
	tk, sz := ch.Theme, ch.Metrics
	tab := h.Tabs[i]
	active := i == *h.Active
	hover := ui.NewSignal(false)
	attrs := []s.Attr{
		s.Width(w), s.Height(chrome.TabPillH), s.NoShrink(true), s.Radius(sz.RadiusS),
		s.Hover(s.Background(tk.Sunken2)),
	}
	if active {
		attrs = append(attrs, s.Background(tk.Surface), s.BorderWidth(sz.HairlineW), s.BorderColor(tk.Hairline))
	}
	chip := ui.ButtonBase().Key("edtab " + tab.Ident).
		Style(attrs...).
		Role(ui.RoleTab).AccessSelected(active).Label(tab.Label)
	chip.OnHover(hover.Set)
	// The preview verb lives on the file's own menu: the band keeps no
	// standing icon, and the sibling tab already shows the open state.
	chip.PopoverMenu(func(m *ui.Menu) {
		added := false
		if h.OpenInNewWindow != nil && (h.CanOpenInNewWindow == nil || h.CanOpenInNewWindow(i)) {
			m.Item(i18n.T("Open in new window")).OnClick(func() {
				h.OpenInNewWindow(i)
			})
			added = true
		}
		if tab.Markdown && tab.PreviewLabel != "" {
			m.Item(tab.PreviewLabel).OnClick(func() {
				if h.TogglePreview != nil {
					h.TogglePreview(i)
				}
			})
			added = true
		}
		if added {
			m.Separator()
		}
		m.Item(i18n.T("Close tab")).OnClick(func() {
			if h.Close != nil {
				h.Close(i)
			}
		})
	})
	closed := false
	chip.Children(func() {
		ui.Row().Style(s.Width(s.Fill), s.Height(s.Fill), s.Align(s.Center), s.Padding(0, chrome.TabPillPadR, 0, chrome.TabPillPadL)).Children(func() {
			// The active chip keeps the shelf's accent dot; inactive chips
			// reserve the same runway so labels share one baseline.
			ui.Box().Style(s.Width(sz.Small), s.NoShrink(true))
			if active {
				ui.Box().Style(s.Width(5), s.Height(5), s.NoShrink(true), s.Radius(2.5), s.Background(tk.Accent))
				ui.Box().Style(s.Width(sz.XS), s.NoShrink(true))
			} else {
				ui.Box().Style(s.Width(9), s.NoShrink(true))
			}
			ink := tk.Faint
			if active {
				ink = tk.Ink
			}
			if fitted != "" {
				ui.Text(fitted).Style(s.FontSize(sz.TabText), s.FontWeight(500), s.TextColor(ink), s.Shrink(1), s.MaxLines(1), s.MinWidth(0), s.Ellipsis("…"))
			}
			ui.Spacer().Style(s.Grow(1))
			x := ui.ButtonBase().Key("edtab-close "+tab.Ident).
				Style(s.Width(sz.TabCloseHit), s.Height(sz.TabCloseHit), s.NoShrink(true), s.Align(s.Center), s.Justify(s.Center), s.Radius(sz.RadiusS), chrome.HoverFace(tk)).
				Label(i18n.T("Close ") + tab.Label)
			x.Children(func() {
				ui.Show(func() bool { return tab.Dirty && !hover.Get() }, func() {
					ui.Box().Style(s.Width(5), s.Height(5), s.NoShrink(true), s.Radius(2.5), s.Background(tk.Muted))
				}, func() {
					// The glyph's ink follows the hover in its own binding:
					// a clean chip keeps this branch mounted as the hover
					// comes and goes.
					chrome.IconElBound("cancel-01", sz.Icon, func() s.Color {
						switch {
						case active:
							return tk.Ink
						case hover.Get():
							return tk.Muted
						}
						return s.Transparent
					})
				})
			})
			x.OnClick(func() {
				closed = true
				if h.Close != nil {
					h.Close(i)
				}
			})
			chip.OnClick(func() {
				if !closed && h.Activate != nil {
					h.Activate(i)
				}
			})
		})
	})
}
