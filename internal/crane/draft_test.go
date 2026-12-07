package crane

// draft_test.go covers hot exit: unsaved buffers ride the session file
// and come back dirty after a simulated restart.

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
)

// cleanSession leaves the shared test session file empty and stops the
// hot-exit timer after the test.
func cleanSession(t *testing.T) {
	t.Cleanup(func() {
		resetAppState()
		_ = writeSessionData(sessionData{})
	})
}

// readSessionFile parses the test session file.
func readSessionFile(t *testing.T) sessionData {
	t.Helper()
	d, ok := tryReadSessionFile()
	if !ok {
		t.Fatal("no session file")
	}
	return d
}

// tryReadSessionFile parses the session if it exists and is valid.
func tryReadSessionFile() (sessionData, bool) {
	path, err := sessionFile()
	if err != nil {
		return sessionData{}, false
	}
	body, err := os.ReadFile(path)
	if err != nil {
		return sessionData{}, false
	}
	var d sessionData
	if json.Unmarshal(body, &d) != nil {
		return sessionData{}, false
	}
	return d, true
}

// draftOf returns the persisted draft for one code path.
func draftOf(d sessionData, path string) *sessOpenFile {
	for i := range d.Tabs {
		for j := range d.Tabs[i].OpenFiles {
			if d.Tabs[i].OpenFiles[j].Kind == "code" && d.Tabs[i].OpenFiles[j].Path == path {
				return &d.Tabs[i].OpenFiles[j]
			}
		}
	}
	return nil
}

// TestDraftSurvivesRestart is the hot-exit round trip: a dirty code
// buffer reaches the session, then comes back as a dirty tab.
func TestDraftSurvivesRestart(t *testing.T) {
	_, tab, dir := dirtyCodeTab(t)
	cleanSession(t)
	ft := tab.activeFileTab()
	want := ft.ed.Buffer.String()
	base := ft.base
	wantPos := ft.ed.CursorPos()
	app.flushSession()

	stored := readSessionFile(t)
	f := draftOf(stored, "a.txt")
	if f == nil || f.Draft == nil {
		t.Fatalf("the session carried no draft: %+v", stored.Tabs)
	}
	if *f.Draft != want || f.DraftBase != base {
		t.Fatalf("stored draft = %q base %q, want %q base %q", *f.Draft, f.DraftBase, want, base)
	}

	// Simulate a crash: drop every in-memory tab, keep the session file.
	resetAppState()
	if err := app.openTab(dir); err != nil {
		t.Fatalf("reopen: %v", err)
	}
	tr := ui.NewTester(app.view, 1100, 720)
	pump(tr, 4)
	app.loadSession()
	pump(tr, 12)

	tab = app.tab()
	if tab == nil {
		t.Fatal("no tab after the session load")
	}
	ft = tab.activeFileTab()
	if ft == nil || ft.kind != fileCode || ft.path != "a.txt" || ft.ed == nil {
		t.Fatalf("the draft's tab did not restore: %+v", ft)
	}
	if got := ft.ed.Buffer.String(); got != want {
		t.Fatalf("restored buffer = %q, want %q", got, want)
	}
	if !ft.dirty() {
		t.Fatal("the restored buffer did not read dirty")
	}
	if ft.base != base {
		t.Fatalf("restored base = %q, want %q", ft.base, base)
	}
	if got := ft.ed.CursorPos(); got != wantPos {
		t.Fatalf("restored caret = %+v, want %+v", got, wantPos)
	}
	// The pending draft was consumed; a second editor build must not
	// re-apply it.
	if ft.pendingDraft != nil {
		t.Fatal("the restored draft stayed pending")
	}
}

// TestDiscardDropsDraft pins the Discard side: the next session write
// carries no draft for the discarded buffer.
func TestDiscardDropsDraft(t *testing.T) {
	_, tab, _ := dirtyCodeTab(t)
	cleanSession(t)
	ft := tab.activeFileTab()
	if !ft.dirty() {
		t.Fatal("the fixture never dirtied the tab")
	}
	app.discardDrafts()
	app.flushSession()

	stored := readSessionFile(t)
	f := draftOf(stored, "a.txt")
	if f != nil && f.Draft != nil {
		t.Fatalf("Discard kept the draft: %q", *f.Draft)
	}
	if ft.dirty() {
		t.Fatal("Discard left the buffer dirty in memory")
	}
}

