package serow

// blame_test.go covers the reader's full-file line blame column.

import (
	"context"
	"errors"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/editor"

	"github.com/antgroup/hugescm/internal/serow/files"
	"github.com/antgroup/hugescm/internal/serow/git"
)

// TestBlameColumnFields pins the terminal-style annotation fields:
// short hash, author and date, with uncommitted lines marked clearly.
func TestBlameColumnFields(t *testing.T) {
	when := time.Date(2025, 12, 19, 10, 0, 0, 0, time.UTC)
	bl := git.BlameLine{Author: "Ada", When: when, Hash: "abcdef0123456789", Summary: "fix"}
	if got := blameFieldHash(bl); got != "abcdef0" {
		t.Fatalf("hash = %q", got)
	}
	if got := blameAuthorName(bl); got != "Ada" {
		t.Fatalf("author = %q", got)
	}
	if got := blameFieldDate(bl); got != "2025-12-19" {
		t.Fatalf("date = %q", got)
	}
	un := git.BlameLine{Uncommitted: true}
	if blameFieldHash(un) != "0000000" || blameAuthorName(un) != "Uncommitted" || blameFieldDate(un) != "" {
		t.Fatalf("uncommitted fields = %q %q %q", blameFieldHash(un), blameAuthorName(un), blameFieldDate(un))
	}
	if blameFieldHash(git.BlameLine{}) != "0000000" {
		t.Fatalf("empty hash = %q", blameFieldHash(git.BlameLine{}))
	}
	// Control characters never leak into the annotation.
	name := blameAuthorName(git.BlameLine{Author: "A\nB", Hash: "abcdef0", When: when})
	if strings.ContainsAny(name, "\n\t") {
		t.Fatalf("author kept control characters: %q", name)
	}
}

// TestBlameAnnotationOnCodeTab opens a committed file, turns blame on and
// checks the whole file gets one aligned annotation column.
func TestBlameAnnotationOnCodeTab(t *testing.T) {
	resetAppState()
	dir := scratchGitRepo(t, map[string]string{"hello.txt": "one\ntwo\nthree\n"})
	if err := app.openTab(dir); err != nil {
		t.Fatalf("open: %v", err)
	}
	tr := ui.NewTester(app.view, float32(1100), float32(720))
	pump(tr, 8)
	wt := app.tab()
	wt.viewSel = viewFiles
	app.invalidate()
	app.openCodeTab(wt, "hello.txt")
	pump(tr, 8)
	ft := wt.activeFileTab()
	if ft == nil || ft.ed == nil {
		t.Fatalf("editor missing: %+v", ft)
	}
	before0, ok := ft.ed.Rect(0)
	if !ok {
		t.Fatal("the editor has no caret rect before blame")
	}
	before1, ok := ft.ed.Rect(4) // start of line 2
	if !ok {
		t.Fatal("line 2 has no caret rect before blame")
	}
	// The status chip is the user's entry to the annotation.
	if err := tr.Click("Blame"); err != nil {
		t.Fatalf("blame chip: %v (texts %v)", err, tr.Texts())
	}
	pump(tr, 14)
	pumpUntil(t, tr, func() bool {
		wt.mu.Lock()
		defer wt.mu.Unlock()
		return wt.blameLoaded && len(wt.blameLines) == 3
	}, "blame to land")

	wt.mu.Lock()
	lines, loaded, on := append([]git.BlameLine(nil), wt.blameLines...), wt.blameLoaded, wt.blameOn
	wt.mu.Unlock()
	if !on || !loaded || len(lines) != 3 {
		t.Fatalf("blame never landed: on=%v loaded=%v lines=%+v", on, loaded, lines)
	}
	for i, bl := range lines {
		if bl.Uncommitted || bl.Hash == "" || !strings.Contains(bl.Author, "Tester") {
			t.Fatalf("line %d blame = %+v", i, bl)
		}
	}
	// Every line starts with the same annotation column, shifting code right.
	on0, ok0 := ft.ed.Rect(0)
	on1, ok1 := ft.ed.Rect(4)
	if !ok0 || !ok1 || on0.X <= before0.X || on1.X <= before1.X || on0.X != on1.X {
		t.Fatalf("blame column not aligned at line starts: before=%v,%v after=%v,%v ok=%v,%v", before0, before1, on0, on1, ok0, ok1)
	}
	// The chip's second click turns the annotation back off.
	if err := tr.Click("Blame"); err != nil {
		t.Fatalf("blame chip off: %v", err)
	}
	pump(tr, 14)
	if wt.blameOnNow() {
		t.Fatal("blame stayed on after the second click")
	}
	if off0, ok := ft.ed.Rect(0); ok && off0.X != before0.X {
		t.Fatalf("blame inlay stayed after toggling off: before=%v after=%v", before0, off0)
	}
}

