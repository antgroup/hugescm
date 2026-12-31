package serow

// settings_apply.go lands setting changes: the setters, the live terminal
// preferences and config persistence.

import (
	"strings"

	"github.com/egoist/mygo"

	"github.com/antgroup/hugescm/internal/config"
	"github.com/antgroup/hugescm/internal/palette"
	"github.com/antgroup/hugescm/internal/serow/i18n"
)

// ---- setters ----

// setSettingCursor/Blink/Theme write one [terminal] preference back to
// the config file immediately and apply to the shells that are already
// running: a pref that only took effect at the next opened shell, with
// no word of it, read to every user as "the setting is broken".
func (a *App) setSettingCursor(word string) {
	a.mu.Lock()
	a.termCursor = word
	a.mu.Unlock()
	// The settings page's own segment shows the pick and glides its thumb;
	// remaking the page would reseed that animation. Live-apply the shells
	// and wake the workbench only.
	a.applyTerminalLive()
	a.saveSettings()
}

func (a *App) setSettingBlink(on bool) {
	a.mu.Lock()
	a.termCursorBlink = on
	a.mu.Unlock()
	a.applyTerminalLive()
	a.saveSettings()
}

func (a *App) setSettingTheme(word string) {
	a.mu.Lock()
	a.termTheme = word
	if !a.followSystem && word != "" && word != "default" && palette.Known(word) {
		a.fixedDark = palette.ByName(word).IsDark()
	}
	a.mu.Unlock()
	a.applyTerminalPrefs()
	a.saveSettings()
}

func (a *App) setSettingFontPt(pt int) {
	if pt < int(config.MinFontPt) {
		pt = int(config.MinFontPt)
	}
	if pt > int(config.MaxFontPt) {
		pt = int(config.MaxFontPt)
	}
	a.mu.Lock()
	a.termFontPt = pt
	a.mu.Unlock()
	a.applyTerminalLive()
	a.saveSettings()
}

// setSettingFontFamily switches the shell face; an empty family is the
// platform's monospace stack.
func (a *App) setSettingFontFamily(family string) {
	a.mu.Lock()
	a.termFontFamily = strings.TrimSpace(family)
	a.mu.Unlock()
	a.applyTerminalPrefs()
	a.saveSettings()
}

func (a *App) setSettingLineHeight(v float64) {
	v = config.ClampLineHeight(v)
	a.mu.Lock()
	a.termLineHeight = v
	a.mu.Unlock()
	a.applyTerminalLive()
	a.saveSettings()
}

func (a *App) setSettingLigatures(on bool) {
	a.mu.Lock()
	a.termLigatures = on
	a.mu.Unlock()
	a.applyTerminalPrefs()
	a.saveSettings()
}

// setSettingBoldColor stores the raw bold-color word.
func (a *App) setSettingBoldColor(word string) {
	a.mu.Lock()
	a.ensureSettingsSignals()
	a.termBoldColor.Set(strings.TrimSpace(word))
	a.mu.Unlock()
	a.applyTerminalPrefs()
	a.saveSettings()
}

// the appearance setters land the value and write the config
func (a *App) setSettingUIFont(family string) {
	a.mu.Lock()
	a.uiFont = family
	a.mu.Unlock()
	a.applyAppearance()
	a.saveSettings()
	a.refreshSettingWindows()
}

func (a *App) setSettingCodeFont(family string) {
	a.mu.Lock()
	a.codeFont = family
	a.mu.Unlock()
	a.applyAppearance()
	a.saveSettings()
	a.refreshSettingWindows()
}

func (a *App) setSettingUISize(pt int) {
	a.mu.Lock()
	a.uiSize = config.ClampUIPt(UIPt(pt))
	a.mu.Unlock()
	a.applyAppearance()
	a.saveSettings()
	// A pill keeps the keyboard while it is typed into; remaking the page
	// would drop the focus. Wake the workbench windows only.
	a.invalidateWindows()
}

