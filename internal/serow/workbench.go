package serow

// workbench.go arranges the full workbench page: the middle band's rail,
// list card and right pane, the diagnostics page band and the terminal split's
// seat. shell.go owns the window frame and the single-face forms.

import (
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// sidebarSignal resolves the tab's sidebar split width, seeding the
// default width when there is no tab yet.
func (a *App) sidebarSignal(tab *workspaceTab, sz metrics) *ui.Signal[float32] {
	if tab != nil {
		return tab.sidebarSplit(sz.ListMin, sz.ListMax, sz.List)
	}
	if a.listW == 0 {
		a.listW = sz.List
	}
	return nil
}

// clampMidHeight keeps the terminal split's seat inside the window's
// available height and seeds its default seat.
func (a *App) clampMidHeight(winH float32, sz metrics) {
	avail := max(0, winH-sz.Strip-sz.StatusH-2*sz.HairlineW)
	mid := a.midH.Peek()
	if mid == 0 {
		mid = avail - sz.TermHDefault
	}
	mid = max(sz.TermMin, min(avail-sz.ChromeEdge-sz.TermMin, mid))
	if mid != a.midH.Peek() {
		a.midH.Set(mid)
	}
}

// workbenchPage paints the window plate's page: tab bar, archive band and
// status bar, with the terminal zoom taking the whole page.
func (a *App) workbenchPage(tk theme, sz metrics, tab *workspaceTab, diagnosticsView bool, middle func()) {
	// A zoomed terminal replaces the tab bar with its own title row. The
	// collapsed panel shrinks to its thin bar without touching midH.
	if !a.termOpen || !a.termZoom {
		a.fileTabBar(tk, sz)
	}
	switch {
	case a.termOpen && a.termZoom:
		// Zoomed terminal fills the window; midH is kept for the unzoom.
		a.terminalPanel(tk, sz, true)
	case diagnosticsView:
		// The diagnostics page hides every terminal seat while the pty keeps running.
		a.diagnosticsBand(tk, sz, tab)
	default:
		middle()
	}
	// A zoomed terminal also hides the bottom status bar.
	if !a.termOpen || !a.termZoom {
		a.statusBar(tk, sz)
	}
	a.workbenchFloats(tk, sz, diagnosticsView)
}

// workPaneMinW is the least room the working pane keeps beside the
// sidebar while the split's upper bound follows the window.
const workPaneMinW float32 = 360

// workbenchMiddle paints the middle band: rail, list card and right pane.
func (a *App) workbenchMiddle(tk theme, sz metrics, tab *workspaceTab, list func(float32), surface func(), sideSig *ui.Signal[float32], diagnosticsView bool, listW *float32, winW float32) {
	rightPane := func() { a.workbenchRightPane(tk, sz, surface) }
	ui.Row().Style(s.Width(s.Fill), s.Height(s.Fill), s.MinHeight(0), s.Align(s.Stretch), s.Padding(sz.Pad, sz.Pad, sz.Pad, sz.Pad)).Children(func() {
		a.rail(tk, sz)
		// The diagnostics view owns the middle band; no file-tab surface mounts here.
		if diagnosticsView {
			a.diagnosticsPage(tk, sz, tab, winW)
			return
		}
		if sideSig != nil {
			// One split owns the list card and the working pane: folding
			// the sidebar hides its pane and keeps what it holds, as a
			// sidebar the user puts away. Gap(0) keeps the shared seam
			// the cards draw, no divider line.
			ui.Effect(func() { tab.sidebarW = sideSig.Get() })
			ui.Split(sideSig,
				// The split owns the width; the card fills its pane, so a
				// drag resizes it in place.
				func() { list(0) },
				rightPane,
			).Gap(0).
				// The sidebar's upper bound shrinks with the room so a
				// narrow window keeps a usable working pane beside it.
				LimitsFunc(func(room float32) ui.SplitLimits {
					hi := min(sz.ListMax, max(sz.ListMin, room-workPaneMinW))
					return ui.SplitLimits{FirstMin: sz.ListMin, FirstMax: hi}
				}).
				Collapsed(a.sidebarCollapsed).
				Style(s.Grow(1), s.MinWidth(0), s.MinHeight(0))
			return
		}
		if !a.sidebarCollapsed {
			list(*listW)
		}
		rightPane()
	})
}

// workbenchRightPane stacks the working surface over the terminal panel.
func (a *App) workbenchRightPane(tk theme, sz metrics, surface func()) {
	if a.termOpen && a.termCollapsed {
		ui.Column().Style(s.Grow(1), s.MinWidth(0), s.MinHeight(0)).Children(func() {
			ui.Column().Style(s.Grow(1), s.MinWidth(0), s.MinHeight(0)).Children(func() {
				surface()
			})
			a.terminalPanel(tk, sz, true)
		})
		return
	}
	if a.termOpen {
		// The split gap owns the seam; the terminal card paints no top margin.
		ui.SplitVertical(a.midH,
			func() {
				ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill), s.MinWidth(0), s.MinHeight(0)).Children(func() {
					surface()
				})
			},
			func() { a.terminalPanel(tk, sz, true) },
		).Gap(sz.ChromeEdge).Style(s.Grow(1), s.MinHeight(0))
		return
	}
	ui.Column().Style(s.Grow(1), s.MinWidth(0), s.MinHeight(0)).Children(func() {
		surface()
	})
}

// diagnosticsBand paints the diagnostics page band and its rail.
func (a *App) diagnosticsBand(tk theme, sz metrics, tab *workspaceTab) {
	winW := ui.Current().Size().Peek().Width
	ui.Row().Style(s.Width(s.Fill), s.Height(s.Fill), s.MinHeight(0), s.Align(s.Stretch), s.Padding(sz.Pad, sz.Pad, sz.Pad, sz.Pad)).Children(func() {
		a.rail(tk, sz)
		a.diagnosticsPage(tk, sz, tab, winW)
	})
}

// diagnosticsPage seats the diagnostics card or stage pane inside the middle band.
func (a *App) diagnosticsPage(tk theme, sz metrics, tab *workspaceTab, winW float32) {
	if a.sidebarCollapsed {
		// The collapsed card shares the padded wrapper for its seams.
		a.diagnosticsStagePane(tk, sz)
		return
	}
	a.diagnosticsMiddle(tk, sz, tab, winW)
}
