package serow

// discardlines_ui_test.go covers the diff's selected-line discard flow:
// line-number selection, the header action's enabled state, the confirm,
// the worktree rewrite and clean-buffer refresh.

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/editor"
)

// discardLinesRepo builds a git repository with a two-hunk worktree edit.
func discardLinesRepo(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	gitRun(t, dir, "init", "-q", "--initial-branch=main")
	gitRun(t, dir, "config", "user.name", "Tester")
	gitRun(t, dir, "config", "user.email", "tester@example.com")
	gitRun(t, dir, "config", "commit.gpgsign", "false")
	var old strings.Builder
	for i := range 15 {
		old.WriteString("line" + string(rune('a'+i)) + "\n")
	}
	if err := writeWorktreeFile(dir+"/line.txt", old.String()); err != nil {
		t.Fatal(err)
	}
	gitRun(t, dir, "add", ".")
	gitRun(t, dir, "commit", "-q", "-m", "base")
	body := old.String()
	body = strings.Replace(body, "lineb\n", "LINEB\n", 1)
	body = strings.Replace(body, "linek\n", "LINEK\n", 1)
	body += "extra\n"
	if err := writeWorktreeFile(dir+"/line.txt", body); err != nil {
		t.Fatal(err)
	}
	return dir
}

// discardLinesMessageText mirrors the fixture's expected worktree after
// reverting the first changed line (new-side line 1).
const wantAfterDiscardLine1 = "linea\nlineb\nlinec\nlined\nlinee\nlinef\nlineg\nlineh\nlinei\nlinej\nLINEK\nlinel\nlinem\nlinen\nlineo\nextra\n"

// openDiscardDiff opens the fixture on the Changes surface with the
// worktree diff landed.
func openDiscardDiff(t *testing.T) (*ui.Tester, *workspaceTab, string) {
	t.Helper()
	dir := discardLinesRepo(t)
	resetAppState()
	t.Cleanup(resetAppState)
	if err := app.openTab(dir); err != nil {
		t.Fatalf("open: %v", err)
	}
	tr := ui.NewTester(app.view, float32(1100), float32(720))
	tr.SetDark(true)
	pump(tr, 10)
	wt := app.tab()
	wt.selFile, wt.pickedFile = "line.txt", "line.txt"
	app.invalidate()
	deadline := time.Now().Add(slowWait(6 * time.Second))
	for time.Now().Before(deadline) {
		if wt.diffSnapshot() != nil && wt.diffSeat.State != nil {
			break
		}
		pump(tr, 3)
	}
	if wt.diffSeat.State == nil {
		t.Fatalf("the diff viewer never landed: %v", tr.Texts())
	}
	for time.Now().Before(deadline) && len(wt.diffSeat.State.Hunks()) < 2 {
		pump(tr, 3)
	}
	if len(wt.diffSeat.State.Hunks()) < 2 {
		t.Fatalf("the fixture landed %d hunks, want 2", len(wt.diffSeat.State.Hunks()))
	}
	pump(tr, 3)
	return tr, wt, dir
}

// diffGutterProbe clicks line numbers in the diff to find the gutter
// column that selects side and the clicked line's screen Y.
func diffGutterProbe(t *testing.T, tr *ui.Tester, st *editor.DiffState, side editor.DiffSide) (x, probeY float32, probeLine int) {
	t.Helper()
	sz := sizes()
	header, ok := tr.Find("Split")
	if !ok {
		t.Fatalf("the header layout word never showed: %v", tr.Texts())
	}
	headerCenter := header.Y + header.H/2
	probeY = headerCenter + (sz.RowH+2*sz.Gap)/2 + sz.MonoLine/2 + 2
	for _, tryX := range []float32{352, 358, 364, 370, 376, 382, 388, 394, 400} {
		tr.ClickAt(ui.Point{X: tryX, Y: probeY})
		pump(tr, 1)
		r, ok := st.SelectedLines()
		if !ok || r.Side != side {
			continue
		}
		return tryX, probeY, r.Start
	}
	t.Fatalf("no line-number click selected the %v side near y=%.1f", side, probeY)
	return 0, 0, 0
}

// diffLineY derives a target line's screen Y from the probe's LineTop.
func diffLineY(st *editor.DiffState, side editor.DiffSide, probeLine int, probeY float32, target int) float32 {
	return probeY + float32(st.LineTop(side, target)-st.LineTop(side, probeLine))
}

