package serow

// termsplit_test.go covers the terminal's pane tree: splitting, closing,
// focus movement, the session round trip and the PNG evidence.

import (
	"os"
	"os/exec"
	"testing"
	"time"

	"github.com/antgroup/hugescm/internal/serow/term"
	"github.com/antgroup/hugescm/internal/session"
	"github.com/egoist/mygo/ui"
)

func termLeafWithTV(tv *term.View) *termPane {
	return &termPane{axis: termAxisLeaf, tv: tv}
}

func TestTermPaneTreeOps(t *testing.T) {
	a := termLeafWithTV(nil)
	b := termLeafWithTV(nil)
	c := termLeafWithTV(nil)
	root := &termPane{axis: termAxisCols, ratio: ui.NewSignal[float32](50), first: a, second: b}
	if got := len(termLeaves(root)); got != 2 {
		t.Fatalf("leaves = %d, want 2", got)
	}
	// Replace a leaf with a split: the root keeps both subtrees.
	repl := &termPane{axis: termAxisRows, ratio: ui.NewSignal[float32](50), first: b, second: c}
	root = replaceTermLeaf(root, b, repl)
	if got := len(termLeaves(root)); got != 3 {
		t.Fatalf("after replace leaves = %d, want 3", got)
	}
	if termPaneIndex(root, c) != 2 {
		t.Fatalf("c index = %d, want 2", termPaneIndex(root, c))
	}
	// Removing the nested split's first leaf hands its room to c.
	root, sibling := removeTermLeaf(root, b)
	if sibling != c {
		t.Fatalf("sibling = %p, want c %p", sibling, c)
	}
	if got := len(termLeaves(root)); got != 2 {
		t.Fatalf("after remove leaves = %d, want 2", got)
	}
	if termPaneAt(root, 1) != c {
		t.Fatalf("c lost its seat")
	}
	// Removing the root leaves nothing, and its sibling is nil.
	if r, s := removeTermLeaf(root, root); r != nil || s != nil {
		t.Fatalf("removing the root = %v/%v", r, s)
	}
}

func TestTermPaneSessionRoundTrip(t *testing.T) {
	resetAppState()
	a := &termPane{axis: termAxisLeaf}
	b := &termPane{axis: termAxisLeaf}
	c := &termPane{axis: termAxisLeaf}
	app.termRoot = &termPane{axis: termAxisCols, ratio: ui.NewSignal[float32](42),
		first:  a,
		second: &termPane{axis: termAxisRows, ratio: ui.NewSignal[float32](61), first: b, second: c},
	}
	app.termFocus = c

	d := session.Data{}
	app.snapshotTermPanes(&d)
	if d.TermPanes == nil || d.TermPanes.Axis != "columns" || d.TermPanes.Ratio != 42 {
		t.Fatalf("saved tree = %+v", d.TermPanes)
	}
	if d.TermPanes.Second == nil || d.TermPanes.Second.Axis != "rows" || d.TermPanes.Second.Ratio != 61 {
		t.Fatalf("saved nested split = %+v", d.TermPanes.Second)
	}
	if d.TermFocus != 2 || d.TermTabs != 3 {
		t.Fatalf("focus/count = %d/%d, want 2/3", d.TermFocus, d.TermTabs)
	}
	if tree, ok := d.TermRepos[""]; !ok || tree.Panes == nil || tree.Focus != 2 {
		t.Fatalf("saved repo tree = %+v", d.TermRepos)
	}

	app.termRoot, app.termFocus = nil, nil
	app.invalidate()
	app.restoreTermPanes(d, "")
	if app.termRoot == nil || app.termRoot.axis != termAxisCols || app.termRoot.ratio.Peek() != 42 {
		t.Fatalf("restored tree = %+v", app.termRoot)
	}
	if got := len(termLeaves(app.termRoot)); got != 3 {
		t.Fatalf("restored leaves = %d, want 3", got)
	}
	if app.termFocus != termPaneAt(app.termRoot, 2) {
		t.Fatalf("restored focus is not the third leaf")
	}
	for _, p := range termLeaves(app.termRoot) {
		if p.tv != nil {
			t.Fatalf("a restored leaf spawned a shell early")
		}
	}
}

