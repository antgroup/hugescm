package settings

// view.go is the settings page: the title band, the section rail, the
// active pane's cards and the two editors. Full-window — the window's
// own chrome is the outer frame.

import (
	"strings"

	"github.com/antgroup/hugescm/internal/crane/chrome"
	"github.com/antgroup/hugescm/internal/crane/i18n"
	"github.com/antgroup/hugescm/internal/crane/tokens"
	"github.com/egoist/mygo/ui"
)

// View paints the settings page.
func View(c *ui.Context, ch Chrome, h *Host) {
	tk, sz := ch.Theme, ch.Metrics
	bar := c.TitleBar()
	// The title band takes its rent from the page; the column's floor
	// shrinks with it so a short pane still anchors to the bottom pad.
	_, winH := c.Size()
	floor := sheetFloor(winH, bar.Height, sz)
	ui.Column(c).Fill().Background(tk.Floor).Children(func() {
		titleBar(c, ch)
		ui.Row(c).Fill().Padding(sz.Pad).Gap(sz.Gap).Label(i18n.T("Settings")).
			AlignItems(ui.Start).Children(func() {
			nav(c, ch, h)
			ui.Box(c).Width(sz.HairlineW).FillHeight().Shrink(0).Background(tk.Hairline)
			ui.Scroll(c).Grow(1).FillHeight().MinHeight(0).FillWidth().
				Justify(ui.Start).AlignItems(ui.Center).Children(func() {
				// the column claims the page height as its floor, and caps
				// its width so a wide window centres the sheet instead of
				// stretching every label and control to the edges
				ui.Column(c).FillWidth().MaxWidth(ContentW).
					MinHeight(floor).Gap(sz.Gap).Children(func() {
					pane(c, ch, h)
				})
			})
		})
	})
	profileEditor(c, ch, h)
	keyEditor(c, ch, h)
}

// pane dispatches the selected section.
func pane(c *ui.Context, ch Chrome, h *Host) {
	switch *h.Pane {
	case 1:
		terminalPane(c, ch, h)
	case 2:
		keyboardPane(c, ch, h)
	case 3:
		startupPane(c, ch, h)
	case 4:
		aboutPane(c, ch, h)
	default:
		appearancePane(c, ch, h)
	}
}

// sheetFloor is the cards column's floor for a page winH tall: the page
// less its two pads and the title band it houses. The live height keeps
// a resized window's sheet exact instead of trusting the shipped one.
func sheetFloor(winH, barH float32, sz tokens.Metrics) float32 {
	return max(winH-barH-2*sz.Pad, 0)
}

// titleBar draws the hidden title bar's band on the page floor, so the
// window chrome and the settings surface read as one color.
func titleBar(c *ui.Context, ch Chrome) {
	tk, sz := ch.Theme, ch.Metrics
	bar := c.TitleBar()
	if bar.Height <= 0 {
		return
	}
	left := max(bar.Left, sz.Pad)
	if bar.Left > sz.Pad {
		left += sz.TitlePad
	}
	ui.Row(c).Height(bar.Height).Shrink(0).FillWidth().AlignItems(ui.Center).
		Background(tk.Floor).Padding(0, sz.Pad, 0, left).DragWindow().
		Children(func() {
			i18n.Text(c, "Settings").FontSize(sz.TitleSize).FontWeight(600).
				TextColor(tk.Ink).Shrink(0)
		})
}

// nav is the left section rail.
func nav(c *ui.Context, ch Chrome, h *Host) {
	tk, sz := ch.Theme, ch.Metrics
	titles := []string{"Appearance", "Terminal", "Keyboard", "Startup", "About"}
	ui.Column(c).Width(NavW).Shrink(0).FillHeight().Gap(sz.XS / 2).
		Label("Settings sections").Children(func() {
		for i, title := range titles {
			active := *h.Pane == i
			b := ui.ButtonBase(c.Key("settings-nav-" + strings.ToLower(title))).
				FillWidth().Height(NavRowH).Shrink(0).Radius(sz.RadiusS).
				Role(ui.RoleToggleButton).Checked(active).Label(i18n.T("Settings section ") + i18n.T(title))
			b.Background(chrome.RowFace(b, active, tk))
			navMark(b, active, tk, sz)
			b.Children(func() {
				col := tk.Muted
				if active {
					col = tk.Ink
				}
				i18n.Text(c, title).FontSize(sz.BodySize).TextColor(col).MaxLines(1).
					Grow(1).Shrink(1).Padding(0, sz.Gap, 0, sz.Gap+sz.XS)
			})
			if b.Clicked() {
				h.SetPane(i)
			}
		}
	})
}

// navMark paints the nav's selected ink mark.
func navMark(row ui.Element, selected bool, tk tokens.Theme, sz tokens.Metrics) {
	if !selected {
		return
	}
	row.DrawOver(func(p *ui.Painter, r ui.Rect) {
		p.Fill(ui.Rect{
			X: r.X + sz.HairlineW, Y: r.Y + sz.XS,
			W: 3 * sz.HairlineW, H: r.H - 2*sz.XS,
		}, tk.Ink, sz.HairlineW)
	})
}
