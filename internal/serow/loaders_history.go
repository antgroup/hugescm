package serow

// loaders_history.go holds HEAD's walk, its graph layout and their
// snapshots.

import (
	"sync"

	"slices"

	"github.com/egoist/mygo/ui"

	"github.com/antgroup/hugescm/internal/serow/git"
)

// historyPageSize is one page of the History list.
const historyPageSize = 200

// ensureHistorySignals makes the History list's items and footer signals.
func (t *workspaceTab) ensureHistorySignals() {
	if t.commitsOut != nil {
		return
	}
	t.commitsOut = ui.NewSignalFunc([]git.CommitRow(nil), nil)
	t.historyBusyOut = ui.NewSignal(false)
	t.historyEndOut = ui.NewSignal(false)
	t.historyCountOut = ui.NewSignal(0)
	t.stashesOut = ui.NewSignalFunc([]git.StashRow(nil), nil)
	t.graphItemsOut = ui.NewSignalFunc([]graphItem(nil), nil)
	t.syncOut = ui.NewSignal(git.Upstream{})
	t.remoteOut = ui.NewSignal("")
	t.stashCountOut = ui.NewSignal(0)
	t.statusCountsOut = ui.NewSignal([2]int{})
	t.statusRowsOut = ui.NewSignalFunc([]git.FileEntry(nil), nil)
	t.statusBusyOut = ui.NewSignal(false)
	t.branchesOut = ui.NewSignalFunc([]string(nil), nil)
	t.branchOut = ui.NewSignal("")
	t.remotesOut = ui.NewSignalFunc([]git.RemoteBranch(nil), nil)
	t.tagsOut = ui.NewSignalFunc([]git.TagInfo(nil), nil)
	t.diagnosticsVer = ui.NewSignal(0)
	t.paneVer = ui.NewSignal(0)
	t.commitVer = ui.NewSignal(0)
	t.treeMarksOut = ui.NewSignal[*treeMarks](nil)
}

// publishCommit repaints the commit detail card in place once its
// changeset or patch lands, so the background read never remakes the
// page (and never drops a menu or press in flight).
func (t *workspaceTab) publishCommit() {
	if t == nil || t.app == nil {
		return
	}
	t.app.postUI(func() {
		t.ensureHistorySignals()
		t.commitVer.Update(func(v int) int { return v + 1 })
	})
}

// publishHistory moves a landed walk into the list's signals on the
// frame: rows, the footer's busy/end facts and the count. A refresh then
// updates the list in place instead of remaking the page.
func (t *workspaceTab) publishHistory() {
	if t == nil || t.app == nil {
		return
	}
	t.app.postUI(func() {
		t.ensureHistorySignals()
		t.mu.Lock()
		rows := append([]git.CommitRow(nil), t.graphData.c...)
		g := append([]graphRow(nil), t.graphData.g...)
		busy, end := t.historyBusy, t.historyEnd
		t.mu.Unlock()
		t.commitsOut.Set(rows)
		items := make([]graphItem, len(rows))
		for i := range rows {
			if i < len(g) {
				items[i] = graphItem{cm: rows[i], gr: g[i]}
			}
		}
		t.graphItemsOut.Set(items)
		t.historyBusyOut.Set(busy)
		t.historyEndOut.Set(end)
		t.historyCountOut.Set(len(rows))
	})
}

// loadHistory re-runs the walk the tab last aimed at: the open and
// refresh path, which keeps an active search.
func (t *workspaceTab) loadHistory() {
	t.mu.Lock()
	q := t.historyQuery
	t.mu.Unlock()
	t.reloadHistory(q)
}

