package crane

import (
	"os"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/editor"
)

func TestDiffHeaderControls(t *testing.T) {
	tr, wt := openTwoHunkDiff(t, true)
	st := wt.diffEd
	if n := len(st.Hunks()); n != 2 {
		t.Fatalf("hunks = %d, want 2", n)
	}
	pump(tr, 4)
	if !tr.HasText("2 changes") {
		t.Fatalf("the header's change count is missing: %v", tr.Texts())
	}
	clickRevealed(t, tr, "Next change")
	pump(tr, 3)
	if i, inside := st.CurrentHunk(); !inside || i != 0 {
		t.Fatalf("first next = %d/%v, want hunk 0", i, inside)
	}
	clickRevealed(t, tr, "Next change")
	pump(tr, 3)
	if i, inside := st.CurrentHunk(); !inside || i != 1 {
		t.Fatalf("second next = %d/%v, want hunk 1", i, inside)
	}
	clickRevealed(t, tr, "Previous change")
	pump(tr, 3)
	if i, inside := st.CurrentHunk(); !inside || i != 0 {
		t.Fatalf("previous = %d/%v, want hunk 0", i, inside)
	}

	// The keyboard lane (ED-Q2): the diff takes the keyboard with a
	// press, and Alt+↓/↑ walk the changes the buttons do.
	tr.Press(700, 220)
	pump(tr, 2)
	tr.Key(ui.Alt, ui.KeyDown)
	pump(tr, 3)
	if i, inside := st.CurrentHunk(); !inside || i != 1 {
		t.Fatalf("Alt+Down = %d/%v, want hunk 1", i, inside)
	}
	tr.Key(ui.Alt, ui.KeyUp)
	pump(tr, 3)
	if i, inside := st.CurrentHunk(); !inside || i != 0 {
		t.Fatalf("Alt+Up = %d/%v, want hunk 0", i, inside)
	}
	// A held press locks hover to the pressed element.
	tr.Release(700, 220)
	pump(tr, 2)

	// The layout switch: the live viewer re-lays in place and the word
	// flips to the next action.
	clickRevealed(t, tr, "Split")
	pump(tr, 3)
	if !app.diffSplit || st.Layout != editor.DiffSplit {
		t.Fatalf("layout = split %v pref %v, want split", st.Layout, app.diffSplit)
	}
	if !tr.HasText("Unified") {
		t.Fatalf("the toggle did not flip its word: %v", tr.Texts())
	}
	clickRevealed(t, tr, "Unified")
	pump(tr, 3)
	if app.diffSplit || st.Layout != editor.DiffUnified {
		t.Fatalf("layout = %v pref %v, want unified", st.Layout, app.diffSplit)
	}
}

// TestDiffHeaderNarrowWindow pins the narrow read: with a long file
// name and a 760px window, the header yields the NAME first (it
// truncates) and keeps every control inside the card — the controls
// were an overflow risk before the name learned to shrink.
func TestDiffHeaderNarrowWindow(t *testing.T) {
	name := "an_extremely_long_component_file_name_for_narrow_windows.go"
	resetAppState()
	if err := app.openTab(twoHunkRepoNamed(t, name)); err != nil {
		t.Fatalf("open: %v", err)
	}
	tr := ui.NewTester(app.view, 760, 640)
	tr.SetDark(true)
	pump(tr, 10)
	wt := app.tab()
	if wt == nil {
		t.Fatal("no tab")
	}
	wt.selFile, wt.pickedFile = name, name
	deadline := time.Now().Add(slowWait(6 * time.Second))
	for time.Now().Before(deadline) && (wt.diffSnapshot() == nil || wt.diffEd == nil || len(wt.diffEd.Hunks()) < 2) {
		pump(tr, 3)
	}
	if wt.diffEd == nil {
		t.Fatalf("the diff viewer never landed: %v", tr.Texts())
	}
	pump(tr, 4)
	for _, label := range []string{"Previous change", "Next change", "Split", "Stage file"} {
		r, ok := tr.Find(label)
		if !ok {
			t.Fatalf("the narrow header lost %q: %v", label, tr.Texts())
		}
		if r.X < 0 || r.X+r.W > 760 {
			t.Errorf("%q rides outside the window: %+v", label, r)
		}
	}
}

// TestDumpDiffControls renders the header's change lane in both themes,
// with the split face as the second shot.
func TestDumpDiffControls(t *testing.T) {
	out := "../../bin/crane"
	if err := os.MkdirAll(out, 0o755); err != nil {
		t.Fatal(err)
	}
	for _, dark := range []bool{true, false} {
		suffix := "light"
		if dark {
			suffix = "dark"
		}
		tr, _ := openTwoHunkDiff(t, dark)
		pump(tr, 4)
		// The resting and intent faces are both archived.
		writeShot(t, out+"/diff-controls-rest-"+suffix+".png", tr)
		if r, ok := tr.Find("Stage file"); ok {
			tr.Move(r.X+r.W/2, r.Y+r.H/2)
			pump(tr, 2)
		}
		writeShot(t, out+"/diff-controls-"+suffix+".png", tr)
		clickRevealed(t, tr, "Split")
		pump(tr, 6)
		writeShot(t, out+"/diff-controls-split-"+suffix+".png", tr)
	}
}