// TestTerminalReposSessionRoundTrip keeps every repository's tree in the
// session and restores the active one live while the rest stay parked.
func TestTerminalReposSessionRoundTrip(t *testing.T) {
	resetAppState()
	dirA := newTestRepo(t)
	dirB := newTestRepo(t)
	// Cleanups run LIFO: the repos' TempDirs were registered above, so a
	// reset registered here stops the backend before they are removed.
	t.Cleanup(resetAppState)
	if err := app.openRepo(dirA); err != nil {
		t.Fatalf("open A: %v", err)
	}
	app.termRoot = &termPane{axis: termAxisRows, ratio: ui.NewSignal[float32](55),
		first: &termPane{axis: termAxisLeaf}, second: &termPane{axis: termAxisLeaf}}
	app.termFocus = termPaneAt(app.termRoot, 1)
	leafB := &termPane{axis: termAxisLeaf}
	app.termRepos = map[string]*termRepoState{dirB: {root: leafB, focus: leafB}}

	d := session.Data{}
	app.snapshotTermPanes(&d)
	if tree, ok := d.TermRepos[dirA]; !ok || tree.Panes == nil || tree.Focus != 1 {
		t.Fatalf("A's saved tree = %+v (all %+v)", tree, d.TermRepos)
	}
	if tree, ok := d.TermRepos[dirB]; !ok || tree.Panes == nil || tree.Focus != 0 {
		t.Fatalf("B's saved tree = %+v", d.TermRepos[dirB])
	}

	app.termRoot, app.termFocus, app.termView, app.termRepos = nil, nil, nil, nil
	app.restoreTermPanes(d, dirA)
	if app.termRoot == nil || len(termLeaves(app.termRoot)) != 2 {
		t.Fatalf("A's live tree = %+v", app.termRoot)
	}
	if app.termFocus != termPaneAt(app.termRoot, 1) {
		t.Fatal("A's focus did not land on the saved second leaf")
	}
	if st := app.termRepos[dirB]; st == nil || len(termLeaves(st.root)) != 1 {
		t.Fatalf("B's parked tree = %+v", st)
	}

	// A legacy session carries only the single tree; it still restores.
	legacy := session.Data{TermPanes: d.TermPanes, TermFocus: d.TermFocus}
	app.termRoot, app.termFocus, app.termView, app.termRepos = nil, nil, nil, nil
	app.restoreTermPanes(legacy, "")
	if app.termRoot == nil || len(termLeaves(app.termRoot)) != 2 || app.termFocus != termPaneAt(app.termRoot, 1) {
		t.Fatalf("legacy tree = %+v focus=%v", app.termRoot, app.termFocus)
	}
}

func TestTerminalSplitLifecycle(t *testing.T) {
	if _, err := exec.LookPath("bash"); err != nil {
		t.Skip("no shell on this machine")
	}
	resetAppState()
	dir := newTestRepo(t)
	if err := app.openRepo(dir); err != nil {
		t.Fatalf("open: %v", err)
	}
	app.termOpen = true
	app.invalidate()
	app.ensureTermView()
	t.Cleanup(func() {
		for _, tv := range app.termTabs {
			tv.Close()
		}
	})
	if got := len(termLeaves(app.termRoot)); got != 1 {
		t.Fatalf("start leaves = %d, want 1", got)
	}
	app.splitFocusedPane(termAxisCols)
	if got := len(termLeaves(app.termRoot)); got != 2 {
		t.Fatalf("after split leaves = %d, want 2", got)
	}
	if len(app.termTabs) != 2 {
		t.Fatalf("shells = %d, want 2", len(app.termTabs))
	}
	newPane := app.termFocus
	if newPane == nil || newPane.tv == nil || newPane.tv == app.termTabs[0] {
		t.Fatalf("the new split did not take focus: %+v", newPane)
	}
	app.splitFocusedPane(termAxisRows)
	app.splitFocusedPane(termAxisCols) // three → four
	if got := len(termLeaves(app.termRoot)); got != 4 {
		t.Fatalf("leaves = %d, want 4", got)
	}
	app.splitFocusedPane(termAxisRows) // at the cap: no fifth
	if got := len(termLeaves(app.termRoot)); got != 4 {
		t.Fatalf("the cap let a fifth pane in: %d", got)
	}
	// Closing a pane kills its shell and hands the room to its sibling.
	focused := app.termFocus
	focusedTV := focused.tv
	app.closeFocusedPane()
	if len(app.termTabs) != 3 {
		t.Fatalf("shells after close = %d, want 3", len(app.termTabs))
	}
	for _, tv := range app.termTabs {
		if tv == focusedTV {
			t.Fatalf("the closed pane's shell stayed on the roster")
		}
	}
	if app.termFocus == nil || app.termFocus.tv == nil {
		t.Fatalf("close left no focused pane")
	}
	// Close down to one pane; the panel stays open.
	for len(termLeaves(app.termRoot)) > 1 {
		app.closeFocusedPane()
	}
	if !app.termOpen {
		t.Fatalf("closing panes folded the panel before the last one")
	}
	last := len(app.termTabs)
	app.closeTermPane(app.termFocus)
	if app.termOpen {
		t.Fatalf("the last pane's close did not fold the panel")
	}
	if len(app.termTabs) != last {
		t.Fatalf("the last pane's shell was killed: %d → %d", last, len(app.termTabs))
	}
}

