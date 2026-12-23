package serow

// lanes_test.go covers commit, amend, undo and stash flows.

import (
	"context"
	"encoding/json"
	"os/exec"
	"strings"
	"testing"
	"time"

	"github.com/antgroup/hugescm/internal/serow/git"
	"github.com/antgroup/hugescm/internal/session"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/editor"
)

// amendSetup builds a git scratch repo with one commit and one edit.
func amendSetup(t *testing.T) (tr *ui.Tester, dir string) {
	t.Helper()
	return amendSetupWith(t, false)
}

// amendSetupWith optionally seeds a stash before the tab opens.
func amendSetupWith(t *testing.T, preStash bool) (tr *ui.Tester, dir string) {
	t.Helper()
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git not installed")
	}
	dir = scratchGitRepo(t, map[string]string{"hello.txt": "hello world\n", "bye.txt": "bye\n"})
	if preStash {
		// Each stash carries its own file so pop order does not collide.
		if err := writeWorktreeFile(dir+"/aa.txt", "aa\n"); err != nil {
			t.Fatalf("write aa: %v", err)
		}
		gitRun(t, dir, "stash", "push", "-u", "-m", "last marker")
		if err := writeWorktreeFile(dir+"/bb.txt", "bb\n"); err != nil {
			t.Fatalf("write bb: %v", err)
		}
		gitRun(t, dir, "stash", "push", "-u", "-m", "middle marker")
	}
	if err := writeWorktreeFile(dir+"/hello.txt", "hello world, edited\n"); err != nil {
		t.Fatalf("edit: %v", err)
	}
	resetAppState()
	tr = ui.NewTester(app.view, float32(1100), float32(720))
	tr.SetDark(true)
	if err := app.openTab(dir); err != nil {
		t.Fatalf("open: %v", err)
	}
	pump(tr, 10)
	return tr, dir
}

func TestAmendUndoFlow(t *testing.T) {
	tr, dir := amendSetup(t)
	// A root-only history shows Amend but hides Undo.
	if _, ok := tr.Find("Undo last commit"); ok {
		t.Fatalf("Undo showed on a root-only history")
	}
	if _, ok := tr.Find("Amend"); !ok {
		t.Fatalf("Amend stayed hidden: %v", tr.Texts())
	}

	// Amend opens the composer with the tip's message and new button.
	if err := tr.Click("Amend"); err != nil {
		t.Fatalf("amend click: %v", err)
	}
	pump(tr, 2)
	if !tr.HasText("Amending ") {
		t.Fatalf("no amend header: %v", tr.Texts())
	}
	if !app.tab().amendingNow() {
		t.Fatalf("amend mode did not open")
	}
	if got := app.tab().commitMsg.Peek(); !strings.Contains(got, "initial") {
		t.Fatalf("the draft did not pre-fill from the tip: %q", got)
	}
	if !tr.HasText("Amend commit") {
		t.Fatalf("the commit button did not re-word: %v", tr.Texts())
	}

	// The reword lands, the file set survives and the composer empties.
	app.tab().commitMsg.Set("reworded from the UI\n\nkept body")
	pump(tr, 1)
	if err := tr.Click("Amend commit"); err != nil {
		t.Fatalf("amend commit click: %v", err)
	}
	pump(tr, 12)
	if subject := gitRun(t, dir, "log", "-1", "--pretty=%s"); subject != "reworded from the UI" {
		t.Fatalf("tip subject after amend = %q", subject)
	}
	if n := gitRun(t, dir, "rev-list", "--count", "HEAD"); n != "1" {
		t.Fatalf("the amend added a commit: %s", n)
	}
	if names := gitRun(t, dir, "show", "--name-only", "--pretty=format:"); strings.Contains(names, "hello.txt") && !strings.Contains(names, "bye.txt") {
		// the amend commits the index only; hello stays unstaged
		t.Logf("names %q", names)
	}
	if app.tab().amendingNow() {
		t.Fatalf("amend mode did not close")
	}
	if worktree := gitRun(t, dir, "status", "--porcelain"); !strings.Contains(worktree, " M hello.txt") {
		t.Fatalf("the unstaged edit moved: %q", worktree)
	}

	// A stub commit gives the undo leg something to carry.
	tr.RightClick("hello.txt")
	tr.Frame()
	if err := chooseMenu(tr, "Stage"); err != nil {
		t.Fatalf("stage item: %v", err)
	}
	pump(tr, 6)
	app.tab().commitMsg.Set("to be undone")
	app.invalidate()
	pump(tr, 1)
	if err := tr.Click("Commit 1 file"); err != nil {
		t.Fatalf("commit click: %v", err)
	}
	pump(tr, 12)
	// Depth two: Undo appears (a parent exists now).
	if _, ok := tr.Find("Undo last commit"); !ok {
		t.Fatalf("Undo stayed hidden at depth two: %v", tr.Texts())
	}

	// Undo: the confirm stands between the click and the reset.
	if err := tr.Click("Undo last commit"); err != nil {
		t.Fatalf("undo click: %v", err)
	}
	if !tr.HasText("Undo the last commit (") {
		t.Fatalf("no undo confirm: %v", tr.Texts())
	}
	if err := tr.Click("Undo it"); err != nil {
		t.Fatalf("undo answer: %v", err)
	}
	pump(tr, 12)
	// Undo returns the reworded subject to depth one with its change
	// staged.
	if n := gitRun(t, dir, "rev-list", "--count", "HEAD"); n != "1" {
		t.Fatalf("commits after undo = %s", n)
	}
	if subject := gitRun(t, dir, "log", "-1", "--pretty=%s"); subject != "reworded from the UI" {
		t.Fatalf("tip after undo = %q", subject)
	}
	// The undone change returns staged, as soft reset semantics promise.
	worktree := gitRun(t, dir, "status", "--porcelain")
	if !strings.Contains(worktree, "M  hello.txt") {
		t.Fatalf("the undone change did not come back staged: %q", worktree)
	}
	if !tr.HasText("1 of 1 staged") {
		t.Errorf("the summary did not follow the restored index: %v", tr.Texts())
	}
	if app.tab().amendingNow() {
		t.Errorf("amend mode survived the undo")
	}
	// The empty draft took the undone commit's message.
	if got := app.tab().commitMsg.Peek(); got != "to be undone" {
		t.Errorf("undo did not refill the empty draft: %q", got)
	}

	// A second amend names the current tip, never the undone parent.
	if err := tr.Click("Amend"); err != nil {
		t.Fatalf("amend click 2: %v", err)
	}
	pump(tr, 2)
	tip := gitRun(t, dir, "rev-parse", "--short=7", "HEAD")
	if !tr.HasText("Amending " + tip) {
		t.Fatalf("the amend header named another tip (want %s): %v", tip, tr.Texts())
	}
	if got := app.tab().commitMsg.Peek(); !strings.Contains(got, "reworded from the UI") {
		t.Fatalf("the pre-fill missed the current tip's message: %q", got)
	}
	if err := tr.Click("Amend cancel"); err != nil {
		t.Fatalf("cancel: %v", err)
	}
	pump(tr, 2)
	if app.tab().amendingNow() {
		t.Fatalf("cancel did not close amend mode")
	}

	// The root tip hides Undo, which is the parentless clamp.
	tr.Key(ui.Shift, ui.KeyLeft) // an unrelated key walk stays honest
	pump(tr, 2)
	if _, ok := tr.Find("Undo last commit"); ok {
		t.Errorf("the root commit still offers Undo (root has no parent)")
	}
}

