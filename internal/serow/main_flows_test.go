package serow

import (
	"os"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
)

// TestWorkbenchLeavesNoUntrackedReads pins the workbench mount clean of
// dev reports: window values read in the body (size, title bar) are
// peeked, and the frame owns the writes it makes.
func TestWorkbenchLeavesNoUntrackedReads(t *testing.T) {
	dir := newTestRepo(t)
	resetAppState()
	t.Cleanup(resetAppState)
	if err := app.openRepo(dir); err != nil {
		t.Fatalf("open: %v", err)
	}
	tr := ui.NewTester(app.view, float32(1200), float32(760))
	tr.SetDark(true)
	pump(tr, 10)
	if u := tr.Untracked(); len(u) > 0 {
		t.Fatalf("the workbench reads signals outside a binding: %v", u)
	}
	if w := tr.OwnedWrites(); len(w) > 0 {
		t.Fatalf("the workbench writes signals in an owned scope: %v", w)
	}
}

// TestWorkbenchViewsLeaveNoUntrackedReads walks the views whose scroll
// restores read their ScrollStates untracked on purpose, and the branch
// picker, so a once-read signal sneaking back into a body fails here.
func TestWorkbenchViewsLeaveNoUntrackedReads(t *testing.T) {
	if _, err := execLook(); err != nil {
		t.Skip("git not installed")
	}
	dir := dumpGitRepo(t)
	resetAppState()
	t.Cleanup(resetAppState)
	if err := app.openRepo(dir); err != nil {
		t.Fatalf("open: %v", err)
	}
	tr := ui.NewTester(app.view, float32(1200), float32(760))
	tr.SetDark(true)
	pump(tr, 10)
	wt := app.tab()
	check := func(stage string) {
		t.Helper()
		if u := tr.Untracked(); len(u) > 0 {
			t.Fatalf("%s reads signals outside a binding: %v", stage, u)
		}
	}
	check("the shell")
	for _, v := range []viewKind{viewHistory, viewGraph, viewFiles, viewChanges} {
		wt.viewSel = v
		app.invalidate()
		pump(tr, 5)
	}
	check("the lane views")
	if err := tr.Click("Current branch main; switch branch"); err != nil {
		t.Fatalf("branch widget: %v", err)
	}
	pump(tr, 6)
	check("the branch picker")
}

// TestShellRendersSmoke renders the shell in both appearances without
// panicking.
func TestShellRendersSmoke(t *testing.T) {
	dir := newTestRepo(t)
	resetAppState()
	if err := app.openRepo(dir); err != nil {
		t.Fatalf("open: %v", err)
	}

	tr := ui.NewTester(app.view, float32(1000), float32(700))
	// The first build captures services and starts the loaders.
	for range 6 {
		tr.Frame()
		tr.Frame()
	}
	if !tr.HasText("Changes") {
		t.Errorf("the list column's header is missing: %v", tr.Texts())
	}
	// The terminal toggle: both panel states build.
	app.termOpen = true
	app.invalidate()
	tr.Frame()
	tr.Frame()
	app.termOpen = false
	app.invalidate()
	tr.Frame()
	// Both appearances.
	for _, dark := range []bool{false, true} {
		tr.SetDark(dark)
		tr.Frame()
		tr.Frame()
	}
}

