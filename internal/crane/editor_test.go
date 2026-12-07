package crane

// editor_test.go covers the editor, reader and media surfaces.

import (
	"context"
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

	"github.com/antgroup/hugescm/internal/crane/files"
	"github.com/antgroup/hugescm/internal/crane/git"
	"github.com/antgroup/hugescm/modules/vt"
)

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
func readerPick(t *testing.T, tr *ui.Tester, tab *workspaceTab, path string) *files.Doc {
	t.Helper()
	tab.mu.Lock()
	tab.selPath = path
	tab.mu.Unlock()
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
	if !shotsEnabled() {
		return
	}
	settleShot(tr)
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
