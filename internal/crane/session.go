package crane

// session.go persists and restores the window's session state.

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"

	"github.com/antgroup/hugescm/internal/session"
)

// the session's sanity bounds
const (
	sessDelay        = 500 * time.Millisecond
	sessMaxTabs      = session.MaxTabs
	sessMaxOpenFiles = session.MaxOpenFiles
	sessMaxSidebar   = session.MaxSidebar
	sessMinSidebar   = session.MinSidebar
	sessTopRepos     = session.TopRepos
)

// sessOpenFile is one persisted file tab.
type sessOpenFile = session.OpenFile

// tabRecord is one workspace tab's persisted state.
type tabRecord = session.TabRecord

// sessionData is the JSON shape of session.json.
type sessionData = session.Data

// editorRestore is one file's saved caret and vertical scroll.
type editorRestore struct {
	line, col int
	scrollY   float32
	// utf16 marks col as a protocol column, converted once the target
	// editor's line text exists (workspace/definition jumps).
	utf16 bool
}

// scrollNow reads a list's offset: a pending restore still waiting for
// its data outranks the not-yet-scrolled zero.
func scrollNow(sc ui.ScrollState, pending float32) float32 {
	if pending >= 0 {
		return pending
	}
	return sc.Y
}

// listScrollNow reads a virtual list's place as the pixel offset the
// session keeps: the first row's top. Before the list has laid out (or
// with a pending restore still waiting for its rows), the saved value
// stands.
func listScrollNow(sc *ui.ScrollState, list *ui.ListState, pending float32) float32 {
	if pending >= 0 {
		return pending
	}
	if first, last := list.Visible(); last >= first {
		return float32(first) * sizes().RowH
	}
	return sc.Y
}

// openDirList returns the open directories of a tree, deterministically.
func openDirList(m map[string]bool) []string {
	if len(m) == 0 {
		return nil
	}
	out := make([]string, 0, len(m))
	for dir, open := range m {
		if open && dir != "" {
			out = append(out, dir)
		}
	}
	sort.Strings(out)
	return out
}

// openDirSet rebuilds a tree's open-directory map.
func openDirSet(dirs []string) map[string]bool {
	if len(dirs) == 0 {
		return nil
	}
	m := make(map[string]bool, len(dirs))
	for _, dir := range dirs {
		if dir != "" {
			m[dir] = true
		}
	}
	return m
}

// sessionFile returns the path of session.json.
var sessionFile = func() (string, error) {
	dir, err := mygo.App.Path(mygo.PathUserData)
	if err != nil {
		return "", err
	}
	return filepath.Join(dir, "session.json"), nil
}

// readSession parses session.json.
func readSession() (sessionData, error) {
	path, err := sessionFile()
	if err != nil {
		return sessionData{}, err
	}
	body, err := os.ReadFile(path)
	if err != nil {
		return sessionData{}, err
	}
	var d sessionData
	if err := json.Unmarshal(body, &d); err != nil {
		// Malformed JSON is corruption, not a transient read error: keep
		// the evidence beside the file and start from an empty session.
		bak := path + ".bak"
		_ = os.Remove(bak)
		_ = os.Rename(path, bak)
		return sessionData{}, err
	}
	return d, nil
}

// sessKindName spells a file tab kind for the session file.
func sessKindName(k fileTabKind) (string, bool) {
	switch k {
	case fileCode:
		return "code", true
	case fileDiff:
		return "diff", true
	case filePreview:
		return "preview", true
	}
	return "", false
}

// sessKind maps a persisted kind name back.
func sessKind(name string) (fileTabKind, bool) {
	switch name {
	case "code":
		return fileCode, true
	case "diff":
		return fileDiff, true
	case "preview":
		return filePreview, true
	}
	return 0, false
}

// clampSession fixes a parsed session's values to safe ranges.
func clampSession(d sessionData) sessionData {
	views := make([]string, 0, len(viewNames))
	for _, name := range viewNames {
		views = append(views, name)
	}
	return session.Clamp(d, session.Options{
		KnownViews:     views,
		DefaultView:    viewNames[viewChanges],
		DefaultSidebar: sizes().List,
		MinSidebar:     sessMinSidebar,
		MaxSidebar:     sessMaxSidebar,
		TermMin:        sizes().TermMin,
	})
}

