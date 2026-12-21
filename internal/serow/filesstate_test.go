package serow

// filesstate_test.go pins the Files seam: session round-trip, HEAD-move
// cache clearing and the reader seat's caret.

import (
	"testing"

	"github.com/egoist/mygo/ui/editor"

	"github.com/antgroup/hugescm/internal/serow/files"
	"github.com/antgroup/hugescm/internal/serow/worktree"
	"github.com/antgroup/hugescm/internal/session"
)

// TestFilesStateSessionRoundTrip keeps the picked path, open dirs and
// scroll across applySession → recordSession.
func TestFilesStateSessionRoundTrip(t *testing.T) {
	var f filesState
	rec := session.TabRecord{
		FilesSel:    "docs/spec.md",
		FilesOpen:   []string{"", "docs"},
		FilesScroll: 123,
	}
	f.applySession(rec)
	if f.selPath != "docs/spec.md" {
		t.Errorf("selPath = %q", f.selPath)
	}
	if !f.treeIsOpen("docs") {
		t.Errorf("open dirs = %v, want docs", f.treeOpenDirs)
	}
	var out session.TabRecord
	f.recordSession(&out)
	var g filesState
	g.applySession(out)
	if g.selPath != "docs/spec.md" || g.restoreFilesY != 123 {
		t.Errorf("round-trip = %q %v", g.selPath, g.restoreFilesY)
	}
	if !g.treeIsOpen("docs") {
		t.Errorf("round-trip open dirs = %v", g.treeOpenDirs)
	}
}

// TestFilesStateClearForHeadMove drops the caches, keeps a dirty reader
// buffer and drops a clean one.
func TestFilesStateClearForHeadMove(t *testing.T) {
	newState := func(savedDelta uint64) *filesState {
		st := &editor.State{Buffer: editor.NewBuffer("a\nb\n")}
		f := &filesState{
			treeIndex:      &worktree.Index{},
			treeIndexBusy:  true,
			treeIndexErr:   true,
			treeDocs:       map[string]*files.Doc{"HEAD\x00a": {Path: "a"}},
			readerDoc:      &files.Doc{Path: "a"},
			readerKey:      "HEAD\x00a",
			readerEditor:   st,
			readerListKey:  "HEAD\x00a",
			readerSavedVer: st.Buffer.Version() - savedDelta,
			readerFailed:   "HEAD\x00a",
		}
		return f
	}

	dirty := newState(1) // the buffer stands one version past the save
	dirty.clearForHeadMove()
	if dirty.treeIndex != nil || dirty.treeDocs != nil || dirty.readerDoc != nil ||
		dirty.readerKey != "" || dirty.readerFailed != "" {
		t.Errorf("dirty clear left caches: %+v", dirty)
	}
	if dirty.readerEditor == nil || dirty.readerListKey == "" {
		t.Error("a dirty reader buffer did not survive the HEAD move")
	}

	clean := newState(0)
	clean.clearForHeadMove()
	if clean.readerEditor != nil || clean.readerListKey != "" {
		t.Error("a clean reader face survived the HEAD move")
	}
}

// TestFilesStateReaderSeatCaret reads the fallback reader's caret path.
func TestFilesStateReaderSeatCaret(t *testing.T) {
	f := filesState{
		readerEditor:  &editor.State{Buffer: editor.NewBuffer("a\nb\n")},
		readerListKey: files.Key("HEAD", "docs/spec.md"),
	}
	path, line, col, scroll, ok := f.readerSeatCaret()
	if !ok || path != "docs/spec.md" || line != 0 || col != 0 || scroll != 0 {
		t.Errorf("caret = %q %d:%d %v ok=%v", path, line, col, scroll, ok)
	}
	if _, _, _, _, ok := (&filesState{}).readerSeatCaret(); ok {
		t.Error("an empty reader answered a caret")
	}
}
