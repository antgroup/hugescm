package crane

// doctor_test.go covers the repository doctor and its views.

import (
	"context"
	"fmt"
	"image"
	"image/png"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"github.com/antgroup/hugescm/internal/crane/bubble"
	"github.com/antgroup/hugescm/internal/crane/git"
	"github.com/antgroup/hugescm/modules/git/stats"
	"github.com/antgroup/hugescm/pkg/zeta"
)

// doctorSeed is the one-file commit every git fixture needs.
var doctorSeed = map[string]string{"seed.txt": "seed\n"}

// doctorCheckOf fetches one check by ID, failing when missing.
func doctorCheckOf(t *testing.T, rep git.DoctorReport, id git.DoctorCheckID) git.DoctorCheck {
	t.Helper()
	for _, c := range rep.Checks {
		if c.ID == id {
			return c
		}
	}
	t.Fatalf("report lacks check %q: %+v", id, rep)
	return git.DoctorCheck{}
}

// doctorRunGit opens a scratch git worktree and runs the doctor once.
func doctorRunGit(t *testing.T, dir string) git.DoctorReport {
	t.Helper()
	b, err := git.OpenGitBackend(dir)
	if err != nil {
		t.Fatalf("open git backend: %v", err)
	}
	rep, err := b.Doctor(context.Background())
	if err != nil {
		t.Fatalf("doctor: %v", err)
	}
	return rep
}

// doctorReportShape asserts the row order, check counts and finding
// voices.
func doctorReportShape(t *testing.T, rep git.DoctorReport, kind string) {
	t.Helper()
	want := []git.DoctorCheckID{git.DoctorLargeBlobs, git.DoctorBloat, git.DoctorResidue,
		git.DoctorIgnoreDirs, git.DoctorIdent, git.DoctorRemote}
	if kind == "git" {
		want = append(want, git.DoctorLFS)
	}
	if len(rep.Checks) != len(want) {
		t.Fatalf("%s report = %d checks, want %d: %+v", kind, len(rep.Checks), len(want), rep.Checks)
	}
	for i, c := range rep.Checks {
		if c.ID != want[i] {
			t.Fatalf("%s report row %d = %q, want %q (§2 row order)", kind, i, c.ID, want[i])
		}
		if c.Status < git.DoctorOK || c.Status > git.DoctorInfo {
			t.Fatalf("check %q status out of enum: %v", c.ID, c.Status)
		}
		for _, f := range c.Findings {
			if f.Severity != git.DoctorOK && (f.Title == "" || f.Advice == "") {
				t.Fatalf("check %q finding lacks title/advice: %+v", c.ID, f)
			}
		}
	}
}

// doctorHasGit skips fixtures when git is missing.
func doctorHasGit(t *testing.T) {
	t.Helper()
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git not installed")
	}
}

// ---- parity ----

func TestDoctorReportParity(t *testing.T) {
	doctorHasGit(t)
	t.Setenv(zeta.ENV_ZETA_AUTHOR_NAME, "Tester")
	t.Setenv(zeta.ENV_ZETA_AUTHOR_EMAIL, "tes***@example.com")
	zb, err := git.OpenZetaBackend(newTestRepo(t))
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	defer zb.Close()
	zrep, err := zb.Doctor(context.Background())
	if err != nil {
		t.Fatalf("zeta doctor: %v", err)
	}
	doctorReportShape(t, zrep, "zeta")

	grep := doctorRunGit(t, scratchGitRepo(t, doctorSeed))
	doctorReportShape(t, grep, "git")

	// zeta has no lfs row; git has it last.
	for _, c := range grep.Checks {
		if c.ID == git.DoctorLFS {
			return
		}
	}
	t.Fatal("git report lost the lfs check")
}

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

var garbageStub = []byte("doctor bloat fixture stub object bytes")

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