func (a *App) setSettingCodeSize(pt int) {
	a.mu.Lock()
	a.codeSize = config.ClampCodePt(CodePt(pt))
	a.mu.Unlock()
	a.applyAppearance()
	a.saveSettings()
	a.invalidateWindows()
}

// setSettingZoom writes the global UI zoom: the next frame's views push
// mygo's SetZoom, which rebuilds at the new size before it shows.
func (a *App) setSettingZoom(pct int) {
	a.mu.Lock()
	a.zoomPct = config.ClampZoom(pct)
	a.mu.Unlock()
	a.applyAppearance()
	a.saveSettings()
	a.invalidateWindows()
}

// setSettingProcessReadout shows or hides the status bar's process readout. On
// enable, it samples at once so the value is there on the next frame
// instead of after the first ten-second tick.
func (a *App) setSettingProcessReadout(on bool) {
	a.mu.Lock()
	a.processReadout = on
	a.cfg.Appearance.ProcessReadout = on
	a.mu.Unlock()
	if on {
		// Drop the stale CPU baseline: a hidden sampler's last reading may
		// be minutes old, and a percentage over that wall is a lie.
		a.perfMu.Lock()
		a.perfHave = false
		a.perfMu.Unlock()
		a.perfSample()
	}
	a.saveSettings()
	a.refreshSettingWindows()
}

// setSettingMinimap shows or hides the code minimap beside the editor.
func (a *App) setSettingMinimap(on bool) {
	a.mu.Lock()
	a.minimap = on
	a.mu.Unlock()
	a.saveSettings()
	a.refreshSettingWindows()
}

// setSettingLanguage switches the interface catalog and saves the word.
// Both windows repaint; the main window's shortcut registrations reread
// the keymap on the next frame.
func (a *App) setSettingLanguage(word string) {
	word = config.NormalizeLanguage(word)
	a.mu.Lock()
	a.language = word
	a.cfg.Appearance.Language = word
	a.mu.Unlock()
	i18n.SetLanguage(word)
	a.saveSettings()
	a.refreshSettingWindows()
	if a.settingsWin != nil {
		a.settingsWin.SetTitle(i18n.T("Settings"))
		a.settingsWin.Invalidate()
	}
}

// setSettingLightOpt flips the optimizer switch: the pointer is the
// truth (nil read means "on"), the shells re-bake live, the file
// writes whole.
func (a *App) setSettingLightOpt(on bool) {
	a.mu.Lock()
	a.cfg.Terminal.LightOpt = &on
	a.mu.Unlock()
	a.applyTerminalPrefs()
	a.saveSettings()
}

// The spawn-policy setters save only: the running PTY keeps its process
// and directory; Start → Restart shell applies them now. Lowering
// scrollback trims live histories in place (setSettingScrollback).
func (a *App) setSettingShell(shell string) {
	a.mu.Lock()
	a.termShell = strings.TrimSpace(shell)
	a.mu.Unlock()
	a.saveSettings()
	a.refreshSettingWindows()
}

func (a *App) setSettingCWD(word string) {
	a.mu.Lock()
	a.termCWD = config.NormalizeCWDWord(word)
	a.mu.Unlock()
	a.saveSettings()
	a.refreshSettingWindows()
}

func (a *App) setSettingScrollback(n int) {
	a.mu.Lock()
	a.termScrollback = config.ClampScrollback(n)
	a.mu.Unlock()
	// Lowering the cap trims live scrollback in place; raising it applies to
	// the next shell (existing rings keep their configured cap).
	limit := a.termScrollbackLines()
	for _, w := range a.hostWindows() {
		for _, tv := range w.termTabs {
			tv.TrimScrollback(limit)
		}
	}
	a.saveSettings()
	a.refreshSettingWindows()
}

func (a *App) setSettingRememberSessions(on bool) {
	a.mu.Lock()
	a.termRememberSessions = on
	a.cfg.Terminal.RememberSessions = on
	a.mu.Unlock()
	a.saveSettings()
	a.refreshSettingWindows()
}

