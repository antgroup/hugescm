package crane

// crumbs.go is the status bar's path breadcrumb: the active document's
// directories, each one a step back into the Files tree.

import (
	"path"
	"path/filepath"
	"strings"

	"github.com/egoist/mygo/ui"

	"github.com/antgroup/hugescm/internal/crane/chrome"
	"github.com/antgroup/hugescm/internal/crane/i18n"
)

// statusCrumbs prints the active document's directory trail, folded to
// the last two directories when the path runs long. A directory segment
// switches the rail to Files and opens that directory in the tree.
func (a *App) statusCrumbs(c *ui.Context, t *workspaceTab, file string, tk theme, sz metrics) {
	if filepath.IsAbs(file) {
		// An external reader has no repository tree to browse.
		i18n.Text(c, file).FontSize(sz.StatusText).TextColor(tk.Faint).
			Shrink(1).MaxLines(1).MinWidth(0).Ellipsis("…")
		return
	}
	dir := path.Dir(file)
	if t == nil || file == "" || dir == "." || dir == "/" {
		return
	}
	dirs := strings.Split(dir, "/")
	// Fold the head: "… › parent › child › file".
	shown := dirs
	folded := false
	if len(dirs) > 3 {
		shown = dirs[len(dirs)-2:]
		folded = true
	}
	prefix := ""
	if folded {
		// The folded head's first shown segment still needs its full path.
		prefix = strings.Join(dirs[:len(dirs)-2], "/")
	}
	ui.Row(c).Shrink(1).MinWidth(0).AlignItems(ui.Center).Gap(sz.XS).
		Label("path breadcrumb").Children(func() {
		if folded {
			i18n.Text(c, "…").FontSize(sz.StatusText).TextColor(tk.Faint).Shrink(0)
			chrome.IconEl(c, "chevron-right", sz.Icon, tk.Faint)
		}
		for i, seg := range shown {
			parent := prefix
			if parent != "" {
				parent += "/"
			}
			target := parent + strings.Join(shown[:i+1], "/")
			b := ui.ButtonBase(c.Key("crumb "+target)).
				Radius(sz.RadiusS).Padding(0, sz.XS).
				Label(i18n.T("Browse ") + target)
			b.Background(chrome.HoverFace(b, b.Hovered(), tk))
			b.Children(func() {
				i18n.Text(c, seg).FontSize(sz.StatusText).
					TextColor(tk.Muted).Shrink(1).MaxLines(1).MinWidth(0)
			})
			if b.Clicked() {
				a.revealTreeDir(t, target)
			}
			chrome.IconEl(c, "chevron-right", sz.Icon, tk.Faint)
		}
		// The file name closes the trail in the ink voice.
		i18n.Text(c, path.Base(file)).FontSize(sz.StatusText).
			TextColor(tk.Ink).Shrink(1).MaxLines(1).MinWidth(0)
	})
}

// activeDocPath names the document the status bar's crumbs describe.
func (t *workspaceTab) activeDocPath() string {
	if t == nil {
		return ""
	}
	if ft := t.activeFileTab(); ft != nil {
		switch ft.kind {
		case fileCode, filePreview:
			return ft.path
		case fileDiff:
			return diffPathOf(ft.path)
		}
	}
	if t.viewSel == viewFiles {
		return t.selPath
	}
	return ""
}

// revealTreeDir switches the rail to Files and opens dir (and its
// ancestors) in the tree.
func (a *App) revealTreeDir(t *workspaceTab, dir string) {
	if t == nil || dir == "" {
		return
	}
	t.viewSel = viewFiles
	if t.treeOpenDirs == nil {
		t.treeOpenDirs = map[string]bool{}
	}
	for cur := dir; ; {
		t.treeOpenDirs[cur] = true
		parent := path.Dir(cur)
		if parent == "." || parent == "/" || parent == cur {
			break
		}
		cur = parent
	}
	a.invalidate()
}
