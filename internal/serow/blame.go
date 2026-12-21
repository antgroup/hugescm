package serow

// blame.go is the reader's full-file line blame: every line carries the
// commit that last touched it in a fixed annotation column before the
// code, in the shape of terminal git blame (short hash, author, date).
// The backend walks and caches blame for the whole file; the editor
// reserves the column with blank line-start inlays and the overlay paints
// the fields at fixed cells, so mixed-width names stay aligned.

import (
	"strconv"
	"strings"
	"time"
	"unicode"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/editor"

	"github.com/antgroup/hugescm/internal/serow/chrome"
	"github.com/antgroup/hugescm/internal/serow/files"
	"github.com/antgroup/hugescm/internal/serow/git"
	"github.com/antgroup/hugescm/internal/serow/i18n"
	"github.com/antgroup/hugescm/modules/displaywidth"
)

const (
	// blameDelay lets edits settle before the full-file read starts.
	blameDelay = 180 * time.Millisecond
	// blameCacheMax bounds one tab's cached full-file blame answers.
	blameCacheMax = 4

	// The annotation column's fixed cell layout: one leading cell, short
	// hash, two-cell gaps, author, date and trailing gap.
	blameHashStartCell   = 1
	blameHashCells       = 7
	blameAuthorStartCell = blameHashStartCell + blameHashCells + 2
	blameAuthorCells     = 14
	blameAuthorMaxCell   = 14
	blameDateStartCell   = blameAuthorStartCell + blameAuthorCells + 2
	blameDateCells       = 10
	blameColumnCells     = blameDateStartCell + blameDateCells + 2
	blameDateLayout      = "2006-01-02"
)

// blameRetry is the cooldown after a failed read. A var so tests need not
// wait the production five seconds.
var blameRetry = 5 * time.Second

// blameState is the per-tab full-file blame state. The fields are guarded
// by workspaceTab.mu; blameTick and the toggle run on the UI thread.
type blameState struct {
	blameOn      bool
	blameKey     string // head\x00path of the current blame
	blameVer     uint64
	blameLines   []git.BlameLine
	blameLoaded  bool
	blameGen     uint64
	blameCache   map[string][]git.BlameLine
	blamePending bool      // a full-file read is in flight
	blameRetry   time.Time // a failed read waits before asking again
	blamePaint   bool      // a landed answer still needs its editor repaint

	// The padding ledger keeps SetInlays from resetting layout every
	// frame: the blank column inlay is applied only when the editor state
	// or buffer version changes, and cleared when blame turns off.
	blameInlaySt  *editor.State
	blameInlayVer uint64
	blameInlaySet bool
}

// blameOnNow reads the toggle under the tab lock.
func (t *workspaceTab) blameOnNow() bool {
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.blameOn
}

// toggleBlame flips the full-file annotation for this tab and drops the
// old state so the next frame starts clean.
func (a *App) toggleBlame(t *workspaceTab) {
	t.mu.Lock()
	t.blameOn = !t.blameOn
	t.blameGen++
	t.blameKey, t.blameVer = "", 0
	t.blameLines, t.blameLoaded, t.blamePending = nil, false, false
	t.blameRetry = time.Time{}
	t.blameCache = nil
	t.mu.Unlock()
	a.invalidate()
}

