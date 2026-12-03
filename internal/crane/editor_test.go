package crane

// editor_test.go covers the editor, reader and media surfaces.

import (
	"context"
	"encoding/json"
	"fmt"
	"image"
	"image/draw"
	"image/png"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/editor"

	"github.com/antgroup/hugescm/modules/vt"
)

// TestDumpEditorFind opens a real code file, focuses the editor, opens
// the find bar and types a query that occurs three times.
func TestDumpEditorFind(t *testing.T) {
	out := "../../bin/crane"
	if err := os.MkdirAll(out, 0o755); err != nil {
		t.Fatal(err)
	}
	for _, dark := range []bool{true, false} {
		suffix := "light"
		if dark {
			suffix = "dark"
		}
		resetAppState()
		if err := app.openTab(filesDumpRepo(t)); err != nil {
			t.Fatal(err)
		}
		tr := ui.NewTester(app.view, 1100, 720)
		tr.SetDark(dark)
		pump(tr, 8)
		wt := app.tab()
		wt.viewSel = viewFiles
		app.openCodeTab(wt, "src/highlight.go")
		pump(tr, 12)
		// The editor takes the keyboard with a press on a code row.
		tr.Press(550, 200)
		pump(tr, 3)
		tr.Key(ui.Ctrl, ui.KeyF)
		pump(tr, 4)
		tr.Type("total")
		pump(tr, 5)
		if !tr.HasText("3 of 3") {
			t.Fatalf("%s: the find bar never counted the matches: %v", suffix, tr.Texts())
		}
		writeShot(t, out+"/editor-find-"+suffix+".png", tr)
	}
}

