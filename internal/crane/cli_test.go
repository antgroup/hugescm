package crane

// cli_test.go covers flag parsing and the launch form resolution.

import (
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func TestParseCLI(t *testing.T) {
	cases := []struct {
		name string
		args []string
		want func(t *testing.T, cli *CLI)
	}{
		{"defaults", nil, func(t *testing.T, cli *CLI) {
			if cli.Path != "" || cli.Terminal || cli.Doctor || cli.Editor || cli.JSON || cli.Quiet || cli.Wait {
				t.Errorf("empty args set %+v", cli)
			}
		}},
		{"positional repo", []string{"/repo"}, func(t *testing.T, cli *CLI) {
			if cli.Path != "/repo" {
				t.Errorf("path = %q", cli.Path)
			}
		}},
		{"terminal", []string{"--terminal", "/dir"}, func(t *testing.T, cli *CLI) {
			if !cli.Terminal || cli.Path != "/dir" {
				t.Errorf("terminal = %v path = %q", cli.Terminal, cli.Path)
			}
		}},
		{"doctor", []string{"--doctor", "/repo"}, func(t *testing.T, cli *CLI) {
			if !cli.Doctor || cli.Path != "/repo" {
				t.Errorf("doctor = %v path = %q", cli.Doctor, cli.Path)
			}
		}},
		{"doctor json quiet wait", []string{"--doctor", "--json", "--quiet", "--wait", "."}, func(t *testing.T, cli *CLI) {
			if !cli.Doctor || !cli.JSON || !cli.Quiet || !cli.Wait {
				t.Errorf("flags = %+v", cli)
			}
		}},
		{"editor", []string{"--editor", "file.go"}, func(t *testing.T, cli *CLI) {
			if !cli.Editor || cli.Path != "file.go" {
				t.Errorf("editor = %v path = %q", cli.Editor, cli.Path)
			}
		}},
		{"terminal knobs", []string{"--terminal", "--shell", "/bin/zsh", "--profile", "work", "--cwd", "/tmp"}, func(t *testing.T, cli *CLI) {
			if cli.Shell != "/bin/zsh" || cli.Profile != "work" || cli.Cwd != "/tmp" {
				t.Errorf("knobs = %+v", cli)
			}
		}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			cli, err := parseCLI(tc.args)
			if err != nil {
				t.Fatalf("parse: %v", err)
			}
			tc.want(t, cli)
		})
	}
}

func TestParseCLIRejects(t *testing.T) {
	for _, tc := range []struct {
		name string
		args []string
	}{
		{"two forms", []string{"--terminal", "--doctor"}},
		{"unknown flag", []string{"--no-such-flag"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if _, err := parseCLI(tc.args); err == nil {
				t.Fatalf("%v parsed without an error", tc.args)
			}
		})
	}
}

func TestResolveBoot(t *testing.T) {
	repo := t.TempDir()
	file := filepath.Join(repo, "note.txt")
	if err := os.WriteFile(file, []byte("hello\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	cases := []struct {
		name string
		cli  CLI
		want surfaceForm
		path string
	}{
		{"directory is full", CLI{Path: repo}, surfaceFull, repo},
		{"file is editor", CLI{Path: file}, surfaceEditor, file},
		{"editor without a file is untitled", CLI{Editor: true}, surfaceEditor, ""},
		{"doctor forces the form", CLI{Doctor: true, Path: repo}, surfaceDoctor, repo},
		{"terminal takes a dir", CLI{Terminal: true, Path: repo}, surfaceTerminal, repo},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			plan, err := resolveBoot(&tc.cli, repo)
			if err != nil {
				t.Fatalf("resolve: %v", err)
			}
			if plan.form != tc.want {
				t.Errorf("form = %v, want %v", plan.form, tc.want)
			}
			if plan.path != tc.path {
				t.Errorf("path = %q, want %q", plan.path, tc.path)
			}
		})
	}

	t.Run("empty path uses the base", func(t *testing.T) {
		plan, err := resolveBoot(&CLI{}, repo)
		if err != nil {
			t.Fatalf("resolve: %v", err)
		}
		if plan.form != surfaceFull || plan.path != repo || plan.explicit {
			t.Errorf("plan = %+v", plan)
		}
	})
}

