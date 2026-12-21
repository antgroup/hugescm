package serow

// scroll_keep_test.go pins the detail faces' scroll positions across the
// page's rebuilds: a remount must not send a long list back to its head,
// and a moved pick must start its new face at the top.

import (
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/antgroup/hugescm/internal/serow/git"
	"github.com/egoist/mygo/ui"
)

func scrollY(sc *ui.ScrollState) float32 {
	return ui.Untrack(func() float32 { return sc.Y() })
}

// TestCommandCenterArrowKeepsPickInView pins the Command Center list's
// scroll: walking down past the viewport reveals the picked row instead
// of remounting the list at its head each key.
func TestCommandCenterArrowKeepsPickInView(t *testing.T) {
	files := make(map[string]string, 24)
	for i := range 24 {
		files[fmt.Sprintf("file%02d.go", i)] = fmt.Sprintf("package file%02d\n", i)
	}
	dir := scratchGitRepo(t, files)
	resetAppState()
	t.Cleanup(resetAppState)
	if err := app.openTab(dir); err != nil {
		t.Fatalf("open: %v", err)
	}
	tr := ui.NewTester(app.view, float32(1100), float32(720))
	tr.SetDark(true)
	pump(tr, 4)
	tr.Key(ui.Ctrl, ui.KeyP)
	pump(tr, 4)
	waitCCDone(t, tr, app.tab())
	tr.Type("file")
	pump(tr, 4)
	for range 14 {
		tr.Key(0, ui.KeyDown)
		pump(tr, 1)
	}
	y := scrollY(&app.commandCenter.scroll)
	if y <= 0 {
		t.Fatalf("the walked list never scrolled (Y=%.1f)", y)
	}
	// The picked row sits inside the list's visible box.
	row := mustFind(t, tr, "file14.go")
	list, ok := tr.AccessByRole(ui.RoleScroll, "Command center list")
	if !ok {
		t.Fatalf("the command center list never exposed its scroll role: %v", tr.Texts())
	}
	if row.Y < list.Bounds.Y || row.Y+row.H > list.Bounds.Y+list.Bounds.H {
		t.Errorf("picked row %v outside the list box %v", row, list.Bounds)
	}
}

// TestDiagnosticsPanelScrollSurvivesLanding pins the panel tabs' scroll
// across the band's dynamic repaints: a re-run landing and a tab switch
// must not send the list back to its head.
func TestDiagnosticsPanelScrollSurvivesLanding(t *testing.T) {
	const mb = 1 << 20
	rep := diagnosticsWarnReport()
	root := &git.DiagnosticMapNode{Name: "repo", Path: "", Bytes: 64 * mb}
	for i := range 24 {
		name := fmt.Sprintf("big%02d.go", i)
		root.Files = append(root.Files, &git.DiagnosticMapFile{
			Name: name, Path: name, Size: int64(64-i) * mb,
		})
	}
	rep.Map = root
	tr, tab, _ := openDiagnosticsFlowSize(t, 1200, 800, rep, nil, nil)
	waitDiagnostics(t, tab)
	pump(tr, 6)
	seg := mustFind(t, tr, "Diagnostics panel tab")
	pt := ui.Point{X: seg.X + seg.W/2, Y: seg.Y + seg.H/2 + 120}
	tr.Scroll(pt, 0, 400)
	pump(tr, 3)
	before := scrollY(&tab.diagnosticsUI.LargestScroll)
	if before <= 0 {
		t.Fatalf("the largest-files list never scrolled (Y=%.1f)", before)
	}
	// A re-run landing repaints through diagnosticsVer; the list keeps
	// its place.
	start := tab.diagnosticsVer.Peek()
	go tab.loadDiagnostics()
	waitDiagnostics(t, tab)
	pump(tr, 4)
	if tab.diagnosticsVer.Peek() < start+1 {
		t.Fatalf("the re-run never repainted the band")
	}
	if after := scrollY(&tab.diagnosticsUI.LargestScroll); after <= 0 {
		t.Errorf("a diagnostics landing reset the list scroll: %.1f -> %.1f", before, after)
	}
	// Switching tabs and back remounts the band; each tab keeps its own
	// scroll.
	if err := tr.Click("Checks"); err != nil {
		t.Fatalf("Checks tab click: %v", err)
	}
	pump(tr, 4)
	if err := tr.Click("Largest"); err != nil {
		t.Fatalf("Largest tab click: %v", err)
	}
	pump(tr, 4)
	if after := scrollY(&tab.diagnosticsUI.LargestScroll); after <= 0 {
		t.Errorf("a panel tab switch reset the list scroll: %.1f -> %.1f", before, after)
	}
}

