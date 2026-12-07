package crane

// search_run.go runs the ripgrep scan, the replace plan and its landing.

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/egoist/mygo/ui"

	"github.com/antgroup/hugescm/internal/crane/git"
	"github.com/antgroup/hugescm/internal/crane/i18n"
	rgsearch "github.com/antgroup/hugescm/internal/crane/search"
)

func (rgSearchSource) Ready() (string, string, bool) { return rgsearch.Ready() }

func (rgSearchSource) Search(ctx context.Context, root, query string, opt searchOptions) ([]searchHit, bool, error) {
	hits, capped, err := rgsearch.SearchWith(ctx, root, query, rgsearch.Options{
		Max: opt.max, Include: opt.include, Exclude: opt.exclude, Match: opt.match,
	})
	if err != nil {
		return nil, capped, err
	}
	out := make([]searchHit, len(hits))
	for i, h := range hits {
		spans := make([]searchSpan, len(h.Submatches))
		for j, s := range h.Submatches {
			spans[j] = searchSpan{Start: s.Start, End: s.End}
		}
		out[i] = searchHit{Path: h.Path, Line: h.Line, Col: h.Col, Text: h.Text, Spans: spans}
	}
	return out, capped, nil
}

func (a *App) searchSourceFor() searchSource {
	if a.searchSrc != nil {
		return a.searchSrc
	}
	return rgSearchSource{}
}

// searchMatch reads the query grammar toggles: case, whole word, regex.
func (a *App) searchMatch() rgsearch.MatchOptions {
	return rgsearch.MatchOptions{
		CaseSensitive: a.searchMatchCase,
		WholeWord:     a.searchWholeWord,
		Regex:         a.searchRegex,
	}
}

// searchToggle opens or closes the search float.
func (a *App) searchToggle() {
	if a.searchOpen {
		a.searchReset()
		a.invalidate()
		return
	}
	t := a.tab()
	if t == nil {
		a.toast("info", "Open a repository to search its files")
		return
	}
	if a.termOpen && a.termZoom {
		a.termZoom = false // a zoomed terminal hides the tool row
	}
	// One modal at a time: the search shares the field's seat.
	if a.ccOpen {
		a.ccReset()
	}
	if a.symbolOpen {
		a.symbolReset()
	}
	a.branchPickerOpen, a.recentsOpen = false, false

	a.searchOpen = true
	a.searchQuery, a.searchReplaceText, a.searchSel = "", "", 0
	a.searchRows, a.searchNote, a.searchHint, a.searchCapped = nil, "", "", false
	a.searchLoading = false
	a.searchSc = ui.ScrollState{}
	a.searchRevealed = -1
	a.searchChordText = false
	a.searchPlanOpen, a.searchPlanPtr = false, nil
	if note, hint, ok := a.searchSourceFor().Ready(); !ok {
		a.searchNote, a.searchHint = note, hint
	} else {
		a.searchNote = "Type to search the worktree"
	}
	a.invalidate()
}

// searchReset closes the panel and invalidates in-flight answers. A
// replace already writing keeps going; its result still lands.
func (a *App) searchReset() {
	if a.searchCancel != nil {
		a.searchCancel()
		a.searchCancel = nil
	}
	a.searchOpen = false
	a.searchQuery, a.searchReplaceText, a.searchSel = "", "", 0
	a.searchRows, a.searchNote, a.searchHint, a.searchCapped = nil, "", "", false
	a.searchLoading = false
	a.searchSc = ui.ScrollState{}
	a.searchRevealed = -1
	a.searchChordText = false
	a.searchPlanOpen, a.searchPlanPtr = false, nil
	a.mu.Lock()
	a.searchGen++
	a.searchLanding = nil
	a.searchPlanGen++
	a.searchPlanLanding = nil
	a.mu.Unlock()
}

