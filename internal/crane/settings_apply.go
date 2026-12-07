package crane

// settings_apply.go lands setting changes: the setters, the live terminal
// preferences and config persistence.

import (
	"strings"

	"github.com/antgroup/hugescm/internal/config"
	"github.com/antgroup/hugescm/internal/crane/i18n"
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
	a.applyTerminalPrefs()
	a.saveSettings()
}

func (a *App) setSettingBlink(on bool) {
	a.mu.Lock()
	a.termCursorBlink = on
	a.mu.Unlock()
	a.applyTerminalPrefs()
	a.saveSettings()
}

func (a *App) setSettingTheme(word string) {
	a.mu.Lock()
	a.termTheme = word
	a.mu.Unlock()
	a.applyTerminalPrefs()
	a.saveSettings()
}

func (a *App) setSettingFontPt(pt int) {
	if pt < int(MinFontPt) {
		pt = int(MinFontPt)
	}
	if pt > int(MaxFontPt) {
		pt = int(MaxFontPt)
	}
	a.mu.Lock()
	a.termFontPt = pt
	a.mu.Unlock()
	a.applyTerminalPrefs()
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
	v = clampLineHeight(v)
	a.mu.Lock()
	a.termLineHeight = v
	a.mu.Unlock()
	a.applyTerminalPrefs()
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
	a.termBoldColor = strings.TrimSpace(word)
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
	a.invalidate()
}

func (a *App) setSettingCodeFont(family string) {
	a.mu.Lock()
	a.codeFont = family
	a.mu.Unlock()
	a.applyAppearance()
	a.saveSettings()
	a.invalidate()
}

func (a *App) setSettingUISize(pt int) {
	a.mu.Lock()
	a.uiSize = clampUIPt(UIPt(pt))
	a.mu.Unlock()
	a.applyAppearance()
	a.saveSettings()
	a.invalidate()
}

func (a *App) setSettingCodeSize(pt int) {
	a.mu.Lock()
	a.codeSize = clampCodePt(CodePt(pt))
	a.mu.Unlock()
	a.applyAppearance()
	a.saveSettings()
	a.invalidate()
}

// setSettingZoom writes the global UI zoom: the next frame's views push
// mygo's SetZoom, which rebuilds at the new size before it shows.
func (a *App) setSettingZoom(pct int) {
	a.mu.Lock()
	a.zoomPct = clampZoom(pct)
	a.mu.Unlock()
	a.applyAppearance()
	a.saveSettings()
	a.invalidate()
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
	a.invalidate()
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
	a.invalidate()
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

// The spawn-policy setters save only: the running PTY keeps its process,
// directory and ring; Start → Restart shell applies them now.
func (a *App) setSettingShell(shell string) {
	a.mu.Lock()
	a.termShell = strings.TrimSpace(shell)
	a.mu.Unlock()
	a.saveSettings()
	a.invalidate()
}

func (a *App) setSettingCwd(word string) {
	a.mu.Lock()
	a.termCwd = normalizeCwdWord(word)
	a.mu.Unlock()
	a.saveSettings()
	a.invalidate()
}

func (a *App) setSettingScrollback(n int) {
	a.mu.Lock()
	a.termScrollback = clampScrollback(n)
	a.mu.Unlock()
	a.saveSettings()
	a.invalidate()
}

func (a *App) setSettingDefaultProfile(name string) {
	a.mu.Lock()
	a.termDefaultProfile = strings.TrimSpace(name)
	a.cfg.Terminal.DefaultProfile = a.termDefaultProfile
	a.mu.Unlock()
	a.saveSettings()
	a.invalidate()
}

// applyTerminalPrefs pushes the live look onto every shell — liveApply
// is safe on the dead ones too (a nil surface just skips the ride).
func (a *App) applyTerminalPrefs() {
	look := a.termLook()
	for _, tv := range a.termTabs {
		tv.LiveApply(look)
	}
	a.invalidate()
}

// termLightOptOn reads the light_opt switch; nil means on.
func (a *App) termLightOptOn() bool {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.cfg.Terminal.LightOpt == nil || *a.cfg.Terminal.LightOpt
}