// blameTick keeps the visible editor's full-file annotation in sync with
// its buffer version. It runs after the face has built the editor state
// and on every frame; a face that has not landed yet, or one that is not
// plain text, has nothing to annotate.
func (a *App) blameTick(t *workspaceTab, path, head string, st *editor.State, can bool) {
	if t == nil || st == nil {
		return
	}
	if !can || !t.blameOnNow() || path == "" || st.Buffer.Len() > int(git.MaxBlameBytes) {
		t.showBlamePadding(st, 0, false)
		return
	}
	if head == "" {
		// The caches were just dropped and the head probe is in flight. Keep
		// the landed annotation; the new head will re-aim it when it arrives.
		return
	}
	// The blame tick polls the buffer version between frames; read it as a
	// snapshot so the editor's tracking getter does not report untracked.
	ver := ui.Untrack(st.Buffer.Version)
	key := head + "\x00" + path
	// Reserve the annotation column immediately so the code stays aligned
	// while a read is in flight or while edits settle.
	t.showBlamePadding(st, ver, true)

	t.mu.Lock()
	if t.blameKey == key && t.blameVer == ver {
		lines, loaded, pending, retry := t.blameLines, t.blameLoaded, t.blamePending, t.blameRetry
		if loaded {
			_ = lines
			paint := t.blamePaint
			t.blamePaint = false
			t.mu.Unlock()
			if paint {
				// The editor paints the column through its Draw hook;
				// Refresh relayouts it so the frame paints the answer
				// without remaking the page.
				st.Refresh()
			}
			return
		}
		if pending {
			t.mu.Unlock()
			return // the full-file read is already on its way
		}
		if time.Now().Before(retry) {
			t.mu.Unlock()
			t.showBlamePadding(st, ver, false)
			return
		}
		// A failed read's cooldown elapsed: fall through and ask again.
	}
	cacheKey := blameCacheKey(key, ver)
	if lines, ok := t.blameCache[cacheKey]; ok {
		t.blameKey, t.blameVer = key, ver
		t.blameLines, t.blameLoaded, t.blamePending = lines, true, false
		t.blamePaint = true
		t.mu.Unlock()
		return
	}
	t.blameGen++
	gen := t.blameGen
	t.blameKey, t.blameVer = key, ver
	t.blameLines, t.blameLoaded, t.blamePending = nil, false, true
	t.blameRetry = time.Time{}
	b := t.backend
	text := st.Buffer.String()
	if b == nil {
		t.blamePending, t.blameLoaded, t.blameLines = false, true, nil
		t.mu.Unlock()
		return
	}
	t.mu.Unlock()
	go t.runBlame(b, path, ver, gen, text)
}

// showBlamePadding reserves or clears the blank annotation column before
// the code, only when the editor state, file version or active flag moved.
func (t *workspaceTab) showBlamePadding(st *editor.State, ver uint64, active bool) {
	if st == nil {
		return
	}
	t.mu.Lock()
	if t.blameInlaySt == st && t.blameInlayVer == ver && t.blameInlaySet == active {
		t.mu.Unlock()
		return
	}
	t.blameInlaySt, t.blameInlayVer, t.blameInlaySet = st, ver, active
	t.mu.Unlock()
	if !active {
		st.SetInlays(nil)
		return
	}
	st.SetInlays(blamePaddingInlays(st))
}

// blameFrameTick applies landings and toggle changes between page rebuilds,
// so the column updates without waiting for a remount.
func (a *App) blameFrameTick() {
	t := a.tab()
	if t == nil {
		return
	}
	t.mu.Lock()
	active := t.blameOn || t.blameInlaySet
	t.mu.Unlock()
	if !active {
		return
	}
	if vcsFaceView(t.viewSel) || t.viewSel == viewDiagnostics {
		return
	}
	if ft := t.activeFileTab(); ft != nil {
		if ft.kind != fileCode || ft.simple || ft.external || ft.ed == nil {
			return
		}
		head, _, _ := t.treeHeadState()
		can := codeBlameCan(t.readerSnapshot(head, ft.path), ft, head, ft.path)
		a.blameTick(t, ft.path, head, ft.ed, can)
		return
	}
	if t.viewSel == viewFiles && t.selPath != "" && t.readerEditor != nil {
		head, _, _ := t.treeHeadState()
		can := readerBlameCan(t, t.readerSnapshot(head, t.selPath), head, t.selPath)
		a.blameTick(t, t.selPath, head, t.readerEditor, can)
	}
}

// runBlame debounces, reads every line's blame and publishes the result.
func (t *workspaceTab) runBlame(b git.RepoBackend, path string, ver, gen uint64, text string) {
	select {
	case <-time.After(blameDelay):
	case <-t.baseCtx().Done():
		return
	}
	if t.closed.Load() {
		return
	}
	t.mu.Lock()
	if t.blameGen != gen {
		t.mu.Unlock()
		return
	}
	key := t.blameKey
	t.mu.Unlock()

	ctx, cancel := t.readCtx()
	lines, err := b.BlameFile(ctx, path, []byte(text))
	cancel()

	t.mu.Lock()
	if t.blameGen != gen {
		t.mu.Unlock()
		return
	}
	if err != nil {
		// Never cache a failed read as an empty column: the next frame
		// clears it and the cooldown retries.
		t.blameLines, t.blameLoaded, t.blamePending = nil, false, false
		t.blameRetry = time.Now().Add(blameRetry)
		t.mu.Unlock()
		if a := t.app; a != nil {
			time.AfterFunc(blameRetry, a.wake)
		}
		return
	}
	t.blameLines, t.blameLoaded, t.blamePending = lines, true, false
	t.blamePaint = true
	t.blameRetry = time.Time{}
	if t.blameCache == nil {
		t.blameCache = map[string][]git.BlameLine{}
	}
	if len(t.blameCache) >= blameCacheMax {
		clear(t.blameCache)
	}
	t.blameCache[blameCacheKey(key, ver)] = lines
	t.mu.Unlock()
	// The column paints over the editor; a frame wake repaints it in place.
	if a := t.app; a != nil {
		a.wake()
	}
}