// TestDraftPromotesOnEdit checks the automatic path: an edit schedules
// the idle writer, and the session file takes the draft without a manual
// flush.
func TestDraftPromotesOnEdit(t *testing.T) {
	tr, tab, _ := dirtyCodeTab(t)
	cleanSession(t)
	ft := tab.activeFileTab()
	want := ft.ed.Buffer.String()
	deadline := time.Now().Add(slowWait(6 * time.Second))
	for time.Now().Before(deadline) {
		if d, ok := tryReadSessionFile(); ok {
			if f := draftOf(d, "a.txt"); f != nil && f.Draft != nil && *f.Draft == want {
				return
			}
		}
		pump(tr, 2)
	}
	d := readSessionFile(t)
	f := draftOf(d, "a.txt")
	if f == nil || f.Draft == nil {
		t.Fatalf("the idle writer never stored the draft: %+v", d.Tabs)
	}
	t.Fatalf("stored draft = %q, want %q", *f.Draft, want)
}

// TestReaderDraftSurvivesRestart covers the Files reader's fallback
// buffer on the same hot-exit path.
func TestReaderDraftSurvivesRestart(t *testing.T) {
	tr, tab, dir := openReaderEditor(t)
	cleanSession(t)
	readerPick(t, tr, tab, "hero.go")
	pump(tr, 4)
	tab.mu.Lock()
	st := tab.readerEditor
	tab.mu.Unlock()
	if st == nil || st.ReadOnly {
		t.Fatal("the reader face never landed editable")
	}
	const want = "package recovered\n"
	st.Buffer.Set(want)
	app.flushSession()

	stored := readSessionFile(t)
	var rec *tabRecord
	for i := range stored.Tabs {
		if stored.Tabs[i].Path == dir {
			rec = &stored.Tabs[i]
			break
		}
	}
	if rec == nil || rec.FilesDraft == nil {
		t.Fatalf("the session carried no reader draft: %+v", stored.Tabs)
	}
	if *rec.FilesDraft != want || rec.FilesSel != "hero.go" {
		t.Fatalf("reader draft = %q for %q", *rec.FilesDraft, rec.FilesSel)
	}

	resetAppState()
	if err := app.openTab(dir); err != nil {
		t.Fatalf("reopen: %v", err)
	}
	tr = ui.NewTester(app.view, 1100, 720)
	pump(tr, 4)
	app.loadSession()
	pump(tr, 12)

	tab = app.tab()
	if tab == nil {
		t.Fatal("no tab after the session load")
	}
	tab.mu.Lock()
	st = tab.readerEditor
	tab.mu.Unlock()
	if st == nil {
		t.Fatal("the reader editor never rebuilt")
	}
	if got := st.Buffer.String(); got != want {
		t.Fatalf("restored reader buffer = %q, want %q", got, want)
	}
	if st.Buffer.Version() == tab.readerSavedAt() {
		t.Fatal("the restored reader buffer did not read dirty")
	}
}

