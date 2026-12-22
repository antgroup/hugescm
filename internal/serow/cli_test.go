package serow

// cli_test.go covers flag parsing and the launch form resolution.

import (
	"os"
	"path/filepath"
	"runtime"
	"testing"
)

func TestParseCLI(t *testing.T) {
	cases := []struct {
		name string
		args []string
		want func(t *testing.T, cli *CLI)
	}{
		{"defaults", nil, func(t *testing.T, cli *CLI) {
			if cli.Path != "" || cli.Terminal || cli.Diagnostics || cli.Editor || cli.JSON {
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
		{"diagnostics", []string{"--diagnostics", "/repo"}, func(t *testing.T, cli *CLI) {
			if !cli.Diagnostics || cli.Path != "/repo" {
				t.Errorf("diagnostics = %v path = %q", cli.Diagnostics, cli.Path)
			}
		}},
		{"legacy doctor flag", []string{"--doctor", "/repo"}, func(t *testing.T, cli *CLI) {
			if !cli.Diagnostics || cli.Path != "/repo" {
				t.Errorf("legacy doctor parsed as %+v", cli)
			}
		}},
		{"macOS process serial", []string{"-psn_0_12345"}, func(t *testing.T, cli *CLI) {
			if cli.Path != "" || cli.Diagnostics || cli.Terminal || cli.Editor {
				t.Errorf("process serial leaked into CLI: %+v", cli)
			}
		}},
		{"reuse window", []string{"--reuse-window", "/repo"}, func(t *testing.T, cli *CLI) {
			if !cli.ReuseWindow || cli.Path != "/repo" {
				t.Errorf("reuse = %v path = %q", cli.ReuseWindow, cli.Path)
			}
		}},
		{"diagnostics json", []string{"--diagnostics", "--json", "."}, func(t *testing.T, cli *CLI) {
			if !cli.Diagnostics || !cli.JSON {
				t.Errorf("flags = %+v", cli)
			}
		}},
		{"editor", []string{"--editor", "file.go"}, func(t *testing.T, cli *CLI) {
			if !cli.Editor || cli.Path != "file.go" {
				t.Errorf("editor = %v path = %q", cli.Editor, cli.Path)
			}
		}},
		{"terminal knobs", []string{"--terminal", "--shell", "/bin/zsh", "--profile", "work", "--cwd", "/tmp"}, func(t *testing.T, cli *CLI) {
			if cli.Shell != "/bin/zsh" || cli.Profile != "work" || cli.CWD != "/tmp" {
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
		{"two forms", []string{"--terminal", "--diagnostics"}},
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
		{"diagnostics forces the form", CLI{Diagnostics: true, Path: repo}, surfaceDiagnostics, repo},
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

	t.Run("empty path opens no implicit workspace", func(t *testing.T) {
		plan, err := resolveBoot(&CLI{}, repo)
		if err != nil {
			t.Fatalf("resolve: %v", err)
		}
		if plan.form != surfaceFull || plan.path != "" || plan.explicit {
			t.Errorf("plan = %+v", plan)
		}
	})
	t.Run("terminal and diagnostics keep the base directory", func(t *testing.T) {
		for _, cli := range []CLI{{Terminal: true}, {Diagnostics: true}} {
			plan, err := resolveBoot(&cli, repo)
			if err != nil {
				t.Fatalf("resolve %+v: %v", cli, err)
			}
			if plan.path != repo {
				t.Errorf("path = %q, want base %q", plan.path, repo)
			}
		}
	})
	t.Run("reuse window flag", func(t *testing.T) {
		plan, err := resolveBoot(&CLI{Path: repo, ReuseWindow: true}, "/")
		if err != nil {
			t.Fatalf("resolve: %v", err)
		}
		if !plan.reuse || !plan.explicit {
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
		{"diagnostics wants a directory", CLI{Diagnostics: true, Path: file}},
		{"editor wants a file", CLI{Editor: true, Path: repo}},
		{"terminal wants a directory", CLI{Terminal: true, Path: file}},
		{"json needs diagnostics", CLI{JSON: true, Path: repo}},
		{"terminal knobs need terminal", CLI{Shell: "/bin/sh", Path: repo}},
		{"new and reuse window conflict", CLI{NewWindow: true, ReuseWindow: true, Path: repo}},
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
	t.Setenv("SEROW_NO_GRAPHICS", "")
	t.Setenv("DISPLAY", "")
	t.Setenv("WAYLAND_DISPLAY", "")
	if displayAvailable() {
		t.Error("no DISPLAY and no WAYLAND_DISPLAY reported a display")
	}
	t.Setenv("DISPLAY", ":99")
	if !displayAvailable() {
		t.Error("DISPLAY=:99 reported no display")
	}
	t.Setenv("SEROW_NO_GRAPHICS", "1")
	if displayAvailable() {
		t.Error("SEROW_NO_GRAPHICS did not force the headless answer")
	}
}
