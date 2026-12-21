package serow

import (
	"context"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/antgroup/hugescm/internal/serow/git"
	"github.com/antgroup/hugescm/pkg/zeta"
)

// ---- the zeta side ----

func TestDiagnosticZetaUnborn(t *testing.T) {
	t.Setenv(zeta.ENV_ZETA_AUTHOR_NAME, "Tester")
	t.Setenv(zeta.ENV_ZETA_AUTHOR_EMAIL, "tes***@example.com")
	b, err := git.OpenZetaBackend(newTestRepo(t))
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	defer b.Close()
	rep, err := b.Diagnostics(context.Background())
	if err != nil {
		t.Fatalf("diagnostics: %v", err)
	}
	diagnosticsReportShape(t, rep, "zeta")
	if c := diagnosticsCheckOf(t, rep, git.DiagnosticLargeBlobs); c.Status != git.DiagnosticOK {
		t.Fatalf("unborn largeblobs = %+v, want clean", c)
	}
	if c := diagnosticsCheckOf(t, rep, git.DiagnosticRemote); c.Status != git.DiagnosticInfo {
		t.Fatalf("unborn remote = %+v, want the no-remote info", c)
	}
	if c := diagnosticsCheckOf(t, rep, git.DiagnosticResidue); c.Status != git.DiagnosticOK {
		t.Fatalf("unborn residue = %+v", c)
	}
	// An unborn HEAD leaves Summary nil without a panic.
	if rep.Summary != nil {
		t.Fatalf("unborn zeta summary = %+v, want nil", rep.Summary)
	}
}

func TestDiagnosticZetaLargeBlobs(t *testing.T) {
	t.Setenv(zeta.ENV_ZETA_AUTHOR_NAME, "Tester")
	t.Setenv(zeta.ENV_ZETA_AUTHOR_EMAIL, "tes***@example.com")
	b, err := git.OpenZetaBackend(newTestRepo(t))
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	defer b.Close()
	if err := osWriteFile(b.Root(), filepath.Join("assets", "video.bin"), strings.Repeat("0", 6<<20)); err != nil {
		t.Fatal(err)
	}
	if err := b.Stage(context.Background(), "assets/video.bin"); err != nil {
		t.Fatalf("stage: %v", err)
	}
	if err := b.CommitAll(context.Background(), "big asset"); err != nil {
		t.Fatalf("commit: %v", err)
	}
	rep, err := b.Diagnostics(context.Background())
	if err != nil {
		t.Fatalf("diagnostics: %v", err)
	}
	diagnosticsReportShape(t, rep, "zeta")
	c := diagnosticsCheckOf(t, rep, git.DiagnosticLargeBlobs)
	if c.Status == git.DiagnosticOK || len(c.Findings) == 0 {
		t.Fatalf("largeblobs stayed clean on a 6MB file: %+v", c)
	}
	joined := ""
	sawAdvice := false
	for _, f := range c.Findings {
		joined += f.Title + "\n" + f.Detail + "\n"
		if strings.Contains(f.Advice, "Fragments") {
			sawAdvice = true
		}
	}
	if !strings.Contains(joined, "video.bin") {
		t.Fatalf("finding missed the path: %s", joined)
	}
	if !strings.Contains(joined, "（HEAD）") {
		t.Fatalf("zeta detail lost the HEAD marker: %s", joined)
	}
	if !sawAdvice {
		t.Fatalf("advice did not speak Fragments: %+v", c.Findings)
	}
}

