package views

// diffview.go — the shared DiffView seat: the pair viewer's state build,
// theme dressing and the line-staging gutter hook. The app owns the tab
// state that keeps the viewer alive and the staging verb itself.

import (
	"strings"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/editor"

	"github.com/antgroup/hugescm/internal/diff"
	"github.com/antgroup/hugescm/internal/serow/chrome"
	"github.com/antgroup/hugescm/internal/serow/git"
	"github.com/antgroup/hugescm/internal/serow/i18n"
	"github.com/antgroup/hugescm/internal/serow/tokens"
)

// DiffSeat is a resident diff viewer and the pair it last showed.
type DiffSeat struct {
	State *editor.DiffState
	Key   string
	Pair  *diff.Pair
	// refreshed flags a landed pair replacement not yet reported to the
	// page, so the header it cleared can rebuild.
	refreshed bool
}

// TakeRefreshed reports and clears whether the last Ensure replaced the
// pair under the same key (a refresh that cleared its line selection).
func (s *DiffSeat) TakeRefreshed() bool {
	r := s.refreshed
	s.refreshed = false
	return r
}

// Ensure makes the resident state for key, or refreshes it when the same
// key lands a new pair. It reports whether the state was made fresh (a
// caller's heads must rebuild then).
func (s *DiffSeat) Ensure(pd *diff.Pair, key string, split bool) bool {
	// The callers run inside a view's body, where Refresh's signal writes
	// would be reported; post the relayout to the window thread instead.
	return s.ensure(pd, key, split, func(fn func()) {
		ui.Current().Post(fn)
	})
}

func (s *DiffSeat) ensure(pd *diff.Pair, key string, split bool, post func(func())) bool {
	if s.State == nil || s.Key != key {
		s.Key = key
		s.Pair = pd
		s.State = NewDiffState(pd, DiffKeyPath(key), split)
		return true
	}
	if s.Pair != pd {
		s.Pair = pd
		s.refreshed = true
		prepareDiffState(s.State, pd, DiffKeyPath(key), split)
		post(func() {
			// Former line positions do not survive a pair refresh.
			s.State.SetSelectedLines(editor.DiffLineRange{}, false)
			s.State.Refresh()
		})
	}
	return false
}

// DiffViewParams is one landed pair's viewer facts.
type DiffViewParams struct {
	Key              string
	Pair             *diff.Pair
	Seat             *DiffSeat
	Split            bool
	IgnoreWhitespace bool
	Theme            *editor.Theme
	// OnLineSelection reports the worktree diff's line-number selection:
	// the header's discard action reads it.
	OnLineSelection func(editor.DiffLineRange)
	// Changed runs once when this build made a fresh state, so the page
	// rebuilds the heads that read it (the change lane above the viewer).
	Changed func()
}

// DiffViewChrome is the app-side rendering the viewer rides on.
type DiffViewChrome struct {
	MonoFont     string
	OnStageLines func(path string, r editor.DiffLineRange)
}

// DiffView builds the DiffView for one landed pair.
func DiffView(p DiffViewParams, ch DiffViewChrome, sz tokens.Metrics) {
	if p.Seat.Ensure(p.Pair, p.Key, p.Split) || p.Seat.TakeRefreshed() {
		if p.Changed != nil {
			p.Changed() // the page's heads read the state made here / the cleared selection
		}
	}
	p.Seat.State.IgnoreWhitespace = p.IgnoreWhitespace
	DressDiffState(p.Seat.State, p.Key, p.Pair, p.Theme, ch.MonoFont, sz, ch.OnStageLines, p.OnLineSelection)
	DiffCanvas(p.Seat.State, sz)
}

// DiffCanvas builds the viewer inside the clipped card face. The
// viewer's own scroll bar carries the change overview and navigates its
// track, so no side lane stands beside it.
func DiffCanvas(st *editor.DiffState, sz tokens.Metrics) ui.Element {
	return chrome.FaceBodyClipped(sz, func() {
		editor.DiffView(st).Style(s.Width(s.Fill), s.Height(s.Fill), s.Grow(1), s.MinWidth(0), s.MinHeight(0))
	}).Style(s.Width(s.Fill), s.Grow(1), s.MinHeight(0))
}

