//go:build unix

package shellint

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func cleanEnv(home string) []string {
	var env []string
	for _, e := range os.Environ() {
		k, _, _ := strings.Cut(e, "=")
		switch k {
		case "HOME", "ZDOTDIR", "ENV", "PROMPT_COMMAND", "XDG_DATA_DIRS",
			"SEROW_SHELL_INTEGRATION", "SEROW_ORIG_ZDOTDIR", "SEROW_BASH_NO_RC",
			"SEROW_BASH_NO_PROFILE", "SEROW_BASH_RCFILE", "SEROW_BASH_UNEXPORT_HISTFILE",
			"SEROW_FISH_DIR", "HISTFILE":
			continue
		}
		env = append(env, e)
	}
	env = append(env, "HOME="+home, "TERM=xterm-256color")
	return env
}

func runShellTest(t *testing.T, shell, rcName, rcBody, script string, extraEnv []string, extraArgs []string) string {
	t.Helper()
	path, err := exec.LookPath(shell)
	if err != nil {
		t.Skipf("%s not available", shell)
	}
	dir := t.TempDir()
	if err := Install(dir); err != nil {
		t.Fatal(err)
	}
	home := t.TempDir()
	if err := os.WriteFile(filepath.Join(home, rcName), []byte(rcBody), 0o600); err != nil {
		t.Fatal(err)
	}
	env := cleanEnv(home)
	if shell == "zsh" {
		env = append(env, "ZDOTDIR="+home)
	}
	env = append(env, extraEnv...)
	args := append([]string{"-i"}, extraArgs...)
	args, env, ok := Inject(path, args, env, dir)
	if !ok {
		t.Fatalf("%s injection did not apply", shell)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, path, args...)
	cmd.Env = env
	cmd.Stdin = strings.NewReader(script)
	out, err := cmd.CombinedOutput()
	if ctx.Err() != nil {
		t.Fatalf("%s timed out; output=%q", shell, out)
	}
	if err != nil {
		t.Fatalf("%s: %v output=%q", shell, err, out)
	}
	return string(out)
}

func TestZshScriptReportsOSC133(t *testing.T) {
	out := runShellTest(t, "zsh", ".zshrc", "alias hi='echo greeting'\n", "hi\nfalse\nexit 0\n", nil, nil)
	for _, want := range []string{"\x1b]133;A", "\x1b]133;B", "\x1b]133;C", "cmdline=hi", "cmdline_expanded=echo\\ greeting", "\x1b]133;D;0", "\x1b]133;D;1", "\x1b]7;file://", "greeting"} {
		if !strings.Contains(out, want) {
			t.Fatalf("zsh output missing %q: %q", want, out)
		}
	}

}

func TestBashScriptReportsOSC133(t *testing.T) {
	dir := t.TempDir()
	rc := filepath.Join(dir, ".bashrc")
	if err := os.WriteFile(rc, []byte("alias hi='echo greeting'\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	out := runShellTest(t, "bash", ".bashrc-unused", "", "hi\nfalse\nexit 0\n", nil, []string{"--rcfile", rc})
	for _, want := range []string{"\x1b]133;A", "\x1b]133;B", "\x1b]133;C", "cmdline=hi", "cmdline_expanded=echo\\ greeting", "\x1b]133;D;0", "\x1b]133;D;1", "\x1b]7;file://", "greeting"} {
		if !strings.Contains(out, want) {
			t.Fatalf("bash output missing %q: %q", want, out)
		}
	}
}
