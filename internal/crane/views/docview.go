package views

// docview.go — the Files reader's face: the guard states, the image and
// hex surfaces, and the editor/markdown seats. The app owns the chrome
// (pane card, themes, skeleton, notes) and injects it through Chrome;
// this package owns the face dispatch and watchers over a files.Doc.

import (
	"fmt"
	"strings"
	"sync/atomic"

	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/editor"

	"github.com/antgroup/hugescm/internal/crane/chrome"
	"github.com/antgroup/hugescm/internal/crane/files"
	"github.com/antgroup/hugescm/internal/crane/git"
	"github.com/antgroup/hugescm/internal/crane/i18n"
	"github.com/antgroup/hugescm/internal/crane/tokens"
)

// Restore is one file's saved caret and scroll, applied once.
type Restore struct {
	Line, Col int
	ScrollY   float32
}

// Params are the reader's per-frame facts the caller resolves.
type Params struct {
	Path     string
	Head     string
	Busy     bool
	Unborn   bool
	HeadBusy bool
	// HeadFailed reports a failed tree-head probe (the banner carries the reason).
	HeadFailed bool
	// Preview renders the doc as markdown instead of the source editor.
	Preview bool

	// The editor seat: a nil Saved makes the face read-only. EdState/EdKey/
	// Focus are the code tab's own state; readerBody passes the reader's.
	EdState **editor.State
	EdKey   *string
	Saved   *uint64
	Focus   *bool

	// OnHover and OnDefinition are the app's language-server hooks; nil
	// leaves the editor's own diagnostics-only behaviour. OnCompletion
	// asks for the completions at the caret.
	OnHover      func(editor.HoverRequest)
	OnDefinition func(offset int)
	OnCompletion func(editor.CompletionRequest)
	// OnReferences takes Shift+F12 at the caret, which the editor does
	// not map itself.
	OnReferences func(offset int)
}

// Chrome is the app-side rendering the reader faces ride on.
type Chrome struct {
	MonoFont string
	// CodeTheme is the source editor's theme for the current appearance.
	CodeTheme func(c *ui.Context) *editor.Theme
	// HexTheme is the hex clone (codeTheme's base + the five byte colours).
	HexTheme func(c *ui.Context) *editor.Theme
	// Skeleton is the loading face.
	Skeleton func(c *ui.Context)
	// SkeletonDue reports whether a doc-less face has waited long enough
	// for the skeleton. A read that lands sooner paints its text first,
	// so opening a file never flashes the loading bars.
	SkeletonDue func(key string) bool
	// Markdown renders the doc's text as the markdown face.
	Markdown func(c *ui.Context, text string)
	// Restore hands one file's saved caret and scroll out once.
	Restore func(path string) (Restore, bool)
	// ReadFailed reports a failed read for the reader key.
	ReadFailed func(key string) bool
	// EditorBindings overrides the editor's default bindings for the
	// workbench's configurable verbs (goto, hover, completion).
	EditorBindings []editor.Binding
	// ReferencesMods/ReferencesKey are the reader's Find References chord;
	// KeyUnknown disables the hook.
	ReferencesMods ui.Modifiers
	ReferencesKey  ui.Key
}