// searchRun runs a debounced search; a newer query cancels the old one,
// and its landing is dropped by its generation.
func (a *App) searchRun(t *workspaceTab, query string) {
	if a.searchCancel != nil {
		a.searchCancel()
		a.searchCancel = nil
	}
	query = strings.TrimSpace(query)
	a.mu.Lock()
	a.searchGen++
	gen := a.searchGen
	a.searchLanding = nil
	a.mu.Unlock()
	if query == "" {
		a.searchRows, a.searchCapped = nil, false
		a.searchLoading = false
		a.searchNote, a.searchHint = "Type to search the worktree", ""
		return
	}
	base := context.Background()
	root := ""
	if t != nil {
		root = t.root
		if t.ctx != nil {
			base = t.ctx
		}
	}
	ctx, cancel := context.WithCancel(base)
	a.searchCancel = cancel
	a.searchRows, a.searchCapped = nil, false
	a.searchLoading = true
	a.searchNote, a.searchHint = "", ""
	src := a.searchSourceFor()
	opts := searchOptions{max: searchScanCap, include: a.searchInclude, exclude: a.searchExclude, match: a.searchMatch()}
	a.invalidate()
	go func() {
		defer cancel()
		// Typing settles before the scan starts; a newer query cancels
		// this goroutine in the pause rather than after a scan.
		select {
		case <-time.After(searchDebounce):
		case <-ctx.Done():
			return
		}
		hits, capped, err := src.Search(ctx, root, query, opts)
		if ctx.Err() != nil && errors.Is(ctx.Err(), context.Canceled) {
			return
		}
		a.mu.Lock()
		if a.searchGen == gen {
			a.searchLanding = &searchLanding{gen: gen, query: query, hits: hits, capped: capped, err: err}
		}
		a.mu.Unlock()
		a.invalidate()
	}()
}

// searchTick applies a landed search.
func (a *App) searchTick() {
	a.mu.Lock()
	land := a.searchLanding
	a.searchLanding = nil
	gen := a.searchGen
	a.mu.Unlock()
	if land == nil || !a.searchOpen || land.gen != gen ||
		land.query != strings.TrimSpace(a.searchQuery) {
		return
	}
	a.searchLoading = false
	if land.err != nil {
		a.searchRows = nil
		if errors.Is(land.err, rgsearch.ErrNotInstalled) {
			a.searchNote, a.searchHint, _ = a.searchSourceFor().Ready()
		} else {
			a.searchNote, a.searchHint = "Search failed: "+land.err.Error(), ""
		}
		return
	}
	a.searchRows = land.hits
	a.searchCapped = land.capped
	a.searchNote, a.searchHint = "", ""
	if a.searchSel >= len(land.hits) {
		a.searchSel = max(0, len(land.hits)-1)
	}
	a.searchRevealed = -1
}

// searchPlanStart counts the replace's matches afresh, then asks for
// confirmation. It refuses a cap it cannot count past.
func (a *App) searchPlanStart(t *workspaceTab) {
	if !a.searchOpen || a.searchReplacing || t == nil {
		return
	}
	query := strings.TrimSpace(a.searchQuery)
	if query == "" {
		return
	}
	a.rememberSearch(query)
	root := t.root
	replacement := a.searchReplaceText
	base := context.Background()
	if t.ctx != nil {
		base = t.ctx
	}
	ctx, cancel := context.WithCancel(base)
	a.mu.Lock()
	a.searchPlanGen++
	gen := a.searchPlanGen
	a.searchPlanLanding = nil
	a.mu.Unlock()
	src := a.searchSourceFor()
	match := a.searchMatch()
	opts := searchOptions{max: searchReplaceCap, include: a.searchInclude, exclude: a.searchExclude, match: match}
	a.searchNote, a.searchHint = "Counting matches…", ""
	a.invalidate()
	go func() {
		defer cancel()
		hits, capped, err := src.Search(ctx, root, query, opts)
		if ctx.Err() != nil && errors.Is(ctx.Err(), context.Canceled) {
			return
		}
		a.mu.Lock()
		if a.searchPlanGen == gen {
			a.searchPlanLanding = &searchPlanLanding{
				gen: gen, capped: capped, err: err,
				plan: &searchPlan{query: query, replacement: replacement, match: match, hits: hits},
			}
		}
		a.mu.Unlock()
		a.invalidate()
	}()
}

