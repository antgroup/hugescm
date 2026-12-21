package serow

// editor_wire.go is the editor form tab band's wiring point: it turns the
// tab's open files into the package's chip rows and hands the band its
// state and verbs. The buffer, save baseline, dirty computation and tab
// state stay in the app.

import (
	"github.com/antgroup/hugescm/internal/serow/files"
	"github.com/antgroup/hugescm/internal/serow/ui/editor"
)

// editorTabBand renders the editor form's chip row in the title band.
func (a *App) editorTabBand(t *workspaceTab, tk theme, sz metrics) {
	if t == nil || len(t.openFiles) == 0 {
		return
	}
	tabs := make([]editor.Tab, len(t.openFiles))
	for i := range t.openFiles {
		ft := &t.openFiles[i]
		tab := editor.Tab{
			Ident: fileTabIdent(ft),
			Label: t.fileTabLabel(ft),
			Dirty: ft.dirty(),
		}
		if (ft.kind == fileCode || ft.kind == filePreview) && files.MarkdownQualifier(ft.path) {
			tab.Markdown = true
			tab.PreviewLabel = markdownPreviewVerb(t.markdownPreviewOpen(ft.path))
		}
		tabs[i] = tab
	}
	editor.TabBand(editor.Chrome{Theme: tk, Metrics: sz}, editor.Host{
		Tabs:   tabs,
		Active: &t.activeFile,
		Scroll: &t.stripSc,
		Reveal: &t.stripRevealed,
		NewFile: func() {
			a.openUntitledTab(t)
			a.invalidate()
		},
		Activate: func(i int) { a.activateFileTab(t, i) },
		Close:    func(i int) { a.requestCloseFileTab(t, i) },
		TogglePreview: func(i int) {
			if i < 0 || i >= len(t.openFiles) {
				return
			}
			a.toggleMarkdownPreview(t, t.openFiles[i].path)
		},
		CanOpenInNewWindow: func(i int) bool {
			return i >= 0 && i < len(t.openFiles) && a.fileTabAbsPath(t, &t.openFiles[i]) != ""
		},
		OpenInNewWindow: func(i int) {
			if i < 0 || i >= len(t.openFiles) {
				return
			}
			a.openFileInNewWindow(a.fileTabAbsPath(t, &t.openFiles[i]))
		},
	})
}

// conflictDialog presents the save baseline's refusal. The conflict state
// and its overwrite/reload actions stay in saveconflict.go.
func (a *App) conflictDialog(sc *saveConflict, answer func(editor.ConflictAnswer)) {
	editor.ConflictDialog(a.saveConflict.open, sc.path, answer)
}