// markdownReaderRepo builds a fixture with relative links.
func markdownReaderRepo(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	gitRun(t, dir, "init", "-q", "--initial-branch=main")
	gitRun(t, dir, "config", "user.name", "Charlie")
	gitRun(t, dir, "config", "user.email", "c@z")
	spec := "# the files spec\n\nThe reader renders CommonMark:\n\n- headings and lists\n- **bold** and `code`\n\n## code\n\n```go\nfunc f() { return 42 }\n```\n\nThe sibling lives at [the lane spec](crane-lane-spec.md).\n"
	if err := os.MkdirAll(filepath.Join(dir, "docs", "rfcs"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "docs", "rfcs", "crane-files-spec.md"), []byte(spec), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "docs", "rfcs", "crane-lane-spec.md"), []byte("# lane\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "plain.txt"), []byte("package plain\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	// The front matter fixture: closed at first, opening onto YAML.
	front := "---\ntitle: the front matter\nstatus: draft\n---\n\n# after the fence\n"
	if err := os.WriteFile(filepath.Join(dir, "docs", "rfcs", "front.md"), []byte(front), 0o644); err != nil {
		t.Fatal(err)
	}
	// A text file the relative link's dead target rides for the miss.
	if err := os.WriteFile(filepath.Join(dir, "code.go"), []byte("package code\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	gitRun(t, dir, "add", ".")
	gitRun(t, dir, "commit", "-q", "-m", "the markdown reader's fixture")
	return dir
}

// TestMarkdownReaderRenders keeps the rendered reader honest: the .md
// pick paints the rendered surface (the headings' own voices, the
// code block's, the link's), the .txt pick keeps the mono list — and
// the relative link's write lands on the picked path (the tree row
// click's own lane).
func TestMarkdownReaderRenders(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git not installed")
	}
	resetAppState()
	dir := markdownReaderRepo(t)
	if err := app.openTab(dir); err != nil {
		t.Fatalf("open: %v", err)
	}
	tr := ui.NewTester(app.view, 1100, 720)
	tr.SetDark(true)
	for range 6 {
		tr.Frame()
		time.Sleep(30 * time.Millisecond)
	}
	if wt := app.tab(); wt == nil {
		t.Fatal("no tab")
	} else {
		wt.mu.Lock()
		wt.viewSel = viewFiles
		wt.treeOpenDirs = map[string]bool{"": true, "docs": true, "docs/rfcs": true}
		wt.selPath = "docs/rfcs/crane-files-spec.md"
		wt.mu.Unlock()
		pump(tr, 8)
	}
	// The rendered surface's own voices: the spec's heading, its list
	// item and its code — the parse really painted (the PNG self-check
	// rides the same shutter).
	if !tr.HasText("the files spec") || !tr.HasText("headings and lists") {
		t.Errorf("the rendered reader lost the spec's own words: %v", tr.Texts())
	}
	if f, err := os.Create("../../bin/crane/markdown-reader.png"); err != nil {
		t.Fatal(err)
	} else {
		if err := png.Encode(f, tr.Image()); err != nil {
			t.Fatal(err)
		}
		if err := f.Close(); err != nil {
			t.Fatal(err)
		}
	}
	// The relative link's write: the click lands the sibling on the
	// picked path (the tree row click's own lane). The click rides a
	// retry deadline — under the full suite's load the tree listing
	// lands late and relayouts can move the link between find and
	// click; each round re-finds and re-clicks on the settled frame.
	if wt := app.tab(); wt == nil {
		t.Fatal("no tab")
	} else {
		deadline := time.Now().Add(slowWait(6 * time.Second))
		for time.Now().Before(deadline) {
			pump(tr, 2)
			wt.mu.Lock()
			got := wt.selPath
			wt.mu.Unlock()
			if got == filepath.Join("docs", "rfcs", "crane-lane-spec.md") {
				break
			}
			r, ok := tr.Find("the lane spec")
			if !ok {
				continue
			}
			tr.ClickAt(r.X+r.W/2, r.Y+r.H/2)
		}
		wt.mu.Lock()
		got := wt.selPath
		wt.mu.Unlock()
		if got != filepath.Join("docs", "rfcs", "crane-lane-spec.md") {
			t.Errorf("the relative link landed %q, want the sibling", got)
		}
	}
	// A plain text file opens in the editor, not the rendered face.
	if wt := app.tab(); wt != nil {
		wt.mu.Lock()
		wt.selPath = "plain.txt"
		wt.mu.Unlock()
		pump(tr, 6)
		st := wt.readerEditor
		if st == nil || !strings.Contains(st.Buffer.String(), "package plain") {
			t.Errorf("the plain doc lost its editor face: %v", st != nil)
		}
	}
}

// TestMarkdownReaderFrontmatter pins the front matter block: YAML
// between fences reads as its own collapsed section, not a rule and a
// heading, and the header opens onto the raw metadata.
func TestMarkdownReaderFrontmatter(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git not installed")
	}
	resetAppState()
	dir := markdownReaderRepo(t)
	if err := app.openTab(dir); err != nil {
		t.Fatalf("open: %v", err)
	}
	tr := ui.NewTester(app.view, 1100, 720)
	tr.SetDark(true)
	for range 6 {
		tr.Frame()
		time.Sleep(30 * time.Millisecond)
	}
	wt := app.tab()
	if wt == nil {
		t.Fatal("no tab")
	}
	wt.mu.Lock()
	wt.viewSel = viewFiles
	wt.treeOpenDirs = map[string]bool{"": true, "docs": true, "docs/rfcs": true}
	wt.selPath = "docs/rfcs/front.md"
	wt.mu.Unlock()
	pump(tr, 8)
	if !tr.HasText("Front matter") {
		t.Fatalf("the front matter block never showed: %v", tr.Texts())
	}
	if !tr.HasText("after the fence") {
		t.Errorf("the body after the fence went missing: %v", tr.Texts())
	}
	// Closed at first; its header opens the metadata.
	if r, ok := tr.Find("Front matter"); ok {
		tr.ClickAt(r.X+r.W/2, r.Y+r.H/2)
	}
	pump(tr, 6)
	if !tr.HasText("title: the front matter") {
		t.Errorf("the block never opened onto the YAML: %v", tr.Texts())
	}
}

// markdownWait pumps until cond holds.
func markdownWait(t *testing.T, tr *ui.Tester, what string, cond func() bool) {
	t.Helper()
	deadline := time.Now().Add(slowWait(8 * time.Second))
	for time.Now().Before(deadline) {
		if cond() {
			return
		}
		pump(tr, 2)
	}
	t.Fatalf("never landed: %s (texts %v)", what, tr.Texts())
}

func TestMarkdownDualTabs(t *testing.T) {
	tr, tab, _ := openTabFlow(t)
	app.openCodeTab(tab, "docs/book.md")
	pump(tr, 6)

	// Two seats, source first, source active.
	tab.mu.Lock()
	n, act := len(tab.openFiles), tab.activeFile
	src, prev := tab.openFiles[0], tab.openFiles[1]
	tab.mu.Unlock()
	if n != 2 || act != 0 {
		t.Fatalf("the markdown open wrote %d tabs, active %d", n, act)
	}
	if src.kind != fileCode || src.path != "docs/book.md" {
		t.Errorf("seat 0 = %+v, want the source", src)
	}
	if prev.kind != filePreview || prev.path != "docs/book.md" {
		t.Errorf("seat 1 = %+v, want the preview", prev)
	}
	// The source seat is an editor with the file's text.
	markdownWait(t, tr, "source editor", func() bool {
		tab.mu.Lock()
		defer tab.mu.Unlock()
		return tab.openFiles[0].ed != nil
	})
	tab.mu.Lock()
	srcEd := tab.openFiles[0].ed
	tab.mu.Unlock()
	if srcEd == nil || !strings.Contains(srcEd.Buffer.String(), "# the docs tree") {
		t.Fatalf("the source editor never held the markdown: %v", srcEd)
	}
	// The preview seat owns no editor and never dirties.
	tab.mu.Lock()
	if tab.openFiles[1].ed != nil || tab.openFiles[1].dirty() {
		t.Errorf("the preview seat grew an editor or a dirty flag")
	}
	tab.mu.Unlock()

	// The live feed: an unsaved source edit appears in the rendered
	// preview, because the preview reads the source buffer.
	srcEd.Buffer.Edit(editor.Edit{Start: 0, End: 0, Text: "# live edit\n"})
	app.invalidate()
	pump(tr, 4)
	if err := tr.Click("book.md Preview"); err != nil {
		t.Fatalf("preview seat click: %v (texts %v)", err, tr.Texts())
	}
	pump(tr, 6)
	tab.mu.Lock()
	act = tab.activeFile
	tab.mu.Unlock()
	if act != 1 {
		t.Fatalf("the preview seat click left active %d", act)
	}
	if !tr.HasText("live edit") {
		t.Errorf("the preview never rendered the source's unsaved edit: %v", tr.Texts())
	}
	if !tr.HasText("the docs tree") {
		t.Errorf("the preview lost the file's own heading: %v", tr.Texts())
	}

	// Closing the preview leaves the source seat; the pair stays ordered.
	if err := tr.Click("Close book.md Preview"); err != nil {
		t.Fatalf("preview × click: %v (texts %v)", err, tr.Texts())
	}
	pump(tr, 3)
	tab.mu.Lock()
	n, act = len(tab.openFiles), tab.activeFile
	path := tab.openFiles[0].path
	kind := tab.openFiles[0].kind
	tab.mu.Unlock()
	if n != 1 || act != 0 || kind != fileCode || path != "docs/book.md" {
		t.Fatalf("closing the preview left %d tabs, active %d, seat %v/%v", n, act, kind, path)
	}
}

// TestMarkdownSessionRestoresBothSeats restores a saved pair from the
// session and proves the preview can render without the source tab
// having rendered first (it falls back to the loaded doc).
func TestMarkdownSessionRestoresBothSeats(t *testing.T) {
	dir := filesFixtureRepo(t)
	resetAppState()
	if err := app.openTab(dir); err != nil {
		t.Fatalf("open: %v", err)
	}
	tr := ui.NewTester(app.view, 1100, 720)
	tr.SetDark(true)
	if err := writeSessionData(sessionData{
		View: viewNames[viewFiles],
		Tabs: []tabRecord{{
			Path: dir, View: viewNames[viewFiles],
			OpenFiles: []sessOpenFile{
				{Kind: "code", Path: "docs/book.md"},
				{Kind: "preview", Path: "docs/book.md"},
			},
			ActiveFile: 1,
		}},
		Active: 0,
	}); err != nil {
		t.Fatalf("write session: %v", err)
	}
	app.loadSession()
	pump(tr, 8)
	tab := app.tab()
	if tab == nil {
		t.Fatal("no tab restored")
	}
	tab.mu.Lock()
	n, act := len(tab.openFiles), tab.activeFile
	kinds := []fileTabKind{tab.openFiles[0].kind, tab.openFiles[1].kind}
	tab.mu.Unlock()
	if n != 2 || act != 1 || kinds[0] != fileCode || kinds[1] != filePreview {
		t.Fatalf("the session restored %d tabs, active %d, kinds %v", n, act, kinds)
	}
	// The preview renders from the loaded doc (the source seat has not
	// rendered, so its buffer does not exist yet).
	markdownWait(t, tr, "restored preview", func() bool { return tr.HasText("the docs tree") })
	// The source seat still edits when activated.
	app.activateFileTab(tab, 0)
	markdownWait(t, tr, "restored source editor", func() bool {
		tab.mu.Lock()
		defer tab.mu.Unlock()
		return tab.openFiles[0].ed != nil
	})
	tab.mu.Lock()
	srcEd := tab.openFiles[0].ed
	tab.mu.Unlock()
	if srcEd == nil || !strings.Contains(srcEd.Buffer.String(), "# the docs tree") {
		t.Errorf("the restored source seat never held the markdown: %v", srcEd)
	}
}

// TestMarkdownSourceTakesTheKeyboard checks the source tab takes focus.
func TestMarkdownSourceTakesTheKeyboard(t *testing.T) {
	tr, tab, _ := openTabFlow(t)
	app.openCodeTab(tab, "docs/book.md")
	pump(tr, 8)
	tab.mu.Lock()
	ed := tab.openFiles[0].ed
	tab.mu.Unlock()
	if ed == nil {
		t.Fatalf("the source editor never landed: %v", tr.Texts())
	}
	if active, _ := tr.TextInputActive(); !active {
		t.Fatalf("the source editor did not take the keyboard on open")
	}
	tr.Type("XYZ")
	pump(tr, 4)
	if !strings.Contains(ed.Buffer.String(), "XYZ") {
		t.Fatalf("typing never reached the source buffer: %q", ed.Buffer.String())
	}
	// The preview seat still renders the live buffer.
	if err := tr.Click("book.md Preview"); err != nil {
		t.Fatalf("preview seat click: %v (texts %v)", err, tr.Texts())
	}
	pump(tr, 6)
	if !tr.HasText("XYZ") {
		t.Errorf("the preview never rendered the typed edit: %v", tr.Texts())
	}
}

// TestTerminalDragSelectRealPath rides the REAL input gate: press on a
// cell, hold-move, release — the moves carry Button 0 (the PRIMARY
// held, mygo handler.go "Button held, or -1"). The retired gate
// demanded 1 (the SECONDARY) on moves, so a left-button drag never
// extended past its anchor: the machine's "drag select is completely
// broken".
func TestTerminalDragSelectRealPath(t *testing.T) {
	e := vt.NewEngine(vt.DefaultSurfaceDelegate{})
	surf, err := e.CreateSurface(&vt.SurfaceDesc{Cols: 40, Rows: 4, Scrollback: 50})
	if err != nil {
		t.Fatalf("CreateSurface: %v", err)
	}
	surf.Inject([]byte("alpha beta gamma delta\r\n"))
	tv := &TermView{Surf: surf, RS: surf.NewRenderState()}
	tv.CellDipW, tv.CellDipH = 8, 17.5 // the harness's own cell geometry: cellAt divides by it
	tv.RS.Update()
	cw, ch := float32(8), float32(17.5)
	move := func(col float32) ui.InputEvent {
		return ui.InputEvent{Kind: ui.InputPointerMove, X: col * cw, Y: 0.5 * ch, Button: 0}
	}
	if !tv.Input(ui.InputEvent{Kind: ui.InputPointerDown, X: 1.5 * cw, Y: 0.5 * ch, Button: 0}) {
		t.Fatal("the press did not start a drag")
	}
	// Pointer moves with the primary held: the selection must extend.
	for i, col := range []float32{5, 12, 19} {
		if !tv.Input(move(col)) {
			t.Errorf("move %d (col %v) was not consumed by the drag", i, col)
		}
		rs := surf.NewRenderState()
		rs.Update()
		s := rs.Selection()
		if s == nil {
			t.Fatalf("move %d: no live selection", i)
		}
		if s.EndCol == s.StartCol {
			t.Fatalf("move %d: the selection never extended (span = single cell, StartCol %d)", i, s.StartCol)
		}
	}
	tv.Input(ui.InputEvent{Kind: ui.InputPointerUp, X: 19 * cw, Y: 0.5 * ch, Button: 0})
	rs := surf.NewRenderState()
	rs.Update()
	if s := rs.Selection(); s == nil || s.EndCol < 15 {
		t.Fatalf("the released selection lost the span: %+v", s)
	}
}

// TestTerminalDragSelectEdgesClamp keeps out-of-canvas drags from panicking.
func TestTerminalDragSelectEdgesClamp(t *testing.T) {
	e := vt.NewEngine(vt.DefaultSurfaceDelegate{})
	surf, err := e.CreateSurface(&vt.SurfaceDesc{Cols: 40, Rows: 4, Scrollback: 50})
	if err != nil {
		t.Fatalf("CreateSurface: %v", err)
	}
	surf.Inject([]byte("alpha beta gamma delta\r\ntwo\r\nthree\r\n"))
	tv := &TermView{Surf: surf, RS: surf.NewRenderState()}
	tv.CellDipW, tv.CellDipH = 8, 17.5
	tv.RS.Update()
	cw, ch := float32(8), float32(17.5)
	// The press inside, every move OUTSIDE one edge, release outside.
	if !tv.Input(ui.InputEvent{Kind: ui.InputPointerDown, X: 5 * cw, Y: ch / 2, Button: 0}) {
		t.Fatal("the press did not start a drag")
	}
	for i, ev := range []ui.InputEvent{
		{Kind: ui.InputPointerMove, X: -30, Y: ch, Button: 0},
		{Kind: ui.InputPointerMove, X: 40 * cw, Y: -20, Button: 0},
		{Kind: ui.InputPointerMove, X: 5 * cw, Y: 40 * ch, Button: 0},
	} {
		if !tv.Input(ev) {
			t.Errorf("edge move %d was not consumed", i)
		}
	}
	tv.Input(ui.InputEvent{Kind: ui.InputPointerUp, X: -30, Y: 40 * ch, Button: 0})
	rs := surf.NewRenderState()
	rs.Update()
	s := rs.Selection()
	if s == nil {
		t.Fatal("the edge drag left no selection")
	}
	if int(s.StartCol) < 0 || int(s.EndCol) >= 40 || int(s.StartLine) < 0 || int(s.EndLine) >= 4 {
		t.Errorf("the selection escaped the grid: %+v", *s)
	}
}

// readerEditorRepo builds a repo whose reader is worth pointing at: one
// Go file (a real language lands in the editor), a tall plain doc for
// the scroll reset, and the binary blob for the guard.
func readerEditorRepo(t *testing.T) string {
	t.Helper()
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git not installed")
	}
	// long.log knows no lexer: forty lines is taller than the reader's
	// viewport, so the doc it rides can really scroll.
	var long strings.Builder
	for i := 1; i <= 40; i++ {
		fmt.Fprintf(&long, "filler line %d keeps the reader scrolling\n", i)
	}
	return scratchGitRepo(t, map[string]string{
		"long.log": long.String(),
		"hero.go": strings.Join([]string{
			"package hero",
			"",
			"import \"fmt\"",
			"",
			"// the hero's own comment",
			"func hero(name string) string {",
			"\tfor i := 0; i < 3; i++ {",
			"\t\tfmt.Println(\"ring\", i)",
			"\t}",
			"\treturn \"the \" + name",
			"}",
		}, "\n") + "\n",
		"assets/logo.bin": "PNG\x00\x01\x02payload",
		// Save fidelity's three shapes: CRLF, no final newline, mixed.
		"crlf.txt":  "one\r\ntwo\r\n",
		"nonl.txt":  "no newline at end",
		"mixed.txt": "a\r\nb\nc\r",
	})
}

// openReaderEditor boots the repo with the Files view showing, through
// the same boots every flow test uses. The fixture dir comes back with
// it — the worktree-first tests write and remove files in it.
func openReaderEditor(t *testing.T) (*ui.Tester, *workspaceTab, string) {
	t.Helper()
	dir := readerEditorRepo(t)
	resetAppState()
	tr := ui.NewTester(app.view, 1100, 720)
	tr.SetDark(true)
	if err := app.openTab(dir); err != nil {
		t.Fatalf("open: %v", err)
	}
	tab := app.tab()
	t.Cleanup(resetAppState)
	tab.viewSel = viewFiles
	pump(tr, 6)
	return tr, tab, dir
}

