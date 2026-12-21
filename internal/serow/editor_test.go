package serow

// editor_test.go covers the editor, reader and media surfaces.

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"github.com/antgroup/hugescm/internal/serow/files"
	"github.com/antgroup/hugescm/internal/serow/git"
	"github.com/antgroup/hugescm/modules/vt"
)

// markdownReaderRepo builds a fixture with relative links.
func markdownReaderRepo(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	gitRun(t, dir, "init", "-q", "--initial-branch=main")
	gitRun(t, dir, "config", "user.name", "Charlie")
	gitRun(t, dir, "config", "user.email", "c@z")
	spec := "# the files spec\n\nThe reader renders CommonMark:\n\n- headings and lists\n- **bold** and `code`\n\n## code\n\n```go\nfunc f() { return 42 }\n```\n\nThe sibling lives at [the lane spec](serow-lane-spec.md).\n"
	if err := os.MkdirAll(filepath.Join(dir, "docs", "rfcs"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "docs", "rfcs", "serow-files-spec.md"), []byte(spec), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "docs", "rfcs", "serow-lane-spec.md"), []byte("# lane\n"), 0o644); err != nil {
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
	tr := ui.NewTester(app.view, float32(1100), float32(720))
	tr.SetDark(true)
	if err := app.openTab(dir); err != nil {
		t.Fatalf("open: %v", err)
	}
	tab := app.tab()
	t.Cleanup(resetAppState)
	tab.viewSel = viewFiles
	app.invalidate()
	pump(tr, 6)
	return tr, tab, dir
}

// readerPick aims the reader at path (what a row click writes) and
// waits for the doc, the editor state riding with it.
func readerPick(t *testing.T, tr *ui.Tester, tab *workspaceTab, path string) *files.Doc {
	t.Helper()
	tab.mu.Lock()
	tab.selPath = path
	tab.mu.Unlock()
	app.invalidate()
	doc := waitReaderDoc(t, tr, tab, path)
	pump(tr, 2)
	return doc
}

// lfText normalizes a text's line endings the way the editor's buffer
// keeps them.
func lfText(s string) string {
	return strings.ReplaceAll(strings.ReplaceAll(s, "\r\n", "\n"), "\r", "\n")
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
	tr := ui.NewTester(app.view, float32(1100), float32(720))
	tr.SetDark(true)
	pump(tr, 6)
	tab := app.tab()
	if tab == nil {
		t.Fatal("the repo never opened a tab")
	}
	app.openCodeTab(tab, "a.txt")
	pump(tr, 8)
	tr.Press(ui.Point{X: 550, Y: 200}, 0)
	tr.Release(ui.Point{X: 550, Y: 200})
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

// gateWriteBackend blocks the first WriteFile until released; later
// writes pass through.
type gateWriteBackend struct {
	git.RepoBackend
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
	return g.RepoBackend.WriteFileChecked(ctx, path, content, expected)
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
	tr := ui.NewTester(app.view, float32(1100), float32(720))
	tr.SetDark(true)
	pump(tr, 8)
	tv := app.ensureTermView()
	if tv == nil || tv.Exited.Load() {
		t.Skip("no shell on this machine")
	}
	tv.SendText("printf 'needle here\\nfiller\\nneedle again\\n'\r")
	waitTermText(t, tv, "needle here")
	tv.OpenSearch()
	// The field's signal is the truth now; write it and the debounce's
	// last-seen mark so this test pins the epoch heal, not the timer.
	tv.SearchEditSignal().Set("needle")
	tv.RunsMu.Lock()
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
	tr := ui.NewTester(app.view, float32(w), float32(h))
	tr.SetDark(dark)
	app.tab().viewSel = viewFiles
	app.invalidate()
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

// TestReaderEditorAdoptsBeta14Options pins the editor reading surfaces:
// bracket pair colors and persistent fold markers on doc editors, while
// the hex dump opts out of sticky scope headers.
func TestReaderEditorAdoptsBeta14Options(t *testing.T) {
	tr, tab, _ := openReaderEditor(t)
	readerPick(t, tr, tab, "hero.go")
	st := tab.readerEditor
	if st == nil {
		t.Fatal("the reader editor never built")
	}
	pump(tr, 3)
	if !st.BracketColors {
		t.Error("the reader editor did not enable bracket colors")
	}
	if !st.KeepFoldMarkers {
		t.Error("the reader editor did not keep fold markers")
	}
	if st.NoStickyScroll {
		t.Error("doc editors should keep the default sticky scope headers")
	}
}

// TestCodeTabMinimap pins the appearance.minimap switch: off gives the
// editor the whole card width; on mounts the minimap column beside it,
// paints syntax rows there, and a click near its foot scrolls the editor.
func TestCodeTabMinimap(t *testing.T) {
	var long strings.Builder
	long.WriteString("package long\n\n")
	for i := 1; i <= 300; i++ {
		fmt.Fprintf(&long, "func f%d() { fmt.Println(%d) }\n", i, i)
	}
	dir := scratchGitRepo(t, map[string]string{"long.go": long.String()})
	resetAppState()
	t.Cleanup(resetAppState)
	withConfigFile(t, t.TempDir())
	if err := app.loadConfig(); err != nil {
		t.Fatalf("load config: %v", err)
	}
	if err := app.openTab(dir); err != nil {
		t.Fatalf("open: %v", err)
	}
	tr := ui.NewTester(app.view, float32(1100), float32(720))
	tr.SetDark(true)
	tab := app.tab()
	app.openCodeTab(tab, "long.go")
	pump(tr, 8)
	editorChainWait(t, tr, "the code editor box", func() bool { return tab.editorBox.W > 0 })
	wide := tab.editorBox

	app.setSettingMinimap(true)
	pump(tr, 6)
	editorChainWait(t, tr, "the minimap editor box", func() bool {
		return tab.editorBox.W > 0 && tab.editorBox.W < wide.W
	})
	narrow := tab.editorBox
	if got := wide.W - narrow.W; got < 85 || got > 87 {
		t.Fatalf("the minimap took %.1f of the editor width, want 86", got)
	}
	writeShot(t, "../../bin/serow/editor-minimap-dark.png", tr)

	// The minimap's band holds syntax ink over the editor's paper.
	img := tr.Image()
	tk := tokens(true)
	ink := 0
	for x := int(narrow.X+narrow.W) + 6; x < int(narrow.X+narrow.W)+80; x++ {
		for y := int(narrow.Y) + 6; y < int(narrow.Y)+250; y++ {
			if !pxIs(img.RGBAAt(x, y), tk.Surface) {
				ink++
			}
		}
	}
	if ink < 20 {
		t.Fatalf("the minimap band carries %d ink pixels, want syntax rows", ink)
	}

	// A click near the minimap's foot scrolls the editor down.
	ft := tab.activeFileTab()
	if ft == nil || ft.ed == nil {
		t.Fatal("the code tab lost its editor")
	}
	if ft.ed.ScrollY() != 0 {
		t.Fatalf("the fresh editor starts scrolled to %.1f", ft.ed.ScrollY())
	}
	tr.ClickAt(ui.Point{X: narrow.X + narrow.W + 43, Y: narrow.Y + narrow.H - 12})
	pump(tr, 3)
	if ft.ed.ScrollY() <= 0 {
		t.Fatal("clicking the minimap did not scroll the editor")
	}
}
