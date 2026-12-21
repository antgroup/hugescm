package serow

import (
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"github.com/antgroup/hugescm/internal/serow/bubble"
	"github.com/antgroup/hugescm/internal/serow/git"
)

// TestDiagnosticLandingWaitsForTheRelease pins the diagnostics press gate: a
// sweep landing that arrives while the pointer is down repaints the band
// on the release, not under an action button's click.
func TestDiagnosticLandingWaitsForTheRelease(t *testing.T) {
	tr, tab, _ := openDiagnosticsFlow(t, diagnosticsWarnReport(), nil, nil)
	waitDiagnostics(t, tab)
	r, ok := tr.Find("Diagnostics: Clean up")
	if !ok {
		t.Fatalf("the action button never showed: %v", tr.Texts())
	}
	// The press holds the pointer down across the frames; releasing it
	// opens the verb's confirm, which the test closes.
	app.confirm.diagnostics.Set(false)
	tr.PressButton(r.Center(), 0, 1)
	pump(tr, 1)
	before := tab.diagnosticsVer.Peek()
	tab.publishDiagnostics()
	pump(tr, 2)
	if got := tab.diagnosticsVer.Peek(); got != before {
		t.Fatalf("a diagnostics landing bumped diagnosticsVer under the pointer (%d -> %d)", before, got)
	}
	if !tab.diagnosticsHeld {
		t.Fatal("the diagnostics landing was not parked while the pointer was down")
	}
	tr.ReleaseButton(r.Center(), 0)
	pump(tr, 3)
	if got := tab.diagnosticsVer.Peek(); got == before {
		t.Fatal("the parked diagnostics landing never landed after the release")
	}
	app.confirm.diagnostics.Set(false)
}

