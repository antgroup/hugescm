package serow

import (
	"fmt"
	"sort"
	"strings"

	"github.com/antgroup/hugescm/internal/serow/git"
	"github.com/antgroup/hugescm/internal/serow/i18n"
)

// placeholderBranch tells Branch()'s sentinels from a real local branch:
// neither an unborn HEAD nor a detached hash can be checked out by name.
func placeholderBranch(name string) bool {
	return name == "unborn HEAD" || strings.HasPrefix(name, "detached ")
}

func (t *workspaceTab) branchName() string {
	if t == nil {
		return ""
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.branch
}

// refreshBranch re-reads the tab's branch on a loader success path.
func (t *workspaceTab) refreshBranch() {
	ctx, cancel := t.readCtx()
	name, err := t.backend.Branch(ctx)
	cancel()
	if err != nil {
		t.repoErr("branch", err)
		return
	}
	t.mu.Lock()
	changed := t.branch != name
	t.branch = name
	t.mu.Unlock()
	// The picker's current mark reads the published name in place. The
	// status bar chip and the lanes' branch heads are built, so only a
	// real change asks for the page; an unchanged re-read (the common
	// case after a status landing) publishes and leaves it standing.
	t.publishBranchName(name)
	if changed {
		t.invalidate()
	}
}

// ---- branches: the picker's verbs ----

// loadBranches fills the picker's rows, current branch first.
func (t *workspaceTab) loadBranches() {
	if t.closed.Load() {
		return
	}
	t.mu.Lock()
	b := t.backend
	if b == nil || t.branchesBusy {
		t.mu.Unlock()
		return
	}
	t.branchesBusy = true
	t.mu.Unlock()
	defer func() {
		t.mu.Lock()
		t.branchesBusy = false
		t.mu.Unlock()
	}()
	ctx, cancel := t.readCtx()
	names, err := b.BranchTips(ctx)
	if err != nil || names == nil {
		plain, perr := b.BranchList(ctx)
		if perr != nil {
			plain = nil
			t.repoErr("branches", perr)
		}
		sort.Strings(plain)
		names = make([]git.BranchTip, 0, len(plain))
		for _, n := range plain {
			names = append(names, git.BranchTip{Name: n})
		}
	}
	// Sort recent-first with name-ordered ties.
	sort.SliceStable(names, func(i, j int) bool {
		if names[i].Tip.Equal(names[j].Tip) {
			return names[i].Name < names[j].Name
		}
		return names[i].Tip.After(names[j].Tip)
	})
	current, berr := b.Branch(ctx)
	cancel()
	if t.closed.Load() {
		return // the tab left while the reads ran
	}
	if berr != nil {
		t.repoErr("branches", berr)
	}
	// Only a real branch heads the list; the unborn/detached sentinels are
	// state, not rows, and checking one out by name is a no-op.
	var ordered []string
	if current != "" && !placeholderBranch(current) {
		ordered = append(ordered, current)
	}
	for _, tip := range names {
		if tip.Name != current && !placeholderBranch(tip.Name) {
			ordered = append(ordered, tip.Name)
		}
	}
	t.mu.Lock()
	t.branches = ordered
	t.mu.Unlock()
	// Publish rather than rebuild: an open picker follows the listing and
	// HEAD through their signals, so the page (and its hover) stands.
	t.publishBranches(ordered, current)
}

// publishBranches moves a landed listing into the picker's signals on the
// frame: the ordered names and HEAD's name the rows check.
func (t *workspaceTab) publishBranches(names []string, current string) {
	if t == nil || t.app == nil {
		return
	}
	names = append([]string(nil), names...)
	t.app.postUI(func() {
		t.ensureHistorySignals()
		t.branchesOut.Set(names)
		t.branchOut.Set(current)
	})
}

// publishBranchName moves a re-read HEAD into the picker's signal, so an
// open picker's current mark follows a status landing in place.
func (t *workspaceTab) publishBranchName(name string) {
	if t == nil || t.app == nil {
		return
	}
	t.app.postUI(func() {
		t.ensureHistorySignals()
		t.branchOut.Set(name)
	})
}

// branchesNow answers the picker's listing: the published signal once a
// landing set one, else the snapshot (a tab mounted before its first walk).
func (t *workspaceTab) branchesNow() []string {
	if t == nil {
		return nil
	}
	if t.branchesOut != nil {
		if names := t.branchesOut.Get(); len(names) > 0 {
			return names
		}
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	return append([]string(nil), t.branches...)
}

// currentBranchName answers the picker's HEAD, preferring the published
// signal so an open picker follows a landing in place.
func (t *workspaceTab) currentBranchName() string {
	if t == nil {
		return ""
	}
	if t.branchOut != nil {
		if cur := t.branchOut.Get(); cur != "" {
			return cur
		}
	}
	return t.branchName()
}

// loadSync re-reads the current branch's upstream drift.
func (t *workspaceTab) loadSync() {
	if t.closed.Load() {
		return
	}
	t.mu.Lock()
	b := t.backend
	t.mu.Unlock()
	if b == nil {
		return
	}
	ctx, cancel := t.readCtx()
	upstream, err := b.UpstreamStatus(ctx)
	cancel()
	if t.closed.Load() {
		return
	}
	if err != nil {
		t.repoErr("sync", err)
		return
	}
	t.mu.Lock()
	t.sync = upstream
	t.mu.Unlock()
	t.publishSync()
}

// publishSync moves the landed triple into the status signal. The status
// bar's arrows and an open picker's upstream line both read it, so a
// landing repaints them in place without remaking the page.
func (t *workspaceTab) publishSync() {
	if t == nil || t.app == nil {
		return
	}
	t.app.postUI(func() {
		t.ensureHistorySignals()
		t.mu.Lock()
		st := t.sync
		t.mu.Unlock()
		t.syncOut.Set(st)
	})
}

// checkoutBranch switches the worktree and refreshes every lane.
func (t *workspaceTab) checkoutBranch(name string) {
	t.mu.Lock()
	b := t.backend
	t.mu.Unlock()
	if b == nil {
		return
	}
	ctx, cancel := t.writeCtx()
	err := b.CheckoutBranch(ctx, name)
	cancel()
	if err != nil {
		t.repoErr("checkout "+name, err)
		return
	}
	t.refreshAll()
	t.refreshBranch()
	rctx, rcancel := t.readCtx()
	branch, berr := b.Branch(rctx)
	rcancel()
	if berr != nil {
		branch = name
	}
	t.app.toastDesc("success", i18n.Sprintf("Switched to %s", name), branch)
}

// createBranch cuts the branch at HEAD, switches and refreshes.
func (t *workspaceTab) createBranch(name string) {
	t.mu.Lock()
	b := t.backend
	t.mu.Unlock()
	if b == nil {
		return
	}
	ctx, cancel := t.writeCtx()
	err := b.CreateBranch(ctx, name)
	cancel()
	if err != nil {
		t.repoErr("create branch "+name, err)
		return
	}
	t.refreshAll()
	t.refreshBranch()
	t.app.toast("success", i18n.Sprintf("Switched to new branch %s", name))
}

// stashAndSwitch stashes the working set, then switches.
func (t *workspaceTab) stashAndSwitch(name string) {
	t.mu.Lock()
	b := t.backend
	t.mu.Unlock()
	if b == nil {
		return
	}
	ctx, cancel := t.writeCtx()
	err := b.StashCreate(ctx, fmt.Sprintf("auto-stash before switching to %s", name))
	cancel()
	if err != nil {
		t.repoErr("stash before switch", err)
		return
	}
	t.checkoutBranch(name)
}
