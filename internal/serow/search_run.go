package serow

// search_run.go runs the ripgrep scan, the replace plan and its landing.

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/egoist/mygo/ui"

	"github.com/antgroup/hugescm/internal/serow/git"
	"github.com/antgroup/hugescm/internal/serow/i18n"
	rgsearch "github.com/antgroup/hugescm/internal/serow/search"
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
	if a.search.src != nil {
		return a.search.src
	}
	return rgSearchSource{}
}

// searchJob is one scan's inputs. The async value keys on it: a new key
// cancels the scan in flight and drops an older answer.
type searchJob struct {
	root, query, include, exclude string
	match                         rgsearch.MatchOptions
}

// searchResult is one scan's answer.
type searchResult struct {
	rows   []searchHit
	capped bool
}

// fetchSearch runs one scan off the UI thread, after the typing pause.
func fetchSearch(ctx context.Context, src searchSource, job searchJob) (searchResult, error) {
	query := strings.TrimSpace(job.query)
	if query == "" {
		return searchResult{}, nil
	}
	select {
	case <-time.After(searchDebounce):
	case <-ctx.Done():
		return searchResult{}, ctx.Err()
	}
	hits, capped, err := src.Search(ctx, job.root, query, searchOptions{
		max: searchScanCap, include: job.include, exclude: job.exclude, match: job.match,
	})
	if err != nil {
		return searchResult{}, err
	}
	return searchResult{rows: hits, capped: capped}, nil
}

// searchMatch reads the query grammar toggles: case, whole word, regex.
func (a *App) searchMatch() rgsearch.MatchOptions {
	return rgsearch.MatchOptions{
		CaseSensitive: a.search.matchCase,
		WholeWord:     a.search.wholeWord,
		Regex:         a.search.regex,
	}
}

// searchToggle opens or closes the search float.
func (a *App) searchToggle() {
	a.ensureSearchSignals()
	if a.search.open.Peek() {
		a.searchReset()
		a.wake()
		return
	}
	t := a.tab()
	if t == nil {
		a.toast("info", "Open a repository to search its files")
		return
	}
	zoomChanged := a.termOpen && a.termZoom
	if zoomChanged {
		a.termZoom = false // a zoomed terminal hides the tool row
	}
	// One modal at a time: the search shares the field's seat.
	if a.commandCenter.open.Peek() {
		a.ccReset()
	}
	if a.symbol.open.Peek() {
		a.symbolReset()
	}
	a.closePickers()

	a.search.query.Set("")
	a.search.replaceText.Set("")
	a.search.sel.Set(0)
	a.search.note, a.search.hint = "", ""
	a.search.fetchOn = false
	a.search.async = nil
	a.search.scroll = *ui.NewScrollState()
	a.search.revealed.Set(-1)
	a.search.chordText.Set(false)
	a.search.plan = nil
	a.search.planOpen.Set(false)
	if note, hint, ok := a.searchSourceFor().Ready(); !ok {
		a.search.note, a.search.hint = note, hint
	} else {
		a.search.fetchOn = true
		a.search.job.Set(searchJob{root: t.root})
		a.search.note = "Type to search the worktree"
	}
	a.search.open.Set(true)
	a.bumpSearch()
	if zoomChanged {
		a.invalidate()
	} else {
		a.wake()
	}
}

// searchReset closes the panel; the async scan goes with its mount. A
// replace already writing keeps going; its result still lands.
func (a *App) searchReset() {
	a.ensureSearchSignals()
	a.ensureDialogSignals()
	a.search.open.Set(false)
	a.search.query.Set("")
	a.search.replaceText.Set("")
	a.search.sel.Set(0)
	a.search.note, a.search.hint = "", ""
	a.search.fetchOn = false
	a.search.async = nil
	a.search.job.Set(searchJob{})
	a.search.scroll = *ui.NewScrollState()
	a.search.revealed.Set(-1)
	a.search.chordText.Set(false)
	a.search.plan = nil
	a.search.planOpen.Set(false)
	a.mu.Lock()
	a.search.planGen++
	a.search.planLanding = nil
	a.mu.Unlock()
	a.bumpSearch()
}

// searchRun aims the async scan at a query. The value debounces, cancels
// the older scan and drops its answer.
func (a *App) searchRun(t *workspaceTab, query string) {
	query = strings.TrimSpace(query)
	root := ""
	if t != nil {
		root = t.root
	}
	if query == "" {
		a.search.note, a.search.hint = "Type to search the worktree", ""
	} else {
		a.search.note, a.search.hint = "", ""
	}
	a.search.fetchOn = true
	a.search.job.Set(searchJob{
		root: root, query: query,
		include: a.search.include.Peek(), exclude: a.search.exclude.Peek(),
		match: a.searchMatch(),
	})
	a.bumpSearch()
	a.wake()
}

