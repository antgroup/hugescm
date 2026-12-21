package serow

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/editor"
)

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
	tr := ui.NewTester(app.view, float32(1100), float32(720))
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
	tr.Press(ui.Point{X: 550, Y: 200}, 0)
	tr.Release(ui.Point{X: 550, Y: 200})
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
	tr.Press(ui.Point{X: 550, Y: 200}, 0)
	tr.Release(ui.Point{X: 550, Y: 200})
	pump(tr, 2)
	tr.Type("A")
	pump(tr, 3)
	if !ft.dirty() {
		t.Fatal("the keystroke never dirtied the tab")
	}
	first := ft.ed.Buffer.Version()
	// Block the write so another edit lands while it is in flight.
	gate := &gateWriteBackend{RepoBackend: tab.backend, entered: make(chan struct{}), release: make(chan struct{})}
	tab.mu.Lock()
	tab.backend = gate
	tab.mu.Unlock()
	app.invalidate()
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

// TestDirtyCloseDiscard covers the dialog's Discard: the tab goes and the
// worktree still holds the last save.
func TestDirtyCloseDiscard(t *testing.T) {
	tr, tab, dir := dirtyCodeTab(t)
	app.requestCloseFileTab(tab, 0)
	pump(tr, 2)
	if !app.confirm.dirty.Peek() {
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
	if !app.confirm.dirty.Peek() {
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
	if !app.confirm.dirty.Peek() {
		t.Fatal("Cmd+W closed a dirty tab without asking")
	}
	if n := len(tab.openFiles); n != 1 {
		t.Fatalf("Cmd+W closed the tab behind the dialog: %d open", n)
	}
	app.confirm.dirty.Set(false)
}