func (a *App) setSettingSplitCWD(word string) {
	a.mu.Lock()
	a.termSplitCWD = config.NormalizeSplitCWD(word)
	a.mu.Unlock()
	a.saveSettings()
	a.refreshSettingWindows()
}

func (a *App) setSettingDefaultProfile(name string) {
	a.mu.Lock()
	a.termDefaultProfile = strings.TrimSpace(name)
	a.cfg.Terminal.DefaultProfile = a.termDefaultProfile
	a.mu.Unlock()
	a.saveSettings()
	a.refreshSettingWindows()
}

// setSettingFollowSystem toggles whether the window follows the system
// appearance. Turning it off pins the appearance now in force.
func (a *App) setSettingFollowSystem(on bool) {
	a.mu.Lock()
	if !on && a.followSystem {
		a.fixedDark = a.dark
	}
	a.followSystem = on
	a.mu.Unlock()
	a.saveSettings()
	a.refreshSettingWindows()
	for _, w := range a.hostWindows() {
		if w.mainWin != nil {
			w.mainWin.Invalidate()
		}
	}
	if a.settingsWin != nil {
		a.settingsWin.Invalidate()
	}
}

// setSettingGlass toggles the window material behind translucent surfaces.
func (a *App) setSettingGlass(on bool) {
	a.mu.Lock()
	a.glassOn = on
	a.mu.Unlock()
	a.saveSettings()
	v := mygo.VibrancyNone
	if on {
		v = mygo.VibrancyGlass
	}
	for _, w := range a.hostWindows() {
		if w.mainWin != nil {
			w.mainWin.SetVibrancy(v)
		}
	}
	if a.settingsWin != nil {
		a.settingsWin.SetVibrancy(v)
	}
	a.refreshSettingWindows()
	if a.settingsWin != nil {
		a.settingsWin.Invalidate()
	}
}

// setSettingClipboardPolicy stores the OSC 52 / 5522 policy and pushes it
// to the running shells.
func (a *App) setSettingClipboardPolicy(word string) {
	word = config.NormalizeClipboardOSC52(word)
	a.mu.Lock()
	a.termClipboardPolicy = word
	a.mu.Unlock()
	a.saveSettings()
	a.applyTerminalPrefs()
}

// setSettingProgramResume toggles OSC 7577; the shells already running
// keep their token until the next spawn.
func (a *App) setSettingProgramResume(on bool) {
	a.mu.Lock()
	a.termProgramResume = on
	a.mu.Unlock()
	a.saveSettings()
	a.refreshSettingWindows()
}

// setSettingWindowCols/Rows set the terminal form's startup grid.
func (a *App) setSettingWindowCols(n int) {
	a.mu.Lock()
	a.windowCols = config.ClampWindowCols(n)
	a.mu.Unlock()
	a.saveSettings()
	a.refreshSettingWindows()
}

func (a *App) setSettingWindowRows(n int) {
	a.mu.Lock()
	a.windowRows = config.ClampWindowRows(n)
	a.mu.Unlock()
	a.saveSettings()
	a.refreshSettingWindows()
}

// applyTerminalPrefs pushes the live look onto every shell — liveApply
// is safe on the dead ones too (a nil surface just skips the ride).
func (a *App) applyTerminalPrefs() {
	look := a.termLook()
	for _, w := range a.hostWindows() {
		for _, tv := range w.termTabs {
			tv.LiveApply(look)
		}
	}
	a.refreshSettingWindows()
}

// applyTerminalLive applies a terminal preference to the running shells
// and wakes the workbench, leaving the settings page mounted (its own
// control already shows the pick).
func (a *App) applyTerminalLive() {
	look := a.termLook()
	for _, w := range a.hostWindows() {
		for _, tv := range w.termTabs {
			tv.LiveApply(look)
		}
	}
	a.invalidateWindows()
}

// termLightOptOn reads the light_opt switch; nil means on.
func (a *App) termLightOptOn() bool {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.cfg.Terminal.LightOpt == nil || *a.cfg.Terminal.LightOpt
}