// TestBlameCanSurvivesDroppedDoc keeps the annotation steady across a
// status refresh: loadStatus drops the reader doc, but the editor that
// already stands for the same key still carries blame.
func TestBlameCanSurvivesDroppedDoc(t *testing.T) {
	const head, path = "abc123", "hello.txt"
	key := files.Key(head, path)
	ft := &fileTab{kind: fileCode, path: path, ed: &editor.State{}, edKey: key}
	if !codeBlameCan(nil, ft, head, path) {
		t.Error("a built code editor lost the annotation with its dropped doc")
	}
	if codeBlameCan(nil, ft, head, "other.txt") {
		t.Error("an editor for one file claimed another")
	}
	if codeBlameCan(nil, &fileTab{kind: fileCode, path: path, edKey: key}, head, path) {
		t.Error("a face with no editor claimed blame")
	}
	// The Files fallback answers the same way for its own seat.
	wt := &workspaceTab{}
	wt.readerEditor, wt.readerListKey = &editor.State{}, files.Key(head, path)
	if !readerBlameCan(wt, nil, head, path) {
		t.Error("the reader seat lost the annotation with its dropped doc")
	}
	if readerBlameCan(wt, nil, head, "other.txt") {
		t.Error("the reader seat claimed another file")
	}
}

// TestBlameSessionRoundTrip keeps the toggle in the tab record.
func TestBlameSessionRoundTrip(t *testing.T) {
	resetAppState()
	dir := scratchGitRepo(t, map[string]string{"hello.txt": "one\n"})
	if err := app.openTab(dir); err != nil {
		t.Fatalf("open: %v", err)
	}
	tr := ui.NewTester(app.view, float32(900), float32(640))
	pump(tr, 6)
	wt := app.tab()
	app.toggleBlame(wt)

	snap := app.sessionSnapshot()
	if len(snap.Tabs) != 1 || !snap.Tabs[0].Blame {
		t.Fatalf("session record lost blame: %+v", snap.Tabs)
	}
}

// TestBlameCanWhileHeadProbes pins the refresh window: the head is
// transiently empty, but the built editor for the same path still can.
func TestBlameCanWhileHeadProbes(t *testing.T) {
	key := files.Key("abc", "src/a.go")
	ft := &fileTab{kind: fileCode, path: "src/a.go", ed: &editor.State{Buffer: editor.NewBuffer("x\n")}, edKey: key}
	if !codeBlameCan(nil, ft, "", "src/a.go") {
		t.Error("the built editor lost blame while the head was re-probed")
	}
	if codeBlameCan(nil, ft, "", "src/b.go") {
		t.Error("the built editor claimed another path")
	}
}

