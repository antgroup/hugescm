package serow

// search_replace.go owns the replace confirmation dialog.

import (
	"github.com/egoist/mygo/ui"

	"github.com/antgroup/hugescm/internal/serow/i18n"
)

// searchReplaceDialog draws the counted replace's confirmation.
func (a *App) searchReplaceDialog() {
	if !a.searchConfirmOpen() {
		return
	}
	plan := a.search.plan
	if plan == nil {
		a.search.planOpen.Set(false)
		return
	}
	matches := searchPlanMatches(plan.hits)
	files := len(searchPlanPaths(plan.hits))
	msg := i18n.Sprintf("Replace %d %s in %d %s with %q? The worktree files are rewritten; the edits can be discarded from Changes.",
		matches, pluralWord(matches, "match", "matches"), files, pluralWord(files, "file", "files"), plan.replacement)
	if plan.replacement == "" {
		msg = i18n.Sprintf("Delete %d %s in %d %s? The worktree files are rewritten; the edits can be discarded from Changes.",
			matches, pluralWord(matches, "match", "matches"), files, pluralWord(files, "file", "files"))
	}
	ui.AlertDialog(a.search.planOpen, i18n.T("Replace all matches"), msg,
		ui.AlertButton{Label: i18n.T("Cancel"), OnClick: func() { a.search.plan = nil }},
		ui.AlertButton{Label: i18n.T("Replace"), Destructive: true, OnClick: func() { a.searchReplaceStart(a.tab()) }})
}

// searchConfirmOpen reports a plan waiting for its dialog.
func (a *App) searchConfirmOpen() bool {
	return a.search.planOpen.Peek() && a.search.plan != nil
}