// DocView renders the reader's guard states and its editor face.
func DocView(c *ui.Context, doc *files.Doc, p Params, ch Chrome, tk tokens.Theme, sz tokens.Metrics) {
	if !p.Unborn && p.Head == "" && p.HeadBusy {
		// The head probe is in flight: paint the bare reader paper until
		// its window closes, so a fast probe never flashes the skeleton.
		if ch.SkeletonDue == nil || ch.SkeletonDue(files.Key(p.Head, p.Path)) {
			ch.Skeleton(c)
		}
		return
	}
	if p.Unborn && doc == nil {
		// The unborn repo's place-holder stands only when there is no
		// worktree doc: a freshly init'd repository still reads its files.
		chrome.FlatNote(c, "No commits yet", ui.Transparent, tk, sz)
		return
	}
	if p.Head == "" && p.HeadFailed {
		// The head probe failed; the banner carries the reason.
		chrome.FlatNote(c, "The committed tree could not be read", ui.Transparent, tk, sz)
		return
	}
	if doc == nil {
		// A code tab whose editor is already keyed for this file at this
		// HEAD keeps its face: a dropped doc cache (the status refresh
		// after a save) must not blank the editor for a skeleton frame.
		if p.EdState == nil || p.EdKey == nil || *p.EdState == nil || *p.EdKey != files.Key(p.Head, p.Path) {
			if ch.ReadFailed(files.Key(p.Head, p.Path)) {
				// The failed read already has its banner; stop blank until retry.
				chrome.FlatNote(c, "The file's content could not be read", ui.Transparent, tk, sz)
				return
			}
			// The read may still land this window; paint the paper alone
			// and let a slow load ask for the skeleton.
			if ch.SkeletonDue == nil || ch.SkeletonDue(files.Key(p.Head, p.Path)) {
				ch.Skeleton(c)
			}
			return
		}
	} else {
		if doc.Media == files.MediaImage && doc.Img != nil {
			// The decoded image fills the reader face.
			imageFace(c, doc, tk, sz)
			return
		}
		if doc.Media == files.MediaHex && doc.HexText != "" {
			// The hex dump uses the caller's editor state.
			hexFace(c, doc, p.EdState, p.EdKey, ch, tk, sz)
			return
		}
		if doc.Truncated {
			Banner(c, i18n.Sprintf("This file is %s — too large to display", files.HumanSize(doc.Size)),
				i18n.T("Showing files up to 10 MB"), tk, sz)
			return
		}
		if doc.Binary {
			Banner(c, i18n.Sprintf("Binary file — %s", files.HumanSize(doc.Size)), "", tk, sz)
			return
		}
		if len(doc.Lines) == 0 && p.Saved == nil {
			// The empty-file note stays only on read-only faces.
			ui.Row(c).FillWidth().Padding(sz.Mid, sz.BannerPad).Children(func() {
				i18n.Text(c, "— empty file —").FontSize(sz.BodySize).TextColor(tk.Faint)
			})
			return
		}
		// The preview seat renders markdown; the source tab takes the editor.
		if p.Preview {
			ch.Markdown(c, strings.Join(doc.Lines, "\n"))
			return
		}
		// The doc's reset governance runs before the face branch. A dirty,
		// editable buffer survives the doc change (a HEAD move must not drop
		// unsaved text); only a clean or read-only face rebuilds.
		if *p.EdKey != files.Key(p.Head, p.Path) {
			key := files.Key(p.Head, p.Path)
			keep := *p.EdState != nil && p.Saved != nil && !(*p.EdState).ReadOnly &&
				(*p.EdState).Buffer.Version() != atomic.LoadUint64(p.Saved)
			if !keep {
				*p.EdState = nil
			}
			*p.EdKey = key
		}
		// The reading face is the editor's; zeta feeds the buffer and language.
		if *p.EdState == nil {
			// The buffer is built from the doc's raw text so the file's own
			// line endings and final newline survive an edit and save.
			buf := editor.NewBuffer(doc.Text)
			buf.SetLanguage(editor.LanguageFor(doc.Path)) // nil is plain text
			// The worktree faces edit; saved nil means read-only.
			ro := p.Saved == nil
			*p.EdState = &editor.State{Buffer: buf, ReadOnly: ro}
			if p.Saved != nil {
				atomic.StoreUint64(p.Saved, buf.Version())
			}
		}
		// Apply the session's caret and scroll once, after the doc lands.
		// GoTo clamps positions past the file's end; the scroll follows it.
		if v, ok := ch.Restore(doc.Path); ok {
			st := *p.EdState
			st.GoTo(editor.Pos{Line: v.Line, Col: v.Col})
			st.SetScrollY(float64(v.ScrollY))
		}
	}
	st := *p.EdState
	// The language-server hooks ride the state each frame; a nil hook
	// turns the editor's own pointer hover off.
	st.OnHover, st.OnDefinition = p.OnHover, p.OnDefinition
	st.OnCompletion = p.OnCompletion
	// The configurable verbs override the editor's default keys.
	st.Bindings = ch.EditorBindings
	// The theme and change bars come from the theme and HEAD's text.
	st.Theme = ch.CodeTheme(c)
	if doc != nil {
		if doc.DiffBase != "" {
			st.DiffBase = editor.NewBuffer(doc.DiffBase)
		} else {
			st.DiffBase = nil
		}
	}
	// The metric ride-along keeps rows at the mono line.
	st.Font = ui.Font{Family: ch.MonoFont, Size: sz.MonoSize}
	st.LineHeight = sz.MonoLine / sz.MonoSize
	chrome.FaceBodyClipped(c, sz, func() {
		ed := editor.View(c, st).FillWidth().Fill().Grow(1).MinHeight(0)
		if p.OnReferences != nil && ch.ReferencesKey != ui.KeyUnknown {
			// Find References is unmapped in the editor; watching its input
			// takes the chord without touching the editing keys.
			ed.ObserveInput(func(ev ui.InputEvent) {
				if ev.Kind == ui.InputKeyDown && ev.Mods == ch.ReferencesMods && ev.Key == ch.ReferencesKey {
					p.OnReferences(st.Buffer.Offset(st.CursorPos()))
				}
			})
		}
		// The editable face lands with the keyboard on tab open.
		if p.Focus != nil && *p.Focus {
			*p.Focus = false
			ed.Focus()
		}
	}).Fill().Grow(1).MinHeight(0)
}

