package serow

// termprofiles.go owns profile resolution and the per-pane terminal
// launch policy: the configured profile set, its effective default, the
// spawn spec for a named profile, split cwd rules and profile identity
// (icon/color) applied to the shell persona.

import (
	"strings"

	s "github.com/egoist/mygo/style"

	"github.com/antgroup/hugescm/internal/serow/chrome"
	"github.com/antgroup/hugescm/internal/serow/term"
)

// termProfiles returns a snapshot of the configured profiles.
func (a *App) termProfiles() []ProfileConfig {
	a.mu.Lock()
	defer a.mu.Unlock()
	return append([]ProfileConfig(nil), a.cfg.Terminal.Profiles...)
}

// profileByName returns the exact named profile, or nil.
func profileByName(profiles []ProfileConfig, name string) *ProfileConfig {
	name = strings.TrimSpace(name)
	if name == "" {
		return nil
	}
	for i := range profiles {
		if profiles[i].Name == name {
			return &profiles[i]
		}
	}
	return nil
}

// effectiveDefaultProfileName names the profile a new shell will use:
// the configured default when it exists, else the first profile. Empty
// when the config names no profiles.
func effectiveDefaultProfileName(profiles []ProfileConfig, name string) string {
	if p := defaultProfileOf(profiles, name); p != nil {
		return p.Name
	}
	return ""
}

// profileMenuLabel adds the default marker to a profile's menu label.
func profileMenuLabel(p ProfileConfig, isDefault bool) string {
	if isDefault {
		return p.Name + " (Default)"
	}
	return p.Name
}

// termSpawnSpecFor resolves the PTY construction spec for a named
// profile; an empty or unknown name uses the effective default.
func (a *App) termSpawnSpecFor(profileName string) term.Spawn {
	a.mu.Lock()
	shell, cwd := a.termShell, a.termCWD
	args := append([]string(nil), a.cfg.Terminal.Args...)
	profiles := append([]ProfileConfig(nil), a.cfg.Terminal.Profiles...)
	def := a.termDefaultProfile
	pipeless := a.cfg.Terminal.Pipeless
	shellOverride, cwdOverride := a.termShellOverride, a.termCWDOverride
	a.mu.Unlock()

	sp := term.Spawn{Shell: shell, Args: args, Version: appVersion(), Pipeless: pipeless}
	override := a.termProfileOverride
	p := profileByName(profiles, profileName)
	if p == nil && profileName == "" && override != "" {
		p = profileByName(profiles, override)
	}
	if p == nil {
		p = defaultProfileOf(profiles, def)
	}
	if p != nil {
		if p.Shell != "" {
			sp.Shell = p.Shell
		}
		if len(p.Args) > 0 {
			sp.Args = append([]string(nil), p.Args...)
		}
		if p.CWD != "" {
			cwd = p.CWD
		}
		sp.Env = append(sp.Env, p.Env...)
		sp.Profile = p.Name
	}
	// A launch's --shell replaces the profile's executable and its argv
	// (the flags belong to that shell); --terminal's dir or --cwd wins
	// over every policy, including the profile's.
	if shellOverride != "" {
		sp.Shell = shellOverride
		sp.Args = append([]string(nil), args...)
	}
	if cwdOverride != "" {
		cwd = cwdOverride
	}
	sp.Dir = resolveStartDir(cwd, a.repoRoot())
	return sp
}

// splitStartDir answers where a split of p starts according to the
// split_cwd policy.
func (a *App) splitStartDir(p *termPane) string {
	if p == nil || p.tv == nil {
		return ""
	}
	a.mu.Lock()
	policy := a.termSplitCWD
	a.mu.Unlock()
	switch policy {
	case "initial":
		if d := p.tv.StartDir(); d != "" {
			return d
		}
	case "repo":
		if root := a.repoRoot(); root != "" {
			return root
		}
		if a.surface == surfaceTerminal && a.surfaceDir != "" {
			return a.surfaceDir
		}
	}
	if d := p.tv.CWD(); d != "" {
		return d
	}
	return p.tv.StartDir()
}

// profileOfView resolves the profile a live shell came from, if it is
// still configured.
func (a *App) profileOfView(tv *term.View) *ProfileConfig {
	if tv == nil {
		return nil
	}
	name := tv.ProfileName()
	if name == "" {
		return nil
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	for i := range a.cfg.Terminal.Profiles {
		if a.cfg.Terminal.Profiles[i].Name == name {
			p := a.cfg.Terminal.Profiles[i]
			return &p
		}
	}
	return nil
}

// profileColor parses a profile color, reporting whether it is valid.
func profileColor(word string) (s.Color, bool) {
	c, err := s.ParseHex(word)
	if err != nil {
		return s.Color{}, false
	}
	return c, true
}

// iconInk picks black or white text for a profile color tile.
func iconInk(bg s.Color) s.Color {
	lum := 0.2126*float32(bg.R) + 0.7152*float32(bg.G) + 0.0722*float32(bg.B)
	if lum > 150 {
		return s.Hex("#1A1A1A")
	}
	return s.Hex("#FFFFFF")
}

// profilePersona applies a profile's icon and color to a shell persona.
// A foreground program keeps its own persona; the profile identifies
// the shell itself and its idle chrome.
func profilePersona(per persona, snap personaSnapshot, prof *ProfileConfig) persona {
	if prof == nil {
		return per
	}
	program := normalizeName(snap.Program)
	shellish := !snap.Available || snap.Idle ||
		(normalizeName(snap.Agent) == "" && (program == "" || shellNames[program]))
	if !shellish {
		return per
	}
	if prof.Icon != "" && chrome.PersonaIcon(prof.Icon) != nil {
		per.icon = prof.Icon
	}
	if c, ok := profileColor(prof.Color); ok {
		per.bg, per.fg, per.ink = c, iconInk(c), c
	}
	return per
}