// selectDiffLine clicks line numbers in the diff to select target on
// side. It probes the gutter once to find the column and the vertical
// offset, then derives the target row from LineTop.
func selectDiffLine(t *testing.T, tr *ui.Tester, st *editor.DiffState, side editor.DiffSide, target int) {
	t.Helper()
	x, probeY, probeLine := diffGutterProbe(t, tr, st, side)
	tr.ClickAt(ui.Point{X: x, Y: diffLineY(st, side, probeLine, probeY, target)})
	pump(tr, 2)
	r, ok := st.SelectedLines()
	if !ok || r.Side != side || r.Start != target || r.End != target {
		t.Fatalf("line click selected %+v ok=%v, want side %v line %d", r, ok, side, target)
	}
}

// accessDisabled reads a labeled control's disabled state.
func accessDisabled(t *testing.T, tr *ui.Tester, label string) bool {
	t.Helper()
	info, ok := tr.AccessNamed(label)
	if !ok {
		t.Fatalf("control %q has no accessible node: %v", label, tr.Texts())
	}
	return info.Disabled
}

// TestDiscardSelectedLinesFlow drives selection → confirm → rewrite →
// refreshed diff, and pins the disabled state without a selection.
func TestDiscardSelectedLinesFlow(t *testing.T) {
	tr, wt, dir := openDiscardDiff(t)
	st := wt.diffSeat.State
	if !accessDisabled(t, tr, "Discard selected lines…") {
		t.Fatal("the discard action was enabled without a selection")
	}
	// The first changed line: new-side line 1 (LINEB).
	selectDiffLine(t, tr, st, editor.DiffNew, 1)
	pump(tr, 2)
	if accessDisabled(t, tr, "Discard selected lines…") {
		t.Fatalf("the discard action stayed disabled after selection: %v", tr.Texts())
	}
	writePNG(t, "vcs-discard-lines", tr)
	if err := tr.Click("Discard selected lines…"); err != nil {
		t.Fatalf("discard action click: %v", err)
	}
	pump(tr, 3)
	waitFrameText(t, tr, "Discard line 2 of line.txt? The edit leaves the worktree for good and cannot be undone.")
	if err := tr.Click("Discard lines"); err != nil {
		t.Fatalf("confirm click: %v", err)
	}
	deadline := time.Now().Add(slowWait(8 * time.Second))
	for time.Now().Before(deadline) {
		body, err := os.ReadFile(filepath.Join(dir, "line.txt"))
		if err == nil && string(body) == wantAfterDiscardLine1 {
			break
		}
		pump(tr, 2)
	}
	if body, err := os.ReadFile(filepath.Join(dir, "line.txt")); err != nil || string(body) != wantAfterDiscardLine1 {
		t.Fatalf("worktree after discard = %q (%v), want %q", body, err, wantAfterDiscardLine1)
	}
	// The diff reloads with the reverted line and keeps the second hunk.
	deadline = time.Now().Add(slowWait(8 * time.Second))
	for time.Now().Before(deadline) {
		d := wt.diffSnapshot()
		if d != nil && !strings.Contains(d.New, "LINEB") && strings.Contains(d.New, "LINEK") && strings.Contains(d.New, "extra") {
			break
		}
		pump(tr, 2)
	}
	if d := wt.diffSnapshot(); d == nil || strings.Contains(d.New, "LINEB") || !strings.Contains(d.New, "LINEK") || !strings.Contains(d.New, "extra") {
		t.Fatalf("the diff did not reload the per-line revert: %+v", d)
	}
	pump(tr, 3)
	// A new pair cleared the selection: the action is disabled again.
	if wt.diffSeat.State != nil {
		if _, ok := wt.diffSeat.State.SelectedLines(); ok {
			t.Errorf("the refreshed diff kept a line selection")
		}
	}
	pump(tr, 2)
	if !accessDisabled(t, tr, "Discard selected lines…") {
		t.Fatalf("the discard action stayed enabled after the revert: %v", tr.Texts())
	}
}

