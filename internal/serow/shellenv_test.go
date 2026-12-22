package serow

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestShouldResolveShellEnv(t *testing.T) {
	cases := []struct {
		name string
		goos string
		term string
		want bool
	}{
		{"finder launch", "darwin", "", true},
		{"terminal launch", "darwin", "xterm-256color", false},
		{"linux desktop", "linux", "", true},
		{"windows never resolves", "windows", "", false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			get := func(string) string { return "" }
			if tc.term != "" {
				get = func(k string) string {
					if k == "TERM" {
						return tc.term
					}
					return ""
				}
			}
			if got := shouldResolveShellEnv(tc.goos, get); got != tc.want {
				t.Errorf("shouldResolveShellEnv = %v, want %v", got, tc.want)
			}
		})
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
	for _, kv := range shellEnvUpdates(resolved, get) {
		got[kv[0]] = kv[1]
	}
	if got["PATH"] != "/opt/homebrew/bin:/usr/bin" || got["GOPATH"] != "/Users/me/go" {
		t.Errorf("updates = %v", got)
	}
	for _, skip := range []string{"PWD", "SHLVL", "_", "TERM", "XDG_RUNTIME_DIR", "EMPTY", "DISPLAY", "SSH_AUTH_SOCK", "SEROW_RESOLVING_ENVIRONMENT"} {
		if _, ok := got[skip]; ok {
			t.Errorf("%s was not skipped: %v", skip, got)
		}
	}
}

func TestResolveShellEnvWithFakeShell(t *testing.T) {
	dir := t.TempDir()
	shell := filepath.Join(dir, "fakeshell")
	// The fake shell ignores -i -l and reads the marker names from the
	// -c command, then prints a fixed environment between them.
	body := "#!/bin/sh\n" +
		"cmd=''\n" +
		"for a in \"$@\"; do cmd=\"$a\"; done\n" +
		"mark=$(printf '%s' \"$cmd\" | sed -n 's/.*printf .%s. \\([A-Za-z0-9]*\\);.*/\\1/p')\n" +
		"printf 'prompt noise\\n'\n" +
		"printf '%s' \"$mark\"\n" +
		"printf 'PATH=/custom/bin:/usr/bin\\nGOPATH=/tmp/go\\n'\n" +
		"printf '%s' \"$mark\"\n"
	if err := os.WriteFile(shell, []byte(body), 0o755); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	get := func(k string) string {
		if k == "SHELL" {
			return shell
		}
		return ""
	}
	got, err := resolveShellEnvContext(ctx, get, "darwin")
	if err != nil {
		t.Fatalf("resolve: %v", err)
	}
	if got["PATH"] != "/custom/bin:/usr/bin" || got["GOPATH"] != "/tmp/go" {
		t.Errorf("resolved = %v", got)
	}
	if !strings.Contains(got["PATH"], "/custom/bin") {
		t.Errorf("PATH = %q", got["PATH"])
	}
}