// marshalSession renders a session body, indented, with a final newline.
func marshalSession(d sessionData) ([]byte, error) {
	body, err := json.MarshalIndent(d, "", "  ")
	if err != nil {
		return nil, err
	}
	return append(body, '\n'), nil
}

// writeSessionData writes the session, indented.
func writeSessionData(d sessionData) error {
	body, err := marshalSession(d)
	if err != nil {
		return err
	}
	return writeSessionFile(body)
}

// writeSessionFile writes the session atomically through a temp file.
func writeSessionFile(body []byte) error {
	path, err := sessionFile()
	if err != nil {
		return err
	}
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, body, 0o600); err != nil {
		return err
	}
	// WriteFile keeps an existing temp file's mode; the session names
	// repositories, so pin it private either way.
	if err := os.Chmod(tmp, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}

// viewFromName maps a persisted view name back to its kind.
func viewFromName(name string) viewKind {
	for k, n := range viewNames {
		if n == name {
			return viewKind(k)
		}
	}
	return viewChanges
}

// loadSession restores the saved session.
func (a *App) loadSession() { a.loadSessionFor(false) }

// loadSessionFor restores the session; explicit protects a CLI repo.
func (a *App) loadSessionFor(explicit bool) {
	// The terminal's displays ride beside the session and stand alone: a
	// missing or broken session.json (a crashed run, a first launch) must
	// not cost the shells their scrollback, which saves on its own beat.
	a.pendingTermHistories = readTermHistories()
	d, err := readSession()
	if err != nil {
		return
	}
	d = clampSession(d)
	if body, err := json.Marshal(d); err == nil {
		a.mu.Lock()
		a.lastSess = string(body)
		a.mu.Unlock()
	}

	// the persisted tab set; only the first record restores
	if len(d.Tabs) > 0 {
		rec := d.Tabs[0]
		if rec.Path != "" {
			// an explicit repo is never replaced by the session's
			if !explicit || a.tab() == nil || sameRepoPath(a.tab().root, rec.Path) {
				_ = a.openTab(rec.Path)
			}
			if t := a.tab(); t != nil && sameRepoPath(t.root, rec.Path) {
				a.applySessionTab(t, rec)
				// The opening walk may have read the empty query before
				// the record landed; re-aim it at the saved filter.
				if t.historyFilter != "" {
					go t.reloadHistory(t.historyFilter)
				}
			}
		}
	}
	// legacy sessions have no tab records; the latest repo becomes the tab
	legacy := len(a.tabsSnapshot()) == 0
	if legacy && !explicit && len(d.RecentRepos) > 0 {
		_ = a.openTab(d.RecentRepos[0])
	}

	// the active index clamps to the set that opened
	a.mu.Lock()
	a.active = max(min(d.Active, len(a.tabs)-1), 0)
	termTabs, termSel := d.TermTabs, d.TermTab
	termOpen, termH := d.TermOpen, d.TermH
	termCollapsed, termZoomed, sideCollapsed := d.TermCollapsed, d.TermZoomed, d.SideCollapsed
	recents := append([]string(nil), d.RecentRepos...)
	searchHistory := append([]string(nil), d.SearchHistory...)
	a.mu.Unlock()
	a.termSessionTabs, a.termSessionSel = termTabs, termSel
	a.termOpen, a.midH = termOpen, termH
	a.termCollapsed, a.termZoom = termCollapsed, termZoomed
	a.restoreTermPanes(d)
	a.sidebarCollapsed = sideCollapsed
	a.recentRepos = recents
	a.searchHistory = searchHistory

	// the selections land on the active tab; a legacy view and
	// sidebar size apply only to a legacy single-repo session
	if t := a.tab(); t != nil {
		t.mu.Lock()
		if legacy {
			t.viewSel = viewFromName(d.View)
			t.sidebarW = max(sessMinSidebar, min(sessMaxSidebar, d.SidebarW))
		}
		// a legacy file's selections land here; a per-tab file
		// already carried its own
		if legacy {
			t.selFile, t.pickedFile = d.SelFile, d.SelFile
			t.selStaged, t.pickedStaged = d.SelStaged, d.SelStaged
			t.selCommit = d.SelCommit
			t.selStashID = d.SelStash
			t.selStash = stashIndex(d.SelStash)
			t.commitMsg = d.CommitDraft
			t.diffStaged = d.DiffStaged
		}
		t.mu.Unlock()
	}
}