// TestRefreshKeepsEditorAndBlame checks a refresh no longer blanks the
// editor or drops the landed inlay while the head probe is in flight.
func TestRefreshKeepsEditorAndBlame(t *testing.T) {
	resetAppState()
	dir := scratchGitRepo(t, map[string]string{"hello.txt": "one\ntwo\nthree\n"})
	if err := app.openTab(dir); err != nil {
		t.Fatalf("open: %v", err)
	}
	tr := ui.NewTester(app.view, float32(1100), float32(720))
	pump(tr, 8)
	wt := app.tab()
	wt.viewSel = viewFiles
	app.invalidate()
	app.openCodeTab(wt, "hello.txt")
	pump(tr, 12)
	app.toggleBlame(wt)
	pumpUntil(t, tr, func() bool {
		wt.mu.Lock()
		defer wt.mu.Unlock()
		return wt.blameLoaded && len(wt.blameLines) == 3
	}, "blame to land")

	if err := tr.Click("Refresh"); err != nil {
		t.Fatalf("refresh: %v", err)
	}
	tr.Frame() // the head is deliberately empty on this frame
	if !tr.HasText("Code editor") {
		t.Fatalf("the refresh blanked the editor to a skeleton: %v", tr.Texts())
	}
	wt.mu.Lock()
	ed := wt.activeFileTab()
	if ed == nil || ed.ed == nil || ed.ed.Buffer.String() != "one\ntwo\nthree\n" {
		t.Fatalf("the refresh dropped the editor buffer: %+v", ed)
	}
	wt.mu.Unlock()
	wt.mu.Lock()
	lines, loaded := append([]git.BlameLine(nil), wt.blameLines...), wt.blameLoaded
	wt.mu.Unlock()
	if !loaded || len(lines) != 3 {
		t.Fatalf("the refresh dropped blame: loaded=%v lines=%d", loaded, len(lines))
	}
	pump(tr, 8)
	wt.mu.Lock()
	lines, loaded = append([]git.BlameLine(nil), wt.blameLines...), wt.blameLoaded
	wt.mu.Unlock()
	if !loaded || len(lines) != 3 {
		t.Fatalf("the annotation never came back: loaded=%v lines=%d", loaded, len(lines))
	}
}

// flakyBlameBackend fails the first blame read and then answers for real.
type flakyBlameBackend struct {
	git.RepoBackend
	mu    sync.Mutex
	calls int
}

func (b *flakyBlameBackend) BlameFile(ctx context.Context, path string, text []byte) ([]git.BlameLine, error) {
	b.mu.Lock()
	b.calls++
	n := b.calls
	b.mu.Unlock()
	if n == 1 {
		return nil, errors.New("transient blame failure")
	}
	return b.RepoBackend.BlameFile(ctx, path, text)
}

// TestBlameRetriesAfterFailure pins the cooldown: a failed read is not
// cached as an empty annotation and the next attempt can land.
func TestBlameRetriesAfterFailure(t *testing.T) {
	old := blameRetry
	blameRetry = 20 * time.Millisecond
	t.Cleanup(func() { blameRetry = old })

	resetAppState()
	dir := scratchGitRepo(t, map[string]string{"hello.txt": "one\ntwo\nthree\n"})
	if err := app.openTab(dir); err != nil {
		t.Fatalf("open: %v", err)
	}
	tr := ui.NewTester(app.view, float32(1100), float32(720))
	pump(tr, 8)
	wt := app.tab()
	wt.viewSel = viewFiles
	app.invalidate()
	app.openCodeTab(wt, "hello.txt")
	pump(tr, 12)
	flaky := &flakyBlameBackend{RepoBackend: wt.backend}
	wt.mu.Lock()
	wt.backend = flaky
	wt.mu.Unlock()
	app.invalidate()
	app.toggleBlame(wt)
	pumpUntil(t, tr, func() bool {
		flaky.mu.Lock()
		defer flaky.mu.Unlock()
		return flaky.calls >= 2
	}, "blame to retry")
	pumpUntil(t, tr, func() bool {
		wt.mu.Lock()
		defer wt.mu.Unlock()
		return wt.blameLoaded && len(wt.blameLines) == 3
	}, "blame retry to land")
}