// TestTerminalDefaultsClosed locks the closed default panel state.
func TestTerminalDefaultsClosed(t *testing.T) {
	dir := newTestRepo(t)
	resetAppState()
	if err := app.openRepo(dir); err != nil {
		t.Fatalf("open: %v", err)
	}

	tr := ui.NewTester(app.view, float32(1000), float32(700))
	for range 4 {
		tr.Frame()
	}
	// No terminal title or panel exists in the default frame.
	if app.termOpen {
		t.Errorf("termOpen = true on first launch")
	}
	for _, s := range tr.Texts() {
		if strings.Contains(s, "zsh —") {
			t.Errorf("the terminal panel showed on first launch: %q", s)
		}
	}
	// The rail toggle rides beneath the view icons.
	sz := sizes()
	tr.ClickAt(ui.Point{X: sz.Rail / 2, Y: sz.Strip + sz.RailPad + sz.RailBtn/2 + float32(len(railViews))*(sz.RailBtn+sz.RailGap)})
	tr.Frame()
	if !app.termOpen {
		t.Fatalf("the terminal toggle did not open the panel")
	}
	// The head shows the terminal icon and directory name.
	if _, ok := tr.Find("Terminal dir"); !ok {
		t.Errorf("the terminal panel head is missing: %v", tr.Texts())
	}
}

// TestRailSwitchesViews clicks the four rail slots and watches viewSel.
func TestRailSwitchesViews(t *testing.T) {
	dir := newTestRepo(t)
	resetAppState()
	if err := app.openRepo(dir); err != nil {
		t.Fatalf("open: %v", err)
	}

	sz := sizes()
	tr := ui.NewTester(app.view, float32(1000), float32(700))
	for range 4 {
		tr.Frame()
	}
	for i, rv := range railViews {
		// The rail's geometry: chrome above, padded button rows below.
		x := sz.Rail / 2
		y := sz.Strip + sz.RailPad + sz.RailBtn/2 + float32(i)*(sz.RailBtn+sz.RailGap)
		tr.ClickAt(ui.Point{X: x, Y: y})
		tr.Frame()
		got := viewChanges
		if t := app.tab(); t != nil {
			got = t.viewSel
		}
		if got != rv.kind {
			t.Errorf("clicked slot %d at %.0f,%.0f: viewSel = %v, want %v",
				i, x, y, got, rv.kind)
		}
	}
}

// TestRailActivationAnatomy pins the rail's 2px accent indicator.
func TestRailActivationAnatomy(t *testing.T) {
	dir := newTestRepo(t)
	resetAppState()
	if err := app.openRepo(dir); err != nil {
		t.Fatalf("open: %v", err)
	}
	sz := sizes()
	tr := ui.NewTester(app.view, float32(1000), float32(700))
	tr.SetDark(true)
	for range 4 {
		tr.Frame()
	}
	img := tr.Image()
	tk := tokens(true) // the Tester's appearance above: dark
	i := slices.IndexFunc(railViews[:], func(rv railView) bool { return rv.kind == viewChanges })
	if i < 0 {
		t.Fatalf("viewChanges is not on the rail")
	}
	railRect, ok := tr.Find("rail card")
	if !ok {
		t.Fatalf("the rail card is missing")
	}
	top := railRect.Y + sz.HairlineW + sz.RailPad + float32(i)*(sz.RailBtn+sz.RailGap) // the slot's top edge
	indicatorX := max(int(railRect.X)+int(sz.HairlineW)-1, int(railRect.X))
	mid := top + sz.RailBtn/2
	pixel := func(x, y int) (r, g, b uint8) {
		c := img.RGBAAt(x, y)
		return c.R, c.G, c.B
	}
	// The indicator is exactly 2px on the rail's left edge.
	for _, x := range []int{indicatorX, indicatorX + 1} {
		if r, g, b := pixel(x, int(mid)); r != tk.Accent.R || g != tk.Accent.G || b != tk.Accent.B {
			t.Errorf("indicator pixel (%d,%d) = #%02x%02x%02x, want the accent #%02x%02x%02x",
				x, int(mid), r, g, b, tk.Accent.R, tk.Accent.G, tk.Accent.B)
		}
	}
	if r, g, b := pixel(indicatorX+2, int(mid)); r == tk.Accent.R && g == tk.Accent.G && b == tk.Accent.B {
		t.Errorf("the indicator bleeds past 2px: (%d,%d) is still accent", indicatorX+2, int(mid))
	}
	for _, y := range []int{int(top) + 2, int(top) + int(sz.RailBtn) - 3} {
		if r, g, b := pixel(indicatorX, y); r != tk.Accent.R || g != tk.Accent.G || b != tk.Accent.B {
			t.Errorf("the indicator does not run the slot's height: (0,%d) = #%02x%02x%02x", y, r, g, b)
		}
	}
	// The gap above the slot carries no indicator.
	if r, g, b := pixel(indicatorX, int(top)-2); r == tk.Accent.R && g == tk.Accent.G && b == tk.Accent.B {
		t.Errorf("the indicator bleeds into the slot gap: (0,%d)", int(top)-2)
	}
	// The slot's face stays sunken; no filled block answers the pick.
	pickX := int(railRect.X + sz.HairlineW + 5)
	r, g, b := pixel(pickX, int(mid))
	if r != tk.Surface.R || g != tk.Surface.G || b != tk.Surface.B {
		t.Errorf("a filled block still answers the pick: (%d,%d) = #%02x%02x%02x, want the rail card's surface #%02x%02x%02x",
			pickX, int(mid), r, g, b, tk.Surface.R, tk.Surface.G, tk.Surface.B)
	}
}

