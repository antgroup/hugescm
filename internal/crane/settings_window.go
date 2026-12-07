package crane

// settings_window.go owns the settings window's lifecycle, options and
// page wiring. The page itself lives in internal/crane/ui/settings.

import (
	"runtime"
	"runtime/debug"

	"github.com/antgroup/hugescm/internal/crane/i18n"
	settingsui "github.com/antgroup/hugescm/internal/crane/ui/settings"
	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
)

// settingsWindow opens (or focuses) the ONE cached settings window —
// the rail's gear and the terminal panel's own title bar both land
// here. The window carries the surface the sheet carried
// (settingsWindowView); its own chrome owns the open state from there,
// and OnClosed clears the cache so the next press builds a fresh one.
func (a *App) settingsWindow() {
	a.mu.Lock()
	win := a.settingsWin
	a.mu.Unlock()
	if win != nil {
		win.Focus()
		return
	}
	a.settingsPane = 0 // the window opens on Appearance
	w := mygo.NewWindow(a.settingsWindowOptions())
	w.OnClosed(func() {
		a.mu.Lock()
		if a.settingsWin == w {
			a.settingsWin = nil
		}
		a.mu.Unlock()
	})
	a.mu.Lock()
	a.settingsWin = w
	a.mu.Unlock()
}

// settingsWindowOptions assembles the settings window's own options —
// settingsWindow opens with them and the probe reads them (the window
// itself lives on the real machine only).
func (a *App) settingsWindowOptions() mygo.WindowOptions {
	opts := mygo.WindowOptions{
		Title:  i18n.T("Settings"),
		Width:  settingsWinW,
		Height: settingsWindowBook(),
		// The book is the PAGE AREA's height (mygo's UseContentSize).
		// The page draws its own title band under the window controls, so
		// the chrome and the settings floor are one surface.
		UseContentSize: true,
		Parent:         a.mainWin,
		Content:        ui.View(a.settingsWindowView),
		StateKey:       "settings-v2", // the nav surface's key, not the old two-card state
	}
	if runtime.GOOS == "darwin" {
		opts.TitleBarStyle = mygo.TitleBarHiddenInset
		opts.TrafficLightPosition = &mygo.Point{X: 10, Y: 12}
	} else {
		opts.TitleBarStyle = mygo.TitleBarHidden
	}
	if runtime.GOOS == "linux" {
		// The page rounds through the window's own cut (mygo #2606): the
		// settings surface paints to the edges with no plate radius.
		opts.Transparent = true
		opts.CornerRadius = windowCornerDIP()
	}
	return opts
}

// settingsWindowBook is the window's page height. The nav and the
// panes are laid out to fit it; the content column scrolls when a
// profile list outgrows the sheet, so the book stays stable.
func settingsWindowBook() int { return settingsui.WinH }

// settingsWindowView is the settings window's surface: the nav rail and
// the active pane's cards. Full-window — the window's own chrome is the
// outer frame.
func (a *App) settingsWindowView(c *ui.Context) {
	// The window is its own ui.View, so the shell's per-frame theme
	// aiming does not reach it: without this line every look-less
	// widget falls back to mygo's stock theme (the switch track and the
	// input focus ring painted Apple blue beside the app's cyan).
	c.SetTheme(appTheme(c.Theme().Dark))
	if c.Zoom() != uiZoom {
		c.SetZoom(uiZoom)
	}
	tk, sz := tokens(c.Theme().Dark), sizes()
	settingsui.View(c, a.settingsChrome(tk, sz), a.settingsHost())
	a.settingsDialogs(c)
}

// settingsDialogs hosts the two modal lanes the window owns outside the
// page: the spawn restart and the profile delete confirms.
func (a *App) settingsDialogs(c *ui.Context) {
	// Spawn-only settings need a fresh surface; the confirm names the
	// cost (a running foreground process is lost).
	if ui.AlertDialog(c, &a.confirmRestart, i18n.T("Restart shell"),
		i18n.T("The running shell is replaced. Its foreground process is lost; scrollback restarts empty."),
		i18n.T("Cancel"), i18n.T("Restart shell")) == 1 {
		a.restartTermView()
	}
	if ui.AlertDialogWith(c, &a.confirmProfileDel, i18n.T("Delete profile"),
		i18n.T("The profile is removed from the config file. A running shell keeps its spawn."),
		ui.AlertButton{Label: i18n.T("Cancel")},
		ui.AlertButton{Label: i18n.T("Delete"), Destructive: true}) == 1 {
		a.deleteProfile(a.profileDelIdx)
	}
}

// buildInfo reads the Go build's stamp: the module version and the VCS
// settings the toolchain embeds; a plain `go run` answers devel. The
// release stamps win when the linker set them.
func buildInfo() (version, commit, built string) {
	version, commit, built = "devel", "—", "—"
	if bi, ok := debug.ReadBuildInfo(); ok {
		if bi.Main.Version != "" && bi.Main.Version != "(devel)" {
			version = bi.Main.Version
		}
		for _, s := range bi.Settings {
			switch s.Key {
			case "vcs.revision":
				if len(s.Value) > 12 {
					commit = s.Value[:12]
				} else if s.Value != "" {
					commit = s.Value
				}
			case "vcs.time":
				if s.Value != "" {
					built = s.Value
				}
			}
		}
	}
	if buildVersion != "" {
		version = buildVersion
	}
	if buildCommitStamp != "" {
		commit = buildCommitStamp
	}
	if buildTimeStamp != "" {
		built = buildTimeStamp
	}
	return version, commit, built
}