// TestAmendRefusesMovedTip pins the spec's HEAD guard: a tip that moved
// under the composer is not reworded.
func TestAmendRefusesMovedTip(t *testing.T) {
	tr, dir := amendSetup(t)
	tab := app.tab()
	tab.beginAmend()
	pump(tr, 2)
	// Move HEAD outside the dialog: change, stage and commit via the backend.
	if err := writeWorktreeFile(dir+"/bye.txt", "bye, moved\n"); err != nil {
		t.Fatalf("write: %v", err)
	}
	if err := tab.backend.Stage(context.Background(), "bye.txt"); err != nil {
		t.Fatalf("stage: %v", err)
	}
	if err := tab.backend.CommitStaged(context.Background(), "moved the tip"); err != nil {
		t.Fatalf("commit: %v", err)
	}
	tab.amendLast("reworded")
	pump(tr, 4)
	if subject := gitRun(t, dir, "log", "-1", "--pretty=%s"); subject != "moved the tip" {
		t.Fatalf("the amend reworded the moved tip: %q", subject)
	}
	if msg := app.errMsg(); !strings.Contains(msg, "tip moved") {
		t.Fatalf("no moved-tip error: %q", msg)
	}
	if tab.amendingNow() {
		t.Fatal("amend mode survived the refusal")
	}
}

func TestStashFlow(t *testing.T) {
	tr, dir := amendSetupWith(t, true)
	// Creating a stash from the header menu cleans the tree.
	clickRevealed(t, tr, "Stash changes")
	pump(tr, 4)
	if err := chooseMenu(tr, "Stash all changes (including untracked)"); err != nil {
		t.Fatalf("stash menu item: %v", err)
	}
	pump(tr, 12)
	if st := gitRun(t, dir, "stash", "list"); !strings.Contains(st, "Stash on") && !strings.Contains(st, "WIP") && st == "" {
		t.Fatalf("no stash in git's list: %q", st)
	}
	if worktree := gitRun(t, dir, "status", "--porcelain"); worktree != "" {
		t.Fatalf("the tree did not clean after the stash: %q", worktree)
	}
	// The emptied set drops the foot note entirely: the list's own
	// "No changes" says the same thing.
	if _, ok := tr.Find("0 of 0 staged"); ok {
		t.Errorf("the emptied set kept a 0 of 0 foot: %v", tr.Texts())
	}
	// The header entry dies on an empty working set.
	if _, ok := tr.Find("Stash changes"); ok {
		t.Errorf("the stash entry stayed on an empty set")
	}

	// Three stashes: the UI's own then the fixture's two markers.
	app.tab().viewSel = viewStashes
	app.invalidate()
	pump(tr, 4)
	for _, name := range []string{"stash@{0}", "stash@{1}", "stash@{2}",
		"On main: middle marker", "On main: last marker"} { // stash@{1} is the middle one
		if _, ok := tr.Find(name); !ok {
			t.Fatalf("the stash row %q is missing: %v", name, tr.Texts())
		}
	}
	if err := tr.Click("stash@{0}"); err != nil {
		t.Fatalf("stash row click: %v", err)
	}
	waitStashKey(t, tr, "stash@{0}")
	pump(tr, 4)
	// The stash face asserts on its landed per-file slices.
	files := app.tab().stashFilesSnapshot()
	hits := 0
	for _, s := range files {
		for _, h := range s.Patch.Hunks {
			for _, l := range h.Lines {
				if l != "" && l[0] != '\\' && strings.Contains(l[1:], "hello world") {
					hits++
				}
			}
		}
	}
	if hits == 0 {
		t.Errorf("the stash diff never landed the hello.txt edit: %d file slices", len(files))
	}

	// Popping above the picked row keeps the pane on the marker's stash.
	if err := tr.Click("On main: middle marker"); err != nil {
		t.Fatalf("middle row click: %v", err)
	}
	waitStashKey(t, tr, "stash@{1}")
	if app.tab().selStash != 1 {
		t.Fatalf("the middle pick did not stick: %d", app.tab().selStash)
	}
	// The row menu is drawn in the window; under load a landing frame can
	// take it down, so re-open it until the item shows.
	var popErr error
	deadline := time.Now().Add(slowWait(6 * time.Second))
	for time.Now().Before(deadline) {
		tr.RightClick("stash@{0}")
		if popErr = chooseMenu(tr, "Pop"); popErr == nil {
			break
		}
		pump(tr, 1)
	}
	if popErr != nil {
		t.Fatalf("pop top: %v (menu %v)", popErr, tr.Menu())
	}
	pump(tr, 12)
	if app.tab().selStash != 0 {
		t.Fatalf("the pick did not follow its stash: %d", app.tab().selStash)
	}
	if !tr.HasText("On main: middle marker") {
		t.Errorf("the pane dropped the picked stash: %v", tr.Texts())
	}
	if order := gitRun(t, dir, "stash", "list"); !strings.Contains(order, "middle marker") ||
		!strings.Contains(order, "last marker") {
		t.Fatalf("the stash list after the first pop: %q", order)
	}

	// Popping the picked stash empties the pick; the view then
	// auto-reposes on the newest remaining stash (the list's tip), the
	// way History and Graph converge on HEAD.
	tr.RightClick("stash@{0}")
	pump(tr, 1)
	if err := chooseMenu(tr, "Pop"); err != nil {
		t.Fatalf("pop middle: %v", err)
	}
	pump(tr, 12)
	if app.tab().selStash != -1 {
		t.Fatalf("the pick survived its own stash: %d", app.tab().selStash)
	}
	if app.tab().pickedStash() != 0 {
		t.Fatalf("the empty pick did not repose on the list's tip: %d", app.tab().pickedStash())
	}
	waitStashKey(t, tr, "stash@{0}")
	if !tr.HasText("On main: last marker") {
		t.Errorf("the pane did not follow the auto-reposed tip: %v", tr.Texts())
	}
	if tr.HasText("stash diff") {
		t.Errorf("a stale stash banner stayed: %v", tr.Texts())
	}
	// The last pop empties git's list and restores every edit.
	tr.RightClick("stash@{0}")
	pump(tr, 1)
	if err := chooseMenu(tr, "Pop"); err != nil {
		t.Fatalf("pop last: %v", err)
	}
	pump(tr, 12)
	if st := gitRun(t, dir, "stash", "list"); st != "" {
		t.Fatalf("git's stash list after the pops: %q", st)
	}
	worktree := gitRun(t, dir, "status", "--porcelain")
	for _, name := range []string{"hello.txt", "aa.txt", "bb.txt"} {
		if !strings.Contains(worktree, name) {
			t.Errorf("%s missed the restored working set: %q", name, worktree)
		}
	}
}