// TestDiscardLinesOnlyOnWorktreeSide pins the absent action on the
// Staged and All comparison sides and in a group review.
func TestDiscardLinesOnlyOnWorktreeSide(t *testing.T) {
	tr, tab, _ := openDiffFlow(t)
	waitDiffKey(t, tr, tab, diffKey("code.go", true))
	if tr.HasText("Discard selected lines…") {
		t.Errorf("the Staged diff offered line discard: %v", tr.Texts())
	}
	if err := tr.Click("Comparison side: Staged; click to change"); err != nil {
		t.Fatalf("mode chip to All: %v", err)
	}
	waitDiffKey(t, tr, tab, diffAll.key("code.go"))
	if tr.HasText("Discard selected lines…") {
		t.Errorf("the All diff offered line discard: %v", tr.Texts())
	}
	if err := tr.Click("Comparison side: All; click to change"); err != nil {
		t.Fatalf("mode chip to Worktree: %v", err)
	}
	waitDiffKey(t, tr, tab, diffKey("code.go", false))
	waitFrameText(t, tr, "Discard selected lines…")

	// A group review tab is multi-file and read-only.
	deadline := time.Now().Add(slowWait(8 * time.Second))
	for time.Now().Before(deadline) && !menuShows(tr, "Review worktree changes") {
		if err := tr.Click("Review changes"); err != nil {
			t.Fatalf("review menu: %v", err)
		}
		pump(tr, 1)
	}
	if err := chooseMenu(tr, "Review worktree changes"); err != nil {
		t.Fatalf("group review item: %v", err)
	}
	pump(tr, 5)
	if tr.HasText("Discard selected lines…") {
		t.Errorf("the group diff offered line discard: %v", tr.Texts())
	}
}

// TestDiscardLinesRefreshesCleanEditorAndRefusesDirty pins the open
// buffer contract: a clean code buffer takes the new text and baseline;
// a dirty one refuses the discard.
func TestDiscardLinesRefreshesCleanEditorAndRefusesDirty(t *testing.T) {
	dir := discardLinesRepo(t)
	resetAppState()
	t.Cleanup(resetAppState)
	if err := app.openTab(dir); err != nil {
		t.Fatalf("open: %v", err)
	}
	tr := ui.NewTester(app.view, float32(1100), float32(720))
	tr.SetDark(true)
	pump(tr, 10)
	wt := app.tab()
	app.openCodeTab(wt, "line.txt")
	pump(tr, 8)
	findCode := func() *fileTab {
		for i := range wt.openFiles {
			if wt.openFiles[i].kind == fileCode && wt.openFiles[i].path == "line.txt" {
				return &wt.openFiles[i]
			}
		}
		return nil
	}
	if ct := findCode(); ct == nil || ct.ed == nil {
		t.Fatalf("the code tab never built an editor")
	}
	// Open the worktree diff tab beside it and activate it.
	app.openDiffTab(wt, "line.txt", false)
	pump(tr, 4)
	ft := wt.activeFileTab()
	if ft == nil || ft.kind != fileDiff {
		t.Fatalf("the diff tab never opened: %+v", ft)
	}
	deadline := time.Now().Add(slowWait(6 * time.Second))
	for time.Now().Before(deadline) && (ft.diffSeat.State == nil || ft.diffSeat.Pair == nil) {
		pump(tr, 3)
	}
	if ft.diffSeat.State == nil || ft.diffSeat.Pair == nil {
		t.Fatalf("the diff tab viewer never landed: %v", tr.Texts())
	}
	pump(tr, 3)
	selectDiffLine(t, tr, ft.diffSeat.State, editor.DiffNew, 1)
	pump(tr, 2)
	if err := tr.Click("Discard selected lines…"); err != nil {
		t.Fatalf("discard action click: %v", err)
	}
	pump(tr, 3)
	if err := tr.Click("Discard lines"); err != nil {
		t.Fatalf("confirm click: %v", err)
	}
	deadline = time.Now().Add(slowWait(8 * time.Second))
	for time.Now().Before(deadline) {
		if ct := findCode(); ct != nil && ct.ed != nil && !ct.dirty() && bufferString(ct.ed.Buffer) == wantAfterDiscardLine1 {
			break
		}
		pump(tr, 2)
	}
	if ct := findCode(); ct == nil || ct.ed == nil || ct.dirty() || bufferString(ct.ed.Buffer) != wantAfterDiscardLine1 {
		text := "<nil>"
		dirty := true
		if ct != nil && ct.ed != nil {
			text, dirty = bufferString(ct.ed.Buffer), ct.dirty()
		}
		t.Fatalf("the clean editor did not refresh: dirty=%v text=%q", dirty, text)
	}

	// Dirty the buffer, then a second discard must refuse and leave the
	// worktree untouched.
	before := `linea
lineb
linec
lined
linee
linef
lineg
lineh
linei
linej
LINEK
linel
linem
linen
lineo
extra
`
	// Change LINEK back to a fresh dirty edit so a discard would act.
	dirtyWork := strings.Replace(before, "LINEK\n", "LINEK2\n", 1)
	if err := writeWorktreeFile(dir+"/line.txt", dirtyWork); err != nil {
		t.Fatal(err)
	}
	if ct := findCode(); ct != nil && ct.ed != nil {
		ct.ed.Buffer.Set("dirty buffer text\n")
	} else {
		t.Fatal("the code tab lost its editor")
	}
	pump(tr, 4)
	// Reload the diff tab's worktree pair after the external edit.
	wt.mu.Lock()
	wt.diff, wt.diffFile = nil, ""
	wt.mu.Unlock()
	wt.loadStatus()
	pump(tr, 4)
	deadline = time.Now().Add(slowWait(6 * time.Second))
	for time.Now().Before(deadline) {
		if ft.diffSeat.State != nil && ft.diffSeat.Pair != nil && ft.diffSeat.Pair.New == dirtyWork {
			break
		}
		pump(tr, 3)
	}
	selectDiffLine(t, tr, ft.diffSeat.State, editor.DiffNew, 10)
	pump(tr, 2)
	if err := tr.Click("Discard selected lines…"); err != nil {
		t.Fatalf("dirty discard action click: %v", err)
	}
	pump(tr, 3)
	if err := tr.Click("Discard lines"); err != nil {
		t.Fatalf("dirty confirm click: %v", err)
	}
	waitFrameText(t, tr, "discard lines: save or close line.txt first")
	if body, err := os.ReadFile(filepath.Join(dir, "line.txt")); err != nil || string(body) != dirtyWork {
		t.Fatalf("the refused discard touched the worktree: %q (%v)", body, err)
	}
}

