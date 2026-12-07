package views

// diffview.go — the shared DiffView seat: the pair viewer's state build,
// theme dressing and the line-staging gutter hook. The app owns the tab
// state that keeps the viewer alive and the staging verb itself.

import (
	"strings"

	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/editor"

	"github.com/antgroup/hugescm/internal/crane/i18n"
	"github.com/antgroup/hugescm/internal/crane/tokens"
	"github.com/antgroup/hugescm/internal/diff"
)

// DiffViewParams is one landed pair's viewer facts.
type DiffViewParams struct {
	Key  string
	Pair *diff.Pair
	// Ed and ListKey are the caller's resident viewer state.
	Ed      **editor.DiffState
	ListKey *string
	Split   bool
	Theme   *editor.Theme
}

// DiffViewChrome is the app-side rendering the viewer rides on.
type DiffViewChrome struct {
	MonoFont     string
	OnStageLines func(path string, r editor.DiffLineRange)
}

// DiffView builds the DiffView for one landed pair.
func DiffView(c *ui.Context, p DiffViewParams, ch DiffViewChrome, tk tokens.Theme, sz tokens.Metrics) {
	if *p.Ed == nil || *p.ListKey != p.Key {
		*p.ListKey = p.Key
		*p.Ed = NewDiffState(p.Pair, DiffKeyPath(p.Key), p.Split)
	}
	DressDiffState(*p.Ed, p.Key, p.Pair, p.Theme, ch.MonoFont, sz, ch.OnStageLines)
	// the canvas clips at the card radius and carries the overview lane
	DiffCanvas(c, *p.Ed, tk, sz)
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
		// Alt+Up/Down walk the changes when the diff owns the keyboard
		Bindings: []editor.Binding{
			{Mods: ui.Alt, Key: ui.KeyUp, Command: editor.PreviousHunk},
			{Mods: ui.Alt, Key: ui.KeyDown, Command: editor.NextHunk},
		},
	}
}

// DiffKeyPath strips diffKey's side prefix back to the file path.
func DiffKeyPath(key string) string {
	for _, prefix := range []string{"S:", "W:", "A:"} {
		if rest, ok := strings.CutPrefix(key, prefix); ok {
			return rest
		}
	}
	return key
}

// DressDiffState applies the shared theme and frames the staging hook.
func DressDiffState(st *editor.DiffState, key string, pd *diff.Pair, th *editor.Theme, monoFont string, sz tokens.Metrics, onStage func(path string, r editor.DiffLineRange)) {
	st.Theme = th
	st.Font = ui.Font{Family: monoFont, Size: sz.MonoSize}
	st.LineHeight = sz.MonoLine / sz.MonoSize
	if st.OnGutterButton == nil && onStage != nil {
		if path, ok := strings.CutPrefix(key, "W:"); ok && !pd.Binary && !pd.Truncated {
			st.OnGutterButton = func(r editor.DiffLineRange) {
				// the button runs its verb off the frame
				onStage(path, r)
			}
			st.RenderGutterButton = DefaultStageLineButton
		}
	}
}

// DefaultStageLineButton builds the line-level staging button.
func DefaultStageLineButton(c *ui.Context, btn ui.Element, r editor.DiffLineRange) {
	editor.DefaultGutterButton(c, btn, r)
	btn.Label(i18n.T("Stage line"))
}