// TestDraftRecreatesDeletedFile keeps a draft whose file vanished from
// both the worktree and HEAD: it restores and a save recreates the file.
func TestDraftRecreatesDeletedFile(t *testing.T) {
	resetAppState()
	dir := scratchGitRepo(t, map[string]string{"a.txt": "one\n"})
	if err := app.openTab(dir); err != nil {
		t.Fatalf("open: %v", err)
	}
	tr := ui.NewTester(app.view, 1100, 720)
	pump(tr, 8)
	tab := app.tab()
	if err := os.WriteFile(filepath.Join(dir, "new.txt"), []byte("base\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	app.openCodeTab(tab, "new.txt")
	pump(tr, 8)
	tr.Press(550, 200)
	pump(tr, 2)
	tr.Type("X")
	pump(tr, 3)
	ft := tab.activeFileTab()
	if ft == nil || ft.ed == nil || !ft.dirty() {
		t.Fatalf("the untracked file never landed dirty: %+v", ft)
	}
	want := ft.ed.Buffer.String()
	app.flushSession()
	cleanSession(t)
	if err := os.Remove(filepath.Join(dir, "new.txt")); err != nil {
		t.Fatal(err)
	}

	resetAppState()
	if err := app.openTab(dir); err != nil {
		t.Fatalf("reopen: %v", err)
	}
	tr = ui.NewTester(app.view, 1100, 720)
	pump(tr, 4)
	app.loadSession()
	pump(tr, 14)
	tab = app.tab()
	if tab == nil {
		t.Fatal("no tab after the session load")
	}
	ft = tab.activeFileTab()
	if ft == nil || ft.ed == nil {
		t.Fatalf("the deleted file's draft built no editor: %+v", ft)
	}
	if got := ft.ed.Buffer.String(); got != want {
		t.Fatalf("restored buffer = %q, want %q", got, want)
	}
	if !ft.dirty() {
		t.Fatal("the restored deleted file did not read dirty")
	}
	app.saveFace()
	deadline := time.Now().Add(slowWait(6 * time.Second))
	for time.Now().Before(deadline) {
		if body, err := os.ReadFile(filepath.Join(dir, "new.txt")); err == nil && string(body) == want {
			return
		}
		pump(tr, 2)
	}
	body, err := os.ReadFile(filepath.Join(dir, "new.txt"))
	t.Fatalf("save did not recreate the file: %v %q (conflict %v)", err, body, app.saveConflictActive())
}

// TestDumpHotExit writes the restored dirty tab for the eye.
func TestDumpHotExit(t *testing.T) {
	out := "../../bin/crane"
	if err := os.MkdirAll(out, 0o755); err != nil {
		t.Fatal(err)
	}
	_, _, dir := dirtyCodeTab(t)
	cleanSession(t)
	app.flushSession()
	resetAppState()
	if err := app.openTab(dir); err != nil {
		t.Fatal(err)
	}
	tr := ui.NewTester(app.view, 1100, 720)
	tr.SetDark(true)
	pump(tr, 4)
	app.loadSession()
	pump(tr, 14)
	writeShot(t, out+"/hot-exit-dark.png", tr)
}

// TestPendingDraftTabIsDirty pins the restored-but-inactive draft: it is
// unsaved work, so closing it must ask and saving it must write the text.
func TestPendingDraftTabIsDirty(t *testing.T) {
	resetAppState()
	dir := scratchGitRepo(t, map[string]string{"a.txt": "a\n", "b.txt": "disk\n"})
	if err := app.openTab(dir); err != nil {
		t.Fatalf("open: %v", err)
	}
	tr := ui.NewTester(app.view, 1100, 720)
	pump(tr, 8)
	wt := app.tab()
	app.openCodeTab(wt, "a.txt")
	pump(tr, 6)
	draft := "crash recovery\n"
	wt.mu.Lock()
	wt.openFiles = append(wt.openFiles, fileTab{
		kind: fileCode, path: "b.txt", pendingDraft: &draft,
	})
	idx := len(wt.openFiles) - 1
	wt.mu.Unlock()
	pump(tr, 4)

	ft := &wt.openFiles[idx]
	if !ft.dirty() {
		t.Fatal("a pending crash draft read as clean")
	}
	app.requestCloseFileTab(wt, idx)
	if !app.confirmDirty {
		t.Fatal("closing a pending-draft tab did not ask")
	}
	app.dirtyCloseConfirmed(2) // Save & close
	deadline := time.Now().Add(slowWait(8 * time.Second))
	for time.Now().Before(deadline) {
		body, _ := os.ReadFile(filepath.Join(dir, "b.txt"))
		wt.mu.Lock()
		_, open := func() (int, bool) {
			for i := range wt.openFiles {
				if wt.openFiles[i].path == "b.txt" {
					return i, true
				}
			}
			return 0, false
		}()
		wt.mu.Unlock()
		if string(body) == draft && !open {
			return
		}
		pump(tr, 2)
	}
	body, _ := os.ReadFile(filepath.Join(dir, "b.txt"))
	t.Fatalf("pending draft save left %q, tab still open after the deadline", body)
}
