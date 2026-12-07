package editor

// tabband.go draws the editor form's top band: the open files as chips
// in the title band, each with the accent dot of the active seat and a
// dirty dot in the close slot until hover. The app measures nothing here;
// labels fit against the chip's own bounds.

import (
	"github.com/antgroup/hugescm/internal/crane/chrome"
	"github.com/antgroup/hugescm/internal/crane/i18n"
	"github.com/antgroup/hugescm/internal/crane/tokens"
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

	NewFile       func()
	Activate      func(i int)
	Close         func(i int)
	TogglePreview func(i int)
}

// TabBand renders the chip row in the title-bar band, past the window
// controls. Chips take their label's width, clamped to the tab bounds,
// and the row scrolls once the set outgrows it.
func TabBand(c *ui.Context, ch Chrome, h Host) {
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
	gap := sz.XS

	plusRoom := sz.Gap + sz.HeadBtn

	room := max(sz.TabMin, winW-left-right-plusRoom)
	// Each chip takes its label's width, as the workbench's file tabs do;
	// the row scrolls once the set outgrows it.
	widths := make([]float32, n)
	fitted := make([]string, n)
	contentW := float32(n-1) * gap
	for i := range h.Tabs {
		widths[i], fitted[i] = tabWidth(c, h.Tabs[i].Label, sz)
		contentW += widths[i]
	}
	scrollW := min(contentW, room)
	bandH := chrome.TabBandHeight(sz, bar.Height)

	ui.Row(c).Height(bandH).Shrink(0).FillWidth().
		AlignItems(ui.Center).Padding(0, right, 0, left).DragWindow().
		Children(func() {
			tabRow(c, ch, h, scrollW, widths, fitted, gap)
			ui.Box(c).Width(sz.Gap).Shrink(0)
			plus := ui.ButtonBase(c.Key("edtab-new")).
				Size(sz.HeadBtn, sz.HeadBtn).Shrink(0).Center().
				Radius(sz.RadiusS).Label(i18n.T("New file"))
			plus.Background(chrome.HoverFace(plus, plus.Hovered(), ch.Theme))
			plus.Children(func() { chrome.IconEl(c, "plus-sign", sz.Icon, ch.Theme.Muted) })
			if plus.Clicked() && h.NewFile != nil {
				h.NewFile()
			}
		})
}

// tabWidth measures one chip by its own label, as the workbench's file
// tabs do. The lead holds the accent dot's runway and the trailing seat
// the close glyph; a name past the ceiling is fitted.
func tabWidth(m chrome.Measurer, label string, sz tokens.Metrics) (w float32, fitted string) {
	fixed := chrome.TabPillPadL + sz.Small + 9 + sz.XS + sz.TabCloseHit + chrome.TabPillPadR
	run, _ := m.MeasureText(1e5, ui.Span{Text: label, Size: sz.TabText, Weight: 500})
	if natural := fixed + run; natural <= sz.TabMax {
		return max(natural, sz.TabMin), label
	}
	return sz.TabMax, chrome.FitLabel(m, label, sz.TabText, sz.TabMax-fixed)
}

// tabRow lays the chips and scrolls the active one into view. The chips
// sit on the window chrome; there is no stadium plate.
func tabRow(c *ui.Context, ch Chrome, h Host, scrollW float32, widths []float32, fitted []string, gap float32) {
	reveal := *h.Active != *h.Reveal
	scroll := ui.ScrollHorizontal(c).Width(scrollW).Height(chrome.TabPillH).Shrink(0).MinWidth(0).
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
			h.Scroll.X = max(0, revealOff-(viewW-activeW)/2)
			*h.Reveal = *h.Active
		})
	scroll.Children(func() {
		ui.Row(c).Height(chrome.TabPillH).Shrink(0).Gap(gap).Children(func() {
			for i := range widths {
				tabChip(c, ch, h, i, widths[i], fitted[i])
			}
		})
	})
}

// tabChip paints one file as the workbench's chip: the active tab lifts
// on the window plane with a hairline ring, the rest stay flat until
// hovered. The close slot shows a muted dirty dot until the chip is
// hovered.
func tabChip(c *ui.Context, ch Chrome, h Host, i int, w float32, fitted string) {
	tk, sz := ch.Theme, ch.Metrics
	tab := h.Tabs[i]
	active := i == *h.Active
	chip := ui.ButtonBase(c.Key("edtab " + tab.Ident)).
		Width(w).Height(chrome.TabPillH).Shrink(0).Radius(sz.RadiusS).
		Role(ui.RoleTab).AccessSelected(active).Label(tab.Label)
	chip.Draw(func(p *ui.Painter, r ui.Rect) {
		arc := [4]float32{sz.RadiusS, sz.RadiusS, sz.RadiusS, sz.RadiusS}
		switch {
		case active:
			p.FillRadii(r, arc, tk.Surface)
			p.Stroke(r, tk.Hairline, sz.RadiusS, sz.HairlineW)
		case chip.Hovered():
			p.FillRadii(r, arc, tk.Sunken2)
		}
	})
	// The preview verb lives on the file's own menu: the band keeps no
	// standing icon, and the sibling tab already shows the open state.
	chip.PopoverMenu(func(m *ui.Menu) {
		if tab.Markdown && tab.PreviewLabel != "" {
			if m.Item(tab.PreviewLabel).Chosen() && h.TogglePreview != nil {
				h.TogglePreview(i)
			}
			m.Separator()
		}
		if m.Item(i18n.T("Close tab")).Chosen() && h.Close != nil {
			h.Close(i)
		}
	})
	chip.Children(func() {
		ui.Row(c).Fill().AlignItems(ui.Center).
			Padding(0, chrome.TabPillPadR, 0, chrome.TabPillPadL).Children(func() {
			// The active chip keeps the shelf's accent dot; inactive chips
			// reserve the same runway so labels share one baseline.
			ui.Box(c).Width(sz.Small).Shrink(0)
			if active {
				ui.Box(c).Size(5, 5).Shrink(0).Radius(2.5).Background(tk.Accent)
				ui.Box(c).Width(sz.XS).Shrink(0)
			} else {
				ui.Box(c).Width(9).Shrink(0)
			}
			ink := tk.Faint
			if active {
				ink = tk.Ink
			}
			if fitted != "" {
				ui.Text(c, fitted).FontSize(sz.TabText).FontWeight(500).
					TextColor(ink).Shrink(1).MaxLines(1).MinWidth(0).Ellipsis("…")
			}
			ui.Spacer(c).Grow(1)
			closed := false
			hovered := chip.Hovered()
			x := ui.ButtonBase(c.Key("edtab-close "+tab.Ident)).
				Size(sz.TabCloseHit, sz.TabCloseHit).Shrink(0).
				Center().Radius(sz.RadiusS).Label(i18n.T("Close ") + tab.Label)
			x.Background(chrome.HoverFace(x, x.Hovered(), tk))
			xInk := ui.Transparent
			switch {
			case active:
				xInk = tk.Ink
			case hovered:
				xInk = tk.Muted
			}
			x.Children(func() {
				if tab.Dirty && !hovered {
					ui.Box(c).Size(5, 5).Shrink(0).
						Radius(2.5).Background(tk.Muted)
					return
				}
				chrome.IconEl(c, "cancel-01", sz.Icon, xInk)
			})
			if x.Clicked() && (active || hovered) && h.Close != nil {
				closed = true
				h.Close(i)
			}
			if chip.Clicked() && !closed && h.Activate != nil {
				h.Activate(i)
			}
		})
	})
}
