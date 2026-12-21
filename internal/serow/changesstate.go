package serow

// changesstate.go owns the Changes surface's selection and tree state,
// embedded in workspaceTab so the view code keeps its short field names.

import (
	"github.com/egoist/mygo/ui"

	"github.com/antgroup/hugescm/internal/serow/views"
)

// changesState is the Changes surface's per-tab state: the row
// selection on both sides, the tree and its filter, and the checkboxes a
// staged write needs.
type changesState struct {
	selFile      string
	pickedFile   string
	selStaged    string
	pickedStaged string
	filter       *ui.Signal[string] // the Changes tree's live filter row
	openDirs     map[string]bool    // the Changes tree's expanded folders
	changesTree  bool               // the Changes list groups as a nested tree
	changesSort  views.ChangeSort   // path, name or status order
	// changesSel is the Changes list's multi-row choice by path, and
	// changesAnchor is where Shift ranges extend from. Both are signals:
	// a modified click repaints the rows it chose, never the page.
	changesSel    *ui.Set[string]
	changesAnchor *ui.Signal[string]
	// incFlags owns one checkbox signal per path for as long as the tab
	// lives: a remade list row must find the same one.
	incFlags map[string]*ui.Signal[bool]
	// diffLineSelKey/diffLineSelOn remember the active worktree diff's
	// line-selection presence so only a none↔some transition rebuilds
	// the header action. UI thread only.
	diffLineSelKey string
	diffLineSelOn  bool
}
