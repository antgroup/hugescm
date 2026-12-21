package config

import (
	"os"
	"testing"
)

// TestSearchProfiles checks the discovered set is usable: every entry has
// a name and an existing executable, and nothing is invented on a machine
// without a shell.
func TestSearchProfiles(t *testing.T) {
	for _, p := range SearchProfiles() {
		if p.Name == "" || p.Shell == "" {
			t.Errorf("profile lacks a name or shell: %+v", p)
			continue
		}
		info, err := os.Stat(p.Shell)
		if err != nil || info.IsDir() {
			t.Errorf("profile %q shell %q does not resolve: %v", p.Name, p.Shell, err)
		}
	}
}

// TestSeedProfilesOnlyOnEmpty pins the first-run rule: discovery fills an
// empty list, and an explicit list is authoritative.
func TestSeedProfilesOnlyOnEmpty(t *testing.T) {
	var c Config
	SeedProfiles(&c)
	if len(c.Terminal.Profiles) != len(SearchProfiles()) {
		t.Errorf("empty config got %d profiles, want the discovered set", len(c.Terminal.Profiles))
	}
	SeedProfiles(nil) // nil-safe

	held := Config{Terminal: TerminalOptions{Profiles: []ProfileConfig{{Name: "mine"}}}}
	SeedProfiles(&held)
	if len(held.Terminal.Profiles) != 1 || held.Terminal.Profiles[0].Name != "mine" {
		t.Errorf("an explicit list was merged: %+v", held.Terminal.Profiles)
	}
}
