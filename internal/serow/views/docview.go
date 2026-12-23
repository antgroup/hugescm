package views

// docview.go — the Files reader's face: the guard states, the image and
// hex surfaces, and the editor/markdown seats. The app owns the chrome
// (pane card, themes, skeleton, notes) and injects it through Chrome;
// this package owns the face dispatch and watchers over a files.Doc.

import (
	"fmt"
	"slices"
	"strings"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/editor"

	"github.com/antgroup/hugescm/internal/serow/chrome"
	"github.com/antgroup/hugescm/internal/serow/files"
	"github.com/antgroup/hugescm/internal/serow/git"
	"github.com/antgroup/hugescm/internal/serow/i18n"
	"github.com/antgroup/hugescm/internal/serow/tokens"
)

// Restore is one file's saved caret and scroll, applied once.
type Restore struct {
	Line, Col int
	ScrollY   float32
}

// Guard names the reader's pre-doc states, folded app-side from the
// tree-head probe. GuardNone paints the doc face.
type Guard uint8

const (
	GuardNone Guard = iota
	// GuardHeadBusy is a tree-head probe in flight: bare paper until its
	// window closes, so a fast probe never flashes the skeleton.
	GuardHeadBusy
	// GuardUnborn is an unborn repository with no worktree doc.
	GuardUnborn
	// GuardHeadFailed is a failed tree-head probe; the banner carries why.
	GuardHeadFailed
)

// Params are the reader's per-frame facts the caller resolves.
type Params struct {
	Path string
	Head string
	// Guard outranks any doc: a busy, unborn or failed head probe paints
	// its own face instead.
	Guard Guard
	// Preview renders the doc as markdown instead of the source editor.
	Preview bool
	// ReadOnly marks a viewer face; only a viewer says "empty file".
	ReadOnly bool

	// Editor is the app-built face state (see the app's prepareDocEditor).
	// A nil state with no guard paints the read guards instead.
	Editor *editor.State
	// Focus takes the keyboard this frame; the app clears its one-shot
	// flag once the editor face lands.
	Focus bool
	// Restore puts the keyboard back on the editor after a remade view
	// while the editor had it, unless the app says a float or dialog
	// owns it now.
	Restore bool

	// OnHover and OnDefinition are the app's language-server hooks; nil
	// leaves the editor's own diagnostics-only behaviour. OnCompletion
	// asks for the completions at the caret.
	OnHover      func(editor.HoverRequest)
	OnDefinition func(offset int)
	OnCompletion func(editor.CompletionRequest)
	// OnReferences takes Shift+F12 at the caret, which the editor does
	// not map itself.
	OnReferences func(offset int)
	// OnInput sees the editor's input before the editor does, for the
	// app's own triggers (signature help's "(" and ",").
	OnInput func(ev ui.InputEvent)
	// OnEditorBox hears the editor element's window box, as the last
	// frame laid it out, for app floats anchored at the caret.
	OnEditorBox func(box ui.Rect)
	// OnPointerMove hears the pointer inside the editor (element-box
	// DIPs); the app keeps it so a context-menu verb can retry at the
	// pointer when the caret is stale.
	OnPointerMove func(x, y float32)
	// OnEditorPaint paints app overlays over the editor after its own
	// paint, in the window's coordinates, with the editor's box.
	OnEditorPaint func(p *ui.Painter, box ui.Rect)
}