// readerPick aims the reader at path (what a row click writes) and
// waits for the doc, the editor state riding with it.
func readerPick(t *testing.T, tr *ui.Tester, tab *workspaceTab, path string) *readerDoc {
	t.Helper()
	tab.mu.Lock()
	tab.selPath = path
	tab.mu.Unlock()
	doc := waitReaderDoc(t, tr, tab, path)
	pump(tr, 2)
	return doc
}

// TestReaderEditorFace checks the editor holds the exact text and language.
func TestReaderEditorFace(t *testing.T) {
	tr, tab, _ := openReaderEditor(t)
	doc := readerPick(t, tr, tab, "hero.go")
	if len(doc.Lines) != 11 {
		t.Fatalf("hero.go landed %d lines, want 11", len(doc.Lines))
	}
	st := tab.readerEditor
	if st == nil {
		t.Fatalf("the landed doc built no editor state")
	}
	if want := doc.Text; st.Buffer.String() != want {
		t.Errorf("the editor's text drifted from the doc: %q vs %q", st.Buffer.String(), want)
	}
	if want := len(strings.Split(doc.Text, "\n")); st.Buffer.LineCount() != want {
		t.Errorf("the buffer counts %d lines, the raw text has %d", st.Buffer.LineCount(), want)
	}
	if st.Buffer.Language() == nil {
		t.Errorf("hero.go landed plain — the editor's language never attached")
	}
	// No lexer knows .log: the honest plain text is the truth, not a
	// guessed voice.
	readerPick(t, tr, tab, "long.log")
	if st := tab.readerEditor; st == nil || st.Buffer.Language() != nil {
		t.Errorf("long.log did not land plain: state %v, language %v", st != nil, st.Buffer.Language())
	}
}

// TestMarkdownSourceContinuation pins the reader's Markdown source seat:
// the state crane builds from editor.LanguageFor(path) must be a real
// Markdown buffer, whose Enter continues a list item (mygo #1939).
func TestMarkdownSourceContinuation(t *testing.T) {
	lang := editor.LanguageFor("notes.md")
	if lang == nil || lang.Name != "Markdown" {
		t.Fatalf("notes.md landed %v, want the Markdown language", lang)
	}
	buf := editor.NewBuffer("- one\n")
	buf.SetLanguage(lang)
	st := &editor.State{Buffer: buf}
	st.GoTo(editor.Pos{Line: 0, Col: len("- one")})
	st.Run(editor.Newline)
	if got, want := buf.String(), "- one\n- \n"; got != want {
		t.Errorf("Enter after a list item gave %q, want %q", got, want)
	}
}

// TestReaderEditorCopy checks editor select-all and copy.
func TestReaderEditorCopy(t *testing.T) {
	tr, tab, _ := openReaderEditor(t)
	doc := readerPick(t, tr, tab, "hero.go")
	pump(tr, 4)
	st := tab.readerEditor
	if st == nil || st.ReadOnly {
		t.Fatalf("the face never landed editable: %v", st != nil)
	}
	st.Run(editor.SelectAll)
	pump(tr, 2)
	st.Run(editor.Copy)
	pump(tr, 4)
	if got := tr.Clipboard(); got != doc.Text {
		t.Errorf("the copy wrote %d bytes, want the raw doc (%d): %q",
			len(got), len(doc.Text), got)
	}
}

// TestEditorWriteBack drives edit, dirty, save and baseline.
func TestEditorWriteBack(t *testing.T) {
	tr, tab, dir := openReaderEditor(t)
	readerPick(t, tr, tab, "hero.go")
	pump(tr, 4)
	st := tab.readerEditor
	if st == nil || st.ReadOnly {
		t.Fatalf("the face never landed editable")
	}
	if st.Buffer.Version() != tab.readerSavedAt() {
		t.Fatalf("the fresh buffer never stamped its baseline: %d vs %d",
			st.Buffer.Version(), tab.readerSavedAt())
	}
	// Replace the whole buffer: the clipboard's content pastes over the
	// select-all — the paste path's services ride the tester clipboard.
	want := "package rewritten\n\n// the edit's own body\n"
	tr.SetClipboard(want)
	st.Run(editor.SelectAll)
	pump(tr, 2)
	st.Run(editor.Paste)
	pump(tr, 4)
	if st.Buffer.Version() == tab.readerSavedAt() {
		t.Fatal("the edit never dirtied the buffer")
	}
	if dirty := st.Buffer.Version() != tab.readerSavedAt(); !dirty {
		t.Fatal("dirty disagrees with the version pair")
	}
	// The save: the visible face's write-back (saveFace's own verb).
	app.saveFace()
	waitTabQuiesce(t, tab)
	deadline := time.Now().Add(slowWait(8 * time.Second))
	for time.Now().Before(deadline) {
		if rb, rerr := os.ReadFile(filepath.Join(dir, "hero.go")); rerr == nil && string(rb) == want {
			break
		}
		time.Sleep(100 * time.Millisecond)
		pump(tr, 2)
	}
	b, err := os.ReadFile(filepath.Join(dir, "hero.go"))
	if err != nil || string(b) != want {
		t.Fatalf("the worktree never got the edit: %v %q", err, string(b))
	}
	tab.mu.Lock()
	saved := tab.readerSavedAt()
	tab.mu.Unlock()
	if saved != st.Buffer.Version() {
		t.Fatalf("the save never re-stamped the baseline: %d vs %d", saved, st.Buffer.Version())
	}
}

// TestSavePreservesLineEndings pins save fidelity: the buffer is built
// from the raw text, so editing a CRLF file writes CRLF back, a file
// without a final newline keeps lacking one, and a mixed file keeps each
// break's own ending.
func TestSavePreservesLineEndings(t *testing.T) {
	tr, tab, dir := openReaderEditor(t)
	cases := []struct{ path, edit string }{
		{"crlf.txt", "one\r\ntwox\r\n"},
		{"nonl.txt", "no newline at end!"},
		{"mixed.txt", "A\r\nb\nc\r"},
	}
	for _, c := range cases {
		doc := readerPick(t, tr, tab, c.path)
		tab.mu.Lock()
		st := tab.readerEditor
		tab.mu.Unlock()
		if st == nil || st.ReadOnly {
			t.Fatalf("%s: the face never landed editable", c.path)
		}
		// The editor edits the \n-only text; the endings ride apart.
		if got, want := st.Buffer.String(), lfText(doc.Text); got != want {
			t.Fatalf("%s: buffer = %q, want the \\n-only raw text %q", c.path, got, want)
		}
		tr.SetClipboard(c.edit)
		st.Run(editor.SelectAll)
		pump(tr, 2)
		st.Run(editor.Paste)
		pump(tr, 4)
		app.saveFace()
		waitTabQuiesce(t, tab)
		deadline := time.Now().Add(slowWait(8 * time.Second))
		for time.Now().Before(deadline) {
			if rb, rerr := os.ReadFile(filepath.Join(dir, c.path)); rerr == nil && string(rb) == c.edit {
				break
			}
			time.Sleep(50 * time.Millisecond)
			pump(tr, 2)
		}
		got, err := os.ReadFile(filepath.Join(dir, c.path))
		if err != nil || string(got) != c.edit {
			t.Fatalf("%s: saved bytes = %q (%v), want %q", c.path, string(got), err, c.edit)
		}
		tab.mu.Lock()
		saved := tab.readerSavedAt()
		tab.mu.Unlock()
		if saved != st.Buffer.Version() {
			t.Fatalf("%s: the save never re-stamped the baseline: %d vs %d", c.path, saved, st.Buffer.Version())
		}
	}
}

// lfText normalizes a text's line endings the way the editor's buffer
// keeps them.
func lfText(s string) string {
	return strings.ReplaceAll(strings.ReplaceAll(s, "\r\n", "\n"), "\r", "\n")
}

