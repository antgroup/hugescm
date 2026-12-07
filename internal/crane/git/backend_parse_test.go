package git

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestParsePorcelainZ(t *testing.T) {
	z := "\x00"
	out := "M  staged.go" + z + " M modified.go" + z + "?? untracked.go" + z +
		"A  added.go" + z + "D  gone.go" + z +
		"R  new.go" + z + "old.go" + z + "AM mixed.go" + z + "MM twice.go" + z
	staged, unstaged := splitPorcelainEntries(parsePorcelainZ(out))
	if len(staged) != 6 {
		t.Fatalf("staged = %d, want 6: %+v", len(staged), staged)
	}
	if len(unstaged) != 4 {
		t.Fatalf("unstaged = %d, want 4: %+v", len(unstaged), unstaged)
	}
	if staged[3].Path != "new.go" || staged[3].Marks != "R " || staged[3].Orig != "old.go" {
		t.Errorf("rename row = %+v", staged[3])
	}
	// Paths with spaces round-trip unquoted through -z.
	quoted := "R  renamed space.txt" + z + "plain space.txt"
	rz := parsePorcelainZ(quoted)
	if len(rz) != 1 || rz[0].Path != "renamed space.txt" || rz[0].Orig != "plain space.txt" {
		t.Errorf("quoted rename parsed = %+v", rz)
	}
	// Non-ASCII names survive: -z never quotes or octal-escapes.
	cjk := "?? 日本語.txt"
	if got := parsePorcelainZ(cjk); len(got) != 1 || got[0].Path != "日本語.txt" {
		t.Errorf("cjk path parsed = %+v", got)
	}
	if unstaged[0].Path != "modified.go" || unstaged[1].Path != "untracked.go" {
		t.Errorf("unstaged rows = %+v", unstaged)
	}
}

// TestWriteFileRooted pins the save primitive: the mode survives, a
// symlink keeps pointing at its target, escapes are refused and no temp
// file is left behind.
func TestWriteFileRooted(t *testing.T) {
	dir := t.TempDir()
	tool := filepath.Join(dir, "tool.sh")
	if err := os.WriteFile(tool, []byte("old\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := writeFileRooted(dir, "tool.sh", []byte("new\n")); err != nil {
		t.Fatalf("write: %v", err)
	}
	if body, err := os.ReadFile(tool); err != nil || string(body) != "new\n" {
		t.Fatalf("write left %q, %v", body, err)
	}
	if info, err := os.Stat(tool); err != nil || info.Mode().Perm() != 0o755 {
		t.Errorf("mode after write = %v, %v; want 0755", info.Mode(), err)
	}
	// A symlink keeps its meaning: the target takes the content.
	target := filepath.Join(dir, "real.txt")
	if err := os.WriteFile(target, []byte("one\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(dir, "link.txt")
	if err := os.Symlink("real.txt", link); err != nil {
		t.Skipf("symlinks unsupported here: %v", err)
	}
	if err := writeFileRooted(dir, "link.txt", []byte("two\n")); err != nil {
		t.Fatalf("write link: %v", err)
	}
	if info, err := os.Lstat(link); err != nil || info.Mode()&os.ModeSymlink == 0 {
		t.Errorf("the symlink became a regular file: %v, %v", info.Mode(), err)
	}
	if body, err := os.ReadFile(target); err != nil || string(body) != "two\n" {
		t.Errorf("the symlink target = %q, %v; want two", body, err)
	}
	// A symlink whose target leaves the repository is refused.
	outside := filepath.Join(t.TempDir(), "outside.txt")
	if err := os.WriteFile(outside, []byte("keep\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outside, filepath.Join(dir, "out-link.txt")); err != nil {
		t.Fatal(err)
	}
	if err := writeFileRooted(dir, "out-link.txt", []byte("x")); err == nil {
		t.Error("an outward symlink was written through")
	}
	if body, err := os.ReadFile(outside); err != nil || string(body) != "keep\n" {
		t.Errorf("the outside target changed: %q, %v", body, err)
	}
	if err := writeFileRooted(dir, "../escape.txt", []byte("x")); err == nil {
		t.Error("a parent escape was accepted")
	}
	ents, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range ents {
		if strings.Contains(e.Name(), ".crane-") {
			t.Errorf("a temp file survived: %s", e.Name())
		}
	}
}

// TestParseGitLog reads framed commit records.
func TestParseGitLog(t *testing.T) {
	q := func(b byte) string { return string(rune(b)) }
	out := "h1" + q(0x1f) + "" + q(0x1f) + "Ada" + q(0x1f) + "1700000000" +
		q(0x1f) + "first" + q(0x1f) + "body one" + q(0x1e) +
		"h2" + q(0x1f) + "h1" + q(0x1f) + "Bob" + q(0x1f) + "1700010000" +
		q(0x1f) + "second" + q(0x1e)
	rows := parseGitLog(out)
	if len(rows) != 2 {
		t.Fatalf("rows = %d, want 2", len(rows))
	}
	if rows[0].Hash != "h1" || rows[0].Author != "Ada" || rows[0].Message != "first" || rows[0].Body != "body one" {
		t.Errorf("row 0 = %+v", rows[0])
	}
	if len(rows[1].Parents) != 1 || rows[1].Parents[0] != "h1" {
		t.Errorf("row 1 parents = %+v", rows[1].Parents)
	}
	if rows[1].When.Unix() != 1700010000 {
		t.Errorf("row 1 when = %v", rows[1].When)
	}
}

func TestParseGitStashes(t *testing.T) {
	q := func(b byte) string { return string(rune(b)) }
	out := "stash@{0}" + q(0x1f) + "abc123" + q(0x1f) + "WIP first" + q(0x1f) + "Ada" +
		q(0x1f) + "1700000000" + q(0x1e)
	rows := parseGitStashes(out)
	if len(rows) != 1 || rows[0].Index != 0 || rows[0].HashHex != "abc123" || rows[0].Message != "WIP first" {
		t.Fatalf("rows = %+v", rows)
	}
	if rows[0].When.Unix() != 1700000000 {
		t.Errorf("when = %v", rows[0].When)
	}
}

func TestSplitSubject(t *testing.T) {
	if s, b := splitSubject("subject\n\nbody"); s != "subject" || b != "body" {
		t.Errorf("splitSubject = %q / %q", s, b)
	}
	if _, b := splitSubject("subject"); b != "" {
		t.Errorf("no-body split = %q", b)
	}
}
