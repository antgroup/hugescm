package settings

// view.go is the settings page: the section rail, the island surface
// with its page heading and cards, and the two editors. Full-window —
// the window's own chrome is the outer frame.

import (
	"strings"

	"github.com/antgroup/hugescm/internal/serow/chrome"
	"github.com/antgroup/hugescm/internal/serow/i18n"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// View paints the settings page.
func View(ch Chrome, h *Host) {
	tk := ch.Theme
	floor := tk.Floor
	if ch.Glass {
		floor = tk.Floor.Alpha(0.62)
	}
	ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill), s.Background(floor)).Children(func() {
		titleBar(ch)
		ui.Row().Style(s.Width(s.Fill), s.Height(s.Fill), s.MinHeight(0),
			s.Padding(IslandGap, IslandGap, IslandGap, 0), s.Align(s.Start)).Label(i18n.T("Settings")).
			Children(func() {
				nav(ch, h)
				ui.Box().Style(s.Width(IslandGap), s.Height(s.Fill), s.NoShrink(true))
				island(ch, h)
			})
	})
	profileEditor(ch, h)
	keyEditor(ch, h)
	codeMapEditor(ch, h)
}

// island is the rounded content surface: the page heading, its hairline
// and the scrolling card stack.
func island(ch Chrome, h *Host) {
	tk, sz := ch.Theme, ch.Metrics
	ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill), s.MinHeight(0), s.Grow(1),
		s.Background(tk.Surface), s.BorderWidth(sz.HairlineW), s.BorderColor(tk.BlockEdge),
		s.Radius(IslandRadius), s.Overflow(s.Clip)).Label("Settings island").Children(func() {
		ui.Column().Style(s.Width(s.Fill), s.Height(PageHeadH), s.NoShrink(true),
			s.Padding(24, 2*CardPad, 16, 2*CardPad)).Children(func() {
			ui.Row().Style(s.Width(s.Fill), s.Height(32), s.Align(s.Center)).Children(func() {
				i18n.Text(paneTitle(h.Pane.Peek())).Style(
					s.FontSize(PageTitlePx), s.FontWeight(500), s.TextColor(tk.Ink), s.MaxLines(1))
			})
		})
		ui.Row().Style(s.Width(s.Fill), s.Height(sz.HairlineW), s.NoShrink(true), s.Padding(0, 2*CardPad, 0, 2*CardPad)).Children(func() {
			ui.Box().Style(s.Width(s.Fill), s.Height(sz.HairlineW), s.Background(tk.Hairline))
		})
		ui.ScrollView().Style(s.Width(s.Fill), s.Grow(1), s.Height(s.Fill), s.MinHeight(0), s.Justify(s.Start)).
			TrackScroll(h.Scroll).Children(func() {
			ui.Column().Style(s.Width(s.Fill), s.Padding(CardPad), s.Gap(CardGap)).Children(func() {
				pane(ch, h)
			})
		})
	})
}

// paneTitle names one section (the nav row's label and the page heading).
func paneTitle(i int) string {
	switch i {
	case 1:
		return "Terminal"
	case 2:
		return "Keyboard"
	case 3:
		return "Startup"
	case 4:
		return "About"
	}
	return "Appearance"
}

// pane dispatches the selected section.
func pane(ch Chrome, h *Host) {
	switch h.Pane.Peek() {
	case 1:
		terminalPane(ch, h)
	case 2:
		keyboardPane(ch, h)
	case 3:
		startupPane(ch, h)
	case 4:
		aboutPane(ch, h)
	default:
		appearancePane(ch, h)
	}
}

// titleBar draws the hidden title bar's band on the page floor, so the
// window chrome and the settings surface read as one color.
func titleBar(ch Chrome) {
	c := ui.Current()
	tk, sz := ch.Theme, ch.Metrics
	bar := c.TitleBar()
	if bar.Peek().Height <= 0 {
		return
	}
	floor := tk.Floor
	if ch.Glass {
		floor = tk.Floor.Alpha(0.62)
	}
	// The band always mounts and its rent follows the live title bar: a
	// hidden bar (height 0) makes it collapse, and SetTitleBar after the
	// page was built still shows it.
	ui.Row().Style(
		s.Dynamic(func() s.Attr {
			b := bar.Get()
			left := max(b.Left, sz.Pad)
			if b.Left > sz.Pad {
				left += sz.TitlePad
			}
			return s.Of(s.Height(b.Height), s.Padding(0, sz.Pad, 0, left))
		}),
		s.NoShrink(true), s.Width(s.Fill), s.Align(s.Center), s.Background(floor),
	).DragWindow().
		Children(func() {
			i18n.Text("Settings").Style(s.FontSize(sz.TitleSize), s.FontWeight(600), s.TextColor(tk.Ink), s.NoShrink(true))
		})
}

// nav is the left section rail: a wide column of 44px rows with an icon
// and label, matching kosca's settings sidebar.
func nav(ch Chrome, h *Host) {
	tk, sz := ch.Theme, ch.Metrics
	titles := []string{"Appearance", "Terminal", "Keyboard", "Startup", "About"}
	icons := []string{"settings-01", "command-line", "keyboard", "folder-01", "info"}
	ui.Column().Style(s.Width(NavW), s.NoShrink(true), s.Height(s.Fill),
		s.Padding(0, NavPad, 0, NavPad), s.Gap(NavGap)).
		Label("Settings sections").Children(func() {
		for i, title := range titles {
			active := h.Pane.Peek() == i
			b := ui.ButtonBase().Key("settings-nav-"+strings.ToLower(title)).
				Style(s.Width(s.Fill), s.Height(NavRowH), s.NoShrink(true), s.Radius(sz.RadiusM)).
				Role(ui.RoleToggleButton).Checked(active).Label(i18n.T("Settings section ") + i18n.T(title))
			b.Style(chrome.RowFace(tk, active))
			b.Children(func() {
				col := tk.Muted
				weight := 400
				if active {
					col = tk.Ink
					weight = 500
				}
				ui.Row().Style(s.Width(s.Fill), s.Height(s.Fill), s.Align(s.Center),
					s.Gap(6), s.Padding(0, NavPad, 0, NavPad)).Children(func() {
					chrome.IconEl(icons[i], 14, col)
					i18n.Text(title).Style(s.FontSize(sz.BodySize), s.FontWeight(weight), s.TextColor(col),
						s.MaxLines(1), s.Grow(1), s.Shrink(1))
				})
			})
			b.OnClick(func() {
				h.SetPane(i)
			})
		}
	})
}
