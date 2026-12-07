package crane

import (
	"fmt"
	"sort"
	"strings"

	"github.com/antgroup/hugescm/internal/crane/git"
	"github.com/antgroup/hugescm/internal/crane/i18n"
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
	t.branch = name
	t.mu.Unlock()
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
	t.invalidate()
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
	upstream, ahead, behind, ok, err := b.UpstreamStatus(ctx)
	cancel()
	if t.closed.Load() {
		return
	}
	if err != nil {
		t.repoErr("sync", err)
		return
	}
	t.mu.Lock()
	t.syncUpstream, t.syncAhead, t.syncBehind, t.syncOK = upstream, ahead, behind, ok
	t.mu.Unlock()
	t.invalidate()
}

// branchSync answers the landed upstream triple under the tab's lock.
func (t *workspaceTab) branchSync() (string, int, int, bool) {
	if t == nil {
		return "", 0, 0, false
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.syncUpstream, t.syncAhead, t.syncBehind, t.syncOK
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
	app.toastDesc("success", i18n.Sprintf("Switched to %s", name), branch)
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
	app.toast("success", i18n.Sprintf("Switched to new branch %s", name))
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