func TestResolveBootRejects(t *testing.T) {
	repo := t.TempDir()
	file := filepath.Join(repo, "note.txt")
	if err := os.WriteFile(file, []byte("hello\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	cases := []struct {
		name string
		cli  CLI
	}{
		{"doctor wants a directory", CLI{Doctor: true, Path: file}},
		{"editor wants a file", CLI{Editor: true, Path: repo}},
		{"terminal wants a directory", CLI{Terminal: true, Path: file}},
		{"json needs doctor", CLI{JSON: true, Path: repo}},
		{"terminal knobs need terminal", CLI{Shell: "/bin/sh", Path: repo}},
		{"missing path", CLI{Path: filepath.Join(repo, "nope")}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if _, err := resolveBoot(&tc.cli, repo); err == nil {
				t.Fatalf("resolve accepted %+v", tc.cli)
			}
		})
	}
}

func TestDisplayAvailable(t *testing.T) {
	if runtime.GOOS != "linux" {
		t.Skip("display probing is a Linux contract")
	}
	t.Setenv("CRANE_NO_GRAPHICS", "")
	t.Setenv("DISPLAY", "")
	t.Setenv("WAYLAND_DISPLAY", "")
	if displayAvailable() {
		t.Error("no DISPLAY and no WAYLAND_DISPLAY reported a display")
	}
	t.Setenv("DISPLAY", ":99")
	if !displayAvailable() {
		t.Error("DISPLAY=:99 reported no display")
	}
	t.Setenv("CRANE_NO_GRAPHICS", "1")
	if displayAvailable() {
		t.Error("CRANE_NO_GRAPHICS did not force the headless answer")
	}
}

func TestReadyReport(t *testing.T) {
	path := filepath.Join(t.TempDir(), "ready")
	t.Setenv(envReadyFile, path)
	readyReport("ok")
	body, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read ready file: %v", err)
	}
	if string(body) != "ok" {
		t.Errorf("ready file = %q", body)
	}
	t.Setenv(envDetached, "1")
	if !detachedChild() {
		t.Error("the detached marker was not read")
	}
}

// TestLaunchDetachedHandshake covers the parent/child contract without a
// window: the child script answers through the same env channel.
func TestLaunchDetachedHandshake(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("the stub child is a POSIX shell")
	}
	origExe, origCmd := launchExecutable, launchCommand
	t.Cleanup(func() {
		launchExecutable, launchCommand = origExe, origCmd
	})
	launchExecutable = func() (string, error) { return "/bin/sh", nil }

	stub := func(script string) {
		launchCommand = func(string, ...string) *exec.Cmd {
			return exec.Command("/bin/sh", "-c", script)
		}
	}

	t.Run("ready", func(t *testing.T) {
		stub(`[ "$CRANE_DETACHED" = 1 ] || { printf 'error: marker missing' > "$CRANE_READY_FILE"; exit 2; }; printf ok > "$CRANE_READY_FILE"`)
		if err := launchDetached([]string{"--doctor", "."}); err != nil {
			t.Fatalf("handshake: %v", err)
		}
	})
	t.Run("child error", func(t *testing.T) {
		stub(`printf 'error: doctor failed' > "$CRANE_READY_FILE"`)
		err := launchDetached(nil)
		if err == nil || !strings.Contains(err.Error(), "doctor failed") {
			t.Fatalf("error = %v, want the child's line", err)
		}
	})
	t.Run("early exit", func(t *testing.T) {
		stub(`exit 7`)
		err := launchDetached(nil)
		if err == nil || !strings.Contains(err.Error(), "exited") {
			t.Fatalf("error = %v, want an exit report", err)
		}
	})
}
