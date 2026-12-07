package crane

// filehistorystate.go groups the file-history lane's per-tab binding
// and caches. The workspaceTab embeds it so the lane's loader and view
// code keeps its short field names.

import (
	"github.com/antgroup/hugescm/internal/crane/git"
	"github.com/antgroup/hugescm/internal/diff"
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
}