// TestSaveKeepsEditorFace pins the save path's repaint: saving refreshes
// the status lanes only, so the Files caches and the HEAD probe stay up.
// Clearing them used to blank the open editor for a skeleton frame.
func TestSaveKeepsEditorFace(t *testing.T) {
	dir := scratchGitRepo(t, map[string]string{"hello.txt": "distinctive save probe line\n"})
	tr, tab, ft := openDirtyCodeTab(t, dir, "hello.txt")
	headBefore, _, _ := tab.treeHeadState()
	if headBefore == "" {
		t.Fatal("the opening probe never landed a HEAD")
	}
	app.saveFace()
	deadline := time.Now().Add(slowWait(8 * time.Second))
	for time.Now().Before(deadline) {
		tr.Frame()
		if head, _, _ := tab.treeHeadState(); head != headBefore {
			t.Fatal("the save cleared the HEAD probe (the editor face would blank)")
		}
		if cur := tab.activeFileTab(); cur != ft || cur.ed == nil {
			t.Fatal("the save lost the tab's editor")
		}
		b, err := os.ReadFile(filepath.Join(dir, "hello.txt"))
		if err == nil && strings.Contains(string(b), "X") {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	b, err := os.ReadFile(filepath.Join(dir, "hello.txt"))
	if err != nil || !strings.Contains(string(b), "X") {
		t.Fatalf("the save never reached the worktree: %v %q", err, string(b))
	}
}

// TestCommitKeepsDirtyEditorBuffer pins the editor's survival across a
// HEAD move: committing another file must not reset a dirty tab.
func TestCommitKeepsDirtyEditorBuffer(t *testing.T) {
	dir := scratchGitRepo(t, map[string]string{"a.txt": "one\n", "b.txt": "two\n"})
	resetAppState()
	if err := app.openRepo(dir); err != nil {
		t.Fatalf("open: %v", err)
	}
	tr := ui.NewTester(app.view, 1100, 720)
	pump(tr, 8)
	tab := app.tab()
	app.openCodeTab(tab, "a.txt")
	pump(tr, 8)
	ft := tab.activeFileTab()
	if ft == nil || ft.ed == nil {
		t.Fatalf("the code tab never built an editor")
	}
	head0, _, _ := tab.treeHeadState()
	if head0 == "" {
		t.Fatal("the first head never landed")
	}
	// Change and stage b.txt so the commit lands, then edit a.txt un-staged.
	if err := writeWorktreeFile(dir+"/b.txt", "two, committed\n"); err != nil {
		t.Fatalf("write b: %v", err)
	}
	if err := tab.backend.Stage(context.Background(), "b.txt"); err != nil {
		t.Fatalf("stage: %v", err)
	}
	tr.Press(550, 200)
	pump(tr, 2)
	tr.Type("X")
	pump(tr, 3)
	if !ft.dirty() {
		t.Fatal("the keystroke never dirtied the tab")
	}
	tab.commitStaged("commit b")
	deadline := time.Now().Add(slowWait(8 * time.Second))
	for time.Now().Before(deadline) {
		if head, _, _ := tab.treeHeadState(); head != "" && head != head0 {
			break
		}
		time.Sleep(20 * time.Millisecond)
		pump(tr, 1)
	}
	pump(tr, 6)
	got := tab.activeFileTab()
	if got == nil || got.kind != fileCode || got.path != "a.txt" {
		t.Fatalf("the code tab left its seat: %+v", got)
	}
	if got.ed == nil {
		t.Fatal("the commit reset the dirty tab's editor")
	}
	if !strings.Contains(got.ed.Buffer.String(), "X") {
		t.Fatalf("the commit dropped the unsaved edit: %q", got.ed.Buffer.String())
	}
	if !got.dirty() {
		t.Fatal("the kept buffer was marked saved")
	}
}

// TestCommitKeepsDirtyReaderBuffer is the fallback face's half: a commit
// reloads the tree but must not drop the reader's unsaved editor.
func TestCommitKeepsDirtyReaderBuffer(t *testing.T) {
	tr, tab, dir := openReaderEditor(t)
	readerPick(t, tr, tab, "hero.go")
	pump(tr, 4)
	st := tab.readerEditor
	if st == nil || st.ReadOnly {
		t.Fatalf("the reader face never landed editable")
	}
	head0, _, _ := tab.treeHeadState()
	if head0 == "" {
		t.Fatal("the first head never landed")
	}
	want := "package readerkept\n"
	tr.SetClipboard(want)
	st.Run(editor.SelectAll)
	pump(tr, 2)
	st.Run(editor.Paste)
	pump(tr, 4)
	if st.Buffer.Version() == tab.readerSavedAt() {
		t.Fatal("the edit never dirtied the reader")
	}
	// Change and stage another file so the commit lands.
	if err := writeWorktreeFile(dir+"/long.log", "committed change\n"); err != nil {
		t.Fatalf("write long.log: %v", err)
	}
	if err := tab.backend.Stage(context.Background(), "long.log"); err != nil {
		t.Fatalf("stage: %v", err)
	}
	tab.commitStaged("commit log")
	deadline := time.Now().Add(slowWait(8 * time.Second))
	for time.Now().Before(deadline) {
		if head, _, _ := tab.treeHeadState(); head != "" && head != head0 {
			break
		}
		time.Sleep(20 * time.Millisecond)
		pump(tr, 1)
	}
	pump(tr, 6)
	if tab.readerEditor == nil {
		t.Fatal("the commit dropped the reader's editor")
	}
	if !strings.Contains(tab.readerEditor.Buffer.String(), "readerkept") {
		t.Fatalf("the commit dropped the reader edit: %q", tab.readerEditor.Buffer.String())
	}
	if tab.readerEditor.Buffer.Version() == tab.readerSavedAt() {
		t.Fatal("the kept reader buffer was marked saved")
	}
}

// TestReaderNavigationParksEdits pins the reader face's navigation
// flush: clicking another tree row writes the buffer being left.
func TestReaderNavigationParksEdits(t *testing.T) {
	tr, tab, dir := openReaderEditor(t)
	readerPick(t, tr, tab, "hero.go")
	pump(tr, 4)
	st := tab.readerEditor
	if st == nil || st.ReadOnly {
		t.Fatalf("the reader face never landed editable")
	}
	want := "package parked\n"
	tr.SetClipboard(want)
	st.Run(editor.SelectAll)
	pump(tr, 2)
	st.Run(editor.Paste)
	pump(tr, 4)
	if st.Buffer.Version() == tab.readerSavedAt() {
		t.Fatal("the edit never dirtied the reader")
	}
	// Clicking another row moves the reader's aim and opens that file's tab.
	if err := tr.Click("long.log"); err != nil {
		t.Fatalf("row click: %v", err)
	}
	deadline := time.Now().Add(slowWait(8 * time.Second))
	for time.Now().Before(deadline) {
		if b, err := os.ReadFile(filepath.Join(dir, "hero.go")); err == nil && string(b) == want {
			return
		}
		time.Sleep(50 * time.Millisecond)
		pump(tr, 1)
	}
	b, err := os.ReadFile(filepath.Join(dir, "hero.go"))
	t.Fatalf("navigation dropped the reader edit: %v %q", err, b)
}

// TestReaderSameFileClickParksEdits covers opening the tab for the file
// already in the reader: the buffer must reach disk before the tab
// supersedes the face.
func TestReaderSameFileClickParksEdits(t *testing.T) {
	tr, tab, dir := openReaderEditor(t)
	readerPick(t, tr, tab, "hero.go")
	pump(tr, 4)
	st := tab.readerEditor
	if st == nil || st.ReadOnly {
		t.Fatalf("the reader face never landed editable")
	}
	want := "package same\n"
	tr.SetClipboard(want)
	st.Run(editor.SelectAll)
	pump(tr, 2)
	st.Run(editor.Paste)
	pump(tr, 4)
	if st.Buffer.Version() == tab.readerSavedAt() {
		t.Fatal("the edit never dirtied the reader")
	}
	if err := tr.Click("hero.go"); err != nil {
		t.Fatalf("row click: %v", err)
	}
	deadline := time.Now().Add(slowWait(8 * time.Second))
	for time.Now().Before(deadline) {
		if b, err := os.ReadFile(filepath.Join(dir, "hero.go")); err == nil && string(b) == want {
			return
		}
		time.Sleep(50 * time.Millisecond)
		pump(tr, 1)
	}
	b, err := os.ReadFile(filepath.Join(dir, "hero.go"))
	t.Fatalf("opening the tab dropped the reader edit: %v %q", err, b)
}

// TestSaveKeepsEditsTypedDuringSave pins the async save's baseline: the
// write stamps the version it snapshotted, never the buffer's later one,
// so edits typed while the write is in flight stay dirty.
func TestSaveKeepsEditsTypedDuringSave(t *testing.T) {
	tr, tab, dir := openReaderEditor(t)
	app.openCodeTab(tab, "hero.go")
	pump(tr, 8)
	ft := tab.activeFileTab()
	if ft == nil || ft.kind != fileCode || ft.ed == nil {
		t.Fatalf("the code tab never built an editor: %+v", ft)
	}
	// Focus the editor and put one keystroke on the buffer.
	tr.Press(550, 200)
	pump(tr, 2)
	tr.Type("A")
	pump(tr, 3)
	if !ft.dirty() {
		t.Fatal("the keystroke never dirtied the tab")
	}
	first := ft.ed.Buffer.Version()
	// Block the write so another edit lands while it is in flight.
	gate := &gateWriteBackend{repoBackend: tab.backend, entered: make(chan struct{}), release: make(chan struct{})}
	tab.mu.Lock()
	tab.backend = gate
	tab.mu.Unlock()
	app.saveFace()
	select {
	case <-gate.entered:
	case <-time.After(5 * time.Second):
		t.Fatal("the save never reached the backend")
	}
	tr.Type("B")
	pump(tr, 3)
	if ft.ed.Buffer.Version() == first {
		t.Fatal("the second keystroke never reached the buffer")
	}
	close(gate.release)
	deadline := time.Now().Add(slowWait(8 * time.Second))
	for time.Now().Before(deadline) {
		tab.mu.Lock()
		saving := ft.saving
		tab.mu.Unlock()
		if !saving {
			break
		}
		time.Sleep(20 * time.Millisecond)
		pump(tr, 1)
	}
	if got := ft.savedAt(); got != first {
		t.Fatalf("the save stamped version %d, want the snapshot's %d", got, first)
	}
	if !ft.dirty() {
		t.Fatal("the edit typed during the save was marked saved")
	}
	// The disk holds the first snapshot, never the in-flight edit.
	if body, err := os.ReadFile(filepath.Join(dir, "hero.go")); err != nil || strings.Contains(string(body), "B") {
		t.Fatalf("the disk write rode the live buffer: %v %q", err, body)
	}
}

// dirtyCodeTab opens a.txt as the active code tab and types one keystroke
// into the focused editor, leaving the tab dirty and unsaved.
func dirtyCodeTab(t *testing.T) (*ui.Tester, *workspaceTab, string) {
	t.Helper()
	dir := scratchGitRepo(t, map[string]string{"a.txt": "one\n"})
	resetAppState()
	if err := app.openRepo(dir); err != nil {
		t.Fatalf("open: %v", err)
	}
	tr := ui.NewTester(app.view, 1100, 720)
	tr.SetDark(true)
	pump(tr, 6)
	tab := app.tab()
	if tab == nil {
		t.Fatal("the repo never opened a tab")
	}
	app.openCodeTab(tab, "a.txt")
	pump(tr, 8)
	tr.Press(550, 200)
	pump(tr, 2)
	tr.Type("X")
	pump(tr, 3)
	if ft := tab.activeFileTab(); ft == nil || ft.ed == nil || !ft.dirty() {
		t.Fatalf("the code tab never landed dirty: %+v", ft)
	}
	t.Cleanup(resetAppState)
	return tr, tab, dir
}

// answerDirtyClose runs one dialog verb with a deadline: the handler
// once took a.mu and tab() takes it again on the same goroutine, which
// deadlocked the frame on every button in the unsaved-edits dialog.
func answerDirtyClose(t *testing.T, answer int) {
	t.Helper()
	done := make(chan struct{})
	go func() {
		app.dirtyCloseConfirmed(answer)
		close(done)
	}()
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatalf("answer %d deadlocked the app lock", answer)
	}
}

// TestDirtyCloseDiscard covers the dialog's Discard: the tab goes and the
// worktree still holds the last save.
func TestDirtyCloseDiscard(t *testing.T) {
	tr, tab, dir := dirtyCodeTab(t)
	app.requestCloseFileTab(tab, 0)
	pump(tr, 2)
	if !app.confirmDirty {
		t.Fatal("closing a dirty tab never asked")
	}
	answerDirtyClose(t, 1)
	if n := len(tab.openFiles); n != 0 {
		t.Fatalf("Discard left %d tab(s) open", n)
	}
	if body, err := os.ReadFile(filepath.Join(dir, "a.txt")); err != nil || string(body) != "one\n" {
		t.Fatalf("Discard wrote the worktree: %v %q", err, body)
	}
}

// TestDirtyCloseSavesAndCloses covers Save & close: the write lands, the
// tab closes once the save is clean, and the dialog never hangs.
func TestDirtyCloseSavesAndCloses(t *testing.T) {
	tr, tab, dir := dirtyCodeTab(t)
	app.requestCloseFileTab(tab, 0)
	pump(tr, 2)
	if !app.confirmDirty {
		t.Fatal("closing a dirty tab never asked")
	}
	answerDirtyClose(t, 2)
	deadline := time.Now().Add(slowWait(8 * time.Second))
	for time.Now().Before(deadline) {
		if body, err := os.ReadFile(filepath.Join(dir, "a.txt")); err == nil && strings.Contains(string(body), "X") {
			pump(tr, 2)
			if n := len(tab.openFiles); n == 0 {
				return
			}
		}
		time.Sleep(20 * time.Millisecond)
		pump(tr, 1)
	}
	t.Fatalf("Save & close never landed: %d tab(s) open", len(tab.openFiles))
}

// TestCmdChordSaves pins the window chord on ui.Cmd — Super on macOS,
// Ctrl elsewhere: the editor's focus must not eat the save.
func TestCmdChordSaves(t *testing.T) {
	tr, tab, dir := dirtyCodeTab(t)
	ft := tab.activeFileTab()
	tr.Key(ui.Cmd, ui.KeyS)
	deadline := time.Now().Add(slowWait(8 * time.Second))
	for time.Now().Before(deadline) {
		if !ft.dirty() {
			break
		}
		time.Sleep(20 * time.Millisecond)
		pump(tr, 1)
	}
	if ft.dirty() {
		t.Fatal("Cmd+S never saved the dirty code tab")
	}
	if body, err := os.ReadFile(filepath.Join(dir, "a.txt")); err != nil || !strings.Contains(string(body), "X") {
		t.Fatalf("Cmd+S never wrote the worktree: %v %q", err, body)
	}
}

// TestCmdChordClosesDirtyTab pins Cmd+W's close gate: a dirty tab asks
// before it goes, as the tab's own close button does.
func TestCmdChordClosesDirtyTab(t *testing.T) {
	tr, tab, _ := dirtyCodeTab(t)
	tr.Key(ui.Cmd, ui.KeyW)
	pump(tr, 3)
	if !app.confirmDirty {
		t.Fatal("Cmd+W closed a dirty tab without asking")
	}
	if n := len(tab.openFiles); n != 1 {
		t.Fatalf("Cmd+W closed the tab behind the dialog: %d open", n)
	}
	app.confirmDirty = false
}

// gateWriteBackend blocks the first WriteFile until released; later
// writes pass through.
type gateWriteBackend struct {
	repoBackend
	entered chan struct{}
	release chan struct{}
	once    sync.Once
}

func (g *gateWriteBackend) WriteFile(ctx context.Context, path string, content []byte) error {
	return g.WriteFileChecked(ctx, path, content, "")
}

func (g *gateWriteBackend) WriteFileChecked(ctx context.Context, path string, content []byte, expected string) error {
	g.once.Do(func() { close(g.entered) })
	<-g.release
	return g.repoBackend.WriteFileChecked(ctx, path, content, expected)
}

// TestReaderBinaryOpensHex checks the read-only hex face.
func TestReaderBinaryOpensHex(t *testing.T) {
	tr, tab, _ := openReaderEditor(t)
	readerPick(t, tr, tab, "assets/logo.bin")
	if tr.HasText("Binary file") {
		t.Fatalf("the old binary banner survived: %v", tr.Texts())
	}
	tab.mu.Lock()
	st := tab.readerEditor
	tab.mu.Unlock()
	if st == nil {
		t.Fatalf("the binary built no hex editor")
	}
	if !st.ReadOnly {
		t.Errorf("the hex editor is writable — the guard must not lie")
	}
	if !strings.HasPrefix(st.Buffer.String(), "00000000") {
		t.Errorf("the hex buffer does not start with an offset: %q", st.Buffer.String())
	}
}

// TestReaderEditorResetsWithDoc pins the reset rule (the readerListKey
// rule, the List's old law): a moved pick rebuilds the editor — a new
// doc never inherits the old one's scroll, and the fresh state starts
// at its top.
func TestReaderEditorResetsWithDoc(t *testing.T) {
	tr, tab, _ := openReaderEditor(t)
	readerPick(t, tr, tab, "long.log")
	st := tab.readerEditor
	if st == nil {
		t.Fatalf("the tall doc built no editor state")
	}
	// Park the view at the doc's tail (GoTo scrolls the caret in
	// view); the tail, not a mid line, keeps the park honest against
	// the viewport's own growth — the metrics batches keep widening it.
	st.GoTo(editor.Pos{Line: 39})
	pump(tr, 2)
	if st.ScrollY() <= 0 {
		t.Fatalf("the parked editor never scrolled: %v", st.ScrollY())
	}
	// The moved pick rebuilds: a new state, the scroll back at the top.
	readerPick(t, tr, tab, "hero.go")
	st2 := tab.readerEditor
	if st2 == nil || st2 == st {
		t.Fatalf("the doc switch kept the editor state: %v", st2 != nil)
	}
	pump(tr, 2)
	if got := st2.ScrollY(); got != 0 {
		t.Errorf("the new doc's editor opened scrolled to %v", got)
	}
}

// TestReaderWorktreeFirst checks worktree-first text and DiffBase.
func TestReaderWorktreeFirst(t *testing.T) {
	tr, tab, dir := openReaderEditor(t)
	doc := readerPick(t, tr, tab, "hero.go")
	if !doc.FromWorktree {
		t.Fatalf("hero.go landed without the worktree flag")
	}
	if want := "package hero\n\nimport \"fmt\"\n\n// the hero's own comment\nfunc hero(name string) string {\n\tfor i := 0; i < 3; i++ {\n\t\tfmt.Println(\"ring\", i)\n\t}\n\treturn \"the \" + name\n}\n"; doc.DiffBase != want {
		t.Errorf("the DiffBase is not HEAD's raw blob: %q", doc.DiffBase)
	}
	if got := tab.readerEditor.Buffer.String(); got != doc.DiffBase {
		t.Errorf("an untouched file's text drifted from its DiffBase:\n got %q\nwant %q", got, doc.DiffBase)
	}

	// An external edit: the worktree file changes on disk, a status
	// landing re-aims the reader, and the doc carries the new text
	// over the OLD DiffBase — the change bar's own raw material.
	if err := os.WriteFile(dir+"/hero.go", []byte(doc.DiffBase+"\n// an external edit\n"), 0o644); err != nil {
		t.Fatalf("write hero.go: %v", err)
	}
	go tab.loadStatus()
	deadline := time.Now().Add(slowWait(8 * time.Second))
	for time.Now().Before(deadline) {
		tab.mu.Lock()
		landed := tab.readerDoc == nil
		tab.mu.Unlock()
		if landed {
			break
		}
		pump(tr, 2)
	}
	doc = readerPick(t, tr, tab, "hero.go")
	if !doc.FromWorktree || !strings.Contains(doc.Lines[len(doc.Lines)-1], "an external edit") {
		t.Fatalf("the external edit never re-read: %+v", doc)
	}
	if doc.DiffBase == doc.Lines[len(doc.Lines)-1] || !strings.Contains(doc.DiffBase, "package hero") {
		t.Errorf("the DiffBase must stay HEAD's text: %q", doc.DiffBase[:32])
	}

	// The deleted-from-worktree pick falls back to the committed blob.
	if err := os.Remove(dir + "/hero.go"); err != nil {
		t.Fatalf("remove hero.go: %v", err)
	}
	go tab.loadStatus()
	pump(tr, 6)
	doc = readerPick(t, tr, tab, "hero.go")
	if doc.FromWorktree {
		t.Errorf("a deleted worktree file still claims the worktree flag")
	}
	if !strings.Contains(strings.Join(doc.Lines, "\n"), "package hero") {
		t.Errorf("the committed fallback lost the blob's text")
	}
	if doc.DiffBase != "" {
		t.Errorf("the committed fallback carries no DiffBase: %d bytes", len(doc.DiffBase))
	}
}

// TestReaderEditorSessionCompat: the tabRecord the session persists
// knows none of the editor's runtime state (never persisted — the
// editor state dies with the tab), so an old session.json — by
// construction of that JSON shape — loads exactly as before.
func TestReaderEditorSessionCompat(t *testing.T) {
	var schema struct {
		Tabs []tabRecord `json:"tabs"`
	}
	blob := `{"tabs":[{"path":"/tmp/r","view":"files","filesSel":"hero.go"}]}`
	if err := json.Unmarshal([]byte(blob), &schema); err != nil {
		t.Fatalf("an old session never decodes: %v", err)
	}
	if len(schema.Tabs) != 1 || schema.Tabs[0].FilesSel != "hero.go" {
		t.Fatalf("the old session's tab did not round-trip: %+v", schema)
	}
	encoded, err := json.Marshal(schema.Tabs[0])
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}
	for _, leak := range []string{"editor", "reader", "goto"} {
		if strings.Contains(strings.ToLower(string(encoded)), leak) {
			t.Errorf("the tabRecord leaks %q state into the session: %s", leak, encoded)
		}
	}
}

