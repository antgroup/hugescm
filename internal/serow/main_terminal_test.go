package serow

import (
	"os/exec"
	"slices"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
)

// TestTerminalEcho drives a real shell through injection and typing.
func TestTerminalEcho(t *testing.T) {
	if _, err := exec.LookPath("bash"); err != nil {
		t.Skip("no shell on this machine")
	}
	dir := newTestRepo(t)
	resetAppState()
	if err := app.openRepo(dir); err != nil {
		t.Fatalf("open: %v", err)
	}
	app.termOpen = true
	tr := ui.NewTester(app.view, float32(1000), float32(720))
	pump(tr, 10)
	tv := app.ensureTermView()
	if tv.Exited.Load() {
		t.Skip("the shell could not start here")
	}

	// The injection path reaches the shell and returns output.
	tv.SendText("echo ZETA_ECHO_42\r")
	waitForTerm(t, tv, "ZETA_ECHO_42", 8*time.Second)

	// The keyboard path types into the focused canvas.
	tr.ClickAt(ui.Point{X: 500, Y: 600})
	tr.Frame()
	tr.Type("ZETA_KEY")
	waitForTerm(t, tv, "ZETA_KEY", 6*time.Second)
	pump(tr, 2)
}

// TestTerminalResizeOnSplit drags the split down to the pty winsize.
func TestTerminalResizeOnSplit(t *testing.T) {
	if _, err := exec.LookPath("bash"); err != nil {
		t.Skip("no shell on this machine")
	}
	dir := newTestRepo(t)
	resetAppState()
	if err := app.openRepo(dir); err != nil {
		t.Fatalf("open: %v", err)
	}
	app.termOpen = true
	tr := ui.NewTester(app.view, float32(1000), float32(720))
	pump(tr, 10)
	tv := app.ensureTermView()
	if tv.Exited.Load() {
		t.Skip("the shell could not start here")
	}

	var cols0, rows0 uint16
	for i := 0; i < 50 && (cols0 == 0 || rows0 == 0); i++ {
		cols0, rows0 = tv.Pty.Winsize()
		pump(tr, 2)
	}
	if cols0 == 0 || rows0 == 0 {
		t.Skip("the kernel winsize never reported")
	}

	// Drag the middle band down: the panel grows, the grid follows.
	app.midH.Set(200)
	app.invalidate()
	pump(tr, 12)
	var cols1, rows1 uint16
	for range 50 {
		cols1, rows1 = tv.Pty.Winsize()
		if rows1 > rows0 {
			break
		}
		pump(tr, 1)
	}
	if rows1 <= rows0 {
		t.Errorf("the split drag did not resize the shell: rows %d -> %d (cols %d -> %d)",
			rows0, rows1, cols0, cols1)
	}
	pump(tr, 2)
}