// split leaves it alone while it stands.
func TestListSplitClamp(t *testing.T) {
	dir := newTestRepo(t)
	resetAppState()
	if err := app.openRepo(dir); err != nil {
		t.Fatalf("open: %v", err)
	}

	sz := sizes()
	tr := ui.NewTester(app.view, float32(1000), float32(700))
	for _, tc := range []struct {
		side, want float32
	}{
		{260, 260},
		{340, 340},
		{sessMinSidebar, sz.ListMin}, // the session's floor equals the runtime's
		{sessMaxSidebar, sz.ListMax}, // ...and its ceiling too
	} {
		app.tab().setSidebarWidth(tc.side)
		tr.Frame()
		tr.Frame()
		if got := app.tab().sidebarW; got != tc.want {
			t.Errorf("sidebarW %v settled at %v, want %v", tc.side, got, tc.want)
		}
	}
}

// TestViewSwitchShowsRealLists switches views over a real repository.
func TestViewSwitchShowsRealLists(t *testing.T) {
	dir := dumpGitRepo(t) // skips itself without git
	resetAppState()
	if err := app.openRepo(dir); err != nil {
		t.Fatalf("open: %v", err)
	}

	tr := ui.NewTester(app.view, float32(1000), float32(720))
	pump(tr, 10)
	if !tr.HasText("code.go") || !tr.HasText("untracked.txt") {
		t.Fatalf("the changes rows are missing: %v", tr.Texts())
	}

	sz := sizes()
	click := func(v viewKind) {
		t.Helper()
		i := slices.IndexFunc(railViews[:], func(rv railView) bool { return rv.kind == v })
		if i < 0 {
			t.Fatalf("view %v is not on the rail", v)
		}
		y := sz.Strip + sz.RailPad + sz.RailBtn/2 + float32(i)*(sz.RailBtn+sz.RailGap)
		tr.ClickAt(ui.Point{X: sz.Rail / 2, Y: y})
		pump(tr, 4)
	}
	click(viewHistory) // History
	if !tr.HasText("History") {
		t.Errorf("the header did not follow the rail: %v", tr.Texts())
	}
	if !tr.HasText("commit 6: keep the sample history rolling") {
		t.Errorf("history is missing its commits: %v", tr.Texts())
	}
	click(viewStashes) // Stashes
	if !tr.HasText("stash@{0}") {
		t.Errorf("stashes are missing their entry: %v", tr.Texts())
	}
	click(viewGraph) // Graph — real lanes with the rows' own subjects
	if !tr.HasText("merge feature/lane into main") {
		t.Errorf("graph rows missing: %v", tr.Texts())
	}
	click(viewChanges) // back to Changes
	if !tr.HasText("code.go") || tr.HasText("commit 6: keep the sample history rolling") {
		t.Errorf("the switch back left view content behind: %v", tr.Texts())
	}
}

