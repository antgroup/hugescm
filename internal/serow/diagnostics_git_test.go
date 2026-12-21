package serow

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/antgroup/hugescm/internal/serow/git"
	"github.com/antgroup/hugescm/modules/git/stats"
)

// ---- largeblobs ----

func TestDiagnosticGitLargeBlobs(t *testing.T) {
	diagnosticsHasGit(t)
	dir := scratchGitRepo(t, diagnosticsSeed)
	if err := osWriteFile(dir, "assets"+string(os.PathSeparator)+"video.bin", strings.Repeat("0", 6<<20)); err != nil {
		t.Fatalf("write big file: %v", err)
	}
	gitRun(t, dir, "add", ".")
	gitRun(t, dir, "commit", "-q", "-m", "huge asset")
	rep := diagnosticsRunGit(t, dir)
	diagnosticsReportShape(t, rep, "git")
	c := diagnosticsCheckOf(t, rep, git.DiagnosticLargeBlobs)
	if c.Status == git.DiagnosticOK || len(c.Findings) == 0 {
		t.Fatalf("largeblobs stayed clean on a 6MB committed file: %+v", c)
	}
	joined := ""
	sawAdvice := false
	for _, f := range c.Findings {
		joined += f.Title + "\n" + f.Detail + "\n"
		if strings.Contains(f.Advice, "Git LFS") {
			sawAdvice = true
		}
	}
	if !strings.Contains(joined, "video.bin") {
		t.Fatalf("finding missed the path: %s", joined)
	}
	if !sawAdvice {
		t.Fatalf("advice did not speak LFS: %+v", c.Findings)
	}
}

// TestDiagnosticGitLargeTop pins the Top-10 cut and the roll-up count.
func TestDiagnosticGitLargeTop(t *testing.T) {
	rows := make([]git.DiagnosticBlob, 0, 11)
	for i := range 11 {
		rows = append(rows, git.DiagnosticBlob{Path: fmt.Sprintf("dir/f%02d.bin", i), Size: int64(6<<20 + i)})
	}
	findings := git.DiagnosticLargeFindings(rows, "", "advice")
	if len(findings) != 1 || findings[0].Severity != git.DiagnosticInfo {
		t.Fatalf("findings = %+v, want one info", findings)
	}
	if !strings.HasPrefix(findings[0].Title, "11 files exceed") {
		t.Fatalf("title = %q", findings[0].Title)
	}
	if got := strings.Count(findings[0].Detail, "dir/f"); got != 10 {
		t.Fatalf("detail lists %d rows, want the top ten only", got)
	}
	if !strings.Contains(findings[0].Detail, "1 more not listed") {
		t.Fatalf("detail lacks the truncation line: %s", findings[0].Detail)
	}
}

// TestDiagnosticGitLargeWarn pins the ≥100MB warn plus the ≥5MB tally.
func TestDiagnosticGitLargeWarn(t *testing.T) {
	rows := []git.DiagnosticBlob{
		{Path: "huge.iso", Size: 120 << 20},
		{Path: "mid.bin", Size: 6 << 20},
	}
	findings := git.DiagnosticLargeFindings(rows, "", "advice")
	if len(findings) != 2 || findings[0].Severity != git.DiagnosticWarn {
		t.Fatalf("findings = %+v", findings)
	}
	if !strings.Contains(findings[0].Detail, "huge.iso") {
		t.Fatalf("warn detail lost the file: %+v", findings[0])
	}
}

// ---- bloat ----

// TestDiagnosticGitBloatLoose drives the loose-object count branch.
func TestDiagnosticGitBloatLoose(t *testing.T) {
	diagnosticsHasGit(t)
	dir := scratchGitRepo(t, diagnosticsSeed)
	objs := filepath.Join(dir, ".git", "objects")
	for i := range 10001 {
		shard := filepath.Join(objs, fmt.Sprintf("%02x", i%256))
		if err := os.MkdirAll(shard, 0o755); err != nil {
			t.Fatalf("mkdir shard: %v", err)
		}
		// The stub name is valid hex; the bloat check only counts entries.
		name := fmt.Sprintf("%039x", i) + "f"
		if err := os.WriteFile(filepath.Join(shard, name), garbageStub, 0o644); err != nil {
			t.Fatalf("write object stub: %v", err)
		}
	}
	rep := diagnosticsRunGit(t, dir)
	c := diagnosticsCheckOf(t, rep, git.DiagnosticBloat)
	if c.Status != git.DiagnosticWarn {
		t.Fatalf("bloat = %v, want warn at 10001 loose objects: %+v", c.Status, c.Findings)
	}
	if !strings.Contains(c.Findings[0].Detail, "loose objects") {
		t.Fatalf("detail lost the loose tally: %+v", c.Findings[0])
	}
	if c.Findings[0].Action == nil || c.Findings[0].Action.Kind != git.DiagnosticActionGC {
		t.Fatalf("bloat finding lacks the gc affordance: %+v", c.Findings[0])
	}
}