// TestTerminalZoom covers zoom, shell continuity and unzoom.
func TestTerminalZoom(t *testing.T) {
	dirA := newTestRepo(t)
	dirB := newTestRepo(t)
	if err := writeWorktreeFile(dirA+"/aye.txt", "aye\n"); err != nil {
		t.Fatalf("write: %v", err)
	}
	if err := writeWorktreeFile(dirB+"/bee.txt", "bee\n"); err != nil {
		t.Fatalf("write: %v", err)
	}
	resetAppState()
	tr := ui.NewTester(app.view, float32(1000), float32(720))
	if err := app.openTab(dirA); err != nil {
		t.Fatalf("open A: %v", err)
	}
	pump(tr, 10)
	app.termOpen = true
	app.invalidate()
	pump(tr, 8)
	shellBefore := app.termView
	app.midH.Set(300)
	app.invalidate()
	pump(tr, 4)

	// Zoom: the workspace steps aside, the terminal stays.
	app.toggleTermZoom()
	pump(tr, 8)
	if !app.termZoom || !app.termOpen {
		t.Fatalf("zoom state = %v/%v", app.termZoom, app.termOpen)
	}
	if tr.HasText("Changes") || tr.HasText("aye.txt") {
		t.Errorf("the workspace did not step aside: %v", tr.Texts())
	}
	if app.midH.Peek() != 300 {
		t.Errorf("zoom moved midH: %v", app.midH.Peek())
	}
	// The zoomed row clears the traffic lights and shares their band.
	bar := ui.TitleBar{Height: 38, Left: 64, Bottom: 26}
	tr.SetTitleBar(bar)
	pump(tr, 6)
	// The plate's border insets the zoomed row by one hairline.
	for _, name := range []string{"Restore panel", "Close terminal panel"} {
		r, ok := tr.Find(name)
		if !ok {
			t.Fatalf("%s is missing from the zoomed title row", name)
		}
		if got := r.Y + r.H/2; got != bar.Height/2+sizes().HairlineW {
			t.Errorf("%s center Y = %v, want %v (the window controls' band)", name, got, bar.Height/2+sizes().HairlineW)
		}
	}
	// The head's dir text clears the traffic lights.
	sz := sizes()
	if r, ok := tr.Find("Terminal dir"); !ok {
		t.Fatalf("the terminal head label is missing: %v", tr.Texts())
	} else if x0 := tabContentX(bar.Left, sz.Rail); r.X < x0 {
		t.Errorf("the head starts at %v, inside the traffic lights (bar.Left=%v)", r.X, bar.Left)
	}
	// The echo path is untouched by the zoom layout.
	if app.termView.Exited.Load() {
		t.Skip("no shell on this machine")
	}
	app.termView.SendText("echo ZOOM_ECHO\r")
	waitForTerm(t, app.termView, "ZOOM_ECHO", 8*time.Second)

	// The replace parks A's shell and starts B's in B's root.
	app.openTab(dirB)
	pump(tr, 8)
	waitTabQuiesce(t, app.tab())
	if wt := app.tab(); wt.root != dirB {
		t.Errorf("opening the second repo never replaced the first: %s", wt.root)
	}
	if app.termView == shellBefore {
		t.Errorf("the zoomed panel kept the previous repository's shell")
	}
	if got := app.termView.StartDir(); !sameRepoPath(got, dirB) {
		t.Errorf("B's shell started in %q, want %q", got, dirB)
	}
	if !app.termZoom {
		t.Errorf("the zoom did not survive the tab switch")
	}

	// Unzoom restores midH over the single tab.
	app.toggleTermZoom()
	pump(tr, 8)
	if app.termZoom || !tr.HasText("bee.txt") || tr.HasText("aye.txt") {
		t.Errorf("the unzoom did not restore the workspace: %v", tr.Texts())
	}
	if app.midH.Peek() != 300 {
		t.Errorf("midH moved across the zoom: %v", app.midH.Peek())
	}

	// The × resets the zoom; reopening returns as the split.
	app.toggleTermZoom()
	pump(tr, 6)
	if !app.termZoom {
		t.Fatalf("the second zoom did not arm")
	}
	if err := tr.Click("Close terminal panel"); err != nil {
		t.Fatalf("close click: %v", err)
	}
	pump(tr, 6)
	if app.termOpen || app.termZoom {
		t.Errorf("the × did not close the zoomed panel: %v/%v", app.termOpen, app.termZoom)
	}
	app.toggleTermPanel()
	pump(tr, 8)
	if app.termZoom || app.midH.Peek() != 300 {
		t.Errorf("the reopen kept the 1-1 leak: zoom=%v midH=%v", app.termZoom, app.midH.Peek())
	}
	if !tr.HasText("bee.txt") {
		t.Errorf("the reopen did not restore the workspace: %v", tr.Texts())
	}
}

// TestTerminalSwitchRestoresRepositoryShell pins the workspace-scoped
// terminal restore: leaving a repository keeps its shell alive and returning
// brings the same shell back.
func TestTerminalSwitchRestoresRepositoryShell(t *testing.T) {
	dirA := newTestRepo(t)
	dirB := newTestRepo(t)
	resetAppState()
	tr := ui.NewTester(app.view, float32(1000), float32(720))
	if err := app.openTab(dirA); err != nil {
		t.Fatalf("open A: %v", err)
	}
	pump(tr, 8)
	app.termOpen = true
	app.invalidate()
	pump(tr, 8)
	shellA := app.termView
	if shellA == nil || shellA.Exited.Load() {
		t.Skip("no shell on this machine")
	}
	app.openTab(dirB)
	pump(tr, 8)
	waitTabQuiesce(t, app.tab())
	if app.termView == nil || app.termView == shellA {
		t.Fatalf("B did not get its own shell")
	}
	if got := app.termView.StartDir(); !sameRepoPath(got, dirB) {
		t.Errorf("B's shell started in %q, want %q", got, dirB)
	}
	app.openTab(dirA)
	pump(tr, 8)
	waitTabQuiesce(t, app.tab())
	if app.termView != shellA {
		t.Errorf("returning to A did not restore its shell")
	}
	if got := app.termView.StartDir(); !sameRepoPath(got, dirA) {
		t.Errorf("A's restored shell reports %q, want %q", got, dirA)
	}
}