// applySessionTab lands one tab record's own face.
func (a *App) applySessionTab(t *workspaceTab, rec tabRecord) {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.viewSel = viewFromName(rec.View)
	t.sidebarW = max(sizes().ListMin, min(sizes().ListMax, rec.SidebarW))
	t.commitMsg = rec.CommitDraft
	t.selFile, t.pickedFile = rec.SelFile, rec.SelFile
	t.selStaged, t.pickedStaged = rec.SelStaged, rec.SelStaged
	t.selCommit = rec.SelCommit
	t.selStashID = rec.SelStash
	t.selStash = stashIndex(rec.SelStash)
	t.diffStaged = rec.DiffStaged
	t.historyFilter = strings.TrimSpace(rec.HistoryFilter)
	t.blameOn = rec.Blame
	// The tab's opening walk reads historyQuery; seeding it here keeps
	// the first page filtered instead of briefly showing all commits.
	t.historyQuery = t.historyFilter
	t.applySession(rec)
	t.openDirs = openDirSet(rec.ChangesOpen)
	t.changesTree = !rec.ChangesFlat
	t.changesSort = rec.ChangesSort
	t.restoreChangesY = rec.ChangesScroll
	t.restoreHistoryY = rec.HistoryScroll
	t.restoreGraphY = rec.GraphScroll
	t.restoreStashesY = rec.StashesScroll
	t.viewRestore = nil
	for _, o := range rec.OpenFiles {
		if o.CursorLine > 0 || o.CursorCol > 0 || o.ScrollY > 0 {
			if t.viewRestore == nil {
				t.viewRestore = map[string]editorRestore{}
			}
			t.viewRestore[o.Path] = editorRestore{line: o.CursorLine, col: o.CursorCol, scrollY: o.ScrollY}
		}
	}
	t.openFiles = nil
	active := rec.ActiveFile
	activeValid := active >= 0 && active < len(rec.OpenFiles)
	kept := 0
	for i, o := range rec.OpenFiles {
		kind, ok := sessKind(o.Kind)
		if !ok {
			continue
		}
		if !sessionFileAlive(t.root, o.Kind, o.Path, o.Draft) {
			if i == active {
				active = -1
			}
			continue // the file left the disk between runs
		}
		// seed use stamps in restore order; the active seat re-stamps below
		t.fileUse++
		var caret *editorRestore
		if o.Draft != nil {
			if v, ok := t.viewRestore[o.Path]; ok {
				caret = &v
			}
		}
		t.openFiles = append(t.openFiles, fileTab{
			kind: kind, path: o.Path, lastUse: t.fileUse,
			external:     o.External || filepath.IsAbs(o.Path),
			group:        o.Group,
			groupPrefix:  o.GroupPrefix,
			pendingDraft: o.Draft, pendingBase: o.DraftBase, draftCaret: caret,
		})
		if kind == fileDiff && o.Group {
			t.openFiles[len(t.openFiles)-1].diffMode = modeOfDiffKey(o.Path)
		}
		if i == active {
			active = kept
		}
		kept++
	}
	// A Files pick whose file vanished has no face to show (a dirty
	// reader draft keeps its seat so the text can still be recovered).
	if t.selPath != "" && rec.FilesDraft == nil &&
		!sessionFileAlive(t.root, "code", t.selPath, nil) {
		t.selPath = ""
	}
	// The reader's recovered text applies when FilesSel's editor lands.
	if rec.FilesDraft != nil && rec.FilesSel != "" {
		t.pendingReaderDraft, t.pendingReaderBase = rec.FilesDraft, rec.FilesDraftBase
		t.pendingReaderPath = rec.FilesSel
	}
	if active < 0 && activeValid && len(t.openFiles) > 0 {
		active = min(rec.ActiveFile, len(t.openFiles)-1)
	}
	if active >= len(t.openFiles) {
		active = -1 // a stale index keeps no face
	}
	t.activeFile = active
	// the restored active code tab takes the keyboard and the latest use
	if t.activeFile >= 0 && t.activeFile < len(t.openFiles) &&
		t.openFiles[t.activeFile].kind == fileCode {
		t.openFiles[t.activeFile].focusEd = true
		t.fileUse++
		t.openFiles[t.activeFile].lastUse = t.fileUse
	}
}