// imageFace draws the decoded image on the reader's own paper (tk.Sunken,
// the editor face's background), rounded and clipped like the editor
// canvas: fit down, centered, transparent pixels blending with the paper.
func imageFace(c *ui.Context, doc *files.Doc, tk tokens.Theme, sz tokens.Metrics) {
	ui.Box(c).FillWidth().Fill().Grow(1).MinHeight(0).
		Background(tk.Sunken).Radius(sz.BlockRadius).Clip().
		Draw(func(p *ui.Painter, r ui.Rect) {
			dst, ok := files.FitImageRect(r, doc.ImgW, doc.ImgH, sz.BannerPad)
			if !ok {
				return
			}
			p.ImageRegion(doc.Img, ui.Rect{}, dst, ui.ImageOptions{})
		})
}

// hexFace mounts the hex doc on the caller's editor state. The state
// resets when the doc key changes (the reader's E1 rule), so a new binary
// never inherits the last one's scroll; the theme is the hex clone.
func hexFace(c *ui.Context, doc *files.Doc, edSt **editor.State, edKey *string, ch Chrome, tk tokens.Theme, sz tokens.Metrics) {
	key := files.Key(doc.Head, doc.Path) + "\x00hex"
	if *edKey != key {
		*edKey = key
		*edSt = nil
	}
	if *edSt == nil {
		buf := editor.NewBuffer(doc.HexText)
		buf.SetLanguage(files.HexLanguage)
		*edSt = &editor.State{
			Buffer:         buf,
			ReadOnly:       true,
			LineNumbers:    editor.LineNumbersOff, // the offset column is the line's own name
			NoFolding:      true,
			NoAutoClose:    true,
			NoActiveLine:   true,
			NoIndentGuides: true,
		}
	}
	st := *edSt
	st.Theme = ch.HexTheme(c)
	st.Font = ui.Font{Family: ch.MonoFont, Size: sz.MonoSize}
	st.LineHeight = sz.MonoLine / sz.MonoSize
	st.DiffBase = nil // a dump has no change bars

	ui.Column(c).Fill().Grow(1).MinHeight(0).Children(func() {
		if doc.Note != "" {
			// Why an image fell back to the dump.
			hexNoteRow(c, doc.Note, tk, sz)
		}
		if doc.HexCut {
			// The labeled head (the reader's never-a-tail law belongs to
			// text; a hex dump may show its first MaxHexBytes as long as
			// the cut is said out loud).
			hexNoteRow(c, i18n.Sprintf("Showing the first %s of %s — the dump is cut here",
				files.HumanSize(git.MaxHexBytes), files.HumanSize(doc.Size)), tk, sz)
		}
		chrome.FaceBodyClipped(c, sz, func() {
			editor.View(c, st).FillWidth().Fill().Grow(1).MinHeight(0)
		}).Fill().Grow(1).MinHeight(0)
	})
}

// hexNoteRow is one faint note above the dump (a fallback reason or the
// cut line).
func hexNoteRow(c *ui.Context, text string, tk tokens.Theme, sz tokens.Metrics) {
	ui.Row(c).Height(sz.RowH).Shrink(0).FillWidth().
		Padding(0, sz.BannerPad).AlignItems(ui.Center).Children(func() {
		i18n.Text(c, text).FontSize(sz.BodySize).TextColor(tk.Faint).
			Shrink(1).MaxLines(1).MinWidth(0)
	})
}

// Banner is the truncated/binary guard pill.
func Banner(c *ui.Context, text, sub string, tk tokens.Theme, sz tokens.Metrics) {
	ui.Column(c).Fill().Grow(1).MinHeight(0).Padding(sz.BannerPad, sz.BannerPad).Children(func() {
		ui.Column(c).Shrink(0).FillWidth().
			Height(sz.RowH+sz.Small).AlignItems(ui.Center).
			Background(tk.Sunken2).Radius(sz.RadiusS).
			Border(sz.HairlineW, tk.HairlineStrong).
			PaddingX(sz.Gap).Children(func() {
			i18n.Text(c, text).FontSize(sz.BodySize).TextColor(tk.BadgeInk)
			if sub != "" {
				ui.Text(c, sub).FontSize(sz.BodySize).TextColor(tk.Muted)
			}
		})
	})
}

// StatusDocFact prints the document's media face (hex, image size); the
// plain byte size retired — the status bar doesn't need it.
func StatusDocFact(c *ui.Context, doc *files.Doc, monoFont string, tk tokens.Theme, sz tokens.Metrics) {
	var fact string
	switch doc.Media {
	case files.MediaHex:
		fact = "hex"
	case files.MediaImage:
		fact = fmt.Sprintf("%d×%d", doc.ImgW, doc.ImgH)
	default:
		return
	}
	i18n.Text(c, fact).Font(monoFont).FontSize(sz.MonoSize).
		TextColor(tk.Faint).Shrink(0).Margin(0, 0, 0, sz.XS)
}
