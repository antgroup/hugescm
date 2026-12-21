package serow

// diagnostics_test.go covers the repository diagnostics and its views.

import (
	"context"
	"image/png"
	"os"
	"os/exec"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"github.com/antgroup/hugescm/internal/serow/bubble"
	"github.com/antgroup/hugescm/internal/serow/git"
)

// diagnosticsSeed is the one-file commit every git fixture needs.
var diagnosticsSeed = map[string]string{"seed.txt": "seed\n"}

// diagnosticsCheckOf fetches one check by ID, failing when missing.
func diagnosticsCheckOf(t *testing.T, rep git.DiagnosticReport, id git.DiagnosticCheckID) git.DiagnosticCheck {
	t.Helper()
	for _, c := range rep.Checks {
		if c.ID == id {
			return c
		}
	}
	t.Fatalf("report lacks check %q: %+v", id, rep)
	return git.DiagnosticCheck{}
}

// diagnosticsRunGit opens a scratch git worktree and runs the diagnostics once.
func diagnosticsRunGit(t *testing.T, dir string) git.DiagnosticReport {
	t.Helper()
	b, err := git.OpenGitBackend(dir)
	if err != nil {
		t.Fatalf("open git backend: %v", err)
	}
	rep, err := b.Diagnostics(context.Background())
	if err != nil {
		t.Fatalf("diagnostics: %v", err)
	}
	return rep
}

// diagnosticsReportShape asserts the row order, check counts and finding
// voices.
func diagnosticsReportShape(t *testing.T, rep git.DiagnosticReport, kind string) {
	t.Helper()
	want := []git.DiagnosticCheckID{git.DiagnosticLargeBlobs, git.DiagnosticBloat, git.DiagnosticResidue,
		git.DiagnosticIgnoreDirs, git.DiagnosticIdent, git.DiagnosticRemote}
	if kind == "git" {
		want = append(want, git.DiagnosticLFS)
	}
	if len(rep.Checks) != len(want) {
		t.Fatalf("%s report = %d checks, want %d: %+v", kind, len(rep.Checks), len(want), rep.Checks)
	}
	for i, c := range rep.Checks {
		if c.ID != want[i] {
			t.Fatalf("%s report row %d = %q, want %q (§2 row order)", kind, i, c.ID, want[i])
		}
		if c.Status < git.DiagnosticOK || c.Status > git.DiagnosticInfo {
			t.Fatalf("check %q status out of enum: %v", c.ID, c.Status)
		}
		for _, f := range c.Findings {
			if f.Severity != git.DiagnosticOK && (f.Title == "" || f.Advice == "") {
				t.Fatalf("check %q finding lacks title/advice: %+v", c.ID, f)
			}
		}
	}
}

// diagnosticsHasGit skips fixtures when git is missing.
func diagnosticsHasGit(t *testing.T) {
	t.Helper()
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git not installed")
	}
}

var garbageStub = []byte("diagnostics bloat fixture stub object bytes")

// ---- lfs ----

// diagnosticsPinLFS pins the lfs probe so no host decides a test.
func diagnosticsPinLFS(t *testing.T, available bool) {
	t.Helper()
	orig := git.DiagnosticLFSAvailable
	git.DiagnosticLFSAvailable = func(ctx context.Context, b *git.GitBackend) bool { return available }
	t.Cleanup(func() { git.DiagnosticLFSAvailable = orig })
}

// ---- the action face fixtures ----

// diagnosticsGitSoft tolerates git failure for interrupted-state fixtures.
func diagnosticsGitSoft(t *testing.T, dir string, args ...string) {
	t.Helper()
	if _, err := exec.Command("git", append([]string{"-C", dir}, args...)...).CombinedOutput(); err != nil {
		t.Logf("git %v failed (the fixture's conflicted operation): %v", args, err)
	}
}

// diagnosticsOpenGit opens a scratch worktree on the verb backend.
func diagnosticsOpenGit(t *testing.T, dir string) *git.GitBackend {
	t.Helper()
	b, err := git.OpenGitBackend(dir)
	if err != nil {
		t.Fatalf("open git backend: %v", err)
	}
	t.Cleanup(func() { _ = b.Close() })
	return b
}