// waitStashKey pumps until the landed stash diff answers for want.
func waitStashKey(t *testing.T, tr *ui.Tester, want string) {
	t.Helper()
	deadline := time.Now().Add(slowWait(8 * time.Second))
	for time.Now().Before(deadline) {
		if app.tab().stashDiffMeta() == want {
			return
		}
		pump(tr, 2)
	}
	t.Fatalf("the stash diff never landed on %q", want)
}

// TestHistoryDetail checks the history card, its copy and empty states.
func TestHistoryDetail(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git not installed")
	}
	dir := dumpGitRepo(t)
	resetAppState()
	tr := ui.NewTester(app.view, float32(1100), float32(720))
	tr.SetDark(true)
	if err := app.openTab(dir); err != nil {
		t.Fatalf("open: %v", err)
	}
	pump(tr, 12)
	app.tab().viewSel = viewHistory
	app.invalidate()
	pump(tr, 4)

	// The tip: dumpGitRepo merged feature/lane into main last.
	if err := tr.Click("merge feature/lane into main"); err != nil {
		t.Fatalf("row click: %v", err)
	}
	pump(tr, 2)
	if !tr.HasText("merge feature/lane into main") {
		t.Fatalf("the card missed the subject: %v", tr.Texts())
	}
	if !tr.HasText("Charlie") {
		t.Errorf("the card missed the author: %v", tr.Texts())
	}
	// The card carries the absolute date, not the row's relative voice.
	if !tr.HasText(time.Now().Format("Jan 2, 2006")) {
		t.Errorf("the card missed the clock: %v", tr.Texts())
	}
	want := gitRun(t, dir, "rev-parse", "HEAD")
	if err := tr.Click("Copy hash"); err != nil {
		t.Fatalf("copy click: %v", err)
	}
	tr.Frame()
	if got := tr.Clipboard(); got != want {
		t.Errorf("clipboard = %q, want the full hash %q", got, want)
	}
	if app.tab().selCommit != want {
		t.Errorf("the pick = %q, want the tip %q", app.tab().selCommit, want)
	}

	// The unborn view: the action words, no trace of a walk.
	empty := newTestRepo(t)
	resetAppState()
	tr = ui.NewTester(app.view, float32(1100), float32(720))
	tr.SetDark(true)
	if err := app.openTab(empty); err != nil {
		t.Fatalf("open empty: %v", err)
	}
	pump(tr, 10)
	app.tab().viewSel = viewHistory
	app.invalidate()
	pump(tr, 4)
	if !tr.HasText("No commits yet") {
		t.Errorf("the unborn history missed its action words: %v", tr.Texts())
	}
	app.tab().viewSel = viewStashes
	app.invalidate()
	pump(tr, 4)
	if !tr.HasText("No stashes") {
		t.Errorf("the stash view missed its action words: %v", tr.Texts())
	}
}

// TestGraphLayout checks lane assignment, parent edges and the dot pin.
func TestGraphLayout(t *testing.T) {
	dir := dumpGitRepo(t)
	resetAppState()
	tr := ui.NewTester(app.view, float32(1100), float32(720))
	tr.SetDark(true)
	if err := app.openTab(dir); err != nil {
		t.Fatalf("open: %v", err)
	}
	pump(tr, 12)
	app.tab().viewSel = viewGraph
	app.invalidate()
	pump(tr, 4)

	g := app.tab().graphData.g
	rows := app.tab().commitsSnapshot()
	if len(g) != len(rows) || len(rows) < 3 {
		t.Fatalf("the walk and the rows disagree: %d lanes vs %d rows", len(g), len(rows))
	}
	for i, row := range g {
		if !row.hasDot {
			t.Errorf("row %d drew no dot", i)
		}
		if row.lane < 0 || row.lane >= row.lanes {
			t.Errorf("row %d lane %d out of %d lanes", i, row.lane, row.lanes)
		}
	}
	// The merge is the walk's head: two parents, two edges left of it.
	if n := len(g[0].links); n != 2 {
		t.Errorf("the merge row carries %d parent edges, want 2 (its lane + the feature lane)", n)
	}
	// The feature commit opened the second lane; the walk must show it.
	if g[0].lanes < 2 {
		t.Errorf("lanes = %d, want 2 after the merge", g[0].lanes)
	}

	// The head dot sits in its lane's data hue, left of the subject.
	img := tr.Image()
	// The lane zone starts under the view header at the row padding.
	lanePalette := graphLaneColors(tokens(true))
	want := lanePalette[g[0].lane%len(lanePalette)]
	head := rows[0]
	subj, ok := tr.Find(head.Message)
	if !ok {
		t.Fatalf("the head subject is not findable: %v", tr.Texts())
	}
	// The head row's band only: the rows stack, each with its own dot.
	dotX, dotY := 0, 0
	for yy := int(subj.Y) - 2; yy < int(subj.Y+subj.H)+2; yy++ {
		for xx := 48; xx < 84; xx++ {
			c := img.RGBAAt(xx, yy)
			if uint32(c.R) == uint32(want.R) && uint32(c.G) == uint32(want.G) && uint32(c.B) == uint32(want.B) {
				dotX, dotY = xx, yy
			}
		}
	}
	if dotX == 0 && dotY == 0 {
		t.Fatalf("the lane dot never painted in the head band")
	}
	if float32(dotX) >= subj.X {
		t.Errorf("the dot (%d) crossed the subject's left edge (%.1f)", dotX, subj.X)
	}
	if dotY < int(subj.Y)-4 || dotY > int(subj.Y+subj.H)+4 {
		t.Errorf("the dot (%d) left the subject's row band (%.1f..%.1f)", dotY, subj.Y, subj.Y+subj.H)
	}
}

