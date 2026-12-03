package crane

// session_test.go covers session restore and the tab band.

import (
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/editor"

	"github.com/antgroup/hugescm/internal/session"
)

// waitTabQuiesce waits out the tab's own opening walk (openTab spawns
// status → history → stashes, in that order, on its goroutine): the
// walk's in-flight backend writes must land before the tab's TempDir is
// removed, or the late writes re-populate .zeta mid-RemoveAll and the
// cleanup reports "directory not empty" (the -count=N flake).
func waitTabQuiesce(t *testing.T, wt *workspaceTab) {
	t.Helper()
	if wt == nil {
		t.Fatalf("no tab to wait on")
	}
	deadline := time.Now().Add(slowWait(8 * time.Second))
	for time.Now().Before(deadline) {
		wt.mu.Lock()
		landed := wt.statusLoaded && wt.historyLoaded
		wt.mu.Unlock()
		if landed {
			// the stashes call runs last in the walk; a beat of wall time
			// closes it out (no flag follows its single pass)
			time.Sleep(200 * time.Millisecond)
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatalf("the opening walk never landed within 8s")
}

func TestMain(m *testing.M) {
	// Most UI tests keep the fsnotify watchers and the process sampler out;
	// their own tests turn them back on for their repository.
	watchEnabled = false
	perfEnabled = false
	installTestClipboard()
	dir, err := os.MkdirTemp("", "crane-session")
	if err != nil {
		panic(err)
	}
	sessionFile = func() (string, error) {
		return filepath.Join(dir, "session.json"), nil
	}
	code := m.Run()
	os.RemoveAll(dir)
	os.Exit(code)
}

// TestClampSession drives the sanitizer over the values a stale or hand
// edited file could carry.
func TestClampSession(t *testing.T) {
	d := clampSession(sessionData{
		View:     "Nowhere",
		SidebarW: 50,
		TermTabs: -4,
		TermTab:  7,
		RecentRepos: []string{
			"/one", "/one", "", "/two", "/one", "/two", "/three",
		},
	})
	if d.View != viewNames[viewChanges] {
		t.Errorf("bogus view = %q", d.View)
	}
	if d.SidebarW != sessMinSidebar {
		t.Errorf("sidebarW 50 clamped to %v", d.SidebarW)
	}
	if d.TermTabs != 0 || d.TermTab != 0 {
		t.Errorf("negative tabs = %d/%d", d.TermTabs, d.TermTab)
	}
	if len(d.RecentRepos) != 3 || d.RecentRepos[0] != "/one" {
		t.Errorf("deduped recents = %v", d.RecentRepos)
	}

	d2 := clampSession(sessionData{
		TermTabs: 99, TermTab: 40,
		RecentRepos: []string{"/a", "/b", "/a", "/c", "/b", "/c", "/d",
			"/e", "/f", "/g", "/h", "/i", "/j", "/k", "/l", "/m", "/n",
			"/o", "/p", "/q", "/r", "/s", "/t"},
	})
	if d2.TermTabs != sessMaxTabs || d2.TermTab != sessMaxTabs-1 {
		t.Errorf("huge tabs = %d/%d", d2.TermTabs, d2.TermTab)
	}
	if len(d2.RecentRepos) != sessTopRepos {
		t.Fatalf("recents = %d, want %d", len(d2.RecentRepos), sessTopRepos)
	}
	seen := map[string]bool{}
	for _, r := range d2.RecentRepos {
		if seen[r] {
			t.Errorf("duplicate recent %q", r)
		}
		seen[r] = true
	}
	if d2.RecentRepos[0] != "/a" {
		t.Errorf("first recent = %q", d2.RecentRepos[0])
	}

	// The default sidebar size rides in when the file has none.
	if d3 := clampSession(sessionData{}); d3.SidebarW != sizes().List {
		t.Errorf("default sidebarW = %v, want the 292 sheet default", d3.SidebarW)
	}

	// The file tab set's bounds (L1a step 5): unknown kinds, empty
	// paths and duplicate identities skip; the cap truncates in order;
	// an active index over the kept set falls to the fallback, one
	// inside it stays.
	d4 := clampSession(sessionData{Tabs: []tabRecord{{
		Path: "/repo",
		OpenFiles: []sessOpenFile{
			{Kind: "code", Path: "a.go"},
			{Kind: "code", Path: ""},     // empty identity
			{Kind: "meta", Path: "b.go"}, // an unknown kind
			{Kind: "diff", Path: "S:a.go"},
			{Kind: "code", Path: "a.go"}, // a duplicate
		},
		ActiveFile: 3,
	}}})
	if len(d4.Tabs) != 1 {
		t.Fatalf("the record itself vanished: %d", len(d4.Tabs))
	}
	opens := d4.Tabs[0].OpenFiles
	if len(opens) != 2 || opens[0].Path != "a.go" || opens[1].Path != "S:a.go" {
		t.Errorf("the kept set = %+v", opens)
	}
	if d4.Tabs[0].ActiveFile != -1 {
		t.Errorf("the stale active index = %d, want -1", d4.Tabs[0].ActiveFile)
	}
	overflow := make([]sessOpenFile, 0, sessMaxOpenFiles+8)
	for i := range sessMaxOpenFiles + 8 {
		overflow = append(overflow, sessOpenFile{Kind: "code", Path: fmt.Sprintf("dir/%02d.go", i)})
	}
	d5 := clampSession(sessionData{Tabs: []tabRecord{{Path: "/repo", OpenFiles: overflow, ActiveFile: 23}}})
	if len(d5.Tabs[0].OpenFiles) != sessMaxOpenFiles {
		t.Errorf("the cap kept %d, want %d", len(d5.Tabs[0].OpenFiles), sessMaxOpenFiles)
	}
	if d5.Tabs[0].OpenFiles[sessMaxOpenFiles-1].Path != fmt.Sprintf("dir/%02d.go", sessMaxOpenFiles-1) {
		t.Errorf("the cap's tail = %+v", d5.Tabs[0].OpenFiles[sessMaxOpenFiles-1])
	}
	if d5.Tabs[0].ActiveFile != 23 {
		t.Errorf("the kept set's active index = %d, want 23", d5.Tabs[0].ActiveFile)
	}
	// No set, no active tab — a legacy record's zero must not read as
	// "the first tab holds the face".
	if d6 := clampSession(sessionData{Tabs: []tabRecord{{Path: "/repo"}}}); d6.Tabs[0].ActiveFile != -1 {
		t.Errorf("the empty set's active index = %d, want -1", d6.Tabs[0].ActiveFile)
	}
}

// TestSessionRoundTrip writes a session, loads it into the app, and
// checks the state matches and the snapshot keeps the file stable — in
// the tab era the selections land on the ACTIVE tab and the tab set
// itself round-trips beside them.
func TestSessionRoundTrip(t *testing.T) {
	dir := newTestRepo(t)
	// The session names these paths; restore now drops vanished open files.
	if err := os.MkdirAll(filepath.Join(dir, "src"), 0o755); err != nil {
		t.Fatal(err)
	}
	for _, p := range []string{"src/a.go", "b.go", "src/main.go"} {
		if err := os.WriteFile(filepath.Join(dir, p), []byte("package a\n"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	resetAppState()
	if err := app.openTab(dir); err != nil {
		t.Fatalf("open: %v", err)
	}
	waitTabQuiesce(t, app.tab()) // the opening walk's writes land before the TempDir removal

	saved := sessionData{
		Version:     session.Version,
		View:        viewNames[viewHistory],
		SidebarW:    320,
		SelFile:     "a.go",
		SelStaged:   "b.go",
		SelCommit:   "abc123",
		SelStash:    "stash@{1}",
		CommitDraft: "draft text",
		DiffStaged:  true,
		TermTabs:    3,
		TermTab:     1,
		RecentRepos: []string{dir},
		// Per-tab state rides its record; top-level fields mirror the active tab.
		Tabs: []tabRecord{{
			Path: dir, View: viewNames[viewHistory], SidebarW: 320,
			SelFile: "a.go", SelStaged: "b.go", SelCommit: "abc123",
			SelStash: "stash@{1}", CommitDraft: "draft text", DiffStaged: true,
			ChangesOpen: []string{"cmd", "src"}, FilesOpen: []string{"src"},
			ChangesScroll: 120, FilesScroll: 80, HistoryScroll: 240,
			GraphScroll: 40, StashesScroll: 16,
			OpenFiles: []sessOpenFile{
				{Kind: "code", Path: "src/a.go", CursorLine: 12, CursorCol: 4, ScrollY: 320},
				{Kind: "diff", Path: diffKey("b.go", true)},
			},
			ActiveFile: 1,
		}},
		Active: 0,
	}
	body, err := json.Marshal(saved)
	if err != nil {
		t.Fatalf("marshal saved: %v", err)
	}
	if err := writeSessionFile(body); err != nil {
		t.Fatalf("write: %v", err)
	}
	app.loadSession()
	if len(app.tabsSnapshot()) != 1 {
		t.Fatalf("tabs = %d, want the file's single tab", len(app.tabsSnapshot()))
	}
	wt := app.tab()
	waitTabQuiesce(t, app.tab())
	var selStashID string // loadStashes re-clamps it from the loaders' goroutine
	wt.mu.Lock()
	selStashID = wt.selStashID
	wt.mu.Unlock()
	if wt.viewSel != viewHistory {
		t.Errorf("viewSel = %v", wt.viewSel)
	}
	if wt.selFile != "a.go" || wt.selStaged != "b.go" || wt.selCommit != "abc123" {
		t.Errorf("selections = %q/%q/%q", wt.selFile, wt.selStaged, wt.selCommit)
	}
	if selStashID != "stash@{1}" || wt.selStash != 1 {
		t.Errorf("stash sel = %q/%d", selStashID, wt.selStash)
	}
	if wt.commitMsg != "draft text" || !wt.diffStaged {
		t.Errorf("draft/diffStaged = %q/%v", wt.commitMsg, wt.diffStaged)
	}
	if app.termSessionTabs != 3 || app.termSessionSel != 1 {
		t.Errorf("term session = %d/%d", app.termSessionTabs, app.termSessionSel)
	}
	if len(app.recentRepos) != 1 || app.recentRepos[0] != dir {
		t.Errorf("recents = %v", app.recentRepos)
	}
	// The session keeps tab kind, path, order and active index only.
	if len(wt.openFiles) != 2 || wt.activeFile != 1 ||
		wt.openFiles[0].kind != fileCode || wt.openFiles[0].path != "src/a.go" ||
		wt.openFiles[1].kind != fileDiff || wt.openFiles[1].path != diffKey("b.go", true) {
		t.Fatalf("the restored file tabs = %+v, active %d", wt.openFiles, wt.activeFile)
	}
	if wt.openFiles[0].ed != nil || wt.openFiles[1].diff != nil {
		t.Errorf("the session rebuilt an editor state: %v / %v", wt.openFiles[0].ed, wt.openFiles[1].diff)
	}
	// The P1 restore set: expanded trees, pending list scrolls and the
	// active reader's caret wait for their data.
	if !wt.openDirs["cmd"] || !wt.openDirs["src"] || !wt.treeOpenDirs["src"] {
		t.Errorf("restored open dirs = %v / %v", wt.openDirs, wt.treeOpenDirs)
	}
	if wt.restoreChangesY != 120 || wt.restoreFilesY != 80 ||
		wt.restoreHistoryY != 240 || wt.restoreGraphY != 40 || wt.restoreStashesY != 16 {
		t.Errorf("restored scroll pendings = %v/%v/%v/%v/%v",
			wt.restoreChangesY, wt.restoreFilesY, wt.restoreHistoryY,
			wt.restoreGraphY, wt.restoreStashesY)
	}
	if v, ok := wt.viewRestore["src/a.go"]; !ok || v.line != 12 || v.col != 4 || v.scrollY != 320 {
		t.Errorf("restored caret = %+v, ok %v", v, ok)
	}
	// The snapshot taken before any frame matches the saved data, so the
	// first frame does not rewrite the file.
	snap := app.sessionSnapshot()
	snapBody, err := json.Marshal(snap)
	if err != nil {
		t.Fatalf("marshal snapshot: %v", err)
	}
	if string(snapBody) != string(body) {
		t.Errorf("snapshot = %+v\nwant   %+v", snap, saved)
	}
	if app.lastSess != string(body) {
		t.Errorf("lastSess not primed from the file")
	}

	// A change schedules exactly one debounced write.
	wt.commitMsg = "changed draft"
	app.persistTick()
	if app.sessTimer == nil {
		t.Fatalf("no save scheduled")
	}
	app.sessTimer.Stop()

	// A broken file leaves the state alone.
	if err := writeSessionFile([]byte("{ not json")); err != nil {
		t.Fatalf("write broken: %v", err)
	}
	wt.commitMsg = "second draft"
	app.loadSession() // broken file: no error, state kept
	if wt.commitMsg != "second draft" {
		t.Errorf("broken session clobbered the state: %q", wt.commitMsg)
	}

	// A runaway openFiles list: over the cap the set truncates to its
	// first sessMaxOpenFiles, in order — and the stale active index
	// falls to the fallback (-1); the kept set never pretends a tab
	// it dropped still holds the face.
	saved.Tabs[0].OpenFiles = nil
	if err := os.MkdirAll(filepath.Join(dir, "overflow"), 0o755); err != nil {
		t.Fatal(err)
	}
	for i := range sessMaxOpenFiles + 6 {
		if err := os.WriteFile(filepath.Join(dir, fmt.Sprintf("overflow/%02d.go", i)), []byte("package a\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		saved.Tabs[0].OpenFiles = append(saved.Tabs[0].OpenFiles,
			sessOpenFile{Kind: "code", Path: fmt.Sprintf("overflow/%02d.go", i)})
	}
	saved.Tabs[0].ActiveFile = sessMaxOpenFiles + 5
	body, err = json.Marshal(saved)
	if err != nil {
		t.Fatalf("marshal overflow: %v", err)
	}
	if err := writeSessionFile(body); err != nil {
		t.Fatalf("write overflow: %v", err)
	}
	resetAppState()
	app.loadSession()
	wt = app.tab()
	waitTabQuiesce(t, wt)
	if len(wt.openFiles) != sessMaxOpenFiles {
		t.Fatalf("the overflow set kept %d tabs, want %d", len(wt.openFiles), sessMaxOpenFiles)
	}
	for i, ft := range wt.openFiles {
		if ft.path != fmt.Sprintf("overflow/%02d.go", i) {
			t.Errorf("the kept tab %d = %q, want the list's head in order", i, ft.path)
		}
	}
	if wt.activeFile != -1 {
		t.Errorf("the truncated set kept active %d, want -1", wt.activeFile)
	}

	// The old shape: no openFiles key at all — the tab stands with the
	// empty set it always carried (the pre-step-5 behavior), the
	// fallback holds the main area, and the record's other state lands
	// as before.
	legacy := []byte(`{"view": "Files", "tabs": [{"path": ` + mustJSON(dir) +
		`, "view": "Files", "filesSel": "src/main.go"}], "active": 0}`)
	if err := writeSessionFile(legacy); err != nil {
		t.Fatalf("write legacy: %v", err)
	}
	resetAppState()
	app.loadSession()
	wt = app.tab()
	waitTabQuiesce(t, wt)
	if len(wt.openFiles) != 0 || wt.activeFile != -1 {
		t.Errorf("the legacy record wrote %d tabs, active %d", len(wt.openFiles), wt.activeFile)
	}
	if wt.selPath != "src/main.go" {
		t.Errorf("the legacy record lost its filesSel: %q", wt.selPath)
	}
}

// TestSessionTabs rounds a single-repository session trip.
func TestSessionTabs(t *testing.T) {
	dirA, dirB := newTestRepo(t), newTestRepo(t)
	resetAppState()
	// Open both to learn the backends' real roots (zeta's root carries
	// its own suffix under the worktree). The second open REPLACES the
	// first — one window, one repository — and the test pins that too.
	if err := app.openTab(dirA); err != nil {
		t.Fatalf("open A: %v", err)
	}
	waitTabQuiesce(t, app.tab())
	rootA := app.tab().root
	if err := app.openTab(dirB); err != nil {
		t.Fatalf("open B: %v", err)
	}
	waitTabQuiesce(t, app.tab())
	rootB := app.tab().root
	if tabs := app.tabsSnapshot(); len(tabs) != 1 || tabs[0].root != rootB {
		t.Fatalf("the second open did not replace the first: %d tabs", len(tabs))
	}
	resetAppState()
	// The legacy multi-tab shape: two records, an active pointing at the
	// second. The read takes the FIRST record; the rest retire.
	saved := sessionData{
		Tabs: []tabRecord{
			{Path: rootA, View: viewNames[viewChanges], SidebarW: 300,
				CommitDraft: "draft A", SelFile: "a.txt", SelStaged: "b.txt",
				DiffStaged: true},
			{Path: rootB, View: viewNames[viewHistory], SidebarW: 420,
				CommitDraft: "draft B", SelCommit: "abc123", SelStash: "stash@{2}"},
		},
		Active:      1,
		RecentRepos: []string{rootA, rootB},
	}
	body, err := json.Marshal(saved)
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}
	if err := writeSessionFile(body); err != nil {
		t.Fatalf("write: %v", err)
	}
	resetAppState()
	app.loadSession()

	tabs := app.tabsSnapshot()
	if len(tabs) != 1 {
		t.Fatalf("tabs = %d, want the file's first record only", len(tabs))
	}
	tb := tabs[0]
	if tb.root != rootA || tb.viewSel != viewChanges {
		t.Errorf("the restored tab = %s/%v, want A/changes", tb.root, tb.viewSel)
	}
	if app.activeIndex() != 0 {
		t.Errorf("active = %d, want 0", app.activeIndex())
	}
	// The first record's own draft and selections ride with it; the
	// retired B record's words never land. The reads ride the tab's mu —
	// loadStashes (the loaders' goroutine) re-clamps selStashID under
	// the same lock, and the test has no frames of its own to serialize.
	tb.mu.Lock()
	commitMsg, selFile := tb.commitMsg, tb.selFile
	selStaged, selCommit := tb.selStaged, tb.selCommit
	selStashID, diffStaged := tb.selStashID, tb.diffStaged
	tb.mu.Unlock()
	if commitMsg != "draft A" || selFile != "a.txt" {
		t.Errorf("the first record's state = %q/%q", commitMsg, selFile)
	}
	if selStaged != "b.txt" || selCommit != "" {
		t.Errorf("the first record's picks = %q/%q", selStaged, selCommit)
	}
	if selStashID != "" || !diffStaged {
		t.Errorf("the first record's stash/diffStaged = %q/%v", selStashID, diffStaged)
	}
	wt := app.tab()
	if wt.root != rootA {
		t.Errorf("the active tab is %s, want A", wt.root)
	}
	// Both roots stay reachable through the recents.
	if len(app.recentRepos) != 2 || app.recentRepos[1] != rootB {
		t.Errorf("the retired record's root left the recents: %v", app.recentRepos)
	}
	// The snapshot writes ONE record back, the active index always 0.
	snap := app.sessionSnapshot()
	if len(snap.Tabs) != 1 || snap.Active != 0 {
		t.Errorf("the snapshot kept the multi-tab shape: %+v", snap)
	}
	if snap.Tabs[0].Path != rootA || snap.Tabs[0].View != viewNames[viewChanges] {
		t.Errorf("the record lost its state: %+v", snap.Tabs[0])
	}
	// The tab's own view and split size join the legacy mirror fields.
	if snap.SidebarW != 300 || snap.View != viewNames[viewChanges] {
		t.Errorf("the legacy mirror lost the tab's state: %+v", snap)
	}
	// The round-tripped file reloads as the same single tab.
	if err := writeSessionFile([]byte(mustJSON(snap))); err != nil {
		t.Fatalf("write: %v", err)
	}
	resetAppState()
	app.loadSession()
	if tabs := app.tabsSnapshot(); len(tabs) != 1 || tabs[0].root != rootA {
		t.Errorf("the snapshot round trip forked or lost the tab: %d tabs", len(tabs))
	}
	waitTabQuiesce(t, app.tab())
}

// TestSessionTermPanel rounds the terminal panel state.
func TestSessionTermPanel(t *testing.T) {
	dir := newTestRepo(t)
	if err := app.openRepo(dir); err != nil {
		t.Fatalf("open: %v", err)
	}
	// openTab's walk writes the .zeta tree in the background; wait it
	// out as well, this test's TempDir rides the same removal.
	waitTabQuiesce(t, app.tab())
	t.Cleanup(func() {
		if app.termView != nil {
			app.termView.Close()
			app.termView = nil
		}
	})

	// On, with height: load, then the snapshot writes both back.
	saved := sessionData{View: viewNames[viewChanges], TermOpen: true, TermH: 300}
	body, err := json.Marshal(saved)
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}
	if err := writeSessionFile(body); err != nil {
		t.Fatalf("write: %v", err)
	}
	resetAppState()
	app.termView = nil
	app.loadSession()
	if !app.termOpen || app.midH != 300 {
		t.Errorf("loaded term panel = %v / %v, want true/300", app.termOpen, app.midH)
	}
	snap := app.sessionSnapshot()
	if !snap.TermOpen || snap.TermH != 300 {
		t.Errorf("snapshot lost the panel: %+v", snap)
	}

	// A stale panel switches off with the file.
	saved.TermOpen, saved.TermH = false, 0
	if err := writeSessionData(saved); err != nil {
		t.Fatalf("write off: %v", err)
	}
	app.termOpen = true
	app.midH = 500
	app.loadSession()
	if app.termOpen || app.midH != 0 {
		t.Errorf("the off file did not close the panel: %v / %v", app.termOpen, app.midH)
	}

	// Legacy: no term fields at all — the JSON a build before this one
	// wrote — keeps the default (closed; height from the sheet).
	legacy := []byte(`{"view":"Changes","sidebarW":411}`)
	if err := writeSessionFile(legacy); err != nil {
		t.Fatalf("write legacy: %v", err)
	}
	app.termOpen = true
	app.midH = 500
	app.loadSession()
	if app.termOpen || app.midH != 0 {
		t.Errorf("the legacy file did not keep the defaults: %v / %v", app.termOpen, app.midH)
	}
}

// mustJSON is one value's JSON encoding (a temp path would never carry
// a quote, but stay honest about it).
func mustJSON(v any) string {
	body, err := json.Marshal(v)
	if err != nil {
		panic(err)
	}
	return string(body)
}

// TestSessionLegacyFilesField checks old sessions without Files fields.

// TestSessionR4Folds checks fold and zoom persistence.
func TestSessionR4Folds(t *testing.T) {
	dir := newTestRepo(t)
	if err := app.openRepo(dir); err != nil {
		t.Fatalf("open: %v", err)
	}
	waitTabQuiesce(t, app.tab())
	t.Cleanup(func() {
		if app.termView != nil {
			app.termView.Close()
			app.termView = nil
		}
	})

	// All three folds in: load, then the snapshot writes them back.
	saved := sessionData{View: viewNames[viewChanges], TermOpen: true,
		TermH: 300, TermCollapsed: true, TermZoomed: false, SideCollapsed: true}
	if err := writeSessionData(saved); err != nil {
		t.Fatalf("write: %v", err)
	}
	resetAppState()
	app.termView = nil
	app.loadSession()
	if !app.sidebarCollapsed || !app.termOpen || !app.termCollapsed || app.termZoom {
		t.Errorf("loaded folds = side %v / open %v / bar %v / zoom %v",
			app.sidebarCollapsed, app.termOpen, app.termCollapsed, app.termZoom)
	}
	snap := app.sessionSnapshot()
	if !snap.SideCollapsed || !snap.TermOpen || !snap.TermCollapsed {
		t.Errorf("snapshot lost the folds: side %v open %v bar %v", snap.SideCollapsed, snap.TermOpen, snap.TermCollapsed)
	}
	if snap.TermH != 300 {
		t.Errorf("snapshot moved the split: %v", snap.TermH)
	}

	// A zoom word applies only over an open panel.
	saved.TermCollapsed, saved.TermZoomed = false, true
	saved.TermOpen = true
	if err := writeSessionData(saved); err != nil {
		t.Fatalf("write zoom: %v", err)
	}
	resetAppState()
	app.termView = nil
	app.loadSession()
	if !app.termOpen || !app.termZoom || app.termCollapsed {
		t.Errorf("loaded zoom = open %v / zoom %v / bar %v", app.termOpen, app.termZoom, app.termCollapsed)
	}

	// A stale zoom over a CLOSED panel: the clamp drops it — the panel
	// is closed, and nothing hidden may boot maximized.
	saved.TermOpen = false
	saved.TermZoomed = true
	saved.SideCollapsed = true
	if err := writeSessionData(saved); err != nil {
		t.Fatalf("write stale: %v", err)
	}
	resetAppState()
	app.termView = nil
	app.termOpen = true
	app.termZoom = true
	app.termCollapsed = true
	app.midH = 400
	app.loadSession()
	if app.termOpen || app.termZoom || app.termCollapsed {
		t.Errorf("the stale file did not close the panel: %v / %v / %v",
			app.termOpen, app.termZoom, app.termCollapsed)
	}
	if app.midH != 300 {
		t.Errorf("the closed file lost its carried height: %v (want TermH's 300)", app.midH)
	}
	if !app.sidebarCollapsed {
		t.Errorf("the sidebar's fold lost its independence: %v", app.sidebarCollapsed)
	}

	// Legacy: no fold fields at all keeps the panel closed and the
	// sidebar standing.
	legacy := []byte(`{"view":"Changes","sidebarW":411}`)
	if err := writeSessionFile(legacy); err != nil {
		t.Fatalf("write legacy: %v", err)
	}
	resetAppState()
	app.termView = nil
	app.sidebarCollapsed = true
	app.termOpen = true
	app.termCollapsed = true
	app.termZoom = true
	app.loadSession()
	if app.sidebarCollapsed || app.termOpen || app.termCollapsed || app.termZoom {
		t.Errorf("the legacy file did not keep the defaults: side %v open %v bar %v zoom %v",
			app.sidebarCollapsed, app.termOpen, app.termCollapsed, app.termZoom)
	}
}

func TestSessionLegacyFilesField(t *testing.T) {
	if v := viewFromName("Files"); v != viewFiles {
		t.Fatalf(`viewFromName("Files") = %v, want viewFiles`, v)
	}
	if v := viewFromName("Terminal"); v != viewChanges {
		t.Fatalf(`viewFromName("Terminal") = %v, want viewChanges`, v)
	}
	// The legacy tab record: no filesSel key, the view a name this
	// shell does not know (the pre-Files build's "Terminal").
	legacy := []byte(`{
      "view": "Terminal",
      "tabs": [{"path": "___never_opened___", "view": "Terminal"}],
      "active": 0
    }`)
	if err := writeSessionFile(legacy); err != nil {
		t.Fatalf("write legacy: %v", err)
	}
	dir := newTestRepo(t)
	if err := os.MkdirAll(filepath.Join(dir, "src"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "src/main.go"), []byte("package main\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	resetAppState()
	// The repo lives in a t.TempDir; close its backend before the
	// removal runs, or the backend's late writes race the cleanup.
	t.Cleanup(resetAppState)
	app.loadSession() // must not panic; the dead path skips
	if err := app.openTab(dir); err != nil {
		t.Fatalf("open: %v", err)
	}
	wt := app.tab()
	if wt == nil {
		t.Fatalf("no tab opened")
	}
	waitTabQuiesce(t, wt) // the opening walk's writes land before the TempDir removal
	// The restored record's unknown view clamps to Changes and the
	// missing filesSel reads as no pick.
	if wt.viewSel != viewChanges {
		t.Errorf("clamp: viewSel = %v, want Changes", wt.viewSel)
	}
	if wt.selPath != "" {
		t.Errorf("clamp: selPath = %q, want empty", wt.selPath)
	}
	// A session that names Files restores into it, with the pick.
	filesRel := []byte(`{
      "view": "Files",
      "tabs": [{"path": ` + mustJSON(dir) + `, "view": "Files", "filesSel": "src/main.go"}],
      "active": 0
    }`)
	if err := writeSessionFile(filesRel); err != nil {
		t.Fatalf("write files session: %v", err)
	}
	resetAppState()
	app.loadSession()
	wt = app.tab()
	if wt == nil {
		t.Fatalf("no tab opened for the Files session")
	}
	waitTabQuiesce(t, wt) // same discipline for the second open
	if wt.viewSel != viewFiles {
		t.Errorf("the Files session lost its view: %v", wt.viewSel)
	}
	if wt.selPath != "src/main.go" {
		t.Errorf("the Files session lost its pick: %q", wt.selPath)
	}
	// The snapshot keeps the field so the write stays lossless.
	snap := app.sessionSnapshot()
	if len(snap.Tabs) != 1 || snap.Tabs[0].FilesSel != "src/main.go" {
		t.Errorf("snapshot lost filesSel: %+v", snap.Tabs)
	}
}

func TestSessionDoesNotOverrideExplicitRepo(t *testing.T) {
	repoA := newTestRepo(t)
	repoB := newTestRepo(t)
	// Record A's own face exactly as a previous run would have.
	resetAppState()
	if err := app.openTab(repoA); err != nil {
		t.Fatalf("open A: %v", err)
	}
	tr := ui.NewTester(app.view, 1100, 720)
	pump(tr, 4)
	tabA := app.tab()
	tabA.mu.Lock()
	tabA.viewSel, tabA.sidebarW, tabA.selFile = viewHistory, 413, "a.go"
	tabA.mu.Unlock()
	app.termOpen, app.midH = true, 300
	if err := writeSessionData(app.sessionSnapshot()); err != nil {
		t.Fatalf("write session: %v", err)
	}

	// The next launch names B explicitly.
	resetAppState()
	if err := app.openTab(repoB); err != nil {
		t.Fatalf("open B: %v", err)
	}
	tr = ui.NewTester(app.view, 1100, 720)
	pump(tr, 4)
	rootB := app.tab().root
	app.loadSessionFor(true)
	pump(tr, 4)

	tab := app.tab()
	if tab == nil {
		t.Fatal("no tab after the session load")
	}
	if tab.root != rootB {
		t.Fatalf("the session replaced the explicit repo: tab root %q, want %q", tab.root, rootB)
	}
	// A's per-tab face did not ride onto B.
	if tab.viewSel != viewChanges || tab.selFile != "" {
		t.Errorf("A's per-tab face leaked onto B: view %v, selFile %q", tab.viewSel, tab.selFile)
	}
	// The global panel state still restores (it is not repo-specific).
	if !app.termOpen || app.midH != 300 {
		t.Errorf("the global panel state did not restore: termOpen %v, termH %v", app.termOpen, app.midH)
	}
}

// TestSessionLayoutRestoresSameRepo is the companion: when the session's
// repo IS the opened one, its view/sidebar/open files land.
func TestSessionLayoutRestoresSameRepo(t *testing.T) {
	dir := filesFixtureRepo(t)
	resetAppState()
	if err := app.openTab(dir); err != nil {
		t.Fatalf("open: %v", err)
	}
	tr := ui.NewTester(app.view, 1100, 720)
	pump(tr, 4)
	if err := writeSessionData(sessionData{
		Tabs: []tabRecord{{
			Path: dir, View: viewNames[viewFiles], SidebarW: 320,
			OpenFiles: []sessOpenFile{
				{Kind: "code", Path: "top.go"},
				{Kind: "preview", Path: "docs/book.md"},
				{Kind: "code", Path: "docs/book.md"},
			},
			ActiveFile: 2,
		}},
		Active: 0,
	}); err != nil {
		t.Fatalf("write session: %v", err)
	}
	app.loadSession()
	pump(tr, 8)
	tab := app.tab()
	if tab == nil {
		t.Fatal("no tab after the session load")
	}
	tab.mu.Lock()
	defer tab.mu.Unlock()
	if tab.viewSel != viewFiles {
		t.Errorf("viewSel = %v, want Files", tab.viewSel)
	}
	if tab.sidebarW != 320 {
		t.Errorf("sidebarW = %.0f, want 320", tab.sidebarW)
	}
	if len(tab.openFiles) != 3 || tab.activeFile != 2 {
		t.Fatalf("the file tabs restored as %+v, active %d", tab.openFiles, tab.activeFile)
	}
	if tab.openFiles[1].kind != filePreview || tab.openFiles[1].path != "docs/book.md" {
		t.Errorf("the preview seat restored as %+v", tab.openFiles[1])
	}
}

func TestTabShelfLadder(t *testing.T) {
	for _, dark := range []bool{false, true} {
		name := "light"
		if dark {
			name = "dark"
		}
		t.Run(name, func(t *testing.T) {
			if _, err := exec.LookPath("git"); err != nil {
				t.Skip("git not installed")
			}
			resetAppState()
			dir := dumpGitRepo(t)
			if err := app.openTab(dir); err != nil {
				t.Fatalf("open: %v", err)
			}
			tr := ui.NewTester(app.view, 1100, 720)
			if dark {
				tr.SetDark(true)
			}
			pump(tr, 8)
			tk := tokens(dark)
			sz := sizes()

			// Two tabs: the second lands active, the first rests inactive.
			app.openCodeTab(app.tab(), "main.go")
			pump(tr, 6)
			app.openCodeTab(app.tab(), "feature.go")
			pump(tr, 10)
			card := mustFind(t, tr, "reader pane")
			img := tr.Image()
			// The shelf's own ink, read past the chips (the below-air
			// rows are the band's pure slab — no chip, no arc): EXACT
			// tabBand, never the plane's ink.
			shelfX := int(card.X+card.W) - 60
			shelfY := int(card.Y) + int(sz.HairlineW) + int(sz.TabRowH/2) // mid-band, past the seats
			if got := bndHex(img.RGBAAt(shelfX, shelfY)); got != bndInkHex(tk.TabBand) {
				t.Errorf("%s: the shelf slab (%d,%d) reads %s, want the shelf ink %s — the band did not take its own tier",
					name, shelfX, shelfY, got, bndInkHex(tk.TabBand))
			}
			if tk.TabBand == tk.Surface {
				t.Fatalf("%s: the shelf ink equals the plane's — the derivation collapsed", name)
			}

			// The resting chip and the active chip, read inside the
			// left pad zone (chip-local (6,22): face-only, no label, no
			// arc blend, no ×'s neighborhood). Resting = the shelf
			// THROUGH the transparent chip; active = the plane's ink.
			chipRead := func(labeler string) string {
				r, ok := tr.Find(labeler)
				if !ok || r.H != sz.TabRowH {
					t.Fatalf("%s: chip %q not found or not a chip: %v", name, labeler, r)
				}
				return bndHex(img.RGBAAt(int(r.X)+4, int(r.Y)+35))
			}
			rest := chipRead("main.go")
			if got, want := rest, bndInkHex(tk.TabBand); got != want {
				t.Errorf("%s: the resting chip reads %s, want the shelf through it (%s)", name, got, want)
			}
			edit := chipRead("feature.go")
			if got, want := edit, bndInkHex(tk.Surface); got != want {
				t.Errorf("%s: the active chip reads %s, want the plane's ink %s", name, got, want)
			}

			// The active bracket spans the full band column.
			bR, _ := tr.Find("feature.go")
			if bR.H != sz.TabRowH {
				t.Fatalf("%s: bridge rect drift: %v", name, bR)
			}
			// The active face owns the 5px accent dot on its midline.
			if got, want := bndHex(img.RGBAAt(int(bR.X)+8, int(bR.Y)+int(sz.TabRowH/2))), bndInkHex(tk.Accent); got != want {
				t.Errorf("%s: the active face's accent dot reads %s, want %s", name, got, want)
			}
			bx := int(bR.X + bR.W/2)
			for _, dy := range []int{int(sz.TabRowH) - 6, int(sz.TabRowH) - 2} {
				if got, want := bndHex(img.RGBAAt(bx, int(card.Y)+dy)), bndInkHex(tk.Surface); got != want {
					t.Errorf("%s: the bridge broke at dy=%d: %s, want the face's surface (the cut is back)", name, dy, got)
				}
			}
			if got, want := bndHex(img.RGBAAt(shelfX, shelfY)), bndInkHex(tk.TabBand); got != want {
				t.Errorf("%s: the shelf beside the bridge broke: %s, want %s", name, got, want)
			}

			// THE ASK, in pixels: the resting tab's background and the
			// editor face's background must differ — the ladder's whole
			// point (light 8/255 steps, dark 5, both ≥3).
			d := 0
			for _, pair := range [][2]uint8{
				{tk.TabBand.R, tk.Surface.R}, {tk.TabBand.G, tk.Surface.G}, {tk.TabBand.B, tk.Surface.B},
			} {
				v := int(pair[0]) - int(pair[1])
				if v < 0 {
					v = -v
				}
				if v > d {
					d = v
				}
			}
			if d < 3 {
				t.Fatalf("%s: shelf vs face delta %d — the resting tier collapsed onto the editor face", name, d)
			}

			// Hover escalates ONE grade past the shelf: sunken2, exact.
			r, ok := tr.Find("main.go")
			if !ok || r.H != sz.TabRowH {
				t.Fatalf("%s: hover target chip vanished", name)
			}
			tr.Move(r.X+r.W/2, r.Y+r.H/2)
			tr.Advance(300 * time.Millisecond)
			pump(tr, 4)
			img = tr.Image()
			if got, want := bndHex(img.RGBAAt(int(r.X)+4, int(r.Y)+35)), bndInkHex(tk.Sunken2); got != want {
				t.Errorf("%s: hovered resting chip reads %s, want the escalation tier %s", name, got, want)
			}
			// And the wash retires with the pointer: back to the shelf.
			tr.Move(2, 2)
			tr.Advance(300 * time.Millisecond)
			pump(tr, 4)
			img = tr.Image()
			if got, want := bndHex(img.RGBAAt(int(r.X)+4, int(r.Y)+35)), bndInkHex(tk.TabBand); got != want {
				t.Errorf("%s: unhovered chip reads %s, want the shelf back through it (%s)", name, got, want)
			}
		})
	}
}

// stripOverflowRepo builds a repository whose five files' labels each
// clamp to the 220 chip ceiling, so four seats alone outgrow the band.
func stripOverflowRepo(t *testing.T) string {
	t.Helper()
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git not installed")
	}
	dir := t.TempDir()
	run := func(args ...string) {
		out, err := exec.Command("git", append([]string{"-C", dir}, args...)...).CombinedOutput()
		if err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, out)
		}
	}
	run("init")
	run("config", "user.email", "probe@zeta")
	run("config", "user.name", "probe")
	run("config", "commit.gpgsign", "false")
	for i := range 5 {
		name := filepath.Join(dir, fmt.Sprintf(
			"a-very-long-overflow-seat-label-number-%02d-well-past-the-ceiling-chip.txt", i))
		if err := os.WriteFile(name, []byte(fmt.Sprintf("overflow fixture #%d\n", i)), 0o644); err != nil {
			t.Fatal(err)
		}
		run("add", ".")
	}
	out, err := exec.Command("git", "-C", dir, "commit", "-m", "overflow fixture").CombinedOutput()
	if err != nil {
		t.Fatalf("commit: %v\n%s", err, out)
	}
	return dir
}

func waitLabel(t *testing.T, tr *ui.Tester, label string, h float32) ui.Rect {
	t.Helper()
	deadline := time.Now().Add(slowWait(8 * time.Second))
	for time.Now().Before(deadline) {
		if r, ok := tr.Find(label); ok && r.H == h {
			return r
		}
		pump(tr, 2)
	}
	t.Fatalf("seat %q (h=%.0f) never showed", label, h)
	return ui.Rect{}
}

func TestTabStripScrollReveal(t *testing.T) {
	for _, dark := range []bool{false, true} {
		name := "light"
		if dark {
			name = "dark"
		}
		t.Run(name, func(t *testing.T) {
			resetAppState()
			dir := stripOverflowRepo(t)
			if err := app.openTab(dir); err != nil {
				t.Fatalf("open: %v", err)
			}
			tr := ui.NewTester(app.view, 1100, 720)
			if dark {
				tr.SetDark(true)
			}
			pump(tr, 8)
			sz := sizes()
			wt := app.tab()
			// The collapsed sidebar drops the list column — the fixture's
			// file names label BOTH tree rows and seats, so the probe
			// strips the duplicates (and 5×220+gaps = 1116 still overflows
			// the collapsed 1059 viewport).
			app.sidebarCollapsed = true
			pump(tr, 4)

			// Five 220-ceiling seats exceed any sane band: open them all,
			// each activation landing on the freshly opened seat.
			labels := make([]string, 5)
			for i := range 5 {
				p := fmt.Sprintf(
					"a-very-long-overflow-seat-label-number-%02d-well-past-the-ceiling-chip.txt", i)
				app.openCodeTab(wt, p)
				pump(tr, 4)
				labels[i] = filepath.Base(p)
			}
			card := mustFind(t, tr, "reader pane")
			strip := ui.Rect{X: card.X, Y: card.Y + sz.HairlineW,
				W: card.W, H: sz.TabRowH}

			// The reveal fired on the last activation: the scrolled X
			// carries the strip's tail into view.
			if wt.stripSc.X <= 0 {
				t.Fatalf("%s: the strip revealed nothing (X=%.1f) — the activation did not scroll", name, wt.stripSc.X)
			}

			// Pin A — no seat collapses: all five seats are real rects
			// with width. Find resolves each label's seat.
			seats := make([]ui.Rect, 5)
			for i, label := range labels {
				r, ok := tr.Find(label)
				if !ok || r.H != sz.TabRowH || r.W < sz.TabMin || r.W > sz.TabMax {
					t.Fatalf("%s: seat %d drifted: %v (want %0.f..%.0f wide, h %.0f)",
						name, i, r, sz.TabMin, sz.TabMax, sz.TabRowH)
				}
				seats[i] = r
			}

			// Pin B — the ACTIVE seat (the last opened) is fully inside
			// the strip's viewport: reveal's whole promise.
			act := seats[4]
			if _, ok := tr.Find(labels[4]); !ok {
				t.Fatalf("%s: the active seat vanished", name)
			}
			if act.X < strip.X-0.5 || act.X+act.W > strip.X+strip.W+0.5 {
				t.Errorf("%s: the active seat %v rides outside the strip viewport %v — the reveal did not land", name, act, strip)
			}

			// Pin C — switching back to the FIRST seat reveals it too:
			// the walk returns to the strip's head.
			app.activateFileTab(wt, 0)
			pump(tr, 6)
			first := waitLabel(t, tr, labels[0], sz.TabRowH)
			if first.X < strip.X-0.5 || first.X+first.W > strip.X+strip.W+0.5 {
				t.Errorf("%s: the revealed first seat %v rides outside the viewport %v", name, first, strip)
			}
			if wt.stripSc.X < 0 {
				t.Errorf("%s: the reveal scrolled the strip negative (X=%.1f)", name, wt.stripSc.X)
			}

			// Pin D — the user's own scroll is not hijacked: after the
			// reveal settles, scrolling the strip to the head and
			// re-pumping WITHOUT an activation change keeps the manual X.
			wt.stripSc.X = 0
			pump(tr, 4)
			if wt.stripSc.X > 1 {
				t.Errorf("%s: the strip scrolled itself back (X=%.1f) — the reveal is not a one-shot", name, wt.stripSc.X)
			}
		})
	}
}

// restoreSeatLabel is the restore fixture's file label — the same
// 220-ceiling shape the overflow seats share, at the repo root.
func restoreSeatLabel(i int) string {
	return fmt.Sprintf("a-very-long-overflow-seat-label-number-%02d-well-past-the-ceiling-chip.txt", i)
}

// restoreOverflowRepo builds the fixture with n seats' labels pinned at
// the 220 chip ceiling (stripOverflowRepo's shape, n seats).
func restoreOverflowRepo(t *testing.T, n int) string {
	t.Helper()
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git not installed")
	}
	dir := t.TempDir()
	run := func(args ...string) {
		out, err := exec.Command("git", append([]string{"-C", dir}, args...)...).CombinedOutput()
		if err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, out)
		}
	}
	run("init")
	run("config", "user.email", "probe@zeta")
	run("config", "user.name", "probe")
	run("config", "commit.gpgsign", "false")
	for i := range n {
		name := filepath.Join(dir, restoreSeatLabel(i))
		if err := os.WriteFile(name, []byte(fmt.Sprintf("restore fixture #%d\n", i)), 0o644); err != nil {
			t.Fatal(err)
		}
		run("add", ".")
	}
	out, err := exec.Command("git", "-C", dir, "commit", "-m", "restore fixture").CombinedOutput()
	if err != nil {
		t.Fatalf("commit: %v\n%s", err, out)
	}
	return dir
}