// blamePaddingInlays reserves the annotation column with plain spaces on
// every line. One cell count across the file keeps the code aligned.
func blamePaddingInlays(st *editor.State) []editor.Inlay {
	snap := st.Buffer.Snapshot()
	n := snap.LineCount()
	if n <= 0 {
		return nil
	}
	pad := strings.Repeat(" ", blameColumnCells)
	out := make([]editor.Inlay, n)
	for i := range n {
		out[i] = editor.Inlay{Offset: snap.LineStart(i), Text: pad}
	}
	return out
}

// paintBlameColumn paints the annotation fields over the reserved blank
// column. Each field starts at its fixed cell, so authors of any script
// keep the date and code aligned; painting follows the editor's scroll
// and text origin.
func (a *App) paintBlameColumn(t *workspaceTab, st *editor.State, tk theme, p *ui.Painter, box ui.Rect) {
	if t == nil || st == nil {
		return
	}
	t.mu.Lock()
	on := t.blameOn
	inlaid := t.blameInlaySet && t.blameInlaySt == st
	loaded := t.blameLoaded
	lines := t.blameLines
	ver := t.blameVer
	t.mu.Unlock()
	if !on || !inlaid || !loaded || len(lines) == 0 {
		return
	}
	if ui.Untrack(st.Buffer.Version) != ver {
		return
	}
	snap := st.Buffer.Snapshot()
	n := min(len(lines), snap.LineCount())
	if n <= 0 {
		return
	}

	font := st.Font
	family, size := font.Family, font.Size
	if family == "" {
		family = "monospace"
	}
	if size <= 0 {
		size = 13
	}
	attrs := s.Of(
		s.Font(family), s.FontSize(size), s.FontWeight(font.Weight),
		s.Italic(font.Italic), s.FontFeatures(font.Features),
	)
	cellShape := p.ShapeText("0", attrs, 0)
	cell := cellShape.Width
	if cell <= 0 {
		return
	}
	prefixW := cell * float32(blameColumnCells)
	sample := p.ShapeText("Ag", attrs, 0)
	if len(sample.Lines) == 0 {
		return
	}
	asc, desc := sample.Lines[0].Ascent, sample.Lines[0].Descent

	origin := box.X + st.TextX() - st.ScrollX()
	left := max(origin, box.X+st.GutterWidth())
	right := min(origin+prefixW, box.X+box.W)
	if right <= left {
		return
	}
	clip := ui.Rect{X: left, Y: box.Y, W: right - left, H: box.H}
	color := tk.Muted
	p.Clip(clip, 0, func() {
		first, last := st.VisibleLines()
		first, last = max(first, 0), min(last, n-1)
		for line := first; line <= last; line++ {
			r, ok := st.Rect(snap.LineStart(line))
			if !ok {
				continue
			}
			y := box.Y + r.Y
			if y+r.H <= box.Y || y >= box.Y+box.H {
				continue
			}
			baseline := y + (r.H-(asc+desc))/2 + asc
			bl := lines[line]
			field := func(text string, startCell, cells int) {
				if text == "" {
					return
				}
				lay := p.ShapeText(text, attrs, 0)
				if len(lay.Lines) == 0 {
					return
				}
				col := ui.Rect{
					X: origin + float32(startCell)*cell,
					Y: y,
					W: float32(cells) * cell,
					H: r.H,
				}
				p.Clip(col, 0, func() {
					p.Text(lay, col.X, baseline-lay.Lines[0].Baseline, color)
				})
			}
			field(blameFieldHash(bl), blameHashStartCell, blameHashCells)
			field(blameAuthorName(bl), blameAuthorStartCell, blameAuthorCells)
			field(blameFieldDate(bl), blameDateStartCell, blameDateCells)
		}
	})
}

