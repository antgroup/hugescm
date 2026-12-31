package shellint

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

func envMap(env []string) map[string]string {
	out := map[string]string{}
	for _, e := range env {
		if k, v, ok := strings.Cut(e, "="); ok {
			out[k] = v
		}
	}
	return out
}

func TestInstallAndInject(t *testing.T) {
	dir := t.TempDir()
	if err := Install(dir); err != nil {
		t.Fatal(err)
	}
	for _, rel := range []string{"zsh/.zshenv", "zsh/integration.zsh", "bash/integration.bash", "fish/vendor_conf.d/serow-shell-integration.fish"} {
		if _, err := os.Stat(filepath.Join(dir, filepath.FromSlash(rel))); err != nil {
			t.Fatalf("missing %s: %v", rel, err)
		}
	}
	home := t.TempDir()
	if err := os.WriteFile(filepath.Join(home, ".zshrc"), []byte("true\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	env := []string{"HOME=" + home}

	args, out, ok := Inject("/bin/zsh", []string{"-l", "-i"}, env, dir)
	if !ok || !slices.Equal(args, []string{"-l", "-i"}) {
		t.Fatalf("zsh ok=%v args=%v", ok, args)
	}
	m := envMap(out)
	if m["ZDOTDIR"] != filepath.Join(dir, "zsh") || m["SEROW_SHELL_INTEGRATION"] != "1" {
		t.Fatalf("zsh env=%v", m)
	}
	if _, _, ok := Inject("/bin/zsh", []string{"-c", "echo hi"}, env, dir); ok {
		t.Fatal("zsh -c injected")
	}
	if _, _, ok := Inject("/bin/zsh", []string{"-i"}, []string{"HOME=" + t.TempDir()}, dir); ok {
		t.Fatal("zsh without startup files injected")
	}
	if args, out, ok := Inject("/bin/zsh", []string{"-i"}, []string{"HOME=" + home, "ZDOTDIR=/custom", "SEROW_SHELL_INTEGRATION=0"}, dir); ok || args == nil || out == nil {
		t.Fatal("disabled zsh injected")
	}

	args, out, ok = Inject("/bin/bash", []string{"-l", "-i"}, env, dir)
	if !ok || len(args) == 0 || args[0] != "--posix" {
		t.Fatalf("bash ok=%v args=%v", ok, args)
	}
	m = envMap(out)
	if m["ENV"] != filepath.Join(dir, "bash", "integration.bash") || m["SEROW_SHELL_INTEGRATION"] != "1" {
		t.Fatalf("bash env=%v", m)
	}
	if _, _, ok := Inject("/bin/bash", []string{"-c", "echo hi"}, env, dir); ok {
		t.Fatal("bash -c injected")
	}
	if _, _, ok := Inject("/bin/bash", []string{"script.sh"}, env, dir); ok {
		t.Fatal("bash script injected")
	}
	args, out, ok = Inject("/bin/bash", []string{"--norc", "--noprofile", "-i"}, env, dir)
	if !ok {
		t.Fatal("bash norc/noprofile not injected")
	}
	m = envMap(out)
	if m["SEROW_BASH_NO_RC"] != "1" || m["SEROW_BASH_NO_PROFILE"] != "1" {
		t.Fatalf("bash flags env=%v args=%v", m, args)
	}
	for _, a := range args {
		if a == "--norc" || a == "--noprofile" {
			t.Fatalf("bash kept flag %v", args)
		}
	}

	args, out, ok = Inject("/usr/bin/fish", []string{"-l", "-i"}, []string{"HOME=" + home, "XDG_DATA_DIRS=/usr/share"}, dir)
	if !ok || len(args) != 2 {
		t.Fatalf("fish ok=%v args=%v", ok, args)
	}
	m = envMap(out)
	if m["SEROW_FISH_DIR"] != dir || !strings.HasPrefix(m["XDG_DATA_DIRS"], dir+string(os.PathListSeparator)) {
		t.Fatalf("fish env=%v", m)
	}
	if _, _, ok := Inject("/usr/bin/fish", []string{"-c", "echo hi"}, env, dir); ok {
		t.Fatal("fish -c injected")
	}
}