// seedRestoreSession writes the restore session: one repo tab, all n
// seats open as code tabs, the LAST one active. The view rides Changes
// (the fixture commits every file, so the sidebar tree is empty and the
// Changes list carries no file labels — the seat labels are Find's own;
// the Files view's browser rows would carry them twice). The sidebar
// STANDS at 250: the 900 window then lays a ~590 viewport, which is
// what puts the restore outside the clamp's luck and inside the failure
// window the reveal came for.
func seedRestoreSession(t *testing.T, dir string, n int) {
	t.Helper()
	files := make([]sessOpenFile, n)
	for i := range n {
		files[i] = sessOpenFile{Kind: "code", Path: restoreSeatLabel(i)}
	}
	sess := sessionData{
		RecentRepos: []string{dir},
		Tabs: []tabRecord{{
			Path:       dir,
			View:       viewNames[viewChanges],
			SidebarW:   250,
			OpenFiles:  files,
			ActiveFile: n - 1,
		}},
		Active: 0,
	}
	body, err := json.Marshal(sess)
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}
	if err := writeSessionFile(body); err != nil {
		t.Fatalf("writeSessionFile: %v", err)
	}
}

// TestTabStripScrollRevealRestore checks the restore-lane reveal.
func TestTabStripScrollRevealRestore(t *testing.T) {
	const seats = 7
	for _, dark := range []bool{false, true} {
		name := "light"
		if dark {
			name = "dark"
		}
		t.Run(name, func(t *testing.T) {
			resetAppState()
			// The restore's frames arm the debounced session writer; the
			// reset standing down at test end stops it (a pending write
			// would land inside the next test's own session file).
			t.Cleanup(resetAppState)
			dir := restoreOverflowRepo(t, seats)
			seedRestoreSession(t, dir, seats)
			app.loadSession()
			wt := app.tab()
			if wt == nil {
				t.Fatalf("%s: no tab restored", name)
			}
			wt.mu.Lock()
			got := wt.activeFile
			wt.mu.Unlock()
			if got != seats-1 {
				t.Fatalf("%s: restored activeFile = %d, want %d", name, got, seats-1)
			}
			tr := ui.NewTester(app.view, 900, 720)
			if dark {
				tr.SetDark(true)
			}
			pump(tr, 12)

			sz := sizes()
			card := mustFind(t, tr, "reader pane")
			strip := ui.Rect{X: card.X, Y: card.Y + sz.HairlineW,
				W: card.W, H: sz.TabRowH}

			// The restored active seat sits whole inside the viewport.
			act, ok := tr.Find(restoreSeatLabel(seats - 1))
			if !ok || act.H != sz.TabRowH {
				t.Fatalf("%s: the restored active seat %q never showed (%v, want a tabRowH %.0f face)",
					name, restoreSeatLabel(seats-1), act, sz.TabRowH)
			}
			t.Logf("%s: strip viewport %v, active seat %v, booked X %.1f (MaxX %.1f)",
				name, strip, act, wt.stripSc.X, wt.stripSc.MaxX)
			if act.X < strip.X-0.5 || act.X+act.W > strip.X+strip.W+0.5 {
				t.Errorf("%s: the restored active seat %v rides outside the strip viewport %v (X=%.1f MaxX=%.1f)",
					name, act, strip, wt.stripSc.X, wt.stripSc.MaxX)
			}

			// The bookkeeping's side: the reveal centers the seat, and the
			// container pins the overshoot at the content's end — the
			// booked X lands at actRight − viewport (the right-flush
			// clamp), never short of it. actOff + actW from the walk's own
			// arithmetic: seven 220-ceiling chips at one tabMax+xs stride.
			stride := sz.TabMax + sz.XS
			actRight := float32(seats-1)*stride + sz.TabMax
			if edge := actRight - strip.W - 2; wt.stripSc.X < edge || wt.stripSc.X > wt.stripSc.MaxX+1 {
				t.Errorf("%s: the reveal's booked X = %.1f (MaxX %.1f) misses the tail clamp %.1f..%.1f",
					name, wt.stripSc.X, wt.stripSc.MaxX, edge, wt.stripSc.MaxX+1)
			}

			// The one-shot holds on restore too: after the reveal
			// settles, a manual scroll stands without an activation
			// change (the user's own scroll is not hijacked).
			wt.stripSc.X = 0
			pump(tr, 4)
			if wt.stripSc.X > 1 {
				t.Errorf("%s: the strip scrolled itself back after restore (X=%.1f) — the reveal is not a one-shot", name, wt.stripSc.X)
			}
		})
	}
}

