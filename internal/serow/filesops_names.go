package serow

// filesops_names.go holds the name/path helpers and the operation
// vocabulary for file operations.

import (
	"strings"

	"github.com/antgroup/hugescm/internal/serow/i18n"
	"github.com/antgroup/hugescm/internal/serow/worktree"
)

// newFileBase names the directory a create should start in: the
// selected directory, the selected file's directory, or the root.
func (t *workspaceTab) newFileBase() string {
	if t == nil {
		return ""
	}
	t.mu.Lock()
	sel, ix := t.selPath, t.treeIndex
	t.mu.Unlock()
	if sel == "" {
		return ""
	}
	if ix != nil && ix.IsDir(sel) {
		return sel
	}
	return parentDir(sel)
}

// dirDisplay shows "" as the repository root.
func dirDisplay(p string) string {
	if p == "" {
		return i18n.T("the repository root")
	}
	return p + "/"
}

// dialogCopy is a validation message shown verbatim in a dialog. It is
// dialog copy, not a machine error, so it keeps the sentence case and
// punctuation the user reads.
type dialogCopy string

func (m dialogCopy) Error() string { return string(m) }

// validName checks one typed name (no slashes, not a dot path).
func validName(name string) error {
	if name == "" {
		// The dialog shows this verbatim as its sentence-cased hint.
		return dialogCopy("Enter a name.")
	}
	if strings.ContainsAny(name, `/\`) {
		return dialogCopy("A name may not contain a slash.")
	}
	if _, err := worktree.Rel(name); err != nil {
		return err
	}
	return nil
}

// joinRel joins a repository-relative directory and a name.
func joinRel(dir, name string) string {
	if dir == "" {
		return name
	}
	return dir + "/" + name
}

// parentDir names a path's parent directory ("" at the root).
func parentDir(p string) string {
	if i := strings.LastIndexByte(p, '/'); i >= 0 {
		return p[:i]
	}
	return ""
}

// fileOpVerb names the operation for banners.
func fileOpVerb(kind fileOpKind) string {
	switch kind {
	case fileOpNewFile:
		return "create file"
	case fileOpNewFolder:
		return "create folder"
	case fileOpRename:
		return "rename"
	case fileOpMove:
		return "move"
	case fileOpDuplicate:
		return "duplicate"
	case fileOpDelete:
		return "delete"
	case fileOpPaste:
		return "paste"
	case fileOpSymbolRename:
		return "rename symbol"
	}
	return "file action"
}

// fileOpTitle names the dialog's header and shell.
func (a *App) fileOpTitle() string {
	switch a.fileOpKind {
	case fileOpNewFile:
		return "New file"
	case fileOpNewFolder:
		return "New folder"
	case fileOpRename:
		return "Rename"
	case fileOpMove:
		return "Move"
	case fileOpSymbolRename:
		return "Rename symbol"
	}
	return "File"
}

// fileOpPlaceholder names the dialog's field.
func (a *App) fileOpPlaceholder() string {
	if a.fileOpKind == fileOpMove {
		return "Path relative to the repository…"
	}
	if a.fileOpKind == fileOpSymbolRename {
		return "New name"
	}
	return "Name"
}

// fileOpHint names the directory the dialog works in.
func (a *App) fileOpHint() string {
	switch a.fileOpKind {
	case fileOpNewFile, fileOpNewFolder:
		return i18n.Sprintf("Create in %s", dirDisplay(a.fileOpBase))
	case fileOpRename:
		return i18n.Sprintf("Rename in %s", dirDisplay(parentDir(a.fileOpBase)))
	case fileOpMove:
		return i18n.Sprintf("Move %s", a.fileOpBase)
	case fileOpSymbolRename:
		return i18n.Sprintf("Rename the symbol in %s", a.fileOpBase)
	}
	return ""
}

// fileOpCommitLabel names the dialog's primary verb.
func (a *App) fileOpCommitLabel() string {
	switch a.fileOpKind {
	case fileOpNewFile, fileOpNewFolder:
		return "Create"
	case fileOpRename:
		return "Rename"
	case fileOpMove:
		return "Move"
	case fileOpSymbolRename:
		return "Rename"
	}
	return "OK"
}
