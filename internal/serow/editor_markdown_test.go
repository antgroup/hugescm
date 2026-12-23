package serow

import (
	"image/png"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/antgroup/hugescm/internal/session"
	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/editor"
)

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
	tr := ui.NewTester(app.view, float32(1100), float32(720))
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
		wt.selPath = "docs/rfcs/serow-files-spec.md"
		wt.mu.Unlock()
		app.invalidate()
		pump(tr, 8)
	}
	// The rendered surface's own voices: the spec's heading, its list
	// item and its code — the parse really painted (the PNG self-check
	// rides the same shutter).
	if !tr.HasText("the files spec") || !tr.HasText("headings and lists") {
		t.Errorf("the rendered reader lost the spec's own words: %v", tr.Texts())
	}
	if shotsEnabled() {
		settleShot(tr)
		if f, err := os.Create("../../bin/serow/markdown-reader.png"); err != nil {
			t.Fatal(err)
		} else {
			if err := png.Encode(f, tr.Image()); err != nil {
				t.Fatal(err)
			}
			if err := f.Close(); err != nil {
				t.Fatal(err)
			}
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
			if got == filepath.Join("docs", "rfcs", "serow-lane-spec.md") {
				break
			}
			// The rendered line is one text node; the link is a run in it,
			// so click within the link's span (the line's tail) rather than
			// looking the run up as its own label.
			const line = "The sibling lives at the lane spec."
			const link = "the lane spec"
			var linkX float32
			ui.NewTester(func() {
				c := ui.Current()
				attrs := style.FontSize(sizes().BodySize)
				linkX = c.ShapeText(line[:strings.Index(line, link)], attrs, 0).Width +
					c.ShapeText(link, attrs, 0).Width/2
			}, 10, 10)
			r, ok := tr.Find(line)
			if !ok {
				continue
			}
			tr.ClickAt(ui.Point{X: r.X + linkX, Y: r.Y + r.H/2})
		}
		wt.mu.Lock()
		got := wt.selPath
		wt.mu.Unlock()
		if got != filepath.Join("docs", "rfcs", "serow-lane-spec.md") {
			t.Errorf("the relative link landed %q, want the sibling", got)
		}
	}
	// A plain text file opens in the editor, not the rendered face.
	if wt := app.tab(); wt != nil {
		wt.mu.Lock()
		wt.selPath = "plain.txt"
		wt.mu.Unlock()
		app.invalidate()
		waitReaderDoc(t, tr, wt, "plain.txt")
		pump(tr, 2)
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
	tr := ui.NewTester(app.view, float32(1100), float32(720))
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
	app.invalidate()
	pump(tr, 8)
	if !tr.HasText("Front matter") {
		t.Fatalf("the front matter block never showed: %v", tr.Texts())
	}
	if !tr.HasText("after the fence") {
		t.Errorf("the body after the fence went missing: %v", tr.Texts())
	}
	// Closed at first; its header opens the metadata.
	if r, ok := tr.Find("Front matter"); ok {
		tr.ClickAt(ui.Point{X: r.X + 20, Y: r.Y + r.H/2})
	}
	pump(tr, 6)
	if !tr.HasText("title: the front matter") {
		t.Errorf("the block never opened onto the YAML: %v", tr.Texts())
	}
}

func TestMarkdownDualTabs(t *testing.T) {
	tr, tab, _ := openTabFlow(t)
	app.openCodeTab(tab, "docs/book.md")
	pump(tr, 6)

	// The source opens alone: the preview is the user's choice.
	tab.mu.Lock()
	n, act := len(tab.openFiles), tab.activeFile
	src := tab.openFiles[0]
	tab.mu.Unlock()
	if n != 1 || act != 0 {
		t.Fatalf("the markdown open wrote %d tabs, active %d", n, act)
	}
	if src.kind != fileCode || src.path != "docs/book.md" {
		t.Errorf("seat 0 = %+v, want the source", src)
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

	// The toggle opens the rendered sibling right after the source.
	app.toggleMarkdownPreview(tab, "docs/book.md")
	pump(tr, 6)
	tab.mu.Lock()
	n, act = len(tab.openFiles), tab.activeFile
	prev := tab.openFiles[1]
	tab.mu.Unlock()
	if n != 2 || act != 1 {
		t.Fatalf("the preview toggle wrote %d tabs, active %d", n, act)
	}
	if prev.kind != filePreview || prev.path != "docs/book.md" {
		t.Errorf("seat 1 = %+v, want the preview", prev)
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
	pump(tr, 6)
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
	tr := ui.NewTester(app.view, float32(1100), float32(720))
	tr.SetDark(true)
	if err := writeSessionData(session.Data{
		View: viewNames[viewFiles],
		Tabs: []session.TabRecord{{
			Path: dir, View: viewNames[viewFiles],
			OpenFiles: []session.OpenFile{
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
	// The preview seat still renders the live buffer once asked for.
	app.toggleMarkdownPreview(tab, "docs/book.md")
	pump(tr, 6)
	if !tr.HasText("XYZ") {
		t.Errorf("the preview never rendered the typed edit: %v", tr.Texts())
	}
}

// TestMarkdownSourceContinuation pins the reader's Markdown source seat:
// the state serow builds from editor.LanguageFor(path) must be a real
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

// TestMarkdownAnchorLinkScrollsPreview pins beta15's deferred link
// handling: mdLink returns false for a bare #anchor, so the markdown view
// scrolls its own preview to the heading instead of the click dying.
func TestMarkdownAnchorLinkScrollsPreview(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git not installed")
	}
	resetAppState()
	dir := scratchGitRepo(t, map[string]string{
		"guide.md": "[Go to end](#the-end)\n\n# Top\n\n" +
			strings.Repeat("a filler paragraph before the destination.\n\n", 40) +
			"# The End\n\nYou got here.\n",
	})
	if err := app.openTab(dir); err != nil {
		t.Fatalf("open: %v", err)
	}
	tr := ui.NewTester(app.view, float32(1100), float32(720))
	tr.SetDark(true)
	pump(tr, 6)
	wt := app.tab()
	if wt == nil {
		t.Fatal("no tab")
	}
	wt.mu.Lock()
	wt.viewSel = viewFiles
	wt.selPath = "guide.md"
	wt.mu.Unlock()
	app.invalidate()
	markdownWait(t, tr, "rendered guide", func() bool { return tr.HasText("Go to end") })
	before := scrollY(&wt.readerMdSc)
	r, ok := tr.Find("Go to end")
	if !ok {
		t.Fatalf("anchor link never showed: %v", tr.Texts())
	}
	tr.ClickAt(ui.Point{X: r.X + 20, Y: r.Y + r.H/2})
	deadline := time.Now().Add(slowWait(4 * time.Second))
	for time.Now().Before(deadline) && scrollY(&wt.readerMdSc) <= before {
		pump(tr, 2)
	}
	if got := scrollY(&wt.readerMdSc); got <= before {
		t.Fatalf("the anchor link did not scroll the preview: Y=%.1f (was %.1f)", got, before)
	}
	wt.mu.Lock()
	sel := wt.selPath
	wt.mu.Unlock()
	if sel != "guide.md" {
		t.Fatalf("the anchor link changed the reader path to %q", sel)
	}
	if app.mdLink("#the-end") {
		t.Fatal("mdLink claims a bare #anchor")
	}
}
