package crane

// settings_wire.go is the settings view's only wiring point: it snapshots
// the stored preferences into the package's Chrome/Host each frame and
// keeps the setters, the drafts and the confirm dialogs in the app.

import (
	"os/exec"
	"slices"
	"strings"

	"github.com/antgroup/hugescm/internal/crane/keymap"
	"github.com/antgroup/hugescm/internal/crane/term"
	settingsui "github.com/antgroup/hugescm/internal/crane/ui/settings"
	"github.com/antgroup/hugescm/internal/palette"
	"github.com/egoist/mygo"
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

// stepperEdit is the settings stepper's display state (the package
// type, kept under its old app name).
type stepperEdit = settingsui.Stepper

// settingsChrome builds the injected rendering for one settings frame.
func (a *App) settingsChrome(tk theme, sz metrics) settingsui.Chrome {
	return settingsui.Chrome{
		Theme:    tk,
		Metrics:  sz,
		MonoFont: diffFont,
		Scrim:    scrimInk,
	}
}

// settingsHost snapshots the stored preferences, the drafts and the
// verbs for one frame.
func (a *App) settingsHost() *settingsui.Host {
	a.mu.Lock()
	values := settingsui.Values{
		UIFont:         a.uiFont,
		CodeFont:       a.codeFont,
		Language:       a.language,
		UISize:         int(a.uiSize),
		CodeSize:       int(a.codeSize),
		ZoomPct:        a.zoomPct,
		ProcessReadout: a.processReadout,

		TermFontFamily:  a.termFontFamily,
		TermFontPt:      a.termFontPt,
		TermLineHeight:  a.termLineHeight,
		TermLigatures:   a.termLigatures,
		TermBoldColor:   &a.termBoldColor,
		TermCursor:      a.termCursor,
		TermCursorBlink: a.termCursorBlink,
		TermLightOpt:    a.cfg.Terminal.LightOpt == nil || *a.cfg.Terminal.LightOpt,
		TermTheme:       a.termTheme,
		TermThemeNames:  term.ThemeNames(),
		TermShell:       a.termShell,
		TermCwd:         a.termCwd,
		TermScrollback:  a.termScrollback,

		DefaultProfile: a.termDefaultProfile,
	}
	profiles := append([]ProfileConfig(nil), a.cfg.Terminal.Profiles...)
	a.mu.Unlock()

	values.HasShells = len(a.termTabs) > 0
	values.Profiles = make([]settingsui.Profile, len(profiles))
	for i, p := range profiles {
		values.Profiles[i] = settingsui.Profile{Name: p.Name, Shell: p.Shell}
	}

	keyLabel := ""
	if act, ok := keymap.ByID(a.keyEditID); ok {
		keyLabel = act.Label
	} else if a.keyEditOpen {
		// A stale action id closes the dialog, as the old view did.
		a.keyEditOpen = false
	}
	return &settingsui.Host{
		Values:            values,
		SetUIFont:         a.setSettingUIFont,
		SetCodeFont:       a.setSettingCodeFont,
		SetLanguage:       a.setSettingLanguage,
		SetUISize:         a.setSettingUISize,
		SetCodeSize:       a.setSettingCodeSize,
		SetZoom:           a.setSettingZoom,
		SetProcessReadout: a.setSettingProcessReadout,
		SetFontFamily:     a.setSettingFontFamily,
		SetFontPt:         a.setSettingFontPt,
		SetLineHeight:     a.setSettingLineHeight,
		SetLigatures:      a.setSettingLigatures,
		SetBoldColor:      a.setSettingBoldColor,
		SetCursor:         a.setSettingCursor,
		SetBlink:          a.setSettingBlink,
		SetLightOpt:       a.setSettingLightOpt,
		SetTheme:          a.setSettingTheme,
		SetShell:          a.setSettingShell,
		SetCwd:            a.setSettingCwd,
		SetScrollback:     a.setSettingScrollback,
		SetDefaultProfile: a.setSettingDefaultProfile,
		RestartShell:      func() { a.confirmRestart = true },
		OpenLogs:          func() { _ = mygo.Shell.OpenPath(logsPath()) },
		Pane:              &a.settingsPane,
		SetPane:           func(i int) { a.settingsPane = i; a.invalidate() },
		UISizeText:        &a.stepUISizeText,
		CodeSizeText:      &a.stepCodeSizeText,
		PtText:            &a.stepPtText,
		LhText:            &a.stepLhText,
		ZoomText:          &a.stepZoomText,
		FontOptions:       uiFontOptions,
		ShellOptions:      shellOptions,
		PreviewTheme:      func(name string) palette.Theme { return a.terminalPreviewTheme(name) },
		BuildInfo:         buildInfo,
		LogsDir:           logsPath,
		KeyLabel:          a.keyLabel,
		OpenKeyEditor:     a.openKeyEditor,
		Profile: settingsui.ProfileEditor{
			Open:     &a.profileEditOpen,
			Idx:      a.profileEditIdx,
			Name:     &a.profileDraft.Name,
			Shell:    &a.profileDraft.Shell,
			Cwd:      &a.profileDraft.Cwd,
			ArgsText: &a.profileArgsText,
			EnvText:  &a.profileEnvText,
			Err:      a.profileErr,
			Save:     a.saveProfileEditor,
			Cancel:   func() { a.profileEditOpen = false },
			Delete: func() {
				a.profileDelIdx = a.profileEditIdx
				a.profileEditOpen = false
				a.confirmProfileDel = true
			},
			OpenAt: a.openProfileEditor,
			AskDel: func(idx int) {
				a.profileDelIdx = idx
				a.confirmProfileDel = true
			},
		},
		Key: settingsui.KeyEditor{
			Open:   &a.keyEditOpen,
			Label:  keyLabel,
			Text:   &a.keyEditText,
			Err:    a.keyEditErr,
			Save:   a.saveKeyEdit,
			Cancel: func() { a.keyEditOpen = false },
		},
	}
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