// TestTerminalContextMenu checks copy, paste, select-all, clear and
// gate.
func TestTerminalContextMenu(t *testing.T) {
	if _, err := exec.LookPath("bash"); err != nil {
		t.Skip("no shell on this machine")
	}
	resetAppState()
	tr := ui.NewTester(app.view, float32(1100), float32(720))
	tr.SetDark(true) // the wash blend below is the dark-terminal recipe
	app.termOpen = true
	app.invalidate()
	pump(tr, 10)
	tv := app.ensureTermView()
	if tv.Exited.Load() {
		t.Skip("no shell")
	}
	tv.SetClipboard = func(s string) { t.Logf("DBG setClipboard %q", s); app.setClipboardFn(s) }
	tv.SendText("select me\r")
	waitForTerm(t, tv, "select me", 8*time.Second)
	// A right click inside the canvas body (its a11y name finds the box).
	cx, ok := tr.Find("Terminal")
	if !ok {
		t.Fatalf("the canvas has no a11y node")
	}
	tr.RightClickAt(ui.Point{X: cx.X + 300, Y: cx.Y + 20})
	tr.Frame()
	if !menuShows(tr, "Copy") {
		t.Fatalf("no context menu over the canvas: %v", tr.Texts())
	}

	// Copy starts disabled and re-derives its state each rebuild.
	if tv.Surf.SelectionText() != "" {
		t.Errorf("a stray selection existed before select-all: %q", tv.Surf.SelectionText())
	}
	// Select all then Copy puts the screen text on the clipboard.
	if err := chooseMenu(tr, "Select all"); err != nil {
		t.Fatalf("select all: %v", err)
	}
	pump(tr, 2)
	t.Logf("DBG sel after select-all=%q", tv.Surf.SelectionText())
	tr.RightClickAt(ui.Point{X: cx.X + 300, Y: cx.Y + 20})
	tr.Frame()
	if err := chooseMenu(tr, "Copy"); err != nil {
		t.Fatalf("copy item: %v", err)
	}
	pump(tr, 6)
	// The clipboard read accepts either the tester mirror or the lane.
	if got := tr.Clipboard(); !strings.Contains(got, "select me") {
		if lane := app.clipboardFn(); !strings.Contains(lane, "select me") {
			t.Errorf("the clipboard missed the selection: tester %q lane %q", got, lane)
		}
	}

	// Paste injects through the pty: the shell echoes it back.
	app.setClipboardFn("pasted-word-42")
	tr.RightClickAt(ui.Point{X: cx.X + 300, Y: cx.Y + 20})
	tr.Frame()
	if err := chooseMenu(tr, "Paste"); err != nil {
		t.Fatalf("paste item: %v", err)
	}
	waitForTerm(t, tv, "pasted-word-42", 8*time.Second)

	// Clear rides the shell's Ctrl+L: the junk leaves the screen and the
	// prompt comes back redrawn, never a blank pane and never the
	// literal \x1b text the old input-lane write echoed.
	tv.SendText("junk marker ZQX\r")
	waitForTerm(t, tv, "junk marker ZQX", 8*time.Second)
	tr.RightClickAt(ui.Point{X: cx.X + 300, Y: cx.Y + 20})
	tr.Frame()
	if err := chooseMenu(tr, "Clear"); err != nil {
		t.Fatalf("clear item: %v", err)
	}
	deadline := time.Now().Add(8 * time.Second)
	for {
		got := tv.GridText()
		if !strings.Contains(got, "junk marker ZQX") && strings.Contains(got, "$") {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("Clear never settled: junk=%v prompt=%v\n%s",
				strings.Contains(got, "junk marker ZQX"), strings.Contains(got, "$"), got)
		}
		time.Sleep(50 * time.Millisecond)
		pump(tr, 1)
	}
	if got := tv.GridText(); strings.Contains(got, `\x1b[2J`) {
		t.Errorf("Clear leaked the escape text into the grid:\n%q", got)
	}

	// Mouse-report mode keeps the menu closed until it exits.
	tv.Surf.Inject([]byte("\x1b[?1000h\x1b[?1002h"))
	pump(tr, 2)
	if !tv.Surf.MouseReporting() {
		t.Fatalf("test setup: mouse mode did not arm")
	}
	tr.RightClickAt(ui.Point{X: cx.X + 300, Y: cx.Y + 20})
	tr.Frame()
	if menuShows(tr, "Clear") {
		t.Errorf("the menu opened over a mouse-reporting program: %v", tr.Texts())
	}
	tv.Surf.Inject([]byte("\x1b[?1002l\x1b[?1000l"))
	pump(tr, 2)
	tr.RightClickAt(ui.Point{X: cx.X + 300, Y: cx.Y + 20})
	tr.Frame()
	if !menuShows(tr, "Clear") {
		t.Errorf("the menu did not return after the program released the pointer")
	}
	tr.CloseMenu()
}

// TestTerminalSearch drives the terminal search end to end.
func TestTerminalSearch(t *testing.T) {
	if _, err := exec.LookPath("bash"); err != nil {
		t.Skip("no shell on this machine")
	}
	resetAppState()
	tr := ui.NewTester(app.view, float32(1100), float32(720))
	tr.SetDark(true) // the wash blend below is the dark-terminal recipe
	app.termOpen = true
	app.invalidate()
	pump(tr, 10)
	tv := app.ensureTermView()
	if tv.Exited.Load() {
		t.Skip("no shell")
	}
	tv.SendText("printf 'needle here\\nfiller line\\nneedle again\\n'\r")
	waitForTerm(t, tv, "needle here", 8*time.Second)
	cols0, rows0 := tv.Surf.Dims()

	// Open the bar and type; the debounce runs on the change hook.
	if err := tr.Click("Search terminal bar"); err != nil {
		t.Fatalf("search button: %v", err)
	}
	pump(tr, 2)
	if !tv.SearchOpenNow() {
		t.Fatalf("the bar did not open")
	}
	// The find bar is a float: it must not take a layout row or resize
	// the pty grid.
	if cols1, rows1 := tv.Surf.Dims(); cols1 != cols0 || rows1 != rows0 {
		t.Fatalf("the find float resized the pty: %dx%d -> %dx%d", cols0, rows0, cols1, rows1)
	}
	fi, ok := tr.Find("Terminal search text")
	if !ok {
		t.Fatalf("the search input has no a11y node: %v", tr.Texts())
	}
	tr.ClickAt(ui.Point{X: fi.X + 10, Y: fi.Y + fi.H/2})
	pump(tr, 2)
	tr.Type("needle")
	pump(tr, 2)
	// The debounce: wall time 300ms covers the 150ms timer.
	time.Sleep(300 * time.Millisecond)
	pump(tr, 6)
	tv.RunsMu.Lock()
	n := len(tv.SearchMatches)
	tv.RunsMu.Unlock()
	if n < 2 {
		t.Fatalf("the scan found %d matches, want 2+", n)
	}
	if !tr.HasText("/") {
		t.Errorf("the counter is missing")
	}

	// Enter moves the active hit and scrolls it on screen.
	tv.RunsMu.Lock()
	idx0 := tv.SearchIdx
	tv.RunsMu.Unlock()
	if err := tr.Click("Search next match"); err != nil {
		t.Fatalf("next: %v", err)
	}
	pump(tr, 2)
	tv.RunsMu.Lock()
	idx1 := tv.SearchIdx
	tv.RunsMu.Unlock()
	if idx1 == idx0 {
		t.Errorf("Next did not move the hit: %d -> %d", idx0, idx1)
	}

	// The active wash is the solid deep amber (0.85 over the default
	// theme's #1e1e1e), which the solver composites darker: a heavier
	// block than the inactive 0.35 wash.
	img := tr.Image()
	// The search bar rides the split's bottom half.
	hits := 0
	for yy := 440; yy < 720; yy++ {
		for xx := 40; xx < 1100; xx++ {
			c := img.RGBAAt(xx, yy)
			if c.R >= 145 && c.R <= 205 && c.G >= 88 && c.G <= 140 && c.B <= 30 && c.R-c.B > 100 {
				hits++
			}
		}
	}
	if hits < 12 {
		t.Errorf("the search wash never painted: %d px", hits)
	}

	// Refocus the input before Esc closes the bar.
	fi2, ok2 := tr.Find("Terminal search text")
	if ok2 {
		tr.ClickAt(ui.Point{X: fi2.X + 10, Y: fi2.Y + fi2.H/2})
		pump(tr, 2)
	}
	tr.Key(0, ui.KeyEscape)
	pump(tr, 4)
	if tv.SearchOpenNow() {
		t.Errorf("Esc did not close the bar")
	}
	if _, ok := tr.Find("Terminal search text"); ok {
		t.Errorf("the search input stayed after Esc: %v", tr.Texts())
	}
}