// TestSessionCorruptBacksUp pins the corruption policy: malformed JSON
// moves aside to .bak and startup continues from an empty session.
func TestSessionCorruptBacksUp(t *testing.T) {
	path, err := sessionFile()
	if err != nil {
		t.Fatalf("session path: %v", err)
	}
	_ = os.Remove(path + ".bak")
	if err := os.WriteFile(path, []byte("{ not json"), 0o600); err != nil {
		t.Fatalf("write corrupt: %v", err)
	}
	resetAppState()
	app.loadSession() // must not panic; state stays empty
	if _, err := os.Stat(path + ".bak"); err != nil {
		t.Errorf("the corrupt session was not kept aside: %v", err)
	}
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Errorf("the corrupt session stayed in place: %v", err)
	}
	resetAppState()
}

// TestSessionFilePrivate pins the 0600 mode: the file names repositories.
func TestSessionFilePrivate(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("POSIX permissions")
	}
	if err := writeSessionData(sessionData{Version: session.Version}); err != nil {
		t.Fatalf("write: %v", err)
	}
	path, err := sessionFile()
	if err != nil {
		t.Fatalf("session path: %v", err)
	}
	info, err := os.Stat(path)
	if err != nil {
		t.Fatalf("stat: %v", err)
	}
	if got := info.Mode().Perm(); got != 0o600 {
		t.Errorf("session mode = %o, want 600", got)
	}
}

