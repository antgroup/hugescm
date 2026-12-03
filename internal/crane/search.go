package crane

// search.go implements full-text search and replace over the worktree,
// through ripgrep, in the tool row's floating seat. Search is the disk's
// text: unsaved editor buffers are not searched, and a replace refuses
// while a target file holds unsaved edits.

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/egoist/mygo/ui"

	"github.com/antgroup/hugescm/internal/crane/chrome"
	rgsearch "github.com/antgroup/hugescm/internal/crane/search"
	"github.com/antgroup/hugescm/internal/icons"
)

const (
	searchRowsVisible = ccRowsVisible
	searchCap         = 200 // display rows; the scan keeps more
	searchScanCap     = rgsearch.DefaultMaxHits
	// A replace re-runs the search with a wider cap, and refuses rather
	// than rewrite a slice it cannot count.
	searchReplaceCap = 5000
	searchDebounce   = 180 * time.Millisecond
	// A target file larger than this is searched but never rewritten.
	searchReplaceMaxBytes = 8 << 20
)

// searchSpan is a byte range of a match inside a hit's text.
type searchSpan struct{ Start, End int }

// searchHit is one matched line in editor coordinates.
type searchHit struct {
	Path  string
	Line  int // zero-based
	Col   int // byte column of the first match
	Text  string
	Spans []searchSpan
}

// searchSource is the search seam. Tests replace it; production runs
// ripgrep.
type searchSource interface {
	Ready() (note, hint string, ok bool)
	Search(ctx context.Context, root, query string, max int) ([]searchHit, bool, error)
}

type rgSearchSource struct{}

func (rgSearchSource) Ready() (string, string, bool) { return rgsearch.Ready() }