// TestChangesFlow drives stage, unstage, select-all, copy and discard.
func TestChangesFlow(t *testing.T) {
	base := "hello world\nsecond line\n"
	dir := scratchGitRepo(t, map[string]string{"hello.txt": base})
	if err := writeWorktreeFile(dir+"/hello.txt", base+"third\n"); err != nil {
		t.Fatalf("edit: %v", err)
	}
	if err := writeWorktreeFile(dir+"/two.txt", "two\n"); err != nil {
		t.Fatalf("write: %v", err)
	}
	if err := writeWorktreeFile(dir+"/three.txt", "three\n"); err != nil {
		t.Fatalf("write: %v", err)
	}
	resetAppState()
	if err := app.openRepo(dir); err != nil {
		t.Fatalf("open: %v", err)
	}

	tr := ui.NewTester(app.view, float32(1000), float32(720))
	pump(tr, 10)
	if !tr.HasText("0 of 3 staged") {
		t.Fatalf("the summary misses the three worktree changes: %v", tr.Texts())
	}

	// The context menu's copies land in the frame's clipboard.
	tr.RightClick("hello.txt")
	tr.Frame()
	tr.Clipboard() // warm the reader
	if err := tr.Click("Copy path"); err != nil {
		t.Fatalf("copy path: %v", err)
	}
	pump(tr, 2)
	if got := tr.Clipboard(); !sameRepoPath(got, dir+"/hello.txt") {
		t.Errorf("clipboard = %q", got)
	}

	// Stage and unstage from the menu; the summary follows Status.
	tr.RightClick("hello.txt")
	tr.Frame()
	if err := tr.Click("Stage"); err != nil {
		t.Fatalf("stage item: %v", err)
	}
	pump(tr, 6)
	if !tr.HasText("1 of 3 staged") {
		t.Errorf("staging did not move the summary: %v", tr.Texts())
	}
	tr.RightClick("hello.txt")
	tr.Frame()
	if err := tr.Click("Unstage"); err != nil {
		t.Fatalf("unstage item: %v", err)
	}
	pump(tr, 6)
	if !tr.HasText("0 of 3 staged") {
		t.Errorf("unstaging did not move the summary back: %v", tr.Texts())
	}

	// The master check sweeps the set through its accessible name.
	for _, tc := range []struct {
		want  string
		count int
	}{
		{"3 of 3 staged", 3},
		{"0 of 3 staged", 0},
	} {
		if err := tr.Click("Select all"); err != nil {
			t.Errorf("master click: %v", err)
			continue
		}
		pump(tr, 6)
		if !tr.HasText(tc.want) {
			t.Errorf("the master check never read %q: %v", tc.want, tr.Texts())
		} else if n := len(app.tab().stagedSnapshot()); n != tc.count {
			t.Errorf("the master check left %d staged, want %d", n, tc.count)
		}
	}

	// The discard confirm restores the file to HEAD.
	tr.RightClick("hello.txt")
	tr.Frame()
	if err := tr.Click("Discard changes…"); err != nil {
		t.Fatalf("discard item: %v", err)
	}
	pump(tr, 3)
	if !tr.HasText("Discard changes to") {
		t.Fatalf("no confirm alert: %v", tr.Texts())
	}
	if err := tr.Click("Discard"); err != nil {
		t.Fatalf("discard answer: %v", err)
	}
	pump(tr, 6)
	if body, err := os.ReadFile(dir + "/hello.txt"); err != nil {
		t.Fatalf("read: %v", err)
	} else if string(body) != base {
		t.Errorf("discard left %q in the worktree", body)
	}
	if !tr.HasText("0 of 2 staged") {
		t.Errorf("the discarded row did not leave the list: %v", tr.Texts())
	}
}