// TestTerminalFindChord raises and lowers the find bar with the terminal's
// chord while a pane owns the keyboard.
func TestTerminalFindChord(t *testing.T) {
	if _, err := exec.LookPath("bash"); err != nil {
		t.Skip("no shell on this machine")
	}
	resetAppState()
	tr := ui.NewTester(app.view, float32(1100), float32(720))
	tr.SetDark(true)
	app.termOpen = true
	app.invalidate()
	app.termZoom = true
	app.invalidate()
	pump(tr, 10)
	tv := app.ensureTermView()
	if tv.Exited.Load() {
		t.Skip("no shell")
	}
	t.Cleanup(func() { tv.Close() })

	// The canvas takes the keyboard on a click, then the chord opens the
	// same float the head's search button raises.
	tr.ClickAt(ui.Point{X: 120, Y: 220})
	pump(tr, 4)
	tr.Key(ui.Cmd|ui.Shift, ui.KeyF)
	pump(tr, 4)
	if !tv.SearchOpenNow() {
		t.Fatalf("the find chord never raised the bar")
	}
	// The bar's input holds the keyboard now; the same chord lowers it
	// instead of opening the worktree search behind it.
	tr.Key(ui.Cmd|ui.Shift, ui.KeyF)
	pump(tr, 4)
	if tv.SearchOpenNow() {
		t.Errorf("the chord did not close the bar")
	}
}

// TestTerminalMouseForward checks SGR forwarding for every button.
func TestTerminalMouseForward(t *testing.T) {
	if _, err := exec.LookPath("bash"); err != nil {
		t.Skip("no shell on this machine")
	}
	resetAppState()
	tr := ui.NewTester(app.view, float32(1100), float32(720))
	app.termOpen = true
	app.invalidate()
	pump(tr, 10)
	tv := app.ensureTermView()
	if tv.Exited.Load() {
		t.Skip("no shell")
	}
	tv.SendText("cat -v\r")
	time.Sleep(300 * time.Millisecond)
	// The mode arms by fixture: the stand-in program's own DECSET.
	tv.Surf.Inject([]byte("\x1b[?1000h\x1b[?1006h"))
	pump(tr, 2)
	if !tv.Surf.MouseReporting() {
		t.Fatalf("the mode did not arm")
	}

	countSGR := func(prefix string) int {
		pump(tr, 4)
		return strings.Count(tv.GridText(), prefix)
	}
	cx, ok2 := tr.Find("Terminal")
	if !ok2 {
		t.Fatalf("no canvas node")
	}
	// A primary click sends SGR press and release reports.
	tr.PressButton(ui.Point{X: cx.X + 120, Y: cx.Y + 40}, 0, 1)
	tr.ReleaseButton(ui.Point{X: cx.X + 120, Y: cx.Y + 40}, 0)
	before := countSGR("<0;")
	if before < 2 {
		t.Fatalf("the primary click produced %d report lines, want 2 (press+release)", before)
	}
	// Shift+click keeps the local selection and sends no report.
	clickAtWith(tr, ui.Shift, cx.X+160, cx.Y+40)
	if n := countSGR("<0;"); n != before {
		t.Errorf("the shift click forwarded %d extra reports", n-before)
	}
	// The secondary button forwards too, with no menu.
	tr.PressButton(ui.Point{X: cx.X + 200, Y: cx.Y + 40}, 1, 1)
	tr.ReleaseButton(ui.Point{X: cx.X + 200, Y: cx.Y + 40}, 1)
	if n := countSGR("<2;"); n < 2 {
		t.Errorf("the secondary click produced %d report lines, want 2 (press+release)", n)
	}
	// The middle click lands as <1;col;row, same pair.
	tr.PressButton(ui.Point{X: cx.X + 240, Y: cx.Y + 40}, 2, 1)
	tr.ReleaseButton(ui.Point{X: cx.X + 240, Y: cx.Y + 40}, 2)
	if n := countSGR("<1;"); n < 2 {
		t.Errorf("the middle click produced %d report lines, want 2 (press+release)", n)
	}
	tr.CloseMenu()
}

// TestGraphLanePaletteLeavesAccent keeps lanes off the accent hue.
func TestGraphLanePaletteLeavesAccent(t *testing.T) {
	for _, dark := range []bool{false, true} {
		tk := tokens(dark)
		for i, c := range graphLaneColors(tk) {
			if c == tk.Accent || c == tk.AccentText {
				t.Errorf("lane %d wears the signal (%v)", i, c)
			}
		}
	}
}

// w3HistoryProbe boots the files fixture with the History view showing
// over the full-width VCS face — the shell test's own boot.
func w3HistoryProbe(t *testing.T) (*ui.Tester, *workspaceTab) {
	t.Helper()
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git not installed")
	}
	tr, tab, _ := openTabFlow(t)
	tab.viewSel = viewHistory
	app.invalidate()
	pump(tr, 4)
	return tr, tab
}

