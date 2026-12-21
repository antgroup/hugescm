package serow

// settings_wire.go is the settings view's only wiring point: it snapshots
// the stored preferences into the package's Chrome/Host each frame and
// keeps the setters, the drafts and the confirm dialogs in the app.

import (
	"os/exec"
	"slices"
	"strings"

	"github.com/antgroup/hugescm/internal/palette"
	"github.com/antgroup/hugescm/internal/serow/keymap"
	"github.com/antgroup/hugescm/internal/serow/term"
	settingsui "github.com/antgroup/hugescm/internal/serow/ui/settings"
	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
)

// The settings window's geometry, named for the app and the probes.
const (
	settingsWinW       = settingsui.WinW
	settingsWinH       = settingsui.WinH
	settingsNavW       = settingsui.NavW
	settingsNavRowH    = settingsui.NavRowH
	settingsControlW   = settingsui.ControlW
	settingsContentW   = settingsui.ContentW
	settingsSelectRows = settingsui.SelectRows
)

// settingsChrome builds the injected rendering for one settings frame.
func (a *App) settingsChrome(tk theme, sz metrics) settingsui.Chrome {
	a.mu.Lock()
	glass := a.glassOn
	a.mu.Unlock()
	return settingsui.Chrome{
		Theme:    tk,
		Metrics:  sz,
		MonoFont: diffFont,
		Scrim:    scrimInk,
		Glass:    glass,
	}
}

// settingsHost snapshots the stored preferences, the drafts and the
// verbs for one frame.
func (a *App) settingsHost() *settingsui.Host {
	a.ensureSettingsSignals()
	a.ensureCodeMapSignals()
	a.mu.Lock()
	values := settingsui.Values{
		UIFont:         a.uiFont,
		CodeFont:       a.codeFont,
		Language:       a.language,
		UISize:         int(a.uiSize),
		CodeSize:       int(a.codeSize),
		ZoomPct:        a.zoomPct,
		ProcessReadout: a.processReadout,
		Minimap:        a.minimap,
		FollowSystem:   a.followSystem,
		Glass:          a.glassOn,

		TermFontFamily:       a.termFontFamily,
		TermFontPt:           a.termFontPt,
		TermLineHeight:       a.termLineHeight,
		TermLigatures:        a.termLigatures,
		TermBoldColor:        a.termBoldColor,
		TermCursor:           a.termCursor,
		TermCursorBlink:      a.termCursorBlink,
		TermLightOpt:         a.cfg.Terminal.LightOpt == nil || *a.cfg.Terminal.LightOpt,
		TermTheme:            a.termTheme,
		TermThemeNames:       term.ThemeNames(),
		TermShell:            a.termShell,
		TermCWD:              a.termCWD,
		TermSplitCWD:         a.termSplitCWD,
		TermScrollback:       a.termScrollback,
		TermRememberSessions: a.termRememberSessions,
		TermClipboardOSC52:   a.termClipboardPolicy,
		TermProgramResume:    a.termProgramResume,

		DefaultProfile: a.termDefaultProfile,
	}
	profiles := append([]ProfileConfig(nil), a.cfg.Terminal.Profiles...)
	cfgCopy := a.cfg
	codeRows := codeMapHostRows(a.codeMapRows)
	codeErr := a.codeMapErr
	a.mu.Unlock()

	cols, rows := cfgCopy.WindowGrid()
	values.WindowCols, values.WindowRows = cols, rows
	values.HasShells = len(a.termTabs) > 0
	values.Profiles = make([]settingsui.Profile, len(profiles))
	for i, p := range profiles {
		values.Profiles[i] = settingsui.Profile{Name: p.Name, Shell: p.Shell, Icon: p.Icon, Color: p.Color}
	}

	keyLabel := ""
	if act, ok := keymap.ByID(a.keyEditID); ok {
		keyLabel = act.Label
	} else if a.keyEditOpen.Peek() {
		// A stale action id closes the dialog, as the old view did.
		a.keyEditOpen.Set(false)
	}
	return &settingsui.Host{
		Values:              values,
		SetUIFont:           a.setSettingUIFont,
		SetCodeFont:         a.setSettingCodeFont,
		SetLanguage:         a.setSettingLanguage,
		SetUISize:           a.setSettingUISize,
		SetCodeSize:         a.setSettingCodeSize,
		SetZoom:             a.setSettingZoom,
		SetProcessReadout:   a.setSettingProcessReadout,
		SetMinimap:          a.setSettingMinimap,
		SetFontFamily:       a.setSettingFontFamily,
		SetFontPt:           a.setSettingFontPt,
		SetLineHeight:       a.setSettingLineHeight,
		SetLigatures:        a.setSettingLigatures,
		SetBoldColor:        a.setSettingBoldColor,
		SetCursor:           a.setSettingCursor,
		SetBlink:            a.setSettingBlink,
		SetLightOpt:         a.setSettingLightOpt,
		SetTheme:            a.setSettingTheme,
		SetFollowSystem:     a.setSettingFollowSystem,
		SetGlass:            a.setSettingGlass,
		SetClipboardPolicy:  a.setSettingClipboardPolicy,
		SetProgramResume:    a.setSettingProgramResume,
		SetWindowCols:       a.setSettingWindowCols,
		SetWindowRows:       a.setSettingWindowRows,
		SetShell:            a.setSettingShell,
		SetCWD:              a.setSettingCWD,
		SetSplitCWD:         a.setSettingSplitCWD,
		SetScrollback:       a.setSettingScrollback,
		SetRememberSessions: a.setSettingRememberSessions,
		SetDefaultProfile:   a.setSettingDefaultProfile,
		RestartShell:        func() { a.confirmRestart.Set(true) },
		OpenLogs:            func() { _ = mygo.Shell.OpenPath(logsPath()) },
		Pane:                a.settingsPane,
		Scroll:              a.settingsScroll,
		ProfilesScroll:      a.profilesScroll,
		SetPane: func(i int) {
			if i != a.settingsPane.Peek() {
				a.resetSettingsScroll()
				a.settingsPane.Set(i)
			}
			a.invalidateSettings()
		},
		UISizeText:     &a.stepUISizeText,
		CodeSizeText:   &a.stepCodeSizeText,
		PtText:         &a.stepPtText,
		LhText:         &a.stepLhText,
		ZoomText:       &a.stepZoomText,
		WindowColsText: &a.stepWindowColsText,
		WindowRowsText: &a.stepWindowRowsText,
		FontOptions:    uiFontOptions,
		ShellOptions:   shellOptions,
		PreviewTheme:   func(name string) palette.Theme { return a.settingsPreviewTheme(name) },
		BuildInfo:      buildInfo,
		LogsDir:        logsPath,
		KeyLabel:       a.keyLabel,
		OpenKeyEditor:  a.openKeyEditor,
		Profile: settingsui.ProfileEditor{
			Open:     a.profileEditOpen,
			Idx:      a.profileEditIdx,
			Name:     a.profileName,
			Shell:    a.profileShell,
			CWD:      a.profileCWD,
			ArgsText: a.profileArgsText,
			EnvText:  a.profileEnvText,
			Icon:     a.profileIcon,
			Color:    a.profileColor,
			Err:      a.profileErr,
			Save:     a.saveProfileEditor,
			Cancel:   func() { a.profileEditOpen.Set(false) },
			Delete: func() {
				a.profileDelIdx = a.profileEditIdx
				a.profileEditOpen.Set(false)
				a.confirmProfileDel.Set(true)
			},
			OpenAt: a.openProfileEditor,
			AskDel: func(idx int) {
				a.profileDelIdx = idx
				a.confirmProfileDel.Set(true)
			},
		},
		CodeMap: settingsui.CodeMapEditor{
			Open:   a.codeMapOpen,
			Rows:   codeRows,
			Err:    codeErr,
			Edit:   a.openCodeMapEditor,
			Add:    a.addCodeMapRow,
			Del:    a.delCodeMapRow,
			Save:   a.saveCodeMapEditor,
			Cancel: a.cancelCodeMapEditor,
		},
		Key: settingsui.KeyEditor{
			Open:   a.keyEditOpen,
			Label:  keyLabel,
			Text:   a.keyEditText,
			Err:    a.keyEditErr,
			Save:   a.saveKeyEdit,
			Cancel: func() { a.keyEditOpen.Set(false); a.invalidateSettings() },
		},
	}
}