// reloadHistory restarts the walk for query. The first page replaces the
// rows; a different query clears them first, so the face never shows
// stale matches under the search field.
func (t *workspaceTab) reloadHistory(query string) {
	if t.closed.Load() {
		return
	}
	t.mu.Lock()
	b := t.backend
	if b == nil {
		t.mu.Unlock()
		return
	}
	changed := query != t.historyQuery
	wasLoaded := t.historyLoaded
	t.historyQuery = query
	t.historySkip = 0
	t.historyBusy = true
	t.historyFailed, t.historyEnd = false, false
	t.historyGen++
	gen := t.historyGen
	if changed {
		t.graphData = graphData{}
		t.historyLoaded = false
		t.historyRefs = nil
	}
	t.mu.Unlock()
	cleared := changed || !wasLoaded
	t.publishHistory()
	if cleared {
		t.invalidate()
	}

	// Ref chips and (for a search) the tip are independent of the page;
	// ask for all three at once so a search waits for one walk, not three.
	var wg sync.WaitGroup
	var refs map[string][]git.Ref
	var refErr error
	wg.Go(func() {
		ctx, cancel := t.readCtx()
		defer cancel()
		refs, refErr = b.RefDecorations(ctx)
	})
	var tipRows []git.CommitRow
	var tipErr error
	if query != "" {
		wg.Go(func() {
			ctx, cancel := t.readCtx()
			defer cancel()
			tipRows, tipErr = b.Commits(ctx, git.CommitQuery{Limit: 1})
		})
	}
	ctx, cancel := t.readCtx()
	rows, err := b.Commits(ctx, git.CommitQuery{Limit: historyPageSize, Text: query})
	cancel()
	wg.Wait()
	if err != nil {
		t.mu.Lock()
		stale := t.historyGen != gen
		if !stale {
			t.historyLoaded, t.historyFailed, t.historyBusy = true, true, false
		}
		t.mu.Unlock()
		if !stale {
			t.repoErr("history", err)
			t.invalidate()
		}
		return
	}
	if t.closed.Load() {
		return
	}
	t.mu.Lock()
	if t.historyGen != gen {
		t.mu.Unlock()
		return // a reset owns the state now
	}
	if refErr == nil {
		t.historyRefs = refs
	}
	for i := range rows {
		rows[i].Refs = t.historyRefs[rows[i].Hash]
	}
	if query == "" {
		// The unfiltered page already starts at HEAD's commit.
		tipRows, tipErr = rows, nil
	}
	if tipErr == nil {
		t.tipOK = len(tipRows) > 0
		if t.tipOK {
			t.tip = tipRows[0]
		}
	}
	t.graphData = graphData{g: layoutGraph(rows), c: rows}
	t.historySkip = len(rows)
	t.historyLoaded, t.historyFailed, t.historyBusy = true, false, false
	t.historyEnd = len(rows) < historyPageSize
	t.mu.Unlock()
	// The status loader refreshes the branch on the same refresh tail;
	// asking again here would read it twice for one HEAD move.
	t.publishHistory()
	if cleared {
		t.invalidate() // the empty face gives way to the list
	}
}

// loadHistoryPage appends the next page of the current aim.
func (t *workspaceTab) loadHistoryPage() {
	if t.closed.Load() {
		return
	}
	t.mu.Lock()
	b := t.backend
	if b == nil || t.historyBusy || t.historyEnd || !t.historyLoaded {
		t.mu.Unlock()
		return
	}
	q, skip, gen := t.historyQuery, t.historySkip, t.historyGen
	t.historyBusy = true
	t.mu.Unlock()
	t.publishHistory()

	ctx, cancel := t.readCtx()
	rows, err := b.Commits(ctx, git.CommitQuery{Limit: historyPageSize, Skip: skip, Text: q})
	cancel()
	t.mu.Lock()
	if t.historyGen != gen {
		t.mu.Unlock()
		return // a reset owns the busy bit now
	}
	t.historyBusy = false
	if err != nil {
		t.mu.Unlock()
		t.repoErr("history", err)
		t.invalidate()
		return
	}
	for i := range rows {
		rows[i].Refs = t.historyRefs[rows[i].Hash]
	}
	all := append(t.graphData.c, rows...)
	t.graphData = graphData{g: layoutGraph(all), c: all}
	t.historySkip = len(all)
	t.historyEnd = len(rows) < historyPageSize
	t.mu.Unlock()
	t.publishHistory()
}