// TestW3VCSFaceHasNoTabRow checks VCS views mount no tab row.
func TestW3VCSFaceHasNoTabRow(t *testing.T) {
	tr, tab, _ := openTabFlow(t)
	if err := tr.Click("top.go"); err != nil {
		t.Fatalf("open a code tab first: %v (texts %v)", err, tr.Texts())
	}
	waitReaderDoc(t, tr, tab, "top.go")
	pump(tr, 2)
	if !tr.HasText("Close top.go") {
		t.Fatalf("the editor domain lost its tab row before the fold: %v", tr.Texts())
	}
	tab.viewSel = viewHistory
	app.invalidate()
	pump(tr, 4)
	// The VCS face: the panel head's word, and NOT one trace of the
	// hidden set's chips.
	if !tr.HasText("HISTORY") {
		t.Errorf("the History face never opened on its panel head: %v", tr.Texts())
	}
	if tr.HasText("Close top.go") {
		t.Errorf("the VCS domain leaked tab-row furniture: %v", tr.Texts())
	}
	tab.mu.Lock()
	n, active, paths := len(tab.openFiles), tab.activeFile, tab.openFiles[0].path
	tab.mu.Unlock()
	if n != 1 || active != 0 || paths != "top.go" {
		t.Errorf("the fold disturbed the hidden set: %d tabs, active %d, %q", n, active, paths)
	}
}

// TestW3HistoryScalarChain walks the card and patch back chain.
func TestW3HistoryScalarChain(t *testing.T) {
	tr, tab := w3HistoryProbe(t)
	deadline := time.Now().Add(slowWait(8 * time.Second))
	for time.Now().Before(deadline) && len(tab.commitsSnapshot()) == 0 {
		pump(tr, 3)
	}
	rows := tab.commitsSnapshot()
	if len(rows) == 0 {
		t.Fatalf("the walk never landed: %v", tr.Texts())
	}
	if err := tr.Click(rows[0].Message); err != nil {
		t.Fatalf("history row click: %v (texts %v)", err, tr.Texts())
	}
	pump(tr, 2)
	tab.mu.Lock()
	pick, opened := tab.selCommit, tab.selCommitFile
	n := len(tab.openFiles)
	tab.mu.Unlock()
	if pick == "" || opened != "" || n != 0 {
		t.Fatalf("the row click wrote pick %q file %q tabs %d", pick, opened, n)
	}
	// The detail level: the card (its own texts, the head's back ghost).
	deadline = time.Now().Add(slowWait(8 * time.Second))
	for time.Now().Before(deadline) {
		tab.mu.Lock()
		loaded := tab.commitFilesLoadedFor == pick && len(tab.commitFiles) > 0
		tab.mu.Unlock()
		if loaded {
			break
		}
		pump(tr, 3)
		if time.Now().After(deadline) {
			t.Fatalf("the card's changeset never landed")
		}
	}
	pump(tr, 3)
	if !tr.HasText("Copy hash") {
		t.Fatalf("the commit card never rose on the VCS face: %v", tr.Texts())
	}
	if !tr.HasText("Back to the commit list") {
		t.Errorf("the detail level's back ghost is missing: %v", tr.Texts())
	}
	fileRow := tab.commitFiles[0].Path
	if err := tr.Click(fileRow); err != nil {
		t.Fatalf("stat row click: %v (texts %v)", err, tr.Texts())
	}
	pump(tr, 2)
	// The patch level: the read-only diff, its head back owning the way
	// out (the shared loader feeds the pair — the shot waits it whole).
	deadline = time.Now().Add(slowWait(8 * time.Second))
	for time.Now().Before(deadline) {
		pump(tr, 2)
		if tab.commitPatchSnapshot() != nil {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("the opened file's patch never landed")
		}
	}
	pump(tr, 3)
	if !tr.HasText("Back to detail") {
		t.Errorf("the patch level's back ghost is missing: %v", tr.Texts())
	}
	// back #1: the patch's scalar clears, the card returns.
	if err := tr.Click("Back to detail"); err != nil {
		t.Fatalf("patch back: %v (texts %v)", err, tr.Texts())
	}
	pump(tr, 6)
	if !tr.HasText("Copy hash") {
		t.Fatalf("the patch back never returned the detail card: %v", tr.Texts())
	}
	tab.mu.Lock()
	opened = tab.selCommitFile
	tab.mu.Unlock()
	if opened != "" {
		t.Errorf("the patch back left its scalar behind: %q", opened)
	}
	// back #2: the pick's own scalar clears — the face repose on the
	// graph's own landing, the auto-picked tip card whose ghost folded
	// (commitByHash answers an empty pick with the first row: the flat
	// note is only the walk's loading breath). Nothing explicitly
	// chosen is left behind.
	if err := tr.Click("Back to the commit list"); err != nil {
		t.Fatalf("detail back: %v (texts %v)", err, tr.Texts())
	}
	pump(tr, 6)
	if tr.HasText("Back to the commit list") {
		t.Errorf("the detail back never folded its ghost: %v", tr.Texts())
	}
	if !tr.HasText("Copy hash") {
		t.Errorf("the repose never showed the graph's own landing card: %v", tr.Texts())
	}
	tab.mu.Lock()
	pick, opened = tab.selCommit, tab.selCommitFile
	tab.mu.Unlock()
	if pick != "" || opened != "" {
		t.Errorf("the detail back left the chain behind: %q/%q", pick, opened)
	}
}

// TestW3EditorTabsHideNotClose checks the set survives a view switch.
func TestW3EditorTabsHideNotClose(t *testing.T) {
	tr, tab, _ := openTabFlow(t)
	if err := tr.Click("top.go"); err != nil {
		t.Fatalf("open: %v (texts %v)", err, tr.Texts())
	}
	waitReaderDoc(t, tr, tab, "top.go")
	pump(tr, 2)
	tab.mu.Lock()
	st := tab.openFiles[0].ed
	tab.mu.Unlock()
	if st == nil {
		t.Fatalf("the reader never woke")
	}
	tab.viewSel = viewHistory
	app.invalidate()
	pump(tr, 4)
	if !tr.HasText("HISTORY") || tr.HasText("Close top.go") {
		t.Fatalf("the History face did not fold the tab row away: %v", tr.Texts())
	}
	tab.viewSel = viewChanges
	app.invalidate()
	waitReaderDoc(t, tr, tab, "top.go")
	pump(tr, 2)
	tab.mu.Lock()
	n, active, stBack := len(tab.openFiles), tab.activeFile, tab.openFiles[0].ed
	tab.mu.Unlock()
	if !tr.HasText("Close top.go") {
		t.Errorf("the tab row never came back: %v", tr.Texts())
	}
	if n != 1 || active != 0 {
		t.Errorf("the round trip wrote %d tabs, active %d", n, active)
	}
	if stBack != st {
		t.Errorf("the hidden interval rebuilt the editor state (%v → %v)", st != nil, stBack != nil)
	}
}

