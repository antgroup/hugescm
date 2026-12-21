package serow

// settings_window.go owns the settings window's lifecycle, options and
// page wiring. The page itself lives in internal/serow/ui/settings.

import (
	"runtime"
	"runtime/debug"

	"github.com/antgroup/hugescm/internal/serow/i18n"
	settingsui "github.com/antgroup/hugescm/internal/serow/ui/settings"
	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
)

// settingsWindow opens (or focuses) the ONE cached settings window —
// the rail's gear and the terminal panel's own title bar both land
// here. The window carries the surface the sheet carried
// (settingsWindowView); its own chrome owns the open state from there,
// and OnClosed clears the cache so the next press builds a fresh one.
func (a *App) settingsWindow() {
	a.settingsWindowPane(0)
}

// settingsWindowPane opens (or focuses) the settings window on a section:
// 0 Appearance, 1 Terminal, 2 Keyboard, 3 Startup, 4 About.
func (a *App) settingsWindowPane(pane int) {
	a.ensureSettingsSignals()
	a.mu.Lock()
	win := a.settingsWin
	a.mu.Unlock()
	if win != nil {
		a.settingsPane.Set(pane)
		a.resetSettingsScroll()
		a.invalidateSettings()
		win.Invalidate()
		win.Focus()
		return
	}
	a.settingsPane.Set(pane)
	a.resetSettingsScroll()
	w := mygo.NewWindow(a.settingsWindowOptions())
	w.OnClosed(func() {
		a.mu.Lock()
		if a.settingsWin == w {
			a.settingsWin = nil
			if a.settingsOwner == a {
				a.settingsOwner = nil
			}
		}
		a.mu.Unlock()
	})
	a.mu.Lock()
	a.settingsWin = w
	a.settingsOwner = a
	a.mu.Unlock()
}

// settingsWindowOptions assembles the settings window's own options —
// settingsWindow opens with them and the probe reads them (the window
// itself lives on the real machine only).
func (a *App) settingsWindowOptions() mygo.WindowOptions {
	opts := mygo.WindowOptions{
		Title:     i18n.T("Settings"),
		Width:     settingsWinW,
		Height:    settingsWindowBook(),
		MinWidth:  settingsui.MinWinW,
		MinHeight: settingsui.MinWinH,
		// The book is the PAGE AREA's height (mygo's UseContentSize).
		// The page draws its own title band under the window controls, so
		// the chrome and the settings floor are one surface.
		UseContentSize: true,
		Parent:         a.mainWin,
		Content:        ui.View(a.settingsWindowView),
		StateKey:       "settings-v3", // the island layout's own key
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
	a.mu.Lock()
	glass := a.glassOn
	a.mu.Unlock()
	if glass {
		opts.Transparent = true
		opts.Vibrancy = mygo.VibrancyGlass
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
func (a *App) settingsWindowView() {
	// The window is its own ui.View, so the shell's per-frame theme
	// aiming does not reach it: without this line every look-less
	// widget falls back to mygo's stock theme (the switch track and the
	// input focus ring painted Apple blue beside the app's cyan).
	c := ui.Current()
	a.ensureSettingsSignals()
	a.ensureDialogSignals()
	a.applyWindowTheme(c)
	if ui.Untrack(c.Zoom) != uiZoom {
		c.SetZoom(uiZoom)
	}
	// Per mount, like the shell's: an earlier settings window's Show must
	// not follow this one's rebuilds.
	a.settingsVer = ui.NewSignal(0)
	// As the shell's view, the rebuild rides Show so an editor the app
	// keeps across frames is unmounted before it mounts anew; both
	// branches paint the page.
	build := func() {
		a.settingsPending.Store(false)
		a.applyWindowTheme(c)
		tk, sz := tokens(bodyDark(c)), sizes()
		settingsui.View(a.settingsChrome(tk, sz), a.settingsHost())
		a.settingsDialogs()
	}
	// The band's presence also remounts: the page mounts the title band
	// only once the window reports one (SetTitleBar can land later).
	bar := c.TitleBar()
	ui.Show(func() bool {
		return ((a.settingsVer.Get()&1 == 0) != c.Theme().Dark) != (bar.Get().Height > 0)
	}, build, build)
}

// settingsDialogs hosts the two modal lanes the window owns outside the
// page: the spawn restart and the profile delete confirms.
func (a *App) settingsDialogs() {
	// Spawn-only settings need a fresh surface; the confirm names the
	// cost (a running foreground process is lost).
	ui.AlertDialog(a.confirmRestart, i18n.T("Restart shell"),
		i18n.T("The running shell is replaced. Its foreground process is lost; scrollback restarts empty."),
		ui.AlertButton{Label: i18n.T("Cancel")},
		ui.AlertButton{Label: i18n.T("Restart shell"), OnClick: a.restartTermView})
	ui.AlertDialog(a.confirmProfileDel, i18n.T("Delete profile"),
		i18n.T("The profile is removed from the config file. A running shell keeps its spawn."),
		ui.AlertButton{Label: i18n.T("Cancel")},
		ui.AlertButton{Label: i18n.T("Delete"), Destructive: true, OnClick: func() { a.deleteProfile(a.profileDelIdx) }})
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