// TestDiscardDialogDefaultsToCancel pins the destructive button's seat:
// Enter on the discard confirm cancels, so a stray Return cannot throw
// the worktree edits away.
func TestDiscardDialogDefaultsToCancel(t *testing.T) {
	base := "hello world\n"
	dir := scratchGitRepo(t, map[string]string{"hello.txt": base})
	if err := writeWorktreeFile(dir+"/hello.txt", base+"keep me\n"); err != nil {
		t.Fatalf("edit: %v", err)
	}
	resetAppState()
	t.Cleanup(resetAppState)
	if err := app.openRepo(dir); err != nil {
		t.Fatalf("open: %v", err)
	}
	tr := ui.NewTester(app.view, float32(1000), float32(720))
	pump(tr, 10)
	tr.RightClick("hello.txt")
	tr.Frame()
	if err := tr.Click("Discard changes…"); err != nil {
		t.Fatalf("discard item: %v", err)
	}
	pump(tr, 3)
	if !tr.HasText("Discard changes to") {
		t.Fatalf("no confirm alert: %v", tr.Texts())
	}
	tr.Key(0, ui.KeyEnter)
	pump(tr, 4)
	if body, err := os.ReadFile(dir + "/hello.txt"); err != nil {
		t.Fatalf("read: %v", err)
	} else if string(body) != base+"keep me\n" {
		t.Errorf("Enter on the confirm discarded the edits: %q", body)
	}
	if tr.HasText("Discard changes to") {
		t.Errorf("the alert stayed open after Enter: %v", tr.Texts())
	}
}

// TestChangesDiscardStagedRow discards a row the index already holds:
// both the worktree and the index must return to HEAD.
func TestChangesDiscardStagedRow(t *testing.T) {
	base := "hello world\n"
	dir := scratchGitRepo(t, map[string]string{"hello.txt": base})
	if err := writeWorktreeFile(dir+"/hello.txt", base+"staged\n"); err != nil {
		t.Fatalf("edit: %v", err)
	}
	resetAppState()
	if err := app.openRepo(dir); err != nil {
		t.Fatalf("open: %v", err)
	}
	tr := ui.NewTester(app.view, float32(1000), float32(720))
	pump(tr, 10)
	// Stage the edit so the row rides the staged section.
	tr.RightClick("hello.txt")
	tr.Frame()
	if err := tr.Click("Stage"); err != nil {
		t.Fatalf("stage item: %v", err)
	}
	pump(tr, 6)
	if !tr.HasText("1 of 1 staged") {
		t.Fatalf("the row never staged: %v", tr.Texts())
	}
	tr.RightClick("hello.txt")
	tr.Frame()
	if err := tr.Click("Discard changes…"); err != nil {
		t.Fatalf("discard item: %v", err)
	}
	pump(tr, 3)
	if !tr.HasText("worktree and the index") {
		t.Fatalf("the staged confirm does not name the index: %v", tr.Texts())
	}
	if err := tr.Click("Discard"); err != nil {
		t.Fatalf("discard answer: %v", err)
	}
	pump(tr, 8)
	if body, err := os.ReadFile(dir + "/hello.txt"); err != nil || string(body) != base {
		t.Errorf("discard left %q, %v in the worktree", body, err)
	}
	if out := gitRun(t, dir, "status", "--porcelain"); out != "" {
		t.Errorf("discard left the repository dirty:\n%s", out)
	}
	if !tr.HasText("No changes") {
		t.Errorf("the discarded row did not leave the list: %v", tr.Texts())
	}
}