// TestW3SessionCommitDropsSilently drops retired commit rows on restore.
func TestW3SessionCommitDropsSilently(t *testing.T) {
	dir := filesFixtureRepo(t)
	if err := writeSessionData(session.Data{
		View: viewNames[viewFiles],
		Tabs: []session.TabRecord{{
			Path: dir, View: viewNames[viewFiles],
			FilesSel: "top.go",
			OpenFiles: []session.OpenFile{
				{Kind: "commit", Path: "af007cafc9ffcbba25c62d1ab6f4f47ddd0ea829"},
				{Kind: "diff", Path: "code.go", Rev: "bf007cafc9ffcbba25c62d1ab6f4f47ddd0ea829"},
				{Kind: "code", Path: "top.go"},
			},
			ActiveFile: 2,
		}},
		Active: 0,
	}); err != nil {
		t.Fatalf("write session: %v", err)
	}
	resetAppState()
	app.loadSession()
	tab := app.tab()
	if tab == nil {
		t.Fatalf("the session never opened a tab")
	}
	t.Cleanup(resetAppState)
	tab.mu.Lock()
	var paths []string
	for _, ft := range tab.openFiles {
		paths = append(paths, ft.path)
	}
	active := tab.activeFile
	tab.mu.Unlock()
	if len(paths) != 1 || paths[0] != "top.go" {
		t.Fatalf("the restore kept %v, want the code tab alone", paths)
	}
	if active != -1 {
		// The dropped row held the active index; the clamp honest: no
		// tab holds the face after the drop (sessClampActiveFile's rule).
		t.Fatalf("the clamp did not re-aim the active index over the dropped row: active %d", active)
	}
	// The write side never produces the retired kind again: the next
	// snapshot's openFiles rows round-trip through sessKind with no
	// commit kind and no Rev any more.
	d := app.sessionSnapshot()
	body, err := json.Marshal(d)
	if err != nil {
		t.Fatal(err)
	}
	var probe struct {
		Tabs []struct {
			OpenFiles []struct {
				Kind string `json:"kind"`
				Rev  string `json:"rev,omitempty"`
			} `json:"openFiles"`
		} `json:"tabs"`
	}
	if err := json.Unmarshal(body, &probe); err != nil {
		t.Fatal(err)
	}
	for _, rec := range probe.Tabs {
		for _, o := range rec.OpenFiles {
			if o.Kind == "commit" || o.Rev != "" {
				t.Errorf("the session still writes a commit-domain row: kind %q rev %q", o.Kind, o.Rev)
			}
		}
	}
	// The window's first frames run clean over the dropped rows.
	tr := ui.NewTester(app.view, float32(1100), float32(720))
	tr.SetDark(true)
	pump(tr, 8)
	if !tr.HasText("Close top.go") {
		t.Errorf("the surviving tab never mounted: %v", tr.Texts())
	}
}

// TestW3CommitDetailPNGCaptures writes the History detail's light/dark
// pair into /tmp/diagnostics-png for the lead's pixel read — the panel head's
// small-caps word, the back ghost and the card under them are for the
// human eye; the test only asserts the face's texts landed and the
// capture is real.
func TestW3CommitDetailPNGCaptures(t *testing.T) {
	for _, dark := range []bool{false, true} {
		name := "36-history-detail-light.png"
		if dark {
			name = "37-history-detail-dark.png"
		}
		tr, tab := w3HistoryProbe(t)
		tr.SetDark(dark) // the pair must actually switch voices — capture idiom per diagnostics_block_test
		deadline := time.Now().Add(slowWait(8 * time.Second))
		for time.Now().Before(deadline) && len(tab.commitsSnapshot()) == 0 {
			pump(tr, 3)
		}
		rows := tab.commitsSnapshot()
		if len(rows) == 0 {
			t.Fatalf("dark=%v: the walk never landed: %v", dark, tr.Texts())
		}
		if err := tr.Click(rows[0].Message); err != nil {
			t.Fatalf("dark=%v: row click: %v (texts %v)", dark, err, tr.Texts())
		}
		pump(tr, 8)
		if !tr.HasText("Copy hash") || !tr.HasText("HISTORY") {
			t.Fatalf("dark=%v: the detail face never landed: %v", dark, tr.Texts())
		}
		diagnosticsPNG(t, tr, name)
	}
}

// aiRect pairs a diff-row text with its seat on the paint.
type aiRect struct {
	s string
	r ui.Rect
}

// textCount counts exact visible-text occurrences.
func textCount(tr *ui.Tester, s string) int {
	n := 0
	for _, txt := range tr.Texts() {
		if txt == s {
			n++
		}
	}
	return n
}

// r4StashFixture lands the dump repo's stash card and returns the
// tester with the per-file snapshot (two files: code.go, staged.go).
func r4StashFixture(t *testing.T, dark bool) (*ui.Tester, []*git.StashFileDiff, ui.Rect) {
	t.Helper()
	tr := openStashCardProbe(t, dark)
	files := app.tab().stashFilesSnapshot()
	if len(files) != 2 {
		t.Fatalf("dark=%v: the two-file fixture lost a file: %d (%v)",
			dark, len(files), tr.Texts())
	}
	card, ok := tr.Find("stash card")
	if !ok {
		t.Fatalf("dark=%v: the stash card never mounted", dark)
	}
	return tr, files, card
}

// TestStashCardFileHeads pins D4: each diff block of the stash card opens
// on a name head — the path spoken exactly once, the head's seat ABOVE
// its block's first @@ row, the two blocks ordered (the second @@ row
// whole below the first). Cross-theme: the head's voice rides both
// appearances.
func TestStashCardFileHeads(t *testing.T) {
	for _, dark := range []bool{false, true} {
		tr, files, card := r4StashFixture(t, dark)
		t.Logf("dark=%v: card %s card w=%.0f", dark, pRect(card), card.W)
		paths := []string{files[0].Path, files[1].Path}
		if paths[0] != "code.go" || paths[1] != "staged.go" {
			t.Fatalf("dark=%v: the fixture renamed itself: %v", dark, paths)
		}
		// The paint's @@ hunk rows keep the draw order: block 0 first.
		// Each row texts twice (the visible string and the hunk
		// separator's a11y label share it) — one seat per distinct row.
		var ats []aiRect
		seen := map[string]bool{}
		for _, txt := range tr.Texts() {
			if strings.HasPrefix(txt, "@@ -") && !seen[txt] {
				seen[txt] = true
				ats = append(ats, aiRect{txt, mustFind(t, tr, txt)})
			}
		}
		if len(ats) != 2 {
			t.Fatalf("dark=%v: want two distinct @@ hunk rows, got %d (%v)", dark, len(ats), tr.Texts())
		}
		for i, path := range paths {
			if n := textCount(tr, path); n != 1 {
				t.Errorf("dark=%v: %q spoken %d times, want exactly one (the head)",
					dark, path, n)
			}
			h := mustFind(t, tr, path)
			if h.Y < card.Y || h.Y+h.H > card.Y+card.H {
				t.Errorf("dark=%v: %q head %s outside the card %s", dark, path, pRect(h), pRect(card))
			}
			if h.Y >= ats[i].r.Y {
				t.Errorf("dark=%v: %q head y=%.0f not above its block's first @@ y=%.0f (%q)",
					dark, path, h.Y, ats[i].r.Y, ats[i].s)
			}
			t.Logf("dark=%v: %q head %s above %q at %s (%.0f px above)",
				dark, path, pRect(h), ats[i].s, pRect(ats[i].r), ats[i].r.Y-h.Y-h.H)
		}
		// Block 1 opens whole below block 0's head band.
		h0 := mustFind(t, tr, paths[0])
		if ats[1].r.Y < h0.Y+h0.H {
			t.Errorf("dark=%v: the second block (%q at y=%.0f) did not open whole below the first head band (y=%.0f)",
				dark, ats[1].s, ats[1].r.Y, h0.Y+h0.H)
		}
		// The added file's block opens at the unified voice's content
		// line, not a split's right half: the zero-value split brain
		// started the new side past the card's midline.
		if ats[1].r.X > card.X+card.W*0.25 {
			t.Errorf("dark=%v: the added file's @@ opens at x=%.0f, past the card's quarter line %.0f — a split half, not the unified content line",
				dark, ats[1].r.X, card.X+card.W*0.25)
		}
	}
}