// prepareDiffState swaps the texts and layout without touching any signal;
// the caller decides when the relayout runs.
func prepareDiffState(st *editor.DiffState, pd *diff.Pair, path string, split bool) {
	oldBuf, newBuf := editor.NewBuffer(pd.Old), editor.NewBuffer(pd.New)
	if lang := editor.LanguageFor(path); lang != nil {
		oldBuf.SetLanguage(lang)
		newBuf.SetLanguage(lang)
	}
	st.Old, st.New = oldBuf, newBuf
	st.Flagged = conflictFlags(pd)
	if split {
		st.Layout = editor.DiffSplit
	} else {
		st.Layout = editor.DiffUnified
	}
}

// NewDiffState builds a fresh viewer state for one landed pair.
func NewDiffState(pd *diff.Pair, path string, split bool) *editor.DiffState {
	layout := editor.DiffUnified
	if split {
		layout = editor.DiffSplit
	}
	oldBuf, newBuf := editor.NewBuffer(pd.Old), editor.NewBuffer(pd.New)
	if lang := editor.LanguageFor(path); lang != nil {
		oldBuf.SetLanguage(lang)
		newBuf.SetLanguage(lang)
	}
	return &editor.DiffState{
		Old:          oldBuf,
		New:          newBuf,
		Layout:       layout,
		Inline:       editor.DiffInlineWord,
		ContextLines: 3,
		// A conflicted file's marker blocks read as warning-flagged
		// lines instead of ordinary added text.
		Flagged: conflictFlags(pd),
		// A diff's caret is often just where it was left: seed find
		// only from a selection, not the word under the caret.
		NoCaretFind: true,
		// Alt+Up/Down walk the changes when the diff owns the keyboard
		Bindings: []editor.Binding{
			{Mods: ui.Alt, Key: ui.KeyUp, Command: editor.PreviousHunk},
			{Mods: ui.Alt, Key: ui.KeyDown, Command: editor.NextHunk},
		},
	}
}

// conflictFlags maps the merge-conflict marker blocks of either side to
// warning-colored line flags: a diff over a conflicted file shows its
// marker text, and flagging the blocks reads as an unresolved conflict
// rather than ordinary added lines.
func conflictFlags(pd *diff.Pair) []editor.DiffFlag {
	if pd == nil {
		return nil
	}
	var out []editor.DiffFlag
	add := func(side editor.DiffSide, text string) {
		if !strings.Contains(text, "<<<<<<<") {
			return
		}
		for _, b := range git.ParseConflictBlocks(text) {
			first := b.StartLine
			// End is past the closing marker's line break, so End-1 is
			// that line's last byte and the count is its line index.
			last := max(strings.Count(text[:max(b.End-1, 0)], "\n"), first)
			out = append(out, editor.DiffFlag{Side: side, First: first, Last: last})
		}
	}
	add(editor.DiffOld, pd.Old)
	add(editor.DiffNew, pd.New)
	return out
}

// DiffKeyPath strips diffKey's side prefix back to the file path.
func DiffKeyPath(key string) string {
	for _, prefix := range []string{"S:", "W:", "A:", "C:"} {
		if rest, ok := strings.CutPrefix(key, prefix); ok {
			return rest
		}
	}
	return key
}

// DressDiffState applies the shared theme and frames the staging and
// line-selection hooks.
func DressDiffState(st *editor.DiffState, key string, pd *diff.Pair, th *editor.Theme, monoFont string, sz tokens.Metrics, onStage func(path string, r editor.DiffLineRange), onSelect func(r editor.DiffLineRange)) {
	st.Theme = th
	st.Font = editor.Font{Family: monoFont, Size: sz.MonoSize}
	st.LineHeight = sz.MonoLine / sz.MonoSize
	// A resident state can be refreshed into another pair or side, so clear
	// the staging hook before re-deciding it: a stale closure would stage
	// the previous path.
	st.OnGutterButton = nil
	st.RenderGutterButton = nil
	st.LineSelection = false
	st.OnLineSelection = nil
	if onStage != nil {
		if path, ok := strings.CutPrefix(key, "W:"); ok && !pd.Binary && !pd.Truncated {
			st.OnGutterButton = func(r editor.DiffLineRange) {
				// the button runs its verb off the frame
				onStage(path, r)
			}
			st.RenderGutterButton = DefaultStageLineButton
			// Line numbers select a range for the discard action.
			st.LineSelection = true
			st.OnLineSelection = onSelect
		}
	}
}

// DefaultStageLineButton builds the line-level staging button.
func DefaultStageLineButton(btn ui.Element, r editor.DiffLineRange) {
	editor.DefaultGutterButton(btn, r)
	btn.Label(i18n.T("Stage line"))
}
