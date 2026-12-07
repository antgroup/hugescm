package crane

// repostate.go groups the repository loaders' landed data: the status
// lists, the diff/history/stash caches, the commit detail's changeset
// and patch, and the upstream drift. The workspaceTab embeds it so the
// loaders keep their short field names while the repository data gains
// one seam of its own. The tab's mu guards every field here.

import (
	"context"
	"time"

	"github.com/antgroup/hugescm/internal/crane/git"
	"github.com/antgroup/hugescm/internal/diff"
)

// repoState is one tab's repository data, written by the loaders and
// read by the view snapshots.
type repoState struct {
	// The working set's last status answer.
	staged, unstaged []git.FileEntry
	statusBusy       bool
	statusAgain      bool // a refresh asked while one was in flight
	statusCancel     context.CancelFunc
	statusStarted    time.Time // when the in-flight read began
	statusLoaded     bool
	statusFailed     bool // the last status read failed; the pane offers retry

	// The branch picker's rows and its one-at-a-time listing.
	branches     []string
	branchesBusy bool

	// The fallback diff face's landed pair and its aim key.
	diff       *diff.Pair
	diffFile   string
	diffStaged bool
	diffBusy   bool
	// diffMode is the tab-less Changes surface's explicit comparison
	// side; diffModePath scopes it to the selection it was chosen on.
	diffMode     diffMode
	diffModePath string
	diffFailed   string // the diffKey whose load last failed

	// HEAD's walk and its graph layout.
	graphData     graphData
	historyLoaded bool
	historyFailed bool // the last history walk failed; the pane offers retry

	// The History walk's paging and search aim. Skip counts the rows
	// matching historyQuery, so a search pages through its matches.
	historyQuery string
	historySkip  int
	historyBusy  bool
	historyEnd   bool                 // a short page ended the walk
	historyRefs  map[string][]git.Ref // the walk's ref decorations, fetched once
	historyGen   int                  // drops a page a reset superseded

	// The walk's tip, kept apart from the visible rows: a search pages
	// matches, while Amend, Undo and the LAST COMMIT strip need HEAD's
	// commit whatever the filter shows.
	tip   git.CommitRow
	tipOK bool

	// The stash list, the landed stash's per-file slices and hunk totals.
	stashes              []git.StashRow
	stashFiles           []*git.StashFileDiff
	stashAdds, stashDels int    // the title row's ± from the hunk lines
	stashKey             string // the stash key the landed files answer for
	stashBusy            string
	stashFailed          string // the stash key whose read failed; no per-frame retry

	// The picked commit's changeset and the detail card's opened patch.
	commitFiles          []git.CommitFile // the detail card's stat rows
	commitFilesFor       string           // the pick the loader is running for
	commitFilesLoadedFor string           // the pick the landed rows answer for
	commitPatch          *diff.Pair       // that file's landed patch
	commitPatchBusy      string           // the "hash\x00path" the loader is running for
	commitPatchKey       string           // the key the landed patch answers for

	// The current branch and its upstream drift.
	syncUpstream string // the current branch's upstream
	syncAhead    int    // commits ahead of the upstream
	syncBehind   int    // commits behind it
	syncOK       bool   // the branch has an upstream the backends could compare
	branch       string // cached on this tab's loaders' success paths
}
