package serow

// filehistorystate.go groups the file-history lane's per-tab binding
// and caches. The workspaceTab embeds it so the lane's loader and view
// code keeps its short field names.

import (
	"github.com/egoist/mygo/ui"

	"github.com/antgroup/hugescm/internal/diff"
	"github.com/antgroup/hugescm/internal/serow/git"
	"github.com/antgroup/hugescm/internal/serow/views"
)

// fileHistoryState is one tab's file-history lane.
type fileHistoryState struct {
	fileHistPath      string          // "" = the reader; else the bound watched path
	fileHistSel       string          // the picked lane row's hash
	fileHistPatchOpen bool            // the card → narrow-diff switch
	fileHistRows      []git.CommitRow // the landed walk (rev read-only)
	fileHistKey       string          // "head\x00path" the landed rows answer for
	fileHistBusyKey   string          // the key the walk loader is running for
	fileHistFailed    bool            // the last walk for this binding failed (re-entry retries)
	fileHistPatch     *diff.Pair      // the narrow diff's landed patch
	fileHistPatchBusy string          // the "hash\x00path" the patch loader is running for
	fileHistPatchKey  string          // the key the landed patch answers for

	// fileHistWalkSrc is the mounted lane's async walk source; the walk
	// loader resolves each landing into it on the UI thread. srcKey is
	// the binding key it was made for, so a superseded walk is dropped.
	fileHistWalkSrc    *ui.AsyncSource[views.FileHistWalk]
	fileHistWalkSrcKey string
}