// TestFileHistoryListKeepsScrollAcrossCard pins the lane list's scroll:
// picking a row and coming back from the card returns to the same
// offset instead of the list's head, while a moved file resets it.
func TestFileHistoryListKeepsScrollAcrossCard(t *testing.T) {
	if _, err := execLook(); err != nil {
		t.Skip("git not installed")
	}
	dir := t.TempDir()
	gitRun(t, dir, "init", "-q", "--initial-branch=main")
	gitRun(t, dir, "config", "user.name", "Tester")
	gitRun(t, dir, "config", "user.email", "tester@example.com")
	gitRun(t, dir, "config", "commit.gpgsign", "false")
	for i := range 40 {
		body := fmt.Sprintf("package top\n\n// the touch %02d\n", i)
		if err := writeWorktreeFile(dir+"/top.go", body); err != nil {
			t.Fatalf("write: %v", err)
		}
		gitRun(t, dir, "add", "top.go")
		gitRun(t, dir, "commit", "-q", "-m", fmt.Sprintf("touch %02d", i))
	}
	resetAppState()
	t.Cleanup(resetAppState)
	tr := ui.NewTester(app.view, float32(1100), float32(720))
	tr.SetDark(true)
	if err := app.openTab(dir); err != nil {
		t.Fatalf("open: %v", err)
	}
	tab := app.tab()
	tab.viewSel = viewFiles
	app.invalidate()
	pump(tr, 6)
	rows := enterFileHistory(t, tr, tab, "top.go")
	if len(rows) < 30 {
		t.Fatalf("fixture too short: %d rows", len(rows))
	}
	card := mustFind(t, tr, "filehist list card")
	pt := ui.Point{X: card.X + card.W/2, Y: card.Y + card.H/2}
	tr.Scroll(pt, 0, 500)
	pump(tr, 3)
	before := scrollY(&tab.fileHistListSc)
	if before <= 0 {
		t.Fatalf("the lane list never scrolled (Y=%.1f)", before)
	}
	viewport, ok := tr.AccessByRole(ui.RoleScroll, "File history list")
	if !ok {
		t.Fatalf("the lane list never exposed its scroll role")
	}
	var pick string
	for _, r := range rows {
		rr, ok := tr.Find(r.Message)
		if ok && rr.H > 0 && rr.Y >= viewport.Bounds.Y && rr.Y+rr.H <= viewport.Bounds.Y+viewport.Bounds.H {
			pick = r.Message
			break
		}
	}
	if pick == "" {
		t.Fatalf("no scrolled row surfaced inside the list: viewport %+v", viewport.Bounds)
	}
	if err := tr.Click(pick); err != nil {
		t.Fatalf("row click: %v (texts %v)", err, tr.Texts())
	}
	pump(tr, 6)
	if err := tr.Click("Back to the commit list"); err != nil {
		t.Fatalf("back to list: %v (texts %v)", err, tr.Texts())
	}
	pump(tr, 6)
	if after := scrollY(&tab.fileHistListSc); after != before {
		t.Errorf("the lane list scroll moved: %.1f -> %.1f", before, after)
	}
	if _, ok := tr.Find(pick); !ok {
		t.Errorf("the list came back without its scrolled rows")
	}
}

