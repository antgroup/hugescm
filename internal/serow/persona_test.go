package serow

// persona_test.go pins terminal persona resolution and profile helpers.

import (
	"os"
	"path/filepath"
	"testing"

	s "github.com/egoist/mygo/style"
)

func TestNormalizeName(t *testing.T) {
	cases := map[string]string{
		"":                                 "",
		"  Claude ":                        "claude",
		`C:\Program Files\Git\bin\git.EXE`: "git",
		"/usr/bin/Python3":                 "python3",
		"vim.exe":                          "vim",
	}
	for in, want := range cases {
		if got := normalizeName(in); got != want {
			t.Errorf("normalizeName(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestPersonaFor(t *testing.T) {
	cases := []struct {
		name  string
		snap  personaSnapshot
		icon  string
		label string
	}{
		{"idle shell", personaSnapshot{Program: "bash", Idle: true, Available: true}, "terminal", "bash"},
		{"fish shell", personaSnapshot{Program: "fish", Idle: true, Available: true}, "fishshell", "fish"},
		{"unavailable", personaSnapshot{Agent: "claude"}, "terminal", ""},
		{"known agent", personaSnapshot{Agent: "Claude", Available: true}, "claude", "Claude Code"},
		{"unknown agent", personaSnapshot{Agent: "MyAgent", Available: true}, "bot", "myagent"},
		{"program alias", personaSnapshot{Program: "vi.exe", Available: true}, "vim", "Vim"},
		{"program", personaSnapshot{Program: "node", Available: true}, "node", "Node"},
		{"shell running", personaSnapshot{Program: "zsh", Available: true}, "terminal", "zsh"},
		{"runtime fallback", personaSnapshot{Runtime: "python3", Available: true}, "python", "Python"},
		{"unknown program", personaSnapshot{Program: "myprog", Available: true}, "terminal", "myprog"},
		{"unknown runtime", personaSnapshot{Runtime: "mytool", Available: true}, "terminal", "mytool"},
		{"empty", personaSnapshot{Available: true}, "terminal", ""},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := personaFor(tc.snap)
			if got.icon != tc.icon || got.label != tc.label {
				t.Errorf("personaFor(%+v) = icon %q label %q, want %q/%q", tc.snap, got.icon, got.label, tc.icon, tc.label)
			}
		})
	}
}

func TestPersonaInk(t *testing.T) {
	fallback := s.Hex("#7C8592")
	if got := personaInk(persona{}, fallback); got != fallback {
		t.Errorf("zero ink = %v, want fallback", got)
	}
	brand := s.Hex("#d97757")
	if got := personaInk(persona{ink: brand}, fallback); got != brand {
		t.Errorf("brand ink = %v, want %v", got, brand)
	}
}

func TestProfileResolution(t *testing.T) {
	profiles := []ProfileConfig{{Name: "work", Shell: "/bin/zsh"}, {Name: "dev", Shell: "/bin/bash"}}
	if got := profileByName(profiles, " work "); got == nil || got.Name != "work" {
		t.Errorf("profileByName trimmed = %+v", got)
	}
	if got := profileByName(profiles, ""); got != nil {
		t.Errorf("empty profile name = %+v, want nil", got)
	}
	if got := profileByName(profiles, "missing"); got != nil {
		t.Errorf("missing profile = %+v, want nil", got)
	}
	if got := effectiveDefaultProfileName(profiles, "dev"); got != "dev" {
		t.Errorf("effective default = %q, want dev", got)
	}
	if got := effectiveDefaultProfileName(profiles, "missing"); got != "work" {
		t.Errorf("fallback default = %q, want first profile", got)
	}
	if got := effectiveDefaultProfileName(nil, "work"); got != "" {
		t.Errorf("no profiles default = %q, want empty", got)
	}
	if got := profileMenuLabel(profiles[0], true); got != "work (Default)" {
		t.Errorf("default label = %q", got)
	}
	if got := profileMenuLabel(profiles[0], false); got != "work" {
		t.Errorf("plain label = %q", got)
	}
}

func TestParseEnvLines(t *testing.T) {
	got := parseEnvLines(" A=1 \n\n   \r\nB=2\r\n")
	if len(got) != 2 || got[0] != "A=1" || got[1] != "B=2" {
		t.Errorf("parseEnvLines = %v", got)
	}
	if got := parseEnvLines(" \n\t\n"); got != nil {
		t.Errorf("blank lines = %v, want nil", got)
	}
}

func TestProfileColorAndInk(t *testing.T) {
	if _, ok := profileColor("#5FD38D"); !ok {
		t.Error("valid profile color rejected")
	}
	if _, ok := profileColor("green"); ok {
		t.Error("invalid profile color accepted")
	}
	if got, want := iconInk(s.Hex("#FFFFFF")), s.Hex("#1A1A1A"); got != want {
		t.Errorf("light tile ink = %v, want %v", got, want)
	}
	if got, want := iconInk(s.Hex("#000000")), s.Hex("#FFFFFF"); got != want {
		t.Errorf("dark tile ink = %v, want %v", got, want)
	}
}

func TestResolveStartDir(t *testing.T) {
	root := t.TempDir()
	for _, word := range []string{"", "repo", "root"} {
		if got := resolveStartDir(word, root); got != root {
			t.Errorf("resolveStartDir(%q) = %q, want repo root %q", word, got, root)
		}
	}
	home, err := os.UserHomeDir()
	if err == nil && home != "" {
		if got := resolveStartDir("home", root); got != home {
			t.Errorf("home policy = %q, want %q", got, home)
		}
		if got := resolveStartDir("~/sub", root); got != filepath.Join(home, "sub") {
			t.Errorf("~ path = %q", got)
		}
		if got := resolveStartDir("$HOME/sub", root); got != filepath.Join(home, "sub") {
			t.Errorf("$HOME path = %q", got)
		}
	}
	if got := resolveStartDir("/tmp/abs", root); got != "/tmp/abs" {
		t.Errorf("absolute path = %q", got)
	}
	if cwd, err := os.Getwd(); err == nil {
		if got := resolveStartDir("inherit", root); got != cwd {
			t.Errorf("inherit = %q, want %q", got, cwd)
		}
	}
}

func TestTermTabGlyph(t *testing.T) {
	cases := map[string]string{
		"/bin/fish": "fishshell",
		"/bin/bash": "terminal",
		"zsh":       "terminal",
		"myprog":    "square-terminal",
	}
	for shell, want := range cases {
		if got := termTabGlyph(shell); got != want {
			t.Errorf("termTabGlyph(%q) = %q, want %q", shell, got, want)
		}
	}
}
