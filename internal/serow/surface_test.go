package serow

// surface_test.go pins path shortening, repo tags and display probing.

import (
	"runtime"
	"testing"
)

func TestShortenRepoPath(t *testing.T) {
	cases := []struct {
		name            string
		root, home, sep string
		maxChars        int
		want            string
	}{
		{"home prefix", "/home/me/work/zeta", "/home/me", "/", 80, "~/work/zeta"},
		{"exact home", "/home/me", "/home/me", "/", 80, "~"},
		{"short path stays", "/tmp/repo", "/home/me", "/", 80, "/tmp/repo"},
		{"long unix path keeps tail", "/a/b/c/d/e/zeta", "", "/", 12, "/…/d/e/zeta"},
		{"windows home", `C:\Users\me\work\repo`, `C:\Users\me`, `\`, 8, `~\…\repo`},
		{"windows drive", `C:\a\b\c\d\repo`, "", `\`, 9, `C:\…\repo`},
		{"cjk counted by runes", "/a/中文目录/仓库", "", "/", 8, "/…/仓库"},
		{"empty", "", "", "/", 10, ""},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := shortenRepoPath(tc.root, tc.home, tc.sep, tc.maxChars); got != tc.want {
				t.Errorf("shortenRepoPath = %q, want %q", got, tc.want)
			}
		})
	}
}

func TestRepoTag(t *testing.T) {
	if got := repoTag(""); got != "new" {
		t.Errorf("empty repo tag = %q, want new", got)
	}
	a := repoTag("/work/a")
	if a == "" || a != repoTag("/work/a") {
		t.Errorf("repoTag is not stable: %q", a)
	}
	if a == repoTag("/work/b") {
		t.Errorf("two repositories collide on tag %q", a)
	}
}

func TestDisplayAvailable(t *testing.T) {
	if runtime.GOOS != "linux" {
		t.Skip("display probing is a Linux contract")
	}
	t.Setenv("SEROW_NO_GRAPHICS", "")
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
	t.Setenv("SEROW_NO_GRAPHICS", "1")
	if displayAvailable() {
		t.Error("SEROW_NO_GRAPHICS did not force the headless answer")
	}
}