// ---- residue ----

func TestDiagnosticGitResidue(t *testing.T) {
	diagnosticsHasGit(t)
	dir := scratchGitRepo(t, diagnosticsSeed)
	gitDir := gitRun(t, dir, "rev-parse", "--absolute-git-dir")
	probe := func(relic string, isDir bool, voice string) {
		t.Helper()
		p := filepath.Join(gitDir, relic)
		if isDir {
			if err := os.MkdirAll(p, 0o755); err != nil {
				t.Fatalf("mkdir %s: %v", p, err)
			}
		} else if err := os.WriteFile(p, []byte("diagnostics residue fixture\n"), 0o644); err != nil {
			t.Fatalf("write %s: %v", p, err)
		}
		defer func() {
			if err := os.RemoveAll(p); err != nil {
				t.Fatalf("remove %s: %v", p, err)
			}
		}()
		c := diagnosticsCheckOf(t, diagnosticsRunGit(t, dir), git.DiagnosticResidue)
		if c.Status != git.DiagnosticWarn || !strings.Contains(c.Findings[0].Title, voice) {
			t.Fatalf("residue after creating %s = %+v, want warn naming %q", relic, c, voice)
		}
		if c.Findings[0].Action == nil || c.Findings[0].Action.Kind != git.DiagnosticActionAbort {
			t.Fatalf("residue finding lacks the abort affordance: %+v", c.Findings[0])
		}
	}
	probe("MERGE_HEAD", false, "merge")
	probe("rebase-merge", true, "rebase")
	probe("rebase-apply", true, "am")
	probe("sequencer", true, "cherry-pick")
	probe("BISECT_LOG", false, "bisect")

	// All clear again: the same worktree answers ok now.
	if c := diagnosticsCheckOf(t, diagnosticsRunGit(t, dir), git.DiagnosticResidue); c.Status != git.DiagnosticOK {
		t.Fatalf("residue stayed dirty after cleanup: %+v", c)
	}
}

// ---- ignoredirs ----

func TestDiagnosticGitIgnoredirs(t *testing.T) {
	diagnosticsHasGit(t)
	dir := scratchGitRepo(t, diagnosticsSeed)
	if err := os.MkdirAll(filepath.Join(dir, "junk"), 0o755); err != nil {
		t.Fatal(err)
	}
	for i := range 21 {
		if err := osWriteFile(dir, filepath.Join("junk", "f"+strconv.Itoa(i)+".txt"), "x\n"); err != nil {
			t.Fatal(err)
		}
	}
	rep := diagnosticsRunGit(t, dir)
	c := diagnosticsCheckOf(t, rep, git.DiagnosticIgnoreDirs)
	if c.Status != git.DiagnosticInfo || len(c.Findings) != 1 {
		t.Fatalf("ignoredirs = %+v, want one info finding", c)
	}
	if !strings.Contains(c.Findings[0].Detail, "junk/ · 21 files") {
		t.Fatalf("detail lost the crowd: %+v", c.Findings[0])
	}
	if c.Findings[0].Action == nil || c.Findings[0].Action.Kind != git.DiagnosticActionIgnore ||
		c.Findings[0].Action.Target != "junk" {
		t.Fatalf("ignoredirs finding lacks the ignore affordance: %+v", c.Findings[0])
	}
}

// ---- ident ----

func TestDiagnosticGitIdentClean(t *testing.T) {
	diagnosticsHasGit(t)
	// The host's git identity decides the clean voice; the missing half is
	// pinned below.
	rep := diagnosticsRunGit(t, scratchGitRepo(t, diagnosticsSeed))
	c := diagnosticsCheckOf(t, rep, git.DiagnosticIdent)
	if c.Status == git.DiagnosticWarn {
		t.Fatalf("ident on a configured repo answered warn: %+v", c.Findings)
	}
}

// ---- remote ----