func TestTerminalSearchHealsAfterScroll(t *testing.T) {
	if _, err := exec.LookPath("bash"); err != nil {
		t.Skip("no shell on this machine")
	}
	resetAppState()
	dir := dumpGitRepo(t)
	if err := app.openTab(dir); err != nil {
		t.Fatalf("open: %v", err)
	}
	app.termOpen = true
	tr := ui.NewTester(app.view, 1100, 720)
	tr.SetDark(true)
	pump(tr, 8)
	tv := app.ensureTermView()
	if tv == nil || tv.Exited.Load() {
		t.Skip("no shell on this machine")
	}
	tv.SendText("printf 'needle here\\nfiller\\nneedle again\\n'\r")
	waitTermText(t, tv, "needle here")
	tv.OpenSearch()
	tv.RunsMu.Lock()
	// Write the binding AND the debounce's last-seen mark: this test
	// pins the epoch heal, not the 150ms typing timer (the timer would
	// rescan of its own accord and hide a stale table).
	tv.SearchEdit, tv.LastSeenEdit = "needle", "needle"
	tv.RunsMu.Unlock()
	tv.SearchRecalculate()
	pump(tr, 3)

	// Churn the grid: the shell prints enough lines to scroll the matches'
	// rows and renumber the table's lines.
	tv.SendText("seq 1 30\r")
	waitTermText(t, tv, "30")
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		pump(tr, 2)
		tv.RunsMu.Lock()
		healed := tv.SearchEpoch == tv.Surf.SearchEpoch()
		tv.RunsMu.Unlock()
		if healed {
			break
		}
	}
	tv.RunsMu.Lock()
	stamped, live := tv.SearchEpoch, tv.Surf.SearchEpoch()
	matches := append([]vt.GridMatch(nil), tv.SearchMatches...)
	tv.RunsMu.Unlock()
	if stamped != live {
		t.Fatalf("the hit table stayed stale: stamped %d, grid %d", stamped, live)
	}
	// Every match still in the viewport must sit on the query's own cells.
	off, _ := tv.Surf.ViewportStripe()
	grid := strings.Split(tv.GridText(), "\n")
	for _, m := range matches {
		v := int(m.Line) + off
		if v < 0 || v >= len(grid) {
			continue
		}
		line := []rune(grid[v])
		if int(m.EndCol) >= len(line) {
			continue
		}
		if got := string(line[m.StartCol : int(m.EndCol)+1]); got != "needle" {
			t.Errorf("the healed match at row %d col %d..%d reads %q, want %q",
				v, m.StartCol, m.EndCol, got, "needle")
		}
	}
}