// Chrome is the app-side rendering the reader faces ride on.
type Chrome struct {
	MonoFont string
	// Minimap mounts the document minimap beside the editor.
	Minimap bool
	// CodeTheme is the source editor's theme for the current appearance.
	CodeTheme func() *editor.Theme
	// HexTheme is the hex clone (codeTheme's base + the five byte colours).
	HexTheme func() *editor.Theme
	// Skeleton is the loading face.
	Skeleton func()
	// SkeletonDue reports whether a doc-less face has waited long enough
	// for the skeleton. A read that lands sooner paints its text first,
	// so opening a file never flashes the loading bars.
	SkeletonDue func(key string) bool
	// Markdown renders the doc's text as the markdown face; path is the
	// doc's own path (images resolve against its directory).
	Markdown func(path, text string)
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

// DocView renders the reader's guard states and its editor face. The app
// owns the face editor's lifecycle (the buffer, the reset-on-key-change
// rule, the session caret) and hands the built state in p.Editor.
func DocView(doc *files.Doc, p Params, ch Chrome, tk tokens.Theme, sz tokens.Metrics) {
	key := files.Key(p.Head, p.Path)
	if docGuardFace(key, p.Guard, ch, tk, sz) {
		return
	}
	if doc == nil {
		// A code tab whose editor is already keyed for this file at this
		// HEAD keeps its face: a dropped doc cache (the status refresh
		// after a save) must not blank the editor for a skeleton frame.
		if p.Editor == nil {
			docReadPendingFace(key, ch, tk, sz)
			return
		}
	} else if docViewFace(doc, p, ch, tk, sz) {
		return
	}
	st := p.Editor
	if st == nil {
		// The app builds every editor seat; a nil state past the guards
		// means the read has not landed yet.
		if ch.SkeletonDue == nil || ch.SkeletonDue(key) {
			ch.Skeleton()
		}
		return
	}
	editorFace(st, doc, p, ch, sz)
}

// docGuardFace paints the reader's pre-doc guard state; false means the
// doc face takes the frame.
func docGuardFace(key string, guard Guard, ch Chrome, tk tokens.Theme, sz tokens.Metrics) bool {
	switch guard {
	case GuardHeadBusy:
		// The head probe is in flight: paint the bare reader paper until
		// its window closes, so a fast probe never flashes the skeleton.
		if ch.SkeletonDue == nil || ch.SkeletonDue(key) {
			ch.Skeleton()
		}
		return true
	case GuardUnborn:
		// The unborn repo's place-holder stands only when there is no
		// worktree doc: a freshly init'd repository still reads its files.
		chrome.FlatNote(tk, sz, "No commits yet", s.Transparent)
		return true
	case GuardHeadFailed:
		// The head probe failed; the banner carries the reason.
		chrome.FlatNote(tk, sz, "The committed tree could not be read", s.Transparent)
		return true
	}
	return false
}

// docReadPendingFace paints the doc-less read state: an error note once
// failed, else the bare paper until the skeleton is due.
func docReadPendingFace(key string, ch Chrome, tk tokens.Theme, sz tokens.Metrics) {
	if ch.ReadFailed(key) {
		// The failed read already has its banner; stop blank until retry.
		chrome.FlatNote(tk, sz, "The file's content could not be read", s.Transparent)
		return
	}
	// The read may still land this window; paint the paper alone
	// and let a slow load ask for the skeleton.
	if ch.SkeletonDue == nil || ch.SkeletonDue(key) {
		ch.Skeleton()
	}
}

// docViewFace paints the non-editor document faces (image, hex, banner,
// empty note, markdown preview); false leaves the source editor.
func docViewFace(doc *files.Doc, p Params, ch Chrome, tk tokens.Theme, sz tokens.Metrics) bool {
	if doc.Media == files.MediaImage && doc.Img != nil {
		// The decoded image fills the reader face.
		imageFace(doc, tk, sz)
		return true
	}
	if doc.Media == files.MediaHex && doc.HexText != "" {
		// The hex dump uses the app-built editor state.
		hexFace(doc, p.Editor, ch, tk, sz)
		return true
	}
	if doc.Truncated {
		Banner(i18n.Sprintf("This file is %s — too large to display", files.HumanSize(doc.Size)),
			i18n.T("Showing files up to 10 MB"), tk, sz)
		return true
	}
	if doc.Binary {
		Banner(i18n.Sprintf("Binary file — %s", files.HumanSize(doc.Size)), "", tk, sz)
		return true
	}
	if len(doc.Lines) == 0 && p.ReadOnly {
		// The empty-file note stays only on read-only faces.
		ui.Row().Style(s.Width(s.Fill), s.Padding(sz.Mid, sz.BannerPad)).Children(func() {
			i18n.Text("— empty file —").Style(s.FontSize(sz.BodySize), s.TextColor(tk.Faint))
		})
		return true
	}
	// The preview seat renders markdown; the source tab takes the editor.
	if p.Preview {
		ch.Markdown(p.Path, strings.Join(doc.Lines, "\n"))
		return true
	}
	return false
}

// editorFace applies the per-frame ride-alongs (hooks, theme, font,
// change bars) and mounts the editor with its Find References chord and
// restored keyboard.
func editorFace(st *editor.State, doc *files.Doc, p Params, ch Chrome, sz tokens.Metrics) {
	// The language-server hooks ride the state each frame; a nil hook
	// turns the editor's own pointer hover off.
	st.OnHover, st.OnDefinition = p.OnHover, p.OnDefinition
	st.OnCompletion = p.OnCompletion
	// The configurable verbs override the editor's default keys.
	st.Bindings = ch.EditorBindings
	// The theme and change bars come from the theme and HEAD's text.
	ct := ch.CodeTheme()
	st.Theme = ct
	SyncDiagnosticGutter(st, ct)
	if doc != nil {
		if doc.DiffBase != "" {
			st.DiffBase = editor.NewBuffer(doc.DiffBase)
		} else {
			st.DiffBase = nil
		}
	}
	// The metric ride-along keeps rows at the mono line.
	st.Font = editor.Font{Family: ch.MonoFont, Size: sz.MonoSize}
	st.LineHeight = sz.MonoLine / sz.MonoSize
	// Depth-colored brackets and persistent fold markers make nested
	// code easier to scan; the scope headers stick to the top by default.
	st.BracketColors = true
	st.KeepFoldMarkers = true
	chrome.FaceBodyClipped(sz, func() {
		mount := func(ed ui.Element) {
			if p.OnEditorBox != nil || p.OnEditorPaint != nil {
				// Paint-time: the element's own rect this frame, which the
				// caret rects state reports are expressed against.
				ed.DrawOver(func(painter *ui.Painter, r ui.Rect) {
					if p.OnEditorBox != nil {
						p.OnEditorBox(r)
					}
					if p.OnEditorPaint != nil {
						p.OnEditorPaint(painter, r)
					}
				})
			}
			if p.OnPointerMove != nil {
				ed.OnPointerMove(p.OnPointerMove)
			}
			// One observer hears the chord and the app's input triggers:
			// mygo keeps one observer per element, so they share it.
			if p.OnInput != nil || (p.OnReferences != nil && ch.ReferencesKey != ui.KeyUnknown) {
				// Find References is unmapped in the editor; watching its input
				// takes the chord without touching the editing keys.
				ed.ObserveInput(func(ev ui.InputEvent) {
					if p.OnInput != nil {
						p.OnInput(ev)
					}
					if p.OnReferences != nil && ev.Kind == ui.InputKeyDown && ev.Mods == ch.ReferencesMods && ev.Key == ch.ReferencesKey {
						p.OnReferences(st.Buffer.Offset(ui.Untrack(st.CursorPos)))
					}
				})
			}
			// The editable face lands with the keyboard on tab open; a later
			// frame remakes the view, which holds no focus, so the editor's
			// own flag puts the keyboard back while it had it.
			if p.Focus {
				ed.Focus()
			} else if p.Restore && st.Focused() {
				ed.Focus()
			}
		}
		if ch.Minimap {
			// The minimap stands beside the editor on the same paper; its
			// rows follow the buffer's look and scroll with the editor.
			ui.Row().Style(s.Width(s.Fill), s.Height(s.Fill), s.Grow(1), s.MinHeight(0)).Children(func() {
				ed := editor.View(st).Style(s.Width(s.Fill), s.Height(s.Fill), s.Grow(1), s.MinWidth(0), s.MinHeight(0))
				mount(ed)
				editor.Minimap(st).Style(s.Width(editorMinimapW), s.Height(s.Fill), s.NoShrink(true))
			})
			return
		}
		ed := editor.View(st).Style(s.Width(s.Fill), s.Height(s.Fill), s.Grow(1), s.MinHeight(0))
		mount(ed)
	}).Style(s.Width(s.Fill), s.Grow(1), s.MinHeight(0))
}

// SyncDiagnosticGutter mirrors the editor's diagnostics into gutter
// icons with their messages as tooltips: one mark per line, colored and
// shaped by the worst severity there. The editor remaps diagnostics over
// edits, so the marks follow the current diagnostics and line positions.
// It reports whether the marks changed, so a retained editor refreshes.
func SyncDiagnosticGutter(st *editor.State, ct *editor.Theme) bool {
	ds := st.Diagnostics()
	if len(ds) == 0 || st.Buffer == nil || ct == nil {
		if len(st.GutterMarks) > 0 {
			st.GutterMarks = nil
			return true
		}
		return false
	}
	type lineInfo struct {
		sev  editor.Severity
		msgs []string
	}
	byLine := make(map[int]*lineInfo, len(ds))
	for _, d := range ds {
		line := st.Buffer.Pos(d.Start).Line
		info := byLine[line]
		if info == nil {
			info = &lineInfo{sev: d.Severity}
			byLine[line] = info
		} else if d.Severity < info.sev {
			info.sev = d.Severity
		}
		if d.Message != "" && !slices.Contains(info.msgs, d.Message) {
			info.msgs = append(info.msgs, d.Message)
		}
	}
	lines := make([]int, 0, len(byLine))
	for line := range byLine {
		lines = append(lines, line)
	}
	slices.Sort(lines)
	marks := make([]editor.GutterMark, 0, len(lines))
	for _, line := range lines {
		info := byLine[line]
		icon := editor.GutterDot
		switch info.sev {
		case editor.SeverityError:
			icon = editor.GutterError
		case editor.SeverityWarning:
			icon = editor.GutterWarning
		case editor.SeverityInfo, editor.SeverityHint:
			icon = editor.GutterInfo
		}
		marks = append(marks, editor.GutterMark{
			Line:    line,
			Color:   ct.SeverityColor(info.sev),
			Icon:    icon,
			Tooltip: strings.Join(info.msgs, "\n"),
		})
	}
	if sameGutterMarks(st.GutterMarks, marks) {
		return false
	}
	st.GutterMarks = marks
	return true
}

// sameGutterMarks reports whether two gutter mark sets paint alike.
func sameGutterMarks(a, b []editor.GutterMark) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

// editorMinimapW is the minimap column's width beside the editor.
const editorMinimapW = 86

// imageFace draws the decoded image on the reader's own paper (tk.Sunken,
// the editor face's background), rounded and clipped like the editor
// canvas: fit down, centered, transparent pixels blending with the paper.
func imageFace(doc *files.Doc, tk tokens.Theme, sz tokens.Metrics) {
	ui.Box().Style(s.Width(s.Fill), s.Height(s.Fill), s.Grow(1), s.MinHeight(0), s.Background(tk.Sunken), s.Radius(sz.BlockRadius), s.Overflow(s.Clip)).
		Draw(func(p *ui.Painter, r ui.Rect) {
			dst, ok := files.FitImageRect(r, doc.ImgW, doc.ImgH, sz.BannerPad)
			if !ok {
				return
			}
			p.ImageRegion(doc.Img, ui.Rect{}, dst, ui.ImageOptions{})
		})
}

// hexFace mounts the app-built hex viewer on the reader face. The state
// is built and reset app-side (the reader's E1 rule), so a new binary
// never inherits the last one's scroll; the theme is the hex clone.
func hexFace(doc *files.Doc, st *editor.State, ch Chrome, tk tokens.Theme, sz tokens.Metrics) {
	if st == nil {
		return // the app builds the hex seat with the doc
	}
	st.Theme = ch.HexTheme()
	st.Font = editor.Font{Family: ch.MonoFont, Size: sz.MonoSize}
	st.LineHeight = sz.MonoLine / sz.MonoSize
	st.DiffBase = nil // a dump has no change bars

	ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill), s.Grow(1), s.MinHeight(0)).Children(func() {
		if doc.Note != "" {
			// Why an image fell back to the dump.
			hexNoteRow(doc.Note, tk, sz)
		}
		if doc.HexCut {
			// The labeled head (the reader's never-a-tail law belongs to
			// text; a hex dump may show its first MaxHexBytes as long as
			// the cut is said out loud).
			hexNoteRow(i18n.Sprintf("Showing the first %s of %s — the dump is cut here",
				files.HumanSize(git.MaxHexBytes), files.HumanSize(doc.Size)), tk, sz)
		}
		chrome.FaceBodyClipped(sz, func() {
			editor.View(st).Style(s.Width(s.Fill), s.Height(s.Fill), s.Grow(1), s.MinHeight(0))
		}).Style(s.Width(s.Fill), s.Grow(1), s.MinHeight(0))
	})
}

