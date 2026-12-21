package serow

// settings.go holds the config write-back and the release stamps. The
// window's geometry and view live in internal/serow/ui/settings; the
// setters live in settings_apply.go.

// Release stamps: `make serow-package` sets these with -ldflags; empty
// ones fall back to the toolchain's build info.
var (
	buildVersion     string
	buildCommitStamp string
	buildTimeStamp   string
)

func (a *App) saveSettings() {
	a.mu.Lock()
	t := &a.cfg.Terminal
	t.Cursor, t.Blink, t.Theme = a.termCursor, a.termCursorBlink, a.termTheme
	t.FontSize = FontPt(a.termFontPt)
	t.FontFamily, t.LineHeight, t.Ligatures = a.termFontFamily, a.termLineHeight, a.termLigatures
	t.BoldColor = a.termBoldColor.Peek()
	t.Scrollback, t.Shell, t.CWD = a.termScrollback, a.termShell, a.termCWD
	t.SplitCWD = a.termSplitCWD
	t.RememberSessions = a.termRememberSessions
	t.DefaultProfile = a.termDefaultProfile
	a.cfg.Appearance.UIFont, a.cfg.Appearance.CodeFont = a.uiFont, a.codeFont
	a.cfg.Appearance.UISize, a.cfg.Appearance.CodeSize = a.uiSize, a.codeSize
	a.cfg.Appearance.Zoom = a.zoomPct
	a.cfg.Appearance.Language = a.language
	a.cfg.Appearance.Minimap = a.minimap
	a.cfg.Appearance.FollowSystem = a.followSystem
	a.cfg.Appearance.Dark = a.fixedDark
	a.cfg.Appearance.Glass = a.glassOn
	a.cfg.Terminal.ClipboardOSC52 = a.termClipboardPolicy
	a.cfg.Terminal.ProgramResume = a.termProgramResume
	a.cfg.Terminal.CodepointMap = append([]CodepointMapEntry(nil), a.termCodepointMap...)
	a.cfg.Window = WindowConfig{Cols: a.windowCols, Rows: a.windowRows}
	cfg := a.cfg
	a.mu.Unlock()
	if err := saveConfig(cfg); err != nil {
		a.setErr("settings: %v", err)
	}
}