func eSetup(t *testing.T, w, h int, dark bool, dir string) (*ui.Tester, *workspaceTab) {
	t.Helper()
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git not installed")
	}
	resetAppState()
	if err := app.openTab(dir); err != nil {
		t.Fatalf("open: %v", err)
	}
	tr := ui.NewTester(app.view, w, h)
	if dark {
		tr.SetDark(true)
	}
	pump(tr, 8)
	return tr, app.tab()
}

func eOverflowRepo(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	gitRun(t, dir, "init", "-q", "--initial-branch=main")
	gitRun(t, dir, "config", "user.name", "Charlie")
	gitRun(t, dir, "config", "user.email", "cha***@example.com")
	for i := 1; i <= 6; i++ {
		name := fmt.Sprintf("tab-overflow-fixture-row-%02d-with-a-long-name.go", i)
		if err := writeWorktreeFile(dir+"/"+name, fmt.Sprintf("package over\n\nfunc row%d() {}\n", i)); err != nil {
			t.Fatal(err)
		}
	}
	gitRun(t, dir, "add", "-A")
	gitRun(t, dir, "commit", "-q", "-m", "the overflow fixture")
	return dir
}

func eOverflowNames() []string {
	out := make([]string, 0, 6)
	for i := 1; i <= 6; i++ {
		out = append(out, fmt.Sprintf("tab-overflow-fixture-row-%02d-with-a-long-name.go", i))
	}
	return out
}

func eRunSpan(img *image.RGBA, y, x0, x1 int, bgRef [3]int, tol, mergepx int, banner string) []string {
	var runs []string
	start, last := -1, -1
	flush := func(end int) {
		if start >= 0 {
			runs = append(runs, fmt.Sprintf("%s y=%d x=%d..%d (w %d)", banner, y, start, end, end-start+1))
			start = -1
		}
	}
	for x := x0; x <= x1; x++ {
		c := img.RGBAAt(x, y)
		r, g, b := int(c.R), int(c.G), int(c.B)
		d := max(abs(r-bgRef[0]), max(abs(g-bgRef[1]), abs(b-bgRef[2])))
		if d > tol {
			if start >= 0 && x-last > mergepx {
				flush(last)
			}
			if start < 0 {
				start = x
			}
			last = x
		}
	}
	flush(last)
	return runs
}

func abs(v int) int {
	if v < 0 {
		return -v
	}
	return v
}

func ePixel(img *image.RGBA, x, y int) [3]int {
	c := img.RGBAAt(x, y)
	return [3]int{int(c.R), int(c.G), int(c.B)}
}

func eChanDelta(a, b [3]int) int {
	return max(abs(a[0]-b[0]), max(abs(a[1]-b[1]), abs(b[2]-a[2])))
}

func runsToX(runline string) int {
	var x int
	for i := 0; i+2 < len(runline); i++ {
		if runline[i] == ' ' && runline[i+1:i+3] == "x=" {
			fmt.Sscanf(runline[i+3:], "%d", &x)
			return x
		}
	}
	return x
}

func eWaitEd(t *testing.T, tr *ui.Tester, tab *workspaceTab, path string) *fileTab {
	t.Helper()
	deadline := time.Now().Add(slowWait(8 * time.Second))
	for time.Now().Before(deadline) {
		for i := range tab.openFiles {
			ft := &tab.openFiles[i]
			if ft.path == path && ft.ed != nil {
				pump(tr, 2)
				return ft
			}
		}
		pump(tr, 2)
	}
	t.Fatalf("the reader never landed an editor for %q", path)
	return nil
}

func eWaitTreeListed(t *testing.T, tr *ui.Tester, tab *workspaceTab, dir string) {
	t.Helper()
	deadline := time.Now().Add(slowWait(8 * time.Second))
	for time.Now().Before(deadline) {
		_, loaded, _, failed := tab.treeListing(dir)
		if failed {
			t.Fatalf("TreeDir %q failed", dir)
		}
		if loaded {
			pump(tr, 2)
			return
		}
		pump(tr, 2)
	}
	t.Fatalf("TreeDir %q never landed", dir)
}

func eWaitReaderDoc(t *testing.T, tr *ui.Tester, tab *workspaceTab, path string) {
	t.Helper()
	deadline := time.Now().Add(slowWait(8 * time.Second))
	for time.Now().Before(deadline) {
		tab.mu.Lock()
		doc, key := tab.readerDoc, tab.readerKey
		tab.mu.Unlock()
		if doc != nil && doc.Path == path && len(key) > len(path) && key[len(key)-len(path):] == path {
			pump(tr, 2)
			return
		}
		pump(tr, 2)
	}
	t.Fatalf("the reader never landed %q", path)
}

func TestProbeEdtTabOverflow(t *testing.T) {
	names := eOverflowNames()
	for _, dark := range []bool{false, true} {
		for _, w := range []int{1100, 900} {
			theme := "light"
			if dark {
				theme = "dark"
			}
			t.Run(fmt.Sprintf("%s-w%d", theme, w), func(t *testing.T) {
				tr, tab := eSetup(t, w, 720, dark, eOverflowRepo(t))
				for _, n := range names {
					app.openCodeTab(tab, n)
				}
				pump(tr, 10)
				card := mustFind(t, tr, "reader pane")
				t.Logf("E1 %s w%d: card=%s (plate right inner x=%.0f)", theme, w, pRect(card), card.X+card.W-1)
				var chipMidY int
				for _, n := range names {
					chip, ok := tr.Find(n)
					hi, _ := tr.Find("Close " + n)
					if !ok {
						t.Logf("E1 %s w%d: chip %q NOT FOUND", theme, w, n)
						continue
					}
					t.Logf("E1 %s w%d: chip %-46s rect=%s close=%s right-overhang=%.1f",
						theme, w, n, pRect(chip), pRect(hi), chip.X+chip.W-(card.X+card.W-1))
					chipMidY = int(chip.Y + chip.H/2)
				}
				if chipMidY == 0 {
					return
				}
				img := tr.Image()
				plateRight := int(card.X+card.W) - 1
				lo := int(card.Y+card.H) - 30
				ink := 0
				for x := plateRight + 1; x < w; x++ {
					top := ePixel(img, x, chipMidY)
					bot := ePixel(img, x, lo)
					if eChanDelta(top, bot) > 25 {
						if ink == 0 {
							t.Logf("E1 %s w%d: first ink column past the plate: x=%d d=%d", theme, w, x, eChanDelta(top, bot))
						}
						ink++
					}
				}
				t.Logf("E1 %s w%d: ink columns beyond plate right edge: %d", theme, w, ink)
			})
		}
	}
}

func TestProbeEdtChipSeat(t *testing.T) {
	for _, dark := range []bool{false, true} {
		theme := "light"
		if dark {
			theme = "dark"
		}
		t.Run(theme, func(t *testing.T) {
			tr, tab := eSetup(t, 1100, 720, dark, dumpGitRepo(t))
			app.openCodeTab(tab, "main.go")
			app.openCodeTab(tab, "feature.go")
			pump(tr, 10)
			card := mustFind(t, tr, "reader pane")
			chipUsed := false
			for _, n := range []string{"main.go", "feature.go"} {
				chip, ok := tr.Find(n)
				if !ok || chip.H != 28 {
					t.Logf("E2 %s: chip %q not found or not a chip: %v", theme, n, pRect(chip))
					continue
				}
				chipUsed = true
				t.Logf("E2 %s: card=%s chip %s: chipY-cardY=%.1f (top seat would read 1; centered would read 5) belowAir=%0.1f",
					theme, pRect(card), pRect(chip), chip.Y-card.Y, card.Y+37-(chip.Y+chip.H))
			}
			if !chipUsed {
				return
			}
			img := tr.Image()
			for _, dy := range []int{7, 14} {
				y := int(card.Y+1) + dy
				bg := ePixel(img, int(card.X+card.W)-30, y)
				runs := eRunSpan(img, y, int(card.X), int(card.X+card.W)-1, bg, 12, 2, "E2 band")
				for _, r := range runs {
					t.Logf("E2 %s: %s", theme, r)
				}
			}
		})
	}
}

func TestProbeEdtXLabelEcho(t *testing.T) {
	names := eOverflowNames()
	tr, tab := eSetup(t, 1100, 720, false, eOverflowRepo(t))
	n := names[0]
	app.openCodeTab(tab, n)
	pump(tr, 10)
	ft := eWaitEd(t, tr, tab, n)
	card := mustFind(t, tr, "reader pane")
	chip := mustFind(t, tr, n)
	hit := mustFind(t, tr, "Close "+n)
	t.Logf("E3: card=%s chip=%s hit=%s (chip right %.0f, hit right %.0f, hit-chipRight=%.1f)",
		pRect(card), pRect(chip), pRect(hit), chip.X+chip.W, hit.X+hit.W, chip.X+chip.W-(hit.X+hit.W))
	img := tr.Image()
	bg := ePixel(img, int(card.X+card.W)-30, int(chip.Y+14))
	for _, r := range eRunSpan(img, int(chip.Y+14), int(chip.X), int(chip.X+chip.W)-1, bg, 12, 2, "E3 label band") {
		t.Logf("E3: %s", r)
	}
	for _, r := range eRunSpan(img, int(hit.Y+14), int(hit.X), int(hit.X+hit.W)-1, bg, 12, 0, "E3 x-hit") {
		t.Logf("E3: %s", r)
	}
	tr.Move(5, 700)
	pump(tr, 2)
	ft.ed.Buffer.Set(ft.ed.Buffer.String() + "\n// probe edit\n")
	pump(tr, 4)
	pump(tr, 4)
	t.Logf("E3: after edit dirty=%v", ft.dirty())
	img2 := tr.Image()
	bg2 := ePixel(img2, int(card.X+card.W)-30, int(chip.Y+14))
	for _, r := range eRunSpan(img2, int(hit.Y+14), int(hit.X)-2, int(hit.X+hit.W)+1, bg2, 12, 2, "E3 dot band") {
		t.Logf("E3: %s", r)
	}
}

