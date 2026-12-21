package conosta

import "testing"

func TestSetAliasAddReplaceDelete(t *testing.T) {
	var a []aliasEntry
	a = setAlias(a, aliasEntry{Source: "ls", Target: "dir", Executable: "cmd.exe"})
	if got, ok := findAlias(a, "ls", "cmd.exe"); !ok || got.Target != "dir" {
		t.Fatalf("add: %+v ok=%v", got, ok)
	}
	a = setAlias(a, aliasEntry{Source: "ls", Target: "Get-ChildItem", Executable: "cmd.exe"})
	if len(a) != 1 || a[0].Target != "Get-ChildItem" {
		t.Fatalf("replace: %+v", a)
	}
	a = setAlias(a, aliasEntry{Source: "ls", Target: "", Executable: "cmd.exe"})
	if len(a) != 0 {
		t.Fatalf("delete: %+v", a)
	}
}

func TestFindAliasScope(t *testing.T) {
	a := []aliasEntry{{Source: "ls", Target: "dir", Executable: "cmd.exe"}}
	if _, ok := findAlias(a, "ls", "pwsh.exe"); ok {
		t.Fatal("exe-scoped alias must not match another exe")
	}
	if got, ok := findAlias(a, "ls", ""); !ok || got.Target != "dir" {
		t.Fatalf("unscoped lookup: %+v ok=%v", got, ok)
	}
}

func TestExpandAliasFirstWord(t *testing.T) {
	a := []aliasEntry{{Source: "ll", Target: "ls -l", Executable: ""}}
	cases := map[string]string{
		"ll":         "ls -l",
		"ll -a /tmp": "ls -l -a /tmp",
		" l":         " l",
		"echo ll":    "echo ll",
		"ll\targ":    "ll\targ", // only a space delimits, matching corehost
	}
	for in, want := range cases {
		if got := expandAlias(a, in); got != want {
			t.Fatalf("expandAlias(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestHistoryAppendAndTrim(t *testing.T) {
	var h []string
	for _, c := range []string{"one", "two", "three"} {
		h = historyWith(h, c, 2)
	}
	if len(h) != 2 || h[0] != "two" || h[1] != "three" {
		t.Fatalf("historyWith = %v, want [two three]", h)
	}
	if got := trimHistory(h, 1); len(got) != 1 || got[0] != "three" {
		t.Fatalf("trimHistory = %v", got)
	}
	if got := historyWith(h, "", 2); len(got) != 2 {
		t.Fatalf("empty command must not append: %v", got)
	}
}
