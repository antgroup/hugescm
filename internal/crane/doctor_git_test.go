package crane

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/antgroup/hugescm/internal/crane/git"
	"github.com/antgroup/hugescm/modules/git/stats"
)

// ---- largeblobs ----

func TestDoctorGitLargeBlobs(t *testing.T) {
	doctorHasGit(t)
	dir := scratchGitRepo(t, doctorSeed)
	if err := osWriteFile(dir, "assets"+string(os.PathSeparator)+"video.bin", strings.Repeat("0", 6<<20)); err != nil {
		t.Fatalf("write big file: %v", err)
	}
	gitRun(t, dir, "add", ".")
	gitRun(t, dir, "commit", "-q", "-m", "huge asset")
	rep := doctorRunGit(t, dir)
	doctorReportShape(t, rep, "git")
	c := doctorCheckOf(t, rep, git.DoctorLargeBlobs)
	if c.Status == git.DoctorOK || len(c.Findings) == 0 {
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

// TestDoctorGitLargeTop pins the Top-10 cut and the roll-up count.
func TestDoctorGitLargeTop(t *testing.T) {
	rows := make([]git.DoctorBlob, 0, 11)
	for i := range 11 {
		rows = append(rows, git.DoctorBlob{Path: fmt.Sprintf("dir/f%02d.bin", i), Size: int64(6<<20 + i)})
	}
	findings := git.DoctorLargeFindings(rows, "", "advice")
	if len(findings) != 1 || findings[0].Severity != git.DoctorInfo {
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

// TestDoctorGitLargeWarn pins the ≥100MB warn plus the ≥5MB tally.
func TestDoctorGitLargeWarn(t *testing.T) {
	rows := []git.DoctorBlob{
		{Path: "huge.iso", Size: 120 << 20},
		{Path: "mid.bin", Size: 6 << 20},
	}
	findings := git.DoctorLargeFindings(rows, "", "advice")
	if len(findings) != 2 || findings[0].Severity != git.DoctorWarn {
		t.Fatalf("findings = %+v", findings)
	}
	if !strings.Contains(findings[0].Detail, "huge.iso") {
		t.Fatalf("warn detail lost the file: %+v", findings[0])
	}
}

// ---- bloat ----

// TestDoctorGitBloatLoose drives the loose-object count branch.
func TestDoctorGitBloatLoose(t *testing.T) {
	doctorHasGit(t)
	dir := scratchGitRepo(t, doctorSeed)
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
	rep := doctorRunGit(t, dir)
	c := doctorCheckOf(t, rep, git.DoctorBloat)
	if c.Status != git.DoctorWarn {
		t.Fatalf("bloat = %v, want warn at 10001 loose objects: %+v", c.Status, c.Findings)
	}
	if !strings.Contains(c.Findings[0].Detail, "loose objects") {
		t.Fatalf("detail lost the loose tally: %+v", c.Findings[0])
	}
	if c.Findings[0].Action == nil || c.Findings[0].Action.Kind != git.DoctorActionGC {
		t.Fatalf("bloat finding lacks the gc affordance: %+v", c.Findings[0])
	}
}

// ---- residue ----

func TestDoctorGitResidue(t *testing.T) {
	doctorHasGit(t)
	dir := scratchGitRepo(t, doctorSeed)
	gitDir := gitRun(t, dir, "rev-parse", "--absolute-git-dir")
	probe := func(relic string, isDir bool, voice string) {
		t.Helper()
		p := filepath.Join(gitDir, relic)
		if isDir {
			if err := os.MkdirAll(p, 0o755); err != nil {
				t.Fatalf("mkdir %s: %v", p, err)
			}
		} else if err := os.WriteFile(p, []byte("doctor residue fixture\n"), 0o644); err != nil {
			t.Fatalf("write %s: %v", p, err)
		}
		defer func() {
			if err := os.RemoveAll(p); err != nil {
				t.Fatalf("remove %s: %v", p, err)
			}
		}()
		c := doctorCheckOf(t, doctorRunGit(t, dir), git.DoctorResidue)
		if c.Status != git.DoctorWarn || !strings.Contains(c.Findings[0].Title, voice) {
			t.Fatalf("residue after creating %s = %+v, want warn naming %q", relic, c, voice)
		}
		if c.Findings[0].Action == nil || c.Findings[0].Action.Kind != git.DoctorActionAbort {
			t.Fatalf("residue finding lacks the abort affordance: %+v", c.Findings[0])
		}
	}
	probe("MERGE_HEAD", false, "merge")
	probe("rebase-merge", true, "rebase")
	probe("rebase-apply", true, "am")
	probe("sequencer", true, "cherry-pick")
	probe("BISECT_LOG", false, "bisect")

	// All clear again: the same worktree answers ok now.
	if c := doctorCheckOf(t, doctorRunGit(t, dir), git.DoctorResidue); c.Status != git.DoctorOK {
		t.Fatalf("residue stayed dirty after cleanup: %+v", c)
	}
}

// ---- ignoredirs ----

func TestDoctorGitIgnoredirs(t *testing.T) {
	doctorHasGit(t)
	dir := scratchGitRepo(t, doctorSeed)
	if err := os.MkdirAll(filepath.Join(dir, "junk"), 0o755); err != nil {
		t.Fatal(err)
	}
	for i := range 21 {
		if err := osWriteFile(dir, filepath.Join("junk", "f"+strconv.Itoa(i)+".txt"), "x\n"); err != nil {
			t.Fatal(err)
		}
	}
	rep := doctorRunGit(t, dir)
	c := doctorCheckOf(t, rep, git.DoctorIgnoreDirs)
	if c.Status != git.DoctorInfo || len(c.Findings) != 1 {
		t.Fatalf("ignoredirs = %+v, want one info finding", c)
	}
	if !strings.Contains(c.Findings[0].Detail, "junk/ · 21 files") {
		t.Fatalf("detail lost the crowd: %+v", c.Findings[0])
	}
	if c.Findings[0].Action == nil || c.Findings[0].Action.Kind != git.DoctorActionIgnore ||
		c.Findings[0].Action.Target != "junk" {
		t.Fatalf("ignoredirs finding lacks the ignore affordance: %+v", c.Findings[0])
	}
}

// ---- ident ----

func TestDoctorGitIdentClean(t *testing.T) {
	doctorHasGit(t)
	// The host's git identity decides the clean voice; the missing half is
	// pinned below.
	rep := doctorRunGit(t, scratchGitRepo(t, doctorSeed))
	c := doctorCheckOf(t, rep, git.DoctorIdent)
	if c.Status == git.DoctorWarn {
		t.Fatalf("ident on a configured repo answered warn: %+v", c.Findings)
	}
}

// ---- remote ----

func TestDoctorGitRemoteNoRemote(t *testing.T) {
	doctorHasGit(t)
	rep := doctorRunGit(t, scratchGitRepo(t, doctorSeed))
	c := doctorCheckOf(t, rep, git.DoctorRemote)
	if c.Status != git.DoctorInfo || !strings.Contains(c.Findings[0].Title, "No remote configured") {
		t.Fatalf("remote = %+v, want the no-remote info", c)
	}
}

// TestDoctorGitRemoteLifecycle walks absent, untouched, synced and
// drifting.
func TestDoctorGitRemoteLifecycle(t *testing.T) {
	doctorHasGit(t)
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

	c := doctorCheckOf(t, doctorRunGit(t, dir), git.DoctorRemote)
	if c.Status != git.DoctorInfo || !strings.Contains(c.Findings[0].Title, "Never fetched") {
		t.Fatalf("never-fetched = %+v", c)
	}
	if c.Findings[0].Action == nil || c.Findings[0].Action.Kind != git.DoctorActionFetch {
		t.Fatalf("never-fetched finding lacks the fetch affordance: %+v", c.Findings[0])
	}

	gitRun(t, dir, "push", "-q", "-u", "origin", "main")
	gitRun(t, dir, "fetch", "origin")
	if c := doctorCheckOf(t, doctorRunGit(t, dir), git.DoctorRemote); c.Status != git.DoctorOK {
		t.Fatalf("in-sync remote = %+v, want clean", c)
	}

	for i := range 51 {
		gitRun(t, dir, "commit", "-q", "--allow-empty", "-m", "drift "+strconv.Itoa(i))
	}
	c = doctorCheckOf(t, doctorRunGit(t, dir), git.DoctorRemote)
	if c.Status != git.DoctorWarn {
		t.Fatalf("51-ahead remote = %+v, want warn", c)
	}
	if !strings.Contains(c.Findings[0].Title+"\n"+c.Findings[0].Detail, "51") {
		t.Fatalf("finding lost the count: %+v", c.Findings[0])
	}
	if c.Findings[0].Action == nil || c.Findings[0].Action.Kind != git.DoctorActionFetch {
		t.Fatalf("drift finding lacks the fetch affordance: %+v", c.Findings[0])
	}
}

func TestDoctorGitLFS(t *testing.T) {
	doctorHasGit(t)
	dir := scratchGitRepo(t, doctorSeed)
	lfsCheck := func() git.DoctorCheck {
		t.Helper()
		return doctorCheckOf(t, doctorRunGit(t, dir), git.DoctorLFS)
	}
	write := func(body string) {
		t.Helper()
		if err := osWriteFile(dir, ".gitattributes", body); err != nil {
			t.Fatal(err)
		}
	}

	// No declaration: the check stays silent for this repo.
	if c := lfsCheck(); c.Status != git.DoctorOK || len(c.Findings) != 0 {
		t.Fatalf("lfs on a non-declared repo = %+v", c)
	}

	// R1: the takeover pattern.
	doctorPinLFS(t, true)
	write("* filter=lfs diff=lfs merge=lfs -text\n")
	if c := lfsCheck(); c.Status != git.DoctorWarn || !strings.Contains(c.Findings[0].Title, "*") {
		t.Fatalf("R1 = %+v", c)
	}

	// Declared with nothing tracked matching.
	write("*.psd filter=lfs\n")
	if c := lfsCheck(); c.Status != git.DoctorInfo || !strings.Contains(c.Findings[0].Title, "no tracked file matches") {
		t.Fatalf("R4 = %+v", c)
	}

	// Converged: one hit, usable binary, nothing small — silence.
	write("assets/*.psd filter=lfs\n")
	if err := osWriteFile(dir, filepath.Join("assets", "hero.psd"), strings.Repeat("#", 9<<20)); err != nil {
		t.Fatal(err)
	}
	gitRun(t, dir, "add", ".")
	gitRun(t, dir, "commit", "-q", "-m", "psd asset")
	if c := lfsCheck(); c.Status != git.DoctorOK || len(c.Findings) != 0 {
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
	if c := lfsCheck(); c.Status != git.DoctorWarn || !strings.Contains(c.Findings[0].Title, "Over half") {
		t.Fatalf("R2 share = %+v", c)
	}

	// R3: the seam's own voice — declared with hits, binary unusable.
	doctorPinLFS(t, false)
	if c := lfsCheck(); c.Status != git.DoctorWarn || !strings.Contains(c.Findings[0].Title, "git lfs is unavailable") {
		t.Fatalf("R3 = %+v", c)
	}
}

// ---- the summary face ----

// TestDoctorGitSummary fills the ring halves from distinct sources.
func TestDoctorGitSummary(t *testing.T) {
	doctorHasGit(t)
	dir := scratchGitRepo(t, doctorSeed)
	if err := osWriteFile(dir, filepath.Join("assets", "video.bin"), strings.Repeat("0", 6<<20)); err != nil {
		t.Fatalf("write big tracked file: %v", err)
	}
	if err := osWriteFile(dir, "big.bin", strings.Repeat("1", 2<<20)); err != nil {
		t.Fatalf("write big worktree file: %v", err)
	}
	// The store-side ballast: an ordinary file nobody in git reads.
	stub := filepath.Join(dir, ".git", "doctor-du-stub.bin")
	if err := os.WriteFile(stub, make([]byte, 16<<20), 0o644); err != nil {
		t.Fatalf("write .git stub: %v", err)
	}
	gitRun(t, dir, "add", ".")
	gitRun(t, dir, "commit", "-q", "-m", "asset")

	rep := doctorRunGit(t, dir)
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
	if want := int64(len(doctorSeed["seed.txt"])) + 2<<20 + 6<<20; s.WorktreeBytes != want {
		t.Fatalf("WorktreeBytes = %d, want exactly the fixture payload %d", s.WorktreeBytes, want)
	}
	// Blobs mirrors the largeblobs scan's row set.
	if len(s.Blobs) != 1 || s.Blobs[0].Path != "assets/video.bin" || s.Blobs[0].Size != 6<<20 {
		t.Fatalf("Summary.Blobs = %+v, want the committed 6MB blob", s.Blobs)
	}
}

// TestDoctorGitSummaryBlobsUntruncated keeps all eleven map rows while
// findings cut at ten.
func TestDoctorGitSummaryBlobsUntruncated(t *testing.T) {
	doctorHasGit(t)
	dir := scratchGitRepo(t, doctorSeed)
	for i := range 11 {
		// Distinct contents and oids keep one row per path.
		body := fmt.Sprintf("%d\n%s", i, strings.Repeat("0", 6<<20))
		if err := osWriteFile(dir, filepath.Join("big", fmt.Sprintf("f%02d.bin", i)), body); err != nil {
			t.Fatalf("write blob %d: %v", i, err)
		}
	}
	gitRun(t, dir, "add", ".")
	gitRun(t, dir, "commit", "-q", "-m", "eleven blobs")

	rep := doctorRunGit(t, dir)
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
	c := doctorCheckOf(t, rep, git.DoctorLargeBlobs)
	detail := ""
	for _, f := range c.Findings {
		detail += f.Detail + "\n"
	}
	if !strings.Contains(detail, "1 more not listed") {
		t.Fatalf("findings lost the Top-10 cut while the summary stayed full: %+v", c.Findings)
	}
}

// TestDoctorGitUnbornSummary checks the empty scan leaves Blobs nil.
func TestDoctorGitUnbornSummary(t *testing.T) {
	doctorHasGit(t)
	dir := t.TempDir()
	gitRun(t, dir, "init", "-q", "--initial-branch=main")
	gitRun(t, dir, "config", "user.name", "Tester")
	gitRun(t, dir, "config", "user.email", "tes***@example.com")
	rep := doctorRunGit(t, dir)
	if rep.Summary == nil {
		t.Fatal("unborn git summary = nil, want du-filled with Blobs nil")
	}
	if rep.Summary.Blobs != nil {
		t.Fatalf("unborn git Blobs = %+v, want nil (nothing committed, nothing to map)", rep.Summary.Blobs)
	}
}

// TestDoctorGitIgnoreVerb drives the ignore verb idempotently.
func TestDoctorGitIgnoreVerb(t *testing.T) {
	doctorHasGit(t)
	dir := scratchGitRepo(t, doctorSeed)
	if err := os.MkdirAll(filepath.Join(dir, "junk"), 0o755); err != nil {
		t.Fatal(err)
	}
	for i := range 21 {
		if err := osWriteFile(dir, filepath.Join("junk", "f"+strconv.Itoa(i)+".txt"), "x\n"); err != nil {
			t.Fatal(err)
		}
	}
	b := doctorOpenGit(t, dir)
	c := doctorCheckOf(t, doctorRunGit(t, dir), git.DoctorIgnoreDirs)
	aff := c.Findings[0].Action
	if aff == nil || aff.Kind != git.DoctorActionIgnore || aff.Target != "junk" {
		t.Fatalf("finding affordance = %+v, want ignore/junk", aff)
	}

	// No .gitignore yet: the verb creates it with the single rule.
	if err := b.DoctorIgnore(context.Background(), []string{"junk"}); err != nil {
		t.Fatalf("doctor ignore: %v", err)
	}
	if got := doctorGitIgnoreFile(t, dir); string(got) != "junk/\n" {
		t.Fatalf(".gitignore = %q, want exactly one appended rule", got)
	}

	// A repeat call leaves the file bytes unchanged.
	if err := b.DoctorIgnore(context.Background(), []string{"junk"}); err != nil {
		t.Fatalf("repeat doctor ignore: %v", err)
	}
	if got := doctorGitIgnoreFile(t, dir); string(got) != "junk/\n" {
		t.Fatalf("repeat call changed .gitignore: %q", got)
	}

	// Pre-existing content survives and present rules are not re-appended.
	custom := "# tools\nbuild/"
	if err := osWriteFile(dir, ".gitignore", custom); err != nil {
		t.Fatal(err)
	}
	if err := b.DoctorIgnore(context.Background(), []string{"build"}); err != nil {
		t.Fatalf("ignore with custom content: %v", err)
	}
	if got := doctorGitIgnoreFile(t, dir); string(got) != custom {
		t.Fatalf(".gitignore = %q, want the custom bytes untouched", got)
	}

	// A new dir appends after custom bytes with a splice newline.
	if err := b.DoctorIgnore(context.Background(), []string{"junk"}); err != nil {
		t.Fatalf("ignore after custom content: %v", err)
	}
	if got := doctorGitIgnoreFile(t, dir); string(got) != custom+"\njunk/\n" {
		t.Fatalf(".gitignore = %q, want custom preserved + appended rule", got)
	}

	// Only bare top-level directory names pass validation.
	if err := b.DoctorIgnore(context.Background(), []string{"../escape"}); err == nil {
		t.Fatal("../escape must be refused")
	}
	if err := b.DoctorIgnore(context.Background(), []string{"a/b"}); err == nil {
		t.Fatal("a nested path must be refused")
	}
	if got := doctorGitIgnoreFile(t, dir); string(got) != custom+"\njunk/\n" {
		t.Fatalf("refused input still wrote the file: %q", got)
	}

	// The rerun's ignore check reads the new clean state.
	if c := doctorCheckOf(t, doctorRunGit(t, dir), git.DoctorIgnoreDirs); c.Status != git.DoctorOK {
		t.Fatalf("ignoredirs stayed dirty after the verb: %+v", c)
	}
}

// TestDoctorGitGC runs gc over loose-object stubs without error.
func TestDoctorGitGC(t *testing.T) {
	doctorHasGit(t)
	dir := scratchGitRepo(t, doctorSeed)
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
	b := doctorOpenGit(t, dir)
	if err := b.DoctorGC(context.Background()); err != nil {
		t.Fatalf("doctor gc: %v", err)
	}
	if remain, err := stats.LooseObjects(objs); err != nil || remain != 0 {
		t.Fatalf("loose objects after gc = %d, %v, want 0", remain, err)
	}
}

// TestDoctorGitAbort plants real in-progress states and aborts them.
func TestDoctorGitAbort(t *testing.T) {
	doctorHasGit(t)

	// No state, no abort — the honest error, never a fake success.
	b := doctorOpenGit(t, scratchGitRepo(t, doctorSeed))
	if err := b.DoctorAbort(context.Background()); err == nil {
		t.Fatal("abort on a clean repo must error")
	}
	_ = b.Close()

	// The merge twin: MERGE_HEAD planted by git's own conflict.
	dir := doctorInterrupted(t)
	b = doctorOpenGit(t, dir)
	doctorGitSoft(t, dir, "merge", "feat")
	gitDir := gitRun(t, dir, "rev-parse", "--absolute-git-dir")
	if _, err := os.Stat(filepath.Join(gitDir, "MERGE_HEAD")); err != nil {
		t.Fatalf("fixture failed to plant MERGE_HEAD: %v", err)
	}
	if err := b.DoctorAbort(context.Background()); err != nil {
		t.Fatalf("doctor abort merge: %v", err)
	}
	if _, err := os.Stat(filepath.Join(gitDir, "MERGE_HEAD")); !os.IsNotExist(err) {
		t.Fatalf("MERGE_HEAD survived the abort: %v", err)
	}
	if c := doctorCheckOf(t, doctorRunGit(t, dir), git.DoctorResidue); c.Status != git.DoctorOK {
		t.Fatalf("residue stayed dirty after abort: %+v", c)
	}
	_ = b.Close()

	// The rebase markers depend on which backend git uses.
	dir = doctorInterrupted(t)
	b = doctorOpenGit(t, dir)
	gitRun(t, dir, "checkout", "-q", "feat")
	doctorGitSoft(t, dir, "rebase", "main")
	gitDir = gitRun(t, dir, "rev-parse", "--absolute-git-dir")
	_, mergeErr := os.Stat(filepath.Join(gitDir, "rebase-merge"))
	_, applyErr := os.Stat(filepath.Join(gitDir, "rebase-apply"))
	if mergeErr != nil && applyErr != nil {
		t.Fatalf("fixture failed to plant a rebase state: %v / %v", mergeErr, applyErr)
	}
	if err := b.DoctorAbort(context.Background()); err != nil {
		t.Fatalf("doctor abort rebase: %v", err)
	}
	if c := doctorCheckOf(t, doctorRunGit(t, dir), git.DoctorResidue); c.Status != git.DoctorOK {
		t.Fatalf("rebase residue stayed dirty after abort: %+v", c)
	}
	_ = b.Close()

	// The cherry-pick twin: CHERRY_PICK_HEAD from git's own conflict.
	dir = doctorInterrupted(t)
	b = doctorOpenGit(t, dir)
	doctorGitSoft(t, dir, "cherry-pick", "feat")
	gitDir = gitRun(t, dir, "rev-parse", "--absolute-git-dir")
	if _, err := os.Stat(filepath.Join(gitDir, "CHERRY_PICK_HEAD")); err != nil {
		t.Fatalf("fixture failed to plant CHERRY_PICK_HEAD: %v", err)
	}
	if err := b.DoctorAbort(context.Background()); err != nil {
		t.Fatalf("doctor abort cherry-pick: %v", err)
	}
	if c := doctorCheckOf(t, doctorRunGit(t, dir), git.DoctorResidue); c.Status != git.DoctorOK {
		t.Fatalf("cherry-pick residue stayed dirty after abort: %+v", c)
	}
}

// TestDoctorGitAbortBisect covers the bisect marker.
func TestDoctorGitAbortBisect(t *testing.T) {
	doctorHasGit(t)
	dir := scratchGitRepo(t, doctorSeed)
	if err := osWriteFile(dir, "a.txt", "a\n"); err != nil {
		t.Fatal(err)
	}
	gitRun(t, dir, "add", "a.txt")
	gitRun(t, dir, "commit", "-qm", "second")
	b := doctorOpenGit(t, dir)
	doctorGitSoft(t, dir, "bisect", "start", "HEAD", "HEAD~1")
	gitDir := gitRun(t, dir, "rev-parse", "--absolute-git-dir")
	if _, err := os.Stat(filepath.Join(gitDir, "BISECT_LOG")); err != nil {
		t.Fatalf("fixture failed to plant BISECT_LOG: %v", err)
	}
	if err := b.DoctorAbort(context.Background()); err != nil {
		t.Fatalf("doctor abort bisect: %v", err)
	}
	if c := doctorCheckOf(t, doctorRunGit(t, dir), git.DoctorResidue); c.Status != git.DoctorOK {
		t.Fatalf("bisect residue stayed dirty after abort: %+v", c)
	}
	if !b.CanDoctorAbort() {
		t.Fatal("git backend must answer CanDoctorAbort true")
	}
}

// TestDoctorGitFetchLifecycle drives fetch over a local bare remote.
func TestDoctorGitFetchLifecycle(t *testing.T) {
	doctorHasGit(t)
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

	b := doctorOpenGit(t, dir)
	c := doctorCheckOf(t, doctorRunGit(t, dir), git.DoctorRemote)
	if c.Findings[0].Action == nil || c.Findings[0].Action.Kind != git.DoctorActionFetch {
		t.Fatalf("never-fetched finding lacks the fetch affordance: %+v", c.Findings[0])
	}
	if err := b.DoctorFetch(context.Background()); err != nil {
		t.Fatalf("doctor fetch: %v", err)
	}
	common := gitRun(t, dir, "rev-parse", "--git-common-dir")
	if _, err := os.Stat(filepath.Join(dir, common, "FETCH_HEAD")); err != nil {
		t.Fatalf("FETCH_HEAD missing after fetch: %v", err)
	}
	if c := doctorCheckOf(t, doctorRunGit(t, dir), git.DoctorRemote); c.Status != git.DoctorOK {
		t.Fatalf("remote stayed dirty after fetch: %+v", c)
	}

	// A dead remote is an error, not a crash or a silent pass.
	gitRun(t, dir, "remote", "add", "broken", filepath.Join(t.TempDir(), "missing.git"))
	if err := b.DoctorFetch(context.Background()); err == nil {
		t.Fatal("fetch against a dead remote must error")
	}
}

// TestDoctorGitMapObjects checks the map carries the whole object set.
func TestDoctorGitMapObjects(t *testing.T) {
	doctorHasGit(t)
	dir := scratchGitRepo(t, doctorSeed) // seed.txt, 5 bytes, committed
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

	rep := doctorRunGit(t, dir)
	wantTotal := int64(len(doctorSeed["seed.txt"])) + 6<<20 + 7<<20 + 3 + 5 + 7
	if rep.Map == nil {
		t.Fatal("git Doctor lost rep.Map on a committed fixture")
	}
	if rep.Map.Bytes != wantTotal {
		t.Fatalf("git map Bytes = %d, want the full object history %d", rep.Map.Bytes, wantTotal)
	}
	doctorMapAssertBytes(t, rep.Map)

	// Dirs carry whole-object aggregates, small files' dirs included.
	media := doctorMapChildOf(t, rep.Map, "media")
	if media.Bytes != 7<<20 {
		t.Fatalf("media Bytes = %d, want 7MB", media.Bytes)
	}
	docs := doctorMapChildOf(t, rep.Map, "docs")
	if docs.Bytes != 15 || len(docs.Files) != 3 {
		t.Fatalf("docs dir = %+v, want 15 bytes over three small-file rows", docs)
	}
	if f := doctorMapFileOf(t, docs, "a.txt"); f.Size != 3 || f.Path != "docs/a.txt" {
		t.Fatalf("docs/a.txt = %+v", f)
	}

	// The ≥5MB findings set is unchanged by the full-row scan.
	c := doctorCheckOf(t, rep, git.DoctorLargeBlobs)
	joined := ""
	for _, f := range c.Findings {
		joined += f.Title + "\n" + f.Detail + "\n"
	}
	if !strings.Contains(joined, "2 files") || !strings.Contains(joined, "video.bin") || !strings.Contains(joined, "audio.bin") {
		t.Fatalf("largeblobs findings lost the ≥5MB pair: %s", joined)
	}
	if c.Status != git.DoctorInfo {
		t.Fatalf("largeblobs = %v, want info", c.Status)
	}
	if len(rep.Summary.Blobs) != 2 {
		t.Fatalf("Summary.Blobs = %d rows, want the two ≥5MB objects only", len(rep.Summary.Blobs))
	}
}