// historyPageNow reads the paging ledger for the list footer.
func (t *workspaceTab) historyPageNow() (busy, end bool) {
	if t == nil {
		return false, false
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.historyBusy, t.historyEnd
}

// tipRow reads HEAD's commit, whatever the filter shows.
func (t *workspaceTab) tipRow() (git.CommitRow, bool) {
	if t == nil {
		return git.CommitRow{}, false
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.tip, t.tipOK
}

// graphRow is one commit's lane layout.
type graphRow struct {
	lane        int
	lanes       int
	topHashes   []string
	afterHashes []string
	links       []int
	dead        []int
	hasDot      bool
}

// graphData keeps the layout and its commits one consistent pair.
type graphData struct {
	g []graphRow
	c []git.CommitRow
}

// graphItem pairs one commit with its lane layout, as the Graph list's
// published rows.
type graphItem struct {
	cm git.CommitRow
	gr graphRow
}

// laneWalk is one graph layout's live lane table.
type laneWalk struct {
	active []string
	free   []int
}

// idx finds the lane a hash occupies, or -1.
func (w *laneWalk) idx(h string) int {
	for i, a := range w.active {
		if a == h {
			return i
		}
	}
	return -1
}

// claim allocates the leftmost free slot, else appends.
func (w *laneWalk) claim(h string) int {
	if n := len(w.free); n > 0 {
		l := w.free[0]
		w.free = w.free[1:]
		w.active[l] = h
		return l
	}
	w.active = append(w.active, h)
	return len(w.active) - 1
}

// release returns dead lanes to the free list in ascending order so
// claims pack left.
func (w *laneWalk) release(dead []int) {
	for _, l := range dead {
		k, _ := slices.BinarySearch(w.free, l)
		w.free = slices.Insert(w.free, k, l)
	}
}

// layoutGraph assigns each commit a gitk-style lane, recycling dead slots.
func layoutGraph(rows []git.CommitRow) []graphRow {
	g := make([]graphRow, len(rows))
	w := &laneWalk{}
	for i, cm := range rows {
		lane := w.idx(cm.Hash)
		fresh := lane < 0
		if fresh {
			// A fresh hash starts its line at this dot.
			lane = w.claim(cm.Hash)
		}
		top := append([]string(nil), w.active...)
		if fresh {
			top[lane] = "" // nothing runs above this dot
		}
		var dead []int
		// A diamond converges at this dot; the extra lane dies too.
		for j, h := range w.active {
			if j != lane && h == cm.Hash {
				w.active[j] = ""
				dead = append(dead, j)
			}
		}
		links := w.parentLinks(cm, lane, &dead)
		w.release(dead)
		g[i] = graphRow{
			lane:        lane,
			topHashes:   top,
			afterHashes: append([]string(nil), w.active...),
			links:       links,
			dead:        dead,
			hasDot:      true,
		}
	}
	// The width bills only alive lanes, never the array length.
	width := graphWidth(g)
	for i := range g {
		g[i].lanes = width
	}
	return g
}

// parentLinks routes the commit's parents: the first continues the lane
// (a merge into a shown tip reuses its lane instead), and the rest claim
// or join existing lanes. Lanes that die join dead.
func (w *laneWalk) parentLinks(cm git.CommitRow, lane int, dead *[]int) []int {
	var links []int
	switch {
	case len(cm.Parents) == 0:
		*dead = append(*dead, lane)
		w.active[lane] = ""
	case w.idx(cm.Parents[0]) >= 0:
		// Merge into a tip already shown.
		links = append(links, w.idx(cm.Parents[0]))
		*dead = append(*dead, lane)
		w.active[lane] = ""
		links = w.extraParents(cm.Parents[1:], links)
	default:
		w.active[lane] = cm.Parents[0]
		links = append(links, lane)
		links = w.extraParents(cm.Parents[1:], links)
	}
	return links
}

// extraParents joins or claims the parents past the first.
func (w *laneWalk) extraParents(parents []string, links []int) []int {
	for _, p := range parents {
		if pos := w.idx(p); pos >= 0 {
			links = append(links, pos)
			continue
		}
		links = append(links, w.claim(p))
	}
	return links
}

// graphWidth counts the lanes any row's top or after slice keeps alive.
func graphWidth(g []graphRow) int {
	width := 0
	for i := range g {
		m := g[i].lane + 1
		for l, h := range g[i].topHashes {
			if h != "" && l+1 > m {
				m = l + 1
			}
		}
		for l, h := range g[i].afterHashes {
			if h != "" && l+1 > m {
				m = l + 1
			}
		}
		if m > width {
			width = m
		}
	}
	return width
}

// commitsSnapshot hands the pane the landed rows.
func (t *workspaceTab) commitsSnapshot() []git.CommitRow {
	if t == nil {
		return nil
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.graphData.c
}

// graphSnapshot hands the Graph face its rows and their lane layout in
// one look, so a page landing between two reads cannot pair them wrong.
func (t *workspaceTab) graphSnapshot() (rows []git.CommitRow, g []graphRow) {
	if t == nil {
		return nil, nil
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.graphData.c, t.graphData.g
}

// historyStates tells an empty graph from a loading one.
func (t *workspaceTab) historyStates() (loaded, has bool) {
	if t == nil {
		return false, false
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.historyLoaded, len(t.graphData.c) > 0
}

// historyFailedNow reports a failed history walk with no newer answer.
func (t *workspaceTab) historyFailedNow() bool {
	if t == nil {
		return false
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.historyFailed
}
