package serow

// shellenv_test.go pins the login-shell environment parser and filter.

import (
	"testing"
)

func TestShouldResolveShellEnv(t *testing.T) {
	noTerm := func(string) string { return "" }
	term := func(k string) string {
		if k == "TERM" {
			return "xterm-256color"
		}
		return ""
	}
	cases := []struct {
		name string
		goos string
		get  func(string) string
		want bool
	}{
		{"darwin GUI launch", "darwin", noTerm, true},
		{"darwin terminal launch", "darwin", term, false},
		{"linux GUI launch", "linux", noTerm, true},
		{"windows never resolves", "windows", noTerm, false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := shouldResolveShellEnv(tc.goos, tc.get); got != tc.want {
				t.Errorf("shouldResolveShellEnv = %v, want %v", got, tc.want)
			}
		})
	}
}

func TestUserShell(t *testing.T) {
	env := func(k string) string {
		if k == "SHELL" {
			return "/custom/shell"
		}
		return ""
	}
	if got := userShell(env, "linux"); got != "/custom/shell" {
		t.Errorf("SHELL env = %q, want /custom/shell", got)
	}
	if got := userShell(func(string) string { return "" }, "darwin"); got != "/bin/zsh" {
		t.Errorf("darwin default = %q, want /bin/zsh", got)
	}
}

func TestParseShellEnv(t *testing.T) {
	mark := "MARK123"
	raw := "rc noise\n" + mark + "PATH=/opt/homebrew/bin:/usr/bin\nGOPATH=/Users/me/go\nBAD LINE\n1BAD=x\nEMPTY=\nA=B=C\n" + mark + "\ntrailing noise"
	got, err := parseShellEnv(raw, mark)
	if err != nil {
		t.Fatal(err)
	}
	if got["PATH"] != "/opt/homebrew/bin:/usr/bin" || got["GOPATH"] != "/Users/me/go" || got["A"] != "B=C" {
		t.Errorf("parsed = %v", got)
	}
	if _, ok := got["BAD LINE"]; ok {
		t.Errorf("invalid key kept: %v", got)
	}
	if _, ok := got["1BAD"]; ok {
		t.Errorf("digit-leading key kept: %v", got)
	}
	if _, ok := got["EMPTY"]; !ok {
		t.Errorf("empty value dropped: %v", got)
	}
	if _, err := parseShellEnv("no markers here", mark); err == nil {
		t.Error("missing markers parsed without an error")
	}
	if _, err := parseShellEnv(mark+"PATH=/bin", mark); err == nil {
		t.Error("unterminated marker parsed without an error")
	}
}

func TestShellEnvUpdates(t *testing.T) {
	resolved := map[string]string{
		"PATH":                        "/opt/homebrew/bin:/usr/bin",
		"GOPATH":                      "/Users/me/go",
		"PWD":                         "/",
		"SHLVL":                       "1",
		"_":                           "/bin/zsh",
		"TERM":                        "xterm",
		"XDG_RUNTIME_DIR":             "/run/user/1",
		"EMPTY":                       "",
		"DISPLAY":                     ":99",
		"SSH_AUTH_SOCK":               "/tmp/agent.sock",
		"SEROW_RESOLVING_ENVIRONMENT": "1",
	}
	base := map[string]string{"DISPLAY": ":0", "SSH_AUTH_SOCK": "/base.sock"}
	get := func(k string) string { return base[k] }
	got := map[string]string{}
	var keys []string
	for _, kv := range shellEnvUpdates(resolved, get) {
		got[kv[0]] = kv[1]
		keys = append(keys, kv[0])
	}
	if got["PATH"] != "/opt/homebrew/bin:/usr/bin" || got["GOPATH"] != "/Users/me/go" {
		t.Errorf("updates = %v", got)
	}
	for _, skip := range []string{"PWD", "SHLVL", "_", "TERM", "XDG_RUNTIME_DIR", "EMPTY", "DISPLAY", "SSH_AUTH_SOCK", "SEROW_RESOLVING_ENVIRONMENT"} {
		if _, ok := got[skip]; ok {
			t.Errorf("%s was not skipped: %v", skip, got)
		}
	}
	if len(keys) != 2 || keys[0] != "GOPATH" || keys[1] != "PATH" {
		t.Errorf("updates not sorted by key: %v", keys)
	}
}