// TestBlameLabelsAllLines pins the full-file column: moving the caret
// leaves every line's annotation in place, with one uniform column.
func TestBlameLabelsAllLines(t *testing.T) {
	resetAppState()
	dir := scratchGitRepo(t, map[string]string{"hello.txt": "one\ntwo\nthree\n"})
	if err := app.openTab(dir); err != nil {
		t.Fatalf("open: %v", err)
	}
	tr := ui.NewTester(app.view, float32(1100), float32(720))
	pump(tr, 8)
	wt := app.tab()
	wt.viewSel = viewFiles
	app.invalidate()
	app.openCodeTab(wt, "hello.txt")
	pump(tr, 12)
	app.toggleBlame(wt)
	pumpUntil(t, tr, func() bool {
		wt.mu.Lock()
		defer wt.mu.Unlock()
		return wt.blameLoaded && len(wt.blameLines) == 3
	}, "full blame to land")
	ft := wt.activeFileTab()
	if ft == nil || ft.ed == nil {
		t.Fatalf("editor missing: %+v", ft)
	}
	r0, ok0 := ft.ed.Rect(0)
	r2, ok2 := ft.ed.Rect(8) // start of line 3
	ft.ed.GoTo(editor.Pos{Line: 2, Col: 1})
	pump(tr, 6)
	r0b, _ := ft.ed.Rect(0)
	r2b, _ := ft.ed.Rect(8)
	if !ok0 || !ok2 || r0.X != r2.X || r0b.X != r0.X || r2b.X != r2.X {
		t.Fatalf("caret move changed the annotation column: 0=%v 2=%v after=%v,%v", r0, r2, r0b, r2b)
	}
}

// TestBlameUpdatesAfterEdit re-reads the whole file after a buffer edit:
// the changed line turns Uncommitted while untouched lines keep commits.
func TestBlameUpdatesAfterEdit(t *testing.T) {
	resetAppState()
	dir := scratchGitRepo(t, map[string]string{"hello.txt": "one\ntwo\nthree\n"})
	if err := app.openTab(dir); err != nil {
		t.Fatalf("open: %v", err)
	}
	tr := ui.NewTester(app.view, float32(1100), float32(720))
	pump(tr, 8)
	wt := app.tab()
	wt.viewSel = viewFiles
	app.invalidate()
	app.openCodeTab(wt, "hello.txt")
	pump(tr, 12)
	app.toggleBlame(wt)
	pumpUntil(t, tr, func() bool {
		wt.mu.Lock()
		defer wt.mu.Unlock()
		return wt.blameLoaded && len(wt.blameLines) == 3
	}, "initial blame to land")
	ft := wt.activeFileTab()
	if ft == nil || ft.ed == nil {
		t.Fatalf("editor missing: %+v", ft)
	}
	ft.ed.Buffer.Set("ONE\ntwo\nthree\n")
	pump(tr, 4) // the dirty-mark transition's own rebuild lands
	ver := app.ver.Peek()
	pumpUntil(t, tr, func() bool {
		wt.mu.Lock()
		defer wt.mu.Unlock()
		return wt.blameLoaded && wt.blameVer == ft.ed.Buffer.Version() &&
			len(wt.blameLines) == 3 && wt.blameLines[0].Uncommitted &&
			!wt.blameLines[1].Uncommitted && wt.blameLines[1].Hash != ""
	}, "edited blame to land")
	pump(tr, 3)
	if got := app.ver.Peek(); got != ver {
		t.Fatalf("a blame landing rebuilt the page (ver %d -> %d)", ver, got)
	}
}

// TestBlameOffFromPreviewFace keeps the way back off available on a
// face that cannot show the annotation.
func TestBlameOffFromPreviewFace(t *testing.T) {
	resetAppState()
	dir := scratchGitRepo(t, map[string]string{"book.md": "# Title\n\nBody\n"})
	if err := app.openTab(dir); err != nil {
		t.Fatalf("open: %v", err)
	}
	tr := ui.NewTester(app.view, float32(1100), float32(720))
	pump(tr, 8)
	wt := app.tab()
	wt.viewSel = viewFiles
	app.invalidate()
	app.openCodeTab(wt, "book.md")
	pump(tr, 10)
	app.toggleBlame(wt)
	pump(tr, 4)
	app.toggleMarkdownPreview(wt, "book.md")
	pump(tr, 8)
	if ft := wt.activeFileTab(); ft == nil || ft.kind != filePreview {
		t.Fatalf("the preview did not open: %+v", ft)
	}
	if !tr.HasText("Blame") {
		t.Fatalf("the on toggle vanished on the preview face: %v", tr.Texts())
	}
	if err := tr.Click("Blame"); err != nil {
		t.Fatalf("blame off from preview: %v", err)
	}
	pump(tr, 8)
	if wt.blameOnNow() {
		t.Fatal("blame stayed on after toggling off from the preview face")
	}
}
