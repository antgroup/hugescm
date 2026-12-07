package crane

// pairdiff_stash.go renders the stash patch through DiffState.SetPatch.

import (
	"github.com/antgroup/hugescm/internal/crane/chrome"
	"github.com/antgroup/hugescm/internal/crane/git"
	"github.com/antgroup/hugescm/internal/crane/i18n"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/editor"
)

// stashFileHead draws a file's name row above its diff block.
func (a *App) stashFileHead(c *ui.Context, s *git.StashFileDiff, tk theme, sz metrics) {
	ui.Row(c).Shrink(0).FillWidth().
		Height(sz.RowH + 2*sz.Gap).AlignItems(ui.Center).
		Gap(sz.Gap).Children(func() {
		ui.Text(c, s.Path).Font(diffFont).FontSize(sz.MonoSize).
			TextColor(tk.Ink).Shrink(1).MaxLines(1).MinWidth(0)
		ui.Spacer(c).Grow(1)
		if s.Adds > 0 {
			i18n.Textf(c, "+%d", s.Adds).FontSize(sz.BodySize).
				TextColor(tk.Success).Shrink(0)
		}
		if s.Dels > 0 {
			i18n.Textf(c, "−%d", s.Dels).FontSize(sz.BodySize).
				TextColor(tk.DeleText).Shrink(0)
		}
	})
	ui.Box(c).Height(sz.HairlineW).Shrink(0).FillWidth().Background(tk.Hairline)
}

// stashDiffViewer builds the file's FitContent diff viewer.
func (a *App) stashDiffViewer(c *ui.Context, t *workspaceTab, s *git.StashFileDiff, tk theme, sz metrics) {
	if s.Ed == nil {
		// DiffState's zero Layout is Split; pin Unified explicitly.
		st := &editor.DiffState{FitContent: true, Layout: editor.DiffUnified}
		st.SetPatch(s.Patch)
		s.Ed = st
	}
	st := s.Ed
	st.Theme = a.codeTheme(c, tk)
	st.Font = ui.Font{Family: diffFont, Size: sz.MonoSize}
	st.LineHeight = sz.MonoLine / sz.MonoSize
	chrome.FaceBody(c, sz, func() {
		editor.DiffView(c, st).FillWidth().Shrink(0)
	}).Shrink(0)
}
