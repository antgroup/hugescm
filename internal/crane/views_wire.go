package crane

// views_wire.go wires the app's chrome into the Files reader faces
// (internal/crane/views): the pane card, themes, skeleton and notes
// live here; the face dispatch and editor seating live in the package.

import (
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/editor"

	"github.com/antgroup/hugescm/internal/crane/views"
)

// filesChrome builds the injected rendering for one reader frame.
func (a *App) filesChrome(c *ui.Context, t *workspaceTab, tk theme, sz metrics) views.Chrome {
	refMods, refKey := a.keyParts("find_references")
	return views.Chrome{
		MonoFont:       diffFont,
		EditorBindings: a.editorBindings(),
		ReferencesMods: refMods,
		ReferencesKey:  refKey,
		CodeTheme: func(c *ui.Context) *editor.Theme {
			return a.codeTheme(c, tk)
		},
		HexTheme: func(c *ui.Context) *editor.Theme {
			return a.hexTheme(c, tk)
		},
		Skeleton: func(c *ui.Context) {
			a.diffSkeleton(c, tk, sz)
		},
		SkeletonDue: func(key string) bool {
			return a.docSkeletonDue(t, key)
		},
		Markdown: func(c *ui.Context, text string) {
			a.readerMarkdownText(c, t, text, tk, sz)
		},
		Restore: func(path string) (views.Restore, bool) {
			v, ok := t.takeEditorRestore(path)
			return views.Restore{Line: v.line, Col: v.col, ScrollY: v.scrollY}, ok
		},
		ReadFailed: func(key string) bool {
			return t.readerFailedKey() == key
		},
	}
}