// sameRepoPath compares two names for the same repository, resolving the
// symlinks a session may have been written through.
func sameRepoPath(a, b string) bool {
	if a == b {
		return true
	}
	if a == "" || b == "" {
		return false
	}
	return canonicalDiskPath(a) == canonicalDiskPath(b)
}

// sessionFileAlive reports whether a persisted file tab still has a file.
// A draft keeps a deleted file's tab: saving the draft recreates it.
func sessionFileAlive(root, kind, path string, draft *string) bool {
	if path == "" {
		return false
	}
	if kind == "diff" {
		// A diff tab describes an index/commit pair, not a worktree file:
		// a staged delete's diff is still valid after the file leaves.
		return true
	}
	abs := path
	if !filepath.IsAbs(abs) {
		abs = filepath.Join(root, filepath.FromSlash(path))
	}
	if _, err := os.Stat(abs); err == nil {
		return true
	}
	return draft != nil
}

// stashIndex parses a "stash@{i}" id, or -1 when it does not parse.
func stashIndex(id string) int {
	var i int
	if _, err := fmt.Sscanf(id, "stash@{%d}", &i); err != nil {
		return -1
	}
	return i
}

// sessionSnapshot collects what the session keeps of the state. The
// per-frame comparison omits unsaved buffer text; drafts ride only the
// write that follows an edit.
func (a *App) sessionSnapshot() sessionData {
	return a.snapshotSession(false)
}

// sessionSnapshotDrafts is the write-time snapshot: unsaved code and
// reader buffers ride along for crash recovery.
func (a *App) sessionSnapshotDrafts() sessionData {
	return a.snapshotSession(true)
}

func (a *App) snapshotSession(drafts bool) sessionData {
	a.mu.Lock()
	d := sessionData{
		Version:     session.Version,
		Active:      a.active,
		RecentRepos: append([]string(nil), a.recentRepos...),
	}
	// the Tabs array keeps its shape, but one tab stands at most
	tabs := append([]*workspaceTab(nil), a.tabs...)
	termTabs, termSel, termOpen, termH := a.termSessionTabs, a.termSessionSel, a.termOpen, a.midH
	termCollapsed, termZoomed, sideCollapsed := a.termCollapsed, a.termZoom, a.sidebarCollapsed
	a.mu.Unlock()
	draftBytes := 0
	for _, t := range tabs {
		t.mu.Lock()
		rec := tabRecord{
			Path:          t.root,
			View:          viewNames[t.viewSel],
			SidebarW:      t.sidebarW,
			CommitDraft:   t.commitMsg,
			SelFile:       t.selFile,
			SelStaged:     t.selStaged,
			SelCommit:     t.selCommit,
			SelStash:      t.selStashID,
			DiffStaged:    t.diffStaged,
			ChangesOpen:   openDirList(t.openDirs),
			ChangesFlat:   !t.changesTree,
			ChangesSort:   t.changesSort,
			ChangesScroll: listScrollNow(&t.changesSc, &t.changesList, t.restoreChangesY),
			HistoryScroll: listScrollNow(&t.historySc, &t.historyList, t.restoreHistoryY),
			GraphScroll:   listScrollNow(&t.graphSc, &t.graphList, t.restoreGraphY),
			StashesScroll: scrollNow(t.stashSc, t.restoreStashesY),
			// the file tab set rides the record: kind, identity and order
			ActiveFile:    t.activeFile,
			HistoryFilter: t.historyFilter,
			Blame:         t.blameOn,
		}
		t.recordSession(&rec)
		// Only the active editor has live state; attach its caret and scroll
		// to the matching open file. A code tab owns its own editor; the
		// fallback reader covers the Files view's selection.
		readerPath, readerLine, readerCol := "", 0, 0
		var readerScrollY float32
		if ft := t.activeFileTab(); ft != nil && ft.kind == fileCode && ft.ed != nil {
			readerPath = ft.path
			pos := ft.ed.CursorPos()
			readerLine, readerCol = pos.Line, pos.Col
			readerScrollY = float32(ft.ed.ScrollY())
		} else if path, line, col, scroll, ok := t.readerSeatCaret(); ok {
			readerPath, readerLine, readerCol, readerScrollY = path, line, col, scroll
		}
		codePaths := map[string]bool{}
		for i := range t.openFiles {
			ft := &t.openFiles[i]
			if name, ok := sessKindName(ft.kind); ok {
				f := sessOpenFile{Kind: name, Path: ft.path, External: ft.external}
				if ft.group && ft.kind == fileDiff {
					f.Group, f.GroupPrefix = true, ft.groupPrefix
				}
				if readerPath != "" && f.Path == readerPath {
					f.CursorLine, f.CursorCol, f.ScrollY = readerLine, readerCol, readerScrollY
				} else if v, ok := t.viewRestore[f.Path]; ok {
					// The editor has not been rebuilt yet; carry the
					// pending restore so a snapshot cannot drop it.
					f.CursorLine, f.CursorCol, f.ScrollY = v.line, v.col, v.scrollY
				}
				if ft.kind == fileCode {
					codePaths[ft.path] = true
					if drafts {
						f.Draft, f.DraftBase = t.draftOf(ft, &draftBytes)
					}
				}
				rec.OpenFiles = append(rec.OpenFiles, f)
			}
		}
		if drafts && !codePaths[t.selPath] {
			rec.FilesDraft, rec.FilesDraftBase = t.readerDraft(&draftBytes)
		}
		d.Tabs = append(d.Tabs, rec)
		t.mu.Unlock()
	}
	if len(tabs) == 0 {
		d.Active = 0
	}
	if t := a.tab(); t != nil {
		t.mu.Lock()
		d.SidebarW = t.sidebarW
		d.SelFile, d.SelStaged = t.selFile, t.selStaged
		d.SelCommit, d.SelStash = t.selCommit, t.selStashID
		d.DiffStaged = t.diffStaged
		d.View = viewNames[t.viewSel]
		d.CommitDraft = t.commitMsg
		t.mu.Unlock()
	}
	d.TermTabs, d.TermTab = termTabs, termSel
	a.snapshotTermPanes(&d)
	d.TermOpen, d.TermH = termOpen, termH
	d.TermCollapsed, d.TermZoomed = termCollapsed, termZoomed && termOpen
	d.SideCollapsed = sideCollapsed
	d.SearchHistory = append([]string(nil), a.searchHistory...)
	return d
}