func TestTerminalSplitCWDInherits(t *testing.T) {
	if _, err := exec.LookPath("bash"); err != nil {
		t.Skip("no shell on this machine")
	}
	resetAppState()
	dir := newTestRepo(t)
	if err := app.openRepo(dir); err != nil {
		t.Fatalf("open: %v", err)
	}
	app.termOpen = true
	tv := app.ensureTermView()
	t.Cleanup(func() {
		for _, t := range app.termTabs {
			t.Close()
		}
	})
	// Let the shell report its cwd through OSC 7.
	deadline := time.Now().Add(slowWait(5 * time.Second))
	for tv.CWD() == "" && time.Now().Before(deadline) {
		time.Sleep(20 * time.Millisecond)
	}
	cwd := tv.CWD()
	if cwd == "" {
		t.Skip("the shell never reported its cwd")
	}
	app.splitFocusedPane(termAxisCols)
	next := app.focusPaneView()
	if next == nil {
		t.Fatal("no new pane")
	}
	got := next.CWD()
	deadline = time.Now().Add(slowWait(5 * time.Second))
	for got == "" && time.Now().Before(deadline) {
		time.Sleep(20 * time.Millisecond)
		got = next.CWD()
	}
	if got != "" && got != cwd {
		t.Errorf("new pane cwd = %q, want %q", got, cwd)
	}
}

// focusPaneView is the focused pane's shell in tests.
func (a *App) focusPaneView() *term.View {
	if a.termFocus == nil {
		return nil
	}
	return a.termFocus.tv
}

// TestTerminalSplitSessionRestores pairs the saved tree with the saved
// displays and respawns both panes in order.
func TestTerminalSplitSessionRestores(t *testing.T) {
	if _, err := exec.LookPath("bash"); err != nil {
		t.Skip("no shell on this machine")
	}
	resetAppState()
	dir := newTestRepo(t)
	if err := app.openRepo(dir); err != nil {
		t.Fatalf("open: %v", err)
	}
	app.termOpen = true
	first := app.ensureTermView()
	first.SendText("printf 'PANE-ONE\\n'\r")
	waitTermText(t, first, "PANE-ONE")
	app.splitFocusedPane(termAxisRows)
	second := app.focusPaneView()
	second.SendText("printf 'PANE-TWO\\n'\r")
	waitTermText(t, second, "PANE-TWO")
	app.flushTermHistoryNow()
	snap := app.sessionSnapshot()
	if snap.TermPanes == nil || snap.TermPanes.Axis != "rows" || snap.TermFocus != 1 {
		t.Fatalf("saved tree = %+v focus=%d", snap.TermPanes, snap.TermFocus)
	}
	for _, tv := range app.termTabs {
		tv.Close()
	}
	app.termTabs, app.termView, app.termRoot, app.termFocus = nil, nil, nil, nil
	app.invalidate()
	histories := readTermHistories()
	if got := len(histories.Repos[dir]); got != 2 {
		t.Fatalf("saved displays = %d, want 2", got)
	}
	app.restoreTermPanes(snap, dir)
	app.bindRestoredHistories(histories, dir)
	t.Cleanup(func() {
		for _, tv := range app.termTabs {
			tv.Close()
		}
	})
	app.ensureTermView()
	if got := len(termLeaves(app.termRoot)); got != 2 {
		t.Fatalf("restored leaves = %d, want 2", got)
	}
	if len(app.termTabs) != 2 {
		t.Fatalf("restored shells = %d, want 2", len(app.termTabs))
	}
	leaves := termLeaves(app.termRoot)
	waitTermText(t, leaves[0].tv, "PANE-ONE")
	waitTermText(t, leaves[1].tv, "PANE-TWO")
	if app.termFocus == nil || app.termFocus != leaves[1] {
		t.Fatalf("restored focus is not the saved second leaf")
	}
}

