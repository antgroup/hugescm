package crane

import (
	"fmt"
	"os"
	"os/exec"
	"strings"
	"testing"

	"github.com/antgroup/hugescm/internal/crane/git"
	"github.com/antgroup/hugescm/pkg/zeta"
)

// dumpGitRepo builds a scratch git worktree with history worth viewing.
func dumpGitRepo(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	run := func(args ...string) {
		t.Helper()
		if out, err := exec.Command("git", append([]string{"-C", dir}, args...)...).CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, out)
		}
	}
	run("init", "-q", "--initial-branch=main")
	run("config", "user.name", "Charlie")
	run("config", "user.email", "cha***@example.com")
	run("config", "commit.gpgsign", "false")
	for i := 1; i <= 6; i++ {
		body := fmt.Sprintf("module zeta\n\n// commit %d of the scratch repository\nfunc f%d() {}\n", i, i)
		if err := os.WriteFile(dir+"/code.go", []byte(body+fmt.Sprintf("// line %d\n", i)), 0o644); err != nil {
			t.Fatal(err)
		}
		run("add", ".")
		run("commit", "-q", "-m", fmt.Sprintf("commit %d: keep the sample history rolling", i))
	}
	run("checkout", "-qb", "feature/lane")
	if err := os.WriteFile(dir+"/feature.go", []byte("package zeta\n\nfunc feature() {}\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	run("add", ".")
	run("commit", "-q", "-m", "feature: add the feature entry point")
	run("checkout", "-q", "main")
	if err := os.WriteFile(dir+"/main.go", []byte("package main\n\nfunc main() {}\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	run("add", ".")
	run("commit", "-q", "-m", "main: program entry alongside the feature work")
	run("merge", "-q", "--no-ff", "-m", "merge feature/lane into main", "feature/lane")
	if err := os.WriteFile(dir+"/code.go", []byte("module zeta\n\n// worktree edit, unstaged\nfunc dirty() {}\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(dir+"/untracked.txt", []byte("a brand new file\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(dir+"/staged.go", []byte("package zeta\n\nfunc staged() {}\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	run("add", "staged.go")
	run("stash", "-q")
	// leave dirty state again after the stash
	if err := os.WriteFile(dir+"/code.go", []byte("module zeta\n\n// worktree edit, unstaged\nfunc dirty() {}\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	return dir
}

// filesDumpRepo is the Files view's git fixture with four reader states.
func filesDumpRepo(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	gitRun(t, dir, "init", "-q", "--initial-branch=main")
	gitRun(t, dir, "config", "user.name", "Charlie")
	gitRun(t, dir, "config", "user.email", "cha***@example.com")
	gitRun(t, dir, "config", "commit.gpgsign", "false")
	files := map[string]string{
		"code.go":                  "module files\n\n// the reader's first known line\nfunc f() {}\n\n// the tail line\n",
		"src/main.go":              "package src\n\n// the nested reader's line\nfunc m() {}\n",
		"src/日本語 dir/nihon.md":     "# cjk\n",
		"docs/deep/book.md":        "# the docs tree\nline two\nline three\n",
		"dir with space/spaced.md": "spaced text\n",
		"empty.txt":                "",
		"assets/logo.bin":          "PNG\x00\x01\x02payload",
		"日本語/cjk.md":               "cjk root dir\n",
		// A 40-line filler doc makes the goto shot actually scroll.
		"scroll.log": strings.Join(func() []string {
			lines := make([]string, 40)
			for i := range lines {
				lines[i] = fmt.Sprintf("filler line %d keeps the reader scrolling", i+1)
			}
			return lines
		}(), "\n") + "\n",
		// The highlight fixture fires every syntax voice the theme has.
		"src/highlight.go": "package highlight\n\nimport \"fmt\"\n\n// scoreBallot weighs one ballot per voice over the lines.\nfunc scoreBallot(weights []float64, limit int) string {\n\ttotal := 0.0\n\tlabel := \"the playful drawer\"\n\tfor i := 0; i < limit; i++ {\n\t\ttotal += weights[i] * 3.14\n\t}\n\t// the tail comment, after the loop\n\treturn fmt.Sprintf(\"low %.2f\", total)\n}\n",
	}
	for name, body := range files {
		if err := writeWorktreeFile(dir+"/"+name, body); err != nil {
			t.Fatal(err)
		}
	}
	// A 1200x800 raster exercises the image fit-to-pane scale.
	if err := writeWorktreeFile(dir+"/assets/logo.png", string(testPNG(t, 1200, 800))); err != nil {
		t.Fatal(err)
	}
	gitRun(t, dir, "add", "-A")
	gitRun(t, dir, "commit", "-q", "-m", "the files fixture")
	big := strings.Repeat("over the reader's cap line\n", int(git.MaxReaderBytes)/27+2)
	if err := os.WriteFile(dir+"/big.log", []byte(big), 0o644); err != nil {
		t.Fatal(err)
	}
	gitRun(t, dir, "add", "-A")
	gitRun(t, dir, "commit", "-q", "-m", "the over-cap one")
	// The change-bar fixture adds a dirty worktree line over the committed
	// blob.
	if err := writeWorktreeFile(dir+"/src/highlight.go",
		files["src/highlight.go"]+"// a dirty line, only in the worktree\n"); err != nil {
		t.Fatal(err)
	}
	return dir
}

// filesZetaSparseRepo exercises a zeta repository carrying a sparse
// checkout config. The Files view now walks the worktree, where sparse
// directories are physically absent, so the shot shows the plain tree.
func filesZetaSparseRepo(t *testing.T) string {
	t.Helper()
	t.Setenv(zeta.ENV_ZETA_AUTHOR_NAME, "Tester")
	t.Setenv(zeta.ENV_ZETA_AUTHOR_EMAIL, "tes***@example.com")
	dir := newTestRepo(t)
	commitFilesFixture(t, dir, func(msg string) { commitFilesZeta(t, dir, msg) })
	appendZetaSparse(t, dir, []string{"src", "docs"})
	return dir
}

// unbornGitRepo makes a git repository whose HEAD never lands.
func unbornGitRepo(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	gitRun(t, dir, "init", "-q", "--initial-branch=main")
	gitRun(t, dir, "config", "user.name", "Charlie")
	gitRun(t, dir, "config", "user.email", "cha***@example.com")
	return dir
}

// fileHistZetaEmptyRepo was retired; the empty shot binds a path no
// commit touched.

// fileHistDumpRepo adds 201 tally.log commits to fill the lane's row
// cap.
func fileHistDumpRepo(t *testing.T) string {
	t.Helper()
	dir := filesDumpRepo(t)
	for i := 1; i <= 201; i++ {
		if err := os.WriteFile(dir+"/tally.log", fmt.Appendf(nil, "tally line %d keeps the lane walking\n", i), 0o644); err != nil {
			t.Fatal(err)
		}
		gitRun(t, dir, "add", "tally.log")
		gitRun(t, dir, "commit", "-q", "-m", fmt.Sprintf("tally %d", i))
	}
	return dir
}