func TestProbeEdtTreeHover(t *testing.T) {
	tr, tab := eSetup(t, 1100, 720, false, filesDumpRepo(t))
	tab.viewSel = viewFiles
	pump(tr, 6)
	eWaitTreeListed(t, tr, tab, "")
	row, ok := tr.Find("code.go")
	if !ok {
		t.Fatalf("E4: tree row %q never showed: texts %v", "code.go", tr.Texts())
	}
	probeX, probeY := int(row.X)+3, int(row.Y+row.H/2)
	pump(tr, 2)
	img := tr.Image()
	before := ePixel(img, probeX, probeY)
	tr.Move(float32(probeX)+8, float32(probeY))
	pump(tr, 4)
	img = tr.Image()
	after := ePixel(img, probeX, probeY)
	verdict := "NO hover wash"
	if eChanDelta(before, after) > 4 {
		verdict = "hover wash paints"
	}
	t.Logf("E4: row=%s probe=(%d,%d) before=%v after=%v delta=%d -> %s",
		pRect(row), probeX, probeY, before, after, eChanDelta(before, after), verdict)
	tr.ClickAt(row.X+row.W/2, row.Y+row.H/2)
	pump(tr, 6)
	img = tr.Image()
	picked := ePixel(img, probeX, probeY)
	t.Logf("E4: picked wash=%v delta-vs-rest=%d (sunken2 claim)", picked, eChanDelta(picked, before))
}

func TestProbeEdtTreeIndentGrid(t *testing.T) {
	tr, tab := eSetup(t, 1100, 720, false, filesDumpRepo(t))
	tab.viewSel = viewFiles
	pump(tr, 6)
	eWaitTreeListed(t, tr, tab, "")
	if src, ok := tr.Find("src"); ok {
		tr.ClickAt(src.X+src.W/2, src.Y+src.H/2)
		eWaitTreeListed(t, tr, tab, "src")
	} else {
		t.Fatalf("E5: the src row never showed")
	}
	pump(tr, 6)
	img := tr.Image()
	for _, name := range []string{"code.go", "src", "main.go", "highlight.go", "nihon.md"} {
		r, ok := tr.Find(name)
		if !ok {
			t.Logf("E5: row %q not found", name)
			continue
		}
		bg := ePixel(img, int(r.X)+2, int(r.Y+r.H/2))
		runs := eRunSpan(img, int(r.Y+r.H/2), int(r.X), int(r.X)+120, bg, 12, 3, "E5 level probe")
		first := "(no ink in 120px)"
		if len(runs) > 0 {
			first = runs[0]
		}
		t.Logf("E5: %-13s row=%s bg=%v %s", name, pRect(r), bg, first)
	}
}

func TestProbeEdtGutterLedger(t *testing.T) {
	tr, tab := eSetup(t, 1100, 720, false, filesDumpRepo(t))
	code := "code.go"
	app.openCodeTab(tab, code)
	eWaitReaderDoc(t, tr, tab, code)
	pump(tr, 6)
	card := mustFind(t, tr, "reader pane")
	t.Logf("E8: card=%s", pRect(card))
	img := tr.Image()
	for y := int(card.Y) + 38; y < int(card.Y)+120; y++ {
		bg := ePixel(img, int(card.X)+2, y)
		runs := eRunSpan(img, y, int(card.X)+1, int(card.X)+400, bg, 12, 0, "E8")
		if len(runs) > 0 {
			for _, r := range runs {
				t.Logf("E8: %s", r)
			}
		}
	}
}

func TestProbeEdtPaddingLedger(t *testing.T) {
	tr, tab := eSetup(t, 1100, 720, false, filesDumpRepo(t))
	md := "docs/deep/book.md"
	app.openCodeTab(tab, md)
	eWaitReaderDoc(t, tr, tab, md)
	pump(tr, 6)
	card := mustFind(t, tr, "reader pane")
	img := tr.Image()
	firstInkY := -1
	for y := int(card.Y) + 38; y < int(card.Y)+140; y++ {
		bg := ePixel(img, int(card.X)+2, y)
		runs := eRunSpan(img, y, int(card.X)+1, int(card.X)+260, bg, 12, 2, "E6 md")
		if len(runs) > 0 {
			firstInkY = y
			x := runsToX(runs[0])
			t.Logf("E6 markdown: first ink %s (leftInset=%.0f from plate inner %d; topInset=%.0f)",
				runs[0], float32(x)-(card.X+1), int(card.X)+1, float32(y)-card.Y)
			break
		}
	}
	if firstInkY < 0 {
		t.Logf("E6 markdown: no ink in the first 100px below the band (card=%s)", pRect(card))
	}
	code := "code.go"
	app.openCodeTab(tab, code)
	eWaitReaderDoc(t, tr, tab, code)
	pump(tr, 6)
	card = mustFind(t, tr, "reader pane")
	img = tr.Image()
	for y := int(card.Y) + 38; y < int(card.Y)+140; y++ {
		bg := ePixel(img, int(card.X)+2, y)
		runs := eRunSpan(img, y, int(card.X)+1, int(card.X)+260, bg, 12, 2, "E6 ed")
		if len(runs) > 0 {
			t.Logf("E6 editor: first ink %s (leftInset=%.0f from plate inner %d; topInset=%.0f)",
				runs[0], float32(runsToX(runs[0]))-(card.X+1), int(card.X)+1, float32(y)-card.Y)
			break
		}
	}
	empty := "empty.txt"
	app.openCodeTab(tab, empty)
	eWaitReaderDoc(t, tr, tab, empty)
	pump(tr, 6)
	card = mustFind(t, tr, "reader pane")
	img = tr.Image()
	for y := int(card.Y) + 38; y < int(card.Y)+140; y++ {
		bg := ePixel(img, int(card.X)+2, y)
		runs := eRunSpan(img, y, int(card.X)+1, int(card.X)+400, bg, 12, 2, "E6 note")
		if len(runs) > 0 {
			t.Logf("E6 empty note: first ink %s (leftInset=%.0f, bannerPad claim 16; topInset=%.0f)",
				runs[0], float32(runsToX(runs[0]))-(card.X+1), float32(y)-card.Y)
			break
		}
	}
}

func TestProbeEdtDpr2Band(t *testing.T) {
	tr, tab := eSetup(t, 1100, 720, false, dumpGitRepo(t))
	tr.SetScale(2)
	pump(tr, 8)
	ref, refOK := tr.Find("diff pane")
	app.openCodeTab(tab, "main.go")
	pump(tr, 10)
	card := mustFind(t, tr, "reader pane")
	img := tr.Image()
	sc := 2
	t.Logf("E7 dpr2: bandless ref=%v ok=%v card=%s", pRect(ref), refOK, pRect(card))
	for _, k := range []int{1, 2, 3, 4, 6, 8, 12, 16, 20} {
		d := k * sc
		banded := pH(img.RGBAAt(int(card.X*float32(sc))+d, int(card.Y*float32(sc))+sc))
		if refOK {
			ble := pH(img.RGBAAt(int(ref.X*float32(sc))+d, int(ref.Y*float32(sc))+sc))
			t.Logf("E7 dpr2: corner dx=%2ddev banded=%s bandless(ref)=%s parity=%v", k, banded, ble, banded == ble)
		} else {
			t.Logf("E7 dpr2: corner dx=%2ddev banded=%s", k, banded)
		}
	}
	tk := tokens(false)
	for _, dy := range []int{40, 44, 48} {
		hx := pH(img.RGBAAt(int(card.X*float32(sc))+2*sc, int(card.Y*float32(sc))+dy*sc))
		t.Logf("E7 dpr2: gutter col x+2dev y+%d: %s (surface=%s)", dy, hx, pCol(tk.Surface))
	}
}

func editorChainRepo(t *testing.T) string {
	t.Helper()
	var legal, license string
	for i := range 12 {
		legal += "## Section " + string(rune('A'+i)) + "\n\n" +
			"This paragraph exists to make the preview longer than the paper, so the\n" +
			"scrollbar lane and its surrounding gutter are part of the shot.\n\n"
	}
	for i := range 120 {
		license += "Clause " + string(rune('A'+i%26)) + ": the terms and conditions for use,\n" +
			"reproduction, and distribution as defined by this document.\n\n"
	}
	return scratchGitRepo(t, map[string]string{
		"LEGAL.md": `# Legal Disclaimer

Within this source code, the comments in Chinese shall be the original,
governing version. Any comment in other languages are for reference only.

## Third-Party Notices

### FluentUI System Icons

The web UI embeds the FluentUI System Icons Regular webfont.

- License: MIT
- Copyright (c) Microsoft Corporation
- Source: https://github.com/microsoft/fluentui-system-icons

` + legal + `Permission is hereby granted, free of charge, to any person obtaining a copy
of this software and associated documentation files (the "Software"), to deal
in the Software without restriction, including without limitation the rights
to use, copy, modify, merge, publish, distribute, sublicense, and/or sell
copies of the Software.
`,
		"LICENSE": license,
		"main.go": "package main\n\nfunc main() {}\n",
	})
}

func editorChainOpen(t *testing.T, dark bool, w, h int) (*ui.Tester, *workspaceTab) {
	t.Helper()
	resetAppState()
	dir := editorChainRepo(t)
	if err := app.openTab(dir); err != nil {
		t.Fatalf("open: %v", err)
	}
	tr := ui.NewTester(app.view, w, h)
	tr.SetDark(dark)
	app.tab().viewSel = viewFiles
	pump(tr, 8)
	return tr, app.tab()
}