// TestDiagnosticUIWarnSummary checks the summary line and lazy sweep.
func TestDiagnosticUIWarnSummary(t *testing.T) {
	tr, tab, fake := openDiagnosticsFlow(t, diagnosticsWarnReport(), nil, nil)
	_ = tab
	waitDiagnostics(t, tab)
	pump(tr, 4)
	if !tr.HasText("DIAGNOSTICS") {
		t.Errorf("the Diagnostic view never became the header: %v", tr.Texts())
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
	diagnosticsPNG(t, tr, "01-summary-warn.png")
}

// TestDiagnosticRingSweepSurvivesRebuild pins the ring's sweep to its own
// clock: an unrelated page rebuild (a watcher event, the perf tick) must
// not replay it, or the arc reads as a spinner that never rests.
func TestDiagnosticRingSweepSurvivesRebuild(t *testing.T) {
	tr, tab, _ := openDiagnosticsFlow(t, diagnosticsWarnReport(), nil, nil)
	waitDiagnostics(t, tab)
	pump(tr, 4)
	st := &tab.diagnosticsUI
	at := st.RingAt
	if at.IsZero() || st.RingRatio == 0 {
		t.Fatalf("the ring never swept: at=%v ratio=%v", at, st.RingRatio)
	}
	app.invalidate()
	pump(tr, 4)
	if !st.RingAt.Equal(at) {
		t.Errorf("an unrelated rebuild replayed the sweep: %v -> %v", at, st.RingAt)
	}
	// A changed share does restart it.
	tab.mu.Lock()
	if tab.diagnosticsReport.Summary != nil {
		tab.diagnosticsReport.Summary.StoreBytes *= 2
	}
	tab.mu.Unlock()
	app.invalidate()
	pump(tr, 3)
	if st.RingAt.Equal(at) {
		t.Errorf("a changed share did not restart the sweep")
	}
}

// TestDiagnosticUITerminalG2 checks the diagnostics page mounts no terminal.
func TestDiagnosticUITerminalG2(t *testing.T) {
	tr, tab, _ := openDiagnosticsFlow(t, diagnosticsWarnReport(), nil, nil)
	waitDiagnostics(t, tab)
	app.termOpen = true
	app.invalidate()
	app.termCollapsed = false
	app.invalidate()
	app.termZoom = false
	app.invalidate()
	app.midH.Set(260)
	app.invalidate()
	pump(tr, 6)
	if _, ok := tr.Find("Terminal card"); ok {
		t.Errorf("the diagnostics page still shows the open seat: %v", tr.Texts())
	}
	if !app.termOpen || app.termZoom || app.termCollapsed || app.midH.Peek() != 260 {
		t.Fatalf("the diagnostics visibility touched the state machine: open %v / bar %v / zoom %v / midH %v",
			app.termOpen, app.termCollapsed, app.termZoom, app.midH.Peek())
	}
	diagnosticsPNG(t, tr, "g2-terminal-hidden.png")
	// The collapsed thin bar hides with the panel.
	app.termCollapsed = true
	app.invalidate()
	pump(tr, 6)
	if _, ok := tr.Find("Terminal bar"); ok {
		t.Errorf("the diagnostics page still shows the thin bar: %v", tr.Texts())
	}
	// leaving the diagnostics restores the seat from the kept values.
	tab.viewSel = viewChanges
	app.invalidate()
	app.termCollapsed = false
	app.invalidate()
	pump(tr, 6)
	if _, ok := tr.Find("Terminal card"); !ok {
		t.Errorf("leaving the diagnostics lost the seat: %v", tr.Texts())
	}
	if !app.termOpen {
		t.Errorf("the round trip closed the panel: open %v", app.termOpen)
	}
}

// TestDiagnosticUICleanReport collapses the face to the success note.
func TestDiagnosticUICleanReport(t *testing.T) {
	tr, tab, _ := openDiagnosticsFlow(t, diagnosticsCleanReport(), nil, nil)
	_ = tab
	waitDiagnostics(t, tab)
	pump(tr, 4)
	if !tr.HasText("Repository is healthy; all checks pass") {
		t.Errorf("the clean report lost its success note: %v", tr.Texts())
	}
	if !tr.HasText("Re-run check") {
		t.Errorf("the rerun button vanished on the clean face: %v", tr.Texts())
	}
	diagnosticsPNG(t, tr, "02-clean.png")
}

// TestDiagnosticUILoadingFace keeps the sweep busy for the skeleton.
func TestDiagnosticUILoadingFace(t *testing.T) {
	hold := make(chan struct{})
	tr, tab, fake := openDiagnosticsFlow(t, diagnosticsWarnReport(), nil, hold)
	if fake.count() != 1 {
		t.Fatalf("the lazy sweep never started: %d runs", fake.count())
	}
	tab.mu.Lock()
	busy, loaded := tab.diagnosticsBusy, tab.diagnosticsLoaded
	tab.mu.Unlock()
	if !busy || loaded {
		t.Fatalf("no honest in-flight face: busy=%v loaded=%v", busy, loaded)
	}
	if !tr.HasText("Re-run check") {
		t.Errorf("the pinned rerun vanished under the skeleton: %v", tr.Texts())
	}
	diagnosticsPNG(t, tr, "03-loading.png")
	// The shimmer probe captures the skeleton mid-sweep.
	diagnosticsPNG(t, tr, "10-shimmer.png")
	close(hold)
	waitDiagnostics(t, tab)
	pump(tr, 4)
	if !tr.HasText("2 to fix · 2 notices") {
		t.Errorf("the released sweep never landed: %v", tr.Texts())
	}
}

// TestDiagnosticUILongAdviceWrap wraps long CJK advice without clipping.
func TestDiagnosticUILongAdviceWrap(t *testing.T) {
	rep := diagnosticsWarnReport()
	rep.Checks = rep.Checks[:1] // one check, one finding: the wrapping is the face
	f := rep.Checks[0].Findings[0]
	f.Advice = strings.Repeat("Move these files into Git LFS, or remove them from history. ", 10)
	f.Detail = strings.Repeat("assets/video·track-one-large-export.mp4 · 96MB；", 6)
	rep.Checks[0].Findings = []git.DiagnosticFinding{f}
	tr, tab, _ := openDiagnosticsFlow(t, rep, nil, nil)
	waitDiagnostics(t, tab)
	pump(tr, 4)
	if !tr.HasText("Large files in history") {
		t.Errorf("the single warn section lost its title: %v", tr.Texts())
	}
	diagnosticsPNG(t, tr, "04-long-advice.png")
}

// TestDiagnosticUIRerunRunning drives a second sweep over a landed report.
func TestDiagnosticUIRerunRunning(t *testing.T) {
	tr, tab, fake := openDiagnosticsFlow(t, diagnosticsWarnReport(), nil, nil)
	waitDiagnostics(t, tab)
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
		busy := tab.diagnosticsBusy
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
	busy := tab.diagnosticsBusy
	tab.mu.Unlock()
	if !busy {
		t.Fatal("the rerun never showed its in-flight face")
	}
	diagnosticsPNG(t, tr, "05-rerun-running.png")
	close(hold)
	waitDiagnostics(t, tab)
}

// TestDiagnosticUIVerbButtons checks every verb button and abort gating.
func TestDiagnosticUIVerbButtons(t *testing.T) {
	tr, tab, fake := openDiagnosticsFlow(t, diagnosticsVerbsReport(), nil, nil)
	waitDiagnostics(t, tab)
	pump(tr, 4)
	// Read buttons by accessible names, not by advice text.
	for _, name := range []string{"Diagnostics: Clean up", "Diagnostics: Add to ignore", "Diagnostics: Fetch"} {
		if _, ok := tr.AccessNamed(name); !ok {
			t.Errorf("%s lost its trailing button: %v", name, tr.Texts())
		}
	}
	if _, ok := tr.AccessNamed("Diagnostics: Abort"); ok {
		t.Errorf("abort rendered while the backend won't honor it: %v", tr.Texts())
	}
	// The capability bit flips on: Abort appears only then.
	fake.mu.Lock()
	fake.canAbort = true
	fake.mu.Unlock()
	app.invalidate()
	pump(tr, 4)
	if _, ok := tr.AccessNamed("Diagnostics: Abort"); !ok {
		t.Errorf("abort never appeared with the backend honoring it: %v", tr.Texts())
	}
	diagnosticsPNG(t, tr, "06-actions.png")
}

// TestDiagnosticUIConfirmCopy checks the confirm copy and automatic re-check.
func TestDiagnosticUIConfirmCopy(t *testing.T) {
	tr, tab, fake := openDiagnosticsFlow(t, diagnosticsVerbsReport(), nil, nil)
	waitDiagnostics(t, tab)
	pump(tr, 4)
	// Ignore's ask uses the finding's target.
	if err := tr.Click("Diagnostics: Add to ignore"); err != nil {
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
	if app.confirm.diagnostics.Peek() {
		t.Error("cancel left the diagnostics ask open")
	}
	// The gc ask rides the dialog to the run: toast + automatic re-check.
	before := fake.count()
	if err := tr.Click("Diagnostics: Clean up"); err != nil {
		t.Fatalf("gc verb click: %v", err)
	}
	pump(tr, 2)
	if !tr.HasText("Run garbage collection? It packs loose objects and drops unreferenced ones; this can take seconds to minutes.") {
		t.Errorf("the gc ask lost its pinned copy: %v", tr.Texts())
	}
	diagnosticsPNG(t, tr, "07-confirm.png")
	if err := tr.Click("Clean up"); err != nil {
		t.Fatalf("dialog confirm click: %v", err)
	}
	waitDiagnostics(t, tab) // the post-verb re-check's own sweep landing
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
	if app.confirm.diagnostics.Peek() {
		t.Error("the confirmed ask never closed")
	}
}

// TestDiagnosticUIBusyChannel checks one busy bit disables every verb.
func TestDiagnosticUIBusyChannel(t *testing.T) {
	tr, tab, fake := openDiagnosticsFlow(t, diagnosticsVerbsReport(), nil, nil)
	waitDiagnostics(t, tab)
	pump(tr, 4)
	fake.mu.Lock()
	fake.canAbort = true
	fake.mu.Unlock()
	app.invalidate()
	pump(tr, 2)
	// The hold keeps gc in flight after the confirm.
	hold := make(chan struct{})
	fake.setVerbHold(hold)
	if err := tr.Click("Diagnostics: Clean up"); err != nil {
		t.Fatalf("gc verb click: %v", err)
	}
	pump(tr, 2)
	if err := tr.Click("Clean up"); err != nil {
		t.Fatalf("dialog confirm click: %v", err)
	}
	waitDiagnosticActing(t, tab, tr)
	pump(tr, 2)
	// The report stayed put under the acting verb.
	if !tr.HasText(".git takes 342MB") {
		t.Errorf("the acting verb wiped the report to a skeleton: %v", tr.Texts())
	}
	// Re-run check is disabled off the same bit.
	if a, ok := tr.AccessByRole(ui.RoleButton, "Re-run the health checks"); !ok || !a.Disabled {
		t.Errorf("the rerun never disabled while a verb ran: ok=%v", ok)
	}
	for _, name := range []string{"Diagnostics: Clean up", "Diagnostics: Add to ignore", "Diagnostics: Abort", "Diagnostics: Fetch"} {
		if a, ok := tr.AccessByRole(ui.RoleButton, name); !ok || !a.Disabled {
			t.Errorf("%s never disabled while a verb ran: ok=%v", name, ok)
		}
	}
	close(hold)
	waitDiagnostics(t, tab) // the post-verb re-check lands
	pump(tr, 3)
	if a, ok := tr.AccessByRole(ui.RoleButton, "Re-run the health checks"); !ok || a.Disabled {
		t.Errorf("the rerun never came back after the verb drained: ok=%v", ok)
	}
}

// TestDiagnosticUIBubbleMap checks the stage, breadcrumb and findings.
func TestDiagnosticUIBubbleMap(t *testing.T) {
	tr, tab, _ := openDiagnosticsFlowSize(t, 1200, 800, diagnosticsMapReport(), nil, nil)
	waitDiagnostics(t, tab)
	pump(tr, 6)
	rect, ok := tr.Find("Repository map")
	if !ok || rect.W < 400 || rect.H < 300 {
		t.Fatalf("the bubble stage never took its full-bleed face: %v %v", ok, rect)
	}
	scene, _ := diagnosticsMapScene(t, tr, tab)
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
		cell, ok := diagnosticsMapCell(t, tr, tab, path)
		if !ok {
			t.Fatalf("the scene lost the %q cell", path)
		}
		if cell.Tone.Role != role {
			t.Errorf("the %q cell spoke role %d, want %d", path, cell.Tone.Role, role)
		}
	}
	if !diagnosticsMapHidden(t, tr, tab, "assets/demo.mov") {
		t.Error("the ignored file never fell to the painter's hidden override")
	}
	if cell, _ := diagnosticsMapCell(t, tr, tab, "assets"); cell.Tone.Family != 0 {
		t.Errorf("the first family cell never took slot A: %d", cell.Tone.Family)
	}
	if cell, _ := diagnosticsMapCell(t, tr, tab, "src"); cell.Tone.Family != 1 {
		t.Errorf("the second family cell never took slot B: %d", cell.Tone.Family)
	}
	if !tr.HasText("zeta-fixture") {
		t.Errorf("the breadcrumb lost its root: %v", tr.Texts())
	}
	// The findings body is the Checks tab; Largest is the default while a map
	// stands.
	if !tr.HasText("Re-run check") || !tr.HasText("Largest") {
		t.Errorf("the panel column lost the diagnostics body: %v", tr.Texts())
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
	diagnosticsPNG(t, tr, "12-bubble-map.png")
}

// TestDiagnosticUIBubbleHover checks the per-frame hover hit chain.
func TestDiagnosticUIBubbleHover(t *testing.T) {
	tr, tab, _ := openDiagnosticsFlowSize(t, 1200, 800, diagnosticsMapReport(), nil, nil)
	waitDiagnostics(t, tab)
	pump(tr, 6)
	// Off the map, nothing hovers.
	tab.mu.Lock()
	hover0 := tab.diagnosticsUI.HoverPath
	tab.mu.Unlock()
	if hover0 != "" {
		t.Fatalf("an idle pointer already hovered %q", hover0)
	}
	x, y := diagnosticsMapCenter(t, tr, tab, "src")
	// The pointer picks the deepest cell under it.
	tr.MoveTo(ui.Point{X: x, Y: y})
	pump(tr, 3)
	tab.mu.Lock()
	hover := tab.diagnosticsUI.HoverPath
	tab.mu.Unlock()
	if hover == "" || !strings.HasPrefix(hover, "src") {
		t.Errorf("the pointer over src hovered %q", hover)
	}
	// A deeper point's center picks that child exactly.
	cx, cy := diagnosticsMapCenter(t, tr, tab, "src/main.go")
	tr.MoveTo(ui.Point{X: cx, Y: cy})
	pump(tr, 3)
	tab.mu.Lock()
	if got := tab.diagnosticsUI.HoverPath; got != "src/main.go" {
		t.Errorf("the pointer over src/main.go hovered %q", got)
	}
	tab.mu.Unlock()
	diagnosticsPNG(t, tr, "13-bubble-hover.png")
}

// TestDiagnosticUIBubbleDrill checks focus zoom, file open and root return.
func TestDiagnosticUIBubbleDrill(t *testing.T) {
	tr, tab, _ := openDiagnosticsFlowSize(t, 1200, 800, diagnosticsMapReport(), nil, nil)
	waitDiagnostics(t, tab)
	pump(tr, 6)
	// Drill into assets by clicking its rim.
	x, y := diagnosticsMapPointIn(t, tr, tab, "assets")
	tr.ClickAt(ui.Point{X: x, Y: y})
	pump(tr, 8)
	tab.mu.Lock()
	focus := tab.diagnosticsFocusPath
	tab.mu.Unlock()
	if focus != "assets" {
		t.Fatalf("the dir click never zoomed: focus %q", focus)
	}
	if !tr.HasText("assets") {
		t.Errorf("the breadcrumb lost the drilled segment: %v", tr.Texts())
	}
	// The scene rebuilt for the focus: the file cells of assets only.
	if _, ok := diagnosticsMapCell(t, tr, tab, "assets/video.mp4"); !ok {
		t.Fatal("the drilled scene never carried the assets files")
	}
	if _, ok := diagnosticsMapCell(t, tr, tab, "src"); ok {
		t.Error("the drilled scene still carries the root's src cell")
	}
	// The Largest list follows the same focus as the stage.
	if !tr.HasText("video.mp4") || !tr.HasText("demo.mov") {
		t.Errorf("the Largest list missed the drilled folder's files: %v", tr.Texts())
	}
	if tr.HasText("util.go") || tr.HasText("main.go") {
		t.Errorf("the Largest list still lists a root-level sibling: %v", tr.Texts())
	}
	diagnosticsPNG(t, tr, "14-bubble-drill.png")
	// The file cell opens the code tab synchronously.
	before := tab.activeFile
	x, y = diagnosticsMapCenter(t, tr, tab, "assets/video.mp4")
	tr.ClickAt(ui.Point{X: x, Y: y})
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
	focus = tab.diagnosticsFocusPath
	tab.mu.Unlock()
	if focus != "" {
		t.Errorf("the root crumb never walked back: focus %q", focus)
	}
	if _, ok := diagnosticsMapCell(t, tr, tab, "src"); !ok {
		t.Error("the root scene never came back after the walk-out")
	}
	// The root list shows its quiet empty note.
	if !tr.HasText("No direct files in this directory") {
		t.Errorf("the root's file-less folder lost its quiet note: %v", tr.Texts())
	}
}

// TestDiagnosticUIBubbleIgnored checks the ignored dir's hidden voice.
func TestDiagnosticUIBubbleIgnored(t *testing.T) {
	tr, tab, _ := openDiagnosticsFlowSize(t, 1200, 800, diagnosticsMapReport(), nil, nil)
	waitDiagnostics(t, tab)
	pump(tr, 6)
	cell, ok := diagnosticsMapCell(t, tr, tab, "build")
	if !ok {
		t.Fatal("the ignored dir never grew a cell")
	}
	if !cell.Ignored || cell.Tone.Role != bubble.RoleHidden {
		t.Errorf("the ignored cell lost its hidden voice: ignored=%v role=%d", cell.Ignored, cell.Tone.Role)
	}
	if !diagnosticsMapHidden(t, tr, tab, "build") {
		t.Error("the ignored cell does not read hidden through the painter's own judge")
	}
	// The ignored cell keeps its label.
	if cell.Label == nil || cell.Label.Name != "build" {
		t.Errorf("the ignored cell lost its label: %+v", cell.Label)
	}
	diagnosticsPNG(t, tr, "15-bubble-ignored.png")
}

// TestDiagnosticUIBubbleNilMap checks the nil-map fallback never panics.
func TestDiagnosticUIBubbleNilMap(t *testing.T) {
	tr, tab, _ := openDiagnosticsFlow(t, diagnosticsWarnReport(), nil, nil)
	waitDiagnostics(t, tab)
	pump(tr, 4)
	if _, ok := tr.Find("Repository map"); ok {
		t.Fatalf("a nil map still mounted the stage")
	}
	if !tr.HasText("DIAGNOSTICS") || !tr.HasText("Large files in history") {
		t.Errorf("the fallback face lost the diagnostics body: %v", tr.Texts())
	}
	if !tr.HasText("Re-run check") {
		t.Errorf("the fallback face lost the rerun: %v", tr.Texts())
	}
}

// TestDiagnosticUIRingZero checks both empty faces draw the zero ring.
func TestDiagnosticUIRingZero(t *testing.T) {
	t.Run("nil summary", func(t *testing.T) {
		rep := diagnosticsWarnReport()
		rep.Summary = nil
		tr, tab, _ := openDiagnosticsFlow(t, rep, nil, nil)
		waitDiagnostics(t, tab)
		pump(tr, 4)
		if !tr.HasText("—") {
			t.Errorf("the nil-Summary ring lost its zero dash: %v", tr.Texts())
		}
		if tr.HasText("Others") {
			t.Errorf("the nil Summary still rendered a map face: %v", tr.Texts())
		}
		if _, ok := tr.AccessNamed("Open diff assets/video.mp4"); ok {
			t.Errorf("the nil Summary still rendered tiles: %v", tr.Texts())
		}
	})
	t.Run("all-zero summary", func(t *testing.T) {
		rep := diagnosticsCleanReport()
		rep.Summary = &git.DiagnosticSummary{}
		tr, tab, _ := openDiagnosticsFlow(t, rep, nil, nil)
		waitDiagnostics(t, tab)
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
		diagnosticsPNG(t, tr, "09-ring-clean.png")
	})
}

// TestDiagnosticUIPanelTabs checks figures, tabs, persistence and focus.
func TestDiagnosticUIPanelTabs(t *testing.T) {
	tr, tab, fake := openDiagnosticsFlowSize(t, 1200, 800, diagnosticsMapReport(), nil, nil)
	waitDiagnostics(t, tab)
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
	if _, ok := tr.AccessNamed("Diagnostics panel tab"); !ok {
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
	if _, ok := tr.AccessNamed("Diagnostics: Clean up"); !ok {
		t.Errorf("the Checks tab lost the finding verbs: %v", tr.Texts())
	}
	if err := tr.Click("Diagnostics: Clean up"); err != nil {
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
	diagnosticsPNG(t, tr, "17-b-panel-diagnostics.png")

	// Drilling updates the list and figures while the hot share stays.
	if err := tr.Click("Largest"); err != nil {
		t.Fatalf("the Largest segment never took the click: %v", err)
	}
	x, y := diagnosticsMapPointIn(t, tr, tab, "assets")
	tr.ClickAt(ui.Point{X: x, Y: y})
	pump(tr, 8)
	tab.mu.Lock()
	focus := tab.diagnosticsFocusPath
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
	diagnosticsPNG(t, tr, "16-b-panel-largest.png")
}

// TestDiagnosticUIBubbleRich drives the realistic packing probe.
func TestDiagnosticUIBubbleRich(t *testing.T) {
	rep := diagnosticsMapReport()
	rep.Map = diagnosticsMapRichTree()
	tr, tab, _ := openDiagnosticsFlowSize(t, 1600, 900, rep, nil, nil)
	waitDiagnostics(t, tab)
	pump(tr, 6)
	scene, _ := diagnosticsMapScene(t, tr, tab)
	if scene == nil {
		t.Fatal("the stage never cached a scene")
	}
	if len(scene.Top) < 10 {
		t.Fatalf("the rich fixture should lay 10+ top cells, got %d (cells %d)", len(scene.Top), len(scene.Cells))
	}
	if len(scene.Cells) <= len(scene.Top) {
		t.Fatalf("nested subdivisions missing: %d cells for %d top cells", len(scene.Cells), len(scene.Top))
	}
	rect, _ := tr.Find("Repository map")
	if rect.W < 600 {
		t.Fatalf("the rich stage lost its full-bleed face: %v", rect)
	}
	diagnosticsPNG(t, tr, "18-bubble-rich.png")
}