// TestRestoreScrollOnce pins the list handoff: wait for data, apply a
// positive offset once, and never reapply after the user scrolls.
func TestRestoreScrollOnce(t *testing.T) {
	tab := &workspaceTab{restoreChangesY: 120}
	var sc ui.ScrollState
	tab.restoreListScroll(&tab.restoreChangesY, &sc, false)
	if sc.Y != 0 || tab.restoreChangesY != 120 {
		t.Fatalf("not-ready restore = %v / pending %v", sc.Y, tab.restoreChangesY)
	}
	tab.restoreListScroll(&tab.restoreChangesY, &sc, true)
	if sc.Y != 120 || tab.restoreChangesY != -1 {
		t.Fatalf("ready restore = %v / pending %v", sc.Y, tab.restoreChangesY)
	}
	sc.Y = 30 // the user scrolls after the restore
	tab.restoreListScroll(&tab.restoreChangesY, &sc, true)
	if sc.Y != 30 {
		t.Errorf("the consumed pending reapplied: %v", sc.Y)
	}

	// A zero offset is the default: it only consumes the pending value.
	var top ui.ScrollState
	fresh := &workspaceTab{}
	fresh.restoreListScroll(&fresh.restoreChangesY, &top, true)
	if fresh.restoreChangesY != -1 {
		t.Errorf("zero restore left pending %v", fresh.restoreChangesY)
	}
}

