package serow

// simple_test.go covers the editor form: repository files keep the
// backed editor, files outside any repository get the simple face.

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/antgroup/hugescm/internal/serow/chrome"
	"github.com/antgroup/hugescm/internal/serow/git"
	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
)

// simpleFixture writes one file outside any repository and boots the
// editor form on it.
func simpleFixture(t *testing.T, body string) (*ui.Tester, *workspaceTab, *fileTab, string) {
	t.Helper()
	dir := t.TempDir()
	if root := findRepoRoot(dir); root != "" {
		t.Skipf("the temp dir sits inside a repository: %s", root)
	}
	path := filepath.Join(dir, "note.txt")
	if err := os.WriteFile(path, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
	resetAppState()
	t.Cleanup(resetAppState)
	app.surface = surfaceEditor
	app.invalidate()
	if err := app.boot(bootPlan{form: surfaceEditor, path: path}); err != nil {
		t.Fatalf("boot: %v", err)
	}
	tab := app.tab()
	if tab == nil || tab.backend != nil || tab.root != "" {
		t.Fatalf("the simple boot kept a repository: %+v", tab)
	}
	ft := tab.activeFileTab()
	if ft == nil || !ft.simple {
		t.Fatalf("the simple tab never opened: %+v", ft)
	}
	tr := ui.NewTester(app.view, float32(1000), float32(760))
	pump(tr, 8)
	if ft.ed == nil {
		t.Fatalf("the simple editor never built: %q", ft.simpleErr)
	}
	if ft.ed.ReadOnly {
		t.Fatal("the simple editor is read-only")
	}
	return tr, tab, ft, path
}

// TestEditorSurfaceLeavesNoUntrackedReads pins that the editor form's
// tab band reads the window's title bar and size in bindings. A read
// left in the component body lands once as the view is made: it logs on
// the real machine and never follows a resize.
func TestEditorSurfaceLeavesNoUntrackedReads(t *testing.T) {
	tr, _, _, _ := simpleFixture(t, "one\ntwo\n")
	if u := tr.Untracked(); len(u) > 0 {
		t.Fatalf("the editor form reads signals outside a binding: %v", u)
	}
}

// TestSimpleEditorSaves drives typing and the save chord on a file
// outside any repository.
func TestSimpleEditorSaves(t *testing.T) {
	tr, tab, ft, path := simpleFixture(t, "one\ntwo\n")
	if got := ft.ed.Buffer.String(); !strings.Contains(got, "one") || !strings.Contains(got, "two") {
		t.Fatalf("the editor buffer lost the file: %q", got)
	}
	if _, ok := tr.Find("rail card"); ok {
		t.Error("the editor surface still paints the rail")
	}
	if _, ok := tr.Find("status card"); ok {
		t.Error("the editor surface still paints the status bar")
	}
	if !tr.HasText("note.txt") {
		t.Errorf("the file tab bar lost its chip: %v", tr.Texts())
	}
	if _, ok := tr.Find("Close note.txt"); !ok {
		t.Errorf("the file tab chip lost its close control: %v", tr.Texts())
	}

	tr.Press(ui.Point{X: 500, Y: 300}, 0)
	tr.Release(ui.Point{X: 500, Y: 300})
	pump(tr, 2)
	tr.Type("X")
	pump(tr, 3)
	if !ft.dirty() {
		t.Fatal("the keystroke never dirtied the simple tab")
	}

	tr.Key(ui.Cmd, ui.KeyS)
	deadline := time.Now().Add(slowWait(8 * time.Second))
	for time.Now().Before(deadline) {
		body, err := os.ReadFile(path)
		if err == nil && strings.Contains(string(body), "X") {
			break
		}
		pump(tr, 1)
		time.Sleep(20 * time.Millisecond)
	}
	body, err := os.ReadFile(path)
	if err != nil || !strings.Contains(string(body), "X") {
		t.Fatalf("the save chord never reached disk: %v %q", err, body)
	}
	for time.Now().Before(deadline) && ft.dirty() {
		pump(tr, 1)
		time.Sleep(10 * time.Millisecond)
	}
	if ft.dirty() {
		t.Fatal("the save left the simple tab dirty")
	}
	if ft.savedAt() != ft.ed.Buffer.Version() {
		t.Errorf("saved version = %d, buffer = %d", ft.savedAt(), ft.ed.Buffer.Version())
	}
	if tab.activeFileTab() != ft {
		t.Fatal("the save lost the tab's seat")
	}

	out := "../../bin/serow"
	if err := os.MkdirAll(out, 0o755); err != nil {
		t.Fatal(err)
	}
	for _, dark := range []bool{true, false} {
		tr.SetDark(dark)
		pump(tr, 4)
		name := "surface-editor-simple-light.png"
		if dark {
			name = "surface-editor-simple-dark.png"
		}
		writeShot(t, filepath.Join(out, name), tr)
	}

	// The single-face window keeps its breathing pad: the file card sits
	// 8px of floor in from the left, right and bottom window edges. The
	// top is the tab band's own floor — the card starts flush under it.
	sz := sizes()
	bandH := max(chrome.StripRowHeight(sz, 0), chrome.TabTrackH+8)
	card, ok := tr.Find("reader pane")
	if !ok {
		t.Fatal("the editor form lost its reader card")
	}
	winW, winH := float32(1000), float32(760)
	if card.X < sz.Pad {
		t.Errorf("the editor card starts at %.1f, inside the window pad %.1f", card.X, sz.Pad)
	}
	if gap := winW - (card.X + card.W); gap < sz.Pad {
		t.Errorf("the editor card keeps %.1f at the right edge, want the window pad %.1f", gap, sz.Pad)
	}
	if gap := winH - (card.Y + card.H); gap < sz.Pad {
		t.Errorf("the editor card keeps %.1f at the bottom edge, want the window pad %.1f", gap, sz.Pad)
	}
	top := bandH + sz.HairlineW // the plate border owns row 0
	if card.Y < top-0.5 || card.Y > top+0.5 {
		t.Errorf("the editor card starts at %.1f, want the tab band's floor %.1f (flush, no top pad)",
			card.Y, top)
	}
	img := tr.Image()
	tkl := tokens(false)
	for _, at := range [][2]int{
		{4, 380}, {995, 380}, {500, 756},
	} {
		if got := img.RGBAAt(at[0], at[1]); !pxIs(got, tkl.Floor) {
			t.Errorf("the editor's breathing pad at %v reads %v, want the floor %v", at, got, tkl.Floor)
		}
	}
	if got := img.RGBAAt(500, int(bandH+4)); !pxIs(got, tkl.Surface) {
		t.Errorf("the editor card at (500,%d) reads %v, want the window plane %v (top pad?)",
			int(bandH+4), got, tkl.Surface)
	}
	// The file tab is a rounded rectangle, not the terminal session's
	// stadium pill: the 6px arc leaves the chip face at this corner where
	// a 14px capsule would read the floor.
	if got := img.RGBAAt(12, 9); !pxIs(got, tkl.Surface) {
		t.Errorf("the editor tab's corner reads %v at (12,9), want the chip face %v (stadium pill?)",
			got, tkl.Surface)
	}

	// The tab strip clears the window controls' band.
	tr.SetTitleBar(ui.TitleBar{Height: 38, Left: 64})
	pump(tr, 4)
	if r, ok := tr.Find("note.txt"); !ok || r.X < 64 {
		t.Errorf("the tab chip starts at %v, inside the window controls (left=64)", r.X)
	}

	// The tab's close control drops the document; with no window in the
	// tester the form falls back to its empty face.
	if err := tr.Click("Close note.txt"); err != nil {
		t.Fatalf("tab close: %v", err)
	}
	pump(tr, 4)
	if !tr.HasText("No file to edit") {
		t.Errorf("closing the only editor tab kept its face: %v", tr.Texts())
	}
}

// TestSimpleEditorConflict asks before overwriting a disk copy that moved
// after the buffer read it, then writes the chosen text.
func TestSimpleEditorConflict(t *testing.T) {
	tr, _, ft, path := simpleFixture(t, "one\n")
	tr.Press(ui.Point{X: 500, Y: 300}, 0)
	tr.Release(ui.Point{X: 500, Y: 300})
	pump(tr, 2)
	tr.Type("A")
	pump(tr, 3)

	// Another process moves the disk copy after the tab's baseline.
	if err := os.WriteFile(path, []byte("outside\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	tr.Type("B")
	pump(tr, 2)
	app.saveFace()
	deadline := time.Now().Add(slowWait(8 * time.Second))
	for time.Now().Before(deadline) && !tr.HasText("File changed on disk") {
		pump(tr, 1)
		time.Sleep(20 * time.Millisecond)
	}
	if !tr.HasText("File changed on disk") {
		t.Fatalf("no conflict dialog: %v", tr.Texts())
	}
	if err := tr.Click("Overwrite"); err != nil {
		t.Fatalf("overwrite click: %v", err)
	}
	for time.Now().Before(deadline) {
		body, err := os.ReadFile(path)
		if err == nil && strings.Contains(string(body), "B") {
			break
		}
		pump(tr, 1)
		time.Sleep(20 * time.Millisecond)
	}
	body, err := os.ReadFile(path)
	if err != nil || !strings.Contains(string(body), "B") {
		t.Fatalf("overwrite did not land: %v %q", err, body)
	}
	for time.Now().Before(deadline) && ft.dirty() {
		pump(tr, 1)
		time.Sleep(10 * time.Millisecond)
	}
	if ft.dirty() {
		t.Fatal("the overwrite left the tab dirty")
	}
}

// TestSimpleEditorReload takes the disk copy when the user chooses
// Reload in the conflict dialog.
func TestSimpleEditorReload(t *testing.T) {
	tr, _, ft, path := simpleFixture(t, "one\n")
	tr.Press(ui.Point{X: 500, Y: 300}, 0)
	tr.Release(ui.Point{X: 500, Y: 300})
	pump(tr, 2)
	tr.Type("A")
	pump(tr, 3)
	if err := os.WriteFile(path, []byte("outside\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	app.saveFace()
	deadline := time.Now().Add(slowWait(8 * time.Second))
	for time.Now().Before(deadline) && !tr.HasText("File changed on disk") {
		pump(tr, 1)
		time.Sleep(20 * time.Millisecond)
	}
	if !tr.HasText("File changed on disk") {
		t.Fatalf("no conflict dialog: %v", tr.Texts())
	}
	if err := tr.Click("Reload from disk"); err != nil {
		t.Fatalf("reload click: %v", err)
	}
	for time.Now().Before(deadline) {
		if got := ft.ed.Buffer.String(); strings.Contains(got, "outside") && !ft.dirty() {
			break
		}
		pump(tr, 1)
		time.Sleep(20 * time.Millisecond)
	}
	if got := ft.ed.Buffer.String(); !strings.Contains(got, "outside") {
		t.Fatalf("the reload did not take the disk copy: %q", got)
	}
	if ft.dirty() {
		t.Fatal("the reload left the buffer dirty")
	}
}

// TestSimpleEditorCloseAsks saves a dirty simple buffer through the
// window's unsaved gate.
func TestSimpleEditorCloseAsks(t *testing.T) {
	tr, _, _, path := simpleFixture(t, "one\n")
	tr.Press(ui.Point{X: 500, Y: 300}, 0)
	tr.Release(ui.Point{X: 500, Y: 300})
	pump(tr, 2)
	tr.Type("Z")
	pump(tr, 3)
	if !app.shouldBlockClose() {
		t.Fatal("the dirty window did not hold its close")
	}
	pump(tr, 4)
	if !tr.HasText("1 file has unsaved edits") {
		t.Fatalf("no unsaved dialog: %v", tr.Texts())
	}
	if err := tr.Click("Save & quit"); err != nil {
		t.Fatalf("save click: %v", err)
	}
	deadline := time.Now().Add(slowWait(8 * time.Second))
	for time.Now().Before(deadline) && !quitGateDone() {
		pump(tr, 1)
		time.Sleep(20 * time.Millisecond)
	}
	if !quitGateDone() {
		t.Fatal("the save never let the close through")
	}
	body, err := os.ReadFile(path)
	if err != nil || !strings.Contains(string(body), "Z") {
		t.Fatalf("the close save did not land: %v %q", err, body)
	}
}

// TestBootEditorUntitled opens the editor form with no file argument: one
// empty, editable, clean untitled tab whose ident survives until Save As.
func TestBootEditorUntitled(t *testing.T) {
	resetAppState()
	t.Cleanup(resetAppState)
	app.surface = surfaceEditor
	app.invalidate()
	if err := app.boot(bootPlan{form: surfaceEditor}); err != nil {
		t.Fatalf("boot: %v", err)
	}
	tab := app.tab()
	if tab == nil || tab.backend != nil || tab.root != "" {
		t.Fatalf("the untitled boot kept a repository: %+v", tab)
	}
	ft := tab.activeFileTab()
	if ft == nil || ft.untitled == "" || ft.ed == nil {
		t.Fatalf("the untitled tab never opened: %+v", ft)
	}
	if ft.ed.ReadOnly {
		t.Fatal("the untitled editor is read-only")
	}
	if ft.dirty() {
		t.Fatal("an untouched untitled buffer is dirty")
	}
	if got := fileTabIdent(ft); got == "" || got == ft.path {
		t.Fatalf("the untitled ident = %q", got)
	}
	if got := tab.fileTabLabel(ft); got != "Untitled" {
		t.Fatalf("the untitled label = %q", got)
	}

	tr := ui.NewTester(app.view, float32(1000), float32(760))
	tr.SetDark(true)
	pump(tr, 8)
	if !tr.HasText("Untitled") || !tr.HasText("Close Untitled") {
		t.Errorf("the untitled tab chip is missing: %v", tr.Texts())
	}
	if out := "../../bin/serow"; os.MkdirAll(out, 0o755) == nil {
		writeShot(t, out+"/editor-untitled-dark.png", tr)
		tr.SetDark(false)
		pump(tr, 2)
		writeShot(t, out+"/editor-untitled-light.png", tr)
		tr.SetDark(true)
		pump(tr, 2)
	}
	// The editor takes the keyboard and a typed edit marks the tab dirty.
	tr.Press(ui.Point{X: 500, Y: 300}, 0)
	tr.Release(ui.Point{X: 500, Y: 300})
	pump(tr, 2)
	tr.Type("hello")
	pump(tr, 3)
	if !ft.dirty() {
		t.Fatal("the untitled editor did not take the edit")
	}
	// Closing the dirty tab asks before dropping the buffer.
	app.requestCloseFileTab(tab, 0)
	if !app.confirm.dirty.Peek() {
		t.Fatal("the dirty untitled tab closed without a confirm")
	}
	app.confirm.dirty.Set(false)
	// The track's new-buffer button adds a second untitled seat.
	if err := tr.Click("New file"); err != nil {
		t.Fatalf("new-file click: %v", err)
	}
	pump(tr, 4)
	if len(tab.openFiles) != 2 {
		t.Fatalf("the new-file button left %d tabs", len(tab.openFiles))
	}
	if ft := tab.activeFileTab(); ft == nil || ft.untitled == "" || ft.untitled == fileTabIdent(&tab.openFiles[0]) {
		t.Fatalf("the new buffer did not take its own ident: %+v", ft)
	}
}

// TestUntitledSaveAsAdoptsPath drives the Save As seam: the chooser's
// path becomes the tab's, the buffer writes there, and the tab turns
// clean.
func TestUntitledSaveAsAdoptsPath(t *testing.T) {
	resetAppState()
	t.Cleanup(resetAppState)
	app.surface = surfaceEditor
	app.invalidate()
	if err := app.boot(bootPlan{form: surfaceEditor}); err != nil {
		t.Fatalf("boot: %v", err)
	}
	tab := app.tab()
	ft := tab.activeFileTab()
	if ft == nil || ft.untitled == "" || ft.ed == nil {
		t.Fatalf("the untitled tab never opened: %+v", ft)
	}
	ft.ed.Buffer.Set("hello\n")

	target := filepath.Join(t.TempDir(), "saved.txt")
	old := saveDialog
	saveDialog = func(mygo.SaveDialogOptions) (string, error) { return target, nil }
	t.Cleanup(func() { saveDialog = old })

	app.saveFace()
	if ft.untitled != "" || ft.path != target {
		t.Fatalf("Save As did not adopt the path: untitled=%q path=%q", ft.untitled, ft.path)
	}
	deadline := time.Now().Add(time.Second * 5)
	for time.Now().Before(deadline) {
		if body, err := os.ReadFile(target); err == nil && strings.Contains(string(body), "hello") && !ft.dirty() {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	body, err := os.ReadFile(target)
	t.Fatalf("the Save As write never landed: %v %q (dirty=%v)", err, body, ft.dirty())
}

// TestReadSimpleFileRefusesOversized pins the conflict dialog's bounded
// read: a disk copy that grew past the reader cap is reported truncated
// without loading it.
func TestReadSimpleFileRefusesOversized(t *testing.T) {
	path := filepath.Join(t.TempDir(), "big.log")
	if err := os.WriteFile(path, make([]byte, git.MaxReaderBytes+1), 0o644); err != nil {
		t.Fatal(err)
	}
	blob, err := readSimpleFile(path)
	if err != nil {
		t.Fatalf("readSimpleFile: %v", err)
	}
	if blob.Missing || blob.Binary || !blob.Truncated {
		t.Fatalf("missing=%v binary=%v truncated=%v", blob.Missing, blob.Binary, blob.Truncated)
	}
	if blob.Content != nil {
		t.Fatalf("the oversized read kept %d bytes", len(blob.Content))
	}
}

// TestWriteSimpleFileSaveAsOverwrites is the Save As contract: an empty
// baseline writes over the chosen file (the dialog already asked), while
// a non-empty baseline still refuses a moved disk copy.
func TestWriteSimpleFileSaveAsOverwrites(t *testing.T) {
	path := filepath.Join(t.TempDir(), "chosen.txt")
	if err := os.WriteFile(path, []byte("old\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := writeSimpleFile(path, []byte("new\n"), ""); err != nil {
		t.Fatalf("Save As write: %v", err)
	}
	if body, _ := os.ReadFile(path); string(body) != "new\n" {
		t.Fatalf("the Save As write landed %q", body)
	}
	if err := writeSimpleFile(path, []byte("newer\n"), git.MissingStamp); err == nil {
		t.Fatal("a missing-file baseline overwrote an existing file")
	}
}

// TestEditorFormMarkdownPreview keeps the rendered-preview verb on the
// file tab's context menu: the editor band carries no standing Preview
// icon; choosing the verb opens the rendered sibling pill.
func TestEditorFormMarkdownPreview(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "book.md")
	if err := os.WriteFile(path, []byte("# hi\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	resetAppState()
	t.Cleanup(resetAppState)
	app.surface = surfaceEditor
	app.invalidate()
	if err := app.boot(bootPlan{form: surfaceEditor, path: path}); err != nil {
		t.Fatalf("boot: %v", err)
	}
	tr := ui.NewTester(app.view, float32(1000), float32(760))
	tr.SetDark(true)
	pump(tr, 8)
	if _, ok := tr.Find("Preview"); ok {
		t.Errorf("the editor band still paints a standing Preview control")
	}
	if err := tr.RightClick("book.md"); err != nil {
		t.Fatalf("tab right click: %v", err)
	}
	pump(tr, 4)
	if !menuShows(tr, "Show the rendered preview") || !menuShows(tr, "Close tab") {
		t.Fatalf("the tab menu lost its verbs: %v", tr.Texts())
	}
	if err := chooseMenu(tr, "Show the rendered preview"); err != nil {
		t.Fatalf("preview verb: %v", err)
	}
	pump(tr, 5)
	if !tr.HasText("book.md Preview") {
		t.Errorf("the preview pill never opened: %v", tr.Texts())
	}
	if out := "../../bin/serow"; os.MkdirAll(out, 0o755) == nil {
		writeShot(t, out+"/editor-form-markdown-dark.png", tr)
	}
	// The preview's own menu now offers the hide verb.
	if err := tr.RightClick("book.md Preview"); err != nil {
		t.Fatalf("preview tab right click: %v", err)
	}
	pump(tr, 4)
	if !menuShows(tr, "Hide the rendered preview") {
		t.Errorf("the open preview's menu lost its hide verb: %v", tr.Texts())
	}
	if err := chooseMenu(tr, "Hide the rendered preview"); err != nil {
		t.Fatalf("hide verb: %v", err)
	}
	pump(tr, 5)
	if tr.HasText("book.md Preview") {
		t.Errorf("the hide verb left the preview tab standing: %v", tr.Texts())
	}
	// The chord is the same verb without the menu.
	tr.Key(ui.Cmd|ui.Shift, ui.KeyV)
	pump(tr, 5)
	if !tr.HasText("book.md Preview") {
		t.Errorf("the preview chord did not open the sibling: %v", tr.Texts())
	}
	tr.Key(ui.Cmd|ui.Shift, ui.KeyV)
	pump(tr, 5)
	if tr.HasText("book.md Preview") {
		t.Errorf("the preview chord did not close the sibling: %v", tr.Texts())
	}
}

// TestEditorFormRepoFile keeps the repository face for a file inside a
// repo: a real code tab with the backend behind it.
func TestEditorFormRepoFile(t *testing.T) {
	diagnosticsHasGit(t)
	dir := scratchGitRepo(t, map[string]string{"a.txt": "alpha\n"})
	path := filepath.Join(dir, "a.txt")
	resetAppState()
	t.Cleanup(resetAppState)
	if err := app.boot(bootPlan{form: surfaceEditor, path: path}); err != nil {
		t.Fatalf("boot: %v", err)
	}
	tab := app.tab()
	if tab == nil || !sameRepoPath(tab.root, dir) || tab.backend == nil {
		t.Fatalf("the editor form opened no repository: %+v", tab)
	}
	ft := tab.activeFileTab()
	if ft == nil || ft.simple || ft.external || ft.path != "a.txt" {
		t.Fatalf("the repository file did not open as a backed code tab: %+v", ft)
	}
	tr := ui.NewTester(app.view, float32(1000), float32(760))
	tr.SetDark(true)
	pump(tr, 8)
	if ft.ed == nil || ft.ed.ReadOnly {
		t.Fatal("the backed editor never became editable")
	}
	if _, ok := tr.Find("rail card"); ok {
		t.Error("the editor surface still paints the rail")
	}
	if _, ok := tr.Find("status card"); ok {
		t.Error("the editor surface still paints the status bar")
	}
	if !tr.HasText("a.txt") || !tr.HasText("Close a.txt") {
		t.Errorf("the backed editor lost its tab chip: %v", tr.Texts())
	}
	if out := "../../bin/serow"; os.MkdirAll(out, 0o755) == nil {
		writeShot(t, out+"/editor-form-dark.png", tr)
	}
	tr.Press(ui.Point{X: 500, Y: 300}, 0)
	tr.Release(ui.Point{X: 500, Y: 300})
	pump(tr, 2)
	tr.Type("Q")
	pump(tr, 3)
	if !ft.dirty() {
		t.Fatal("the backed editor did not take the edit")
	}
	app.saveFace()
	deadline := time.Now().Add(slowWait(8 * time.Second))
	for time.Now().Before(deadline) {
		body, err := os.ReadFile(path)
		if err == nil && strings.Contains(string(body), "Q") {
			break
		}
		pump(tr, 1)
		time.Sleep(20 * time.Millisecond)
	}
	body, err := os.ReadFile(path)
	if err != nil || !strings.Contains(string(body), "Q") {
		t.Fatalf("the backed save did not land: %v %q", err, body)
	}
}

func TestFindRepoRoot(t *testing.T) {
	dir := t.TempDir()
	if got := findRepoRoot(dir); got != "" {
		t.Fatalf("a bare temp dir found a repository at %q", got)
	}
	if err := os.Mkdir(filepath.Join(dir, ".git"), 0o755); err != nil {
		t.Fatal(err)
	}
	nested := filepath.Join(dir, "a", "b")
	if err := os.MkdirAll(nested, 0o755); err != nil {
		t.Fatal(err)
	}
	if got := findRepoRoot(nested); got != dir {
		t.Errorf("findRepoRoot(%q) = %q, want %q", nested, got, dir)
	}
}

func TestEditorWindowOptions(t *testing.T) {
	resetAppState()
	t.Cleanup(resetAppState)
	app.surface = surfaceEditor
	app.invalidate()
	app.surfaceDir = filepath.Join(t.TempDir(), "note.txt")
	opts := app.windowOptions()
	if opts.StateKey != "serow-editor" {
		t.Errorf("StateKey = %q", opts.StateKey)
	}
	if !strings.Contains(opts.Title, "note.txt") {
		t.Errorf("Title = %q, want the file name", opts.Title)
	}
}
