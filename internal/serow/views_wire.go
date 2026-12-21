package serow

// views_wire.go wires the app's chrome into the Files reader faces
// (internal/serow/views): the pane card, themes, skeleton and notes
// live here; the face dispatch and editor seating live in the package.

import (
	"github.com/egoist/mygo/ui/editor"

	"github.com/antgroup/hugescm/internal/serow/views"
)

// filesChrome builds the injected rendering for one reader frame.
func (a *App) filesChrome(t *workspaceTab, tk theme, sz metrics) views.Chrome {
	refMods, refKey := a.keyParts("find_references")
	a.mu.Lock()
	minimap := a.minimap
	a.mu.Unlock()
	return views.Chrome{
		MonoFont:       diffFont,
		Minimap:        minimap,
		EditorBindings: a.editorBindings(),
		ReferencesMods: refMods,
		ReferencesKey:  refKey,
		CodeTheme: func() *editor.Theme {
			return a.codeTheme(tk)
		},
		HexTheme: func() *editor.Theme {
			return a.hexTheme(tk)
		},
		Skeleton: func() {
			a.diffSkeleton(tk, sz)
		},
		SkeletonDue: func(key string) bool {
			return a.docSkeletonDue(t, key)
		},
		Markdown: func(path, text string) {
			a.readerMarkdownText(t, path, text, tk, sz)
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