// TestTakeEditorRestoreOnce pins the caret handoff: one delivery per
// path, then the live editor state owns it.
func TestTakeEditorRestoreOnce(t *testing.T) {
	tab := &workspaceTab{viewRestore: map[string]editorRestore{
		"src/a.go": {line: 12, col: 4, scrollY: 320},
	}}
	v, ok := tab.takeEditorRestore("src/a.go")
	if !ok || v.line != 12 || v.col != 4 || v.scrollY != 320 {
		t.Fatalf("caret = %+v, ok %v", v, ok)
	}
	if _, ok := tab.takeEditorRestore("src/a.go"); ok {
		t.Errorf("the caret restored twice")
	}
}

// TestSessionRestoresReaderCaret drives the whole handoff: the session's
// caret waits in viewRestore until the reader doc builds its editor
// state, then lands (clamped) and is consumed.
func TestSessionRestoresReaderCaret(t *testing.T) {
	dir := readerEditorRepo(t)
	saved := sessionData{
		Version:     session.Version,
		RecentRepos: []string{dir},
		Tabs: []tabRecord{{
			Path: dir, View: viewNames[viewFiles], ActiveFile: 0,
			OpenFiles: []sessOpenFile{{
				Kind: "code", Path: "long.log",
				CursorLine: 20, CursorCol: 5, ScrollY: 120,
			}},
		}},
	}
	body, err := json.Marshal(saved)
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}
	if err := writeSessionFile(body); err != nil {
		t.Fatalf("write: %v", err)
	}
	resetAppState()
	app.loadSession()
	tab := app.tab()
	if tab == nil {
		t.Fatalf("the session opened no tab")
	}
	waitTabQuiesce(t, tab)
	tr := ui.NewTester(app.view, 1100, 720)
	tr.SetDark(true)
	deadline := time.Now().Add(slowWait(8 * time.Second))
	var st *editor.State
	for time.Now().Before(deadline) {
		tab.mu.Lock()
		if ft := tab.activeFileTab(); ft != nil && ft.kind == fileCode {
			st = ft.ed
		}
		path := tab.selPath
		tab.mu.Unlock()
		if st != nil && path == "long.log" {
			break
		}
		st = nil
		pump(tr, 2)
	}
	if st == nil {
		t.Fatalf("the restored file tab never opened its reader")
	}
	if pos := st.CursorPos(); pos.Line != 20 || pos.Col != 5 {
		t.Errorf("caret = %+v, want line 20 col 5", pos)
	}
	if st.ScrollY() <= 0 {
		t.Errorf("the restored scroll stayed at the top: %.1f", st.ScrollY())
	}
	if _, ok := tab.takeEditorRestore("long.log"); ok {
		t.Errorf("the caret restore was not consumed")
	}
	resetAppState()
}