// TestTerminalPanelHideKeepsShells pins the panel contract with a split:
// folding the panel keeps every shell and reopening reattaches the same
// tree.
func TestTerminalPanelHideKeepsShells(t *testing.T) {
	if _, err := exec.LookPath("bash"); err != nil {
		t.Skip("no shell on this machine")
	}
	resetAppState()
	dir := newTestRepo(t)
	if err := app.openRepo(dir); err != nil {
		t.Fatalf("open: %v", err)
	}
	app.termOpen = true
	app.invalidate()
	app.ensureTermView()
	app.splitFocusedPane(termAxisCols)
	t.Cleanup(func() {
		for _, tv := range app.termTabs {
			tv.Close()
		}
	})
	shells := len(app.termTabs)
	root := app.termRoot
	app.termOpen = false // the head's close
	app.invalidate()
	app.termOpen = true
	app.invalidate()
	app.ensureTermView()
	if len(app.termTabs) != shells || app.termRoot != root {
		t.Fatalf("reopening respawned the tree: shells %d→%d", shells, len(app.termTabs))
	}
}

// TestTerminalSplitHeadButtons drives the split verbs: the single
// shell's head carries them through the real frame; once split, every
// pane carries its own and the head's retire.
func TestTerminalSplitHeadButtons(t *testing.T) {
	if _, err := exec.LookPath("bash"); err != nil {
		t.Skip("no shell on this machine")
	}
	resetAppState()
	dir := newTestRepo(t)
	if err := app.openTab(dir); err != nil {
		t.Fatalf("open: %v", err)
	}
	tr := ui.NewTester(app.view, float32(1100), float32(720))
	tr.SetDark(true)
	app.termOpen = true
	app.invalidate()
	pump(tr, 8)
	t.Cleanup(func() {
		for _, tv := range app.termTabs {
			tv.Close()
		}
	})
	if err := tr.Click("Split pane right"); err != nil {
		t.Fatalf("split right: %v", err)
	}
	pump(tr, 6)
	if got := len(termLeaves(app.termRoot)); got != 2 {
		t.Fatalf("after the head button leaves = %d, want 2", got)
	}
	if app.termRoot.axis != termAxisCols {
		t.Fatalf("axis = %v, want cols", app.termRoot.axis)
	}
	// The head's verbs retire; each pane head now carries one pair.
	count := func(label string) int {
		n := 0
		for _, s := range tr.Texts() {
			if s == label {
				n++
			}
		}
		return n
	}
	if n := count("Split pane right"); n != 2 {
		t.Fatalf("the split verbs appear %d times, want one pair per pane (2): %v", n, tr.Texts())
	}
	// The first button in tree order is the left pane's: it splits itself,
	// not the focused right pane.
	if err := tr.Click("Split pane down"); err != nil {
		t.Fatalf("split down: %v", err)
	}
	pump(tr, 6)
	if got := len(termLeaves(app.termRoot)); got != 3 {
		t.Fatalf("after the second button leaves = %d, want 3", got)
	}
	if app.termRoot.axis != termAxisCols || app.termRoot.first.axis != termAxisRows {
		t.Fatalf("tree shape = %+v, want the left pane split", app.termRoot)
	}
}