// TestTerminalFoldCycle drives the terminal fold cycle.
func TestTerminalFoldCycle(t *testing.T) {
	dir := newTestRepo(t)
	resetAppState()
	if err := app.openRepo(dir); err != nil {
		t.Fatalf("open: %v", err)
	}
	waitTabQuiesce(t, app.tab())
	t.Cleanup(func() {
		if app.termView != nil {
			app.termView.Close()
			app.termView = nil
		}
	})
	tr := ui.NewTester(app.view, float32(1000), float32(700))
	for range 6 {
		tr.Frame()
	}
	if app.termOpen || app.termCollapsed || app.termZoom {
		t.Fatalf("first launch = open %v / bar %v / zoom %v, want all closed",
			app.termOpen, app.termCollapsed, app.termZoom)
	}

	// The window shortcut opens the panel wherever focus lives.
	tr.Key(ui.Ctrl, ui.KeyBackquote)
	pump(tr, 4)
	if !app.termOpen || app.termCollapsed || app.termZoom {
		t.Fatalf("the backquote entry = open %v / bar %v / zoom %v", app.termOpen, app.termCollapsed, app.termZoom)
	}
	if _, ok := tr.Find("Terminal dir"); !ok {
		t.Fatalf("the open panel never drew its head: %v", tr.Texts())
	}

	// open → zoomed (⌃\` again; the cycle's middle rung).
	app.midH.Set(260)
	app.invalidate()
	app.toggleTermPanel()
	pump(tr, 4)
	if !app.termOpen || !app.termZoom || app.termCollapsed || app.midH.Peek() != 260 {
		t.Fatalf("zoom rung = open %v / bar %v / zoom %v / midH %v",
			app.termOpen, app.termCollapsed, app.termZoom, app.midH.Peek())
	}

	// zoomed → collapsed: the bottom rung, the bar over the workspace.
	app.toggleTermPanel()
	pump(tr, 6)
	if !app.termOpen || !app.termCollapsed || app.termZoom || app.midH.Peek() != 260 {
		t.Fatalf("bar rung = open %v / bar %v / zoom %v / midH %v — the fold must not move the split",
			app.termOpen, app.termCollapsed, app.termZoom, app.midH.Peek())
	}
	if _, ok := tr.Find("Expand panel"); !ok {
		t.Fatalf("the bar lost its expand chevron: %v", tr.Texts())
	}
	for _, gone := range []string{"Maximize panel", "Close terminal panel", "Search terminal bar"} {
		if tr.HasText(gone) {
			t.Errorf("the bar carried %q: %v", gone, tr.Texts())
		}
	}
	// The thin bar sits above the status bar with the window rim.
	sz := sizes()
	if lab, ok := tr.Find("Terminal dir"); ok {
		bar, ok := tr.Find("Terminal bar")
		if !ok {
			t.Fatalf("the folded terminal bar card missing")
		}
		barTop := bar.Y + sz.HairlineW
		barBottom := barTop + sz.TermHeadH
		if lab.Y < barTop-0.5 || lab.Y+lab.H > barBottom+0.5 {
			t.Errorf("the bar's label rode outside the %vpx band (y %.1f..%.1f of %.1f..%.1f)",
				sz.TermHeadH, lab.Y, lab.Y+lab.H, barTop, barBottom)
		}
	}
	// The pty keeps running behind the bar.
	if tv := app.termView; tv == nil || tv.Exited.Load() {
		t.Skip("no shell on this machine")
	} else {
		tv.SendText("echo BAR_KEEP\r")
		waitForTerm(t, tv, "BAR_KEEP", 8*time.Second)
		if app.termView != tv {
			t.Errorf("the bar swapped its shell")
		}
	}

	// collapsed → open: the split's own height comes back.
	app.toggleTermPanel()
	pump(tr, 4)
	if !app.termOpen || app.termCollapsed || app.termZoom || app.midH.Peek() != 260 {
		t.Fatalf("expand = open %v / bar %v / zoom %v / midH %v",
			app.termOpen, app.termCollapsed, app.termZoom, app.midH.Peek())
	}

	// The bar's chevron expands the split.
	app.toggleTermPanel()
	app.toggleTermPanel()
	pump(tr, 4)
	if !app.termCollapsed {
		t.Fatalf("the second fold never armed")
	}
	if err := tr.Click("Expand panel"); err != nil {
		t.Fatalf("expand click: %v (texts %v)", err, tr.Texts())
	}
	pump(tr, 4)
	if app.termCollapsed || app.termZoom || !app.termOpen || app.midH.Peek() != 260 {
		t.Fatalf("the chevron's expand = open %v / bar %v / zoom %v / midH %v",
			app.termOpen, app.termCollapsed, app.termZoom, app.midH.Peek())
	}

	// Collapsing from zoom yields the bar; zooming from the bar maximizes.
	app.toggleTermZoom()
	pump(tr, 2)
	if !app.termZoom {
		t.Fatalf("the zoom never armed")
	}
	app.collapseTermPanel()
	pump(tr, 4)
	if !app.termCollapsed || app.termZoom || !app.termOpen || app.midH.Peek() != 260 {
		t.Fatalf("fold from zoom = open %v / bar %v / zoom %v / midH %v",
			app.termOpen, app.termCollapsed, app.termZoom, app.midH.Peek())
	}
	app.toggleTermZoom()
	pump(tr, 4)
	if app.termCollapsed || !app.termZoom || !app.termOpen {
		t.Fatalf("zoom from bar = open %v / bar %v / zoom %v",
			app.termOpen, app.termCollapsed, app.termZoom)
	}
	// The panel head carries no fold control.
	if _, ok := tr.Find("Collapse panel"); ok {
		t.Errorf("the zoomed head still carries the retired fold control: %v", tr.Texts())
	}

	// The × resets the machine to closed.
	if err := tr.Click("Close terminal panel"); err != nil {
		t.Fatalf("close click: %v", err)
	}
	pump(tr, 4)
	if app.termOpen || app.termZoom || app.termCollapsed || app.midH.Peek() != 260 {
		t.Fatalf("the × left = open %v / bar %v / zoom %v / midH %v",
			app.termOpen, app.termCollapsed, app.termZoom, app.midH.Peek())
	}
}