// TestSessionRestoresListScroll pins the late-landing one-shot: the
// saved History offset waits for the walk, applies once, and is gone.
func TestSessionRestoresListScroll(t *testing.T) {
	dir := scratchGitRepo(t, map[string]string{"a.txt": "a\n"})
	for i := range 60 {
		gitRun(t, dir, "commit", "--allow-empty", "-q", "-m", fmt.Sprintf("c%02d", i))
	}
	saved := sessionData{
		Version:     session.Version,
		RecentRepos: []string{dir},
		Tabs: []tabRecord{{
			Path: dir, View: viewNames[viewHistory], HistoryScroll: 120,
		}},
	}
	body, err := json.Marshal(saved)
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}
	if err := writeSessionFile(body); err != nil {
		t.Fatalf("write: %v", err)
	}
	resetAppState()
	app.loadSession()
	tab := app.tab()
	if tab == nil {
		t.Fatalf("the session opened no tab")
	}
	tr := ui.NewTester(app.view, 1100, 720)
	tr.SetDark(true)
	deadline := time.Now().Add(slowWait(8 * time.Second))
	for time.Now().Before(deadline) {
		tab.mu.Lock()
		loaded := tab.historyLoaded
		tab.mu.Unlock()
		if loaded {
			break
		}
		pump(tr, 2)
	}
	pump(tr, 4)
	tab.mu.Lock()
	y, pending := tab.historySc.Y, tab.restoreHistoryY
	tab.mu.Unlock()
	if pending != -1 {
		t.Errorf("the scroll pending was not consumed: %v", pending)
	}
	if y != 120 {
		t.Errorf("history scroll = %v, want the saved 120", y)
	}
	resetAppState()
}

