package serow

// filesops.go holds the file-operation state: kinds, dialog scalars and
// the worker's result shape. The verbs, landing, dialog and name helpers
// live in filesops_*.go; the filesystem verbs live in worktree.

import "github.com/egoist/mygo/ui"

// fileOpKind names the dialog's verb.
type fileOpKind uint8

const (
	fileOpNone fileOpKind = iota
	fileOpNewFile
	fileOpNewFolder
	fileOpRename
	fileOpMove
	fileOpDuplicate
	fileOpDelete
	fileOpPaste
	// fileOpSymbolRename is the editor's rename prompt: it reuses the
	// dialog, but its submit asks the language server and writes the
	// returned workspace edit instead of moving a path.
	fileOpSymbolRename
)

// fileOpsState is the Files view's operation state. The dialog scalars
// are UI-thread only; fileOpResult is parked by the worker and drained
// on the frame (guarded by App.mu).
type fileOpsState struct {
	// The dialog's open flag and typed text drive the widget directly, as
	// the Command Center's do: typing and closing never need a page
	// rebuild. The same goes for the delete confirm's flag.
	fileOpOpen *ui.Signal[bool]
	fileOpKind fileOpKind
	fileOpBase string // rename/move: the source; new: the destination directory
	fileOpText *ui.Signal[string]
	fileOpErr  string
	fileOpBusy bool

	confirmDelete      *ui.Signal[bool]
	confirmDeletePaths []string
	deleteToTrash      bool
	// deleteProbeGen orders the off-frame trash probe; deleteProbeRes is
	// its parked landing (guarded by App.mu).
	deleteProbeGen uint64
	deleteProbeRes *deleteProbe

	fileOpResult *fileOpResult
}

// deleteProbe is the off-frame trash-availability answer for a batch.
type deleteProbe struct {
	gen   uint64
	root  string
	paths []string
	trash bool
}

// fileOpResult is one finished operation, applied on the next frame.
type fileOpResult struct {
	kind    fileOpKind
	root    string // the repository the verb was started on
	base    string // what the dialog was opened on, for matching
	oldPath string
	target  string
	moves   [][2]string // paste: each source -> destination
	trashed bool
	err     error
}
