package serow

// filesstate.go groups the Files view's own state: the lazy tree, the
// reader's editor seat and the file-tab strip's scroll ledger. The
// workspaceTab embeds it so the existing view and loader code keeps its
// short field names while the Files surface gains one seam to grow on.

import (
	"sync"
	"sync/atomic"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/editor"

	"github.com/antgroup/hugescm/internal/serow/files"
	"github.com/antgroup/hugescm/internal/serow/git"
	"github.com/antgroup/hugescm/internal/serow/worktree"
	"github.com/antgroup/hugescm/internal/session"
)

// filesState is the Files view's per-tab state.
type filesState struct {
	// The Files view's tree state; open dirs are runtime-only.
	treeOpenDirs map[string]bool
	selPath      string // the picked file (session-persisted as filesSel)
	// filesSel is the tree's multi-row choice by path, and filesAnchor is
	// where Shift ranges extend from. Signals, so a modified click
	// repaints the rows it chose and never remakes the page.
	filesSel    *ui.Set[string]
	filesAnchor *ui.Signal[string]
	// filesPruned is the index the choice was last pruned against, so a
	// frame never re-walks the index for an unchanged selection.
	filesPruned *worktree.Index
	// treeCursor is the keyboard cursor's row; treeCursorFocus asks the
	// next frame to move the keyboard focus there (arrows moved it).
	treeCursor      string
	treeCursorFocus bool
	// treeFocusPath is the row that held the keyboard as the view went:
	// the next frame gives it back (a remade view holds none).
	treeFocusPath string
	// treeOrder is this frame's flattened rows, the arrows' path.
	treeOrder      []treeCursorRow
	treeHead       string // TreeHead's landed answer
	treeHeadStale  bool   // the caches were dropped; re-probe while keeping the old head
	treeHeadTried  bool
	treeHeadUnborn bool
	treeHeadBusy   bool
	treeHeadFailed bool // the probe hit a backend error

	// The reader's editor state and the key it stands for.
	readerListKey  string
	readerEditor   *editor.State
	readerSavedVer uint64 // the fallback face's save baseline
	readerBase     string // the fallback buffer's disk stamp
	readerBaseKey  string // the reader key readerBase belongs to
	readerFlushKey string // the reader key whose write is in flight
	// pendingReaderDraft is crash-recovered reader text for path; it is
	// applied when that file's reader editor lands.
	pendingReaderDraft *string
	pendingReaderBase  string
	pendingReaderPath  string
	// readerFlushedPath names the file a flush just rewrote; the frame
	// rebuilds a clean code tab on it so it shows the saved text.
	readerFlushedPath string

	// The file-tab strip's scroll and one-shot reveal ledger.
	stripSc       ui.ScrollState
	stripRevealed int

	// Session restore: the tree's scroll (DIPs). A negative pending
	// offset is consumed; zero applies as top.
	treeSc        ui.ScrollState
	restoreFilesY float32

	// The Files per-tab caches: the working-tree index the tree lists
	// from (built once per refresh) and reader docs. treeIndexGen counts
	// rebuilds so a walk that raced a refresh cannot land stale entries;
	// treeIndexBuild serializes the one walk several callers may want.
	treeIndex      *worktree.Index
	treeIndexBusy  bool
	treeIndexErr   bool
	treeIndexGen   uint64
	treeIndexBuild sync.Mutex
	treeDocs       map[string]*files.Doc
	readerDoc      *files.Doc
	readerKey      string
	readerBusy     string
	readerFailed   string // the readerKey whose load last failed
	readerStale    bool   // a worktree doc a status refresh asked to reload
	// docWaitKey and docWaitSince clock a doc-less face's wait: the reader
	// paper stands until docSkeletonDelay passes, so a local open paints
	// its text instead of flashing the skeleton for one frame. The timer
	// repaints the frame that opens the skeleton for a genuinely slow read.
	docWaitKey   string
	docWaitSince time.Time
	docWaitTimer *time.Timer

	// The watcher's debounced batch and the path-set flag a status
	// landing raises; watchTick drains them on the frame. Guarded by mu.
	watchWorktree bool
	watchGitMeta  bool
	watchPaths    bool
	// watchChanged are the paths the batch touched; overflow says the set
	// outgrew the list and the refresh must scan everything.
	watchChanged  []string
	watchOverflow bool
}

// readerSavedAt is the reader buffer's save baseline.
func (f *filesState) readerSavedAt() uint64 { return atomic.LoadUint64(&f.readerSavedVer) }