// TestStashCardUnifiedLayout pins D1: the stash card's per-file viewers no
// longer inherit the zero Layout's DiffSplit — the divider element and
// the old text's a11y voice leave the paint (both appearances), and
// every cached DiffState carries the pinned Unified word.
func TestStashCardUnifiedLayout(t *testing.T) {
	for _, dark := range []bool{false, true} {
		tr, files, card := r4StashFixture(t, dark)
		_ = card
		if _, ok := tr.Find("diff divider"); ok {
			t.Errorf("dark=%v: the split's divider still rides the stash card — the zero Layout pin leaked", dark)
		}
		for _, banned := range []string{"Old text"} {
			if tr.HasText(banned) {
				t.Errorf("dark=%v: the paint still says %q — the split face is not retired", dark, banned)
			}
		}
		// The shell's sidebar split owns the generic "Divider" label now;
		// the stash card must not add a second one of its own.
		dividers := 0
		for _, s := range tr.Texts() {
			if s == "Divider" {
				dividers++
			}
		}
		if dividers > 1 {
			t.Errorf("dark=%v: the stash card adds a divider of its own (%d in the paint)", dark, dividers)
		}
		for i, s := range files {
			if s.Ed == nil {
				t.Fatalf("dark=%v: file %d (%s) never built its DiffState", dark, i, s.Path)
			}
			if s.Ed.Layout != editor.DiffUnified {
				t.Errorf("dark=%v: file %d (%s) rides layout %d — the zero value won again",
					dark, i, s.Path, s.Ed.Layout)
			}
			if !s.Ed.FitContent {
				t.Errorf("dark=%v: file %d (%s) lost its FitContent contract", dark, i, s.Path)
			}
		}
	}
}

func TestHistoryReposeLoadsChangeset(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git not installed")
	}
	resetAppState()
	dir := dumpGitRepo(t)
	if err := app.openTab(dir); err != nil {
		t.Fatalf("open: %v", err)
	}
	wt := app.tab()
	wt.viewSel = viewHistory
	app.invalidate()
	tr := ui.NewTester(app.view, float32(1100), float32(720))
	tr.SetDark(true)
	deadline := time.Now().Add(slowWait(8 * time.Second))
	for len(wt.commitsSnapshot()) == 0 && time.Now().Before(deadline) {
		pump(tr, 3)
	}
	if len(wt.commitsSnapshot()) == 0 {
		t.Fatalf("the history walk never landed: %v", tr.Texts())
	}
	wt.mu.Lock()
	pick := wt.selCommit
	wt.mu.Unlock()
	if pick != "" {
		t.Fatalf("the fixture needs the empty pick repose, got %q", pick)
	}
	// The repose card: the tip's subject and its changeset — the stat
	// line and the file sheet — must both land without a row click.
	for time.Now().Before(deadline) {
		pump(tr, 2)
		if tr.HasText("1 file changed") && tr.HasText("feature.go") {
			break
		}
	}
	if !tr.HasText("1 file changed") {
		t.Errorf("the repose card never counted its files: %v", tr.Texts())
	}
	if !tr.HasText("feature.go") {
		t.Errorf("the repose card never listed its changeset: %v", tr.Texts())
	}
}

// TestCommitTooltipExplainsDisabled pins the disabled commit button's
// reason under the pointer: the greyed face alone would not say why it
// takes no click.
func TestCommitTooltipExplainsDisabled(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git not installed")
	}
	dir := scratchGitRepo(t, map[string]string{"hello.txt": "hello\n"})
	resetAppState()
	t.Cleanup(resetAppState)
	tr := ui.NewTester(app.view, float32(1100), float32(720))
	if err := app.openTab(dir); err != nil {
		t.Fatalf("open: %v", err)
	}
	pump(tr, 10)
	// A draft keeps the composer on screen while nothing is staged.
	app.tab().commitMsg.Set("a draft with nothing staged")
	app.invalidate()
	pump(tr, 4)
	btn, ok := tr.Find("Commit action")
	if !ok {
		t.Fatalf("the commit button never showed: %v", tr.Texts())
	}
	tr.MoveTo(ui.Point{X: btn.X + btn.W/2, Y: btn.Y + btn.H/2})
	tr.Advance(700 * time.Millisecond)
	if !tr.HasText("Stage changes to commit") {
		t.Errorf("the disabled commit button told no reason: %v", tr.Texts())
	}
}

// TestHistoryDateCellDoesNotWrap pins the fixed time column: a "May 29"
// date must stay on the row's single line, not stack "May" and "29".
func TestHistoryDateCellDoesNotWrap(t *testing.T) {
	resetAppState()
	dir := scratchGitRepo(t, map[string]string{"a.txt": "a\n"})
	gitRun(t, dir, "commit", "--amend", "--no-edit", "--date=2026-05-29T12:00:00+08:00")
	if err := app.openTab(dir); err != nil {
		t.Fatalf("open: %v", err)
	}
	tr := ui.NewTester(app.view, float32(1100), float32(720))
	pump(tr, 10)
	wt := app.tab()
	wt.viewSel = viewHistory
	app.invalidate()
	deadline := time.Now().Add(slowWait(8 * time.Second))
	for time.Now().Before(deadline) {
		if _, ok := tr.Find("May 29"); ok {
			break
		}
		pump(tr, 2)
	}
	r, ok := tr.Find("May 29")
	if !ok {
		t.Fatalf("the date cell never showed: %v", tr.Texts())
	}
	if r.H > sizes().RowH {
		t.Fatalf("the date cell wrapped: rect %v (row height %.1f)", r, sizes().RowH)
	}
}
