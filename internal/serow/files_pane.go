package serow

// files_pane.go renders the Files main face and the shared text reader,
// including markdown links and hover cards.

import (
	"context"
	"os"
	"path/filepath"
	"strings"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/editor"
	"github.com/egoist/mygo/ui/markdown"

	"github.com/antgroup/hugescm/internal/serow/chrome"
	"github.com/antgroup/hugescm/internal/serow/files"
	"github.com/antgroup/hugescm/internal/serow/git"
	"github.com/antgroup/hugescm/internal/serow/views"
)

// filesPane shows the committed blob's reader.
func (a *App) filesPane(tk theme, sz metrics) {
	t := a.tab()
	path := t.selPath
	_, unborn, _ := t.treeHeadState()
	a.wantTreeHead(t)
	a.wantReader(t, path)

	// No pick: the empty voice inside the working pane card.
	if path == "" {
		rows, loaded, _, _ := t.treeListing("")
		emptyTree := loaded && len(rows) == 0
		if unborn && emptyTree {
			// The main pane speaks the next step; the list column keeps the fact.
			a.workPane(tk, sz, "reader pane", func() {
				chrome.EmptyPrompt(tk, sz, "Make the first commit",
					func() { a.emptyOpenChanges(t, tk, sz) })
			})
		} else {
			a.workPane(tk, sz, "reader pane", func() {
				chrome.EmptyPrompt(tk, sz, "No file selected", nil)
			})
		}
		return
	}
	// The reader rides the working pane card; the header moved to the status
	// bar and tab row. A doc landing repaints the face through paneVer.
	a.workPane(tk, sz, "reader pane", func() {
		ui.DynamicOn(t.paneVer.Get, func(int) {
			head, unborn, headBusy := t.treeHeadState()
			a.wantTreeHead(t)
			a.wantReader(t, path)
			doc := t.readerSnapshot(head, path)
			busy := t.readerBusyNow()
			a.readerBody(t, path, head, doc, busy, unborn, headBusy, tk, sz)
		})
	})
}

// readerBody is the fallback reader over the tab's single cache.
func (a *App) readerBody(t *workspaceTab, path, head string, doc *files.Doc, busy, unborn, headBusy bool, tk theme, sz metrics) {
	// A deleted file still has its recovered reader draft: build the
	// editor from it so the user can see and save the text.
	if doc == nil && t.readerEditor == nil && t.pendingReaderDraft != nil &&
		t.pendingReaderPath == path && head != "" && !unborn && !busy &&
		t.readerFailedKey() == files.Key(head, path) {
		text := *t.pendingReaderDraft
		t.pendingReaderDraft, t.pendingReaderBase = nil, ""
		buf := editor.NewBuffer("")
		buf.Set(text)
		buf.SetLanguage(editor.LanguageFor(path))
		t.readerEditor = &editor.State{Buffer: buf}
		t.readerListKey = files.Key(head, path)
		t.readerBase, t.readerBaseKey = git.MissingStamp, t.readerListKey
	}
	ch := a.filesChrome(t, tk, sz)
	preview := doc != nil && doc.Markdown
	guard := docGuard(doc, head, unborn, headBusy, t.treeHeadFailedNow())
	// A guard face paints instead of the editor, so the seat is not built
	// under it (the HEAD it would key on has not settled).
	var ed *editor.State
	if !preview && guard == views.GuardNone {
		ed = prepareDocEditor(editorSeat{&t.readerEditor, &t.readerListKey, &t.readerSavedVer}, doc, head, path, ch.Restore)
	}
	views.DocView(doc, views.Params{
		Path: path, Head: head,
		Guard:   guard,
		Preview: preview,
		Editor:  ed,
		Restore: !a.overlayTakesKeyboard(),
		OnHover: func(r editor.HoverRequest) {
			if t.readerEditor != nil {
				a.requestHover(t, path, t.readerEditor, r)
			}
		},
		OnDefinition: func(off int) {
			if t.readerEditor != nil {
				a.requestDefinition(t, path, t.readerEditor, off)
			}
		},
		OnReferences: func(off int) {
			if t.readerEditor != nil {
				a.requestReferences(t, path, t.readerEditor, off)
			}
		},
		OnPointerMove: func(x, y float32) { t.noteEditorPointer(t.readerEditor, x, y) },
		OnInput:       func(ev ui.InputEvent) { t.noteEditorInput(t.readerEditor, ev) },
		OnEditorPaint: func(p *ui.Painter, box ui.Rect) { a.paintBlameColumn(t, t.readerEditor, tk, p, box) },
	}, ch, tk, sz)
	// The file's blame column rides the editor state prepareDocEditor built.
	a.blameTick(t, path, head, t.readerEditor, readerBlameCan(t, doc, head, path))
	t.noteReaderBase(doc)
	t.applyReaderDraftTo(path, t.readerListKey)
}

