package serow

// commandcenter.go owns the Command Center's data: the file walk, the
// fuzzy matcher, the row builder and the open/pick verbs. The float
// renders in internal/serow/ui/overlays.

import (
	"context"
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

// ---- the walk ----

// ccWalkKey names the walk's inputs: the tab and its tree-index
// generation. A cleared index bumps the generation, so the async value
// fetches again; switching tabs changes the key as well.
type ccWalkKey struct {
	tab *workspaceTab
	gen uint64
}

// ccWalkFetch builds the flat file list; tests replace it to hold a walk
// in flight.
var ccWalkFetch = func(ctx context.Context, t *workspaceTab) ([]string, error) {
	return t.ccWalkRows(ctx)
}

// ccWalkRows folds the working-tree index into the flat file list. The
// index already walked the disk for the Files view, so the Command
// Center shares it instead of asking the backend per directory; the
// list therefore carries untracked files too.
func (t *workspaceTab) ccWalkRows(ctx context.Context) ([]string, error) {
	ix, err := t.ensureTreeIndex()
	if ix == nil {
		return nil, err
	}
	var files []string
	queue := []string{""}
	seen := map[string]bool{"": true}
	for len(queue) > 0 {
		if cerr := ctx.Err(); cerr != nil {
			return nil, cerr
		}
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
	return files, nil
}

// publishCCWalkKey moves the walk's key signal to the active tab and its
// current index generation. The frame calls it, so a tab switch or a
// cleared index refetches without the page rebuilding.
func (a *App) publishCCWalkKey() {
	if a.commandCenter.walkKey == nil {
		return
	}
	t := a.tab()
	var k ccWalkKey
	if t != nil {
		t.mu.Lock()
		k = ccWalkKey{tab: t, gen: t.treeIndexGen}
		t.mu.Unlock()
	}
	if a.commandCenter.walkKey.Peek() != k {
		a.commandCenter.walkKey.Set(k)
	}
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

// ccRow is one overlay row: a file path in file mode or a command in
// command mode (cmdID names it, key carries its chord hint, group its
// section).
type ccRow struct {
	path  string
	name  string
	dir   string
	hits  []int
	cmdID string
	group string
	key   string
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
	a.ensureCCSignals()
	a.commandCenter.open.Set(false)
	a.commandCenter.query.Set("")
	a.commandCenter.sel.Set(0)
}

// ccPick opens or activates the picked path and closes the overlay.
func (a *App) ccPick(t *workspaceTab, path string) {
	a.ccReset()
	a.openCodeTab(t, path)
}

// ccToggle opens or closes the Command Center in file mode.
func (a *App) ccToggle() {
	if a.tab() == nil {
		return
	}
	if a.commandCenter.open.Peek() {
		a.ccReset()
	} else {
		a.ccOpen("")
	}
	a.invalidate()
}

// commandPaletteToggle opens the Command Center in command mode (a
// leading '>'), or closes it when it is already open. It works without
// a repository so workspace commands stay reachable from the welcome
// state.
func (a *App) commandPaletteToggle() {
	if a.commandCenter.open.Peek() {
		a.ccReset()
		a.invalidate()
		return
	}
	a.ccOpen(">")
}

// ccOpen mounts the overlay with its initial query, closing its siblings.
func (a *App) ccOpen(query string) {
	a.ensureCCSignals()
	// One modal at a time: Go to Symbol shares the search field's seat.
	if a.symbol.open.Peek() {
		a.symbolReset()
	}
	if a.search.open.Peek() {
		a.searchReset()
	}
	// The overlay anchors to the tool row's search field. A zoomed
	// terminal hides that row, so leave zoom first; otherwise the
	// panel would open with nowhere to sit and surface later as a ghost.
	if a.termOpen && a.termZoom {
		a.termZoom = false
	}
	a.commandCenter.open.Set(true)
	a.commandCenter.query.Set(query)
	a.commandCenter.sel.Set(0)
	a.commandCenter.revealed.Set(-1)
	a.commandCenter.scroll.ScrollTo(0, 0)
	a.invalidate()
}

// ccPickCommand runs a palette row's command and closes the overlay; the
// pick carries the command id, not a file path.
func (a *App) ccPickCommand(cmds []paletteCommand, id string) {
	for _, c := range cmds {
		if c.id != id {
			continue
		}
		a.ccReset()
		a.noteRecentCommand(id)
		if c.run != nil {
			c.run()
		}
		return
	}
	a.ccReset()
}

// ---- the overlay ----