func TestDiagnosticGitRemoteNoRemote(t *testing.T) {
	diagnosticsHasGit(t)
	rep := diagnosticsRunGit(t, scratchGitRepo(t, diagnosticsSeed))
	c := diagnosticsCheckOf(t, rep, git.DiagnosticRemote)
	if c.Status != git.DiagnosticInfo || !strings.Contains(c.Findings[0].Title, "No remote configured") {
		t.Fatalf("remote = %+v, want the no-remote info", c)
	}
}

// TestDiagnosticGitRemoteLifecycle walks absent, untouched, synced and
// drifting.
func TestDiagnosticGitRemoteLifecycle(t *testing.T) {
	diagnosticsHasGit(t)
	dir := t.TempDir()
	origin := filepath.Join(t.TempDir(), "origin.git")
	gitRun(t, dir, "init", "-q", "--bare", origin)
	gitRun(t, dir, "init", "-q", "--initial-branch=main")
	gitRun(t, dir, "config", "user.name", "Tester")
	gitRun(t, dir, "config", "user.email", "tes***@example.com")
	if err := osWriteFile(dir, "l.txt", "l\n"); err != nil {
		t.Fatal(err)
	}
	gitRun(t, dir, "add", ".")
	gitRun(t, dir, "commit", "-q", "-m", "initial")
	gitRun(t, dir, "remote", "add", "origin", origin)

	c := diagnosticsCheckOf(t, diagnosticsRunGit(t, dir), git.DiagnosticRemote)
	if c.Status != git.DiagnosticInfo || !strings.Contains(c.Findings[0].Title, "Never fetched") {
		t.Fatalf("never-fetched = %+v", c)
	}
	if c.Findings[0].Action == nil || c.Findings[0].Action.Kind != git.DiagnosticActionFetch {
		t.Fatalf("never-fetched finding lacks the fetch affordance: %+v", c.Findings[0])
	}

	gitRun(t, dir, "push", "-q", "-u", "origin", "main")
	gitRun(t, dir, "fetch", "origin")
	if c := diagnosticsCheckOf(t, diagnosticsRunGit(t, dir), git.DiagnosticRemote); c.Status != git.DiagnosticOK {
		t.Fatalf("in-sync remote = %+v, want clean", c)
	}

	for i := range 51 {
		gitRun(t, dir, "commit", "-q", "--allow-empty", "-m", "drift "+strconv.Itoa(i))
	}
	c = diagnosticsCheckOf(t, diagnosticsRunGit(t, dir), git.DiagnosticRemote)
	if c.Status != git.DiagnosticWarn {
		t.Fatalf("51-ahead remote = %+v, want warn", c)
	}
	if !strings.Contains(c.Findings[0].Title+"\n"+c.Findings[0].Detail, "51") {
		t.Fatalf("finding lost the count: %+v", c.Findings[0])
	}
	if c.Findings[0].Action == nil || c.Findings[0].Action.Kind != git.DiagnosticActionFetch {
		t.Fatalf("drift finding lacks the fetch affordance: %+v", c.Findings[0])
	}
}