// readerMarkdownText is the preview's one builder.
func (a *App) readerMarkdownText(t *workspaceTab, path, text string, tk theme, sz metrics) {
	c := ui.Current()
	dark := bodyDark(c)
	// Images resolve against the shown file's directory, read from the
	// worktree; a new file gets its own loader (and image cache).
	base := a.readerImageBase(t, path)
	a.mu.Lock()
	if a.mdOptions == nil || a.mdDark != dark || a.mdBase != base {
		a.mdOptions = &markdown.Options{
			Theme:  readerMdTheme(bodyTheme(c), tk, sz),
			OnLink: a.mdLink,
		}
		if base != "" {
			a.mdOptions.LoadImage = repoImageLoader(base)
		}
		// YAML/TOML front matter reads as its own collapsed block instead
		// of a rule and a heading; the parser only takes a closed fence.
		a.mdOptions.EnableFrontmatter()
		a.mdDark = dark
		a.mdBase = base
	}
	opts := a.mdOptions
	a.mu.Unlock()
	ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill), s.Grow(1), s.MinHeight(0)).Children(func() {
		// The preview tab keeps its own seat's scroll; the Files reader's
		// preview resets when the shown file moves.
		sc := &t.readerMdSc
		if ft := t.activeFileTab(); ft != nil && ft.kind == filePreview && ft.path == path {
			if ft.previewSc == nil {
				ft.previewSc = ui.NewScrollState()
			}
			sc = ft.previewSc
		} else {
			faceScroll(&t.readerMdSc, &t.readerMdFor, path)
		}
		ui.ScrollView().Style(s.Width(s.Fill), s.Height(s.Fill), s.Grow(1), s.MinHeight(0)).TrackScroll(sc).Children(func() {
			// The markdown face uses the same breathing as the editor faces.
			chrome.FaceBody(sz, func() {
				markdown.View(text, opts)
			})
		})
	})
}

// readerMdTheme re-feeds the reader's type, code and ink slots.
func readerMdTheme(th *ui.Theme, tk theme, sz metrics) *markdown.Theme {
	mt := markdown.DefaultTheme(th)
	// The reader uses the app's body size and line ratio; headings scale
	// from it.
	mt.FontSize = sz.BodySize
	mt.LineHeight = sz.BodyLine / sz.BodySize
	// Code uses the editor's mono family and line ratio.
	mt.CodeFont = diffFont
	mt.CodeSize = sz.MonoSize / sz.BodySize
	mt.CodeLineHeight = sz.MonoLine / sz.MonoSize
	// Both code washes cite the codeBg token directly.
	mt.CodeBackground = tk.CodeBg
	mt.CodeBlockBackground = tk.CodeBg
	return mt
}

// mdLink opens schemes in the system and relative paths in the reader.
// It returns true when it takes the click; a bare #anchor defers to the
// markdown view's own heading scroll.
func (a *App) mdLink(url string) bool {
	if url == "" {
		return true
	}
	if strings.HasPrefix(url, "#") {
		return false
	}
	if _, _, ok := strings.Cut(url, ":"); ok {
		a.openExternalURL(url)
		return true // the shared policy drops anything outside http/https/mailto
	}
	// A file-relative link may carry an anchor; the path is what opens.
	if i := strings.IndexByte(url, '#'); i >= 0 {
		url = url[:i]
	}
	if url == "" {
		return true
	}
	t := a.tab()
	if t == nil {
		return true
	}
	// The preview tab owns the link while it is the face. Its source may
	// be live (no reader doc), so the tab's path is the reliable base.
	base, inTab := "", false
	if ft := t.activeFileTab(); ft != nil && ft.kind == filePreview {
		base, inTab = ft.path, true
	}
	if base == "" {
		t.mu.Lock()
		if d := t.readerDoc; d != nil {
			base = d.Path
		}
		t.mu.Unlock()
	}
	if base == "" {
		return true // nothing to resolve against
	}
	// Resolve relative paths against the doc's directory. A link that
	// climbs out of the repository does nothing.
	target := filepath.Clean(filepath.Join(filepath.Dir(base), url))
	if git.RepoPathEscapes(target) {
		return true
	}
	if inTab {
		// VS Code's preview follows a relative link into its own file tab:
		// an open target is reused, and markdown keeps its source+preview
		// pair. The Files reader keeps its selection face instead.
		a.openCodeTab(t, target)
		return true
	}
	a.parkReaderEdits(t, target)
	t.mu.Lock()
	moved := t.selPath != target
	t.selPath = target
	if moved {
		t.fileHistPath, t.fileHistSel, t.fileHistPatchOpen = "", "", false
	}
	t.mu.Unlock()
	a.invalidate()
	return true
}

// readerImageBase is the directory markdown images resolve against: the
// shown file's directory, repo-relative or absolute.
func (a *App) readerImageBase(t *workspaceTab, path string) string {
	if path == "" {
		return ""
	}
	if filepath.IsAbs(path) {
		return filepath.Dir(path)
	}
	if t == nil || t.root == "" {
		return ""
	}
	return filepath.Join(t.root, filepath.Dir(path))
}

// repoImageLoader loads an image relative to base, refusing absolute paths
// and anything that climbs out of base. Remote URLs never load: the reader
// does not fetch the network.
func repoImageLoader(base string) func(context.Context, string) (ui.ImageSource, error) {
	load := markdown.FileImages(base)
	return func(ctx context.Context, url string) (ui.ImageSource, error) {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		if !imageURLWithin(base, url) {
			return nil, os.ErrNotExist
		}
		return load(ctx, url)
	}
}

func imageURLWithin(base, url string) bool {
	if strings.Contains(url, "://") || strings.HasPrefix(url, "data:") {
		return false
	}
	p := strings.TrimPrefix(url, "file:")
	if p == "" || filepath.IsAbs(p) {
		return false
	}
	full := filepath.Clean(filepath.Join(base, filepath.FromSlash(p)))
	rel, err := filepath.Rel(base, full)
	if err != nil {
		return false
	}
	return rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator))
}

// hoverMarkdown renders a language server's Markdown hover inside the
// editor card, using the reader's markdown theme.
func (a *App) hoverMarkdown(text string) {
	c := ui.Current()
	tk := tokens(bodyDark(c))
	sz := sizes()
	opts := &markdown.Options{Theme: readerMdTheme(bodyTheme(c), tk, sz)}
	ui.Column().Style(s.MaxWidth(720)).Children(func() {
		markdown.View(text, opts)
	})
}