// clearDocWait drops the skeleton clock and its pending repaint. The
// caller holds tab.mu.
func (f *filesState) clearDocWait() {
	f.docWaitKey, f.docWaitSince = "", time.Time{}
	if f.docWaitTimer != nil {
		f.docWaitTimer.Stop()
		f.docWaitTimer = nil
	}
}

// forgetDoc drops the cached reader doc for key. The caller holds tab.mu.
func (f *filesState) forgetDoc(key string) {
	f.readerDoc, f.readerKey = nil, ""
	f.readerStale = false
	if f.treeDocs != nil {
		delete(f.treeDocs, key)
	}
}

// forgetWorktreeDoc marks a landed status's worktree doc for a reload.
// The doc stays on screen while the fresh read runs, so a preview (or a
// reader face) never blinks to a skeleton between two status landings.
// The caller holds tab.mu.
func (f *filesState) forgetWorktreeDoc() {
	if f.readerDoc != nil && f.readerDoc.FromWorktree {
		if f.treeDocs != nil && f.readerKey != "" {
			delete(f.treeDocs, f.readerKey)
		}
		f.readerStale = true
	}
}

// clearTreeDocs drops the tree index and cached docs but keeps the reader
// editor, so a refresh does not blank the Files face while the head probe
// runs. The caller holds tab.mu.
func (f *filesState) clearTreeDocs() {
	f.treeIndex, f.treeIndexBusy, f.treeIndexErr = nil, false, false
	f.treeIndexGen++
	f.treeDocs, f.readerDoc, f.readerKey = nil, nil, ""
	f.readerFailed, f.readerStale = "", false
	f.clearDocWait()
}

// clearForHeadMove drops the tree and reader caches after a real HEAD
// move; a dirty reader buffer survives (the editor's reset governance
// keeps it). The caller holds tab.mu.
func (f *filesState) clearForHeadMove() {
	f.clearTreeDocs()
	dirtyReader := f.readerEditor != nil && !f.readerEditor.ReadOnly &&
		f.readerListKey != "" && f.readerEditor.Buffer.Version() != f.readerSavedAt()
	if !dirtyReader {
		f.readerEditor, f.readerListKey = nil, ""
		f.readerBase, f.readerBaseKey = "", ""
	}
}

// applySession lands the Files half of one tab record. The caller holds
// tab.mu.
func (f *filesState) applySession(rec session.TabRecord) {
	f.selPath = rec.FilesSel
	f.treeOpenDirs = openDirSet(rec.FilesOpen)
	f.restoreFilesY = rec.FilesScroll
}

// recordSession writes the Files half into a tab record. The caller holds
// tab.mu.
func (f *filesState) recordSession(rec *session.TabRecord) {
	rec.FilesSel = f.selPath
	rec.FilesOpen = openDirList(f.treeOpenDirs)
	rec.FilesScroll = listScrollNow(&f.treeSc, f.restoreFilesY)
}

// readerSeatCaret reads the fallback reader's caret and scroll when a code
// tab does not own the face.
func (f *filesState) readerSeatCaret() (path string, line, col int, scrollY float32, ok bool) {
	if f.readerEditor == nil || f.readerListKey == "" {
		return "", 0, 0, 0, false
	}
	pos := ui.Untrack(f.readerEditor.CursorPos)
	return files.KeyPath(f.readerListKey), pos.Line, pos.Col, float32(ui.Untrack(f.readerEditor.ScrollY)), true
}

// cachedListing reads one directory's listing from the worktree index.
// The caller holds tab.mu. Before the index lands it reports the walk's
// busy/error state instead.
func (f *filesState) cachedListing(dir string) (rows []git.TreeEntry, loaded, busy, failed bool) {
	if f.treeIndex != nil {
		entries, ok := f.treeIndex.Entries(dir)
		if !ok {
			return nil, true, false, false // the path left the tree
		}
		rows = make([]git.TreeEntry, len(entries))
		for i, e := range entries {
			rows[i] = git.TreeEntry{Name: e.Name, Dir: e.Dir}
		}
		return rows, true, false, false
	}
	return nil, false, f.treeIndexBusy, f.treeIndexErr
}

// failedReaderKey names the key whose load last errored. The caller holds
// tab.mu.
func (f *filesState) failedReaderKey() string { return f.readerFailed }

// docFor hands back the landed doc for the current pick. The caller holds
// tab.mu.
func (f *filesState) docFor(head, path string) *files.Doc {
	if f.readerKey == "" || f.readerKey != files.Key(head, path) {
		return nil
	}
	return f.readerDoc
}

// busyReading reports a reader load in flight. The caller holds tab.mu.
func (f *filesState) busyReading() bool { return f.readerBusy != "" }
