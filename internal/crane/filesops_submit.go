package crane

// filesops_submit.go validates the dialog's typed name/path and starts
// the verb. The dialog face renders in internal/crane/ui/files.

import (
	"strings"

	"github.com/antgroup/hugescm/internal/crane/worktree"
)

// submitFileOp validates the typed name/path and starts the verb.
func (a *App) submitFileOp() {
	if !a.fileOpOpen || a.fileOpBusy {
		return
	}
	t := a.tab()
	if t == nil {
		return
	}
	kind, base := a.fileOpKind, a.fileOpBase
	text := strings.TrimSpace(a.fileOpText)
	var oldPath, target string
	switch kind {
	case fileOpNewFile, fileOpNewFolder:
		if err := validName(text); err != nil {
			a.fileOpErr = err.Error()
			return
		}
		target = joinRel(base, text)
	case fileOpRename:
		if err := validName(text); err != nil {
			a.fileOpErr = err.Error()
			return
		}
		oldPath = base
		target = joinRel(parentDir(base), text)
		if target == oldPath {
			a.fileOpErr = "Enter a different name."
			return
		}
	case fileOpMove:
		oldPath = base
		rel, err := worktree.Rel(text)
		if err != nil {
			a.fileOpErr = err.Error()
			return
		}
		if rel == oldPath {
			a.fileOpErr = "The path is unchanged."
			return
		}
		target = rel
	default:
		return
	}
	a.fileOpErr, a.fileOpBusy = "", true
	a.startFileOp(t, kind, oldPath, target, false)
	a.invalidate()
}