// diagnosticsGitIgnoreFile reads the root .gitignore bytes.
func diagnosticsGitIgnoreFile(t *testing.T, dir string) []byte {
	t.Helper()
	data, err := os.ReadFile(filepath.Join(dir, ".gitignore"))
	if err != nil {
		t.Fatalf("read .gitignore: %v", err)
	}
	return data
}

// diagnosticsInterrupted stages a shared conflict fixture for abort tests.
func diagnosticsInterrupted(t *testing.T) string {
	t.Helper()
	diagnosticsHasGit(t)
	dir := scratchGitRepo(t, diagnosticsSeed)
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

// diagnosticsMapLowerCap lowers the fold budget; holders must not run in
// parallel.

// diagnosticsMapSumOf folds a node's own files plus child totals.
func diagnosticsMapSumOf(n *git.DiagnosticMapNode) int64 {
	sum := int64(0)
	for _, f := range n.Files {
		sum += f.Size
	}
	for _, c := range n.Children {
		sum += c.Bytes
	}
	return sum
}

// diagnosticsMapAssertBytes checks the byte invariant at every real node.
func diagnosticsMapAssertBytes(t *testing.T, n *git.DiagnosticMapNode) {
	t.Helper()
	if n.Name != git.DiagnosticMapFoldName {
		if got, want := diagnosticsMapSumOf(n), n.Bytes; got != want {
			t.Errorf("node %q: Bytes = %d, want file+child sum %d (§11.2 BlBytes)", n.Name, want, got)
		}
	}
	for _, c := range n.Children {
		diagnosticsMapAssertBytes(t, c)
	}
}

// diagnosticsMapChildOf fetches one child by name, failing loudly.
func diagnosticsMapChildOf(t *testing.T, n *git.DiagnosticMapNode, name string) *git.DiagnosticMapNode {
	t.Helper()
	for _, c := range n.Children {
		if c.Name == name {
			return c
		}
	}
	t.Fatalf("node %q lacks child %q: %+v", n.Name, name, n.Children)
	return nil
}

// diagnosticsMapFileOf fetches one file row by name, failing loudly.
func diagnosticsMapFileOf(t *testing.T, n *git.DiagnosticMapNode, name string) *git.DiagnosticMapFile {
	t.Helper()
	for _, f := range n.Files {
		if f.Name == name {
			return f
		}
	}
	t.Fatalf("node %q lacks file %q: %+v", n.Name, name, n.Files)
	return nil
}

// diagnosticsMapNames renders an ordered list for the sorting pins.
func diagnosticsMapNames[T any](rows []T, name func(T) string) []string {
	out := make([]string, 0, len(rows))
	for _, r := range rows {
		out = append(out, name(r))
	}
	return out
}

// diagnosticsMapLowerCap lowers the fold budget; holders must not run in
// parallel.
func diagnosticsMapLowerCap(t *testing.T, limit int) {
	t.Helper()
	old := git.DiagnosticMapNodeCap
	git.DiagnosticMapNodeCap = limit
	t.Cleanup(func() { git.DiagnosticMapNodeCap = old })
}

// diagnosticsFakeBackend answers with a hand-built report and blocks on demand.
type diagnosticsFakeBackend struct {
	git.RepoBackend
	mu       sync.Mutex
	rep      git.DiagnosticReport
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

func (f *diagnosticsFakeBackend) Diagnostics(ctx context.Context) (git.DiagnosticReport, error) {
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
func (f *diagnosticsFakeBackend) holdVerb() {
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

func (f *diagnosticsFakeBackend) DiagnosticGC(ctx context.Context) error {
	f.holdVerb()
	f.mu.Lock()
	f.gcRuns++
	f.mu.Unlock()
	return nil
}
func (f *diagnosticsFakeBackend) DiagnosticIgnore(ctx context.Context, dirs []string) error {
	f.holdVerb()
	f.mu.Lock()
	f.ignDirs = append(f.ignDirs, dirs...)
	f.mu.Unlock()
	return nil
}
func (f *diagnosticsFakeBackend) DiagnosticFetch(ctx context.Context) error {
	f.holdVerb()
	f.mu.Lock()
	f.fetRuns++
	f.mu.Unlock()
	return nil
}
func (f *diagnosticsFakeBackend) DiagnosticAbort(ctx context.Context) error {
	f.holdVerb()
	f.mu.Lock()
	f.abtRuns++
	f.mu.Unlock()
	return nil
}
func (f *diagnosticsFakeBackend) CanDiagnosticAbort() bool {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.canAbort
}

func (f *diagnosticsFakeBackend) setHold(ch chan struct{}) {
	f.mu.Lock()
	f.hold = ch
	f.mu.Unlock()
}

func (f *diagnosticsFakeBackend) setVerbHold(ch chan struct{}) {
	f.mu.Lock()
	f.verbHold = ch
	f.mu.Unlock()
}

func (f *diagnosticsFakeBackend) counts() (gc, fet, abt int, dirs []string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.gcRuns, f.fetRuns, f.abtRuns, append([]string(nil), f.ignDirs...)
}

func (f *diagnosticsFakeBackend) count() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.runs
}

// git.DiagnosticSummary is the map face's du pair and oversized blob fixture.
func diagnosticsWarnSummary() *git.DiagnosticSummary {
	return &git.DiagnosticSummary{
		StoreBytes:    342 << 20,
		WorktreeBytes: 12 << 20,
		Blobs: []git.DiagnosticBlob{
			{Path: "assets/video.mp4", Size: 96 << 20},
			{Path: "assets/demo.mov", Size: 74 << 20},
			{Path: "assets/design-export.png", Size: 48 << 20},
		},
	}
}

// diagnosticsWarnReport covers every status voice plus the action buttons.
func diagnosticsWarnReport() git.DiagnosticReport {
	return git.DiagnosticReport{Summary: diagnosticsWarnSummary(), Checks: []git.DiagnosticCheck{
		git.DiagnosticCheckOK(git.DiagnosticLargeBlobs, []git.DiagnosticFinding{{
			Severity: git.DiagnosticWarn,
			Title:    "3 files exceed 5MB (218MB total)",
			Detail:   "assets/video.mp4 · 96MB\nassets/demo.mov · 74MB\nassets/design-export.png · 48MB",
			Advice:   "Move these files into Git LFS (see the LFS check), or remove them from history and rewrite the refs.",
		}}),
		git.DiagnosticCheckOK(git.DiagnosticBloat, []git.DiagnosticFinding{{
			Severity: git.DiagnosticInfo,
			Title:    ".git takes 342MB",
			Detail:   "packfiles 12 · loose objects 310",
			Advice:   "git gc can reclaim loose objects from history.",
			Action:   &git.DiagnosticAction{Kind: git.DiagnosticActionGC},
		}}),
		git.DiagnosticCheckOK(git.DiagnosticResidue, nil),
		git.DiagnosticCheckOK(git.DiagnosticIgnoreDirs, []git.DiagnosticFinding{{
			Severity: git.DiagnosticInfo,
			Title:    "33 untracked files clustered in build/",
			Detail:   "build/",
			Advice:   "Add build/ to .gitignore, or archive and move it.",
			Action:   &git.DiagnosticAction{Kind: git.DiagnosticActionIgnore, Target: "build"},
		}}),
		git.DiagnosticCheckOK(git.DiagnosticIdent, nil),
		git.DiagnosticCheckOK(git.DiagnosticRemote, []git.DiagnosticFinding{{
			Severity: git.DiagnosticWarn,
			Title:    "62 ahead, 12 behind the remote",
			Detail:   "origin/main",
			Advice:   "Push and pull once to bring the branch back in sync.",
			Action:   &git.DiagnosticAction{Kind: git.DiagnosticActionFetch},
		}}),
		git.DiagnosticCheckOK(git.DiagnosticLFS, nil),
	}}
}

// diagnosticsVerbsReport covers the four verb kinds with abort gated.
func diagnosticsVerbsReport() git.DiagnosticReport {
	return git.DiagnosticReport{Summary: diagnosticsWarnSummary(), Checks: []git.DiagnosticCheck{
		git.DiagnosticCheckOK(git.DiagnosticBloat, []git.DiagnosticFinding{{
			Severity: git.DiagnosticInfo,
			Title:    ".git takes 342MB",
			Detail:   "packfiles 12 · loose objects 310",
			Advice:   "git gc can reclaim loose objects from history.",
			Action:   &git.DiagnosticAction{Kind: git.DiagnosticActionGC},
		}}),
		git.DiagnosticCheckOK(git.DiagnosticResidue, []git.DiagnosticFinding{{
			Severity: git.DiagnosticWarn,
			Title:    "rebase in progress",
			Detail:   ".git/rebase-merge",
			Advice:   "Abort or continue the rebase; keep the in-progress state.",
			Action:   &git.DiagnosticAction{Kind: git.DiagnosticActionAbort},
		}}),
		git.DiagnosticCheckOK(git.DiagnosticIgnoreDirs, []git.DiagnosticFinding{{
			Severity: git.DiagnosticInfo,
			Title:    "33 untracked files clustered in build/",
			Detail:   "build/",
			Advice:   "Add build/ to .gitignore, or archive and move it.",
			Action:   &git.DiagnosticAction{Kind: git.DiagnosticActionIgnore, Target: "build"},
		}}),
		git.DiagnosticCheckOK(git.DiagnosticRemote, []git.DiagnosticFinding{{
			Severity: git.DiagnosticWarn,
			Title:    "62 ahead, 12 behind the remote",
			Detail:   "origin/main",
			Advice:   "Push and pull once to bring the branch back in sync.",
			Action:   &git.DiagnosticAction{Kind: git.DiagnosticActionFetch},
		}}),
	}}
}

// diagnosticsCleanReport is the all-clean sweep.
func diagnosticsCleanReport() git.DiagnosticReport {
	return git.DiagnosticReport{Checks: []git.DiagnosticCheck{
		git.DiagnosticCheckOK(git.DiagnosticLargeBlobs, nil),
		git.DiagnosticCheckOK(git.DiagnosticBloat, nil),
		git.DiagnosticCheckOK(git.DiagnosticResidue, nil),
		git.DiagnosticCheckOK(git.DiagnosticIgnoreDirs, nil),
		git.DiagnosticCheckOK(git.DiagnosticIdent, nil),
		git.DiagnosticCheckOK(git.DiagnosticRemote, nil),
		git.DiagnosticCheckOK(git.DiagnosticLFS, nil),
	}}
}

// openDiagnosticsFlow boots the git fixture with the Diagnostic view showing.
func openDiagnosticsFlow(t *testing.T, rep git.DiagnosticReport, err error, hold chan struct{}) (*ui.Tester, *workspaceTab, *diagnosticsFakeBackend) {
	t.Helper()
	return openDiagnosticsFlowSize(t, 1100, 720, rep, err, hold)
}

// openDiagnosticsFlowSize runs the flow at an explicit window size.
func openDiagnosticsFlowSize(t *testing.T, w, h int, rep git.DiagnosticReport, err error, hold chan struct{}) (*ui.Tester, *workspaceTab, *diagnosticsFakeBackend) {
	t.Helper()
	if _, lookErr := exec.LookPath("git"); lookErr != nil {
		t.Skip("git not installed")
	}
	dir := scratchGitRepo(t, map[string]string{"main.go": "package main\n"})
	resetAppState()
	tr := ui.NewTester(app.view, float32(w), float32(h))
	tr.SetDark(true)
	if openErr := app.openTab(dir); openErr != nil {
		t.Fatalf("open: %v", openErr)
	}
	tab := app.tab()
	tab.mu.Lock()
	fake := &diagnosticsFakeBackend{RepoBackend: tab.backend, rep: rep, err: err, hold: hold}
	tab.backend = fake
	tab.viewSel = viewDiagnostics
	tab.mu.Unlock()
	// Clear a staged diagnostics ask from a previous test.
	app.mu.Lock()
	app.confirm.diagnostics.Set(false)
	app.invalidate()
	app.mu.Unlock()
	t.Cleanup(resetAppState)
	pump(tr, 4)
	return tr, tab, fake
}

// waitDiagnostic pumps until a sweep has landed and nothing is running.
func waitDiagnostics(t *testing.T, tab *workspaceTab) {
	t.Helper()
	deadline := time.Now().Add(slowWait(8 * time.Second))
	for time.Now().Before(deadline) {
		tab.mu.Lock()
		loaded, busy := tab.diagnosticsLoaded, tab.diagnosticsBusy
		tab.mu.Unlock()
		if loaded && !busy {
			return
		}
		time.Sleep(20 * time.Millisecond)
	}
	t.Fatal("the diagnostics report never landed")
}

// TestDiagnosticLandingDoesNotRebuild pins the sweep's version-driven band: a
// re-run flips the busy face and lands the report through diagnosticsVer, so
// the page (its hover, the rail) stands rather than remaking.
func TestDiagnosticLandingDoesNotRebuild(t *testing.T) {
	tr, tab, _ := openDiagnosticsFlow(t, diagnosticsWarnReport(), nil, nil)
	waitDiagnostics(t, tab)
	pump(tr, 4)
	ver := app.ver.Peek()
	start := tab.diagnosticsVer.Peek()
	go tab.loadDiagnostics()
	deadline := time.Now().Add(slowWait(8 * time.Second))
	for time.Now().Before(deadline) {
		pump(tr, 1)
		tab.mu.Lock()
		busy := tab.diagnosticsBusy
		tab.mu.Unlock()
		// Both publishes (the busy flip and the landing) must land before
		// the assertion, so the band re-ran through the signal.
		if !busy && tab.diagnosticsVer.Peek() >= start+2 {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	pump(tr, 4)
	if got := app.ver.Peek(); got != ver {
		t.Fatalf("a diagnostics re-run rebuilt the page (ver %d -> %d)", ver, got)
	}
	if !tr.HasText("2 to fix · 2 notices") {
		t.Fatalf("the re-run lost the report face: %v", tr.Texts())
	}
	if u := tr.Untracked(); len(u) > 0 {
		t.Fatalf("the diagnostics band reads signals outside a binding: %v", u)
	}
}

// diagnosticsPNG writes one probe PNG for the human reviewer.
func diagnosticsPNG(t *testing.T, tr *ui.Tester, name string) {
	t.Helper()
	if !shotsEnabled() {
		return
	}
	settleShot(tr)
	dir := "/tmp/diagnostics-png"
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

// waitDiagnosticActing waits until a verb is in flight.
func waitDiagnosticActing(t *testing.T, tab *workspaceTab, tr *ui.Tester) {
	t.Helper()
	deadline := time.Now().Add(slowWait(8 * time.Second))
	for time.Now().Before(deadline) {
		tab.mu.Lock()
		acting := tab.diagnosticsActing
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

// diagnosticsMapTree is a small map fixture with families and hidden cells.
func diagnosticsMapTree() *git.DiagnosticMapNode {
	const mb = 1 << 20
	return &git.DiagnosticMapNode{
		Name:  "zeta-fixture",
		Path:  "",
		Bytes: 346 * mb,
		Children: []*git.DiagnosticMapNode{
			{
				Name:  "assets",
				Path:  "assets",
				Bytes: 146 * mb,
				Files: []*git.DiagnosticMapFile{
					{Name: "video.mp4", Path: "assets/video.mp4", Size: 96 * mb},
					{Name: "demo.mov", Path: "assets/demo.mov", Size: 50 * mb, Ignored: true},
				},
			},
			{
				Name:  "src",
				Path:  "src",
				Bytes: 50 * mb,
				Files: []*git.DiagnosticMapFile{
					{Name: "main.go", Path: "src/main.go", Size: 30 * mb},
					{Name: "util.go", Path: "src/util.go", Size: 20 * mb},
				},
			},
			{
				Name:  "build",
				Path:  "build",
				Bytes: 100 * mb,
				Files: []*git.DiagnosticMapFile{
					{Name: "cache.bin", Path: "build/cache.bin", Size: 100 * mb, Ignored: true},
				},
				Ignored: true,
			},
		},
	}
}

// diagnosticsMapReport attaches the fixture map to the warn sweep.
func diagnosticsMapReport() git.DiagnosticReport {
	rep := diagnosticsWarnReport()
	rep.Map = diagnosticsMapTree()
	return rep
}

// diagnosticsMapScene rebuilds the scene the stage paints for the current
// focus. The stage's own cache is private to the view package; the
// rebuilt scene is deterministic from (root, focus, stage box).
func diagnosticsMapScene(t *testing.T, tr *ui.Tester, tab *workspaceTab) (*bubble.Scene, string) {
	t.Helper()
	tab.mu.Lock()
	root := tab.diagnosticsReport.Map
	focus := tab.diagnosticsFocusPath
	tab.mu.Unlock()
	if root == nil {
		return nil, focus
	}
	rect, ok := tr.Find("Repository map")
	if !ok {
		return nil, focus
	}
	return bubble.BuildScene(root, focus, bubble.Rect{W: float64(rect.W), H: float64(rect.H)}), focus
}

// diagnosticsMapCell fetches one cell by worktree path.
func diagnosticsMapCell(t *testing.T, tr *ui.Tester, tab *workspaceTab, path string) (bubble.Cell, bool) {
	t.Helper()
	scene, _ := diagnosticsMapScene(t, tr, tab)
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

// diagnosticsMapHidden asks the painter's hidden-voice override for a cell.
func diagnosticsMapHidden(t *testing.T, tr *ui.Tester, tab *workspaceTab, path string) bool {
	t.Helper()
	scene, _ := diagnosticsMapScene(t, tr, tab)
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

// diagnosticsMapPointIn finds a window point hitting only one cell.
func diagnosticsMapPointIn(t *testing.T, tr *ui.Tester, tab *workspaceTab, path string) (float32, float32) {
	t.Helper()
	scene, _ := diagnosticsMapScene(t, tr, tab)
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
	rect, ok := tr.Find("Repository map")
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

// diagnosticsMapCenter returns a cell's window position.
func diagnosticsMapCenter(t *testing.T, tr *ui.Tester, tab *workspaceTab, path string) (float32, float32) {
	t.Helper()
	cell, ok := diagnosticsMapCell(t, tr, tab, path)
	if !ok {
		t.Fatalf("the scene never grew a cell for %q", path)
	}
	rect, ok := tr.Find("Repository map")
	if !ok {
		t.Fatal("the bubble stage never mounted")
	}
	return rect.X + float32(cell.Center.X), rect.Y + float32(cell.Center.Y)
}

// diagnosticsMapRichTree is a realistic nine-directory probe fixture.
func diagnosticsMapRichTree() *git.DiagnosticMapNode {
	const mb = 1 << 20
	dirWith := func(name string, size int64, kids ...*git.DiagnosticMapFile) *git.DiagnosticMapNode {
		n := &git.DiagnosticMapNode{Name: name, Path: name, Bytes: size * mb}
		n.Files = append(n.Files, kids...)
		return n
	}
	f := func(name, dir string, size int64) *git.DiagnosticMapFile {
		return &git.DiagnosticMapFile{Name: name, Path: dir + "/" + name, Size: size * mb}
	}
	return &git.DiagnosticMapNode{
		Name: "repo-fixture", Path: "", Bytes: 1450 * mb,
		Children: []*git.DiagnosticMapNode{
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
				Files: []*git.DiagnosticMapFile{{Name: "cache.bin", Path: "cache/cache.bin", Size: 60 * mb, Ignored: true}},
			}, {
				Name: "dotgen", Path: "dotgen", Bytes: 12 * mb, Ignored: true,
				Files: []*git.DiagnosticMapFile{{Name: "dot.bin", Path: "dotgen/dot.bin", Size: 9 * mb, Ignored: true}},
			},
		},
	}
}