// TestChangesDiscardStagedRename discards a staged rename through the
// row menu: the old path returns and the new one leaves.
func TestChangesDiscardStagedRename(t *testing.T) {
	base := "hello world\n"
	dir := scratchGitRepo(t, map[string]string{"hello.txt": base})
	gitRun(t, dir, "mv", "hello.txt", "renamed.txt")
	resetAppState()
	if err := app.openRepo(dir); err != nil {
		t.Fatalf("open: %v", err)
	}
	tr := ui.NewTester(app.view, float32(1000), float32(720))
	pump(tr, 10)
	tr.RightClick("renamed.txt")
	tr.Frame()
	if err := tr.Click("Discard changes…"); err != nil {
		t.Fatalf("discard item: %v", err)
	}
	pump(tr, 3)
	if err := tr.Click("Discard"); err != nil {
		t.Fatalf("discard answer: %v", err)
	}
	pump(tr, 8)
	if body, err := os.ReadFile(dir + "/hello.txt"); err != nil || string(body) != base {
		t.Errorf("rename discard left %q, %v; want the old copy", body, err)
	}
	if _, err := os.Stat(dir + "/renamed.txt"); !os.IsNotExist(err) {
		t.Errorf("the rename target survived the discard: %v", err)
	}
	if out := gitRun(t, dir, "status", "--porcelain"); out != "" {
		t.Errorf("rename discard left the repository dirty:\n%s", out)
	}
}

// TestCommitStagedFlow commits the included set over a real worktree.
func TestCommitStagedFlow(t *testing.T) {
	base := "hello world\n"
	dir := scratchGitRepo(t, map[string]string{
		"hello.txt": base,
		"two.txt":   "two\n",
	})
	if err := writeWorktreeFile(dir+"/hello.txt", base+"handled here\n"); err != nil {
		t.Fatalf("edit: %v", err)
	}
	if err := writeWorktreeFile(dir+"/two.txt", "two\nchanged\n"); err != nil {
		t.Fatalf("edit: %v", err)
	}
	resetAppState()
	if err := app.openRepo(dir); err != nil {
		t.Fatalf("open: %v", err)
	}

	tr := ui.NewTester(app.view, float32(1000), float32(720))
	pump(tr, 10)
	pumpUntil(t, tr, func() bool { return tr.HasText("0 of 2 staged") }, "the initial status summary")
	// Stage one of the two from its menu.
	tr.RightClick("hello.txt")
	tr.Frame()
	if err := tr.Click("Stage"); err != nil {
		t.Fatalf("stage item: %v", err)
	}
	pumpUntil(t, tr, func() bool { return tr.HasText("1 of 2 staged") }, "the first file to stage")
	if !tr.HasText("Commit 1 file") {
		t.Errorf("the button did not count the included set: %v", tr.Texts())
	}
	app.tab().commitMsg.Set("ship it")
	app.invalidate()
	pump(tr, 2)
	if err := tr.Click("Commit 1 file"); err != nil {
		t.Fatalf("commit click: %v", err)
	}
	pumpUntil(t, tr, func() bool {
		return tr.HasText("0 of 1 staged") && tr.HasText("two.txt") &&
			tr.HasText("ship it") && tr.HasText("LAST COMMIT")
	}, "the commit to land and reload")
	// The commit took hello.txt only — two.txt's edit stayed out of it.
	if subject := gitRun(t, dir, "log", "-1", "--pretty=%s"); subject != "ship it" {
		t.Errorf("HEAD subject = %q", subject)
	}
	if names := gitRun(t, dir, "show", "--name-only", "--pretty=format:"); strings.Contains(names, "two.txt") || !strings.Contains(names, "hello.txt") {
		t.Errorf("HEAD files = %q", names)
	}
	if draft := app.tab().commitMsg.Peek(); draft != "" {
		t.Errorf("the composer kept its draft after the commit: %q", draft)
	}

	// The empty-draft gate refuses the commit.
	tr.RightClick("two.txt")
	tr.Frame()
	if err := tr.Click("Stage"); err != nil {
		t.Fatalf("stage two: %v", err)
	}
	pumpUntil(t, tr, func() bool { return tr.HasText("1 of 1 staged") && tr.HasText("Commit 1 file") }, "the second file to stage")
	app.tab().commitMsg.Set("")
	pump(tr, 2)
	// The disabled gate swallows the click: no commit, no banner.
	if err := tr.Click("Commit 1 file"); err != nil {
		t.Fatalf("empty-draft click: %v", err)
	}
	pump(tr, 8)
	if n := gitRun(t, dir, "rev-list", "--count", "HEAD"); n != "2" {
		t.Errorf("the empty-draft gate let a commit land: %s commits", n)
	}
	if tr.HasText("commit: ") {
		t.Errorf("the empty-draft click raised a banner: %v", tr.Texts())
	}

	// A verb-level failure lands in the banner and moves nothing.
	app.tab().commitStaged("")
	pump(tr, 8)
	if !tr.HasText("commit: ") {
		t.Errorf("the empty message did not banner: %v", tr.Texts())
	}
	if n := gitRun(t, dir, "rev-list", "--count", "HEAD"); n != "2" {
		t.Errorf("a failed commit still landed: %s commits", n)
	}
	// The retry keeps its draft after a failure.
	if err := os.Chmod(dir+"/.git", 0o500); err != nil {
		t.Fatalf("freeze .git: %v", err)
	}
	defer func() {
		_ = os.Chmod(dir+"/.git", 0o700)
	}()
	app.tab().commitMsg.Set("draft keeper")
	pump(tr, 2)
	if err := tr.Click("Commit 1 file"); err != nil {
		t.Fatalf("retry click: %v", err)
	}
	pumpUntil(t, tr, func() bool { return tr.HasText("commit: ") }, "the failed commit banner")
	if draft := app.tab().commitMsg.Peek(); draft != "draft keeper" {
		t.Errorf("the failed commit ate the draft: %q", draft)
	}
	if n := gitRun(t, dir, "rev-list", "--count", "HEAD"); n != "2" {
		t.Errorf("a failed commit still landed: %s commits", n)
	}
}