// TestSessionDropsVanishedOpenFile pins the restore contract: a file gone
// between runs loses its tab; a dirty draft for one still comes back.
func TestSessionDropsVanishedOpenFile(t *testing.T) {
	cleanSession(t)
	dir := scratchGitRepo(t, map[string]string{"a.go": "package a\n", "b.go": "package b\n"})
	resetAppState()
	if err := app.openTab(dir); err != nil {
		t.Fatal(err)
	}
	waitTabQuiesce(t, app.tab())
	draft := "package b\n\n// recovered\n"
	if err := writeSessionData(sessionData{Tabs: []tabRecord{{
		Path: dir,
		OpenFiles: []sessOpenFile{
			{Kind: "code", Path: "a.go"},
			{Kind: "code", Path: "b.go"},
			{Kind: "code", Path: "gone.go"},
			{Kind: "code", Path: "deleted.go", Draft: &draft},
		},
		ActiveFile: 1,
	}}}); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(filepath.Join(dir, "b.go")); err != nil {
		t.Fatal(err)
	}
	resetAppState()
	app.loadSession()
	wt := app.tab()
	if wt == nil {
		t.Fatal("no tab restored")
	}
	waitTabQuiesce(t, wt)
	wt.mu.Lock()
	defer wt.mu.Unlock()
	for _, ft := range wt.openFiles {
		if ft.path == "b.go" || ft.path == "gone.go" {
			t.Fatalf("a vanished file kept its tab: %+v", wt.openFiles)
		}
	}
	if len(wt.openFiles) != 2 {
		t.Fatalf("restored tabs = %+v, want a.go and the deleted draft", wt.openFiles)
	}
	if wt.openFiles[1].path != "deleted.go" || wt.openFiles[1].pendingDraft == nil {
		t.Fatalf("the deleted file's draft was lost: %+v", wt.openFiles[1])
	}
}