// TestDiffFlow checks both diff sides against git blobs.
func TestDiffFlow(t *testing.T) {
	tr, tab, dir := openDiffFlow(t)

	// The included row pulled the index diff first.
	d := waitDiffKey(t, tr, tab, diffKey("code.go", true))
	if d.Binary || d.Truncated {
		t.Fatalf("a text diff landed marked %v/%v", d.Binary, d.Truncated)
	}
	if want := codeGoHead; d.Old != want {
		t.Errorf("the staged pair's old side drifted from HEAD's blob:\n got %q\nwant %q", d.Old, want)
	}
	if want := "module zeta\n\n// worktree edit, unstaged\nfunc dirty() {}\n"; d.New != want {
		t.Errorf("the staged pair's new side drifted from the index:\n got %q\nwant %q", d.New, want)
	}

	// The header's switch unstages: the pane re-aims at the worktree,
	// the selection surviving the file's move between the sections.
	// The unstage resets the index to HEAD, so the worktree pair's old
	// side IS HEAD's blob again and the whole edit (both lines) rides
	// the new side.
	clickRevealed(t, tr, "Unstage file")
	pump(tr, 8)
	d = waitDiffKey(t, tr, tab, diffKey("code.go", false))
	if tab.selFile != "code.go" {
		t.Fatalf("the unstage dropped the selection: %q", tab.selFile)
	}
	if d.Old != codeGoHead {
		t.Errorf("after the unstage, the pair's old side is not HEAD's blob:\n got %q\nwant %q", d.Old, codeGoHead)
	}
	raw, err := os.ReadFile(dir + "/code.go")
	if err != nil {
		t.Fatalf("read worktree: %v", err)
	}
	if d.New != string(raw) {
		t.Errorf("the worktree pair's new side is not the file:\n got %q\nwant %q", d.New, string(raw))
	}

	// ... and back in: the index diff returns, richer by the second edit.
	clickRevealed(t, tr, "Stage file")
	pump(tr, 8)
	d = waitDiffKey(t, tr, tab, diffKey("code.go", true))
	if d.New == codeGoHead || d.Old == d.New {
		t.Errorf("the re-staged pair lost the two sides: old %d new %d bytes", len(d.Old), len(d.New))
	}
	if d.Adds <= 0 || d.Dels <= 0 {
		t.Errorf("the pane's counters went quiet: +%d −%d", d.Adds, d.Dels)
	}
	if !strings.Contains(d.New, "yet another line") {
		t.Errorf("the staged pair's new side never took the second edit: %q", d.New)
	}
}

// TestStageLinesFlow stages one pointed line and re-aims.
func TestStageLinesFlow(t *testing.T) {
	tr, tab, dir := openDiffFlow(t)
	waitDiffKey(t, tr, tab, diffKey("code.go", true))
	// The line button rides the unstaged face alone.
	clickRevealed(t, tr, "Unstage file")
	waitDiffKey(t, tr, tab, diffKey("code.go", false))

	// The unstaged diff's new side: 4 lines, the last one the new
	// comment. Sweep the code face for the hover button — it paints
	// under the pointer, on the gutter side — and note the LOWEST row
	// it ever showed on: contextual lines answer too, and staging a
	// context line is a no-op, so the pick must be the file's last
	// (added) line.
	bestY := float32(-1)
	for y := float32(110); y < 320; y += 5 {
		tr.Move(365, y)
		pump(tr, 1)
		if r, ok := tr.Find("Stage line"); ok && r.Y > bestY {
			bestY = r.Y
		}
	}
	if bestY < 0 {
		t.Fatalf("the stage-line button never showed over the diff")
	}
	tr.Move(365, bestY+2)
	pump(tr, 1)
	if err := tr.Click("Stage line"); err != nil {
		t.Fatalf("stage-line click: %v (texts %v)", err, tr.Texts())
	}
	pump(tr, 8)
	// The staged line lands where alignment puts it.
	want := gitRun(t, dir, "show", ":code.go")
	if wantWant := "module zeta\n\n// commit 6 of the scratch repository\nfunc f6() {}\nfunc dirty() {}"; want != wantWant {
		t.Errorf("the picked line staged %q, want %q", want, wantWant)
	}
	if strings.Contains(want, "worktree edit") {
		t.Errorf("the whole file staged — the pick was not line-level: %q", want)
	}
	// A partially staged file shows the staged diff on the included pick.
	d := waitDiffKey(t, tr, tab, diffKey("code.go", true))
	if !strings.Contains(d.New, "func dirty() {}") || strings.Contains(d.New, "yet another line") {
		t.Errorf("the pane never re-aimed at the fresh index: %q", d.New)
	}
}

// TestDiffAllMode pins the header's third side: All diffs HEAD against
// the worktree, folding staged and unstaged edits into one pair.
func TestDiffAllMode(t *testing.T) {
	tr, tab, dir := openDiffFlow(t)
	waitDiffKey(t, tr, tab, diffKey("code.go", true))
	// The cycle chip: Staged → All.
	if err := tr.Click("Comparison side: Staged; click to change"); err != nil {
		t.Fatalf("mode chip: %v (texts %v)", err, tr.Texts())
	}
	pump(tr, 6)
	d := waitDiffKey(t, tr, tab, diffAll.key("code.go"))
	raw, err := os.ReadFile(dir + "/code.go")
	if err != nil {
		t.Fatalf("read worktree: %v", err)
	}
	if d.Old != codeGoHead {
		t.Errorf("All's old side is not HEAD: %q", d.Old)
	}
	if d.New != string(raw) {
		t.Errorf("All's new side is not the worktree:\n got %q\nwant %q", d.New, string(raw))
	}
	if d.Adds <= 0 || d.Dels <= 0 {
		t.Errorf("All's counters went quiet: +%d −%d", d.Adds, d.Dels)
	}
	// All → Worktree.
	if err := tr.Click("Comparison side: All; click to change"); err != nil {
		t.Fatalf("mode chip back: %v (texts %v)", err, tr.Texts())
	}
	pump(tr, 6)
	waitDiffKey(t, tr, tab, diffKey("code.go", false))
}