// TestDoctorIgnoreFindings pins the helper's threshold and folding.
func TestDoctorIgnoreFindings(t *testing.T) {
	entries := func(names ...string) []git.FileEntry {
		out := make([]git.FileEntry, 0, len(names))
		for _, n := range names {
			out = append(out, git.FileEntry{Path: n, Marks: "??"})
		}
		return out
	}
	if git.DoctorIgnoreFindings(entries("src/a.go", "src/b.go")) != nil {
		t.Fatal("a thin crowd must stay silent")
	}
	crowd := make([]string, 0, git.DoctorIgnoreMinFiles)
	for i := range git.DoctorIgnoreMinFiles {
		crowd = append(crowd, fmt.Sprintf("junk/f%d.txt", i))
	}
	f := git.DoctorIgnoreFindings(entries(crowd...))
	if f == nil {
		t.Fatal("a 20-file crowd must report")
	}
	if !strings.Contains(f[0].Title, fmt.Sprintf("%d untracked files", git.DoctorIgnoreMinFiles)) {
		t.Fatalf("title lost the population: %+v", f[0])
	}
	// Nineteen is the no-crowd boundary.
	if git.DoctorIgnoreFindings(entries(crowd[:git.DoctorIgnoreMinFiles-1]...)) != nil {
		t.Fatal("19 files must stay silent")
	}
	// Root files, whatever their number, have no directory to cluster.
	roots := make([]string, 0, 30)
	for i := range 30 {
		roots = append(roots, fmt.Sprintf("f%d.txt", i))
	}
	if git.DoctorIgnoreFindings(entries(roots...)) != nil {
		t.Fatal("root-level files must never report")
	}
	// Two crowds answer two findings, one target each.
	both := append([]string{}, crowd...)
	for i := range git.DoctorIgnoreMinFiles {
		both = append(both, fmt.Sprintf("other/f%d.txt", i))
	}
	f = git.DoctorIgnoreFindings(entries(both...))
	if len(f) != 2 {
		t.Fatalf("two crowds answer two findings (one affordance each), got %d", len(f))
	}
	targets := map[string]bool{}
	for _, d := range f {
		if d.Action == nil || d.Action.Kind != git.DoctorActionIgnore || d.Action.Target == "" {
			t.Fatalf("crowd finding lacks the ignore affordance: %+v", d)
		}
		targets[d.Action.Target] = true
	}
	if !targets["junk"] || !targets["other"] {
		t.Fatalf("affordance targets lost a crowd: %v", targets)
	}
	if git.DoctorIgnoreFindings([]git.FileEntry{{Path: "junk/f0.txt", Marks: "M "}}) != nil {
		t.Fatal("tracked rows must not count")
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

// TestDoctorIdentFindings pins the folded voice on each half.
func TestDoctorIdentFindings(t *testing.T) {
	if git.DoctorIdentFindings("Tester", "tes***@example.com") != nil {
		t.Fatal("a full identity must stay silent")
	}
	f := git.DoctorIdentFindings("", "")
	if len(f) != 1 || f[0].Severity != git.DoctorWarn {
		t.Fatalf("findings = %+v", f)
	}
	if !strings.Contains(f[0].Title, "user.name") || !strings.Contains(f[0].Title, "user.email") {
		t.Fatalf("title lost the halves: %+v", f[0])
	}
	if f := git.DoctorIdentFindings("Tester", ""); len(f) != 1 ||
		!strings.Contains(f[0].Title, "user.email") || strings.Contains(f[0].Title, "user.name") {
		t.Fatalf("half-missing findings = %+v", f)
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

// ---- lfs ----

// doctorPinLFS pins the lfs probe so no host decides a test.
func doctorPinLFS(t *testing.T, available bool) {
	t.Helper()
	orig := git.DoctorLFSAvailable
	git.DoctorLFSAvailable = func(ctx context.Context, b *git.GitBackend) bool { return available }
	t.Cleanup(func() { git.DoctorLFSAvailable = orig })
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

// ---- the zeta side ----

func TestDoctorZetaUnborn(t *testing.T) {
	t.Setenv(zeta.ENV_ZETA_AUTHOR_NAME, "Tester")
	t.Setenv(zeta.ENV_ZETA_AUTHOR_EMAIL, "tes***@example.com")
	b, err := git.OpenZetaBackend(newTestRepo(t))
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	defer b.Close()
	rep, err := b.Doctor(context.Background())
	if err != nil {
		t.Fatalf("doctor: %v", err)
	}
	doctorReportShape(t, rep, "zeta")
	if c := doctorCheckOf(t, rep, git.DoctorLargeBlobs); c.Status != git.DoctorOK {
		t.Fatalf("unborn largeblobs = %+v, want clean", c)
	}
	if c := doctorCheckOf(t, rep, git.DoctorRemote); c.Status != git.DoctorInfo {
		t.Fatalf("unborn remote = %+v, want the no-remote info", c)
	}
	if c := doctorCheckOf(t, rep, git.DoctorResidue); c.Status != git.DoctorOK {
		t.Fatalf("unborn residue = %+v", c)
	}
	// An unborn HEAD leaves Summary nil without a panic.
	if rep.Summary != nil {
		t.Fatalf("unborn zeta summary = %+v, want nil", rep.Summary)
	}
}

func TestDoctorZetaLargeBlobs(t *testing.T) {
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
	rep, err := b.Doctor(context.Background())
	if err != nil {
		t.Fatalf("doctor: %v", err)
	}
	doctorReportShape(t, rep, "zeta")
	c := doctorCheckOf(t, rep, git.DoctorLargeBlobs)
	if c.Status == git.DoctorOK || len(c.Findings) == 0 {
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

func TestDoctorZetaResidue(t *testing.T) {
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
	c := func() git.DoctorCheck {
		t.Helper()
		rep, err := b.Doctor(context.Background())
		if err != nil {
			t.Fatalf("doctor: %v", err)
		}
		return doctorCheckOf(t, rep, git.DoctorResidue)
	}
	zres := c()
	if zres.Status != git.DoctorWarn || !strings.Contains(zres.Findings[0].Title, "rebase") {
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
	if got := c(); got.Status != git.DoctorWarn || !strings.Contains(got.Findings[0].Title, "merge") {
		t.Fatalf("MERGE_HEAD residue = %+v", got)
	}
	if err := os.Remove(mergeHead); err != nil {
		t.Fatal(err)
	}
	if got := c(); got.Status != git.DoctorOK {
		t.Fatalf("residue stayed dirty after cleanup: %+v", got)
	}
}

func TestDoctorZetaIgnoredirs(t *testing.T) {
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
	rep, err := b.Doctor(context.Background())
	if err != nil {
		t.Fatalf("doctor: %v", err)
	}
	c := doctorCheckOf(t, rep, git.DoctorIgnoreDirs)
	if c.Status != git.DoctorInfo || !strings.Contains(c.Findings[0].Detail, "junk/ · 21 files") {
		t.Fatalf("zeta ignoredirs = %+v", c)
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

// TestDoctorZetaSummary fills the map row and both du halves.
func TestDoctorZetaSummary(t *testing.T) {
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
	rep, err := b.Doctor(context.Background())
	if err != nil {
		t.Fatalf("doctor: %v", err)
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

// ---- squarify ----

// TestDoctorSquarifyRows pins the golden row-flush cases.
func TestDoctorSquarifyRows(t *testing.T) {
	if got := git.DoctorSquarifyRows(nil, 4); got != nil {
		t.Fatalf("nil input = %v, want nil", got)
	}
	if got := git.DoctorSquarifyRows([]float64{}, 4); got != nil {
		t.Fatalf("empty input = %v, want nil", got)
	}
	if got := git.DoctorSquarifyRows([]float64{0, 0, 0}, 4); got != nil {
		t.Fatalf("all-zero input = %v, want nil (nothing to size)", got)
	}
	if got := git.DoctorSquarifyRows([]float64{7}, 4); !reflect.DeepEqual(got, [][]int{{0}}) {
		t.Fatalf("one value = %v, want [[0]]", got)
	}

	// The strict flush test keeps the equal pair in one row.
	if got := git.DoctorSquarifyRows([]float64{1, 1}, 1); !reflect.DeepEqual(got, [][]int{{0, 1}}) {
		t.Fatalf("equal pair in a square = %v, want [[0 1]]", got)
	}

	// Two big values split into two rows.
	if got := git.DoctorSquarifyRows([]float64{100, 1}, 4); !reflect.DeepEqual(got, [][]int{{0}, {1}}) {
		t.Fatalf("dominant pair = %v, want [[0] [1]]", got)
	}

	// Eight equal tiles in 4:1 seat two per band.
	eight := git.DoctorSquarifyRows([]float64{1, 1, 1, 1, 1, 1, 1, 1}, 4)
	if !reflect.DeepEqual(eight, [][]int{{0, 1}, {2, 3}, {4, 5}, {6, 7}}) {
		t.Fatalf("eight equal in 4:1 = %v, want four ordered pairs", eight)
	}

	// Extreme width gives every tile its own band.
	skinny := git.DoctorSquarifyRows([]float64{1, 1, 1, 1}, 8)
	if !reflect.DeepEqual(skinny, [][]int{{0}, {1}, {2}, {3}}) {
		t.Fatalf("four equal in 8:1 = %v, want one tile per band", skinny)
	}

	// A zero-sized value flushes alone.
	if got := git.DoctorSquarifyRows([]float64{1, 0, 1}, 4); !reflect.DeepEqual(got, [][]int{{0}, {1}, {2}}) {
		t.Fatalf("zero among nonzeros = %v, want [[0] [1] [2]]", got)
	}

	// Determinism: identical inputs, identical groups, twice over.
	a := git.DoctorSquarifyRows([]float64{3, 7, 2, 9, 4}, 4)
	if b := git.DoctorSquarifyRows([]float64{3, 7, 2, 9, 4}, 4); !reflect.DeepEqual(a, b) {
		t.Fatalf("squarify is not deterministic: %v vs %v", a, b)
	}
	// Determinism survives the aspect fallback too.
	if b := git.DoctorSquarifyRows([]float64{3, 7, 2, 9, 4}, 0); !reflect.DeepEqual(a, b) {
		t.Fatalf("aspect fallback ≠ nominal 4:1: %v vs %v", a, b)
	}
}

// ---- the action face fixtures ----

// doctorGitSoft tolerates git failure for interrupted-state fixtures.
func doctorGitSoft(t *testing.T, dir string, args ...string) {
	t.Helper()
	if _, err := exec.Command("git", append([]string{"-C", dir}, args...)...).CombinedOutput(); err != nil {
		t.Logf("git %v failed (the fixture's conflicted operation): %v", args, err)
	}
}

// doctorOpenGit opens a scratch worktree on the verb backend.
func doctorOpenGit(t *testing.T, dir string) *git.GitBackend {
	t.Helper()
	b, err := git.OpenGitBackend(dir)
	if err != nil {
		t.Fatalf("open git backend: %v", err)
	}
	t.Cleanup(func() { _ = b.Close() })
	return b
}

// doctorGitIgnoreFile reads the root .gitignore bytes.
func doctorGitIgnoreFile(t *testing.T, dir string) []byte {
	t.Helper()
	data, err := os.ReadFile(filepath.Join(dir, ".gitignore"))
	if err != nil {
		t.Fatalf("read .gitignore: %v", err)
	}
	return data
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

// TestDoctorZetaIgnoreVerb checks zeta reads the same .gitignore.
func TestDoctorZetaIgnoreVerb(t *testing.T) {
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
	if err := b.DoctorIgnore(context.Background(), []string{"junk"}); err != nil {
		t.Fatalf("doctor ignore: %v", err)
	}
	if got := doctorGitIgnoreFile(t, b.Root()); string(got) != "junk/\n" {
		t.Fatalf(".gitignore = %q", got)
	}
	if err := b.DoctorIgnore(context.Background(), []string{"junk"}); err != nil {
		t.Fatalf("repeat doctor ignore: %v", err)
	}
	if got := doctorGitIgnoreFile(t, b.Root()); string(got) != "junk/\n" {
		t.Fatalf("repeat call changed .gitignore: %q", got)
	}
	rep, err := b.Doctor(context.Background())
	if err != nil {
		t.Fatalf("doctor: %v", err)
	}
	if c := doctorCheckOf(t, rep, git.DoctorIgnoreDirs); c.Status != git.DoctorOK {
		t.Fatalf("zeta ignoredirs stayed dirty after the verb: %+v", c)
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

// TestDoctorZetaGC runs the zeta gc verb without error.
func TestDoctorZetaGC(t *testing.T) {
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
	if err := b.DoctorGC(context.Background()); err != nil {
		t.Fatalf("doctor gc: %v", err)
	}
}

// doctorInterrupted stages a shared conflict fixture for abort tests.
func doctorInterrupted(t *testing.T) string {
	t.Helper()
	doctorHasGit(t)
	dir := scratchGitRepo(t, doctorSeed)
	gitRun(t, dir, "checkout", "-qb", "feat")
	if err := osWriteFile(dir, "seed.txt", "theirs\n"); err != nil {
		t.Fatal(err)
	}
	gitRun(t, dir, "commit", "-aqm", "theirs")
	gitRun(t, dir, "checkout", "-q", "main")
	if err := osWriteFile(dir, "seed.txt", "mine\n"); err != nil {
		t.Fatal(err)
	}
	gitRun(t, dir, "commit", "-aqm", "mine")
	return dir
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

// TestDoctorCanAbortParity pins the availability bit.
func TestDoctorCanAbortParity(t *testing.T) {
	doctorHasGit(t)
	t.Setenv(zeta.ENV_ZETA_AUTHOR_NAME, "Tester")
	t.Setenv(zeta.ENV_ZETA_AUTHOR_EMAIL, "tes***@example.com")
	zb, err := git.OpenZetaBackend(newTestRepo(t))
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	defer zb.Close()
	if zb.CanDoctorAbort() {
		t.Fatal("zeta must answer CanDoctorAbort false")
	}
	if err := zb.DoctorAbort(context.Background()); err == nil {
		t.Fatal("zeta abort must error, not silently no-op")
	}
	gb := doctorOpenGit(t, scratchGitRepo(t, doctorSeed))
	if !gb.CanDoctorAbort() {
		t.Fatal("git must answer CanDoctorAbort true")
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

// TestDoctorZetaFetchErrorPath pins the no-remote error; success has no
// file:// fixture.
func TestDoctorZetaFetchErrorPath(t *testing.T) {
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
	if err := b.DoctorFetch(context.Background()); err == nil {
		t.Fatal("zeta fetch without a remote must error")
	}
}

// ---- the map data face ----

// doctorMapLowerCap lowers the fold budget; holders must not run in
// parallel.

// doctorMapSumOf folds a node's own files plus child totals.
func doctorMapSumOf(n *git.DoctorMapNode) int64 {
	sum := int64(0)
	for _, f := range n.Files {
		sum += f.Size
	}
	for _, c := range n.Children {
		sum += c.Bytes
	}
	return sum
}

// doctorMapAssertBytes checks the byte invariant at every real node.
func doctorMapAssertBytes(t *testing.T, n *git.DoctorMapNode) {
	t.Helper()
	if n.Name != git.DoctorMapFoldName {
		if got, want := doctorMapSumOf(n), n.Bytes; got != want {
			t.Errorf("node %q: Bytes = %d, want file+child sum %d (§11.2 BlBytes)", n.Name, want, got)
		}
	}
	for _, c := range n.Children {
		doctorMapAssertBytes(t, c)
	}
}

// doctorMapChildOf fetches one child by name, failing loudly.
func doctorMapChildOf(t *testing.T, n *git.DoctorMapNode, name string) *git.DoctorMapNode {
	t.Helper()
	for _, c := range n.Children {
		if c.Name == name {
			return c
		}
	}
	t.Fatalf("node %q lacks child %q: %+v", n.Name, name, n.Children)
	return nil
}

// doctorMapFileOf fetches one file row by name, failing loudly.
func doctorMapFileOf(t *testing.T, n *git.DoctorMapNode, name string) *git.DoctorMapFile {
	t.Helper()
	for _, f := range n.Files {
		if f.Name == name {
			return f
		}
	}
	t.Fatalf("node %q lacks file %q: %+v", n.Name, name, n.Files)
	return nil
}

// doctorMapNames renders an ordered list for the sorting pins.
func doctorMapNames[T any](rows []T, name func(T) string) []string {
	out := make([]string, 0, len(rows))
	for _, r := range rows {
		out = append(out, name(r))
	}
	return out
}

// doctorMapLowerCap lowers the fold budget; holders must not run in
// parallel.
func doctorMapLowerCap(t *testing.T, limit int) {
	t.Helper()
	old := git.DoctorMapNodeCap
	git.DoctorMapNodeCap = limit
	t.Cleanup(func() { git.DoctorMapNodeCap = old })
}

// TestDoctorObjectTree pins sort order, byte sums and the empty nil
// contract.
func TestDoctorObjectTree(t *testing.T) {
	if got := git.DoctorObjectTree(nil); got != nil {
		t.Fatalf("nil rows = %+v, want nil map", got)
	}
	if got := git.DoctorObjectTree([]git.DoctorBlob{}); got != nil {
		t.Fatalf("empty rows = %+v, want nil map", got)
	}

	rows := []git.DoctorBlob{
		{Path: "assets/video.bin", Size: 200},
		{Path: "assets/img/tiny", Size: 10},
		{Path: "docs/readme.md", Size: 50},
		{Path: "docs/aaa.md", Size: 50}, // file tie with readme.md: name asc
		{Path: "scratch.tmp", Size: 20},
		{Path: "beta/leaf", Size: 15},
		{Path: "alpha/leaf", Size: 15}, // dir tie with beta/: name asc
	}
	root := git.DoctorObjectTree(rows)
	if root == nil {
		t.Fatal("rows aggregated as nil")
	}
	if root.Name != "" || root.Path != "" {
		t.Fatalf("root identity: name=%q path=%q, want the empty seat", root.Name, root.Path)
	}
	if root.Bytes != 360 {
		t.Fatalf("root Bytes = %d, want 360 (200+10+50+50+20+15+15)", root.Bytes)
	}
	doctorMapAssertBytes(t, root)

	// Dir sort pin: size desc, equal weights in name order.
	if got := doctorMapNames(root.Children, func(n *git.DoctorMapNode) string { return n.Name }); len(got) == 0 ||
		got[0] != "assets" || got[1] != "docs" || got[2] != "alpha" || got[3] != "beta" || len(got) != 4 {
		t.Fatalf("root children = %v, want [assets docs alpha beta] — dirs size desc, ties by name", got)
	}
	// File sort pin: one root file, no tie to sort.
	if got := doctorMapNames(root.Files, func(f *git.DoctorMapFile) string { return f.Name }); len(got) != 1 || got[0] != "scratch.tmp" {
		t.Fatalf("root files = %v, want [scratch.tmp]", got)
	}

	// Nested dirs nest; the tie inside docs keeps aaa ahead of readme.
	docs := doctorMapChildOf(t, root, "docs")
	if docs.Bytes != 100 {
		t.Fatalf("docs Bytes = %d, want 100", docs.Bytes)
	}
	if got := doctorMapNames(docs.Files, func(f *git.DoctorMapFile) string { return f.Name }); len(got) != 2 ||
		got[0] != "aaa.md" || got[1] != "readme.md" {
		t.Fatalf("docs files = %v, want [aaa.md readme.md] — size tie, name asc", got)
	}
	if f := doctorMapFileOf(t, docs, "readme.md"); f.Path != "docs/readme.md" {
		t.Fatalf("readme.md Path = %q, want the full object path", f.Path)
	}
	assets := doctorMapChildOf(t, root, "assets")
	if got := doctorMapNames(assets.Children, func(n *git.DoctorMapNode) string { return n.Name }); len(got) != 1 || got[0] != "img" {
		t.Fatalf("assets children = %v, want [img]", got)
	}
	if img := doctorMapChildOf(t, assets, "img"); img.Bytes != 10 {
		t.Fatalf("img Bytes = %d, want 10 (its own tiny row)", img.Bytes)
	}
	if f := doctorMapFileOf(t, assets, "video.bin"); f.Size != 200 || f.Path != "assets/video.bin" {
		t.Fatalf("video.bin = %+v", f)
	}
}

// TestDoctorObjectTreeDedupe pins one row per path and directory wins.
func TestDoctorObjectTreeDedupe(t *testing.T) {
	root := git.DoctorObjectTree([]git.DoctorBlob{
		{Path: "dup/one", Size: 100},
		{Path: "dup/one", Size: 40},
		{Path: "dup/one", Size: 70},
	})
	if root.Bytes != 100 {
		t.Fatalf("deduped root Bytes = %d, want 100 (the largest row wins)", root.Bytes)
	}
	if root.Files != nil {
		t.Fatalf("dup/one sits in a folder that holds a subtree: %d files at root", len(root.Files))
	}
	dup := doctorMapChildOf(t, root, "dup")
	if got := doctorMapNames(dup.Files, func(f *git.DoctorMapFile) string { return f.Name }); len(got) != 1 || got[0] != "one" {
		t.Fatalf("dup files = %v, want exactly [one]", got)
	}
	if f := doctorMapFileOf(t, dup, "one"); f.Size != 100 {
		t.Fatalf("one Size = %d, want 100", f.Size)
	}

	// A blob and tree at one path: the directory wins.
	root = git.DoctorObjectTree([]git.DoctorBlob{
		{Path: "a/b", Size: 100},
		{Path: "a/b/c", Size: 5},
	})
	if root.Bytes != 5 {
		t.Fatalf("anomaly root Bytes = %d, want 5 (the blob row dropped under the tree)", root.Bytes)
	}
	ab := doctorMapChildOf(t, root, "a")
	if ab.Files != nil || len(ab.Children) != 1 || ab.Children[0].Name != "b" {
		t.Fatalf("anomaly shape wrong: %+v", ab)
	}
	doctorMapAssertBytes(t, root)
}

// TestDoctorObjectTreeCapFold pins the budget fold.
func TestDoctorObjectTreeCapFold(t *testing.T) {
	rows := []git.DoctorBlob{}
	for _, d := range []string{"d0", "d1", "d2"} {
		for i := range 3 {
			rows = append(rows, git.DoctorBlob{Path: fmt.Sprintf("%s/f%d", d, i), Size: 10})
		}
	}
	rows = append(rows,
		git.DoctorBlob{Path: "m0", Size: 1},
		git.DoctorBlob{Path: "m1", Size: 1},
		git.DoctorBlob{Path: "m2", Size: 1},
	)

	t.Run("folder fold", func(t *testing.T) {
		doctorMapLowerCap(t, 5)
		root := git.DoctorObjectTree(rows)
		if root == nil {
			t.Fatal("nil map under budget")
		}
		doctorMapAssertBytes(t, root)
		if root.Bytes != 93 {
			t.Fatalf("root Bytes = %d, want 93 — the fold hides bytes, it must not lose them", root.Bytes)
		}
		// The budget prices in display order; a subtree folds whole.
		got := doctorMapNames(root.Children, func(n *git.DoctorMapNode) string { return n.Name })
		if len(got) != 2 || got[0] != "d0" || got[1] != git.DoctorMapFoldName {
			t.Fatalf("children = %v, want [d0 …] with the fold appended last", got)
		}
		if fold := root.Children[len(root.Children)-1]; fold.Bytes != 60 {
			t.Fatalf("dir fold = %d bytes, want d1+d2's 60", fold.Bytes)
		}
		d0 := doctorMapChildOf(t, root, "d0")
		if got := doctorMapNames(d0.Files, func(f *git.DoctorMapFile) string { return f.Name }); len(got) != 3 ||
			got[0] != "f0" || got[1] != "f1" || got[2] != "f2" {
			t.Fatalf("d0 files = %v, want the fully priced prefix [f0 f1 f2]", got)
		}
		// Everything past the root's budget rides one file fold.
		if got := doctorMapNames(root.Files, func(f *git.DoctorMapFile) string { return f.Name }); len(got) != 1 || got[0] != git.DoctorMapFoldName {
			t.Fatalf("root files = %v, want a single …", got)
		}
	})

	t.Run("file fold at the exact boundary", func(t *testing.T) {
		doctorMapLowerCap(t, 13)
		root := git.DoctorObjectTree(rows)
		if root == nil {
			t.Fatal("nil map under budget")
		}
		doctorMapAssertBytes(t, root)
		// The partial fold at the root is the visible outcome.
		if got := doctorMapNames(root.Children, func(n *git.DoctorMapNode) string { return n.Name }); got != nil &&
			(len(got) != 3 || got[0] != "d0" || got[1] != "d1" || got[2] != "d2") {
			t.Fatalf("children = %v, want all three dirs intact", got)
		}
		rootFiles := doctorMapNames(root.Files, func(f *git.DoctorMapFile) string { return f.Name })
		if len(rootFiles) != 2 || rootFiles[0] != "m0" || rootFiles[1] != git.DoctorMapFoldName {
			t.Fatalf("root files = %v, want [m0 …]", rootFiles)
		}
		if root.Files[1].Size != 2 {
			t.Fatalf("file fold = %d bytes, want m1+m2's 2", root.Files[1].Size)
		}
		if root.Bytes != 93 {
			t.Fatalf("root Bytes = %d, want 93", root.Bytes)
		}
	})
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

// TestDoctorZetaMapObjects aggregates the HEAD-snapshot object set.
func TestDoctorZetaMapObjects(t *testing.T) {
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

	rep, err := b.Doctor(context.Background())
	if err != nil {
		t.Fatalf("doctor: %v", err)
	}
	if rep.Map == nil {
		t.Fatal("zeta Doctor lost rep.Map on a committed fixture")
	}
	if want := int64(6<<20) + 3 + 5 + 7; rep.Map.Bytes != want {
		t.Fatalf("zeta map Bytes = %d, want the HEAD snapshot's object bytes %d", rep.Map.Bytes, want)
	}
	doctorMapAssertBytes(t, rep.Map)
	if docs := doctorMapChildOf(t, rep.Map, "docs"); docs.Bytes != 15 || len(docs.Files) != 3 {
		t.Fatalf("docs dir = %+v, want 15 bytes over three small-file rows", docs)
	}

	// Findings keep their ≥5MB diet downstream of the full-row scan.
	c := doctorCheckOf(t, rep, git.DoctorLargeBlobs)
	if c.Status == git.DoctorOK || len(c.Findings) == 0 {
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

// TestDoctorMapObjectUnborn keeps Map nil on both backends.
func TestDoctorMapObjectUnborn(t *testing.T) {
	doctorHasGit(t)
	dir := t.TempDir()
	gitRun(t, dir, "init", "-q", "--initial-branch=main")
	gitRun(t, dir, "config", "user.name", "Tester")
	gitRun(t, dir, "config", "user.email", "tes***@example.com")
	grep := doctorRunGit(t, dir)
	if grep.Map != nil {
		t.Fatalf("unborn git Map = %+v, want nil", grep.Map)
	}
	// Git's du always answers while Blobs and Map stay nil.
	if grep.Summary == nil || grep.Summary.Blobs != nil {
		t.Fatalf("unborn git summary = %+v, want du-filled with Blobs nil", grep.Summary)
	}

	t.Setenv(zeta.ENV_ZETA_AUTHOR_NAME, "Tester")
	t.Setenv(zeta.ENV_ZETA_AUTHOR_EMAIL, "tes***@example.com")
	zb, err := git.OpenZetaBackend(newTestRepo(t))
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	defer zb.Close()
	rep, err := zb.Doctor(context.Background())
	if err != nil {
		t.Fatalf("zeta doctor: %v", err)
	}
	if rep.Map != nil {
		t.Fatalf("unborn zeta Map = %+v, want nil", rep.Map)
	}
	if rep.Summary != nil {
		t.Fatalf("unborn zeta summary = %+v, want nil", rep.Summary)
	}
}

// TestDoctorBlockCards checks both cards' shells and the seam outside.
func TestDoctorBlockCards(t *testing.T) {
	for _, dark := range []bool{true, false} {
		tr, tab, _ := openDoctorFlowSize(t, 1200, 800, doctorMapReport(), nil, nil)
		tr.SetDark(dark)
		waitDoctor(t, tab)
		pump(tr, 6)

		stage, ok := tr.Find("Doctor stage card")
		if !ok {
			t.Fatalf("dark=%v: the stage's block card is missing: %v", dark, tr.Texts())
		}
		panel, ok := tr.Find("Doctor panel card")
		if !ok {
			t.Fatalf("dark=%v: the panel's block card is missing: %v", dark, tr.Texts())
		}
		canvas, ok := tr.Find("Doctor map")
		if !ok {
			t.Fatalf("dark=%v: the stage card lost the map canvas: %v", dark, tr.Texts())
		}
		// The carded faces kept their tenants: the breadcrumb grows the
		// map fixture's root, the panel keeps the rerun verb and the tab
		// row (ui.Segmented's semantics untouched).
		if !tr.HasText("zeta-fixture") {
			t.Errorf("dark=%v: the stage card lost the breadcrumb's root: %v", dark, tr.Texts())
		}
		if !tr.HasText("Re-run check") || !tr.HasText("Largest") {
			t.Errorf("dark=%v: the panel card lost the dual-tab face: %v", dark, tr.Texts())
		}

		// The canvas sits in the card behind the plate's own 1px edge on
		// every side — the stage's blockGap margins live OUTSIDE the
		// plate, so the canvas must NOT read an 8px inset inside it (a
		// two-pixel slack buys the rounding).
		const slack = 2.0
		if d := canvas.X - stage.X; d < 0 || d > slack {
			t.Errorf("dark=%v: the canvas sits %.1f left of the stage card — an inset crept inside the plate", dark, d)
		}
		if d := stage.X + stage.W - (canvas.X + canvas.W); d < 0 || d > slack {
			t.Errorf("dark=%v: the canvas clears the stage card's right edge by %.1f — an inset crept inside the plate", dark, d)
		}
		// At the root the crumb is unmounted; the canvas tops the plate.
		if d := canvas.Y - stage.Y; d < 0 || d > slack {
			t.Errorf("dark=%v: the canvas sits %.1f under the plate's top — the root crumb came back", dark, d)
		}
		// And the crumb really is retired at the root: no ghost hit.
		if _, ok := tr.Find("Doctor focus "); ok {
			t.Errorf("dark=%v: the root crumb still mounts (the duplicate title's other face): %v", dark, tr.Texts())
		}
		// Bottom flush: no INSET — the canvas fills the card down to its
		// edge; the rim is the card's own margin against the window (the
		// G4 breathing, below).
		if d := stage.Y + stage.H - (canvas.Y + canvas.H); d < 0 || d > slack {
			t.Errorf("dark=%v: the canvas clears the stage card's bottom by %.1f — the bottom must stay flush", dark, d)
		}
		// The two cards' top margins ride level: both panes opened the
		// tab row's seam with the same margin, so their tops agree.
		if d := panel.Y - stage.Y; d < -slack || d > slack {
			t.Errorf("dark=%v: the panel card's top %.1f rides beside the stage's %.1f — the top seams disagree", dark, panel.Y, stage.Y)
		}
		// The two cards stand apart, never overlapping (the cards grew,
		// the split's panes still own them).
		if stage.X+stage.W > panel.X+slack {
			t.Errorf("dark=%v: the stage card (%.1f..%.1f) crosses the panel card at %.1f", dark, stage.X, stage.X+stage.W, panel.X)
		}
		// The panel and both cards seat on the window edges.
		sz := sizes()
		w32 := tr.Image().Bounds().Dx()
		t.Logf("doctor rects: stage %.1f..%.1f, panel %.1f..%.1f of w %d", stage.X, stage.X+stage.W, panel.X, panel.X+panel.W, w32)
		wantRight := sz.Pad + sz.HairlineW
		if d := float32(w32) - (panel.X + panel.W); d < wantRight-1 || d > wantRight+slack {
			t.Errorf("dark=%v: the panel card's right rim %.1f, want pad+border %.v +slack", dark, d, wantRight)
		}
		h32 := tr.Image().Bounds().Dy()
		wantBot := float32(h32) - sz.StatusH
		bottomRim := sz.Pad + sz.ChromeEdge + sz.HairlineW
		if d := wantBot - (stage.Y + stage.H); d < bottomRim-1 || d > bottomRim+slack {
			t.Errorf("dark=%v: the stage card's bottom rim %.1f, want %.v above the status bar", dark, d, bottomRim)
		}
		if d := wantBot - (panel.Y + panel.H); d < bottomRim-1 || d > bottomRim+slack {
			t.Errorf("dark=%v: the panel card's bottom rim %.1f, want %.v above the status bar", dark, d, bottomRim)
		}

		// The seam left of the stage card bares the shell floor: the
		// pixel two in from the plate's edge is the sunken tier (with at
		// most the block shadow's breath over it), never the card's
		// surface face — the float read's seam is the pixel test.
		tk := tokens(dark)
		img := tr.Image()
		x := int(stage.X) - 2
		y := int(stage.Y) + int(stage.H)/2
		if got := img.RGBAAt(x, y); pxIs(got, tk.Surface) {
			t.Errorf("dark=%v: the seam at (%d,%d) reads the surface face — the blockGap margin went missing", dark, x, y)
		}
	}
}

// TestDoctorBlockPNGCaptures writes the light/dark pair into
// /tmp/doctor-png (32/33) for the lead's pixel read — the float read's
// seam + corner + cast on BOTH cards, and the sunken canvas plate
// riding the stage card without a shadow of its own, are the human's
// call; the test only asserts the texted face landed and the capture
// is real (doctorPNG's own byte-size floor).
func TestDoctorBlockPNGCaptures(t *testing.T) {
	for _, dark := range []bool{false, true} {
		name := "32-doctor-stage-light.png"
		if dark {
			name = "33-doctor-stage-dark.png"
		}
		tr, tab, _ := openDoctorFlowSize(t, 1200, 800, doctorMapReport(), nil, nil)
		tr.SetDark(dark)
		waitDoctor(t, tab)
		pump(tr, 6)
		if !tr.HasText("zeta-fixture") || !tr.HasText("Re-run check") {
			t.Fatalf("dark=%v: the doctor face never landed: %v", dark, tr.Texts())
		}
		if _, ok := tr.Find("Doctor stage card"); !ok {
			t.Fatalf("dark=%v: the stage card's shell never showed", dark)
		}
		if _, ok := tr.Find("Doctor panel card"); !ok {
			t.Fatalf("dark=%v: the panel card's shell never showed", dark)
		}
		doctorPNG(t, tr, name)
	}
}

func TestDoctorRasterBakesAndCaches(t *testing.T) {
	rep := doctorMapReport()
	if rep.Map == nil {
		t.Fatalf("the fixture's map never landed")
	}
	tk := tokens(true)
	scene := bubble.BuildScene(rep.Map, "", bubble.Rect{W: 420, H: 300})
	if len(scene.Cells) == 0 {
		t.Fatalf("the fixture scene laid no cells")
	}
	tab := &workspaceTab{}

	bmp := doctorRasterFor(tab, scene, 420, 300, 1, tk, 1, true)
	if bmp == nil {
		t.Fatalf("the map never baked a bitmap")
	}
	r := tab.doctorRaster
	if r == nil || r.img == nil {
		t.Fatalf("the baked pixels did not stay referenced (the bitmap's source is weak)")
	}
	painted := 0
	for i := 3; i < len(r.img.Pix); i += 4 {
		if r.img.Pix[i] != 0 {
			painted++
		}
	}
	if painted < 1000 {
		t.Errorf("the baked map painted %d pixels — the fills never landed", painted)
	}
	// The first cell's centre wears its fill, not transparency.
	cx := int(scene.Cells[0].Center.X)
	cy := int(scene.Cells[0].Center.Y)
	if cx < 0 || cy < 0 || cx >= r.img.Bounds().Dx() || cy >= r.img.Bounds().Dy() {
		t.Fatalf("the first cell's centre (%d,%d) fell outside the bake", cx, cy)
	}
	if a := r.img.Pix[cy*r.img.Stride+4*cx+3]; a == 0 {
		t.Errorf("the first cell's centre baked transparent (centre %d,%d)", cx, cy)
	}

	// A key hit hands back the same bitmap (a frame does not re-rasterize).
	if again := doctorRasterFor(tab, scene, 420, 300, 1, tk, 1, true); again != bmp {
		t.Errorf("the same scene re-baked on a key hit")
	}

	// A different appearance re-bakes.
	if light := doctorRasterFor(tab, scene, 420, 300, 1, tokens(false), 1, false); light == bmp {
		t.Errorf("the light appearance reused the dark bake")
	}

	// A different box re-bakes.
	if resized := doctorRasterFor(tab, scene, 500, 300, 1, tk, 1, true); resized == bmp {
		t.Errorf("a resized stage reused the old bake")
	}
}

func TestDoctorRasterStrokeStaysThin(t *testing.T) {
	// The hidden leaf's hairline is a quad run, not a path mask; pin that
	// the stroke routine writes only a thin band, never a filled blob.
	img := image.NewRGBA(image.Rect(0, 0, 40, 40))
	poly := bubble.Polygon{{X: 8, Y: 8}, {X: 32, Y: 8}, {X: 32, Y: 32}, {X: 8, Y: 32}}
	doctorRasterStroke(img, poly, 1, 1, ui.RGB(255, 0, 0))
	inside := 0
	for i := 3; i < len(img.Pix); i += 4 {
		if img.Pix[i] != 0 {
			inside++
		}
	}
	// A 24x24 outline at 1px is ~96 pixels; anti-aliasing spreads each edge
	// across ~2 rows, so ~190; a filled square would be 576. The band is the
	// pin.
	if inside == 0 || inside > 300 {
		t.Errorf("the hairline painted %d pixels — want a thin outline, not a fill", inside)
	}
}

func TestDoctorFallbackRightInset(t *testing.T) {
	tr, tab, _ := openDoctorFlow(t, doctorWarnReport(), nil, nil)
	waitDoctor(t, tab)
	pump(tr, 4)
	rr, ok := tr.Find("Re-run the health checks")
	if !ok {
		t.Fatalf("the fallback's rerun never showed: %v", tr.Texts())
	}
	card, ok := tr.Find("list column card")
	if !ok {
		t.Fatalf("the fallback's card never showed")
	}
	sz := sizes()
	// The card ends inside the doctor band's own pad; the rerun, inside
	// the top row's own pad. One DIP of slack for AA.
	if right := card.X + card.W; right > float32(tr.Image().Bounds().Dx())-sz.Pad+1 {
		t.Errorf("the fallback card laid past the band's pad: right %.1f of %d",
			right, tr.Image().Bounds().Dx())
	}
	if rr.X+rr.W > card.X+card.W-sz.Pad+1 {
		t.Errorf("the rerun clipped at the card's rim: %.1f..%.1f of card %.1f..%.1f",
			rr.X, rr.X+rr.W, card.X, card.X+card.W)
	}
	_ = tab
}

// doctorFakeBackend answers with a hand-built report and blocks on demand.
type doctorFakeBackend struct {
	git.RepoBackend
	mu       sync.Mutex
	rep      git.DoctorReport
	err      error
	hold     chan struct{}
	runs     int
	gcRuns   int
	ignDirs  []string
	fetRuns  int
	abtRuns  int
	canAbort bool
	verbHold chan struct{}
}

func (f *doctorFakeBackend) Doctor(ctx context.Context) (git.DoctorReport, error) {
	f.mu.Lock()
	f.runs++
	rep, err := f.rep, f.err
	hold := f.hold
	f.mu.Unlock()
	if hold != nil {
		select {
		case <-hold:
		case <-time.After(10 * time.Second): // never wedge the suite on a lost release
		}
	}
	return rep, err
}

// Each verb counts its runs and honors the hold channel.
func (f *doctorFakeBackend) holdVerb() {
	f.mu.Lock()
	hold := f.verbHold
	f.mu.Unlock()
	if hold != nil {
		select {
		case <-hold:
		case <-time.After(10 * time.Second):
		}
	}
}

func (f *doctorFakeBackend) DoctorGC(ctx context.Context) error {
	f.holdVerb()
	f.mu.Lock()
	f.gcRuns++
	f.mu.Unlock()
	return nil
}
func (f *doctorFakeBackend) DoctorIgnore(ctx context.Context, dirs []string) error {
	f.holdVerb()
	f.mu.Lock()
	f.ignDirs = append(f.ignDirs, dirs...)
	f.mu.Unlock()
	return nil
}
func (f *doctorFakeBackend) DoctorFetch(ctx context.Context) error {
	f.holdVerb()
	f.mu.Lock()
	f.fetRuns++
	f.mu.Unlock()
	return nil
}
func (f *doctorFakeBackend) DoctorAbort(ctx context.Context) error {
	f.holdVerb()
	f.mu.Lock()
	f.abtRuns++
	f.mu.Unlock()
	return nil
}
func (f *doctorFakeBackend) CanDoctorAbort() bool {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.canAbort
}

func (f *doctorFakeBackend) setHold(ch chan struct{}) {
	f.mu.Lock()
	f.hold = ch
	f.mu.Unlock()
}

func (f *doctorFakeBackend) setVerbHold(ch chan struct{}) {
	f.mu.Lock()
	f.verbHold = ch
	f.mu.Unlock()
}

func (f *doctorFakeBackend) counts() (gc, fet, abt int, dirs []string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.gcRuns, f.fetRuns, f.abtRuns, append([]string(nil), f.ignDirs...)
}

func (f *doctorFakeBackend) count() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.runs
}

// git.DoctorSummary is the map face's du pair and oversized blob fixture.
func doctorWarnSummary() *git.DoctorSummary {
	return &git.DoctorSummary{
		StoreBytes:    342 << 20,
		WorktreeBytes: 12 << 20,
		Blobs: []git.DoctorBlob{
			{Path: "assets/video.mp4", Size: 96 << 20},
			{Path: "assets/demo.mov", Size: 74 << 20},
			{Path: "assets/design-export.png", Size: 48 << 20},
		},
	}
}

// doctorWarnReport covers every status voice plus the action buttons.
func doctorWarnReport() git.DoctorReport {
	return git.DoctorReport{Summary: doctorWarnSummary(), Checks: []git.DoctorCheck{
		git.DoctorCheckOK(git.DoctorLargeBlobs, []git.DoctorFinding{{
			Severity: git.DoctorWarn,
			Title:    "3 files exceed 5MB (218MB total)",
			Detail:   "assets/video.mp4 · 96MB\nassets/demo.mov · 74MB\nassets/design-export.png · 48MB",
			Advice:   "Move these files into Git LFS (see the LFS check), or remove them from history and rewrite the refs.",
		}}),
		git.DoctorCheckOK(git.DoctorBloat, []git.DoctorFinding{{
			Severity: git.DoctorInfo,
			Title:    ".git takes 342MB",
			Detail:   "packfiles 12 · loose objects 310",
			Advice:   "git gc can reclaim loose objects from history.",
			Action:   &git.DoctorAction{Kind: git.DoctorActionGC},
		}}),
		git.DoctorCheckOK(git.DoctorResidue, nil),
		git.DoctorCheckOK(git.DoctorIgnoreDirs, []git.DoctorFinding{{
			Severity: git.DoctorInfo,
			Title:    "33 untracked files clustered in build/",
			Detail:   "build/",
			Advice:   "Add build/ to .gitignore, or archive and move it.",
			Action:   &git.DoctorAction{Kind: git.DoctorActionIgnore, Target: "build"},
		}}),
		git.DoctorCheckOK(git.DoctorIdent, nil),
		git.DoctorCheckOK(git.DoctorRemote, []git.DoctorFinding{{
			Severity: git.DoctorWarn,
			Title:    "62 ahead, 12 behind the remote",
			Detail:   "origin/main",
			Advice:   "Push and pull once to bring the branch back in sync.",
			Action:   &git.DoctorAction{Kind: git.DoctorActionFetch},
		}}),
		git.DoctorCheckOK(git.DoctorLFS, nil),
	}}
}

// doctorVerbsReport covers the four verb kinds with abort gated.
func doctorVerbsReport() git.DoctorReport {
	return git.DoctorReport{Summary: doctorWarnSummary(), Checks: []git.DoctorCheck{
		git.DoctorCheckOK(git.DoctorBloat, []git.DoctorFinding{{
			Severity: git.DoctorInfo,
			Title:    ".git takes 342MB",
			Detail:   "packfiles 12 · loose objects 310",
			Advice:   "git gc can reclaim loose objects from history.",
			Action:   &git.DoctorAction{Kind: git.DoctorActionGC},
		}}),
		git.DoctorCheckOK(git.DoctorResidue, []git.DoctorFinding{{
			Severity: git.DoctorWarn,
			Title:    "rebase in progress",
			Detail:   ".git/rebase-merge",
			Advice:   "Abort or continue the rebase; keep the in-progress state.",
			Action:   &git.DoctorAction{Kind: git.DoctorActionAbort},
		}}),
		git.DoctorCheckOK(git.DoctorIgnoreDirs, []git.DoctorFinding{{
			Severity: git.DoctorInfo,
			Title:    "33 untracked files clustered in build/",
			Detail:   "build/",
			Advice:   "Add build/ to .gitignore, or archive and move it.",
			Action:   &git.DoctorAction{Kind: git.DoctorActionIgnore, Target: "build"},
		}}),
		git.DoctorCheckOK(git.DoctorRemote, []git.DoctorFinding{{
			Severity: git.DoctorWarn,
			Title:    "62 ahead, 12 behind the remote",
			Detail:   "origin/main",
			Advice:   "Push and pull once to bring the branch back in sync.",
			Action:   &git.DoctorAction{Kind: git.DoctorActionFetch},
		}}),
	}}
}

// doctorCleanReport is the all-clean sweep.
func doctorCleanReport() git.DoctorReport {
	return git.DoctorReport{Checks: []git.DoctorCheck{
		git.DoctorCheckOK(git.DoctorLargeBlobs, nil),
		git.DoctorCheckOK(git.DoctorBloat, nil),
		git.DoctorCheckOK(git.DoctorResidue, nil),
		git.DoctorCheckOK(git.DoctorIgnoreDirs, nil),
		git.DoctorCheckOK(git.DoctorIdent, nil),
		git.DoctorCheckOK(git.DoctorRemote, nil),
		git.DoctorCheckOK(git.DoctorLFS, nil),
	}}
}

// openDoctorFlow boots the git fixture with the Doctor view showing.
func openDoctorFlow(t *testing.T, rep git.DoctorReport, err error, hold chan struct{}) (*ui.Tester, *workspaceTab, *doctorFakeBackend) {
	t.Helper()
	return openDoctorFlowSize(t, 1100, 720, rep, err, hold)
}

// openDoctorFlowSize runs the flow at an explicit window size.
func openDoctorFlowSize(t *testing.T, w, h int, rep git.DoctorReport, err error, hold chan struct{}) (*ui.Tester, *workspaceTab, *doctorFakeBackend) {
	t.Helper()
	if _, lookErr := exec.LookPath("git"); lookErr != nil {
		t.Skip("git not installed")
	}
	dir := scratchGitRepo(t, map[string]string{"main.go": "package main\n"})
	resetAppState()
	tr := ui.NewTester(app.view, w, h)
	tr.SetDark(true)
	if openErr := app.openTab(dir); openErr != nil {
		t.Fatalf("open: %v", openErr)
	}
	tab := app.tab()
	tab.mu.Lock()
	fake := &doctorFakeBackend{RepoBackend: tab.backend, rep: rep, err: err, hold: hold}
	tab.backend = fake
	tab.viewSel = viewDoctor
	tab.mu.Unlock()
	// Clear a staged doctor ask from a previous test.
	app.mu.Lock()
	app.confirmDoctor = false
	app.mu.Unlock()
	t.Cleanup(resetAppState)
	pump(tr, 4)
	return tr, tab, fake
}

// waitDoctor pumps until a sweep has landed and nothing is running.
func waitDoctor(t *testing.T, tab *workspaceTab) {
	t.Helper()
	deadline := time.Now().Add(slowWait(8 * time.Second))
	for time.Now().Before(deadline) {
		tab.mu.Lock()
		loaded, busy := tab.doctorLoaded, tab.doctorBusy
		tab.mu.Unlock()
		if loaded && !busy {
			return
		}
		time.Sleep(20 * time.Millisecond)
	}
	t.Fatal("the doctor report never landed")
}

// doctorPNG writes one probe PNG for the human reviewer.
func doctorPNG(t *testing.T, tr *ui.Tester, name string) {
	t.Helper()
	dir := "/tmp/doctor-png"
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dir, name)
	f, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := png.Encode(f, tr.Image()); err != nil {
		t.Fatal(err)
	}
	if err := f.Close(); err != nil {
		t.Fatal(err)
	}
	st, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if st.Size() < 2000 {
		t.Errorf("%s: the capture looks empty (%d bytes)", name, st.Size())
	}
}

// TestDoctorUIWarnSummary checks the summary line and lazy sweep.
func TestDoctorUIWarnSummary(t *testing.T) {
	tr, tab, fake := openDoctorFlow(t, doctorWarnReport(), nil, nil)
	_ = tab
	waitDoctor(t, tab)
	pump(tr, 4)
	if !tr.HasText("DOCTOR") {
		t.Errorf("the Doctor view never became the header: %v", tr.Texts())
	}
	if !tr.HasText("2 to fix · 2 notices") {
		t.Errorf("the summary line lost its counts: %v", tr.Texts())
	}
	if !tr.HasText("Large files in history") || !tr.HasText("Remote health") {
		t.Errorf("the warn sections lost their titles: %v", tr.Texts())
	}
	if !tr.HasText("LFS configuration") {
		t.Errorf("the git-only lfs check never showed: %v", tr.Texts())
	}
	// The once-guard: more frames never re-run the sweep.
	runs := fake.count()
	pump(tr, 8)
	if fake.count() != runs {
		t.Errorf("the sweep re-ran itself: %d then %d", runs, fake.count())
	}
	doctorPNG(t, tr, "01-summary-warn.png")
}

// TestDoctorUITerminalG2 checks the doctor page mounts no terminal.
func TestDoctorUITerminalG2(t *testing.T) {
	tr, tab, _ := openDoctorFlow(t, doctorWarnReport(), nil, nil)
	waitDoctor(t, tab)
	app.termOpen = true
	app.termCollapsed = false
	app.termZoom = false
	app.midH = 260
	pump(tr, 6)
	if _, ok := tr.Find("Terminal card"); ok {
		t.Errorf("the doctor page still shows the open seat: %v", tr.Texts())
	}
	if !app.termOpen || app.termZoom || app.termCollapsed || app.midH != 260 {
		t.Fatalf("the doctor visibility touched the state machine: open %v / bar %v / zoom %v / midH %v",
			app.termOpen, app.termCollapsed, app.termZoom, app.midH)
	}
	doctorPNG(t, tr, "g2-terminal-hidden.png")
	// The collapsed thin bar hides with the panel.
	app.termCollapsed = true
	pump(tr, 6)
	if _, ok := tr.Find("Terminal bar"); ok {
		t.Errorf("the doctor page still shows the thin bar: %v", tr.Texts())
	}
	// leaving the doctor restores the seat from the kept values.
	tab.viewSel = viewChanges
	app.termCollapsed = false
	pump(tr, 6)
	if _, ok := tr.Find("Terminal card"); !ok {
		t.Errorf("leaving the doctor lost the seat: %v", tr.Texts())
	}
	if !app.termOpen {
		t.Errorf("the round trip closed the panel: open %v", app.termOpen)
	}
}

// TestDoctorUICleanReport collapses the face to the success note.
func TestDoctorUICleanReport(t *testing.T) {
	tr, tab, _ := openDoctorFlow(t, doctorCleanReport(), nil, nil)
	_ = tab
	waitDoctor(t, tab)
	pump(tr, 4)
	if !tr.HasText("Repository is healthy; all checks pass") {
		t.Errorf("the clean report lost its success note: %v", tr.Texts())
	}
	if !tr.HasText("Re-run check") {
		t.Errorf("the rerun button vanished on the clean face: %v", tr.Texts())
	}
	doctorPNG(t, tr, "02-clean.png")
}

// TestDoctorUILoadingFace keeps the sweep busy for the skeleton.
func TestDoctorUILoadingFace(t *testing.T) {
	hold := make(chan struct{})
	tr, tab, fake := openDoctorFlow(t, doctorWarnReport(), nil, hold)
	if fake.count() != 1 {
		t.Fatalf("the lazy sweep never started: %d runs", fake.count())
	}
	tab.mu.Lock()
	busy, loaded := tab.doctorBusy, tab.doctorLoaded
	tab.mu.Unlock()
	if !busy || loaded {
		t.Fatalf("no honest in-flight face: busy=%v loaded=%v", busy, loaded)
	}
	if !tr.HasText("Re-run check") {
		t.Errorf("the pinned rerun vanished under the skeleton: %v", tr.Texts())
	}
	doctorPNG(t, tr, "03-loading.png")
	// The shimmer probe captures the skeleton mid-sweep.
	doctorPNG(t, tr, "10-shimmer.png")
	close(hold)
	waitDoctor(t, tab)
	pump(tr, 4)
	if !tr.HasText("2 to fix · 2 notices") {
		t.Errorf("the released sweep never landed: %v", tr.Texts())
	}
}

// TestDoctorUILongAdviceWrap wraps long CJK advice without clipping.
func TestDoctorUILongAdviceWrap(t *testing.T) {
	rep := doctorWarnReport()
	rep.Checks = rep.Checks[:1] // one check, one finding: the wrapping is the face
	f := rep.Checks[0].Findings[0]
	f.Advice = strings.Repeat("Move these files into Git LFS, or remove them from history. ", 10)
	f.Detail = strings.Repeat("assets/video·track-one-large-export.mp4 · 96MB；", 6)
	rep.Checks[0].Findings = []git.DoctorFinding{f}
	tr, tab, _ := openDoctorFlow(t, rep, nil, nil)
	waitDoctor(t, tab)
	pump(tr, 4)
	if !tr.HasText("Large files in history") {
		t.Errorf("the single warn section lost its title: %v", tr.Texts())
	}
	doctorPNG(t, tr, "04-long-advice.png")
}

// TestDoctorUIRerunRunning drives a second sweep over a landed report.
func TestDoctorUIRerunRunning(t *testing.T) {
	tr, tab, fake := openDoctorFlow(t, doctorWarnReport(), nil, nil)
	waitDoctor(t, tab)
	if runs := fake.count(); runs != 1 {
		t.Fatalf("the first sweep ran %d times", runs)
	}
	hold := make(chan struct{})
	fake.setHold(hold)
	if err := tr.Click("Re-run the health checks"); err != nil {
		t.Fatalf("rerun click: %v", err)
	}
	deadline := time.Now().Add(slowWait(8 * time.Second))
	for time.Now().Before(deadline) {
		tab.mu.Lock()
		busy := tab.doctorBusy
		tab.mu.Unlock()
		if busy {
			break
		}
		tr.Frame()
		time.Sleep(10 * time.Millisecond)
	}
	pump(tr, 3)
	if runs := fake.count(); runs != 2 {
		t.Fatalf("the rerun's sweep ran %d times", runs)
	}
	tab.mu.Lock()
	busy := tab.doctorBusy
	tab.mu.Unlock()
	if !busy {
		t.Fatal("the rerun never showed its in-flight face")
	}
	doctorPNG(t, tr, "05-rerun-running.png")
	close(hold)
	waitDoctor(t, tab)
}

// waitDoctorActing waits until a verb is in flight.
func waitDoctorActing(t *testing.T, tab *workspaceTab, tr *ui.Tester) {
	t.Helper()
	deadline := time.Now().Add(slowWait(8 * time.Second))
	for time.Now().Before(deadline) {
		tab.mu.Lock()
		acting := tab.doctorActing
		tab.mu.Unlock()
		if acting {
			return
		}
		tr.Frame()
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatal("the verb never took the busy channel")
}

// TestDoctorUIVerbButtons checks every verb button and abort gating.
func TestDoctorUIVerbButtons(t *testing.T) {
	tr, tab, fake := openDoctorFlow(t, doctorVerbsReport(), nil, nil)
	waitDoctor(t, tab)
	pump(tr, 4)
	// Read buttons by accessible names, not by advice text.
	for _, name := range []string{"Doctor Clean up", "Doctor Add to ignore", "Doctor Fetch"} {
		if _, ok := tr.Access(name); !ok {
			t.Errorf("%s lost its trailing button: %v", name, tr.Texts())
		}
	}
	if _, ok := tr.Access("Doctor Abort"); ok {
		t.Errorf("abort rendered while the backend won't honor it: %v", tr.Texts())
	}
	// The capability bit flips on: Abort appears only then.
	fake.mu.Lock()
	fake.canAbort = true
	fake.mu.Unlock()
	pump(tr, 4)
	if _, ok := tr.Access("Doctor Abort"); !ok {
		t.Errorf("abort never appeared with the backend honoring it: %v", tr.Texts())
	}
	doctorPNG(t, tr, "06-actions.png")
}

// TestDoctorUIConfirmCopy checks the confirm copy and automatic re-check.
func TestDoctorUIConfirmCopy(t *testing.T) {
	tr, tab, fake := openDoctorFlow(t, doctorVerbsReport(), nil, nil)
	waitDoctor(t, tab)
	pump(tr, 4)
	// Ignore's ask uses the finding's target.
	if err := tr.Click("Doctor Add to ignore"); err != nil {
		t.Fatalf("ignore verb click: %v", err)
	}
	pump(tr, 2)
	if !tr.HasText("Add `build/` to the root .gitignore? Untracked files under it will leave the changes list.") {
		t.Errorf("the ignore ask lost its pinned copy: %v", tr.Texts())
	}
	if gc, _, _, dirs := fake.counts(); gc != 0 || len(dirs) != 0 {
		t.Fatalf("the ask itself ran the verb: gc=%d dirs=%v", gc, dirs)
	}
	// Cancel answers nothing.
	if err := tr.Click("Cancel"); err != nil {
		t.Fatalf("cancel click: %v", err)
	}
	pump(tr, 2)
	if app.confirmDoctor {
		t.Error("cancel left the doctor ask open")
	}
	// The gc ask rides the dialog to the run: toast + automatic re-check.
	before := fake.count()
	if err := tr.Click("Doctor Clean up"); err != nil {
		t.Fatalf("gc verb click: %v", err)
	}
	pump(tr, 2)
	if !tr.HasText("Run garbage collection? It packs loose objects and drops unreferenced ones; this can take seconds to minutes.") {
		t.Errorf("the gc ask lost its pinned copy: %v", tr.Texts())
	}
	doctorPNG(t, tr, "07-confirm.png")
	if err := tr.Click("Clean up"); err != nil {
		t.Fatalf("dialog confirm click: %v", err)
	}
	waitDoctor(t, tab) // the post-verb re-check's own sweep landing
	pump(tr, 3)
	gc, _, _, dirs := fake.counts()
	if gc != 1 {
		t.Errorf("the confirmed gc ran %d times", gc)
	}
	if len(dirs) != 0 {
		t.Errorf("cancel's ask leaked into a run: dirs=%v", dirs)
	}
	if fake.count() != before+1 {
		t.Errorf("the automatic re-check never ran: %d then %d", before, fake.count())
	}
	if !tr.HasText("Garbage collection finished") {
		t.Errorf("the §9 success toast never showed: %v", tr.Texts())
	}
	if app.confirmDoctor {
		t.Error("the confirmed ask never closed")
	}
}

// TestDoctorUIBusyChannel checks one busy bit disables every verb.
func TestDoctorUIBusyChannel(t *testing.T) {
	tr, tab, fake := openDoctorFlow(t, doctorVerbsReport(), nil, nil)
	waitDoctor(t, tab)
	pump(tr, 4)
	fake.mu.Lock()
	fake.canAbort = true
	fake.mu.Unlock()
	pump(tr, 2)
	// The hold keeps gc in flight after the confirm.
	hold := make(chan struct{})
	fake.setVerbHold(hold)
	if err := tr.Click("Doctor Clean up"); err != nil {
		t.Fatalf("gc verb click: %v", err)
	}
	pump(tr, 2)
	if err := tr.Click("Clean up"); err != nil {
		t.Fatalf("dialog confirm click: %v", err)
	}
	waitDoctorActing(t, tab, tr)
	pump(tr, 2)
	// The report stayed put under the acting verb.
	if !tr.HasText(".git takes 342MB") {
		t.Errorf("the acting verb wiped the report to a skeleton: %v", tr.Texts())
	}
	// Re-run check is disabled off the same bit.
	if a, ok := tr.AccessByRole(ui.RoleButton, "Re-run the health checks"); !ok || !a.Disabled {
		t.Errorf("the rerun never disabled while a verb ran: ok=%v", ok)
	}
	for _, name := range []string{"Doctor Clean up", "Doctor Add to ignore", "Doctor Abort", "Doctor Fetch"} {
		if a, ok := tr.AccessByRole(ui.RoleButton, name); !ok || !a.Disabled {
			t.Errorf("%s never disabled while a verb ran: ok=%v", name, ok)
		}
	}
	close(hold)
	waitDoctor(t, tab) // the post-verb re-check lands
	pump(tr, 3)
	if a, ok := tr.AccessByRole(ui.RoleButton, "Re-run the health checks"); !ok || a.Disabled {
		t.Errorf("the rerun never came back after the verb drained: ok=%v", ok)
	}
}

// ---- the bubble map stage ----

// doctorMapTree is a small map fixture with families and hidden cells.
func doctorMapTree() *git.DoctorMapNode {
	const mb = 1 << 20
	return &git.DoctorMapNode{
		Name:  "zeta-fixture",
		Path:  "",
		Bytes: 346 * mb,
		Children: []*git.DoctorMapNode{
			{
				Name:  "assets",
				Path:  "assets",
				Bytes: 146 * mb,
				Files: []*git.DoctorMapFile{
					{Name: "video.mp4", Path: "assets/video.mp4", Size: 96 * mb},
					{Name: "demo.mov", Path: "assets/demo.mov", Size: 50 * mb, Ignored: true},
				},
			},
			{
				Name:  "src",
				Path:  "src",
				Bytes: 50 * mb,
				Files: []*git.DoctorMapFile{
					{Name: "main.go", Path: "src/main.go", Size: 30 * mb},
					{Name: "util.go", Path: "src/util.go", Size: 20 * mb},
				},
			},
			{
				Name:  "build",
				Path:  "build",
				Bytes: 100 * mb,
				Files: []*git.DoctorMapFile{
					{Name: "cache.bin", Path: "build/cache.bin", Size: 100 * mb, Ignored: true},
				},
				Ignored: true,
			},
		},
	}
}

// doctorMapReport attaches the fixture map to the warn sweep.
func doctorMapReport() git.DoctorReport {
	rep := doctorWarnReport()
	rep.Map = doctorMapTree()
	return rep
}

// doctorMapScene fetches the cached scene for the current focus.
func doctorMapScene(t *testing.T, tab *workspaceTab) (*bubble.Scene, string) {
	t.Helper()
	tab.mu.Lock()
	defer tab.mu.Unlock()
	focus := tab.doctorFocusPath
	for k, s := range tab.doctorSceneCache {
		if k.focus == focus {
			return s, focus
		}
	}
	return nil, focus
}

// doctorMapCell fetches one cell by worktree path.
func doctorMapCell(t *testing.T, tab *workspaceTab, path string) (bubble.Cell, bool) {
	t.Helper()
	scene, _ := doctorMapScene(t, tab)
	if scene == nil {
		return bubble.Cell{}, false
	}
	for i := range scene.Cells {
		if scene.Cells[i].Path == path {
			return scene.Cells[i], true
		}
	}
	return bubble.Cell{}, false
}

// doctorMapHidden asks the painter's hidden-voice override for a cell.
func doctorMapHidden(t *testing.T, tab *workspaceTab, path string) bool {
	t.Helper()
	scene, _ := doctorMapScene(t, tab)
	if scene == nil {
		return false
	}
	for i := range scene.Cells {
		if scene.Cells[i].Path == path {
			return bubble.CellHidden(scene, i)
		}
	}
	t.Fatalf("the scene never grew a cell for %q", path)
	return false
}

// doctorMapPointIn finds a window point hitting only one cell.
func doctorMapPointIn(t *testing.T, tr *ui.Tester, tab *workspaceTab, path string) (float32, float32) {
	t.Helper()
	scene, _ := doctorMapScene(t, tab)
	idx := -1
	if scene != nil {
		for i := range scene.Cells {
			if scene.Cells[i].Path == path {
				idx = i
				break
			}
		}
	}
	if scene == nil || idx < 0 {
		t.Fatalf("the scene never grew a cell for %q", path)
	}
	b := bubble.Bounds(scene.Cells[idx].Raw)
	rect, ok := tr.Find("Doctor map")
	if !ok {
		t.Fatal("the bubble stage never mounted")
	}
	for x := b.MinX() + 4; x < b.MaxX(); x += 6 {
		for y := b.MinY() + 4; y < b.MaxY(); y += 6 {
			chain := scene.Hit(bubble.Point{X: float64(x), Y: float64(y)})
			if len(chain) == 1 && chain[0] == idx {
				return rect.X + float32(x), rect.Y + float32(y)
			}
		}
	}
	t.Fatalf("the %q cell never exposed a bare point to click", path)
	return 0, 0
}

// doctorMapCenter returns a cell's window position.
func doctorMapCenter(t *testing.T, tr *ui.Tester, tab *workspaceTab, path string) (float32, float32) {
	t.Helper()
	cell, ok := doctorMapCell(t, tab, path)
	if !ok {
		t.Fatalf("the scene never grew a cell for %q", path)
	}
	rect, ok := tr.Find("Doctor map")
	if !ok {
		t.Fatal("the bubble stage never mounted")
	}
	return rect.X + float32(cell.Center.X), rect.Y + float32(cell.Center.Y)
}

// TestDoctorUIBubbleMap checks the stage, breadcrumb and findings.
func TestDoctorUIBubbleMap(t *testing.T) {
	tr, tab, _ := openDoctorFlowSize(t, 1200, 800, doctorMapReport(), nil, nil)
	waitDoctor(t, tab)
	pump(tr, 6)
	rect, ok := tr.Find("Doctor map")
	if !ok || rect.W < 400 || rect.H < 300 {
		t.Fatalf("the bubble stage never took its full-bleed face: %v %v", ok, rect)
	}
	scene, _ := doctorMapScene(t, tab)
	if scene == nil {
		t.Fatal("the stage never cached a scene")
	}
	if len(scene.Top) != 3 {
		t.Fatalf("the root scene grew %d top cells, want 3: %d cells", len(scene.Top), len(scene.Cells))
	}
	// Family slots follow the table; the ignored file keeps the hidden
	// voice.
	for path, role := range map[string]bubble.ToneRole{
		"assets": bubble.RoleFamily,
		"src":    bubble.RoleFamily,
		"build":  bubble.RoleHidden,
	} {
		cell, ok := doctorMapCell(t, tab, path)
		if !ok {
			t.Fatalf("the scene lost the %q cell", path)
		}
		if cell.Tone.Role != role {
			t.Errorf("the %q cell spoke role %d, want %d", path, cell.Tone.Role, role)
		}
	}
	if !doctorMapHidden(t, tab, "assets/demo.mov") {
		t.Error("the ignored file never fell to the painter's hidden override")
	}
	if cell, _ := doctorMapCell(t, tab, "assets"); cell.Tone.Family != 0 {
		t.Errorf("the first family cell never took slot A: %d", cell.Tone.Family)
	}
	if cell, _ := doctorMapCell(t, tab, "src"); cell.Tone.Family != 1 {
		t.Errorf("the second family cell never took slot B: %d", cell.Tone.Family)
	}
	if !tr.HasText("zeta-fixture") {
		t.Errorf("the breadcrumb lost its root: %v", tr.Texts())
	}
	// The findings body is the Checks tab; Largest is the default while a map
	// stands.
	if !tr.HasText("Re-run check") || !tr.HasText("Largest") {
		t.Errorf("the panel column lost the doctor body: %v", tr.Texts())
	}
	if err := tr.Click("Checks"); err != nil {
		t.Fatalf("panel tab click: %v", err)
	}
	pump(tr, 3)
	if !tr.HasText("Large files in history") {
		t.Errorf("the Checks tab lost the findings sections: %v", tr.Texts())
	}
	// The ring stays in the panel's ring row.
	if !tr.HasText("342 MiB") {
		t.Errorf("the ring lost its store size: %v", tr.Texts())
	}
	doctorPNG(t, tr, "12-bubble-map.png")
}

// TestDoctorUIBubbleHover checks the per-frame hover hit chain.
func TestDoctorUIBubbleHover(t *testing.T) {
	tr, tab, _ := openDoctorFlowSize(t, 1200, 800, doctorMapReport(), nil, nil)
	waitDoctor(t, tab)
	pump(tr, 6)
	// Off the map, nothing hovers.
	tab.mu.Lock()
	hover0 := tab.doctorHoverPath
	tab.mu.Unlock()
	if hover0 != "" {
		t.Fatalf("an idle pointer already hovered %q", hover0)
	}
	x, y := doctorMapCenter(t, tr, tab, "src")
	// The pointer picks the deepest cell under it.
	tr.Move(x, y)
	pump(tr, 3)
	tab.mu.Lock()
	hover := tab.doctorHoverPath
	tab.mu.Unlock()
	if hover == "" || !strings.HasPrefix(hover, "src") {
		t.Errorf("the pointer over src hovered %q", hover)
	}
	// A deeper point's center picks that child exactly.
	cx, cy := doctorMapCenter(t, tr, tab, "src/main.go")
	tr.Move(cx, cy)
	pump(tr, 3)
	tab.mu.Lock()
	if got := tab.doctorHoverPath; got != "src/main.go" {
		t.Errorf("the pointer over src/main.go hovered %q", got)
	}
	tab.mu.Unlock()
	doctorPNG(t, tr, "13-bubble-hover.png")
}

// TestDoctorUIBubbleDrill checks focus zoom, file open and root return.
func TestDoctorUIBubbleDrill(t *testing.T) {
	tr, tab, _ := openDoctorFlowSize(t, 1200, 800, doctorMapReport(), nil, nil)
	waitDoctor(t, tab)
	pump(tr, 6)
	// Drill into assets by clicking its rim.
	x, y := doctorMapPointIn(t, tr, tab, "assets")
	tr.ClickAt(x, y)
	pump(tr, 8)
	tab.mu.Lock()
	focus := tab.doctorFocusPath
	tab.mu.Unlock()
	if focus != "assets" {
		t.Fatalf("the dir click never zoomed: focus %q", focus)
	}
	if !tr.HasText("assets") {
		t.Errorf("the breadcrumb lost the drilled segment: %v", tr.Texts())
	}
	// The scene rebuilt for the focus: the file cells of assets only.
	if _, ok := doctorMapCell(t, tab, "assets/video.mp4"); !ok {
		t.Fatal("the drilled scene never carried the assets files")
	}
	if _, ok := doctorMapCell(t, tab, "src"); ok {
		t.Error("the drilled scene still carries the root's src cell")
	}
	// The Largest list follows the same focus as the stage.
	if !tr.HasText("video.mp4") || !tr.HasText("demo.mov") {
		t.Errorf("the Largest list missed the drilled folder's files: %v", tr.Texts())
	}
	if tr.HasText("util.go") || tr.HasText("main.go") {
		t.Errorf("the Largest list still lists a root-level sibling: %v", tr.Texts())
	}
	doctorPNG(t, tr, "14-bubble-drill.png")
	// The file cell opens the code tab synchronously.
	before := tab.activeFile
	x, y = doctorMapCenter(t, tr, tab, "assets/video.mp4")
	tr.ClickAt(x, y)
	pump(tr, 3)
	tab.mu.Lock()
	found := -1
	for i := range tab.openFiles {
		if tab.openFiles[i].kind == fileCode && tab.openFiles[i].path == "assets/video.mp4" {
			found = i
		}
	}
	if found < 0 {
		tab.mu.Unlock()
		t.Fatalf("the file click never opened the code tab: %v", tab.openFiles)
	}
	if tab.activeFile != found {
		active := tab.activeFile
		tab.mu.Unlock()
		t.Errorf("the code tab never activated: active %d, opened %d (was %d)", active, found, before)
	} else {
		tab.mu.Unlock()
	}
	// The root crumb walks back out.
	if err := tr.Click("zeta-fixture"); err != nil {
		t.Fatalf("root crumb click: %v", err)
	}
	pump(tr, 4)
	tab.mu.Lock()
	focus = tab.doctorFocusPath
	tab.mu.Unlock()
	if focus != "" {
		t.Errorf("the root crumb never walked back: focus %q", focus)
	}
	if _, ok := doctorMapCell(t, tab, "src"); !ok {
		t.Error("the root scene never came back after the walk-out")
	}
	// The root list shows its quiet empty note.
	if !tr.HasText("No direct files in this directory") {
		t.Errorf("the root's file-less folder lost its quiet note: %v", tr.Texts())
	}
}

// TestDoctorUIBubbleIgnored checks the ignored dir's hidden voice.
func TestDoctorUIBubbleIgnored(t *testing.T) {
	tr, tab, _ := openDoctorFlowSize(t, 1200, 800, doctorMapReport(), nil, nil)
	waitDoctor(t, tab)
	pump(tr, 6)
	cell, ok := doctorMapCell(t, tab, "build")
	if !ok {
		t.Fatal("the ignored dir never grew a cell")
	}
	if !cell.Ignored || cell.Tone.Role != bubble.RoleHidden {
		t.Errorf("the ignored cell lost its hidden voice: ignored=%v role=%d", cell.Ignored, cell.Tone.Role)
	}
	if !doctorMapHidden(t, tab, "build") {
		t.Error("the ignored cell does not read hidden through the painter's own judge")
	}
	// The ignored cell keeps its label.
	if cell.Label == nil || cell.Label.Name != "build" {
		t.Errorf("the ignored cell lost its label: %+v", cell.Label)
	}
	doctorPNG(t, tr, "15-bubble-ignored.png")
}

// TestDoctorUIBubbleNilMap checks the nil-map fallback never panics.
func TestDoctorUIBubbleNilMap(t *testing.T) {
	tr, tab, _ := openDoctorFlow(t, doctorWarnReport(), nil, nil)
	waitDoctor(t, tab)
	pump(tr, 4)
	if _, ok := tr.Find("Doctor map"); ok {
		t.Fatalf("a nil map still mounted the stage")
	}
	if !tr.HasText("DOCTOR") || !tr.HasText("Large files in history") {
		t.Errorf("the fallback face lost the doctor's own body: %v", tr.Texts())
	}
	if !tr.HasText("Re-run check") {
		t.Errorf("the fallback face lost the rerun: %v", tr.Texts())
	}
}

// TestDoctorUIRingZero checks both empty faces draw the zero ring.
func TestDoctorUIRingZero(t *testing.T) {
	t.Run("nil summary", func(t *testing.T) {
		rep := doctorWarnReport()
		rep.Summary = nil
		tr, tab, _ := openDoctorFlow(t, rep, nil, nil)
		waitDoctor(t, tab)
		pump(tr, 4)
		if !tr.HasText("—") {
			t.Errorf("the nil-Summary ring lost its zero dash: %v", tr.Texts())
		}
		if tr.HasText("Others") {
			t.Errorf("the nil Summary still rendered a map face: %v", tr.Texts())
		}
		if _, ok := tr.Access("Open diff assets/video.mp4"); ok {
			t.Errorf("the nil Summary still rendered tiles: %v", tr.Texts())
		}
	})
	t.Run("all-zero summary", func(t *testing.T) {
		rep := doctorCleanReport()
		rep.Summary = &git.DoctorSummary{}
		tr, tab, _ := openDoctorFlow(t, rep, nil, nil)
		waitDoctor(t, tab)
		pump(tr, 4)
		if !tr.HasText("—") {
			t.Errorf("the zero ring lost its dash: %v", tr.Texts())
		}
		if !tr.HasText("Repository is healthy; all checks pass") {
			t.Errorf("the clean voice lost its success note: %v", tr.Texts())
		}
		if tr.HasText("Others") {
			t.Errorf("the all-zero Summary still rendered a map face: %v", tr.Texts())
		}
		doctorPNG(t, tr, "09-ring-clean.png")
	})
}

// TestDoctorUIObjectMapReal retired with the strip map.

// ---- the panel column ----

// TestDoctorMapFiguresHelpers checks counts, largest and hot share.
func TestDoctorMapFiguresHelpers(t *testing.T) {
	const mb = 1 << 20
	tree := doctorMapTree()

	// File count includes real files recursively, ignored ones included.
	if got := doctorMapCountFiles(tree); got != 5 {
		t.Errorf("doctorMapCountFiles(root) = %d, want 5", got)
	}
	if assets := tree.Children[0]; assets.Name != "assets" || doctorMapCountFiles(assets) != 2 {
		t.Errorf("doctorMapCountFiles(assets) miscounted: %v", assets)
	}
	// The focus walk answers root, child, and nil for missing.
	if n := doctorMapNodeAt(tree, ""); n != tree {
		t.Error("doctorMapNodeAt(root, \"\") walked past the root")
	}
	if n := doctorMapNodeAt(tree, "src"); n != tree.Children[1] {
		t.Errorf("doctorMapNodeAt(src) landed elsewhere: %v", n)
	}
	if n := doctorMapNodeAt(tree, "gone/missing"); n != nil {
		t.Errorf("doctorMapNodeAt(missing) invented a node: %v", n)
	}
	if n := doctorMapNodeAt(nil, ""); n != nil {
		t.Error("doctorMapNodeAt(nil) panicked safe guardian, returned a node")
	}

	// The largest file of the subtree wins.
	f := doctorMapLargestFile(tree)
	if f == nil || f.Path != "build/cache.bin" || f.Size != 100*mb {
		t.Errorf("doctorMapLargestFile(root) = %v, want build/cache.bin at 100MiB", f)
	}
	if f := doctorMapLargestFile(tree.Children[0]); f == nil || f.Path != "assets/video.mp4" {
		t.Errorf("doctorMapLargestFile(assets) = %v, want assets/video.mp4", f)
	}

	// The hot share uses root totals, not the focus.
	share := doctorHotShare(tree)
	if want := float32(296.0 * mb / (346.0 * mb)); share < want-0.0001 || share > want+0.0001 {
		t.Errorf("doctorHotShare(root) = %f, want ~%f", share, want)
	}
	// The zero faces: an empty tree reads 0, no tree reads 0.
	if got := doctorHotShare(&git.DoctorMapNode{Name: "empty"}); got != 0 {
		t.Errorf("doctorHotShare(empty) = %f, want 0", got)
	}
	if got := doctorHotShare(nil); got != 0 {
		t.Errorf("doctorHotShare(nil) = %f, want 0", got)
	}
	// The figure's text: a bare zero at rest, one decimal elsewhere.
	if got := doctorHotShareText(0); got != "0%" {
		t.Errorf("doctorHotShareText(0) = %q, want 0%%", got)
	}
	if got := doctorHotShareText(296.0 / 346.0); got != "85.5%" {
		t.Errorf("doctorHotShareText(296/346) = %q, want 85.5%%", got)
	}

	// The folded bucket counts no real file.
	folded := &git.DoctorMapNode{
		Name:  "hoard",
		Bytes: 3 * mb,
		Children: []*git.DoctorMapNode{
			{Name: git.DoctorMapFoldName, Bytes: 2 * mb},
		},
		Files: []*git.DoctorMapFile{
			{Name: git.DoctorMapFoldName, Size: 2 * mb},
			{Name: "tiny.txt", Size: 12, Path: "hoard/tiny.txt"},
		},
	}
	if got := doctorMapCountFiles(folded); got != 1 {
		t.Errorf("the folded bucket lied about the count: %d, want 1", got)
	}
	if f := doctorMapLargestFile(folded); f == nil || f.Name != "tiny.txt" {
		t.Errorf("the folded bucket's aggregate won as a file: %v", f)
	}
	if got := doctorHotShare(folded); got != 0 {
		t.Errorf("the folded bucket's bytes counted as hot: %f", got)
	}
}

// TestDoctorMapFamilyIndex mirrors the scene's family slots.
func TestDoctorMapFamilyIndex(t *testing.T) {
	const mb = 1 << 20
	tree := doctorMapTree()
	// Root entries in size order: assets 0, src 1.
	if slot, ok := doctorFamilyIndex(tree, "assets/video.mp4"); !ok || slot != 0 {
		t.Errorf("assets subtree slot = %d, %v; want 0, true (familyA)", slot, ok)
	}
	if slot, ok := doctorFamilyIndex(tree, "src/main.go"); !ok || slot != 1 {
		t.Errorf("src subtree slot = %d, %v; want 1, true (familyB)", slot, ok)
	}
	// The ignored ancestor takes no chip.
	if _, ok := doctorFamilyIndex(tree, "build/cache.bin"); ok {
		t.Error("the ignored ancestor's subtree took a family slot; want none")
	}
	// Not found: a path outside the map, no tree, the root itself.
	if _, ok := doctorFamilyIndex(tree, "gone/missing"); ok {
		t.Error("a path outside the map took a slot")
	}
	if _, ok := doctorFamilyIndex(nil, "assets"); ok {
		t.Error("a nil tree took a slot")
	}
	if _, ok := doctorFamilyIndex(tree, ""); ok {
		t.Error("the root itself took a slot; want none (rows are files)")
	}

	// A root-level file competes for its own slot.
	flat := &git.DoctorMapNode{
		Name:  "flat",
		Path:  "",
		Bytes: 292 * mb,
		Children: []*git.DoctorMapNode{
			{Name: "assets", Path: "assets", Bytes: 146 * mb, Files: []*git.DoctorMapFile{
				{Name: "video.mp4", Path: "assets/video.mp4", Size: 96 * mb},
			}},
			{Name: "src", Path: "src", Bytes: 50 * mb, Files: []*git.DoctorMapFile{
				{Name: "main.go", Path: "src/main.go", Size: 30 * mb},
			}},
		},
		Files: []*git.DoctorMapFile{
			{Name: "README.bin", Path: "README.bin", Size: 96 * mb},
		},
	}
	if slot, ok := doctorFamilyIndex(flat, "README.bin"); !ok || slot != 1 {
		t.Errorf("root file slot = %d, %v; want 1, true (its own top entry)", slot, ok)
	}
	if slot, ok := doctorFamilyIndex(flat, "assets/video.mp4"); !ok || slot != 0 {
		t.Errorf("flat assets slot = %d, %v; want 0", slot, ok)
	}
	if slot, ok := doctorFamilyIndex(flat, "src/main.go"); !ok || slot != 2 {
		t.Errorf("flat src slot = %d, %v; want 2", slot, ok)
	}

	// A folded ancestor takes no slot.
	small := &git.DoctorMapNode{
		Name:  "one-big",
		Path:  "",
		Bytes: 900*mb + 512*1024,
		Children: []*git.DoctorMapNode{
			{Name: "idle", Path: "idle", Bytes: 900 * mb, Files: []*git.DoctorMapFile{
				{Name: "big.pack", Path: "idle/big.pack", Size: 900 * mb},
			}},
			{Name: "crumbs", Path: "crumbs", Bytes: 512 * 1024, Files: []*git.DoctorMapFile{
				{Name: "bit.dat", Path: "crumbs/bit.dat", Size: 512 * 1024},
			}},
		},
	}
	if slot, ok := doctorFamilyIndex(small, "idle/big.pack"); !ok || slot != 0 {
		t.Errorf("idle slot = %d, %v; want 0, true", slot, ok)
	}
	if _, ok := doctorFamilyIndex(small, "crumbs/bit.dat"); ok {
		t.Error("the folded ancestor's subtree took a family slot; want none")
	}

	// The mirror holds across two real scenes.
	fixtures := map[string]*git.DoctorMapNode{"small": tree, "rich": doctorMapRichTree()}
	for name, root := range fixtures {
		scene := bubble.BuildScene(root, "", bubble.Rect{W: 800, H: 600})
		if scene == nil {
			t.Fatalf("%s: the scene never built", name)
		}
		for _, idx := range scene.Top {
			cell := &scene.Cells[idx]
			if cell.Path == "" || cell.Tone.Role != bubble.RoleFamily {
				continue
			}
			slot, ok := doctorFamilyIndex(root, cell.Path)
			if !ok || slot != cell.Tone.Family {
				t.Errorf("%s: the scene put %q in slot %d; the helper says slot %d, %v",
					name, cell.Path, cell.Tone.Family, slot, ok)
			}
		}
	}
}

// TestDoctorUIPanelTabs checks figures, tabs, persistence and focus.
func TestDoctorUIPanelTabs(t *testing.T) {
	tr, tab, fake := openDoctorFlowSize(t, 1200, 800, doctorMapReport(), nil, nil)
	waitDoctor(t, tab)
	pump(tr, 6)
	// The header shows the root hot share and three figures.
	if !tr.HasText("zeta-fixture") {
		t.Errorf("the header lost the repo line: %v", tr.Texts())
	}
	for _, label := range []string{"Files", "Largest file", "≥1MB share"} {
		if !tr.HasText(label) {
			t.Errorf("the figures row lost %q: %v", label, tr.Texts())
		}
	}
	if !tr.HasText("85.5%") {
		t.Errorf("the hot share figure never spoke the root value: %v", tr.Texts())
	}
	// The default tab is Largest; a file-less root says so.
	if _, ok := tr.Access("Doctor panel tab"); !ok {
		t.Fatalf("the panel tab row never mounted: %v", tr.Texts())
	}
	if !tr.HasText("No direct files in this directory") {
		t.Errorf("the default tab is not Largest's list face: %v", tr.Texts())
	}

	// The tab pick persists across frames.
	if err := tr.Click("Checks"); err != nil {
		t.Fatalf("the Checks segment never took the click: %v", err)
	}
	pump(tr, 3)
	if !tr.HasText("Large files in history") {
		t.Errorf("the Checks tab lost the findings: %v", tr.Texts())
	}
	pump(tr, 8)
	if !tr.HasText("Large files in history") {
		t.Errorf("the tab choice did not persist across frames: %v", tr.Texts())
	}
	// The Checks tab keeps the findings' verbs.
	if _, ok := tr.Access("Doctor Clean up"); !ok {
		t.Errorf("the Checks tab lost the finding verbs: %v", tr.Texts())
	}
	if err := tr.Click("Doctor Clean up"); err != nil {
		t.Fatalf("gc verb click: %v", err)
	}
	pump(tr, 2)
	if !tr.HasText("Run garbage collection? It packs loose objects and drops unreferenced ones; this can take seconds to minutes.") {
		t.Errorf("the tab's verbs lost their confirm ask: %v", tr.Texts())
	}
	if gc, _, _, _ := fake.counts(); gc != 0 {
		t.Errorf("the ask itself ran the verb: gc=%d", gc)
	}
	if err := tr.Click("Cancel"); err != nil {
		t.Fatalf("cancel click: %v", err)
	}
	pump(tr, 2)
	doctorPNG(t, tr, "17-b-panel-doctor.png")

	// Drilling updates the list and figures while the hot share stays.
	if err := tr.Click("Largest"); err != nil {
		t.Fatalf("the Largest segment never took the click: %v", err)
	}
	x, y := doctorMapPointIn(t, tr, tab, "assets")
	tr.ClickAt(x, y)
	pump(tr, 8)
	tab.mu.Lock()
	focus := tab.doctorFocusPath
	tab.mu.Unlock()
	if focus != "assets" {
		t.Fatalf("the drill never moved the focus: %q", focus)
	}
	// The drilled list shows the focus's rows with the ancestor chip.
	if !tr.HasText("demo.mov") {
		t.Errorf("the drilled list missed the folder's ignored file: %v", tr.Texts())
	}
	if tr.HasText("util.go") {
		t.Errorf("the drilled list carried a root-level sibling: %v", tr.Texts())
	}
	if !tr.HasText("85.5%") {
		t.Errorf("the hot share figure drifted with the focus: %v", tr.Texts())
	}
	doctorPNG(t, tr, "16-b-panel-largest.png")
}

// doctorMapRichTree is a realistic nine-directory probe fixture.
func doctorMapRichTree() *git.DoctorMapNode {
	const mb = 1 << 20
	dirWith := func(name string, size int64, kids ...*git.DoctorMapFile) *git.DoctorMapNode {
		n := &git.DoctorMapNode{Name: name, Path: name, Bytes: size * mb}
		n.Files = append(n.Files, kids...)
		return n
	}
	f := func(name, dir string, size int64) *git.DoctorMapFile {
		return &git.DoctorMapFile{Name: name, Path: dir + "/" + name, Size: size * mb}
	}
	return &git.DoctorMapNode{
		Name: "repo-fixture", Path: "", Bytes: 1450 * mb,
		Children: []*git.DoctorMapNode{
			dirWith("tools", 502, f("heavy.pack", "tools", 380), f("mid.pack", "tools", 70)),
			dirWith("apps", 185, f("app.core", "apps", 92), f("app.ui", "apps", 40)),
			dirWith("go", 157, f("toolchain", "go", 84), f("goroot", "go", 30)),
			dirWith("dev", 134, f("loop.host", "dev", 55)),
			dirWith("downloads", 131, f("sdk.tar", "downloads", 66), f("patch.tar", "downloads", 25)),
			dirWith("private", 90, f("keep.store", "private", 44)),
			dirWith("sysdata", 89, f("pages.db", "sysdata", 41)),
			dirWith("scripts", 61, f("boot.py", "scripts", 18)),
			dirWith("opt", 32, f("runtime", "opt", 12)),
			{
				Name: "cache", Path: "cache", Bytes: 60 * mb, Ignored: true,
				Files: []*git.DoctorMapFile{{Name: "cache.bin", Path: "cache/cache.bin", Size: 60 * mb, Ignored: true}},
			}, {
				Name: "dotgen", Path: "dotgen", Bytes: 12 * mb, Ignored: true,
				Files: []*git.DoctorMapFile{{Name: "dot.bin", Path: "dotgen/dot.bin", Size: 9 * mb, Ignored: true}},
			},
		},
	}
}

// TestDoctorUIBubbleRich drives the realistic packing probe.
func TestDoctorUIBubbleRich(t *testing.T) {
	rep := doctorMapReport()
	rep.Map = doctorMapRichTree()
	tr, tab, _ := openDoctorFlowSize(t, 1600, 900, rep, nil, nil)
	waitDoctor(t, tab)
	pump(tr, 6)
	scene, _ := doctorMapScene(t, tab)
	if scene == nil {
		t.Fatal("the stage never cached a scene")
	}
	if len(scene.Top) < 10 {
		t.Fatalf("the rich fixture should lay 10+ top cells, got %d (cells %d)", len(scene.Top), len(scene.Cells))
	}
	if len(scene.Cells) <= len(scene.Top) {
		t.Fatalf("nested subdivisions missing: %d cells for %d top cells", len(scene.Cells), len(scene.Top))
	}
	rect, _ := tr.Find("Doctor map")
	if rect.W < 600 {
		t.Fatalf("the rich stage lost its full-bleed face: %v", rect)
	}
	doctorPNG(t, tr, "18-bubble-rich.png")
}

// TestDoctorLabelCollisionRect pins the label collision rect anchor.
func TestDoctorLabelCollisionRect(t *testing.T) {
	tk := tokens(true)
	var steady, hovered ui.Rect
	var nameOnly ui.Rect
	var nameH, h float32
	tr := ui.NewTester(func(c *ui.Context) {
		ui.Box(c).Width(400).Height(400).Draw(func(p *ui.Painter, r ui.Rect) {
			both := &bubble.Cell{
				Name:   "modules",
				Center: bubble.Point{X: 200, Y: 200},
				Label:  &bubble.MarkLabel{Name: "modules", Size: "8.24 MiB", FontSize: 13, MaxWidth: 380},
			}
			just := &bubble.Cell{
				Name:   "modules",
				Center: bubble.Point{X: 200, Y: 200},
				Label:  &bubble.MarkLabel{Name: "modules", FontSize: 13, MaxWidth: 380},
			}
			b := doctorLabelGeometry(p, both, tk.Ink, tk, false)
			nameH, h = b.nameH, b.h
			steady = doctorCellLabelRect(p, r, both, false, tk)
			hovered = doctorCellLabelRect(p, r, both, true, tk)
			nameOnly = doctorCellLabelRect(p, r, just, false, tk)
		})
	}, 400, 400)
	tr.Image()

	cy := float32(200)
	if h <= nameH {
		t.Fatalf("the size line never rode along: nameH %v, block h %v", nameH, h)
	}
	symY := cy - h/2
	hungY := cy - nameH/2
	if hungY <= symY {
		t.Fatalf("the discriminating gap collapsed: hung %v vs symmetric %v", hungY, symY)
	}
	if steady.Y != hungY {
		t.Errorf("the collision rect anchored at %v, want the name's top %v (not the symmetric %v)", steady.Y, hungY, symY)
	}
	if steady.H != h {
		t.Errorf("the collision rect is %v tall, want the full block %v", steady.H, h)
	}
	if bottom := steady.Y + steady.H; bottom != hungY+h {
		t.Errorf("the rect's bottom overhang under-reported: %v, want %v", bottom, hungY+h)
	}
	// The hovered 600 voice widens the rect.
	if hovered.W < steady.W {
		t.Errorf("the hovered rect narrowed: %v < steady %v", hovered.W, steady.W)
	}
	// Without a size line the block is just the name, symmetric again.
	if nameOnly.Y+nameOnly.H/2 != cy {
		t.Errorf("the name-only rect lost its centering: %v", nameOnly.Y)
	}
}

func TestDoctorRectsOverlap(t *testing.T) {
	base := ui.Rect{X: 0, Y: 0, W: 10, H: 10}
	cases := []struct {
		other ui.Rect
		want  bool
	}{
		{ui.Rect{X: 9, Y: 0, W: 10, H: 10}, true},    // 1px true overlap
		{ui.Rect{X: 11, Y: 4, W: 10, H: 10}, true},   // 1.4px gap: a kiss
		{ui.Rect{X: 7, Y: 7, W: 10, H: 10}, true},    // corner graze
		{ui.Rect{X: 2, Y: 13, W: 10, H: 10}, false},  // 3px clear below
		{ui.Rect{X: 14, Y: 0, W: 10, H: 10}, false},  // 4px clear right
		{ui.Rect{X: 40, Y: 40, W: 10, H: 10}, false}, // far away
	}
	for i, tc := range cases {
		if got := doctorRectsOverlap(tc.other, []ui.Rect{base}); got != tc.want {
			t.Errorf("case %d: other %v over base %v = %v, want %v", i, tc.other, base, got, tc.want)
		}
	}
}

// TestFixN1TokensDarkFlag pins the flag write both branches now carry.
func TestFixN1TokensDarkFlag(t *testing.T) {
	if tk := tokens(true); !tk.Dark {
		t.Fatalf("tokens(true).dark = false — the dark branch still returns before writing the flag")
	}
	if tk := tokens(false); tk.Dark {
		t.Fatalf("tokens(false).dark = true — the light branch must keep the flag false")
	}
}

// TestFixN1LabelInkQuadrants exercises the anchor mapping directly:
// pale (oklch L≥0.55) and deep (L<0.55) fills against both appearances.
func TestFixN1LabelInkQuadrants(t *testing.T) {
	pale := ui.Hex("#99bfe6") // the light map's family fill the finder measured (L 0.791)
	deep := ui.Hex("#2050a0")
	if lp := oklchFromColor(pale).L; lp < 0.55 {
		t.Fatalf("pale fixture L=%.3f < 0.55 — fixture left the quadrant", lp)
	}
	if ld := oklchFromColor(deep).L; ld >= 0.55 {
		t.Fatalf("deep fixture L=%.3f ≥ 0.55 — fixture left the quadrant", ld)
	}
	lightTk, darkTk := tokens(false), tokens(true)
	cases := []struct {
		name string
		fill ui.Color
		tk   theme
		want ui.Color
	}{
		{"pale+light", pale, lightTk, lightTk.Ink},
		{"pale+dark", pale, darkTk, darkTk.Sunken},
		{"deep+light", deep, lightTk, lightTk.Sunken},
		{"deep+dark", deep, darkTk, darkTk.Ink},
	}
	for _, tc := range cases {
		if got := doctorLabelInk(tc.fill, tc.tk); got != tc.want {
			t.Errorf("%s: doctorLabelInk = %s, want anchor %s",
				tc.name, gCol(got), gCol(tc.want))
		}
	}
}

// TestFixN1LabelInkPixels boots the doctor map in both appearances —
// the same lane the finder's probe walked — and reads the glyphs the
// label band actually paints: the dominant non-fill color must BE the
// theme's dark-anchor ink, and that ink must stand ≥3 levels off the
// fill on every channel.
func TestFixN1LabelInkPixels(t *testing.T) {
	if _, err := execLook(); err != nil {
		t.Skip("git not installed")
	}
	for _, dark := range []bool{true, false} {
		name := "dark"
		if !dark {
			name = "light"
		}
		t.Run(name, func(t *testing.T) {
			dir := scratchGitRepo(t, map[string]string{"main.go": "package main\n"})
			resetAppState()
			tr := ui.NewTester(app.view, 1400, 900)
			tr.SetDark(dark)
			if err := app.openTab(dir); err != nil {
				t.Fatalf("open: %v", err)
			}
			tab := app.tab()
			tab.mu.Lock()
			tab.viewSel = viewDoctor
			tab.mu.Unlock()
			pump(tr, 4)
			rep := doctorMapReport()
			tab.mu.Lock()
			raw := tab.backend
			tab.backend = &doctorFakeBackend{RepoBackend: raw, rep: rep}
			tab.mu.Unlock()
			go tab.loadDoctor()
			waitDoctor(t, tab)
			tr.Advance(800 * time.Millisecond)
			pump(tr, 6)
			sc, _ := doctorMapScene(t, tab)
			if len(sc.Cells) == 0 {
				t.Fatalf("%s: scene built zero cells", name)
			}
			tk := tokens(dark)
			stage, okStage := tr.Find("Doctor map")
			if !okStage {
				t.Fatalf("%s: doctor map stage missing", name)
			}
			img := tr.Image()
			wantInk := tk.Ink
			if dark {
				wantInk = tk.Sunken
			}
			pinned := false
			for idx := range sc.Cells {
				cell := &sc.Cells[idx]
				if cell.Label == nil || len(cell.Raw) < 3 {
					continue
				}
				fill := doctorCellFill(mapThemeOf(dark), cell, cell.Tone, false)
				cx, cy := int(stage.X+float32(cell.Center.X)), int(stage.Y+float32(cell.Center.Y))
				found := map[string]int{}
				for x := cx - 60; x <= cx+60 && x < img.Rect.Dx(); x++ {
					for y := cy - 8; y <= cy+8 && y < img.Rect.Dy(); y++ {
						c := pxColor(img, x, y)
						// The polygon's own AA edge hugs the fill within
						// a couple of levels and OUTNUMBERS the glyphs
						// in a wide window (the first run's dominant
						// #96c0e5 was fill+1 on the fill #99bfe6 edge).
						// Anything standing <3 levels off the fill is
						// the fill's blend trail, not a glyph.
						if minCh(c, fill) < 3 {
							continue
						}
						found[gCol(c)]++
					}
				}
				dominant, dominantN := "", 0
				for p, n := range found {
					if n > dominantN {
						dominant, dominantN = p, n
					}
				}
				predicted := doctorLabelInk(fill, tk)
				predictedCol := gCol(predicted)
				t.Logf("fixn1 %s: cell %q fillL=%.3f fill=%s predicted ink=%s dominant band pixel=%s ×%d (of %d non-fill voices)",
					name, cell.Name, oklchFromColor(fill).L, gCol(fill), predictedCol, dominant, dominantN, len(found))
				// The name line paints at full coverage, so a couple of core
				// pixels carry the anchor ink exactly; AA edge blends can
				// outnumber those cores, so the dominant band pixel is not a
				// stable polarity read. A cell whose label was collision-skipped
				// (or clipped out of the window) has no cores — try the next.
				if found[predictedCol] < 2 {
					continue
				}
				dR := abs8(int(predicted.R) - int(fill.R))
				dG := abs8(int(predicted.G) - int(fill.G))
				dB := abs8(int(predicted.B) - int(fill.B))
				if dR < 3 || dG < 3 || dB < 3 {
					t.Errorf("%s: cell %q ink %s rides fill %s only %d/%d/%d channels apart — the near-white-on-pastel read is back",
						name, cell.Name, gCol(predicted), gCol(fill), dR, dG, dB)
				}
				if predicted != wantInk {
					t.Errorf("%s: cell %q painted ink %s is not the theme's dark-anchor ink %s",
						name, cell.Name, predictedCol, gCol(wantInk))
				}
				pinned = true
				break // the first painted cell settles the polarity
			}
			if !pinned {
				t.Fatalf("%s: no labeled cell painted the anchor ink %s — labels are unreadable or off-polarity", name, gCol(wantInk))
			}
			resetAppState()
		})
	}
}

// abs8 keeps the channel arithmetic honest (uint8 wraps otherwise).
func abs8(d int) int {
	if d < 0 {
		return -d
	}
	return d
}

// minCh is the smallest per-channel gap between two colors.
func minCh(a, b ui.Color) int {
	dR := abs8(int(a.R) - int(b.R))
	dG := abs8(int(a.G) - int(b.G))
	dB := abs8(int(a.B) - int(b.B))
	if dG < dR && dG < dB {
		return dG
	}
	if dB < dR {
		return dB
	}
	return dR
}

// pxColor reads a device pixel back into the theme's own color type.
func pxColor(img *image.RGBA, x, y int) ui.Color {
	r, g, b, _ := img.RGBAAt(x, y).RGBA()
	return ui.RGBA(uint8(r>>8), uint8(g>>8), uint8(b>>8), 1)
}

// ---- A. the bubble tone walk (bubble.InnerShifts) ----

// TestProbeDoc2BubbleShifts rebuilds the fixture map's scene and walks
// every cell's resolved fill lightness: a level-2 inner shift far
// outside the level-1 walk's scale (±0.06) would show as a rogue
// sibling (the suspected -0.24 outlier; the probe settles it).
func TestProbeDoc2BubbleShifts(t *testing.T) {
	tree := doctorMapTree()
	sc := bubble.BuildScene(tree, "", bubble.Rect{W: 1200, H: 700})
	if len(sc.Cells) == 0 {
		t.Fatalf("fixture scene built zero cells")
	}
	th := doctorBubbleTheme(false)
	for idx := range sc.Cells {
		cell := &sc.Cells[idx]
		if len(cell.Raw) < 3 {
			continue
		}
		fill := th.Fill(cell.Tone)
		t.Logf("shifts: cell %2d L%d parent=%d fam=%d role=%d shiftL=%+.3f shiftH=%+.1f chroma=%.2f fillL=%.3f name=%q",
			idx, cell.Level, cell.Parent, cell.Tone.Family, cell.Tone.Role,
			cell.Tone.Lightness, cell.Tone.HueShift, cell.Tone.Chroma, fill.L, cell.Name)
		if cell.Tone.Lightness > 0.15 || cell.Tone.Lightness < -0.15 {
			t.Errorf("shifts: cell %2d (%q) level %d carries lightness shift %+.3f — far outside the family walk's ±0.062; sibling cells of the same ancestor will read as a different tier",
				idx, cell.Name, cell.Level, cell.Tone.Lightness)
		}
	}
	for i, row := range bubble.InnerShifts {
		t.Logf("shifts: bubble.InnerShifts[%d] = %v", i, row)
	}
}

// B. The family slots distinctness ledger.

// TestProbeDoc2FamilySlots resolves the five slots in both appearances
// and logs the pairwise separations the map relies on. Evidence only.
func TestProbeDoc2FamilySlots(t *testing.T) {
	for _, dark := range []bool{false, true} {
		tk := tokens(dark)
		cols := []ui.Color{tk.FamilyA, tk.FamilyB, tk.FamilyC, tk.FamilyD, tk.FamilyE}
		t.Logf("famslots %s: %v", dThemeName(dark), []string{
			gCol(cols[0]), gCol(cols[1]), gCol(cols[2]), gCol(cols[3]), gCol(cols[4])})
		for i := range 5 {
			for j := i + 1; j < 5; j++ {
				li, lj := oklchFromColor(cols[i]), oklchFromColor(cols[j])
				dh := math.Abs(li.H - lj.H)
				if dh > 180 {
					dh = 360 - dh
				}
				t.Logf("famslots %s: %c vs %c ΔL=%.3f ΔC=%.3f ΔH=%.1f° rgbΔ=%d",
					dThemeName(dark), rune('A'+i), rune('A'+j),
					math.Abs(li.L-lj.L), math.Abs(li.C-lj.C), dh, rgbDist(cols[i], cols[j]))
			}
		}
	}
}

func rgbDist(a, b ui.Color) int {
	dr := int(a.R) - int(b.R)
	dg := int(a.G) - int(b.G)
	db := int(a.B) - int(b.B)
	if dr < 0 {
		dr = -dr
	}
	if dg < 0 {
		dg = -dg
	}
	if db < 0 {
		db = -db
	}
	return dr + dg + db
}

// ---- C. the settings window's theme rows: hover face + insets ----

// TestProbeDoc2SettingsRows probes the settings catalog's rows: (1) a
// pointer over an INACTIVE theme row — does any face change (the app's
// ghost family speaks hoverFace; ButtonBase itself is lookless)? (2)
// the row's inner insets — the 4-arg Padding books left gap / right 0,
// so the leading text and the trailing swatches read asymmetric; (3)
// the scroll viewport's right edge: does a thumb ride beside the flush
// swatches?
func TestProbeDoc2SettingsRows(t *testing.T) {
	resetAppState()
	app.settingsPane = 1
	tr := ui.NewTester(app.settingsWindowView, settingsWinW, settingsWindowBook())
	pump(tr, 8)
	names := ThemeNames()
	if len(names) < 2 {
		t.Fatalf("catalog too small: %v", names)
	}
	inactive := ""
	for _, n := range names {
		if n != app.termTheme {
			if _, ok := tr.Find("Theme " + n); ok {
				inactive = n
				break
			}
		}
	}
	if inactive == "" {
		t.Fatalf("no inactive visible row in %v (active %q)", names, app.termTheme)
	}
	row, _ := tr.Find("Theme " + inactive)
	txt, _ := tr.Find(inactive) // the row's own name text
	img := tr.Image()
	rowY := int(row.Y + row.H/2)
	// (1) hover.
	faceX := int(row.X) + 3
	before := gPx(img, faceX, rowY)
	tr.Move(row.X+row.W/2, float32(rowY))
	tr.Advance(300 * time.Millisecond)
	img = tr.Image()
	after := gPx(img, faceX, rowY)
	t.Logf("setrow %s: row=%s text=%s hover face %s -> %s (%s)",
		inactive, gRect(row), gRect(txt), before, after,
		map[bool]string{true: "a wash speaks", false: "IDENTICAL — the row never speaks hover"}[before != after])
	// (2) the insets.
	img = tr.Image()
	bg := gPx(img, int(row.X)+2, rowY)
	lastInk := -1
	for x := int(row.X+row.W) - 1; x >= int(row.X); x-- {
		if gPx(img, x, rowY) != bg {
			lastInk = x
			break
		}
	}
	right := float32(row.X+row.W) - float32(lastInk+1)
	t.Logf("setrow %s: left inset=%.1f (want gap 8) right inset=%.1f (booked 0) rowBg=%s",
		inactive, txt.X-row.X, right, bg)
	// (3) the viewport's right edge: the thumb vs the flush swatches.
	img = tr.Image()
	prev := ""
	for y := int(row.Y) - 10; y < int(row.Y)+5*int(sizes().RowH); y++ {
		for _, xx := range []int{378, 376, 374} {
			c := gPx(img, xx, y)
			if c != prev {
				t.Logf("setrow scroll-edge x=%d y=%d %s", xx, y, c)
				prev = c
			}
		}
	}
	resetAppState()
}

// ---- D. the settings window at dpr2 ----

// TestProbeDoc2SettingsDpr2 pins the settings window's dpr2 consistency:
// the DIP rects must hold and the flat fills must halve cleanly (the
// pad band, not the glyphs — glyph AA never halves).
func TestProbeDoc2SettingsDpr2(t *testing.T) {
	resetAppState()
	names := ThemeNames()
	app.settingsPane = 1
	tr1 := ui.NewTester(app.settingsWindowView, settingsWinW, settingsWindowBook())
	pump(tr1, 10)
	r1, ok1 := tr1.Find("Theme " + names[0])
	seg1, okS := tr1.Find("Cursor shape")
	resetAppState()
	app.settingsPane = 1
	tr := ui.NewTester(app.settingsWindowView, settingsWinW, settingsWindowBook())
	tr.SetScale(2)
	pump(tr, 10)
	r2, ok2 := tr.Find("Theme " + names[0])
	seg2, okS2 := tr.Find("Cursor shape")
	if !ok1 || !ok2 || !okS || !okS2 {
		t.Fatalf("dpr2 settings: rows missing (d1 %v/%v d2 %v/%v)", ok1, okS, ok2, okS2)
	}
	drift := math.Abs(float64(r2.X-r1.X)) + math.Abs(float64(r2.Y-r1.Y)) +
		math.Abs(float64(r2.W-r1.W)) + math.Abs(float64(r2.H-r1.H))
	t.Logf("dpr2 settings: row d1=%s d2=%s drift=%.2f seg d1=%s d2=%s drift=%.2f",
		gRect(r1), gRect(r2), drift, gRect(seg1), gRect(seg2),
		math.Abs(float64(seg2.X-seg1.X))+math.Abs(float64(seg2.H-seg1.H)))
	// Halving parity on the row's flat pad band (y+3 clears the glyphs).
	img := tr.Image()
	bad, first := 0, ""
	y := int((r2.Y + 3) * 2)
	for xd := int(r2.X*2) + 8; xd < int((r2.X+r2.W)*2)-8; xd += 2 {
		a, b := gPx(img, xd, y), gPx(img, xd+1, y)
		if a != b {
			bad++
			if first == "" {
				first = fmt.Sprintf("x=%d/%d %s/%s", xd, xd+1, a, b)
			}
		}
	}
	t.Logf("dpr2 settings: row %s pad-band halving mismatches=%d first=%s", names[0], bad, first)
	resetAppState()
}

// ---- E. the doctor ghost buttons: the hover channel ----

// TestProbeDoc2DoctorGhostHover asks whether the doctor's ghost text
// buttons speak any hover face at all: Re-run check and the finding verb
// (bar ButtonBase with no wash) while the shell's ghost family answers
// through hoverFace — and the breadcrumb segments once drilled.
func TestProbeDoc2DoctorGhostHover(t *testing.T) {
	tr, tab, fake := openDoctorFlow(t, doctorVerbsReport(), nil, nil)
	_ = fake
	waitDoctor(t, tab)
	tr.Advance(800 * time.Millisecond)
	pump(tr, 6)
	type probe struct {
		name string
		rect ui.Rect
		ok   bool
	}
	acc := func(name string) probe {
		a, ok := tr.Access(name)
		return probe{name, a.Bounds, ok}
	}
	probes := []probe{
		acc("Re-run the health checks"),
		acc("Doctor Clean up"),
	}
	// The crumb band only mounts off the root (G5): drill first.
	tab.mu.Lock()
	tab.doctorFocusPath = "assets"
	tab.mu.Unlock()
	pump(tr, 6)
	probes = append(probes, acc("Doctor focus assets"), acc("Doctor focus "))
	for _, p := range probes {
		if !p.ok || p.rect.W <= 0 {
			t.Logf("ghost hover: %q ABSENT", p.name)
			continue
		}
		cx, cy := p.rect.X+p.rect.W/2, p.rect.Y+p.rect.H/2
		lnk := gPx(tr.Image(), int(p.rect.X)+1, int(cy))
		tr.Move(cx, cy)
		tr.Advance(300 * time.Millisecond)
		img := tr.Image()
		hov := gPx(img, int(p.rect.X)+1, int(cy))
		t.Logf("ghost hover: %-28s rect=%s left-edge %s -> %s (%s)",
			p.name, gRect(p.rect), lnk, hov,
			map[bool]string{true: "a wash speaks", false: "IDENTICAL — no wash"}[lnk != hov])
		tr.Move(6, 6)
		tr.Advance(300 * time.Millisecond)
	}
	resetAppState()
}

// ---- F. the severity dot's vertical alignment ----

// TestProbeDoc2DotVert: the finding title row's 6px dot vs the title
// glyphs' ink band. The dot centers on the 18px line box; the glyphs'
// band may sit elsewhere — measure both extents across the whole row.
func TestProbeDoc2DotVert(t *testing.T) {
	tr, tab, fake := openDoctorFlow(t, doctorWarnReport(), nil, nil)
	_ = fake
	waitDoctor(t, tab)
	tr.Advance(800 * time.Millisecond)
	tab.mu.Lock()
	tab.doctorPanelTab = doctorTabCheckup
	tab.mu.Unlock()
	pump(tr, 6)
	ti, ok := tr.Find(".git takes 342MB")
	if !ok {
		t.Fatalf("finding title missing: %v", tr.Texts())
	}
	img := tr.Image()
	bg := gPx(img, int(ti.X)+2, int(ti.Y))
	dotTop, dotBot := -1, -1
	for x := int(ti.X) - 14; x < int(ti.X)-2; x++ {
		for y := int(ti.Y) - 4; y <= int(ti.Y+ti.H)+4; y++ {
			if gPx(img, x, y) != bg {
				if dotTop < 0 || y < dotTop {
					dotTop = y
				}
				if y > dotBot {
					dotBot = y
				}
			}
		}
	}
	txtTop, txtBot := -1, -1
	for x := int(ti.X); x < int(ti.X+ti.W); x++ {
		for y := int(ti.Y) - 4; y <= int(ti.Y+ti.H)+4; y++ {
			if gPx(img, x, y) != bg {
				if txtTop < 0 || y < txtTop {
					txtTop = y
				}
				if y > txtBot {
					txtBot = y
				}
			}
		}
	}
	t.Logf("dotvert: title=%s bg=%s dot y[%d..%d] mid=%.1f text ink y[%d..%d] mid=%.1f delta=%.1f",
		gRect(ti), bg, dotTop, dotBot, float64(dotTop+dotBot)/2,
		txtTop, txtBot, float64(txtTop+txtBot)/2,
		float64(dotTop+dotBot)/2-float64(txtTop+txtBot)/2)
	resetAppState()
}

// ---- G. the panel header's three figures: the grid ----

// TestProbeDoc2FigureGrid: the three figures' value/label lines share
// their tops across the Baseline row, and the labels render CJK text
// through the diffFont mono stack (does ink land at all).
func TestProbeDoc2FigureGrid(t *testing.T) {
	tr, tab, fake := openDoctorFlow(t, doctorMapReport(), nil, nil)
	_ = fake
	waitDoctor(t, tab)
	tr.Advance(800 * time.Millisecond)
	pump(tr, 6)
	labels := []string{"Files", "Largest file", "≥1MB share"}
	var tops []float32
	for _, s := range labels {
		if r, ok := tr.Find(s); ok {
			tops = append(tops, r.Y)
		}
	}
	if len(tops) == 3 {
		ok := tops[0] == tops[1] && tops[1] == tops[2]
		t.Logf("figgrid: label tops %v aligned=%v", tops, ok)
	} else {
		t.Logf("figgrid: labels missing: %v", tr.Texts())
	}
	for _, s := range tr.Texts() {
		if len(s) > 0 && s[len(s)-1] == '%' {
			if r, okR := tr.Find(s); okR {
				t.Logf("figgrid: value %q %s hasCJK=%v", s, gRect(r), hasCJK(s))
			}
		}
	}
	resetAppState()
}

func hasCJK(s string) bool {
	for _, r := range s {
		if r >= 0x2E80 {
			return true
		}
	}
	return false
}

// ---- H. the ring's hover copy: ink direction ----

// TestProbeDoc2RingHover: at rest the center copy speaks tk.ink; under
// the pointer it swaps to the EXACT byte count in tk.muted — the hover
// (emphasis) state DIMMING the copy. Evidence for the lead's ruling.
func TestProbeDoc2RingHover(t *testing.T) {
	tr, tab, fake := openDoctorFlow(t, doctorWarnReport(), nil, nil)
	_ = fake
	waitDoctor(t, tab)
	tr.Advance(800 * time.Millisecond)
	pump(tr, 6)
	a, ok := tr.Access("Doctor storage")
	if !ok {
		t.Fatalf("ring missing: %v", tr.Texts())
	}
	r := a.Bounds
	cx, cy := r.X+r.W/2, r.Y+r.H/2
	atInk := func(img *image.RGBA) string {
		best, bestSum := "", -1
		for x := int(r.X) + 12; x < int(r.X+r.W)-12; x++ {
			for y := int(r.Y) + 12; y < int(r.Y+r.H)-12; y++ {
				pr, pg, pb, _ := img.RGBAAt(x, y).RGBA()
				sum := int(uint8(pr>>8)) + int(uint8(pg>>8)) + int(uint8(pb>>8))
				if sum > bestSum {
					bestSum = sum
					best = fmt.Sprintf("#%02x%02x%02x", uint8(pr>>8), uint8(pg>>8), uint8(pb>>8))
				}
			}
		}
		return best
	}
	rest := atInk(tr.Image())
	tr.Move(cx, cy)
	tr.Advance(200 * time.Millisecond)
	hov := atInk(tr.Image())
	t.Logf("ringhover: ring=%s rest center brightest=%s hover=%s (rest ink #e8eaed, hover muted #b3b8c2 — hover DIMS)",
		gRect(r), rest, hov)
	resetAppState()
}

// ---- I. the section's rolled verdict dot: placement ledger ----

// TestProbeDoc2SectionDot checks the section dot's side.
func TestProbeDoc2SectionDot(t *testing.T) {
	tr, tab, fake := openDoctorFlow(t, doctorWarnReport(), nil, nil)
	_ = fake
	waitDoctor(t, tab)
	tr.Advance(800 * time.Millisecond)
	tab.mu.Lock()
	tab.doctorPanelTab = doctorTabCheckup
	tab.mu.Unlock()
	pump(tr, 6)
	st, ok := tr.Find("Repository bloat")
	if !ok {
		t.Fatalf("section title missing: %v", tr.Texts())
	}
	tk := tokens(true) // openDoctorFlow boots dark
	img := tr.Image()
	bg := gPx(img, int(st.X)+int(st.W)+30, int(st.Y+st.H/2))
	var right, left []string
	for x := int(st.X + st.W + 1); x < int(st.X+st.W+22); x++ {
		if c := gPx(img, x, int(st.Y+st.H/2)); c != bg {
			right = append(right, fmt.Sprintf("x=%d %s", x, c))
		}
	}
	for x := int(st.X) - 20; x < int(st.X); x++ {
		if c := gPx(img, x, int(st.Y+st.H/2)); c != bg {
			left = append(left, fmt.Sprintf("x=%d %s", x, c))
		}
	}
	t.Logf("secdot: Repository bloat=%s badgeInk=%s inkRight=%v inkLeft=%v",
		gRect(st), gCol(tk.BadgeInk), right, left)
	// The finding row's own dot, same-line comparison.
	fi, ok := tr.Find(".git takes 342MB")
	if !ok {
		t.Fatalf("finding title missing")
	}
	img = tr.Image()
	var fLeft []string
	for x := int(fi.X) - 16; x < int(fi.X); x++ {
		if c := gPx(img, x, int(fi.Y+fi.H/2)); c != bg {
			fLeft = append(fLeft, fmt.Sprintf("x=%d %s", x, c))
		}
	}
	t.Logf("secdot: finding .git takes 342MB=%s inkLeft(want the dot)=%v faint=%s",
		gRect(fi), fLeft, gCol(tk.Faint))
	resetAppState()
}

// ---- J. the map's label ink polarity, per theme ----

// TestProbeDoc2LabelInk boots the doctor map in BOTH appearances and
// reads what ink the cell labels actually paint with: doctorLabelInk's
// anchor rule reads tokens(dark).dark, and token.go's dark branch never
// sets the flag — the probe samples the glyph pixels around a top cell's
// label center and reports the closest theme voice.
func TestProbeDoc2LabelInk(t *testing.T) {
	if _, err := execLook(); err != nil {
		t.Skip("git not installed")
	}
	for _, dark := range []bool{true, false} {
		name := "dark"
		if !dark {
			name = "light"
		}
		t.Run(name, func(t *testing.T) {
			dir := scratchGitRepo(t, map[string]string{"main.go": "package main\n"})
			resetAppState()
			tr := ui.NewTester(app.view, 1400, 900)
			tr.SetDark(dark)
			if err := app.openTab(dir); err != nil {
				t.Fatalf("open: %v", err)
			}
			tab := app.tab()
			tab.mu.Lock()
			tab.viewSel = viewDoctor
			tab.mu.Unlock()
			pump(tr, 4)
			rep := doctorMapReport()
			tab.mu.Lock()
			raw := tab.backend
			tab.backend = &doctorFakeBackend{RepoBackend: raw, rep: rep}
			tab.mu.Unlock()
			// Let the sweep land through the fake.
			go tab.loadDoctor()
			waitDoctor(t, tab)
			tr.Advance(800 * time.Millisecond)
			pump(tr, 6)
			sc, focus := doctorMapScene(t, tab)
			t.Logf("labelink %s: focus=%q cells=%d", name, focus, len(sc.Cells))
			tk := tokens(dark)
			stage, okStage := tr.Find("Doctor map")
			img := tr.Image()
			for idx := range sc.Cells {
				cell := &sc.Cells[idx]
				if cell.Label == nil || len(cell.Raw) < 3 {
					continue
				}
				fill := doctorCellFill(mapThemeOf(dark), cell, cell.Tone, false)
				if !okStage {
					t.Fatalf("stage missing")
				}
				cx, cy := int(stage.X+float32(cell.Center.X)), int(stage.Y+float32(cell.Center.Y))
				found := map[string]int{}
				for x := cx - 60; x <= cx+60 && x < img.Rect.Dx(); x++ {
					for y := cy - 8; y <= cy+8 && y < img.Rect.Dy(); y++ {
						c := gPx(img, x, y)
						if c == gCol(fill) {
							continue
						}
						found[c]++
					}
				}
				best, bestN := "", 0
				for c, n := range found {
					if n > bestN {
						best, bestN = c, n
					}
				}
				t.Logf("labelink %s: cell %q fillL=%.3f fill=%s predicted ink=%s band pixels: %v",
					name, cell.Name, oklchFromColor(fill).L, gCol(fill),
					gCol(doctorLabelInk(fill, tk)), found)
				if bestN > 0 {
					_ = best
				}
				break // the first labeled top cell settles the polarity
			}
			resetAppState()
		})
	}
}

// mapThemeOf rebuilds the map's fill theme for the appearance.
func mapThemeOf(dark bool) *bubble.Theme {
	t := doctorBubbleTheme(dark)
	return &t
}