func TestDiagnosticGitLFS(t *testing.T) {
	diagnosticsHasGit(t)
	dir := scratchGitRepo(t, diagnosticsSeed)
	lfsCheck := func() git.DiagnosticCheck {
		t.Helper()
		return diagnosticsCheckOf(t, diagnosticsRunGit(t, dir), git.DiagnosticLFS)
	}
	write := func(body string) {
		t.Helper()
		if err := osWriteFile(dir, ".gitattributes", body); err != nil {
			t.Fatal(err)
		}
	}

	// No declaration: the check stays silent for this repo.
	if c := lfsCheck(); c.Status != git.DiagnosticOK || len(c.Findings) != 0 {
		t.Fatalf("lfs on a non-declared repo = %+v", c)
	}

	// R1: the takeover pattern.
	diagnosticsPinLFS(t, true)
	write("* filter=lfs diff=lfs merge=lfs -text\n")
	if c := lfsCheck(); c.Status != git.DiagnosticWarn || !strings.Contains(c.Findings[0].Title, "*") {
		t.Fatalf("R1 = %+v", c)
	}

	// Declared with nothing tracked matching.
	write("*.psd filter=lfs\n")
	if c := lfsCheck(); c.Status != git.DiagnosticInfo || !strings.Contains(c.Findings[0].Title, "no tracked file matches") {
		t.Fatalf("R4 = %+v", c)
	}

	// Converged: one hit, usable binary, nothing small — silence.
	write("assets/*.psd filter=lfs\n")
	if err := osWriteFile(dir, filepath.Join("assets", "hero.psd"), strings.Repeat("#", 9<<20)); err != nil {
		t.Fatal(err)
	}
	gitRun(t, dir, "add", ".")
	gitRun(t, dir, "commit", "-q", "-m", "psd asset")
	if c := lfsCheck(); c.Status != git.DiagnosticOK || len(c.Findings) != 0 {
		t.Fatalf("converged lfs = %+v", c)
	}

	// The share voice: at least half of ten-plus hits are small blobs.
	write("small/* filter=lfs\n")
	if err := os.MkdirAll(filepath.Join(dir, "small"), 0o755); err != nil {
		t.Fatal(err)
	}
	for i := range 12 {
		if err := osWriteFile(dir, filepath.Join("small", "f"+strconv.Itoa(i)+".dat"), "tiny\n"); err != nil {
			t.Fatal(err)
		}
	}
	gitRun(t, dir, "add", ".")
	gitRun(t, dir, "commit", "-q", "-m", "small fleet")
	if c := lfsCheck(); c.Status != git.DiagnosticWarn || !strings.Contains(c.Findings[0].Title, "Over half") {
		t.Fatalf("R2 share = %+v", c)
	}

	// R3: the seam's own voice — declared with hits, binary unusable.
	diagnosticsPinLFS(t, false)
	if c := lfsCheck(); c.Status != git.DiagnosticWarn || !strings.Contains(c.Findings[0].Title, "git lfs is unavailable") {
		t.Fatalf("R3 = %+v", c)
	}
}

// ---- the summary face ----

// TestDiagnosticGitSummary fills the ring halves from distinct sources.
func TestDiagnosticGitSummary(t *testing.T) {
	diagnosticsHasGit(t)
	dir := scratchGitRepo(t, diagnosticsSeed)
	if err := osWriteFile(dir, filepath.Join("assets", "video.bin"), strings.Repeat("0", 6<<20)); err != nil {
		t.Fatalf("write big tracked file: %v", err)
	}
	if err := osWriteFile(dir, "big.bin", strings.Repeat("1", 2<<20)); err != nil {
		t.Fatalf("write big worktree file: %v", err)
	}
	// The store-side ballast: an ordinary file nobody in git reads.
	stub := filepath.Join(dir, ".git", "diagnostics-du-stub.bin")
	if err := os.WriteFile(stub, make([]byte, 16<<20), 0o644); err != nil {
		t.Fatalf("write .git stub: %v", err)
	}
	gitRun(t, dir, "add", ".")
	gitRun(t, dir, "commit", "-q", "-m", "asset")

	rep := diagnosticsRunGit(t, dir)
	if rep.Summary == nil {
		t.Fatal("git summary stayed nil on a committed fixture")
	}
	s := rep.Summary
	if s.StoreBytes <= 0 {
		t.Fatalf("StoreBytes = %d, want the .git du", s.StoreBytes)
	}
	if s.WorktreeBytes <= 0 {
		t.Fatalf("WorktreeBytes = %d, want the worktree du", s.WorktreeBytes)
	}
	// The store stub only tips StoreBytes if the worktree walk skipped
	// .git.
	if s.WorktreeBytes >= s.StoreBytes {
		t.Fatalf("WorktreeBytes %d >= StoreBytes %d — the walk did not exclude .git", s.WorktreeBytes, s.StoreBytes)
	}
	// The worktree payload is exactly seed.txt, big.bin and video.bin.
	if want := int64(len(diagnosticsSeed["seed.txt"])) + 2<<20 + 6<<20; s.WorktreeBytes != want {
		t.Fatalf("WorktreeBytes = %d, want exactly the fixture payload %d", s.WorktreeBytes, want)
	}
	// Blobs mirrors the largeblobs scan's row set.
	if len(s.Blobs) != 1 || s.Blobs[0].Path != "assets/video.bin" || s.Blobs[0].Size != 6<<20 {
		t.Fatalf("Summary.Blobs = %+v, want the committed 6MB blob", s.Blobs)
	}
}

