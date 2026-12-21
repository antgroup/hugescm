package procosta

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

// TestTitleFor_Base covers shell-name extraction with an empty cwd (the case
// a tab hits when it inherits basco's cwd), so it never depends on path
// resolution or a filesystem layout.
func TestTitleFor_Base(t *testing.T) {
	cases := []struct {
		name  string
		shell string
		cwd   string
		want  string
	}{
		{"empty shell and cwd → empty (frontend keeps Terminal N)", "", "", ""},
		{"absolute zsh no cwd", "/bin/zsh", "", "zsh"},
		{"absolute bash no cwd", "/usr/local/bin/bash", "", "bash"},
		{"bare shell name", "zsh", "", "zsh"},
		{"fish from /opt", "/opt/homebrew/bin/fish", "", "fish"},
		{"root slash yields no base", "/", "", ""},
		{"dot yields no base", ".", "", ""},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if got := titleFor(c.shell, c.cwd); !sameTitle(got, c.want) {
				t.Fatalf("titleFor(%q,%q) = %q, want %q", c.shell, c.cwd, got, c.want)
			}
		})
	}
}

// TestTitleFor_WithCwd exercises the cwd branch using only paths the resolver
// accepts or rejects deterministically: an existing home dir contracts to
// "~"; a nonexistent path makes the resolver error so the title falls back to
// the shell name alone (no false path advertised).
func TestTitleFor_WithCwd(t *testing.T) {
	home, err := os.UserHomeDir()
	if err != nil || home == "" {
		t.Skip("no home dir available to bind title-contraction assertions against")
	}

	if got, want := titleFor("/bin/zsh", home), "zsh — ~"; !sameTitle(got, want) {
		t.Fatalf("titleFor(/bin/zsh, home) = %q, want %q", got, want)
	}
	if got, want := titleFor("/bin/zsh", filepath.Join(home, "basco-definitely-not-real-xyz123")), "zsh"; !sameTitle(got, want) {
		t.Fatalf("titleFor with nonexistent cwd = %q, want %q", got, want)
	}
}

// TestContractHome pins the home-prefix rewrite (pure string logic — no path
// existence required), including the sibling-collision guard: "~" must not
// match a directory that merely shares the home stem (e.g. /home/userX is
// a sibling of /home/user, not its child).
func TestContractHome(t *testing.T) {
	home, err := os.UserHomeDir()
	if err != nil || home == "" {
		t.Skip("no home dir available")
	}
	sibling := filepath.Join(filepath.Dir(home), filepath.Base(home)+"X")

	cases := []struct {
		name string
		in   string
		want string
	}{
		{"home → ~", home, "~"},
		{"child of home", filepath.Join(home, "x"), "~" + string(os.PathSeparator) + "x"},
		{"sibling sharing stem → unchanged (guard)", sibling, filepath.Clean(sibling)},
		{"unrelated path → unchanged", "/var/log", "/var/log"},
		{"empty → empty", "", ""},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if got := contractHome(c.in); !sameTitle(got, c.want) {
				t.Fatalf("contractHome(%q) = %q, want %q", c.in, got, c.want)
			}
		})
	}
}

// sameTitle compares display titles, case-insensitively on Windows (the home
// comparison there is, so a drive-letter casing may differ).
func sameTitle(a, b string) bool {
	if runtime.GOOS == "windows" {
		return strings.EqualFold(a, b)
	}
	return a == b
}
