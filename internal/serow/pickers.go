package serow

// pickers.go owns the branch picker's and the recent-repositories
// menu's data and verbs: the branch walk, the repo history, the dirty
// gate and the native chooser. The floats render in
// internal/serow/ui/overlays.

import (
	"os"
	"path/filepath"
	"strings"

	"github.com/antgroup/hugescm/internal/serow/files"
	"github.com/egoist/mygo"
)

// ---- branch picker, repo chooser and recents ----

// pickBranch switches at once on a clean tree, else opens the stash
// confirm; snapshots land before the merge.
func (a *App) pickBranch(name string) {
	t := a.tab()
	if t == nil || placeholderBranch(name) || name == t.branchName() {
		return
	}
	staged := t.stagedSnapshot()
	unstaged := t.unstagedSnapshot()
	dirty := len(files.MergeChanges(staged, unstaged))
	if dirty > 0 {
		a.mu.Lock()
		a.branchPicker.switchRemote = ""
		a.branchPicker.switchDetached, a.branchPicker.switchCreateRev = "", ""
		a.branchPicker.switchBranch = name
		a.branchPicker.switchCount = dirty
		a.branchPicker.switchOpen.Set(true)
		a.mu.Unlock()
		a.invalidate()
		return
	}
	go t.checkoutBranch(name)
}

// chooseRepoDialog opens the native chooser and opens the answer as the
// window's repository.
func (a *App) chooseRepoDialog() {
	paths, err := mygo.Dialog.Open(mygo.OpenDialogOptions{
		Directory:   true,
		Title:       "Open a repository",
		DefaultPath: a.repoRoot(),
	})
	if err != nil || len(paths) == 0 {
		return
	}
	a.requestOpenTab(paths[0])
}

// recentsSnapshot copies the recent-repository list for a frame.
func (a *App) recentsSnapshot() []string {
	a.mu.Lock()
	defer a.mu.Unlock()
	return append([]string(nil), a.recentRepos...)
}

// recentsVisible caps the menu at eight rows.
const recentsVisible = 8

// filterRecents narrows the recent repositories by the name the row
// leads with AND the path it shows: a parent segment the user can see
// must not empty the menu.
func filterRecents(recents []string, q string) []string {
	if q == "" {
		return recents
	}
	kept := make([]string, 0, len(recents))
	for _, root := range recents {
		if fuzzyMatch(filepath.Base(root), q) != nil || fuzzyMatch(root, q) != nil {
			kept = append(kept, root)
		}
	}
	return kept
}

// tildeParent names a repository's parent directory for the picker's
// meta voice, abbreviating the home directory and keeping both ends
// when the row truncates it.
func tildeParent(root string) string {
	parent := filepath.Dir(root)
	if home, err := os.UserHomeDir(); err == nil && home != "" {
		if rel, err := filepath.Rel(home, parent); err == nil && rel != ".." &&
			!strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
			if rel == "." {
				return "~"
			}
			return "~/" + filepath.ToSlash(rel)
		}
	}
	return parent
}

// floatFilter keeps rows whose text matches the query as a subsequence.
func floatFilter(rows []string, query string) []string {
	query = strings.TrimSpace(query)
	if query == "" {
		return rows
	}
	kept := make([]string, 0, len(rows))
	for _, r := range rows {
		if fuzzyMatch(r, query) != nil {
			kept = append(kept, r)
		}
	}
	return kept
}