// TestDiagnosticGitSummaryBlobsUntruncated keeps all eleven map rows while
// findings cut at ten.
func TestDiagnosticGitSummaryBlobsUntruncated(t *testing.T) {
	diagnosticsHasGit(t)
	dir := scratchGitRepo(t, diagnosticsSeed)
	for i := range 11 {
		// Distinct contents and oids keep one row per path.
		body := fmt.Sprintf("%d\n%s", i, strings.Repeat("0", 6<<20))
		if err := osWriteFile(dir, filepath.Join("big", fmt.Sprintf("f%02d.bin", i)), body); err != nil {
			t.Fatalf("write blob %d: %v", i, err)
		}
	}
	gitRun(t, dir, "add", ".")
	gitRun(t, dir, "commit", "-q", "-m", "eleven blobs")

	rep := diagnosticsRunGit(t, dir)
	if rep.Summary == nil {
		t.Fatal("git summary stayed nil on a committed fixture")
	}
	if len(rep.Summary.Blobs) != 11 {
		t.Fatalf("Summary.Blobs = %d rows, want the full untruncated 11 (§9.1 no Top10 truncation)", len(rep.Summary.Blobs))
	}
	seen := map[string]bool{}
	for _, b := range rep.Summary.Blobs {
		if b.Size < 5<<20 {
			t.Fatalf("blob %s below the threshold made the set: %+v", b.Path, b)
		}
		seen[b.Path] = true
	}
	for i := range 11 {
		if p := filepath.ToSlash(filepath.Join("big", fmt.Sprintf("f%02d.bin", i))); !seen[p] {
			t.Fatalf("blob %s missing from the untruncated set", p)
		}
	}
	// The findings voice stays truncated at ten, on the same data.
	c := diagnosticsCheckOf(t, rep, git.DiagnosticLargeBlobs)
	detail := ""
	for _, f := range c.Findings {
		detail += f.Detail + "\n"
	}
	if !strings.Contains(detail, "1 more not listed") {
		t.Fatalf("findings lost the Top-10 cut while the summary stayed full: %+v", c.Findings)
	}
}

// TestDiagnosticGitUnbornSummary checks the empty scan leaves Blobs nil.
func TestDiagnosticGitUnbornSummary(t *testing.T) {
	diagnosticsHasGit(t)
	dir := t.TempDir()
	gitRun(t, dir, "init", "-q", "--initial-branch=main")
	gitRun(t, dir, "config", "user.name", "Tester")
	gitRun(t, dir, "config", "user.email", "tes***@example.com")
	rep := diagnosticsRunGit(t, dir)
	if rep.Summary == nil {
		t.Fatal("unborn git summary = nil, want du-filled with Blobs nil")
	}
	if rep.Summary.Blobs != nil {
		t.Fatalf("unborn git Blobs = %+v, want nil (nothing committed, nothing to map)", rep.Summary.Blobs)
	}
}