// TestNoRepositoryDefaults covers the no-repository state.
func TestNoRepositoryDefaults(t *testing.T) {
	resetAppState()

	tr := ui.NewTester(app.view, float32(1000), float32(700))
	pump(tr, 4)
	// The main pane owns the no-repo note; the column stays silent.
	if !tr.HasText("no repository") || !tr.HasText("Open repository") {
		t.Errorf("the welcome state did not show: %v", tr.Texts())
	}
	if tr.HasText("Welcome to zeta") {
		t.Errorf("the sidebar's welcome speech returned: %v", tr.Texts())
	}
	if tr.HasText("Commit message") {
		t.Errorf("the composer appeared without a repository: %v", tr.Texts())
	}
	// The composer stays away on a clean unborn tree.
	if err := app.openTab(newTestRepo(t)); err != nil {
		t.Fatalf("open: %v", err)
	}
	pump(tr, 6)
	if tr.HasText("Commit message") {
		t.Errorf("the composer showed on a clean tree: %v", tr.Texts())
	}
	if !tr.HasText("No changes") {
		t.Errorf("the clean tree lost its note: %v", tr.Texts())
	}
	// Staging brings the composer back.
	seed := app.tab().root + "/" + "seed.txt"
	if err := writeWorktreeFile(seed, "seed\n"); err != nil {
		t.Fatalf("write: %v", err)
	}
	clickRevealed(t, tr, "Refresh")
	pump(tr, 8)
	if err := tr.RightClick("seed.txt"); err != nil {
		t.Fatalf("row menu: %v", err)
	}
	if err := tr.Click("Stage"); err != nil {
		t.Fatalf("stage: %v", err)
	}
	pump(tr, 6)
	if !tr.HasText("Commit message") {
		t.Errorf("a staged row did not earn the composer: %v", tr.Texts())
	}
}