// settingsPreviewTheme resolves the theme the settings page paints; the
// default theme tracks the window's own light/dark polarity.
func (a *App) settingsPreviewTheme(name string) palette.Theme {
	if name == "" || name == "default" {
		if c := ui.Current(); c != nil && bodyDark(c) {
			return term.ThemeByName("zeta-dark")
		}
		return term.ThemeByName("zeta-light")
	}
	return a.terminalPreviewTheme(name)
}

// codeMapHostRows projects the staged editor rows into the view's Host.
func codeMapHostRows(rows []codeMapRow) []settingsui.CodeMapRow {
	if len(rows) == 0 {
		return nil
	}
	out := make([]settingsui.CodeMapRow, len(rows))
	for i, r := range rows {
		out[i] = settingsui.CodeMapRow{Range: r.rangeText, Family: r.family}
	}
	return out
}

// shellOptions lists the default handle, the platform's common shells
// that exist, and whatever literal the config already names.
func shellOptions(current string) []string {
	out := []string{"Default ($SHELL)"}
	seen := map[string]bool{"Default ($SHELL)": true}
	for _, name := range []string{"bash", "zsh", "fish", "nu", "elvish", "sh", "pwsh", "powershell"} {
		if p, err := exec.LookPath(name); err == nil && !seen[p] {
			seen[p] = true
			out = append(out, p)
		}
	}
	cur := strings.TrimSpace(current)
	if cur != "" && !seen[cur] && !slices.Contains(out, cur) {
		out = append(out, cur)
	}
	return out
}

// logsPath resolves the app's log folder for the About pane.
func logsPath() string {
	dir, err := mygo.App.Path(mygo.PathLogs)
	if err != nil {
		return ""
	}
	return dir
}