// TestSidebarFoldRestore covers the sidebar fold and both restore paths.
func TestSidebarFoldRestore(t *testing.T) {
	dir := newTestRepo(t)
	resetAppState()
	if err := app.openRepo(dir); err != nil {
		t.Fatalf("open: %v", err)
	}
	waitTabQuiesce(t, app.tab())
	tr := ui.NewTester(app.view, float32(1000), float32(700))
	tr.SetDark(true)
	for range 6 {
		tr.Frame()
	}
	wt := app.tab()
	if wt == nil {
		t.Fatalf("no tab")
	}
	if !tr.HasText("CHANGES") {
		t.Fatalf("the list header never showed: %v", tr.Texts())
	}
	wt.mu.Lock()
	sideW := wt.sidebarW
	wt.mu.Unlock()

	// The head's chevron folds.
	if err := tr.Click("Collapse sidebar"); err != nil {
		t.Fatalf("collapse click: %v (texts %v)", err, tr.Texts())
	}
	pump(tr, 4)
	if !app.sidebarCollapsed {
		t.Fatalf("the chevron never folded the sidebar")
	}
	if tr.HasText("CHANGES") || tr.HasText("Select all") {
		t.Errorf("the list column survived the fold: %v", tr.Texts())
	}
	if ex, ok := tr.Find("Expand sidebar"); !ok {
		t.Errorf("the status bar's restore chevron missing: %v", tr.Texts())
	} else {
		// v4: the status readout is a card.
		statusRect, _ := tr.Find("status card")
		if ex.Y < statusRect.Y-0.5 || ex.Y+ex.H > statusRect.Y+statusRect.H+0.5 {
			t.Errorf("the restore chevron is not on the status card (y %.1f..%.1f of %.1f..%.1f)",
				ex.Y, ex.Y+ex.H, statusRect.Y, statusRect.Y+statusRect.H)
		}
	}

	// Path 1: the status bar's chevron restores.
	if err := tr.Click("Expand sidebar"); err != nil {
		t.Fatalf("restore click: %v", err)
	}
	pump(tr, 4)
	if app.sidebarCollapsed {
		t.Fatalf("the status bar's chevron never restored")
	}
	if !tr.HasText("CHANGES") {
		t.Errorf("the restored column lost its header: %v", tr.Texts())
	}
	wt.mu.Lock()
	kept := wt.sidebarW
	wt.mu.Unlock()
	if kept != sideW || sideW <= 0 {
		t.Errorf("the fold moved the split: %v → %v", sideW, kept)
	}

	// Any rail press restores the fold and switches view.
	if err := tr.Click("Collapse sidebar"); err != nil {
		t.Fatalf("collapse click: %v", err)
	}
	pump(tr, 4)
	sz := sizes()
	i := slices.IndexFunc(railViews[:], func(rv railView) bool { return rv.kind == viewHistory })
	if i < 0 {
		t.Fatalf("viewHistory is not on the rail")
	}
	tr.ClickAt(ui.Point{X: sz.Rail / 2, Y: sz.Strip + sz.RailPad + sz.RailBtn/2 + float32(i)*(sz.RailBtn+sz.RailGap)})
	pump(tr, 4)
	if app.sidebarCollapsed {
		t.Errorf("the rail press never restored the fold")
	}
	if wt.viewSel != viewHistory {
		t.Errorf("the rail press never switched: %v", wt.viewSel)
	}

	// The snapshot carries the fold.
	app.sidebarCollapsed = true
	snap := app.sessionSnapshot()
	if !snap.SideCollapsed {
		t.Errorf("the snapshot lost the fold")
	}
	app.sidebarCollapsed = false
}