func (rgSearchSource) Search(ctx context.Context, root, query string, max int) ([]searchHit, bool, error) {
	hits, capped, err := rgsearch.Search(ctx, root, query, max)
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

// searchLanding is a background search's answer, drained on the frame.
type searchLanding struct {
	gen    uint64
	query  string
	hits   []searchHit
	capped bool
	err    error
}

// searchPlan is a counted replace waiting for its confirmation.
type searchPlan struct {
	query, replacement string
	hits               []searchHit
}

// searchPlanLanding is the counted replace's answer.
type searchPlanLanding struct {
	gen    uint64
	plan   *searchPlan
	capped bool
	err    error
}

// searchReplaceResult is the writer's answer: what it rewrote, and the
// new text for each target that had an open editor.
type searchReplaceResult struct {
	gen        uint64
	root       string
	matches    int
	files      int
	contents   map[string]string
	failedPath string
	err        error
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
		hits, capped, err := src.Search(ctx, root, query, searchScanCap)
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
	a.searchNote, a.searchHint = "Counting matches…", ""
	a.invalidate()
	go func() {
		defer cancel()
		hits, capped, err := src.Search(ctx, root, query, searchReplaceCap)
		if ctx.Err() != nil && errors.Is(ctx.Err(), context.Canceled) {
			return
		}
		a.mu.Lock()
		if a.searchPlanGen == gen {
			a.searchPlanLanding = &searchPlanLanding{
				gen: gen, capped: capped, err: err,
				plan: &searchPlan{query: query, replacement: replacement, hits: hits},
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
		a.searchNote = fmt.Sprintf("More than %d matches; narrow the query before replacing", searchReplaceCap)
		return
	case land.plan == nil || len(land.plan.hits) == 0:
		a.searchNote = "No matches to replace"
		return
	}
	if path, dirty := a.searchDirtyTarget(a.tab(), land.plan.hits); dirty {
		a.searchNote = fmt.Sprintf("Save or close %s before replacing", path)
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
	repl, err := rgsearch.NewReplacer(plan.query, plan.replacement)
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
func (t *workspaceTab) searchReplaceFiles(b repoBackend, repl *rgsearch.Replacer, paths []string, open map[string]bool) *searchReplaceResult {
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
		if err := b.WriteFileChecked(ctx, path, next, fileStamp(content)); err != nil {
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
				ft.base = fileStamp([]byte(text))
				break
			}
		}
		t.mu.Unlock()
		go t.refreshAll()
	}
	switch {
	case res.err != nil && res.failedPath != "":
		a.toastDesc("error",
			fmt.Sprintf("Replaced %d %s", res.matches, searchWord(res.matches, "match", "matches")),
			fmt.Sprintf("%s changed on disk; the remaining files were left alone", res.failedPath))
	case res.err != nil:
		a.toastDesc("error", "Replace stopped", res.err.Error())
	case res.matches == 0:
		a.toast("info", "Nothing was replaced")
	default:
		a.toast("success", fmt.Sprintf("Replaced %d %s in %d %s",
			res.matches, searchWord(res.matches, "match", "matches"),
			res.files, searchWord(res.files, "file", "files")))
	}
	if a.searchOpen && strings.TrimSpace(a.searchQuery) != "" && t != nil {
		a.searchRun(t, a.searchQuery)
	}
}

// searchReplaceDialog draws the counted replace's confirmation.
func (a *App) searchReplaceDialog(c *ui.Context) {
	if !a.searchConfirmOpen() {
		return
	}
	plan := a.searchPlanPtr
	if plan == nil {
		a.searchPlanOpen = false
		return
	}
	matches := searchPlanMatches(plan.hits)
	files := len(searchPlanPaths(plan.hits))
	msg := fmt.Sprintf("Replace %d %s in %d %s with %q? The worktree files are rewritten; the edits can be discarded from Changes.",
		matches, searchWord(matches, "match", "matches"), files, searchWord(files, "file", "files"), plan.replacement)
	if plan.replacement == "" {
		msg = fmt.Sprintf("Delete %d %s in %d %s? The worktree files are rewritten; the edits can be discarded from Changes.",
			matches, searchWord(matches, "match", "matches"), files, searchWord(files, "file", "files"))
	}
	switch ui.AlertDialogWith(c, &a.searchPlanOpen, "Replace all matches", msg,
		ui.AlertButton{Label: "Cancel"},
		ui.AlertButton{Label: "Replace", Destructive: true}) {
	case 1:
		a.searchReplaceStart(a.tab())
	case -1:
		// Still open; the next frame draws it again.
	default:
		// Cancel or Escape: the next press counts afresh.
		a.searchPlanPtr = nil
	}
}

// searchConfirmOpen reports a plan waiting for its dialog.
func (a *App) searchConfirmOpen() bool {
	return a.searchPlanOpen && a.searchPlanPtr != nil
}

// searchPick closes the panel and jumps to the match.
func (a *App) searchPick(t *workspaceTab, h searchHit) {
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

// searchPanel renders the workspace search float.
func (a *App) searchPanel(c *ui.Context, anchor ui.Element) {
	t := a.tab()
	tk := tokens(c.Theme().Dark)
	sz := sizes()
	rows, capped := a.searchVisibleRows()
	sel := a.searchSel
	if sel >= len(rows) {
		sel = len(rows) - 1
	}
	if sel < 0 {
		sel = 0
	}

	ui.DialogBase(c, &a.searchOpen, func(backdrop, panel ui.Element) {
		backdrop.Background(scrimInk)
		floatPlace(c, panel, anchor, false, 0)
		if panel.OverlayShortcut(ui.Cmd|ui.Shift, ui.KeyF) {
			a.searchReset()
			a.invalidate()
		}
		floatShell(c, tk, sz, "Workspace search").Width(floatPanelW).
			Margin(0, 0, 0, 0).Gap(sz.Small).Children(func() {
			_, in := floatSearch(c, tk, sz, &a.searchQuery, "Search across files")
			in.OnChange(func() {
				a.searchSel = 0
				a.searchRevealed = -1
				a.searchRun(t, a.searchQuery)
			})
			// Arrows and Enter arrive through the query input, the
			// shared float contract.
			n := len(rows)
			in.HandleInput(func(ev ui.InputEvent) bool {
				if ev.Kind != ui.InputKeyDown || ev.Mods != 0 {
					return false
				}
				switch ev.Key {
				case ui.KeyDown:
					if sel < n-1 {
						a.searchSel = sel + 1
					}
					a.invalidate()
					return true
				case ui.KeyUp:
					if sel > 0 {
						a.searchSel = sel - 1
					}
					a.invalidate()
					return true
				case ui.KeyEnter:
					if sel >= 0 && sel < n {
						a.searchPick(t, rows[sel])
					}
					return true
				}
				return false
			})

			// The replace row: the text to write, and the counted verb.
			ui.Row(c).FillWidth().Shrink(0).AlignItems(ui.Center).
				Gap(sz.XS).Children(func() {
				_, rin := floatField(c, tk, sz, &a.searchReplaceText, "Replace with…", true)
				rin.OnChange(func() { a.invalidate() })
				rin.HandleInput(func(ev ui.InputEvent) bool {
					if ev.Kind == ui.InputKeyDown && ev.Mods == 0 && ev.Key == ui.KeyEnter {
						a.searchPlanStart(t)
						return true
					}
					return false
				})
				btn := ui.ButtonBase(c.Key("search-replace-all")).
					Shrink(0).Height(sz.FloatRowH).PaddingX(sz.Gap).
					Radius(sz.StatusRadius).Label("Replace All")
				btn.Background(chrome.HoverFace(btn, btn.Hovered(), tk))
				btn.Children(func() {
					ui.Text(c, "Replace All").FontSize(sz.BodySize).
						TextColor(tk.Muted).Shrink(0)
				})
				if btn.Clicked() {
					a.searchPlanStart(t)
				}
			})

			if len(rows) > 0 {
				capsTitle(c, tk, sz, "Matches")
				ui.Scroll(c).Grow(1).
					MaxHeight(float32(searchRowsVisible) * sz.FloatRowH).
					MinHeight(0).TrackScroll(&a.searchSc).
					Label("Search results").Children(func() {
					ui.Column(c).FillWidth().Children(func() {
						for i, h := range rows {
							picked := i == sel
							row := ui.ButtonBase(c.Key(fmt.Sprintf("search %d %s %d", i, h.Path, h.Line))).
								FillWidth().Shrink(0).Height(sz.FloatRowH).
								Radius(sz.SheetRadius).
								Label(fmt.Sprintf("Match %s:%d", h.Path, h.Line+1))
							row.Background(chrome.RowFace(row, picked, tk))
							chrome.RowMark(row, picked, tk, sz)
							if picked && a.searchRevealed != i {
								row.ScrollIntoView()
								a.searchRevealed = i
							}
							row.Tooltip(h.Path + ":" + fmt.Sprint(h.Line+1))
							row.Children(func() {
								ui.Row(c).FillWidth().PaddingX(sz.Gap).
									AlignItems(ui.Center).Gap(sz.XS).Children(func() {
									chrome.IconEl(c, icons.Slot(h.Path), sz.Icon, tk.Muted)
									// The code takes the row's room and clips;
									// the location keeps its column.
									ui.Row(c).Grow(1).MinWidth(0).MinHeight(0).Clip().
										AlignItems(ui.Center).Children(func() {
										text, hits := searchLineView(h.Text, h.Spans, 160)
										searchLineText(c, text, hits, tk, sz)
									})
									ui.Text(c, midPath(h.Path, 36)+":"+fmt.Sprint(h.Line+1)).
										FontSize(sz.CapsSize).TextColor(tk.Muted).
										Shrink(0).MaxLines(1)
								})
							})
							if row.Clicked() {
								a.searchPick(t, h)
							}
						}
					})
				})
			}

			// The honesty lines: a live scan, its tally, the source's note, the cap.
			if a.searchLoading {
				ui.Text(c, "Searching…").FontSize(sz.BodySize).
					TextColor(tk.Faint).Shrink(0).MaxLines(1)
			}
			if !a.searchLoading && a.searchNote == "" && len(rows) > 0 {
				ui.Text(c, searchSummary(a.searchRows)).FontSize(sz.CapsSize).
					TextColor(tk.Faint).Shrink(0).MaxLines(1)
			}
			if a.searchNote != "" {
				ui.Text(c, a.searchNote).FontSize(sz.BodySize).
					TextColor(tk.Muted).Shrink(0).MaxLines(2)
				if a.searchHint != "" {
					ui.Text(c, a.searchHint).FontSize(sz.CapsSize).
						TextColor(tk.Faint).Shrink(0).MaxLines(2)
				}
			}
			if capped || a.searchCapped {
				ui.Text(c, fmt.Sprintf("Only the first %d matches are shown", searchCap)).
					FontSize(sz.CapsSize).TextColor(tk.Faint).Shrink(0).MaxLines(1)
			}
			if !a.searchLoading && a.searchNote == "" && len(rows) == 0 &&
				strings.TrimSpace(a.searchQuery) != "" {
				ui.Text(c, "No matches").FontSize(sz.BodySize).
					TextColor(tk.Muted).Shrink(0).MaxLines(1)
			}
		})
	})
	// Esc/backdrop close the dialog without a verb: cancel any request.
	if !a.searchOpen && (a.searchCancel != nil || a.searchRows != nil || a.searchNote != "") {
		a.searchReset()
	}
}

// searchLineText paints a matched line as one rich text, so the spaces
// between highlighted runs survive; the match runs take the accent voice
// the Command Center's fuzzy hits use.
func searchLineText(c *ui.Context, text string, hits []int, tk theme, sz metrics) {
	if len(hits) == 0 {
		ui.Text(c, text).FontSize(sz.BodySize).TextColor(tk.Ink).
			Shrink(0).MaxLines(1)
		return
	}
	on := make(map[int]bool, len(hits))
	for _, h := range hits {
		on[h] = true
	}
	runes := []rune(text)
	spans := make([]ui.Span, 0, 8)
	start, mark := 0, on[0]
	flush := func(end int) {
		if end <= start {
			return
		}
		span := ui.Span{Text: string(runes[start:end])}
		if mark {
			span.Color = tk.AccentText
		}
		spans = append(spans, span)
	}
	for i := 1; i < len(runes); i++ {
		if on[i] != mark {
			flush(i)
			start, mark = i, on[i]
		}
	}
	flush(len(runes))
	ui.RichText(c, spans...).FontSize(sz.BodySize).TextColor(tk.Ink).
		Shrink(0).MaxLines(1)
}

// searchLineView trims a matched line to a row: the leading indentation
// goes, a long line keeps a window around its first match, and the spans
// come back as rune indexes into the shown text.
func searchLineView(text string, spans []searchSpan, maxRunes int) (string, []int) {
	if maxRunes <= 0 {
		maxRunes = 160
	}
	text = strings.TrimRight(text, "\r\n")
	runes := []rune(text)
	// Byte offsets become rune offsets before anything is trimmed.
	runeAt := func(off int) int {
		if off <= 0 {
			return 0
		}
		if off >= len(text) {
			return len(runes)
		}
		for off > 0 && !utf8.RuneStart(text[off]) {
			off--
		}
		return utf8.RuneCountInString(text[:off])
	}
	start := 0
	for start < len(runes) && unicode.IsSpace(runes[start]) {
		start++
	}
	// The indentation was trimmed without hiding content; only a window
	// that starts past it earns the leading ellipsis.
	trimmed := start
	first := -1
	for _, s := range spans {
		if r := runeAt(s.Start); first < 0 || r < first {
			first = r
		}
	}
	if first < start {
		first = start
	}
	// Keep the first match in view when the line runs long.
	if first >= 0 && len(runes)-start > maxRunes && first-start > maxRunes*3/4 {
		start = max(start, first-maxRunes/4)
	}
	end := min(len(runes), start+maxRunes)
	shown := string(runes[start:end])
	prefix := 0
	if start > trimmed {
		shown = "…" + shown
		prefix = 1
	}
	if end < len(runes) {
		shown += "…"
	}
	mark := make([]bool, utf8.RuneCountInString(shown))
	// The shown runes start at prefix; a span clipping the window marks
	// the part inside it.
	limit := end - start
	for _, s := range spans {
		a, b := runeAt(s.Start), runeAt(s.End)
		a = max(0, min(a-start, limit))
		b = max(0, min(b-start, limit))
		for i := a; i < b; i++ {
			mark[i+prefix] = true
		}
	}
	hits := make([]int, 0, 8)
	for i, on := range mark {
		if on {
			hits = append(hits, i)
		}
	}
	return shown, hits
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
		return one
	}
	return many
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