// TestSessionRestoresExternalTab keeps a stdlib-style read-only tab across
// a restart; the flag rides the session record.
func TestSessionRestoresExternalTab(t *testing.T) {
	cleanSession(t)
	dir := scratchGitRepo(t, map[string]string{"a.go": "package a\n"})
	resetAppState()
	if err := app.openTab(dir); err != nil {
		t.Fatal(err)
	}
	extDir := t.TempDir()
	ext := filepath.Join(extDir, "stdlib.go")
	if err := os.WriteFile(ext, []byte("package stdlib\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := writeSessionData(sessionData{Tabs: []tabRecord{{
		Path:      dir,
		OpenFiles: []sessOpenFile{{Kind: "code", Path: ext, External: true}},
	}}}); err != nil {
		t.Fatal(err)
	}
	resetAppState()
	app.loadSession()
	wt := app.tab()
	if wt == nil {
		t.Fatal("no tab restored")
	}
	tr := ui.NewTester(app.view, 1100, 720)
	pump(tr, 10)
	tab := wt.activeFileTab()
	if tab == nil || !tab.external || tab.path != ext {
		t.Fatalf("external tab not restored: %+v", tab)
	}
	if tab.ed == nil || !tab.ed.ReadOnly || !strings.Contains(tab.ed.Buffer.String(), "package stdlib") {
		t.Fatalf("external reader not loaded: %+v", tab)
	}
}
