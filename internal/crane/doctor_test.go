package crane

// doctor_test.go covers the repository doctor and its views.

import (
	"context"
	"image"
	"image/png"
	"os"
	"os/exec"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"github.com/antgroup/hugescm/internal/crane/bubble"
	"github.com/antgroup/hugescm/internal/crane/git"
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

var garbageStub = []byte("doctor bloat fixture stub object bytes")

// ---- lfs ----

// doctorPinLFS pins the lfs probe so no host decides a test.
func doctorPinLFS(t *testing.T, available bool) {
	t.Helper()
	orig := git.DoctorLFSAvailable
	git.DoctorLFSAvailable = func(ctx context.Context, b *git.GitBackend) bool { return available }
	t.Cleanup(func() { git.DoctorLFSAvailable = orig })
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
	if !shotsEnabled() {
		return
	}
	settleShot(tr)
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

// doctorMapScene rebuilds the scene the stage paints for the current
// focus. The stage's own cache is private to the view package; the
// rebuilt scene is deterministic from (root, focus, stage box).
func doctorMapScene(t *testing.T, tr *ui.Tester, tab *workspaceTab) (*bubble.Scene, string) {
	t.Helper()
	tab.mu.Lock()
	root := tab.doctorReport.Map
	focus := tab.doctorFocusPath
	tab.mu.Unlock()
	if root == nil {
		return nil, focus
	}
	rect, ok := tr.Find("Doctor map")
	if !ok {
		return nil, focus
	}
	return bubble.BuildScene(root, focus, bubble.Rect{W: float64(rect.W), H: float64(rect.H)}), focus
}

// doctorMapCell fetches one cell by worktree path.
func doctorMapCell(t *testing.T, tr *ui.Tester, tab *workspaceTab, path string) (bubble.Cell, bool) {
	t.Helper()
	scene, _ := doctorMapScene(t, tr, tab)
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
func doctorMapHidden(t *testing.T, tr *ui.Tester, tab *workspaceTab, path string) bool {
	t.Helper()
	scene, _ := doctorMapScene(t, tr, tab)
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
	scene, _ := doctorMapScene(t, tr, tab)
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
	cell, ok := doctorMapCell(t, tr, tab, path)
	if !ok {
		t.Fatalf("the scene never grew a cell for %q", path)
	}
	rect, ok := tr.Find("Doctor map")
	if !ok {
		t.Fatal("the bubble stage never mounted")
	}
	return rect.X + float32(cell.Center.X), rect.Y + float32(cell.Center.Y)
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

func hasCJK(s string) bool {
	for _, r := range s {
		if r >= 0x2E80 {
			return true
		}
	}
	return false
}

// mapThemeOf rebuilds the map's fill theme for the appearance.
func mapThemeOf(dark bool) *bubble.Theme {
	t := doctorBubbleTheme(dark)
	return &t
}

// mapLabelInk mirrors the doctor view's label-anchor rule: a pale fill
// takes the dark anchor, a deep fill the light one.
func mapLabelInk(fill ui.Color, tk theme) ui.Color {
	if oklchFromColor(fill).L >= 0.55 {
		if tk.Dark {
			return tk.Sunken
		}
		return tk.Ink
	}
	if tk.Dark {
		return tk.Ink
	}
	return tk.Sunken
}
