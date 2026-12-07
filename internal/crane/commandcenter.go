package crane

// commandcenter.go owns the Command Center's data: the file walk, the
// fuzzy matcher, the row builder and the open/pick verbs. The float
// renders in internal/crane/ui/overlays.

import (
	"path/filepath"
	"sort"
	"strings"
)

// the row caps and the panel's visible row budget
const (
	ccCapEmpty = 10
	ccCapQuery = 50

	ccRowsVisible = 10
)

// ---- the walk (the tab's data face; everything under mu) ----

// wantCCWalk starts the file walk if one is not already running.
func (a *App) wantCCWalk(t *workspaceTab) {
	if t == nil {
		return
	}
	t.mu.Lock()
	if t.ccDone || t.ccBusy || t.backend == nil {
		t.mu.Unlock()
		return
	}
	t.ccBusy = true
	t.ccGen++
	gen := t.ccGen
	t.mu.Unlock()
	go t.ccWalk(gen)
}

// ccWalk folds the working-tree index into the flat file list. The
// index already walked the disk for the Files view, so the Command
// Center shares it instead of asking the backend per directory; the
// list therefore carries untracked files too.
func (t *workspaceTab) ccWalk(gen int) {
	if t.closed.Load() {
		return
	}
	defer t.invalidate()
	ix, err := t.ensureTreeIndex()
	if t.closed.Load() {
		return
	}
	t.mu.Lock()
	if t.ccGen != gen {
		t.mu.Unlock()
		return // refreshAll reset the face: this walk is history
	}
	if err != nil && ix == nil {
		t.ccDone, t.ccBusy = true, false // stop the spinner; the banner speaks
		t.mu.Unlock()
		t.repoErr("files", err)
		return
	}
	var files []string
	queue := []string{""}
	seen := map[string]bool{"": true}
	for len(queue) > 0 {
		dir := queue[0]
		queue = queue[1:]
		rows, _ := ix.Entries(dir)
		for _, e := range rows {
			p := e.Name
			if dir != "" {
				p = dir + "/" + e.Name
			}
			if e.Dir {
				if !seen[p] {
					seen[p] = true
					queue = append(queue, p)
				}
				continue
			}
			files = append(files, p)
		}
	}
	sort.Strings(files)
	t.ccFiles = files
	t.ccDone, t.ccBusy = true, false
	t.mu.Unlock()
	if err != nil {
		t.repoErr("files", err)
	}
}

// ccSnapshot returns the walk's paths and whether it finished.
func (t *workspaceTab) ccSnapshot() (files []string, done bool) {
	if t == nil {
		return nil, false
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	return append([]string(nil), t.ccFiles...), t.ccDone
}

// ccRecents returns opened code tabs, most recently activated first.
func (t *workspaceTab) ccRecents() []string {
	if t == nil {
		return nil
	}
	type used struct {
		path string
		use  uint64
	}
	var tabs []used
	for i := range t.openFiles {
		if t.openFiles[i].kind == fileCode {
			tabs = append(tabs, used{t.openFiles[i].path, t.openFiles[i].lastUse})
		}
	}
	sort.SliceStable(tabs, func(i, j int) bool { return tabs[i].use > tabs[j].use })
	out := make([]string, len(tabs))
	for i := range tabs {
		out[i] = tabs[i].path
	}
	return out
}

// ---- the fuzzy matcher ----

// fuzzyMatch matches query as a greedy case-folded subsequence.
func fuzzyMatch(path, query string) []int {
	lo, lq := strings.ToLower(path), strings.ToLower(query)
	if lq == "" {
		return nil
	}
	pr, qr := []rune(lo), []rune(lq)
	hits := make([]int, 0, len(qr))
	qi := 0
	for ri, r := range pr {
		if r == qr[qi] {
			hits = append(hits, ri)
			if qi++; qi == len(qr) {
				return hits
			}
		}
	}
	return nil
}

// fuzzyScore ranks a match: tighter spans, earlier, shorter paths first.
func fuzzyScore(path string, hits []int) int {
	return 8*(hits[len(hits)-1]-hits[0]) + hits[0] + len([]rune(path))
}

// ---- the rows (pure: the tests drive the same build the panel shows) ----

// ccRow is one overlay row.
type ccRow struct {
	path string
	name string
	dir  string
	hits []int
}

// ccRowOf splits one path into its row.
func ccRowOf(path string, hits []int) ccRow {
	r := ccRow{path: path, hits: hits}
	r.name = filepath.Base(path)
	if i := strings.LastIndex(path, "/"); i >= 0 {
		r.dir = path[:i]
	}
	return r
}

// ccBuildRows builds the overlay's rows.
func ccBuildRows(files, recents []string, query string) (rows []ccRow, nRecents int, capped bool) {
	query = strings.TrimSpace(query)
	if query == "" {
		seen := map[string]bool{}
		// recents arrive newest-first; read forward
		for i := 0; i < len(recents) && len(rows) < ccCapEmpty; i++ {
			if p := recents[i]; !seen[p] {
				seen[p] = true
				rows = append(rows, ccRowOf(p, nil))
				nRecents++
			}
		}
		for _, p := range files {
			if len(rows) >= ccCapEmpty {
				break
			}
			if !seen[p] {
				seen[p] = true
				rows = append(rows, ccRowOf(p, nil))
			}
		}
		return rows, nRecents, false
	}
	type hit struct {
		path  string
		hits  []int
		score int
	}
	var matched []hit
	for _, p := range files {
		if h := fuzzyMatch(p, query); h != nil {
			matched = append(matched, hit{p, h, fuzzyScore(p, h)})
		}
	}
	sort.Slice(matched, func(i, j int) bool {
		if matched[i].score != matched[j].score {
			return matched[i].score < matched[j].score
		}
		return matched[i].path < matched[j].path
	})
	for i, m := range matched {
		if i >= ccCapQuery {
			break
		}
		rows = append(rows, ccRowOf(m.path, m.hits))
	}
	return rows, 0, len(matched) > ccCapQuery
}

// ---- the overlay verbs ----

// ccReset clears the query state with the overlay.
func (a *App) ccReset() {
	a.ccOpen = false
	a.ccQuery, a.ccSel = "", 0
}

// ccPick opens or activates the picked path and closes the overlay.
func (a *App) ccPick(t *workspaceTab, path string) {
	a.ccReset()
	a.openCodeTab(t, path)
}

// ccToggle opens or closes the Command Center.
func (a *App) ccToggle() {
	t := a.tab()
	if t == nil {
		return
	}
	if a.ccOpen {
		a.ccReset()
	} else {
		// One modal at a time: Go to Symbol shares the search field's seat.
		if a.symbolOpen {
			a.symbolReset()
		}
		if a.searchOpen {
			a.searchReset()
		}
		// The overlay anchors to the tool row's search field. A zoomed
		// terminal hides that row, so leave zoom first; otherwise the
		// panel would open with nowhere to sit and surface later as a ghost.
		if a.termOpen && a.termZoom {
			a.termZoom = false
		}
		a.ccOpen = true
		a.ccQuery, a.ccSel = "", 0
		a.wantCCWalk(t) // the walk starts with the first open, index ready
	}
	a.invalidate()
}

// ---- the overlay ----