// editorChainWait pumps until cond holds or the deadline passes.
func editorChainWait(t *testing.T, tr *ui.Tester, what string, cond func() bool) {
	t.Helper()
	deadline := time.Now().Add(slowWait(8 * time.Second))
	for time.Now().Before(deadline) {
		if cond() {
			return
		}
		pump(tr, 2)
	}
	t.Fatalf("never landed: %s (texts %v)", what, tr.Texts())
}

func editorChainCrop(t *testing.T, tr *ui.Tester, name string, r ui.Rect, zoom int) {
	t.Helper()
	img := tr.Image()
	x0, y0 := int(r.X), int(r.Y)
	x1, y1 := int(r.X+r.W), int(r.Y+r.H)
	if x0 < 0 {
		x0 = 0
	}
	if y0 < 0 {
		y0 = 0
	}
	if x1 > img.Rect.Dx() {
		x1 = img.Rect.Dx()
	}
	if y1 > img.Rect.Dy() {
		y1 = img.Rect.Dy()
	}
	sub := image.NewRGBA(image.Rect(0, 0, x1-x0, y1-y0))
	draw.Draw(sub, sub.Bounds(), img, image.Pt(x0, y0), draw.Src)
	big := image.NewRGBA(image.Rect(0, 0, (x1-x0)*zoom, (y1-y0)*zoom))
	for y := 0; y < (y1-y0)*zoom; y++ {
		for x := 0; x < (x1-x0)*zoom; x++ {
			big.SetRGBA(x, y, sub.RGBAAt(x/zoom, y/zoom))
		}
	}
	out := "../../bin/crane"
	if err := os.MkdirAll(out, 0o755); err != nil {
		t.Fatal(err)
	}
	f, err := os.Create(out + "/" + name + ".png")
	if err != nil {
		t.Fatal(err)
	}
	if err := png.Encode(f, big); err != nil {
		t.Fatal(err)
	}
	if err := f.Close(); err != nil {
		t.Fatal(err)
	}
}

// TestProbeEditorChainMarkdown reproduces the report's first screenshot:
// LEGAL.md active (rendered preview) beside LICENSE inactive, at the
// real window's 2004×834. It logs the card/tab/paper rects and saves a
// 4× top-left crop of the active tab.
func TestProbeEditorChainMarkdown(t *testing.T) {
	for _, dark := range []bool{false, true} {
		t.Run(themeName(dark), func(t *testing.T) {
			tr, tab := editorChainOpen(t, dark, 2004, 834)
			app.openCodeTab(tab, "LEGAL.md")
			app.openCodeTab(tab, "LICENSE")
			app.activateFileTab(tab, 1) // LEGAL.md Preview active
			editorChainWait(t, tr, "markdown preview", func() bool {
				return tr.HasText("Legal Disclaimer")
			})
			pump(tr, 4)
			name := "probe-editor-chain-md-" + themeName(dark)
			probeShot(t, tr, name)
			card := mustFind(t, tr, "reader pane")
			label := mustFind(t, tr, "LEGAL.md")
			closeX := mustFind(t, tr, "Close LEGAL.md Preview")
			paper := mustFind(t, tr, "content sheet")
			img := tr.Image()
			body := img.RGBAAt(int(paper.X+paper.W/2), int(paper.Y+paper.H/2))
			frame := img.RGBAAt(int(paper.X+2), int(paper.Y+2))
			t.Logf("%s card=%v label=%v close=%v paper=%v body=%v frame=%v surface=%v sunken=%v image=%v",
				themeName(dark), card, label, closeX, paper, body, frame, tokens(dark).Surface, tokens(dark).Sunken, img.Rect)
			// The active tab's top-left corner + the shelf band above it.
			corner := ui.Rect{X: card.X, Y: card.Y, W: 260, H: 60}
			editorChainCrop(t, tr, name+"-corner", corner, 4)
			// The close × at the chip's right edge.
			editorChainCrop(t, tr, name+"-close",
				ui.Rect{X: closeX.X - 40, Y: closeX.Y - 14, W: 90, H: 50}, 6)
			// The close's hover wash: a ghost control answers the pointer
			// with the 120ms hairline chase.
			tr.Move(closeX.X+closeX.W/2, closeX.Y+closeX.H/2)
			tr.Advance(300 * time.Millisecond)
			pump(tr, 3)
			hi := tr.Image()
			wash := hi.RGBAAt(int(closeX.X)+2, int(closeX.Y)+2)
			t.Logf("%s close hover: tile=%v hairline=%v surface=%v",
				themeName(dark), wash, tokens(dark).Hairline, tokens(dark).Surface)
			editorChainCrop(t, tr, name+"-close-hover",
				ui.Rect{X: closeX.X - 40, Y: closeX.Y - 14, W: 90, H: 50}, 6)
		})
	}
}

// TestProbeEditorChainSource reproduces the report's second screenshot:
// LICENSE active in the editable source face, with the paper/canvas
// gutter at the right edge and the scrollbar lane. It logs the paper and
// samples the gutter ink.
func TestProbeEditorChainSource(t *testing.T) {
	for _, dark := range []bool{false, true} {
		t.Run(themeName(dark), func(t *testing.T) {
			tr, tab := editorChainOpen(t, dark, 2004, 834)
			app.openCodeTab(tab, "LEGAL.md")
			app.openCodeTab(tab, "LICENSE")
			editorChainWait(t, tr, "LICENSE editor", func() bool {
				ft := &tab.openFiles[2]
				return ft.ed != nil && ft.ed.Buffer.Len() > 100
			})
			pump(tr, 4)
			paper := mustFind(t, tr, "content sheet")
			// Hover the editor's right side so mygo reveals the scrollbar
			// (the report's shot was taken with the pointer in the body).
			tr.Move(paper.X+paper.W-24, paper.Y+200)
			pump(tr, 3)
			name := "probe-editor-chain-src-" + themeName(dark)
			probeShot(t, tr, name)
			card := mustFind(t, tr, "reader pane")
			tk := tokens(dark)
			img := tr.Image()
			// The canvas' own right edge vs the paper's right edge: the
			// 8px band between them is the reported "shadow".
			xCanvas := int(paper.X + paper.W - 8)
			yMid := int(paper.Y + paper.H/2)
			canvas := img.RGBAAt(xCanvas-2, yMid)
			band := img.RGBAAt(xCanvas+2, yMid)
			paperPx := img.RGBAAt(int(paper.X+paper.W)-2, yMid)
			// The scrollbar lane's colors top to bottom (thumb vs track).
			var lane []string
			for dy := 20; dy < 160; dy += 20 {
				lane = append(lane, fmt.Sprintf("%d:%v", dy, img.RGBAAt(xCanvas-5, int(paper.Y)+dy)))
			}
			t.Logf("%s card=%v paper=%v canvas=%v(right-2) band=%v(right+2) paperEdge=%v surface=%v sunken=%v codeBg=%v lane=%v",
				themeName(dark), card, paper, canvas, band, paperPx, tk.Surface, tk.Sunken, tk.CodeBg, lane)
			right := ui.Rect{X: paper.X + paper.W - 80, Y: paper.Y, W: 80, H: 320}
			editorChainCrop(t, tr, name+"-right", right, 5)
		})
	}
}

// TestEditorFramePins checks the full-height tab face and close seat.
func TestEditorFramePins(t *testing.T) {
	for _, dark := range []bool{false, true} {
		t.Run(themeName(dark), func(t *testing.T) {
			tk := tokens(dark)
			sz := sizes()
			tr, tab := editorChainOpen(t, dark, 2004, 834)
			app.openCodeTab(tab, "LEGAL.md")
			app.openCodeTab(tab, "LICENSE")
			app.activateFileTab(tab, 0) // the source seat, first seat active
			editorChainWait(t, tr, "source editor", func() bool {
				ft := &tab.openFiles[0]
				return ft.ed != nil && ft.ed.Buffer.Len() > 100
			})
			pump(tr, 4)

			card := mustFind(t, tr, "reader pane")
			closeX := mustFind(t, tr, "Close LEGAL.md")
			// The close hit centers in the full-height face: its top is
			// one card hairline + (39 − 22)/2 below the card's outer top.
			wantTop := card.Y + sz.HairlineW + (sz.TabRowH-sz.TabCloseHit)/2
			if d := closeX.Y - wantTop; d < -0.5 || d > 0.5 {
				t.Errorf("%s: close hit top %.1f, want %.1f (centered in the full-height face)",
					themeName(dark), closeX.Y, wantTop)
			}
			// The seat top is the card's content line; the face begins
			// there, not 8px lower.
			seatTop := closeX.Y - (sz.TabRowH-sz.TabCloseHit)/2
			if d := seatTop - (card.Y + sz.HairlineW); d < -0.5 || d > 0.5 {
				t.Errorf("%s: tab face top %.1f, want the card content line %.1f",
					themeName(dark), seatTop, card.Y+sz.HairlineW)
			}
			img := tr.Image()
			faceX := int(closeX.X) - 40
			if got := img.RGBAAt(faceX, int(card.Y)+2); !pxIs(got, tk.Surface) {
				t.Errorf("%s: the face's top row reads %v, want the plane %v (shelf band above it?)",
					themeName(dark), got, tk.Surface)
			}
			// The close's ghost hover wash: the tile leaves the plane's ink.
			tr.Move(closeX.X+closeX.W/2, closeX.Y+closeX.H/2)
			tr.Advance(300 * time.Millisecond)
			pump(tr, 3)
			hi := tr.Image()
			if got := hi.RGBAAt(int(closeX.X)+3, int(closeX.Y)+11); pxIs(got, tk.Surface) {
				t.Errorf("%s: the close × shows no hover wash (tile reads the plane)", themeName(dark))
			}
			// The source face: the canvas paints the card plane now (the
			// active tab's surface continues), so the old 8px sunken
			// gutter beside the scrollbar is gone.
			app.activateFileTab(tab, 2) // LICENSE
			editorChainWait(t, tr, "LICENSE editor", func() bool {
				ft := &tab.openFiles[2]
				return ft.ed != nil && ft.ed.Buffer.Len() > 100
			})
			pump(tr, 4)
			paper := mustFind(t, tr, "content sheet")
			img = tr.Image()
			for _, at := range [][2]int{
				{int(paper.X+paper.W) - 6, int(paper.Y + paper.H/2)},
				{int(paper.X+paper.W) - 6, int(paper.Y) + 12},
			} {
				if got := img.RGBAAt(at[0], at[1]); !pxIs(got, tk.Surface) {
					t.Errorf("%s: canvas at %v reads %v, want the card plane %v (the tab/editor merge)",
						themeName(dark), at, got, tk.Surface)
				}
			}
		})
	}
}