// TestTerminalZoomKeepsSplitVerbs pins the zoomed lone shell's fallback:
// its full-bleed canvas has no pane head, so the split verbs ride the
// panel head; once split, each pane head owns them again.
func TestTerminalZoomKeepsSplitVerbs(t *testing.T) {
	if _, err := exec.LookPath("bash"); err != nil {
		t.Skip("no shell on this machine")
	}
	resetAppState()
	dir := newTestRepo(t)
	if err := app.openTab(dir); err != nil {
		t.Fatalf("open: %v", err)
	}
	tr := ui.NewTester(app.view, float32(1100), float32(720))
	tr.SetDark(true)
	app.termOpen = true
	app.invalidate()
	app.termZoom = true
	app.invalidate()
	pump(tr, 8)
	t.Cleanup(func() {
		for _, tv := range app.termTabs {
			tv.Close()
		}
	})
	for _, label := range []string{"Split pane right", "Split pane down"} {
		if _, ok := tr.Find(label); !ok {
			t.Fatalf("the zoomed lone shell lost %q: %v", label, tr.Texts())
		}
	}
	if err := tr.Click("Split pane right"); err != nil {
		t.Fatalf("split right from the zoom head: %v", err)
	}
	pump(tr, 6)
	if got := len(termLeaves(app.termRoot)); got != 2 {
		t.Fatalf("after the zoom head button leaves = %d, want 2", got)
	}
	// The head's fallback retires; the two pane heads carry one pair.
	count := 0
	for _, s := range tr.Texts() {
		if s == "Split pane right" {
			count++
		}
	}
	if count != 2 {
		t.Fatalf("the split verbs appear %d times, want one pair per pane (2): %v", count, tr.Texts())
	}
}

// TestTerminalSplitPaneExitMark pins the exit voice in a split: the
// pane head carries its shell's latest nonzero code, and the panel
// toolbar does not repeat the focused pane's state.
func TestTerminalSplitPaneExitMark(t *testing.T) {
	if _, err := exec.LookPath("bash"); err != nil {
		t.Skip("no shell on this machine")
	}
	resetAppState()
	dir := newTestRepo(t)
	if err := app.openTab(dir); err != nil {
		t.Fatalf("open: %v", err)
	}
	tr := ui.NewTester(app.view, float32(1100), float32(720))
	app.termOpen = true
	app.invalidate()
	pump(tr, 8)
	t.Cleanup(func() {
		for _, tv := range app.termTabs {
			tv.Close()
		}
	})
	app.splitFocusedPane(termAxisCols)
	pump(tr, 6)
	tv := app.focusPaneView()
	if tv == nil {
		t.Fatal("no focused pane")
	}
	tv.Surf.Inject([]byte("\x1b]133;D;7\x07"))
	pump(tr, 4)
	if got := tv.ExitMark(); got != 7 {
		t.Fatalf("exit mark = %d, want 7", got)
	}
	count := 0
	for _, s := range tr.Texts() {
		if s == "exit 7" {
			count++
		}
	}
	if count != 1 {
		t.Fatalf("the split head carries 'exit 7' %d times, want once: %v", count, tr.Texts())
	}
}

// TestTerminalSingleHeadMerges pins the lone shell's one header: the
// panel head and the pane head are the same 22px row, so the panel close
// and the split verbs share it and no pane-paper close duplicates them.
func TestTerminalSingleHeadMerges(t *testing.T) {
	if _, err := exec.LookPath("bash"); err != nil {
		t.Skip("no shell on this machine")
	}
	resetAppState()
	dir := newTestRepo(t)
	if err := app.openTab(dir); err != nil {
		t.Fatalf("open: %v", err)
	}
	tr := ui.NewTester(app.view, float32(1100), float32(720))
	app.termOpen = true
	app.invalidate()
	pump(tr, 8)
	t.Cleanup(func() {
		for _, tv := range app.termTabs {
			tv.Close()
		}
	})
	if _, ok := tr.Find("Close terminal pane"); ok {
		t.Fatalf("the lone shell still mounts a second pane header: %v", tr.Texts())
	}
	for _, label := range []string{
		"Close terminal panel", "Maximize panel", "Search terminal bar",
		"Split pane right", "Split pane down", "Terminal dir",
	} {
		if _, ok := tr.Find(label); !ok {
			t.Fatalf("the merged head lost %q: %v", label, tr.Texts())
		}
	}
	if !tr.HasText(app.ensureTermView().ShellName()) {
		t.Fatalf("the merged head never named its shell: %v", tr.Texts())
	}
}

