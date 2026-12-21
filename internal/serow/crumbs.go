package serow

// crumbs.go is the status bar's path breadcrumb: the active document's
// directories, each one a step back into the Files tree.

import (
	"path"
	"path/filepath"
	"strings"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"github.com/antgroup/hugescm/internal/serow/chrome"
	"github.com/antgroup/hugescm/internal/serow/i18n"
)

// statusCrumbs prints the active document's directory trail, folded to
// the last two directories when the path runs long. A directory segment
// switches the rail to Files and opens that directory in the tree.
func (a *App) statusCrumbs(t *workspaceTab, file string, tk theme, sz metrics) {
	if filepath.IsAbs(file) {
		// An external reader has no repository tree to browse.
		ui.Text(file).Style(s.FontSize(sz.StatusText), s.TextColor(tk.Faint), s.Shrink(1), s.MaxLines(1), s.MinWidth(0), s.Ellipsis("…"))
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
	ui.Row().Style(s.Shrink(1), s.MinWidth(0), s.Align(s.Center), s.Gap(sz.XS)).
		Label("path breadcrumb").Children(func() {
		if folded {
			i18n.Text("…").Style(s.FontSize(sz.StatusText), s.TextColor(tk.Faint), s.NoShrink(true))
			chrome.IconEl("chevron-right", sz.Icon, tk.Faint)
		}
		for i, seg := range shown {
			parent := prefix
			if parent != "" {
				parent += "/"
			}
			target := parent + strings.Join(shown[:i+1], "/")
			b := ui.ButtonBase().Key("crumb "+target).
				Style(s.Radius(sz.RadiusS), s.Padding(0, sz.XS)).
				Label(i18n.T("Browse ") + target)
			b.Style(chrome.HoverFace(tk))
			b.Children(func() {
				ui.Text(seg).Style(s.FontSize(sz.StatusText), s.TextColor(tk.Muted), s.Shrink(1), s.MaxLines(1), s.MinWidth(0))
			})
			b.OnClick(func() {
				a.revealTreeDir(t, target)
			})
			chrome.IconEl("chevron-right", sz.Icon, tk.Faint)
		}
		// The file name closes the trail in the ink voice.
		ui.Text(path.Base(file)).Style(s.FontSize(sz.StatusText), s.TextColor(tk.Ink), s.Shrink(1), s.MaxLines(1), s.MinWidth(0))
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
