package serow

// shellenv.go resolves the user's login-shell environment for GUI
// launches (Finder, Dock, desktop launcher), whose inherited environment
// is the launcher's minimal one. The login shell runs once and the
// variables it exports (PATH and the SDK/tool locations the terminal,
// git, gopls and ripgrep need) are adopted into the process environment,
// the way VS Code does.

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"log"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
	"time"
)

// shellEnvTimeout bounds the login-shell spawn; a shell whose rc blocks
// must not hold the launch forever (VS Code's default is 10s).
var shellEnvTimeout = 10 * time.Second

// shouldResolveShellEnv reports whether the process was started without
// a terminal environment. A GUI launch has no TERM; Windows inherits the
// user environment from Explorer, so it is skipped.
func shouldResolveShellEnv(goos string, getenv func(string) string) bool {
	if goos == "windows" {
		return false
	}
	return getenv("TERM") == ""
}

// userShell picks the shell whose rc files carry the user's environment.
func userShell(getenv func(string) string, goos string) string {
	if shell := getenv("SHELL"); shell != "" {
		return shell
	}
	if goos == "darwin" {
		return "/bin/zsh"
	}
	for _, candidate := range []string{"/bin/bash", "/bin/sh"} {
		if _, err := os.Stat(candidate); err == nil {
			return candidate
		}
	}
	return "/bin/sh"
}

// applyShellEnv resolves the login-shell environment and adopts it into
// the process environment. Failures leave the inherited environment
// untouched.
func applyShellEnv() {
	if !shouldResolveShellEnv(runtime.GOOS, os.Getenv) {
		return
	}
	resolved, err := resolveShellEnv(os.Getenv, runtime.GOOS)
	if err != nil {
		log.Printf("shell environment: %v", err)
		return
	}
	for _, kv := range shellEnvUpdates(resolved, os.Getenv) {
		_ = os.Setenv(kv[0], kv[1])
	}
}

// resolveShellEnv runs the user's login shell interactively (so both
// profile and rc files run) and prints its environment between two
// markers.
func resolveShellEnv(getenv func(string) string, goos string) (map[string]string, error) {
	ctx, cancel := context.WithTimeout(context.Background(), shellEnvTimeout)
	defer cancel()
	return resolveShellEnvContext(ctx, getenv, goos)
}

func resolveShellEnvContext(ctx context.Context, getenv func(string) string, goos string) (map[string]string, error) {
	shell := userShell(getenv, goos)
	var nonce [6]byte
	if _, err := rand.Read(nonce[:]); err != nil {
		return nil, err
	}
	mark := "SEROWENV" + hex.EncodeToString(nonce[:])
	// `command env` skips aliases and functions the rc may define.
	script := fmt.Sprintf("printf '%%s' %s; command env; printf '%%s' %s", mark, mark)
	args := []string{"-i", "-l", "-c", script}
	switch filepath.Base(shell) {
	case "csh", "tcsh":
		args = []string{"-ic", script}
	case "pwsh", "powershell", "pwsh-preview", "powershell-preview":
		return nil, fmt.Errorf("shell %s is not supported", shell)
	}
	cmd := exec.CommandContext(ctx, shell, args...)
	cmd.Env = append(os.Environ(), "SEROW_RESOLVING_ENVIRONMENT=1")
	var stdout bytes.Buffer
	cmd.Stdout = &stdout
	cmd.WaitDelay = time.Second
	if err := cmd.Run(); err != nil {
		return nil, err
	}
	return parseShellEnv(stdout.String(), mark)
}

// parseShellEnv extracts the KEY=VALUE lines between the markers and
// ignores prompt or rc noise outside them.
func parseShellEnv(raw, mark string) (map[string]string, error) {
	start := strings.Index(raw, mark)
	if start < 0 {
		return nil, fmt.Errorf("shell environment marker not found")
	}
	rest := raw[start+len(mark):]
	end := strings.Index(rest, mark)
	if end < 0 {
		return nil, fmt.Errorf("shell environment marker not terminated")
	}
	out := make(map[string]string)
	for _, line := range strings.Split(rest[:end], "\n") {
		line = strings.TrimSuffix(line, "\r")
		key, value, ok := strings.Cut(line, "=")
		if !ok || !validEnvName(key) {
			continue
		}
		out[key] = value
	}
	return out, nil
}

// validEnvName reports whether key is a portable environment variable name.
func validEnvName(key string) bool {
	if key == "" {
		return false
	}
	for i, r := range key {
		switch {
		case r == '_', r >= 'A' && r <= 'Z', r >= 'a' && r <= 'z':
		case r >= '0' && r <= '9' && i > 0:
		default:
			return false
		}
	}
	return true
}

// shellEnvKeep drops variables that describe the resolving shell process
// rather than the user's environment, plus the runtime dir VS Code also
// drops because a login shell may hand over a foreign one.
var shellEnvKeep = map[string]bool{
	"PWD":                         true,
	"OLDPWD":                      true,
	"SHLVL":                       true,
	"_":                           true,
	"TERM":                        true,
	"XDG_RUNTIME_DIR":             true,
	"SEROW_RESOLVING_ENVIRONMENT": true,
}

// shellEnvPreserveWhenSet keeps the launcher's session variables when it
// already gave us one; the login shell may not know about them.
var shellEnvPreserveWhenSet = map[string]bool{
	"DISPLAY":                  true,
	"WAYLAND_DISPLAY":          true,
	"XAUTHORITY":               true,
	"SSH_AUTH_SOCK":            true,
	"DBUS_SESSION_BUS_ADDRESS": true,
}

// shellEnvUpdates returns the resolved variables to adopt, sorted by key.
func shellEnvUpdates(resolved map[string]string, getenv func(string) string) [][2]string {
	keys := make([]string, 0, len(resolved))
	for k, v := range resolved {
		if v == "" || shellEnvKeep[k] {
			continue
		}
		if shellEnvPreserveWhenSet[k] && getenv(k) != "" {
			continue
		}
		keys = append(keys, k)
	}
	sort.Strings(keys)
	out := make([][2]string, 0, len(keys))
	for _, k := range keys {
		out = append(out, [2]string{k, resolved[k]})
	}
	return out
}
