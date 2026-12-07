package crane

// files_pane.go renders the Files main face and the shared text reader,
// including markdown links and hover cards.

import (
	"path/filepath"
	"strings"

	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/editor"
	"github.com/egoist/mygo/ui/markdown"

	"github.com/antgroup/hugescm/internal/crane/chrome"
	"github.com/antgroup/hugescm/internal/crane/files"
	"github.com/antgroup/hugescm/internal/crane/git"
	"github.com/antgroup/hugescm/internal/crane/views"
)

// filesPane shows the committed blob's reader.
func (a *App) filesPane(c *ui.Context, tk theme, sz metrics) {
	t := a.tab()
	path := t.selPath
	head, unborn, headBusy := t.treeHeadState()
	a.wantTreeHead(t)
	a.wantReader(t, path)
	doc := t.readerSnapshot(head, path)
	busy := t.readerBusyNow()

	// No pick: the empty voice inside the working pane card.
	if path == "" {
		rows, loaded, _, _ := t.treeListing("")
		emptyTree := loaded && len(rows) == 0
		if unborn && emptyTree {
			// The main pane speaks the next step; the list column keeps the fact.
			a.workPane(c, tk, sz, "reader pane", func() {
				chrome.EmptyPrompt(c, tk, sz, "Make the first commit",
					func() { a.emptyOpenChanges(c, t, tk, sz) })
			})
		} else {
			a.workPane(c, tk, sz, "reader pane", func() {
				chrome.EmptyPrompt(c, tk, sz, "No file selected", nil)
			})
		}
		return
	}
	// The reader rides the working pane card; the header moved to the status
	// bar and tab row.
	a.workPane(c, tk, sz, "reader pane", func() {
		a.readerBody(c, t, path, head, doc, busy, unborn, headBusy, tk, sz)
	})
}

// readerBody is the fallback reader over the tab's single cache.
func (a *App) readerBody(c *ui.Context, t *workspaceTab, path, head string, doc *files.Doc, busy, unborn, headBusy bool, tk theme, sz metrics) {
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
	views.DocView(c, doc, views.Params{
		Path: path, Head: head, Busy: busy, Unborn: unborn, HeadBusy: headBusy,
		HeadFailed: t.treeHeadFailedNow(),
		Preview:    doc != nil && doc.Markdown,
		EdState:    &t.readerEditor, EdKey: &t.readerListKey, Saved: &t.readerSavedVer,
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
	}, a.filesChrome(c, t, tk, sz), tk, sz)
	// The caret line's blame rides the editor state DocView just built.
	a.blameTick(t, path, head, t.readerEditor, readerBlameCan(t, doc, head, path))
	t.noteReaderBase(doc)
	t.applyReaderDraftTo(path, t.readerListKey)
}

// readerMarkdownText is the preview's one builder.
func (a *App) readerMarkdownText(c *ui.Context, t *workspaceTab, text string, tk theme, sz metrics) {
	a.mu.Lock()
	if a.mdOptions == nil || a.mdDark != c.Theme().Dark {
		a.mdOptions = &markdown.Options{
			Theme:  readerMdTheme(c.Theme(), tk, sz),
			OnLink: a.mdLink,
		}
		// YAML/TOML front matter reads as its own collapsed block instead
		// of a rule and a heading; the parser only takes a closed fence.
		a.mdOptions.EnableFrontmatter()
		a.mdDark = c.Theme().Dark
	}
	opts := a.mdOptions
	a.mu.Unlock()
	ui.Column(c).Fill().Grow(1).MinHeight(0).Children(func() {
		ui.Scroll(c).Fill().Grow(1).MinHeight(0).Children(func() {
			// The markdown face uses the same breathing as the editor faces.
			chrome.FaceBody(c, sz, func() {
				markdown.View(c, text, opts)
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
func (a *App) mdLink(url string) {
	if url == "" || strings.HasPrefix(url, "#") {
		return // heading jumps are not wired yet
	}
	if _, _, ok := strings.Cut(url, ":"); ok {
		a.openExternalURL(url)
		return // the shared policy drops anything outside http/https/mailto
	}
	// A file-relative link may carry an anchor; the path is what opens.
	if i := strings.IndexByte(url, '#'); i >= 0 {
		url = url[:i]
	}
	if url == "" {
		return
	}
	t := a.tab()
	if t == nil {
		return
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
		return // nothing to resolve against
	}
	// Resolve relative paths against the doc's directory. A link that
	// climbs out of the repository does nothing.
	target := filepath.Clean(filepath.Join(filepath.Dir(base), url))
	if git.RepoPathEscapes(target) {
		return
	}
	if inTab {
		// VS Code's preview follows a relative link into its own file tab:
		// an open target is reused, and markdown keeps its source+preview
		// pair. The Files reader keeps its selection face instead.
		a.openCodeTab(t, target)
		return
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
}

// hoverMarkdown renders a language server's Markdown hover inside the
// editor card, using the reader's markdown theme.
func (a *App) hoverMarkdown(c *ui.Context, text string) {
	tk := tokens(c.Theme().Dark)
	sz := sizes()
	opts := &markdown.Options{Theme: readerMdTheme(c.Theme(), tk, sz)}
	ui.Column(c).MaxWidth(720).Children(func() {
		markdown.View(c, text, opts)
	})
}