// TestTerminalSplitPaneCards pins the split's pane papers: a split gives
// every pane its own head (shell name and close), an 8px gutter between
// the papers, a rim that never overflows the panel, and a focused head
// that reads lighter than the rest.
func TestTerminalSplitPaneCards(t *testing.T) {
	for _, dark := range []bool{true, false} {
		resetAppState()
		dir := newTestRepo(t)
		if err := app.openTab(dir); err != nil {
			t.Fatalf("open: %v", err)
		}
		tr := ui.NewTester(app.view, float32(1100), float32(720))
		tr.SetDark(dark)
		app.termOpen = true
		app.invalidate()
		pump(tr, 8)
		app.splitFocusedPane(termAxisCols)
		pump(tr, 10)
		leaves := termLeaves(app.termRoot)
		if len(leaves) != 2 {
			t.Fatalf("dark=%v: leaves = %d, want 2", dark, len(leaves))
		}
		if !tr.HasText("bash") {
			t.Fatalf("dark=%v: the pane heads never named their shells: %v", dark, tr.Texts())
		}
		if _, ok := tr.Find("Close terminal pane"); !ok {
			t.Fatalf("dark=%v: the pane head has no close: %v", dark, tr.Texts())
		}
		a, b := leaves[0].tv.LastRect, leaves[1].tv.LastRect
		if gap := b.X - (a.X + a.W); gap < 9 || gap > 11 {
			t.Errorf("dark=%v: the canvases sit %.1f apart, want the 8px gap plus both rims", dark, gap)
		}
		card, ok := tr.Find("Terminal card")
		if !ok {
			t.Fatalf("dark=%v: the terminal card missing", dark)
		}
		// The paper adds one bottom rim below the canvas; the head sits
		// above it.
		if bottom := b.Y + b.H + 1; bottom > card.Y+card.H-7 {
			t.Errorf("dark=%v: the pane paper bottom %.1f overflows the card %.1f", dark, bottom, card.Y+card.H)
		}
		// The focused (new) pane's head carries the wash; the other one is
		// the bare paper.
		img := tr.Image()
		h1 := img.RGBAAt(int(a.X)+40, int(a.Y)-12)
		h2 := img.RGBAAt(int(b.X)+40, int(b.Y)-12)
		if h1 == h2 {
			t.Errorf("dark=%v: the focused head reads %v, the same as the rest", dark, h2)
		}
		// The split's search moved from the panel head to each pane head.
		if tr.HasText("Search terminal bar") {
			t.Errorf("dark=%v: the split panel head kept the search verb", dark)
		}
		searches := 0
		for _, s := range tr.Texts() {
			if s == "Find in this pane" {
				searches++
			}
		}
		if searches != 2 {
			t.Errorf("dark=%v: pane search verbs = %d, want 2", dark, searches)
		}
		if out := "../../bin/serow"; os.MkdirAll(out, 0o755) == nil {
			name := "workbench-terminal-split-light.png"
			if dark {
				name = "workbench-terminal-split-dark.png"
			}
			writeShot(t, out+"/"+name, tr)
		}
	}
}

// TestTerminalFocusNewestRequestWins pins the focus hand-off: the new
// pane's pending focus from a split must not override an explicit pick
// made before the next frame builds either canvas.
func TestTerminalFocusNewestRequestWins(t *testing.T) {
	if _, err := exec.LookPath("bash"); err != nil {
		t.Skip("no shell on this machine")
	}
	resetAppState()
	dir := newTestRepo(t)
	if err := app.openTab(dir); err != nil {
		t.Fatalf("open: %v", err)
	}
	tr := ui.NewTester(app.view, float32(1100), float32(720))
	tr.SetDark(true)
	app.termOpen = true
	app.invalidate()
	pump(tr, 8)
	app.ensureTermView()
	app.splitFocusedPane(termAxisCols)
	leaves := termLeaves(app.termRoot)
	if len(leaves) != 2 {
		t.Fatalf("leaves = %d, want 2", len(leaves))
	}
	// Pick the first pane before either pending hand-off is consumed.
	app.setTermFocus(leaves[0])
	pump(tr, 10)
	if app.termFocus != leaves[0] {
		t.Fatalf("the newest focus request lost to the split's stale one")
	}
}

