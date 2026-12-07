//go:build !windows

package config

import "os/exec"

// SearchProfiles returns the built-in profile set a fresh config is
// seeded with: each fixed shell appears only when exec.LookPath finds it,
// and all launch as login shells ("-l" sources ~/.zprofile,
// ~/.bash_profile and friends). macOS and Linux share this set; Windows
// has its own search in profiles_windows.go.
func SearchProfiles() []ProfileConfig {
	candidates := []struct {
		name string
		cmd  string
		args []string
	}{
		{"zsh", "zsh", []string{"-l"}},
		{"bash", "bash", []string{"-l"}},
		{"fish", "fish", []string{"-l"}},
		{"sh", "sh", []string{"-l"}},
	}
	out := make([]ProfileConfig, 0, len(candidates))
	for _, c := range candidates {
		path, err := exec.LookPath(c.cmd)
		if err != nil {
			continue
		}
		out = append(out, ProfileConfig{Name: c.name, Shell: path, Args: c.args})
	}
	return out
}
