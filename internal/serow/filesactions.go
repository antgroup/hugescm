package serow

// filesactions.go — the Files tree's shell-side verbs: show a path in the
// OS file manager, and put the terminal at a directory.

import (
	"path/filepath"
	"strings"

	"github.com/antgroup/hugescm/internal/serow/git"
	"github.com/antgroup/hugescm/internal/serow/i18n"
)

// ignoreRule is one path rule queued for the root .gitignore.
type ignoreRule struct {
	path string
	dir  bool
}

// addToGitignore appends one path rule to the root .gitignore and
// refreshes the status and the Files tree.
func (t *workspaceTab) addToGitignore(path string, dir bool) {
	t.addIgnoreRules([]ignoreRule{{path: path, dir: dir}})
}

// addToGitignoreRows appends one rule for each chosen Changes row; a
// trailing slash marks an untracked directory row.
func (t *workspaceTab) addToGitignoreRows(rows []git.FileEntry) {
	rules := make([]ignoreRule, 0, len(rows))
	for _, f := range rows {
		dir := strings.HasSuffix(f.Path, "/")
		rules = append(rules, ignoreRule{path: strings.TrimSuffix(f.Path, "/"), dir: dir})
	}
	t.addIgnoreRules(rules)
}

// addIgnoreRules writes every rule, then refreshes status and the Files
// tree once so a batch does not reload per path. A failed write still
// refreshes the state, since earlier rules may already be in .gitignore.
func (t *workspaceTab) addIgnoreRules(rules []ignoreRule) {
	if len(rules) == 0 {
		return
	}
	t.mu.Lock()
	b := t.backend
	t.mu.Unlock()
	if b == nil {
		return
	}
	// Validate the whole batch before writing any rule so one bad path
	// never leaves the rest of the batch half-applied.
	for _, r := range rules {
		if err := git.DiagnosticValidateIgnorePath(r.path, r.dir); err != nil {
			t.repoErr("add to .gitignore", err)
			return
		}
	}
	ctx, cancel := t.writeCtx()
	defer cancel()
	defer func() {
		t.mu.Lock()
		t.treeIndex = nil
		t.treeIndexBusy = false
		t.treeIndexErr = false
		t.mu.Unlock()
		t.loadStatus()
		// The Files view asks for a fresh index on the next frame it
		// renders; nothing here reads viewSel off the UI thread.
		t.app.invalidate()
	}()
	written := 0
	for _, r := range rules {
		if err := b.IgnorePath(ctx, r.path, r.dir); err != nil {
			t.repoErr("add to .gitignore", err)
			if written > 0 {
				t.app.toast("error", i18n.Sprintf("Added %d of %d rules to .gitignore", written, len(rules)))
			}
			return
		}
		written++
	}
	t.app.toast("success", "Added to .gitignore")
}

// openInTerminal opens the bottom panel and moves its shell to path's
// directory.
func (a *App) openInTerminal(p string, dir bool) {
	target := p
	if !dir {
		target = parentDir(p)
	}
	abs := filepath.Join(a.repoRoot(), target)
	a.termOpen, a.termCollapsed, a.termZoom = true, false, false
	tv := a.ensureTermView()
	// The shell is already running (term.New opens its PTY), so the
	// command queues as ordinary input even before the prompt draws.
	tv.SendText("cd " + shellQuote(abs) + "\n")
	a.invalidate()
}

// shellQuote quotes one word for a POSIX shell.
func shellQuote(s string) string {
	return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'"
}
