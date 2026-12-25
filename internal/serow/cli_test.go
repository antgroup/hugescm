package serow

// cli_test.go pins flag parsing and the legacy-argument shim.

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestParseCLI(t *testing.T) {
	cases := []struct {
		name string
		args []string
		want func(*testing.T, *CLI)
	}{
		{"defaults", nil, func(t *testing.T, cli *CLI) {
			if cli.Path != "" || cli.Terminal || cli.Diagnostics || cli.Editor || cli.JSON || cli.NewWindow || cli.ReuseWindow {
				t.Errorf("empty args set %+v", cli)
			}
		}},
		{"positional path", []string{"/repo"}, func(t *testing.T, cli *CLI) {
			if cli.Path != "/repo" {
				t.Errorf("path = %q, want /repo", cli.Path)
			}
		}},
		{"terminal form", []string{"--terminal", "/dir"}, func(t *testing.T, cli *CLI) {
			if !cli.Terminal || cli.Path != "/dir" {
				t.Errorf("terminal=%v path=%q", cli.Terminal, cli.Path)
			}
		}},
		{"diagnostics form", []string{"--diagnostics", "/repo"}, func(t *testing.T, cli *CLI) {
			if !cli.Diagnostics || cli.Path != "/repo" {
				t.Errorf("diagnostics=%v path=%q", cli.Diagnostics, cli.Path)
			}
		}},
		{"legacy doctor flag", []string{"--doctor", "/repo"}, func(t *testing.T, cli *CLI) {
			if !cli.Diagnostics || cli.Path != "/repo" {
				t.Errorf("legacy doctor parsed as %+v", cli)
			}
		}},
		{"legacy doctor with value", []string{"--doctor=true"}, func(t *testing.T, cli *CLI) {
			if !cli.Diagnostics {
				t.Errorf("--doctor=true parsed as %+v", cli)
			}
		}},
		{"macOS process serial", []string{"-psn_0_12345", "/repo"}, func(t *testing.T, cli *CLI) {
			if cli.Path != "/repo" || cli.Terminal || cli.Diagnostics || cli.Editor {
				t.Errorf("process serial leaked into CLI: %+v", cli)
			}
		}},
		{"editor form", []string{"--editor", "file.go"}, func(t *testing.T, cli *CLI) {
			if !cli.Editor || cli.Path != "file.go" {
				t.Errorf("editor=%v path=%q", cli.Editor, cli.Path)
			}
		}},
		{"window flags", []string{"--new-window", "/repo"}, func(t *testing.T, cli *CLI) {
			if !cli.NewWindow || cli.Path != "/repo" {
				t.Errorf("newWindow=%v path=%q", cli.NewWindow, cli.Path)
			}
		}},
		{"reuse window", []string{"--reuse-window", "/repo"}, func(t *testing.T, cli *CLI) {
			if !cli.ReuseWindow || cli.Path != "/repo" {
				t.Errorf("reuse=%v path=%q", cli.ReuseWindow, cli.Path)
			}
		}},
		{"diagnostics json", []string{"--diagnostics", "--json", "."}, func(t *testing.T, cli *CLI) {
			if !cli.Diagnostics || !cli.JSON || cli.Path != "." {
				t.Errorf("flags = %+v", cli)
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
				t.Fatalf("parse %v: %v", tc.args, err)
			}
			tc.want(t, cli)
		})
	}
}

func TestParseCLIRejects(t *testing.T) {
	for _, args := range [][]string{
		{"--terminal", "--diagnostics"},
		{"--editor", "--terminal"},
		{"--no-such-flag"},
	} {
		t.Run(strings.Join(args, " "), func(t *testing.T) {
			if _, err := parseCLI(args); err == nil {
				t.Fatalf("parse %v accepted", args)
			}
		})
	}
}

func TestLegacyArgs(t *testing.T) {
	got := legacyArgs([]string{"-psn_0_1", "--doctor", "--doctor=1", "--terminal"})
	want := []string{"--diagnostics", "--diagnostics=1", "--terminal"}
	if len(got) != len(want) {
		t.Fatalf("legacyArgs = %v, want %v", got, want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("legacyArgs[%d] = %q, want %q", i, got[i], want[i])
		}
	}
}

func TestSurfaceFormString(t *testing.T) {
	cases := map[surfaceForm]string{
		surfaceFull:        "full",
		surfaceTerminal:    "terminal",
		surfaceDiagnostics: "diagnostics",
		surfaceEditor:      "editor",
	}
	for form, want := range cases {
		if got := form.String(); got != want {
			t.Errorf("surfaceForm(%d).String() = %q, want %q", form, got, want)
		}
	}
}

func TestVersionLineUsesReleaseStamps(t *testing.T) {
	oldV, oldC, oldT := buildVersion, buildCommitStamp, buildTimeStamp
	t.Cleanup(func() {
		buildVersion, buildCommitStamp, buildTimeStamp = oldV, oldC, oldT
	})
	buildVersion, buildCommitStamp, buildTimeStamp = "1.2.3", "abc1234", "2026-01-02T03:04:05+0800"
	want := filepath.Base(os.Args[0]) + " 1.2.3 (abc1234), built 2026-01-02T03:04:05+0800"
	if got := versionLine(); got != want {
		t.Errorf("versionLine = %q, want %q", got, want)
	}
}
