package crane

// blame.go is the reader's inline line blame: the cursor line carries the
// author, age and subject of the commit that last touched it. The backend
// walks (and caches) blame, so the face only asks when the caret settles.

import (
	"strconv"
	"strings"
	"time"
	"unicode"

	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/editor"

	"github.com/antgroup/hugescm/internal/crane/chrome"
	"github.com/antgroup/hugescm/internal/crane/files"
	"github.com/antgroup/hugescm/internal/crane/git"
	"github.com/antgroup/hugescm/internal/crane/i18n"
)

const (
	// blameDelay lets the caret settle before the read starts.
	blameDelay = 180 * time.Millisecond
	// blameCacheMax bounds one tab's (file, line, version) labels.
	blameCacheMax = 512
)

// blameRetry is the cooldown after a failed read. A var so tests need not
// wait the production five seconds.
var blameRetry = 5 * time.Second

// blameState is the per-tab inline-blame state. The fields are guarded by
// workspaceTab.mu; blameTick and the toggle run on the UI thread.
type blameState struct {
	blameOn      bool
	blameKey     string // head\x00path of the current annotation
	blameLine    int
	blameVer     uint64
	blameLabel   string
	blameLoaded  bool
	blameGen     uint64
	blameCache   map[string]string
	blamePending bool      // a read is in flight
	blameRetry   time.Time // a failed read waits before asking again
}

// blameOnNow reads the toggle under the tab lock.
func (t *workspaceTab) blameOnNow() bool {
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.blameOn
}

// toggleBlame flips the inline annotation for this tab and drops the old
// aim so the next frame starts clean.
func (a *App) toggleBlame(t *workspaceTab) {
	t.mu.Lock()
	t.blameOn = !t.blameOn
	t.blameGen++
	t.blameKey, t.blameLabel, t.blameLoaded, t.blamePending = "", "", false, false
	t.blameCache = nil
	t.mu.Unlock()
	a.invalidate()
}

// blameTick keeps the visible editor's inlay aimed at its caret line.
// It runs after the face has built the editor state; a face that has not
// landed yet, or one that is not plain text, has nothing to annotate.
func (a *App) blameTick(t *workspaceTab, path, head string, st *editor.State, can bool) {
	if t == nil || st == nil {
		return
	}
	if !can || !t.blameOnNow() || path == "" || st.Buffer.Len() > int(git.MaxBlameBytes) {
		st.SetInlays(nil)
		return
	}
	if head == "" {
		// The caches were just dropped and the head probe is in flight. Keep
		// the landed annotation; the new head will re-aim it when it arrives.
		return
	}
	pos := st.CursorPos()
	line, ver := pos.Line, st.Buffer.Version()
	key := head + "\x00" + path

	t.mu.Lock()
	if t.blameKey == key && t.blameLine == line && t.blameVer == ver {
		label, loaded, pending, retry := t.blameLabel, t.blameLoaded, t.blamePending, t.blameRetry
		if loaded {
			t.mu.Unlock()
			applyBlameInlay(st, line, label)
			return
		}
		if pending {
			t.mu.Unlock()
			return // the read for this line is already on its way
		}
		if time.Now().Before(retry) {
			t.mu.Unlock()
			st.SetInlays(nil)
			return
		}
		// A failed read's cooldown elapsed: fall through and ask again.
	}
	cacheKey := blameCacheKey(key, line, ver)
	if label, ok := t.blameCache[cacheKey]; ok {
		t.blameKey, t.blameLine, t.blameVer = key, line, ver
		t.blameLabel, t.blameLoaded = label, true
		t.mu.Unlock()
		applyBlameInlay(st, line, label)
		return
	}
	t.blameGen++
	gen := t.blameGen
	t.blameKey, t.blameLine, t.blameVer = key, line, ver
	t.blameLabel, t.blameLoaded, t.blamePending = "", false, true
	t.blameRetry = time.Time{}
	b := t.backend
	text := st.Buffer.String()
	t.mu.Unlock()

	// A moving caret must not read the previous line's label as this one's.
	st.SetInlays(nil)
	if b == nil {
		return
	}
	go t.runBlame(b, path, line, ver, gen, text)
}

// runBlame debounces, reads one line and publishes the label.
func (t *workspaceTab) runBlame(b git.RepoBackend, path string, line int, ver, gen uint64, text string) {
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
	bl, err := b.BlameLine(ctx, path, line, []byte(text))
	cancel()
	label := ""
	if err == nil {
		label = blameLabel(bl)
	}

	t.mu.Lock()
	if t.blameGen != gen {
		t.mu.Unlock()
		return
	}
	if err != nil {
		// Never cache a failed read as "no annotation": the next frame would
		// keep the empty label forever. Cool down, then ask again.
		t.blameLoaded, t.blamePending = false, false
		t.blameRetry = time.Now().Add(blameRetry)
		t.mu.Unlock()
		time.AfterFunc(blameRetry, t.invalidate)
		return
	}
	t.blameLabel, t.blameLoaded, t.blamePending = label, true, false
	t.blameRetry = time.Time{}
	if t.blameCache == nil {
		t.blameCache = map[string]string{}
	}
	if len(t.blameCache) >= blameCacheMax {
		clear(t.blameCache)
	}
	t.blameCache[blameCacheKey(key, line, ver)] = label
	t.mu.Unlock()
	t.invalidate()
}

// applyBlameInlay hangs the label at the line's end, as a trailing inlay
// the caret stays before. An empty label removes it.
func applyBlameInlay(st *editor.State, line int, label string) {
	if label == "" {
		st.SetInlays(nil)
		return
	}
	snap := st.Buffer.Snapshot()
	if line < 0 || line >= snap.LineCount() {
		st.SetInlays(nil)
		return
	}
	st.SetInlays([]editor.Inlay{{
		Offset: snap.LineEnd(line), Text: "    " + label,
		Trailing: true, Ellipsis: "…",
	}})
}

// blameLabel is the annotation's words: author · age · subject, or the
// honest local-line note.
func blameLabel(bl git.BlameLine) string {
	if bl.Uncommitted {
		return "Uncommitted"
	}
	if bl.Hash == "" {
		return ""
	}
	parts := make([]string, 0, 3)
	if author := blameOneLine(bl.Author, 60); author != "" {
		parts = append(parts, author)
	}
	if !bl.When.IsZero() {
		parts = append(parts, shortAgo(bl.When))
	}
	if summary := blameOneLine(bl.Summary, 120); summary != "" {
		parts = append(parts, summary)
	}
	return strings.Join(parts, " · ")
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

func blameCacheKey(key string, line int, ver uint64) string {
	return key + "\x00" + strconv.Itoa(line) + "\x00" + strconv.FormatUint(ver, 10)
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
// can while the doc cache is dropped for a status refresh, so the label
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
func (a *App) blameToggle(c *ui.Context, t *workspaceTab, tk theme, sz metrics, can bool) {
	on := t.blameOnNow()
	if !can && !on {
		return
	}
	btn := ui.ButtonBase(c.Key("status-blame")).
		Height(sz.StatusH).Shrink(0).Center().Radius(sz.RadiusM).
		Label("Toggle line blame").AccessSelected(on).
		Tooltip(i18n.T("Show the cursor line's last commit"))
	btn.Background(chrome.HoverFace(btn, btn.Hovered() || on, tk))
	ink := tk.Muted
	if on {
		ink = tk.Ink
	}
	btn.Children(func() {
		i18n.Text(c, "Blame").FontSize(sz.CapsSize).TextColor(ink)
	})
	if btn.Clicked() {
		a.toggleBlame(t)
	}
}