func TestDiagnosticZetaResidue(t *testing.T) {
	t.Setenv(zeta.ENV_ZETA_AUTHOR_NAME, "Tester")
	t.Setenv(zeta.ENV_ZETA_AUTHOR_EMAIL, "tes***@example.com")
	b, err := git.OpenZetaBackend(newTestRepo(t))
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	defer b.Close()
	if err := osWriteFile(b.Root(), "z.txt", "z\n"); err != nil {
		t.Fatal(err)
	}
	if err := b.Stage(context.Background(), "z.txt"); err != nil {
		t.Fatalf("stage: %v", err)
	}
	if err := b.CommitAll(context.Background(), "seed"); err != nil {
		t.Fatalf("commit: %v", err)
	}
	root := b.Repo().ODB().Root()
	relic := filepath.Join(root, zeta.REBASE_MD)
	if err := os.WriteFile(relic, []byte("fixture\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	c := func() git.DiagnosticCheck {
		t.Helper()
		rep, err := b.Diagnostics(context.Background())
		if err != nil {
			t.Fatalf("diagnostics: %v", err)
		}
		return diagnosticsCheckOf(t, rep, git.DiagnosticResidue)
	}
	zres := c()
	if zres.Status != git.DiagnosticWarn || !strings.Contains(zres.Findings[0].Title, "rebase") {
		t.Fatalf("REBASE-MD residue = %+v", zres)
	}
	// zeta offers no abort affordance.
	if zres.Findings[0].Action != nil {
		t.Fatalf("zeta residue finding must carry no abort affordance: %+v", zres.Findings[0])
	}
	if err := os.Remove(relic); err != nil {
		t.Fatal(err)
	}

	// The merge marker sits at the odb root with a resolvable hash.
	head, err := b.TreeHead(context.Background())
	if err != nil {
		t.Fatalf("tree head: %v", err)
	}
	mergeHead := filepath.Join(root, "MERGE_HEAD")
	if err := os.WriteFile(mergeHead, []byte(head+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if got := c(); got.Status != git.DiagnosticWarn || !strings.Contains(got.Findings[0].Title, "merge") {
		t.Fatalf("MERGE_HEAD residue = %+v", got)
	}
	if err := os.Remove(mergeHead); err != nil {
		t.Fatal(err)
	}
	if got := c(); got.Status != git.DiagnosticOK {
		t.Fatalf("residue stayed dirty after cleanup: %+v", got)
	}
}

func TestDiagnosticZetaIgnoredirs(t *testing.T) {
	t.Setenv(zeta.ENV_ZETA_AUTHOR_NAME, "Tester")
	t.Setenv(zeta.ENV_ZETA_AUTHOR_EMAIL, "tes***@example.com")
	b, err := git.OpenZetaBackend(newTestRepo(t))
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	defer b.Close()
	if err := os.MkdirAll(filepath.Join(b.Root(), "junk"), 0o755); err != nil {
		t.Fatal(err)
	}
	for i := range 21 {
		if err := osWriteFile(b.Root(), filepath.Join("junk", "u"+strconv.Itoa(i)+".txt"), "x\n"); err != nil {
			t.Fatal(err)
		}
	}
	rep, err := b.Diagnostics(context.Background())
	if err != nil {
		t.Fatalf("diagnostics: %v", err)
	}
	c := diagnosticsCheckOf(t, rep, git.DiagnosticIgnoreDirs)
	if c.Status != git.DiagnosticInfo || !strings.Contains(c.Findings[0].Detail, "junk/ · 21 files") {
		t.Fatalf("zeta ignoredirs = %+v", c)
	}
}

// TestDiagnosticZetaSummary fills the map row and both du halves.
func TestDiagnosticZetaSummary(t *testing.T) {
	t.Setenv(zeta.ENV_ZETA_AUTHOR_NAME, "Tester")
	t.Setenv(zeta.ENV_ZETA_AUTHOR_EMAIL, "tes***@example.com")
	b, err := git.OpenZetaBackend(newTestRepo(t))
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	defer b.Close()
	if err := osWriteFile(b.Root(), filepath.Join("assets", "video.bin"), strings.Repeat("0", 6<<20)); err != nil {
		t.Fatal(err)
	}
	if err := b.Stage(context.Background(), "assets/video.bin"); err != nil {
		t.Fatalf("stage: %v", err)
	}
	if err := b.CommitAll(context.Background(), "big asset"); err != nil {
		t.Fatalf("commit: %v", err)
	}
	rep, err := b.Diagnostics(context.Background())
	if err != nil {
		t.Fatalf("diagnostics: %v", err)
	}
	if rep.Summary == nil {
		t.Fatal("zeta summary stayed nil on a committed fixture")
	}
	s := rep.Summary
	if s.StoreBytes <= 0 {
		t.Fatalf("StoreBytes = %d, want the .zeta du", s.StoreBytes)
	}
	if s.WorktreeBytes <= 0 {
		t.Fatalf("WorktreeBytes = %d, want the worktree du", s.WorktreeBytes)
	}
	if len(s.Blobs) != 1 || s.Blobs[0].Path != "assets/video.bin" || s.Blobs[0].Size != 6<<20 {
		t.Fatalf("Summary.Blobs = %+v, want the HEAD snapshot's 6MB blob", s.Blobs)
	}
}

// TestDiagnosticZetaIgnoreVerb checks zeta reads the same .gitignore.
func TestDiagnosticZetaIgnoreVerb(t *testing.T) {
	t.Setenv(zeta.ENV_ZETA_AUTHOR_NAME, "Tester")
	t.Setenv(zeta.ENV_ZETA_AUTHOR_EMAIL, "tes***@example.com")
	b, err := git.OpenZetaBackend(newTestRepo(t))
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	defer b.Close()
	if err := os.MkdirAll(filepath.Join(b.Root(), "junk"), 0o755); err != nil {
		t.Fatal(err)
	}
	for i := range 21 {
		if err := osWriteFile(b.Root(), filepath.Join("junk", "u"+strconv.Itoa(i)+".txt"), "x\n"); err != nil {
			t.Fatal(err)
		}
	}
	if err := b.DiagnosticIgnore(context.Background(), []string{"junk"}); err != nil {
		t.Fatalf("diagnostics ignore: %v", err)
	}
	if got := diagnosticsGitIgnoreFile(t, b.Root()); string(got) != "junk/\n" {
		t.Fatalf(".gitignore = %q", got)
	}
	if err := b.DiagnosticIgnore(context.Background(), []string{"junk"}); err != nil {
		t.Fatalf("repeat diagnostics ignore: %v", err)
	}
	if got := diagnosticsGitIgnoreFile(t, b.Root()); string(got) != "junk/\n" {
		t.Fatalf("repeat call changed .gitignore: %q", got)
	}
	rep, err := b.Diagnostics(context.Background())
	if err != nil {
		t.Fatalf("diagnostics: %v", err)
	}
	if c := diagnosticsCheckOf(t, rep, git.DiagnosticIgnoreDirs); c.Status != git.DiagnosticOK {
		t.Fatalf("zeta ignoredirs stayed dirty after the verb: %+v", c)
	}
}

// TestDiagnosticZetaGC runs the zeta gc verb without error.
func TestDiagnosticZetaGC(t *testing.T) {
	t.Setenv(zeta.ENV_ZETA_AUTHOR_NAME, "Tester")
	t.Setenv(zeta.ENV_ZETA_AUTHOR_EMAIL, "tes***@example.com")
	b, err := git.OpenZetaBackend(newTestRepo(t))
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	defer b.Close()
	if err := osWriteFile(b.Root(), "seed.txt", "seed\n"); err != nil {
		t.Fatal(err)
	}
	if err := b.Stage(context.Background(), "seed.txt"); err != nil {
		t.Fatalf("stage: %v", err)
	}
	if err := b.CommitAll(context.Background(), "seed"); err != nil {
		t.Fatalf("commit: %v", err)
	}
	if err := b.DiagnosticGC(context.Background()); err != nil {
		t.Fatalf("diagnostics gc: %v", err)
	}
}

// TestDiagnosticZetaFetchErrorPath pins the no-remote error; success has no
// file:// fixture.
func TestDiagnosticZetaFetchErrorPath(t *testing.T) {
	t.Setenv(zeta.ENV_ZETA_AUTHOR_NAME, "Tester")
	t.Setenv(zeta.ENV_ZETA_AUTHOR_EMAIL, "tes***@example.com")
	b, err := git.OpenZetaBackend(newTestRepo(t))
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	defer b.Close()
	if err := osWriteFile(b.Root(), "z.txt", "z\n"); err != nil {
		t.Fatal(err)
	}
	if err := b.Stage(context.Background(), "z.txt"); err != nil {
		t.Fatalf("stage: %v", err)
	}
	if err := b.CommitAll(context.Background(), "seed"); err != nil {
		t.Fatalf("commit: %v", err)
	}
	if err := b.DiagnosticFetch(context.Background()); err == nil {
		t.Fatal("zeta fetch without a remote must error")
	}
}

// TestDiagnosticZetaMapObjects aggregates the HEAD-snapshot object set.
func TestDiagnosticZetaMapObjects(t *testing.T) {
	t.Setenv(zeta.ENV_ZETA_AUTHOR_NAME, "Tester")
	t.Setenv(zeta.ENV_ZETA_AUTHOR_EMAIL, "tes***@example.com")
	b, err := git.OpenZetaBackend(newTestRepo(t))
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	defer b.Close()
	if err := osWriteFile(b.Root(), "assets/video.bin", strings.Repeat("0", 6<<20)); err != nil {
		t.Fatal(err)
	}
	for name, body := range map[string]string{"docs/a.txt": "aaa", "docs/b.txt": "bbbbb", "docs/c.txt": "ccccccc"} {
		if err := osWriteFile(b.Root(), name, body); err != nil {
			t.Fatal(err)
		}
	}
	for _, p := range []string{"assets/video.bin", "docs/a.txt", "docs/b.txt", "docs/c.txt"} {
		if err := b.Stage(context.Background(), p); err != nil {
			t.Fatalf("stage %s: %v", p, err)
		}
	}
	if err := b.CommitAll(context.Background(), "objects fixture"); err != nil {
		t.Fatalf("commit: %v", err)
	}

	rep, err := b.Diagnostics(context.Background())
	if err != nil {
		t.Fatalf("diagnostics: %v", err)
	}
	if rep.Map == nil {
		t.Fatal("zeta Diagnostic lost rep.Map on a committed fixture")
	}
	if want := int64(6<<20) + 3 + 5 + 7; rep.Map.Bytes != want {
		t.Fatalf("zeta map Bytes = %d, want the HEAD snapshot's object bytes %d", rep.Map.Bytes, want)
	}
	diagnosticsMapAssertBytes(t, rep.Map)
	if docs := diagnosticsMapChildOf(t, rep.Map, "docs"); docs.Bytes != 15 || len(docs.Files) != 3 {
		t.Fatalf("docs dir = %+v, want 15 bytes over three small-file rows", docs)
	}

	// Findings keep their ≥5MB diet downstream of the full-row scan.
	c := diagnosticsCheckOf(t, rep, git.DiagnosticLargeBlobs)
	if c.Status == git.DiagnosticOK || len(c.Findings) == 0 {
		t.Fatalf("largeblobs stayed clean on a 6MB HEAD blob: %+v", c)
	}
	joined := ""
	for _, f := range c.Findings {
		joined += f.Title + "\n" + f.Detail + "\n"
	}
	if !strings.Contains(joined, "1 file exceeds") {
		t.Fatalf("largeblobs counted the small pile as ≥5MB: %s", joined)
	}
}
