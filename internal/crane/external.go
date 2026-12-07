package crane

// external.go opens a definition target that lives outside the repository
// (the standard library, the module cache) as a read-only tab. The reader
// is a plain disk read; no HEAD, diff, blame or diagnostics ride on it.

import (
	"bytes"
	"os"
	"path/filepath"

	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/editor"

	"github.com/antgroup/hugescm/internal/crane/files"
	"github.com/antgroup/hugescm/internal/crane/git"
	"github.com/antgroup/hugescm/internal/crane/i18n"
	"github.com/antgroup/hugescm/internal/crane/views"
)

// externalHead is the synthetic head key of an external reader face. It
// never matches a commit, so diff/blame/HEAD lookups never claim it.
const externalHead = "external"

// repoAbsPath resolves a tab path against the repository root; an already
// absolute path (an external target) is returned untouched.
func repoAbsPath(root, path string) string {
	if path == "" || filepath.IsAbs(path) {
		return path
	}
	return filepath.Join(root, filepath.FromSlash(path))
}

// openExternalTab opens or activates abs as a read-only external tab.
func (a *App) openExternalTab(t *workspaceTab, abs string) *fileTab {
	if t == nil || abs == "" {
		return nil
	}
	for i := range t.openFiles {
		if t.openFiles[i].kind == fileCode && t.openFiles[i].path == abs {
			a.activateFileTab(t, i)
			return &t.openFiles[i]
		}
	}
	t.openFiles = append(t.openFiles, fileTab{
		kind: fileCode, path: abs, external: true, focusEd: true,
	})
	i := len(t.openFiles) - 1
	a.ensureExternalDoc(&t.openFiles[i])
	a.activateFileTab(t, i)
	return &t.openFiles[i]
}

// ensureExternalDoc reads the external file once and builds its read-only
// editor. A failure lands on the tab's face, not on the whole frame.
func (a *App) ensureExternalDoc(ft *fileTab) {
	if ft == nil || !ft.external || ft.extDoc != nil {
		return
	}
	info, err := os.Stat(ft.path)
	if err != nil {
		ft.extErr = err.Error()
		return
	}
	if info.Size() > git.MaxReaderBytes {
		ft.extErr = i18n.Sprintf("%s is %s — too large to open", ft.path, files.HumanSize(info.Size()))
		return
	}
	content, err := os.ReadFile(ft.path)
	if err != nil {
		ft.extErr = err.Error()
		return
	}
	binary := bytes.IndexByte(content, 0) >= 0
	ft.extDoc = files.NewDoc(ft.path, externalHead, content, binary, false, info.Size())
	buf := editor.NewBuffer(string(content))
	buf.SetLanguage(editor.LanguageFor(ft.path))
	ft.ed = &editor.State{Buffer: buf, ReadOnly: true}
	ft.edKey = files.Key(externalHead, ft.path)
	ft.extErr = ""
}

// externalTabBody is an external tab's face: the reader editor, read-only,
// with the language hooks still available for its own definitions/hovers.
func (a *App) externalTabBody(c *ui.Context, t *workspaceTab, ft *fileTab, tk theme, sz metrics) {
	a.ensureExternalDoc(ft)
	if ft.extErr != "" {
		a.workPane(c, tk, sz, "reader pane", func() {
			views.Banner(c, "Could not open "+filepath.Base(ft.path), ft.extErr, tk, sz)
		})
		return
	}
	a.workPane(c, tk, sz, "reader pane", func() {
		views.DocView(c, ft.extDoc, views.Params{
			Path: ft.path, Head: externalHead,
			EdState: &ft.ed, EdKey: &ft.edKey, Focus: &ft.focusEd,
			OnHover:      func(r editor.HoverRequest) { a.requestHover(t, ft.path, ft.ed, r) },
			OnDefinition: func(off int) { a.requestDefinition(t, ft.path, ft.ed, off) },
			OnReferences: func(off int) { a.requestReferences(t, ft.path, ft.ed, off) },
		}, a.filesChrome(c, t, tk, sz), tk, sz)
		t.applyPendingGoto(ft)
	})
}
