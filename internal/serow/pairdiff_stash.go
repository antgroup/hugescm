package serow

// pairdiff_stash.go renders the stash patch through DiffState.SetPatch.

import (
	"github.com/antgroup/hugescm/internal/serow/chrome"
	"github.com/antgroup/hugescm/internal/serow/git"
	"github.com/antgroup/hugescm/internal/serow/i18n"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/editor"
)

// stashFileHead draws a file's name row above its diff block.
func (a *App) stashFileHead(sf *git.StashFileDiff, tk theme, sz metrics) {
	ui.Row().Style(s.NoShrink(true), s.Width(s.Fill), s.Height(sz.RowH+2*sz.Gap), s.Align(s.Center), s.Gap(sz.Gap)).Children(func() {
		ui.Text(sf.Path).Style(s.Font(diffFont), s.FontSize(sz.MonoSize), s.TextColor(tk.Ink), s.Shrink(1), s.MaxLines(1), s.MinWidth(0))
		ui.Spacer().Style(s.Grow(1))
		if sf.Adds > 0 {
			i18n.Textf("+%d", sf.Adds).Style(s.FontSize(sz.BodySize), s.TextColor(tk.Success), s.NoShrink(true))
		}
		if sf.Dels > 0 {
			i18n.Textf("−%d", sf.Dels).Style(s.FontSize(sz.BodySize), s.TextColor(tk.DeleText), s.NoShrink(true))
		}
	})
	ui.Box().Style(s.Height(sz.HairlineW), s.NoShrink(true), s.Width(s.Fill), s.Background(tk.Hairline))
}

// stashDiffViewer builds the file's FitContent diff viewer.
func (a *App) stashDiffViewer(t *workspaceTab, sf *git.StashFileDiff, tk theme, sz metrics) {
	if sf.Ed == nil {
		// DiffState's zero Layout is Split; pin Unified explicitly.
		st := &editor.DiffState{FitContent: true, Layout: editor.DiffUnified, NoCaretFind: true}
		st.SetPatch(sf.Patch)
		sf.Ed = st
	}
	st := sf.Ed
	st.Theme = a.codeTheme(tk)
	st.Font = editor.Font{Family: diffFont, Size: sz.MonoSize}
	st.LineHeight = sz.MonoLine / sz.MonoSize
	chrome.FaceBody(sz, func() {
		editor.DiffView(st).Style(s.Width(s.Fill)).Style(s.NoShrink(true))
	}).Style(s.NoShrink(true))
}
