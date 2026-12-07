package crane

// settings_profiles.go owns the profile draft's lifecycle: staging it,
// validating it and committing it to the config. The card and the modal
// render in internal/crane/ui/settings.

import (
	"strings"
)

// openProfileEditor stages a profile (idx -1 = new) and opens the modal.
func (a *App) openProfileEditor(idx int) {
	a.mu.Lock()
	var d ProfileConfig
	if idx >= 0 && idx < len(a.cfg.Terminal.Profiles) {
		d = a.cfg.Terminal.Profiles[idx]
		d.Args = append([]string(nil), d.Args...)
		d.Env = append([]string(nil), d.Env...)
	}
	a.profileDraft = d
	a.profileEditIdx = idx
	a.profileArgsText = strings.Join(d.Args, " ")
	a.profileEnvText = strings.Join(d.Env, "\n")
	a.profileErr = ""
	a.profileEditOpen = true
	a.mu.Unlock()
	a.invalidate()
}

// saveProfileEditor validates and commits the draft into cfg.
func (a *App) saveProfileEditor() {
	name := strings.TrimSpace(a.profileDraft.Name)
	if name == "" {
		a.profileErr = "A profile needs a name."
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
	d := a.profileDraft
	d.Name = name
	d.Shell = strings.TrimSpace(d.Shell)
	d.Cwd = normalizeCwdWord(d.Cwd)
	d.Args = strings.Fields(a.profileArgsText)
	d.Env = parseEnvLines(a.profileEnvText)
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
	a.profileEditOpen = false
	a.profileErr = ""
	a.saveSettings()
	a.invalidate()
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
	a.invalidate()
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