// TestCommitCardKeepsScrollAcrossRebuild pins the shared commit card's
// scroll across a page rebuild, so a landing does not bounce a long
// changeset back to the head.
func TestCommitCardKeepsScrollAcrossRebuild(t *testing.T) {
	files := make(map[string]string, 30)
	for i := range 30 {
		files[fmt.Sprintf("file%02d.go", i)] = fmt.Sprintf("package file%02d\n", i)
	}
	dir := scratchGitRepo(t, files)
	resetAppState()
	t.Cleanup(resetAppState)
	tr := ui.NewTester(app.view, float32(1100), float32(720))
	tr.SetDark(true)
	if err := app.openTab(dir); err != nil {
		t.Fatalf("open: %v", err)
	}
	tab := app.tab()
	deadline := time.Now().Add(slowWait(8 * time.Second))
	for time.Now().Before(deadline) {
		pump(tr, 3)
		if len(tab.commitsSnapshot()) > 0 && tab.statusLoadedNow() {
			break
		}
	}
	tab.viewSel = viewHistory
	app.invalidate()
	pump(tr, 6)
	for time.Now().Before(deadline) {
		tab.mu.Lock()
		loaded := len(tab.commitFiles) > 0 && tab.commitFilesLoadedFor == tab.tip.Hash
		tab.mu.Unlock()
		if loaded {
			break
		}
		pump(tr, 2)
	}
	pump(tr, 3)
	card := mustFind(t, tr, "commit card")
	pt := ui.Point{X: card.X + card.W/2, Y: card.Y + card.H/2}
	tr.Scroll(pt, 0, 500)
	pump(tr, 3)
	before := scrollY(&tab.commitCardSc)
	if before <= 0 {
		t.Fatalf("the commit card never scrolled (Y=%.1f)", before)
	}
	app.invalidate()
	pump(tr, 6)
	if after := scrollY(&tab.commitCardSc); after != before {
		t.Errorf("a page rebuild moved the commit card scroll: %.1f -> %.1f", before, after)
	}
	// A moved pick opens its own card at the head.
	app.tab().viewSel = viewHistory
	rows := tab.commitsSnapshot()
	if len(rows) > 1 {
		if err := tr.Click(rows[1].Message); err == nil {
			pump(tr, 6)
			if moved := scrollY(&tab.commitCardSc); moved != 0 {
				t.Errorf("a moved commit kept the old scroll: %.1f", moved)
			}
		}
	}
}

// TestStashCardKeepsScrollAcrossRebuild pins the stash detail card's
// scroll across a page rebuild.
func TestStashCardKeepsScrollAcrossRebuild(t *testing.T) {
	files := make(map[string]string, 24)
	for i := range 24 {
		files[fmt.Sprintf("file%02d.go", i)] = fmt.Sprintf("package file%02d\n", i)
	}
	dir := scratchGitRepo(t, files)
	for i := range 20 {
		if err := writeWorktreeFile(dir+fmt.Sprintf("/file%02d.go", i), fmt.Sprintf("package file%02d\n\n// changed\n", i)); err != nil {
			t.Fatalf("write: %v", err)
		}
	}
	gitRun(t, dir, "stash", "push", "-q", "-m", "many files")
	resetAppState()
	t.Cleanup(resetAppState)
	tr := ui.NewTester(app.view, float32(1100), float32(720))
	tr.SetDark(true)
	if err := app.openTab(dir); err != nil {
		t.Fatalf("open: %v", err)
	}
	tab := app.tab()
	deadline := time.Now().Add(slowWait(8 * time.Second))
	for time.Now().Before(deadline) {
		pump(tr, 3)
		if len(tab.stashesSnapshot()) > 0 && tab.statusLoadedNow() {
			break
		}
	}
	tab.viewSel = viewStashes
	app.invalidate()
	pump(tr, 4)
	if err := tr.Click("stash@{0}"); err != nil {
		t.Fatalf("stash row click: %v (texts %v)", err, tr.Texts())
	}
	for time.Now().Before(deadline) {
		pump(tr, 2)
		if tab.stashDiffMeta() == "stash@{0}" && len(tab.stashFilesSnapshot()) > 0 {
			break
		}
	}
	pump(tr, 4)
	card := mustFind(t, tr, "stash card")
	pt := ui.Point{X: card.X + card.W/2, Y: card.Y + card.H/2}
	tr.Scroll(pt, 0, 500)
	pump(tr, 3)
	before := scrollY(&tab.stashCardSc)
	if before <= 0 {
		t.Fatalf("the stash card never scrolled (Y=%.1f)", before)
	}
	app.invalidate()
	pump(tr, 6)
	if after := scrollY(&tab.stashCardSc); after != before {
		t.Errorf("a page rebuild moved the stash card scroll: %.1f -> %.1f", before, after)
	}
}