// TestDiagnosticGitIgnoreVerb drives the ignore verb idempotently.
func TestDiagnosticGitIgnoreVerb(t *testing.T) {
	diagnosticsHasGit(t)
	dir := scratchGitRepo(t, diagnosticsSeed)
	if err := os.MkdirAll(filepath.Join(dir, "junk"), 0o755); err != nil {
		t.Fatal(err)
	}
	for i := range 21 {
		if err := osWriteFile(dir, filepath.Join("junk", "f"+strconv.Itoa(i)+".txt"), "x\n"); err != nil {
			t.Fatal(err)
		}
	}
	b := diagnosticsOpenGit(t, dir)
	c := diagnosticsCheckOf(t, diagnosticsRunGit(t, dir), git.DiagnosticIgnoreDirs)
	aff := c.Findings[0].Action
	if aff == nil || aff.Kind != git.DiagnosticActionIgnore || aff.Target != "junk" {
		t.Fatalf("finding affordance = %+v, want ignore/junk", aff)
	}

	// No .gitignore yet: the verb creates it with the single rule.
	if err := b.DiagnosticIgnore(context.Background(), []string{"junk"}); err != nil {
		t.Fatalf("diagnostics ignore: %v", err)
	}
	if got := diagnosticsGitIgnoreFile(t, dir); string(got) != "junk/\n" {
		t.Fatalf(".gitignore = %q, want exactly one appended rule", got)
	}

	// A repeat call leaves the file bytes unchanged.
	if err := b.DiagnosticIgnore(context.Background(), []string{"junk"}); err != nil {
		t.Fatalf("repeat diagnostics ignore: %v", err)
	}
	if got := diagnosticsGitIgnoreFile(t, dir); string(got) != "junk/\n" {
		t.Fatalf("repeat call changed .gitignore: %q", got)
	}

	// Pre-existing content survives and present rules are not re-appended.
	custom := "# tools\nbuild/"
	if err := osWriteFile(dir, ".gitignore", custom); err != nil {
		t.Fatal(err)
	}
	if err := b.DiagnosticIgnore(context.Background(), []string{"build"}); err != nil {
		t.Fatalf("ignore with custom content: %v", err)
	}
	if got := diagnosticsGitIgnoreFile(t, dir); string(got) != custom {
		t.Fatalf(".gitignore = %q, want the custom bytes untouched", got)
	}

	// A new dir appends after custom bytes with a splice newline.
	if err := b.DiagnosticIgnore(context.Background(), []string{"junk"}); err != nil {
		t.Fatalf("ignore after custom content: %v", err)
	}
	if got := diagnosticsGitIgnoreFile(t, dir); string(got) != custom+"\njunk/\n" {
		t.Fatalf(".gitignore = %q, want custom preserved + appended rule", got)
	}

	// Only bare top-level directory names pass validation.
	if err := b.DiagnosticIgnore(context.Background(), []string{"../escape"}); err == nil {
		t.Fatal("../escape must be refused")
	}
	if err := b.DiagnosticIgnore(context.Background(), []string{"a/b"}); err == nil {
		t.Fatal("a nested path must be refused")
	}
	if got := diagnosticsGitIgnoreFile(t, dir); string(got) != custom+"\njunk/\n" {
		t.Fatalf("refused input still wrote the file: %q", got)
	}

	// The rerun's ignore check reads the new clean state.
	if c := diagnosticsCheckOf(t, diagnosticsRunGit(t, dir), git.DiagnosticIgnoreDirs); c.Status != git.DiagnosticOK {
		t.Fatalf("ignoredirs stayed dirty after the verb: %+v", c)
	}
}

