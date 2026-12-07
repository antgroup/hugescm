package crane

// loaders_history.go holds HEAD's walk, its graph layout and their
// snapshots.

import (
	"sync"

	"slices"

	"github.com/antgroup/hugescm/internal/crane/git"
)

// historyPageSize is one page of the History list.
const historyPageSize = 200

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
	t.invalidate()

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
	t.invalidate()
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
	t.invalidate()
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

// layoutGraph assigns each commit a gitk-style lane, recycling dead slots.
func layoutGraph(rows []git.CommitRow) []graphRow {
	g := make([]graphRow, len(rows))
	var active []string
	var free []int
	idx := func(h string) int {
		for i, a := range active {
			if a == h {
				return i
			}
		}
		return -1
	}
	// claim allocates the leftmost free slot, else appends.
	claim := func(h string) int {
		if n := len(free); n > 0 {
			l := free[0]
			free = free[1:]
			active[l] = h
			return l
		}
		active = append(active, h)
		return len(active) - 1
	}
	for i, cm := range rows {
		lane := idx(cm.Hash)
		fresh := lane < 0
		if fresh {
			// A fresh hash starts its line at this dot.
			lane = claim(cm.Hash)
		}
		top := append([]string(nil), active...)
		if fresh {
			top[lane] = "" // nothing runs above this dot
		}
		var links []int
		var dead []int
		// A diamond converges at this dot; the extra lane dies too.
		for i, h := range active {
			if i != lane && h == cm.Hash {
				active[i] = ""
				dead = append(dead, i)
			}
		}
		switch {
		case len(cm.Parents) == 0:
			dead = append(dead, lane)
			active[lane] = ""
		case idx(cm.Parents[0]) >= 0:
			// Merge into a tip already shown.
			links = append(links, idx(cm.Parents[0]))
			dead = append(dead, lane)
			active[lane] = ""
			for _, p := range cm.Parents[1:] {
				if pos := idx(p); pos >= 0 {
					links = append(links, pos)
					continue
				}
				links = append(links, claim(p))
			}
		default:
			active[lane] = cm.Parents[0]
			links = append(links, lane)
			for _, p := range cm.Parents[1:] {
				if pos := idx(p); pos >= 0 {
					links = append(links, pos)
					continue
				}
				links = append(links, claim(p))
			}
		}
		for li := 0; li < len(dead); li++ {
			// Keep the free list ascending so claims pack left.
			k, _ := slices.BinarySearch(free, dead[li])
			free = slices.Insert(free, k, dead[li])
		}
		g[i] = graphRow{
			lane:        lane,
			topHashes:   top,
			afterHashes: append([]string(nil), active...),
			links:       links,
			dead:        dead,
			hasDot:      true,
		}
	}
	// The width bills only alive lanes, never the array length.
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
	for i := range g {
		g[i].lanes = width
	}
	return g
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