// TestTerminalPaneHoverClose reaches the pane head's close glyph: a split
// pane carries it beside its shell name, and clicking it closes that pane.
func TestTerminalPaneHoverClose(t *testing.T) {
	if _, err := exec.LookPath("bash"); err != nil {
		t.Skip("no shell on this machine")
	}
	resetAppState()
	dir := newTestRepo(t)
	if err := app.openTab(dir); err != nil {
		t.Fatalf("open: %v", err)
	}
	tr := ui.NewTester(app.view, float32(1100), float32(720))
	tr.SetDark(true)
	app.termOpen = true
	app.invalidate()
	app.termZoom = true
	app.invalidate()
	pump(tr, 8)
	t.Cleanup(func() {
		for _, tv := range app.termTabs {
			tv.Close()
		}
	})
	app.splitFocusedPane(termAxisCols)
	pump(tr, 8)
	if got := len(termLeaves(app.termRoot)); got != 2 {
		t.Fatalf("setup leaves = %d, want 2", got)
	}
	// The left pane owns the left half under the zoomed head.
	tr.MoveTo(ui.Point{X: 120, Y: 220})
	pump(tr, 6)
	if _, ok := tr.Find("Close terminal pane"); !ok {
		t.Fatalf("the hover close never mounted: %v", tr.Texts())
	}
	if err := tr.Click("Close terminal pane"); err != nil {
		t.Fatalf("close: %v", err)
	}
	pump(tr, 6)
	if got := len(termLeaves(app.termRoot)); got != 1 {
		t.Fatalf("after the hover close leaves = %d, want 1", got)
	}
}

// TestTerminalSplitShortcuts drives the recommended chords while a pane
// owns the keyboard.
func TestTerminalSplitShortcuts(t *testing.T) {
	if _, err := exec.LookPath("bash"); err != nil {
		t.Skip("no shell on this machine")
	}
	resetAppState()
	dir := newTestRepo(t)
	if err := app.openTab(dir); err != nil {
		t.Fatalf("open: %v", err)
	}
	tr := ui.NewTester(app.view, float32(1100), float32(720))
	tr.SetDark(true)
	app.termOpen = true
	app.invalidate()
	app.termZoom = true
	app.invalidate()
	pump(tr, 8)
	t.Cleanup(func() {
		for _, tv := range app.termTabs {
			tv.Close()
		}
	})
	// The canvas takes the keyboard on a click; the chord then splits.
	tr.ClickAt(ui.Point{X: 120, Y: 220})
	pump(tr, 4)
	tr.Key(ui.Cmd|ui.Shift, ui.KeyD)
	pump(tr, 6)
	if got := len(termLeaves(app.termRoot)); got != 2 {
		t.Fatalf("split chord leaves = %d, want 2", got)
	}
	tr.Key(ui.Cmd|ui.Shift, ui.KeyE)
	pump(tr, 6)
	if got := len(termLeaves(app.termRoot)); got != 3 {
		t.Fatalf("stack chord leaves = %d, want 3", got)
	}
	tr.Key(ui.Cmd|ui.Shift, ui.KeyW)
	pump(tr, 6)
	if got := len(termLeaves(app.termRoot)); got != 2 {
		t.Fatalf("close chord leaves = %d, want 2", got)
	}
}

// TestTerminalFocusMovesByDirection walks the keyboard across a split.
func TestTerminalFocusMovesByDirection(t *testing.T) {
	if _, err := exec.LookPath("bash"); err != nil {
		t.Skip("no shell on this machine")
	}
	resetAppState()
	dir := newTestRepo(t)
	if err := app.openTab(dir); err != nil {
		t.Fatalf("open: %v", err)
	}
	tr := ui.NewTester(app.view, float32(1100), float32(720))
	tr.SetDark(true)
	app.termOpen = true
	app.invalidate()
	app.termZoom = true
	app.invalidate()
	pump(tr, 8)
	t.Cleanup(func() {
		for _, tv := range app.termTabs {
			tv.Close()
		}
	})
	app.splitFocusedPane(termAxisCols)
	pump(tr, 8)
	leaves := termLeaves(app.termRoot)
	app.setTermFocus(leaves[0])
	pump(tr, 6)
	tr.Key(ui.Cmd|ui.Alt, ui.KeyRight)
	pump(tr, 6)
	if app.termFocus != leaves[1] {
		t.Fatalf("focus did not move right: %p vs %p", app.termFocus, leaves[1])
	}
	tr.Key(ui.Cmd|ui.Alt, ui.KeyLeft)
	pump(tr, 6)
	if app.termFocus != leaves[0] {
		t.Fatalf("focus did not move back left: %p vs %p", app.termFocus, leaves[0])
	}
}
