package crane

// search_replace.go owns the replace confirmation dialog.

import (
	"github.com/egoist/mygo/ui"

	"github.com/antgroup/hugescm/internal/crane/i18n"
)

// searchReplaceDialog draws the counted replace's confirmation.
func (a *App) searchReplaceDialog(c *ui.Context) {
	if !a.searchConfirmOpen() {
		return
	}
	plan := a.searchPlanPtr
	if plan == nil {
		a.searchPlanOpen = false
		return
	}
	matches := searchPlanMatches(plan.hits)
	files := len(searchPlanPaths(plan.hits))
	msg := i18n.Sprintf("Replace %d %s in %d %s with %q? The worktree files are rewritten; the edits can be discarded from Changes.",
		matches, searchWord(matches, "match", "matches"), files, searchWord(files, "file", "files"), plan.replacement)
	if plan.replacement == "" {
		msg = i18n.Sprintf("Delete %d %s in %d %s? The worktree files are rewritten; the edits can be discarded from Changes.",
			matches, searchWord(matches, "match", "matches"), files, searchWord(files, "file", "files"))
	}
	switch ui.AlertDialogWith(c, &a.searchPlanOpen, i18n.T("Replace all matches"), msg,
		ui.AlertButton{Label: i18n.T("Cancel")},
		ui.AlertButton{Label: i18n.T("Replace"), Destructive: true}) {
	case 1:
		a.searchReplaceStart(a.tab())
	case -1:
		// Still open; the next frame draws it again.
	default:
		// Cancel or Escape: the next press counts afresh.
		a.searchPlanPtr = nil
	}
}

// searchConfirmOpen reports a plan waiting for its dialog.
func (a *App) searchConfirmOpen() bool {
	return a.searchPlanOpen && a.searchPlanPtr != nil
}
