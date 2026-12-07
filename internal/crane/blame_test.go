package crane

// blame_test.go covers the reader's inline line blame.

import (
	"context"
	"errors"
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/editor"

	"github.com/antgroup/hugescm/internal/crane/files"
	"github.com/antgroup/hugescm/internal/crane/git"
)

// TestBlameLabel pins the annotation's words.
func TestBlameLabel(t *testing.T) {
	if got := blameLabel(git.BlameLine{Uncommitted: true}); got != "Uncommitted" {
		t.Fatalf("uncommitted label = %q", got)
	}
	when := time.Now().Add(-48 * time.Hour)
	got := blameLabel(git.BlameLine{Author: "Ada", Summary: "fix the parser", When: when, Hash: "abc"})
	if !strings.HasPrefix(got, "Ada · ") || !strings.HasSuffix(got, " · fix the parser") {
		t.Fatalf("committed label = %q", got)
	}
	if got := blameLabel(git.BlameLine{}); got != "" {
		t.Fatalf("empty label = %q", got)
	}
	// Control characters never leak into the line's tail.
	got = blameLabel(git.BlameLine{Author: "A\nB", Summary: "s\tx", When: when, Hash: "abc"})
	if strings.ContainsAny(got, "\n\t") {
		t.Fatalf("label kept control characters: %q", got)
	}
}

// TestBlameAnnotationOnCodeTab opens a committed file, turns blame on and
// waits for the caret line's commit to land.
func TestBlameAnnotationOnCodeTab(t *testing.T) {
	resetAppState()
	dir := scratchGitRepo(t, map[string]string{"hello.txt": "one\ntwo\nthree\n"})
	if err := app.openTab(dir); err != nil {
		t.Fatalf("open: %v", err)
	}
	tr := ui.NewTester(app.view, 1100, 720)
	pump(tr, 8)
	wt := app.tab()
	wt.viewSel = viewFiles
	app.openCodeTab(wt, "hello.txt")
	pump(tr, 8)
	// The status chip is the user's entry to the annotation.
	if err := tr.Click("Blame"); err != nil {
		t.Fatalf("blame chip: %v (texts %v)", err, tr.Texts())
	}
	pump(tr, 14)

	wt.mu.Lock()
	label, loaded, on := wt.blameLabel, wt.blameLoaded, wt.blameOn
	wt.mu.Unlock()
	if !on || !loaded {
		t.Fatalf("blame never landed: on=%v loaded=%v label=%q", on, loaded, label)
	}
	if !strings.Contains(label, "Tester") || !strings.Contains(label, "initial") {
		t.Fatalf("blame label = %q", label)
	}

	// Toggling off clears the aim; toggling on reads again.
	app.toggleBlame(wt)
	if wt.blameOnNow() {
		t.Fatal("blame stayed on after the second toggle")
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
	tr := ui.NewTester(app.view, 900, 640)
	pump(tr, 6)
	wt := app.tab()
	app.toggleBlame(wt)

	snap := app.sessionSnapshot()
	if len(snap.Tabs) != 1 || !snap.Tabs[0].Blame {
		t.Fatalf("session record lost blame: %+v", snap.Tabs)
	}
}

// TestDumpBlame writes the two themes' annotation shots for the eye.
func TestDumpBlame(t *testing.T) {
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
		dir := scratchGitRepo(t, map[string]string{"hello.txt": "one\ntwo\nthree\n"})
		if err := app.openTab(dir); err != nil {
			t.Fatal(err)
		}
		tr := ui.NewTester(app.view, 1100, 720)
		tr.SetDark(dark)
		pump(tr, 8)
		wt := app.tab()
		wt.viewSel = viewFiles
		app.openCodeTab(wt, "hello.txt")
		app.toggleBlame(wt)
		pump(tr, 14)
		writeShot(t, out+"/blame-"+suffix+".png", tr)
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
	tr := ui.NewTester(app.view, 1100, 720)
	pump(tr, 8)
	wt := app.tab()
	wt.viewSel = viewFiles
	app.openCodeTab(wt, "hello.txt")
	pump(tr, 12)
	app.toggleBlame(wt)
	pumpUntil(t, tr, func() bool {
		wt.mu.Lock()
		defer wt.mu.Unlock()
		return wt.blameLoaded && wt.blameLabel != ""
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
	label, loaded := wt.blameLabel, wt.blameLoaded
	wt.mu.Unlock()
	if !loaded || label == "" {
		t.Fatalf("the refresh dropped blame: loaded=%v label=%q", loaded, label)
	}
	pump(tr, 8)
	wt.mu.Lock()
	label, loaded = wt.blameLabel, wt.blameLoaded
	wt.mu.Unlock()
	if !loaded || label == "" {
		t.Fatalf("the annotation never came back: loaded=%v label=%q", loaded, label)
	}
}

// flakyBlameBackend fails the first line blame and then answers for real.
type flakyBlameBackend struct {
	git.RepoBackend
	mu    sync.Mutex
	calls int
}

func (b *flakyBlameBackend) BlameLine(ctx context.Context, path string, line int, text []byte) (git.BlameLine, error) {
	b.mu.Lock()
	b.calls++
	n := b.calls
	b.mu.Unlock()
	if n == 1 {
		return git.BlameLine{}, errors.New("transient blame failure")
	}
	return b.RepoBackend.BlameLine(ctx, path, line, text)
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
	tr := ui.NewTester(app.view, 1100, 720)
	pump(tr, 8)
	wt := app.tab()
	wt.viewSel = viewFiles
	app.openCodeTab(wt, "hello.txt")
	pump(tr, 12)
	flaky := &flakyBlameBackend{RepoBackend: wt.backend}
	wt.mu.Lock()
	wt.backend = flaky
	wt.mu.Unlock()
	app.toggleBlame(wt)
	pumpUntil(t, tr, func() bool {
		flaky.mu.Lock()
		defer flaky.mu.Unlock()
		return flaky.calls >= 2
	}, "blame to retry")
	pumpUntil(t, tr, func() bool {
		wt.mu.Lock()
		defer wt.mu.Unlock()
		return wt.blameLoaded && wt.blameLabel != ""
	}, "blame retry to land")
}
