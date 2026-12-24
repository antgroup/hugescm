package serow

// paths_test.go pins the ~/.config/zeta namespace and legacy migration.

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestConfigPathsUseXDG(t *testing.T) {
	xdg := t.TempDir()
	t.Setenv("XDG_CONFIG_HOME", xdg)
	got, err := configFilePath()
	if err != nil {
		t.Fatalf("configFilePath: %v", err)
	}
	if want := filepath.Join(xdg, "zeta", "serow.toml"); got != want {
		t.Errorf("configFilePath = %q, want %q", got, want)
	}
	ud, err := userDataDir()
	if err != nil {
		t.Fatalf("userDataDir: %v", err)
	}
	if want := filepath.Join(xdg, "zeta", "serow"); ud != want {
		t.Errorf("userDataDir = %q, want %q", ud, want)
	}
	// A relative XDG_CONFIG_HOME is invalid per the XDG spec.
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("XDG_CONFIG_HOME", "relative/place")
	if got, err := configFilePath(); err != nil || got != filepath.Join(home, ".config", "zeta", "serow.toml") {
		t.Errorf("relative XDG fallback = %q (%v)", got, err)
	}
}

func TestSamePath(t *testing.T) {
	dir := t.TempDir()
	if !samePath(dir, filepath.Join(dir, ".", "..", filepath.Base(dir))) {
		t.Errorf("samePath rejected equivalent paths %q", dir)
	}
	if samePath(dir, dir+"/other") {
		t.Errorf("samePath equated different paths")
	}
}

func TestMigrateLegacyPaths(t *testing.T) {
	oldBase, newBase := t.TempDir(), t.TempDir()
	write := func(path, body string) {
		t.Helper()
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	oldZeta := filepath.Join(oldBase, "zeta")
	write(filepath.Join(oldZeta, "serow.toml"), "cursor = 'block'\n")
	write(filepath.Join(oldZeta, "crane.toml"), "cursor = 'beam'\n")
	write(filepath.Join(oldZeta, "program-resume.json"), "{}")
	write(filepath.Join(oldZeta, "program-resume-jobs", "job.cmd"), "vim\n")
	write(filepath.Join(oldZeta, "burnish.toml"), "keep me\n")
	oldData := filepath.Join(oldBase, "serow")
	write(filepath.Join(oldData, "session.json"), `{"version":2}`)
	write(filepath.Join(oldData, "terminal-history.json"), "{}")
	write(filepath.Join(oldData, "logs", "crash.log"), "boom\n")

	migrateLegacyPathsFrom(oldBase, newBase)

	newZeta := filepath.Join(newBase, "zeta")
	for path, want := range map[string]string{
		filepath.Join(newZeta, "serow.toml"):                     "cursor = 'block'",
		filepath.Join(newZeta, "crane.toml"):                     "cursor = 'beam'",
		filepath.Join(newZeta, "program-resume.json"):            "{}",
		filepath.Join(newZeta, "program-resume-jobs", "job.cmd"): "vim",
		filepath.Join(newZeta, "serow", "session.json"):          `{"version":2}`,
		filepath.Join(newZeta, "serow", "terminal-history.json"): "{}",
		filepath.Join(newZeta, "serow", "logs", "crash.log"):     "boom",
	} {
		body, err := os.ReadFile(path)
		if err != nil || !strings.Contains(string(body), want) {
			t.Errorf("%s = %q (%v), want %q", path, body, err, want)
		}
	}
	if _, err := os.Stat(oldData); !os.IsNotExist(err) {
		t.Errorf("old user data dir survived: %v", err)
	}
	if _, err := os.Stat(filepath.Join(oldZeta, "serow.toml")); !os.IsNotExist(err) {
		t.Errorf("old serow.toml survived: %v", err)
	}
	if body, err := os.ReadFile(filepath.Join(oldZeta, "burnish.toml")); err != nil || string(body) != "keep me\n" {
		t.Errorf("another zeta tool's file moved: %q (%v)", body, err)
	}
}

func TestMigrateLegacyPathsConflicts(t *testing.T) {
	oldBase, newBase := t.TempDir(), t.TempDir()
	write := func(root, rel, body string) {
		t.Helper()
		p := filepath.Join(root, rel)
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write(oldBase, "zeta/serow.toml", "old\n")
	write(newBase, "zeta/serow.toml", "new\n")
	write(oldBase, "serow/session.json", "old-session\n")
	write(newBase, "zeta/serow/session.json", "new-session\n")
	migrateLegacyPathsFrom(oldBase, newBase)
	if body, _ := os.ReadFile(filepath.Join(newBase, "zeta", "serow.toml")); string(body) != "new\n" {
		t.Errorf("conflict replaced the new config: %q", body)
	}
	if _, err := os.Stat(filepath.Join(oldBase, "zeta", "serow.toml")); !os.IsNotExist(err) {
		t.Errorf("conflicting old config was not cleaned: %v", err)
	}
	if body, _ := os.ReadFile(filepath.Join(newBase, "zeta", "serow", "session.json")); string(body) != "new-session\n" {
		t.Errorf("conflict replaced the new session: %q", body)
	}
	if _, err := os.Stat(filepath.Join(oldBase, "serow", "session.json")); err != nil {
		t.Errorf("conflicting old session was removed: %v", err)
	}
}