// blameFieldHash is one line's short hash, zeros for uncommitted lines.
func blameFieldHash(bl git.BlameLine) string {
	if bl.Uncommitted || bl.Hash == "" {
		return "0000000"
	}
	hash := bl.Hash
	if len(hash) > blameHashCells {
		hash = hash[:blameHashCells]
	}
	return hash
}

// blameFieldDate is one line's author date, blank for uncommitted lines.
func blameFieldDate(bl git.BlameLine) string {
	if bl.Uncommitted || bl.Hash == "" || bl.When.IsZero() {
		return ""
	}
	return bl.When.Format(blameDateLayout)
}

// blameAuthorName flattens and caps one line's author for the column.
func blameAuthorName(bl git.BlameLine) string {
	if bl.Uncommitted || bl.Hash == "" {
		return "Uncommitted"
	}
	name := blameOneLine(bl.Author, 60)
	if name == "" {
		name = "Unknown"
	}
	return displaywidth.TruncateString(name, blameAuthorMaxCell, "…")
}

// blameOneLine flattens control characters and caps the rune count.
func blameOneLine(s string, limit int) string {
	s = strings.Map(func(r rune) rune {
		if unicode.IsControl(r) {
			return ' '
		}
		return r
	}, s)
	runes := []rune(strings.TrimSpace(s))
	if len(runes) > limit {
		return string(runes[:limit]) + "…"
	}
	return string(runes)
}

func blameCacheKey(key string, ver uint64) string {
	return key + "\x00" + strconv.FormatUint(ver, 10)
}

// canBlameDoc reports whether the face is a source editor: media and
// truncated faces have no line to annotate. Markdown source still
// qualifies; the preview face is excluded by the caller.
func canBlameDoc(doc *files.Doc) bool {
	return doc != nil && doc.Media == files.MediaText && !doc.Binary && !doc.Truncated
}

// canBlamePreview excludes the rendered Markdown face, which has no
// editor state to hang an inlay on.
func canBlamePreview(doc *files.Doc) bool {
	return canBlameDoc(doc) && !doc.Markdown
}

// codeBlameCan answers for a code tab's face. The landed doc is the
// source of truth; the editor already built for this (head, path) still
// can while the doc cache is dropped for a status refresh, so the column
// does not blink away and back on every reload.
func codeBlameCan(doc *files.Doc, ft *fileTab, head, path string) bool {
	if ft != nil && ft.external {
		return false // no repository line to attribute
	}
	if canBlameDoc(doc) {
		return true
	}
	// The head may be transiently empty while a refresh re-probes it; the
	// editor already built for this path still carries the annotation.
	return ft != nil && ft.ed != nil && ft.edKey != "" && files.KeyPath(ft.edKey) == path
}

// readerBlameCan is the Files fallback's counterpart. The hex face's key
// carries a suffix, so a dump never claims the text annotation.
func readerBlameCan(t *workspaceTab, doc *files.Doc, head, path string) bool {
	if canBlamePreview(doc) {
		return true
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.readerEditor != nil && t.readerListKey != "" &&
		files.KeyPath(t.readerListKey) == path
}

// blameToggle is the status bar's Blame chip; the active face is the
// code tab's, or the Files reader's when no code tab owns the pane. The
// chip hides when the face cannot carry an annotation, unless blame is
// already on and needs a way back off.
func (a *App) blameToggle(t *workspaceTab, tk theme, sz metrics, can bool) {
	on := t.blameOnNow()
	if !can && !on {
		return
	}
	btn := ui.ButtonBase().Key("status-blame").
		Style(s.Height(sz.StatusH), s.NoShrink(true), s.Align(s.Center), s.Justify(s.Center), s.Radius(sz.RadiusM)).
		Label("Toggle line blame").AccessSelected(on).
		Tooltip(i18n.T("Show each line's last commit"))
	btn.Style(chrome.HoverFaceOn(tk, on))
	ink := tk.Muted
	if on {
		ink = tk.Ink
	}
	btn.Children(func() {
		i18n.Text("Blame").Style(s.FontSize(sz.CapsSize), s.TextColor(ink))
	})
	btn.OnClick(func() {
		a.toggleBlame(t)
	})
}