// searchPlanStart counts the replace's matches afresh, then asks for
// confirmation. It refuses a cap it cannot count past.
func (a *App) searchPlanStart(t *workspaceTab) {
	if !a.search.open.Peek() || a.search.replacing || t == nil {
		return
	}
	query := strings.TrimSpace(a.search.query.Peek())
	if query == "" {
		return
	}
	a.rememberSearch(query)
	root := t.root
	replacement := a.search.replaceText.Peek()
	base := context.Background()
	if t.ctx != nil {
		base = t.ctx
	}
	ctx, cancel := context.WithCancel(base)
	a.mu.Lock()
	a.search.planGen++
	gen := a.search.planGen
	a.search.planLanding = nil
	a.mu.Unlock()
	src := a.searchSourceFor()
	match := a.searchMatch()
	opts := searchOptions{max: searchReplaceCap, include: a.search.include.Peek(), exclude: a.search.exclude.Peek(), match: match}
	a.search.note, a.search.hint = "Counting matches…", ""
	a.bumpSearch()
	a.wake()
	go func() {
		defer cancel()
		hits, capped, err := src.Search(ctx, root, query, opts)
		if ctx.Err() != nil && errors.Is(ctx.Err(), context.Canceled) {
			return
		}
		a.mu.Lock()
		if a.search.planGen == gen {
			a.search.planLanding = &searchPlanLanding{
				gen: gen, capped: capped, err: err,
				plan: &searchPlan{query: query, replacement: replacement, match: match, hits: hits},
			}
		}
		a.mu.Unlock()
		a.wake()
	}()
}

