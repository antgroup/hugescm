package crane

// editor_wire.go is the editor form tab band's wiring point: it turns the
// tab's open files into the package's chip rows and hands the band its
// state and verbs. The buffer, save baseline, dirty computation and tab
// state stay in the app.

import (
	"fmt"
	"strings"

	"github.com/antgroup/hugescm/internal/crane/files"
	"github.com/antgroup/hugescm/internal/crane/i18n"
	editorui "github.com/antgroup/hugescm/internal/crane/ui/editor"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/editor"
)

// editorTabBand renders the editor form's chip row in the title band.
func (a *App) editorTabBand(c *ui.Context, t *workspaceTab, tk theme, sz metrics) {
	if t == nil || len(t.openFiles) == 0 {
		return
	}
	tabs := make([]editorui.Tab, len(t.openFiles))
	for i := range t.openFiles {
		ft := &t.openFiles[i]
		tab := editorui.Tab{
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
	editorui.TabBand(c, editorui.Chrome{Theme: tk, Metrics: sz}, editorui.Host{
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
	})
}

// conflictDialog presents the save baseline's refusal. The conflict state
// and its overwrite/reload actions stay in saveconflict.go.
func (a *App) conflictDialog(c *ui.Context, path string) int {
	return editorui.ConflictDialog(c, &a.saveConflictOpen, path)
}

// diagnosticsFact is the status bar's error/warning count for one editor.
func (a *App) diagnosticsFact(c *ui.Context, st *editor.State, tk theme, sz metrics) {
	if st == nil {
		return
	}
	errs, warns := 0, 0
	for _, d := range st.Diagnostics() {
		switch d.Severity {
		case editor.SeverityError:
			errs++
		case editor.SeverityWarning:
			warns++
		}
	}
	if errs+warns == 0 {
		return
	}
	var parts []string
	if errs > 0 {
		parts = append(parts, i18n.Sprintf("%d error%s", errs, plural(errs)))
	}
	if warns > 0 {
		parts = append(parts, fmt.Sprintf("%d warning%s", warns, plural(warns)))
	}
	label := strings.Join(parts, " · ")
	color := a.codeTheme(c, tk).SeverityColor(editor.SeverityWarning)
	if errs > 0 {
		color = a.codeTheme(c, tk).SeverityColor(editor.SeverityError)
	}
	editorui.DiagnosticsFact(c, editorui.Chrome{Theme: tk, Metrics: sz}, label, color)
}