// TestTermHeadPin pins the terminal head's 24px anatomy.
func TestTermHeadPin(t *testing.T) {
	if _, err := exec.LookPath("bash"); err != nil {
		t.Skip("no shell on this machine")
	}
	dir := newTestRepo(t)
	resetAppState()
	if err := app.openRepo(dir); err != nil {
		t.Fatalf("open: %v", err)
	}
	sz := sizes()
	app.termOpen = true
	tr := ui.NewTester(app.view, float32(1000), float32(720))
	pump(tr, 6)
	img := tr.Image()
	// The merged single-pane head band sits under the chrome split and
	// above the status bar.
	termCard, ok := tr.Find("Terminal card")
	if !ok {
		t.Fatalf("the terminal card missing: %v", tr.Texts())
	}
	headTop := termCard.Y + sz.HairlineW
	headMid := headTop + sz.HeadBtn/2
	lr, ok := tr.Find("Terminal dir")
	if !ok {
		t.Fatalf("the head label never showed: %v", tr.Texts())
	}
	if d := lr.Y + lr.H/2 - headMid; d < -1 || d > 1 {
		t.Errorf("the head label centers at %v, want the %vpx band's %v", lr.Y+lr.H/2, sz.HeadBtn, headMid)
	}
	for _, name := range []string{"Maximize panel", "Close terminal panel"} {
		r, ok := tr.Find(name)
		if !ok {
			t.Fatalf("%s is missing from the head", name)
		}
		if d := r.Y + r.H/2 - headMid; d < -1 || d > 1 {
			t.Errorf("%s centers at %v, want the head's %v", name, r.Y+r.H/2, headMid)
		}
		if r.H != sz.HeadBtn {
			t.Errorf("%s hit = %v, want the %vpx ghost", name, r.H, sz.HeadBtn)
		}
	}
	// The retired placeholder dot paints no success-voice pixel.
	dots := 0
	for y := int(headTop); y < int(headTop+sz.HeadBtn); y++ {
		for x := 0; x < img.Bounds().Dx(); x++ {
			c := img.RGBAAt(x, y)
			if absII(int(c.R), 0x69) <= 24 && absII(int(c.G), 0xba) <= 24 && absII(int(c.B), 0x86) <= 24 {
				dots++
			}
		}
	}
	if dots > 0 {
		t.Errorf("the head still paints %d session-dot pixels", dots)
	}
}