// searchPlanTick opens the replace confirmation once the count landed.
func (a *App) searchPlanTick() {
	a.mu.Lock()
	land := a.search.planLanding
	a.search.planLanding = nil
	gen := a.search.planGen
	a.mu.Unlock()
	if land == nil || !a.search.open.Peek() || land.gen != gen {
		return
	}
	note := func(msg string) {
		a.search.note = msg
		a.bumpSearch()
		a.wake()
	}
	switch {
	case land.err != nil:
		note("Search failed: " + land.err.Error())
		return
	case land.capped:
		note(i18n.Sprintf("More than %d matches; narrow the query before replacing", searchReplaceCap))
		return
	case land.plan == nil || len(land.plan.hits) == 0:
		note("No matches to replace")
		return
	}
	if path, dirty := a.searchDirtyTarget(a.tab(), land.plan.hits); dirty {
		note(i18n.Sprintf("Save or close %s before replacing", path))
		return
	}
	a.search.plan = land.plan
	a.search.planOpen.Set(true)
	a.search.note = ""
	a.bumpSearch()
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
	plan := a.search.plan
	a.search.plan = nil
	a.search.planOpen.Set(false)
	if plan == nil || t == nil || a.search.replacing {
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
	a.search.replaceGen++
	gen := a.search.replaceGen
	a.search.replaceRes = nil
	a.mu.Unlock()
	a.search.replacing = true
	a.search.note, a.search.hint = "Replacing…", ""
	a.bumpSearch()
	a.wake()
	root := t.root
	go func() {
		res := t.searchReplaceFiles(b, repl, paths, open)
		res.gen, res.root = gen, root
		a.mu.Lock()
		if a.search.replaceGen == gen {
			a.search.replaceRes = res
		}
		a.mu.Unlock()
		a.wake()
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
		blob, err := b.ReadRawAt(ctx, "", path, searchReplaceMaxBytes)
		if err != nil {
			res.err = fmt.Errorf("%s: %w", path, err)
			return res
		}
		if blob.Missing {
			res.failedPath, res.err = path, fmt.Errorf("%s is no longer on disk", path)
			return res
		}
		if blob.Truncated {
			res.failedPath, res.err = path, fmt.Errorf("%s is too large to replace", path)
			return res
		}
		next, n := repl.Replace(blob.Content)
		if n == 0 {
			continue
		}
		if err := b.WriteFileChecked(ctx, path, next, git.Stamp(blob.Content)); err != nil {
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
	for _, old := range a.search.history {
		if old == query || len(out) >= searchHistoryMax {
			continue
		}
		out = append(out, old)
	}
	a.search.history = out
}

// searchReplaceOne rewrites the first match on one result's line. The
// write re-reads the file and refuses if the match moved.
func (a *App) searchReplaceOne(t *workspaceTab, h searchHit) {
	if t == nil || a.search.replacing || !a.search.open.Peek() {
		return
	}
	query := strings.TrimSpace(a.search.query.Peek())
	if query == "" {
		return
	}
	if path, dirty := a.searchDirtyTarget(t, []searchHit{h}); dirty {
		a.search.note = i18n.Sprintf("Save or close %s before replacing", path)
		a.bumpSearch()
		a.wake()
		return
	}
	repl, err := rgsearch.NewReplacer(query, a.search.replaceText.Peek(), a.searchMatch())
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
	a.search.replaceGen++
	gen := a.search.replaceGen
	a.search.replaceRes = nil
	a.mu.Unlock()
	a.search.replacing = true
	a.search.note, a.search.hint = "Replacing…", ""
	a.bumpSearch()
	a.wake()
	root := t.root
	go func() {
		ctx, cancel := t.writeCtx()
		defer cancel()
		res := &searchReplaceResult{gen: gen, root: root, path: h.Path, single: true, contents: map[string]string{}}
		blob, rerr := b.ReadRawAt(ctx, "", h.Path, searchReplaceMaxBytes)
		switch {
		case rerr != nil:
			res.failedPath, res.err = h.Path, fmt.Errorf("%s: %w", h.Path, rerr)
		case blob.Missing:
			res.failedPath, res.err = h.Path, fmt.Errorf("%s is no longer on disk", h.Path)
		case blob.Truncated:
			res.failedPath, res.err = h.Path, fmt.Errorf("%s is too large to replace", h.Path)
		default:
			at := lineStartOffset(blob.Content, h.Line) + h.Col
			next, n, ok := repl.ReplaceAt(blob.Content, at)
			switch {
			case !ok:
				res.failedPath, res.err = h.Path, fmt.Errorf("%s changed since the search; search again", h.Path)
			case n == 0:
				// nothing to write
			default:
				if werr := b.WriteFileChecked(ctx, h.Path, next, git.Stamp(blob.Content)); werr != nil {
					res.failedPath, res.err = h.Path, werr
				} else {
					res.matches, res.files = 1, 1
					res.contents[h.Path] = string(next)
				}
			}
		}
		a.mu.Lock()
		if a.search.replaceGen == gen {
			a.search.replaceRes = res
		}
		a.mu.Unlock()
		a.wake()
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
	res := a.search.replaceRes
	a.search.replaceRes = nil
	gen := a.search.replaceGen
	a.mu.Unlock()
	if res == nil || res.gen != gen {
		return
	}
	a.search.replacing = false
	t := a.tab()
	if t != nil && t.root == res.root && !t.closed.Load() {
		applyReplacedText(t, res)
		go t.refreshAll()
	}
	a.announceReplace(res)
	if a.search.open.Peek() && strings.TrimSpace(a.search.query.Peek()) != "" && t != nil {
		a.searchRun(t, a.search.query.Peek())
	}
}

// applyReplacedText feeds the new disk text to the open clean editors so
// a visible face shows what the replace wrote.
func applyReplacedText(t *workspaceTab, res *searchReplaceResult) {
	t.mu.Lock()
	defer t.mu.Unlock()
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
}

// announceReplace says what the counted replace did, naming the file
// that stopped it.
func (a *App) announceReplace(res *searchReplaceResult) {
	switch {
	case res.err != nil && res.failedPath != "" && res.single:
		a.toastDesc("error", "Replace stopped", res.err.Error())
	case res.err != nil && res.failedPath != "":
		a.toastDesc("error",
			fmt.Sprintf("Replaced %d %s", res.matches, pluralWord(res.matches, "match", "matches")),
			fmt.Sprintf("%s changed on disk; the remaining files were left alone", res.failedPath))
	case res.err != nil:
		a.toastDesc("error", "Replace stopped", res.err.Error())
	case res.single && res.matches == 1:
		a.toast("success", i18n.Sprintf("Replaced 1 match in %s", res.path))
	case res.matches == 0:
		a.toast("info", "Nothing was replaced")
	default:
		a.toast("success", i18n.Sprintf("Replaced %d %s in %d %s",
			res.matches, pluralWord(res.matches, "match", "matches"),
			res.files, pluralWord(res.files, "file", "files")))
	}
}

// searchPick closes the panel and jumps to the match.
func (a *App) searchPick(t *workspaceTab, h searchHit) {
	a.rememberSearch(a.search.query.Peek())
	a.searchReset()
	a.jumpToEntry(t, symbolEntry{Path: h.Path, Line: h.Line, Col: h.Col})
}

// searchVisibleRows returns the rows the panel draws, under the display
// cap.
// searchResultNow reads the async answer. Inside a binding this
// subscribes; before the first answer the binding holds and the Loading
// boundary shows its fallback.
func (a *App) searchResultNow() searchResult {
	if a.search.async == nil {
		return searchResult{}
	}
	return a.search.async.Get()
}

func (a *App) searchVisibleRows() ([]searchHit, bool) {
	rows := a.searchResultNow().rows
	if len(rows) > searchCap {
		return rows[:searchCap], true
	}
	return rows, false
}

func (a *App) searchOverflowNow() bool { return a.searchResultNow().capped }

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
		matches, pluralWord(matches, "match", "matches"),
		files, pluralWord(files, "file", "files"))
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