// searchPlanTick opens the replace confirmation once the count landed.
func (a *App) searchPlanTick() {
	a.mu.Lock()
	land := a.searchPlanLanding
	a.searchPlanLanding = nil
	gen := a.searchPlanGen
	a.mu.Unlock()
	if land == nil || !a.searchOpen || land.gen != gen {
		return
	}
	switch {
	case land.err != nil:
		a.searchNote = "Search failed: " + land.err.Error()
		return
	case land.capped:
		a.searchNote = i18n.Sprintf("More than %d matches; narrow the query before replacing", searchReplaceCap)
		return
	case land.plan == nil || len(land.plan.hits) == 0:
		a.searchNote = "No matches to replace"
		return
	}
	if path, dirty := a.searchDirtyTarget(a.tab(), land.plan.hits); dirty {
		a.searchNote = i18n.Sprintf("Save or close %s before replacing", path)
		return
	}
	a.searchPlanPtr = land.plan
	a.searchPlanOpen = true
	a.searchNote = ""
	a.invalidate()
}

// searchDirtyTarget names the first plan target whose buffer holds
// unsaved edits — a replace must not race an editor.
func (a *App) searchDirtyTarget(t *workspaceTab, hits []searchHit) (string, bool) {
	if t == nil {
		return "", false
	}
	paths := make(map[string]bool, len(hits))
	for _, h := range hits {
		paths[h.Path] = true
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	for i := range t.openFiles {
		ft := &t.openFiles[i]
		if ft.path == "" || !paths[ft.path] {
			continue
		}
		if ft.pendingDraft != nil || ft.dirty() {
			return ft.path, true
		}
	}
	if t.readerEditor != nil && !t.readerEditor.ReadOnly && paths[t.selPath] &&
		t.readerEditor.Buffer.Version() != t.readerSavedAt() {
		return t.selPath, true
	}
	return "", false
}

// searchReplaceStart rewrites every planned file off the frame; the
// frame then reloads the open clean editors and refreshes the status.
func (a *App) searchReplaceStart(t *workspaceTab) {
	plan := a.searchPlanPtr
	a.searchPlanOpen, a.searchPlanPtr = false, nil
	if plan == nil || t == nil || a.searchReplacing {
		return
	}
	paths := searchPlanPaths(plan.hits)
	if len(paths) == 0 {
		return
	}
	repl, err := rgsearch.NewReplacer(plan.query, plan.replacement, plan.match)
	if err != nil {
		a.setErr("replace: %v", err)
		return
	}
	t.mu.Lock()
	b := t.backend
	open := map[string]bool{}
	for i := range t.openFiles {
		ft := &t.openFiles[i]
		if ft.path != "" && ft.ed != nil && !ft.ed.ReadOnly {
			open[ft.path] = true
		}
	}
	t.mu.Unlock()
	if b == nil {
		return
	}
	a.mu.Lock()
	a.searchReplaceGen++
	gen := a.searchReplaceGen
	a.searchReplaceRes = nil
	a.mu.Unlock()
	a.searchReplacing = true
	a.searchNote, a.searchHint = "Replacing…", ""
	a.invalidate()
	root := t.root
	go func() {
		res := t.searchReplaceFiles(b, repl, paths, open)
		res.gen, res.root = gen, root
		a.mu.Lock()
		if a.searchReplaceGen == gen {
			a.searchReplaceRes = res
		}
		a.mu.Unlock()
		a.invalidate()
	}()
}

// searchReplaceFiles rewrites the planned paths one by one, stamping
// each write so a file that moved underneath is left alone.
func (t *workspaceTab) searchReplaceFiles(b git.RepoBackend, repl *rgsearch.Replacer, paths []string, open map[string]bool) *searchReplaceResult {
	ctx, cancel := t.writeCtx()
	defer cancel()
	res := &searchReplaceResult{contents: map[string]string{}}
	for _, path := range paths {
		if t.closed.Load() {
			res.err = context.Canceled
			return res
		}
		content, missing, truncated, _, err := b.ReadRawAt(ctx, "", path, searchReplaceMaxBytes)
		if err != nil {
			res.err = fmt.Errorf("%s: %w", path, err)
			return res
		}
		if missing {
			res.failedPath, res.err = path, fmt.Errorf("%s is no longer on disk", path)
			return res
		}
		if truncated {
			res.failedPath, res.err = path, fmt.Errorf("%s is too large to replace", path)
			return res
		}
		next, n := repl.Replace(content)
		if n == 0 {
			continue
		}
		if err := b.WriteFileChecked(ctx, path, next, git.Stamp(content)); err != nil {
			res.failedPath, res.err = path, err
			return res
		}
		res.matches += n
		res.files++
		if open[path] {
			res.contents[path] = string(next)
		}
	}
	return res
}

// rememberSearch records a query the user acted on, newest first.
func (a *App) rememberSearch(query string) {
	query = strings.TrimSpace(query)
	if query == "" {
		return
	}
	out := []string{query}
	for _, old := range a.searchHistory {
		if old == query || len(out) >= searchHistoryMax {
			continue
		}
		out = append(out, old)
	}
	a.searchHistory = out
}

// searchReplaceOne rewrites the first match on one result's line. The
// write re-reads the file and refuses if the match moved.
func (a *App) searchReplaceOne(t *workspaceTab, h searchHit) {
	if t == nil || a.searchReplacing || !a.searchOpen {
		return
	}
	query := strings.TrimSpace(a.searchQuery)
	if query == "" {
		return
	}
	if path, dirty := a.searchDirtyTarget(t, []searchHit{h}); dirty {
		a.searchNote = i18n.Sprintf("Save or close %s before replacing", path)
		a.invalidate()
		return
	}
	repl, err := rgsearch.NewReplacer(query, a.searchReplaceText, a.searchMatch())
	if err != nil {
		a.setErr("replace: %v", err)
		return
	}
	t.mu.Lock()
	b := t.backend
	t.mu.Unlock()
	if b == nil {
		return
	}
	a.rememberSearch(query)
	a.mu.Lock()
	a.searchReplaceGen++
	gen := a.searchReplaceGen
	a.searchReplaceRes = nil
	a.mu.Unlock()
	a.searchReplacing = true
	a.searchNote, a.searchHint = "Replacing…", ""
	a.invalidate()
	root := t.root
	go func() {
		ctx, cancel := t.writeCtx()
		defer cancel()
		res := &searchReplaceResult{gen: gen, root: root, path: h.Path, single: true, contents: map[string]string{}}
		content, missing, truncated, _, rerr := b.ReadRawAt(ctx, "", h.Path, searchReplaceMaxBytes)
		switch {
		case rerr != nil:
			res.failedPath, res.err = h.Path, fmt.Errorf("%s: %w", h.Path, rerr)
		case missing:
			res.failedPath, res.err = h.Path, fmt.Errorf("%s is no longer on disk", h.Path)
		case truncated:
			res.failedPath, res.err = h.Path, fmt.Errorf("%s is too large to replace", h.Path)
		default:
			at := lineStartOffset(content, h.Line) + h.Col
			next, n, ok := repl.ReplaceAt(content, at)
			switch {
			case !ok:
				res.failedPath, res.err = h.Path, fmt.Errorf("%s changed since the search; search again", h.Path)
			case n == 0:
				// nothing to write
			default:
				if werr := b.WriteFileChecked(ctx, h.Path, next, git.Stamp(content)); werr != nil {
					res.failedPath, res.err = h.Path, werr
				} else {
					res.matches, res.files = 1, 1
					res.contents[h.Path] = string(next)
				}
			}
		}
		a.mu.Lock()
		if a.searchReplaceGen == gen {
			a.searchReplaceRes = res
		}
		a.mu.Unlock()
		a.invalidate()
	}()
}

// lineStartOffset finds a zero-based line's first byte.
func lineStartOffset(content []byte, line int) int {
	off := 0
	for range line {
		i := bytes.IndexByte(content[off:], '\n')
		if i < 0 {
			return len(content)
		}
		off += i + 1
	}
	return off
}

// searchReplaceTick lands the writer's answer: reload the open clean
// editors, refresh the repository, say what happened and re-search.
func (a *App) searchReplaceTick() {
	a.mu.Lock()
	res := a.searchReplaceRes
	a.searchReplaceRes = nil
	gen := a.searchReplaceGen
	a.mu.Unlock()
	if res == nil || res.gen != gen {
		return
	}
	a.searchReplacing = false
	t := a.tab()
	if t != nil && t.root == res.root && !t.closed.Load() {
		// The edits are on disk; an open clean buffer shows the new text.
		t.mu.Lock()
		for path, text := range res.contents {
			for i := range t.openFiles {
				ft := &t.openFiles[i]
				if ft.path != path || ft.ed == nil || ft.ed.ReadOnly || ft.dirty() {
					continue
				}
				ft.ed.Buffer.Reset(text)
				ft.stampSaved(ft.ed.Buffer.Version())
				ft.base = git.Stamp([]byte(text))
				break
			}
		}
		t.mu.Unlock()
		go t.refreshAll()
	}
	switch {
	case res.err != nil && res.failedPath != "" && res.single:
		a.toastDesc("error", "Replace stopped", res.err.Error())
	case res.err != nil && res.failedPath != "":
		a.toastDesc("error",
			fmt.Sprintf("Replaced %d %s", res.matches, searchWord(res.matches, "match", "matches")),
			fmt.Sprintf("%s changed on disk; the remaining files were left alone", res.failedPath))
	case res.err != nil:
		a.toastDesc("error", "Replace stopped", res.err.Error())
	case res.single && res.matches == 1:
		a.toast("success", i18n.Sprintf("Replaced 1 match in %s", res.path))
	case res.matches == 0:
		a.toast("info", "Nothing was replaced")
	default:
		a.toast("success", i18n.Sprintf("Replaced %d %s in %d %s",
			res.matches, searchWord(res.matches, "match", "matches"),
			res.files, searchWord(res.files, "file", "files")))
	}
	if a.searchOpen && strings.TrimSpace(a.searchQuery) != "" && t != nil {
		a.searchRun(t, a.searchQuery)
	}
}

// searchPick closes the panel and jumps to the match.
func (a *App) searchPick(t *workspaceTab, h searchHit) {
	a.rememberSearch(a.searchQuery)
	a.searchReset()
	a.jumpToEntry(t, symbolEntry{Path: h.Path, Line: h.Line, Col: h.Col})
}

// searchVisibleRows returns the rows the panel draws, under the display
// cap.
func (a *App) searchVisibleRows() ([]searchHit, bool) {
	if len(a.searchRows) > searchCap {
		return a.searchRows[:searchCap], true
	}
	return a.searchRows, false
}

// searchPlanPaths returns the plan's target paths, sorted and unique.
func searchPlanPaths(hits []searchHit) []string {
	seen := make(map[string]bool, len(hits))
	out := make([]string, 0, len(hits))
	for _, h := range hits {
		if !seen[h.Path] {
			seen[h.Path] = true
			out = append(out, h.Path)
		}
	}
	return out
}

// searchSummary names a landed search's size: its occurrences, not the
// lines they sit on, and the files they touch.
func searchSummary(hits []searchHit) string {
	files := len(searchPlanPaths(hits))
	matches := searchPlanMatches(hits)
	return fmt.Sprintf("%d %s in %d %s",
		matches, searchWord(matches, "match", "matches"),
		files, searchWord(files, "file", "files"))
}

// searchWord picks the singular word for one.
func searchWord(n int, one, many string) string {
	if n == 1 {
		return i18n.T(one)
	}
	return i18n.T(many)
}

// searchPlanMatches counts the occurrences a plan replaces, not the
// lines they sit on.
func searchPlanMatches(hits []searchHit) int {
	n := 0
	for _, h := range hits {
		n += max(1, len(h.Spans))
	}
	return n
}