// hexNoteRow is one faint note above the dump (a fallback reason or the
// cut line).
func hexNoteRow(text string, tk tokens.Theme, sz tokens.Metrics) {
	ui.Row().Style(s.Height(sz.RowH), s.NoShrink(true), s.Width(s.Fill), s.Padding(0, sz.BannerPad), s.Align(s.Center)).Children(func() {
		i18n.Text(text).Style(s.FontSize(sz.BodySize), s.TextColor(tk.Faint), s.Shrink(1), s.MaxLines(1), s.MinWidth(0))
	})
}

// Banner is the truncated/binary guard pill.
func Banner(text, sub string, tk tokens.Theme, sz tokens.Metrics) {
	ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill), s.Grow(1), s.MinHeight(0), s.Padding(sz.BannerPad, sz.BannerPad)).Children(func() {
		ui.Column().Style(s.NoShrink(true), s.Width(s.Fill), s.Height(sz.RowH+sz.Small), s.Align(s.Center), s.Background(tk.Sunken2), s.Radius(sz.RadiusS), s.BorderWidth(sz.HairlineW), s.BorderColor(tk.HairlineStrong), s.Padding(0, sz.Gap, 0, sz.Gap)).Children(func() {
			i18n.Text(text).Style(s.FontSize(sz.BodySize), s.TextColor(tk.BadgeInk))
			if sub != "" {
				ui.Text(sub).Style(s.FontSize(sz.BodySize), s.TextColor(tk.Muted))
			}
		})
	})
}

// StatusDocFact prints the document's media face (hex, image size); the
// plain byte size retired — the status bar doesn't need it.
func StatusDocFact(doc *files.Doc, monoFont string, tk tokens.Theme, sz tokens.Metrics) {
	var fact string
	switch doc.Media {
	case files.MediaHex:
		fact = "hex"
	case files.MediaImage:
		fact = fmt.Sprintf("%d×%d", doc.ImgW, doc.ImgH)
	default:
		return
	}
	i18n.Text(fact).Style(s.Font(monoFont), s.FontSize(sz.MonoSize), s.TextColor(tk.Faint), s.NoShrink(true), s.Margin(0, 0, 0, sz.XS))
}