// TestDiscardSelectedLinesRange drags a multi-line range across the
// second hunk: only that range reverts, the earlier edit stays.
func TestDiscardSelectedLinesRange(t *testing.T) {
	tr, wt, dir := openDiscardDiff(t)
	st := wt.diffSeat.State
	x, probeY, probeLine := diffGutterProbe(t, tr, st, editor.DiffNew)
	// Shift-click extends the selection from probeLine to line 15 (the
	// appended "extra" line), covering the second hunk and the append.
	fromY := diffLineY(st, editor.DiffNew, probeLine, probeY, 10)
	toY := diffLineY(st, editor.DiffNew, probeLine, probeY, 15)
	tr.ClickAt(ui.Point{X: x, Y: fromY})
	pump(tr, 2)
	tr.HoldModifiers(ui.Shift)
	tr.ClickAt(ui.Point{X: x, Y: toY})
	tr.HoldModifiers(0)
	pump(tr, 2)
	if r, ok := st.SelectedLines(); !ok || r.Side != editor.DiffNew || r.Start != 10 || r.End != 15 {
		t.Fatalf("shift-click selection = %+v ok=%v, want new lines 10..15", r, ok)
	}
	if err := tr.Click("Discard selected lines…"); err != nil {
		t.Fatalf("discard action click: %v", err)
	}
	pump(tr, 3)
	waitFrameText(t, tr, "Discard lines 11–16 of line.txt? The edits leave the worktree for good and cannot be undone.")
	if err := tr.Click("Discard lines"); err != nil {
		t.Fatalf("confirm click: %v", err)
	}
	want := "linea\nLINEB\nlinec\nlined\nlinee\nlinef\nlineg\nlineh\nlinei\nlinej\nlinek\nlinel\nlinem\nlinen\nlineo\n"
	deadline := time.Now().Add(slowWait(8 * time.Second))
	for time.Now().Before(deadline) {
		body, err := os.ReadFile(filepath.Join(dir, "line.txt"))
		if err == nil && string(body) == want {
			break
		}
		pump(tr, 2)
	}
	if body, err := os.ReadFile(filepath.Join(dir, "line.txt")); err != nil || string(body) != want {
		t.Fatalf("range discard = %q (%v), want %q", body, err, want)
	}
}