// writeSessionIfOpen writes a session snapshot unless the quit flush has
// sealed the file; the write mutex makes the quit write the last one.
func (a *App) writeSessionIfOpen(d sessionData) {
	body, err := marshalSession(d)
	if err != nil {
		return
	}
	a.sessWriteMu.Lock()
	defer a.sessWriteMu.Unlock()
	a.mu.Lock()
	sealed := a.sealed
	a.mu.Unlock()
	if sealed {
		return
	}
	_ = writeSessionFile(body)
}

// persistTick saves the session when the state changed, debounced.
func (a *App) persistTick() {
	// Hot exit rides the same frame: a fingerprint change schedules an
	// idle draft write, and a due write snapshots here on the UI thread.
	a.trackDrafts()
	a.flushDraftTick()
	// The terminal display saves on its own quiet beat, not on state
	// changes: output alone must reach the side file.
	a.trackTermHistory()
	a.flushTermHistoryTick()
	d := a.sessionSnapshot()
	body, err := json.Marshal(d)
	if err != nil {
		return
	}
	s := string(body)
	if s == a.lastSess {
		return
	}
	a.lastSess = s
	if a.sessTimer != nil {
		a.sessTimer.Stop()
	}
	// Every session write carries the drafts, so a state write can never
	// erase what the hot-exit writer put there.
	full := a.sessionSnapshotDrafts()
	// the timer writes the snapshot it was given, not the current state;
	// the JSON encode runs off-frame
	a.sessTimer = time.AfterFunc(sessDelay, func() { a.writeSessionIfOpen(full) })
}

// flushSession writes the session synchronously, unsaved drafts included,
// and seals later timer writes behind it.
func (a *App) flushSession() {
	// A single-face launch must not overwrite the workbench's session.
	if a.surface != surfaceFull {
		return
	}
	if a.sessTimer != nil {
		a.sessTimer.Stop()
	}
	a.mu.Lock()
	if a.draftTimer != nil {
		a.draftTimer.Stop()
	}
	if a.termHistTimer != nil {
		a.termHistTimer.Stop()
	}
	a.sealed = true
	a.mu.Unlock()
	a.sessWriteMu.Lock()
	defer a.sessWriteMu.Unlock()
	_ = writeSessionData(a.sessionSnapshotDrafts())
	// The last display is the quit's own; it follows any in-flight tick.
	a.flushTermHistoryNow()
}