// TestDiagnosticGitGC runs gc over loose-object stubs without error.
func TestDiagnosticGitGC(t *testing.T) {
	diagnosticsHasGit(t)
	dir := scratchGitRepo(t, diagnosticsSeed)
	objs := filepath.Join(dir, ".git", "objects")
	for i := range 300 {
		shard := filepath.Join(objs, fmt.Sprintf("%02x", i%256))
		if err := os.MkdirAll(shard, 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(shard, fmt.Sprintf("%039x", i)+"f"), garbageStub, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	b := diagnosticsOpenGit(t, dir)
	if err := b.DiagnosticGC(context.Background()); err != nil {
		t.Fatalf("diagnostics gc: %v", err)
	}
	if remain, err := stats.LooseObjects(objs); err != nil || remain != 0 {
		t.Fatalf("loose objects after gc = %d, %v, want 0", remain, err)
	}
}

// TestDiagnosticGitAbort plants real in-progress states and aborts them.
func TestDiagnosticGitAbort(t *testing.T) {
	diagnosticsHasGit(t)

	// No state, no abort — the honest error, never a fake success.
	b := diagnosticsOpenGit(t, scratchGitRepo(t, diagnosticsSeed))
	if err := b.DiagnosticAbort(context.Background()); err == nil {
		t.Fatal("abort on a clean repo must error")
	}
	_ = b.Close()

	// The merge twin: MERGE_HEAD planted by git's own conflict.
	dir := diagnosticsInterrupted(t)
	b = diagnosticsOpenGit(t, dir)
	diagnosticsGitSoft(t, dir, "merge", "feat")
	gitDir := gitRun(t, dir, "rev-parse", "--absolute-git-dir")
	if _, err := os.Stat(filepath.Join(gitDir, "MERGE_HEAD")); err != nil {
		t.Fatalf("fixture failed to plant MERGE_HEAD: %v", err)
	}
	if err := b.DiagnosticAbort(context.Background()); err != nil {
		t.Fatalf("diagnostics abort merge: %v", err)
	}
	if _, err := os.Stat(filepath.Join(gitDir, "MERGE_HEAD")); !os.IsNotExist(err) {
		t.Fatalf("MERGE_HEAD survived the abort: %v", err)
	}
	if c := diagnosticsCheckOf(t, diagnosticsRunGit(t, dir), git.DiagnosticResidue); c.Status != git.DiagnosticOK {
		t.Fatalf("residue stayed dirty after abort: %+v", c)
	}
	_ = b.Close()

	// The rebase markers depend on which backend git uses.
	dir = diagnosticsInterrupted(t)
	b = diagnosticsOpenGit(t, dir)
	gitRun(t, dir, "checkout", "-q", "feat")
	diagnosticsGitSoft(t, dir, "rebase", "main")
	gitDir = gitRun(t, dir, "rev-parse", "--absolute-git-dir")
	_, mergeErr := os.Stat(filepath.Join(gitDir, "rebase-merge"))
	_, applyErr := os.Stat(filepath.Join(gitDir, "rebase-apply"))
	if mergeErr != nil && applyErr != nil {
		t.Fatalf("fixture failed to plant a rebase state: %v / %v", mergeErr, applyErr)
	}
	if err := b.DiagnosticAbort(context.Background()); err != nil {
		t.Fatalf("diagnostics abort rebase: %v", err)
	}
	if c := diagnosticsCheckOf(t, diagnosticsRunGit(t, dir), git.DiagnosticResidue); c.Status != git.DiagnosticOK {
		t.Fatalf("rebase residue stayed dirty after abort: %+v", c)
	}
	_ = b.Close()

	// The cherry-pick twin: CHERRY_PICK_HEAD from git's own conflict.
	dir = diagnosticsInterrupted(t)
	b = diagnosticsOpenGit(t, dir)
	diagnosticsGitSoft(t, dir, "cherry-pick", "feat")
	gitDir = gitRun(t, dir, "rev-parse", "--absolute-git-dir")
	if _, err := os.Stat(filepath.Join(gitDir, "CHERRY_PICK_HEAD")); err != nil {
		t.Fatalf("fixture failed to plant CHERRY_PICK_HEAD: %v", err)
	}
	if err := b.DiagnosticAbort(context.Background()); err != nil {
		t.Fatalf("diagnostics abort cherry-pick: %v", err)
	}
	if c := diagnosticsCheckOf(t, diagnosticsRunGit(t, dir), git.DiagnosticResidue); c.Status != git.DiagnosticOK {
		t.Fatalf("cherry-pick residue stayed dirty after abort: %+v", c)
	}
}

// TestDiagnosticGitAbortBisect covers the bisect marker.
func TestDiagnosticGitAbortBisect(t *testing.T) {
	diagnosticsHasGit(t)
	dir := scratchGitRepo(t, diagnosticsSeed)
	if err := osWriteFile(dir, "a.txt", "a\n"); err != nil {
		t.Fatal(err)
	}
	gitRun(t, dir, "add", "a.txt")
	gitRun(t, dir, "commit", "-qm", "second")
	b := diagnosticsOpenGit(t, dir)
	diagnosticsGitSoft(t, dir, "bisect", "start", "HEAD", "HEAD~1")
	gitDir := gitRun(t, dir, "rev-parse", "--absolute-git-dir")
	if _, err := os.Stat(filepath.Join(gitDir, "BISECT_LOG")); err != nil {
		t.Fatalf("fixture failed to plant BISECT_LOG: %v", err)
	}
	if err := b.DiagnosticAbort(context.Background()); err != nil {
		t.Fatalf("diagnostics abort bisect: %v", err)
	}
	if c := diagnosticsCheckOf(t, diagnosticsRunGit(t, dir), git.DiagnosticResidue); c.Status != git.DiagnosticOK {
		t.Fatalf("bisect residue stayed dirty after abort: %+v", c)
	}
	if !b.CanDiagnosticAbort() {
		t.Fatal("git backend must answer CanDiagnosticAbort true")
	}
}

// TestDiagnosticGitFetchLifecycle drives fetch over a local bare remote.
func TestDiagnosticGitFetchLifecycle(t *testing.T) {
	diagnosticsHasGit(t)
	dir := t.TempDir()
	origin := filepath.Join(t.TempDir(), "origin.git")
	gitRun(t, dir, "init", "-q", "--bare", origin)
	gitRun(t, dir, "init", "-q", "--initial-branch=main")
	gitRun(t, dir, "config", "user.name", "Tester")
	gitRun(t, dir, "config", "user.email", "tes***@example.com")
	if err := osWriteFile(dir, "l.txt", "l\n"); err != nil {
		t.Fatal(err)
	}
	gitRun(t, dir, "add", ".")
	gitRun(t, dir, "commit", "-q", "-m", "initial")
	gitRun(t, dir, "remote", "add", "origin", origin)
	// Push with -u first so the fetch verb is the finding under test.
	gitRun(t, dir, "push", "-q", "-u", "origin", "main")

	b := diagnosticsOpenGit(t, dir)
	c := diagnosticsCheckOf(t, diagnosticsRunGit(t, dir), git.DiagnosticRemote)
	if c.Findings[0].Action == nil || c.Findings[0].Action.Kind != git.DiagnosticActionFetch {
		t.Fatalf("never-fetched finding lacks the fetch affordance: %+v", c.Findings[0])
	}
	if err := b.DiagnosticFetch(context.Background()); err != nil {
		t.Fatalf("diagnostics fetch: %v", err)
	}
	common := gitRun(t, dir, "rev-parse", "--git-common-dir")
	if _, err := os.Stat(filepath.Join(dir, common, "FETCH_HEAD")); err != nil {
		t.Fatalf("FETCH_HEAD missing after fetch: %v", err)
	}
	if c := diagnosticsCheckOf(t, diagnosticsRunGit(t, dir), git.DiagnosticRemote); c.Status != git.DiagnosticOK {
		t.Fatalf("remote stayed dirty after fetch: %+v", c)
	}

	// A dead remote is an error, not a crash or a silent pass.
	gitRun(t, dir, "remote", "add", "broken", filepath.Join(t.TempDir(), "missing.git"))
	if err := b.DiagnosticFetch(context.Background()); err == nil {
		t.Fatal("fetch against a dead remote must error")
	}
}

// TestDiagnosticGitMapObjects checks the map carries the whole object set.
func TestDiagnosticGitMapObjects(t *testing.T) {
	diagnosticsHasGit(t)
	dir := scratchGitRepo(t, diagnosticsSeed) // seed.txt, 5 bytes, committed
	if err := osWriteFile(dir, "assets/video.bin", strings.Repeat("0", 6<<20)); err != nil {
		t.Fatal(err)
	}
	if err := osWriteFile(dir, "media/audio.bin", strings.Repeat("1", 7<<20)); err != nil {
		t.Fatal(err)
	}
	for name, body := range map[string]string{"docs/a.txt": "aaa", "docs/b.txt": "bbbbb", "docs/c.txt": "ccccccc"} {
		if err := osWriteFile(dir, name, body); err != nil {
			t.Fatal(err)
		}
	}
	gitRun(t, dir, "add", ".")
	gitRun(t, dir, "commit", "-q", "-m", "objects fixture")

	rep := diagnosticsRunGit(t, dir)
	wantTotal := int64(len(diagnosticsSeed["seed.txt"])) + 6<<20 + 7<<20 + 3 + 5 + 7
	if rep.Map == nil {
		t.Fatal("git Diagnostic lost rep.Map on a committed fixture")
	}
	if rep.Map.Bytes != wantTotal {
		t.Fatalf("git map Bytes = %d, want the full object history %d", rep.Map.Bytes, wantTotal)
	}
	diagnosticsMapAssertBytes(t, rep.Map)

	// Dirs carry whole-object aggregates, small files' dirs included.
	media := diagnosticsMapChildOf(t, rep.Map, "media")
	if media.Bytes != 7<<20 {
		t.Fatalf("media Bytes = %d, want 7MB", media.Bytes)
	}
	docs := diagnosticsMapChildOf(t, rep.Map, "docs")
	if docs.Bytes != 15 || len(docs.Files) != 3 {
		t.Fatalf("docs dir = %+v, want 15 bytes over three small-file rows", docs)
	}
	if f := diagnosticsMapFileOf(t, docs, "a.txt"); f.Size != 3 || f.Path != "docs/a.txt" {
		t.Fatalf("docs/a.txt = %+v", f)
	}

	// The ≥5MB findings set is unchanged by the full-row scan.
	c := diagnosticsCheckOf(t, rep, git.DiagnosticLargeBlobs)
	joined := ""
	for _, f := range c.Findings {
		joined += f.Title + "\n" + f.Detail + "\n"
	}
	if !strings.Contains(joined, "2 files") || !strings.Contains(joined, "video.bin") || !strings.Contains(joined, "audio.bin") {
		t.Fatalf("largeblobs findings lost the ≥5MB pair: %s", joined)
	}
	if c.Status != git.DiagnosticInfo {
		t.Fatalf("largeblobs = %v, want info", c.Status)
	}
	if len(rep.Summary.Blobs) != 2 {
		t.Fatalf("Summary.Blobs = %d rows, want the two ≥5MB objects only", len(rep.Summary.Blobs))
	}
}