// TestEmptyStateActions pins the welcome CTA and gated stash verb.
func TestEmptyStateActions(t *testing.T) {
	resetAppState()
	tr := ui.NewTester(app.view, float32(1000), float32(700))
	pump(tr, 4)
	if !tr.HasText("Open repository") || tr.HasText("Commit message") {
		t.Fatalf("the welcome main missed its CTA: %v", tr.Texts())
	}
	// A recent shows under the button once a session has one.
	dir := scratchGitRepo(t, map[string]string{"seed.txt": "seed\n"})
	if err := app.openTab(dir); err != nil {
		t.Fatalf("open: %v", err)
	}
	pump(tr, 8)
	app.closeTab(app.activeIndex())
	pump(tr, 8)
	if !tr.HasText("Open repository") {
		t.Fatal("closing the last tab lost the welcome")
	}
	if !tr.HasText(dir) {
		t.Errorf("the welcome recents did not list the closed repo: %v", tr.Texts())
	}

	// A clean tree hides the stash verb behind the reason line.
	dirtyRepo := scratchGitRepo(t, map[string]string{"a.txt": "a\n"})
	if err := app.openTab(dirtyRepo); err != nil {
		t.Fatalf("open dirty: %v", err)
	}
	pump(tr, 8)
	wt := app.tab()
	wt.viewSel = viewStashes
	app.invalidate()
	pump(tr, 6)
	if !tr.HasText("Working tree clean") {
		t.Errorf("the clean tree lost its reason line: %v", tr.Texts())
	}
	if tr.HasText("Stash changes") {
		t.Errorf("the clean tree still offered the stash verb: %v", tr.Texts())
	}
	// An edit arms the stash verb through the status refresh.
	if err := writeWorktreeFile(dirtyRepo+"/a.txt", "a\npost\n"); err != nil {
		t.Fatalf("edit: %v", err)
	}
	clickRevealed(t, tr, "Refresh")
	pump(tr, 10)
	if !tr.HasText("Stash changes") {
		t.Fatalf("the armed verb went missing: %v", tr.Texts())
	}
	if err := tr.Click("Stash changes"); err != nil {
		t.Fatalf("stash click: %v", err)
	}
	deadline := time.Now().Add(4 * time.Second)
	for time.Now().Before(deadline) && len(wt.stashesSnapshot()) == 0 {
		pump(tr, 3)
	}
	if len(wt.stashesSnapshot()) == 0 {
		t.Errorf("the empty state's verb did not stash: %v", tr.Texts())
	}
}

// TestFileFilter narrows the tree without touching checkbox semantics.
func TestFileFilter(t *testing.T) {
	dir := dumpGitRepo(t)
	resetAppState()
	if err := app.openTab(dir); err != nil {
		t.Fatalf("open: %v", err)
	}
	tr := ui.NewTester(app.view, float32(1000), float32(720))
	pump(tr, 10)
	if !tr.HasText("code.go") || !tr.HasText("untracked.txt") {
		t.Fatalf("the tree missed its rows: %v", tr.Texts())
	}
	wt := app.tab()
	// The live query narrows the tree and shows its tally.
	wt.filter.Set("code")
	app.invalidate()
	pump(tr, 4)
	if !tr.HasText("code.go") || tr.HasText("untracked.txt") {
		t.Errorf("the filter did not narrow the tree: %v", tr.Texts())
	}
	if !tr.HasText("1 of ") {
		t.Errorf("the tally row went missing: %v", tr.Texts())
	}
	if err := tr.Click("Clear file filter"); err != nil {
		t.Fatalf("clear: %v", err)
	}
	pump(tr, 4)
	if !tr.HasText("code.go") || tr.HasText("1 of 3 files") {
		t.Errorf("clear did not restore the tree: %v", tr.Texts())
	}
	// The empty match speaks.
	wt.filter.Set("zzz-no-such-file-xyz")
	app.invalidate()
	pump(tr, 4)
	if !tr.HasText(`No file matches "zzz-no-such-file-xyz".`) {
		t.Errorf("the empty match kept quiet: %v", tr.Texts())
	}
}
