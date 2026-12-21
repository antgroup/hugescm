package serow

// settings_profiles.go owns the profile draft's lifecycle: staging it,
// validating it and committing it to the config. The card and the modal
// render in internal/serow/ui/settings.

import (
	"strings"

	"github.com/antgroup/hugescm/internal/config"
	"github.com/antgroup/hugescm/internal/serow/chrome"
)

// openProfileEditor stages a profile (idx -1 = new) and opens the modal.
func (a *App) openProfileEditor(idx int) {
	a.ensureSettingsSignals()
	a.mu.Lock()
	var d ProfileConfig
	if idx >= 0 && idx < len(a.cfg.Terminal.Profiles) {
		d = a.cfg.Terminal.Profiles[idx]
		d.Args = append([]string(nil), d.Args...)
		d.Env = append([]string(nil), d.Env...)
	}
	a.profileEditIdx = idx
	a.profileName.Set(d.Name)
	a.profileShell.Set(d.Shell)
	a.profileCWD.Set(d.CWD)
	a.profileArgsText.Set(strings.Join(d.Args, " "))
	a.profileEnvText.Set(strings.Join(d.Env, "\n"))
	a.profileIcon.Set(d.Icon)
	a.profileColor.Set(d.Color)
	a.profileErr = ""
	a.profileEditOpen.Set(true)
	a.mu.Unlock()
	a.refreshSettingWindows()
}

// saveProfileEditor validates and commits the draft into cfg.
func (a *App) saveProfileEditor() {
	a.ensureSettingsSignals()
	name := strings.TrimSpace(a.profileName.Peek())
	if name == "" {
		a.profileErr = "A profile needs a name."
		return
	}
	icon := strings.TrimSpace(a.profileIcon.Peek())
	if icon != "" && chrome.PersonaIcon(icon) == nil {
		a.profileErr = "Unknown icon name."
		return
	}
	color := strings.ToLower(strings.TrimSpace(a.profileColor.Peek()))
	if color != "" && !config.IsHexColor(color) {
		a.profileErr = "Color must be #RGB or #RRGGBB."
		return
	}
	a.mu.Lock()
	for i, p := range a.cfg.Terminal.Profiles {
		if i != a.profileEditIdx && p.Name == name {
			a.mu.Unlock()
			a.profileErr = "That name is already taken."
			return
		}
	}
	d := ProfileConfig{
		Name:  name,
		Shell: strings.TrimSpace(a.profileShell.Peek()),
		CWD:   config.NormalizeCWDWord(a.profileCWD.Peek()),
		Args:  strings.Fields(a.profileArgsText.Peek()),
		Env:   parseEnvLines(a.profileEnvText.Peek()),
		Icon:  icon,
		Color: color,
	}
	oldDefault := a.termDefaultProfile
	if a.profileEditIdx >= 0 && a.profileEditIdx < len(a.cfg.Terminal.Profiles) {
		oldName := a.cfg.Terminal.Profiles[a.profileEditIdx].Name
		a.cfg.Terminal.Profiles[a.profileEditIdx] = d
		if oldDefault == oldName {
			oldDefault = d.Name
		}
	} else {
		a.cfg.Terminal.Profiles = append(a.cfg.Terminal.Profiles, d)
		if oldDefault == "" {
			oldDefault = d.Name
		}
	}
	a.termDefaultProfile = oldDefault
	a.cfg.Terminal.DefaultProfile = oldDefault
	a.mu.Unlock()
	a.profileEditOpen.Set(false)
	a.profileErr = ""
	a.saveSettings()
	a.refreshSettingWindows()
}

// deleteProfile removes idx and repairs the default pointer.
func (a *App) deleteProfile(idx int) {
	a.mu.Lock()
	if idx < 0 || idx >= len(a.cfg.Terminal.Profiles) {
		a.mu.Unlock()
		return
	}
	removed := a.cfg.Terminal.Profiles[idx].Name
	a.cfg.Terminal.Profiles = append(a.cfg.Terminal.Profiles[:idx], a.cfg.Terminal.Profiles[idx+1:]...)
	if a.termDefaultProfile == removed {
		a.termDefaultProfile = ""
		if len(a.cfg.Terminal.Profiles) > 0 {
			a.termDefaultProfile = a.cfg.Terminal.Profiles[0].Name
		}
	}
	a.cfg.Terminal.DefaultProfile = a.termDefaultProfile
	a.mu.Unlock()
	a.saveSettings()
	a.refreshSettingWindows()
}

// parseEnvLines trims and drops blank lines from the modal's text area.
func parseEnvLines(text string) []string {
	var out []string
	for line := range strings.SplitSeq(text, "\n") {
		line = strings.TrimSpace(line)
		if line != "" {
			out = append(out, line)
		}
	}
	if len(out) == 0 {
		return nil
	}
	return out
}