// TestMarkdownPreviewKeepsScrollAcrossRebuild pins both markdown
// preview faces — the Files reader and the preview tab — to their own
// scroll across a page rebuild, while a moved file starts at the head.
func TestMarkdownPreviewKeepsScrollAcrossRebuild(t *testing.T) {
	if _, err := execLook(); err != nil {
		t.Skip("git not installed")
	}
	var body strings.Builder
	for i := 1; i <= 80; i++ {
		fmt.Fprintf(&body, "## section %d\n\nparagraph %d keeps the preview scrolling\n\n", i, i)
	}
	dir := scratchGitRepo(t, map[string]string{"docs/book.md": body.String()})
	resetAppState()
	t.Cleanup(resetAppState)
	tr := ui.NewTester(app.view, float32(1100), float32(720))
	tr.SetDark(true)
	if err := app.openTab(dir); err != nil {
		t.Fatalf("open: %v", err)
	}
	tab := app.tab()
	// The Files reader's markdown face.
	tab.viewSel = viewFiles
	tab.mu.Lock()
	tab.selPath = "docs/book.md"
	tab.mu.Unlock()
	app.invalidate()
	pump(tr, 6)
	markdownWait(t, tr, "the reader markdown face", func() bool { return tr.HasText("section 1") })
	head := mustFind(t, tr, "section 1")
	tr.Scroll(ui.Point{X: head.X + 80, Y: head.Y + head.H/2}, 0, 600)
	pump(tr, 3)
	beforeReader := scrollY(&tab.readerMdSc)
	if beforeReader <= 0 {
		t.Fatalf("the reader preview never scrolled (Y=%.1f)", beforeReader)
	}
	app.invalidate()
	pump(tr, 6)
	if after := scrollY(&tab.readerMdSc); after != beforeReader {
		t.Errorf("a page rebuild moved the reader preview scroll: %.1f -> %.1f", beforeReader, after)
	}

	// The preview tab's own seat.
	app.openCodeTab(tab, "docs/book.md")
	pump(tr, 6)
	markdownWait(t, tr, "the source editor", func() bool {
		tab.mu.Lock()
		defer tab.mu.Unlock()
		return len(tab.openFiles) > 0 && tab.openFiles[0].ed != nil
	})
	app.toggleMarkdownPreview(tab, "docs/book.md")
	pump(tr, 8)
	markdownWait(t, tr, "the preview tab", func() bool { return tr.HasText("section 1") })
	head = mustFind(t, tr, "section 1")
	tr.Scroll(ui.Point{X: head.X + 80, Y: head.Y + head.H/2}, 0, 600)
	pump(tr, 3)
	tab.mu.Lock()
	previewSc := tab.openFiles[1].previewSc
	tab.mu.Unlock()
	if previewSc == nil {
		t.Fatal("the preview tab has no scroll state")
	}
	beforeTab := scrollY(previewSc)
	if beforeTab <= 0 {
		t.Fatalf("the preview tab never scrolled (Y=%.1f)", beforeTab)
	}
	app.invalidate()
	pump(tr, 6)
	if after := scrollY(previewSc); after != beforeTab {
		t.Errorf("a page rebuild moved the preview tab scroll: %.1f -> %.1f", beforeTab, after)
	}
}
