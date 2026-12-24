package serow

// boot_test.go pins the launch plan: flags and paths resolve to one form.

import (
	"os"
	"path/filepath"
	"testing"
)

func TestResolveBoot(t *testing.T) {
	base := t.TempDir()
	repo := filepath.Join(base, "repo")
	if err := os.Mkdir(repo, 0o755); err != nil {
		t.Fatal(err)
	}
	file := filepath.Join(repo, "note.txt")
	if err := os.WriteFile(file, []byte("hello\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	cases := []struct {
		name     string
		cli      CLI
		wantForm surfaceForm
		wantPath string
		explicit bool
	}{
		{"directory is full", CLI{Path: "repo"}, surfaceFull, repo, true},
		{"file is editor", CLI{Path: "repo/note.txt"}, surfaceEditor, file, true},
		{"editor without file is untitled", CLI{Editor: true}, surfaceEditor, "", false},
		{"diagnostics forces form", CLI{Diagnostics: true, Path: repo}, surfaceDiagnostics, repo, true},
		{"terminal takes dir", CLI{Terminal: true, Path: repo}, surfaceTerminal, repo, true},
		{"empty path opens no workspace", CLI{}, surfaceFull, "", false},
		{"terminal defaults to base", CLI{Terminal: true}, surfaceTerminal, base, false},
		{"diagnostics defaults to base", CLI{Diagnostics: true}, surfaceDiagnostics, base, false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			plan, err := resolveBoot(&tc.cli, base)
			if err != nil {
				t.Fatalf("resolve %+v: %v", tc.cli, err)
			}
			if plan.form != tc.wantForm {
				t.Errorf("form = %v, want %v", plan.form, tc.wantForm)
			}
			if plan.path != tc.wantPath {
				t.Errorf("path = %q, want %q", plan.path, tc.wantPath)
			}
			if plan.explicit != tc.explicit {
				t.Errorf("explicit = %v, want %v", plan.explicit, tc.explicit)
			}
		})
	}

	t.Run("carries launch flags", func(t *testing.T) {
		cli := CLI{
			Terminal: true, Path: repo, Shell: "/bin/sh", Profile: "work",
			CWD: "repo", NewWindow: true,
		}
		plan, err := resolveBoot(&cli, base)
		if err != nil {
			t.Fatalf("resolve: %v", err)
		}
		if plan.shell != "/bin/sh" || plan.profile != "work" || plan.cwd != repo || !plan.newWindow {
			t.Errorf("plan = %+v", plan)
		}
	})
}

func TestResolveBootRejects(t *testing.T) {
	base := t.TempDir()
	repo := filepath.Join(base, "repo")
	if err := os.Mkdir(repo, 0o755); err != nil {
		t.Fatal(err)
	}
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
		{"shell needs terminal", CLI{Shell: "/bin/sh", Path: repo}},
		{"profile needs terminal", CLI{Profile: "work", Path: repo}},
		{"cwd needs terminal", CLI{CWD: ".", Path: repo}},
		{"new and reuse conflict", CLI{NewWindow: true, ReuseWindow: true, Path: repo}},
		{"missing path", CLI{Path: "missing"}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if _, err := resolveBoot(&tc.cli, base); err == nil {
				t.Fatalf("resolve accepted %+v", tc.cli)
			}
		})
	}
}

func TestJoinBase(t *testing.T) {
	if got := joinBase("/base", "sub/x"); got != filepath.Join("/base", "sub/x") {
		t.Errorf("relative join = %q", got)
	}
	if got := joinBase("/base", "/abs/x"); got != "/abs/x" {
		t.Errorf("absolute path = %q, want /abs/x", got)
	}
}
