package serow

// commitrefs.go owns V3's commit-row ref actions: detached checkout,
// creating a branch or tag at a commit, and copying the hash/message.

import (
	"strings"

	"github.com/antgroup/hugescm/internal/serow/files"
	"github.com/antgroup/hugescm/internal/serow/git"
	"github.com/antgroup/hugescm/internal/serow/i18n"
	"github.com/egoist/mygo/ui"
)

// commitMessageText is a commit's full message: subject and body.
func commitMessageText(cm git.CommitRow) string {
	if cm.Body != "" {
		return cm.Message + "\n\n" + cm.Body
	}
	return cm.Message
}

// commitRowMenu fills a History / Graph commit row's context menu: the
// compare verbs, ref actions at the commit, and copy verbs.
func (a *App) commitRowMenu(m *ui.Menu, t *workspaceTab, cm git.CommitRow) {
	if t == nil || cm.Hash == "" {
		return
	}
	label := shortRev(cm.Hash)
	a.compareMenuItems(m, t, cm.Hash, label)
	m.Separator()
	m.Item(i18n.T("Checkout commit")).OnClick(func() {
		a.checkoutCommit(t, cm.Hash, label)
	})
	m.Item(i18n.T("Create branch here…")).OnClick(func() {
		a.promptCreateBranchAt(t, cm.Hash, label)
	})
	m.Item(i18n.T("Create tag here…")).OnClick(func() {
		a.promptCreateTagAt(t, cm.Hash, label)
	})
	m.Separator()
	m.Item(i18n.T("Cherry-pick commit")).OnClick(func() {
		a.startMergeOp(t, "cherry-pick", cm.Hash, label)
	})
	m.Item(i18n.T("Revert commit")).OnClick(func() {
		a.startMergeOp(t, "revert", cm.Hash, label)
	})
	m.Separator()
	m.Item(i18n.T("Copy commit hash")).OnClick(func() {
		a.setClipboardFn(cm.Hash)
	})
	m.Item(i18n.T("Copy commit message")).OnClick(func() {
		a.setClipboardFn(commitMessageText(cm))
	})
}

// promptCreateBranchAt opens the branch-name dialog for rev.
func (a *App) promptCreateBranchAt(t *workspaceTab, rev, label string) {
	if t == nil || rev == "" {
		return
	}
	if label == "" {
		label = shortRev(rev)
	}
	a.ensureRefCreateSignals()
	r := &a.refCreate
	r.kind, r.root, r.rev, r.label = "branch", t.root, rev, label
	r.err, r.busy = "", false
	r.text.Set("")
	r.switchNew.Set(false)
	r.open.Set(true)
	a.invalidate()
}

// promptCreateTagAt opens the tag-name dialog for rev.
func (a *App) promptCreateTagAt(t *workspaceTab, rev, label string) {
	if t == nil || rev == "" {
		return
	}
	if label == "" {
		label = shortRev(rev)
	}
	a.ensureRefCreateSignals()
	r := &a.refCreate
	r.kind, r.root, r.rev, r.label = "tag", t.root, rev, label
	r.err, r.busy = "", false
	r.text.Set("")
	r.switchNew.Set(false)
	r.annotated.Set(false)
	r.message.Set("")
	r.open.Set(true)
	a.invalidate()
}

// submitRefCreate validates the name and starts the chosen ref verb.
func (a *App) submitRefCreate() {
	r := &a.refCreate
	if r.open == nil || !r.open.Peek() || r.busy {
		return
	}
	name := strings.TrimSpace(r.text.Peek())
	if name == "" {
		r.err = i18n.T("Enter a name.")
		a.invalidate()
		return
	}
	t := a.tab()
	if t == nil || t.root != r.root {
		r.open.Set(false)
		a.invalidate()
		return
	}
	kind, rev, sw := r.kind, r.rev, r.switchNew.Peek()
	annotated := kind == "tag" && r.annotated.Peek()
	tagMsg := strings.TrimSpace(r.message.Peek())
	if annotated && tagMsg == "" {
		r.err = i18n.T("Enter a tag message.")
		a.invalidate()
		return
	}
	r.err = ""
	r.open.Set(false)
	a.invalidate()
	if kind == "tag" {
		if annotated {
			go t.createTagAtWithMessage(name, rev, tagMsg)
		} else {
			go t.createTagAt(name, rev)
		}
		return
	}
	if !sw {
		go t.createBranchAt(name, rev)
		return
	}
	staged, unstaged := t.stagedSnapshot(), t.unstagedSnapshot()
	if dirty := len(files.MergeChanges(staged, unstaged)); dirty > 0 {
		a.mu.Lock()
		a.branchPicker.switchRemote = ""
		a.branchPicker.switchDetached = ""
		a.branchPicker.switchCreateRev = rev
		a.branchPicker.switchBranch = name
		a.branchPicker.switchCount = dirty
		a.branchPicker.switchOpen.Set(true)
		a.mu.Unlock()
		a.invalidate()
		return
	}
	go t.createBranchAtAndSwitch(name, rev)
}

// checkoutCommit detaches HEAD at a commit, asking to stash a dirty set
// first through the shared branch-switch confirm.
func (a *App) checkoutCommit(t *workspaceTab, rev, label string) {
	if t == nil || rev == "" {
		return
	}
	if label == "" {
		label = shortRev(rev)
	}
	staged, unstaged := t.stagedSnapshot(), t.unstagedSnapshot()
	if dirty := len(files.MergeChanges(staged, unstaged)); dirty > 0 {
		a.mu.Lock()
		a.branchPicker.switchRemote = ""
		a.branchPicker.switchCreateRev = ""
		a.branchPicker.switchDetached = rev
		a.branchPicker.switchBranch = label
		a.branchPicker.switchCount = dirty
		a.branchPicker.switchOpen.Set(true)
		a.mu.Unlock()
		a.invalidate()
		return
	}
	go t.checkoutRef(rev)
}

// checkoutRef detaches HEAD at rev and refreshes every lane.
func (t *workspaceTab) checkoutRef(rev string) {
	t.mu.Lock()
	b := t.backend
	t.mu.Unlock()
	if b == nil {
		return
	}
	ctx, cancel := t.writeCtx()
	err := b.CheckoutRef(ctx, rev)
	cancel()
	if err != nil {
		t.repoErr("checkout "+shortRev(rev), err)
		return
	}
	t.refreshAll()
	t.refreshBranch()
	t.loadBranches()
	t.loadRefs()
	t.app.toast("success", i18n.Sprintf("Checked out %s", shortRev(rev)))
	t.app.invalidate()
}

// stashAndCheckoutRef stashes the dirty set, then checks out the commit.
func (t *workspaceTab) stashAndCheckoutRef(rev string) {
	t.mu.Lock()
	b := t.backend
	t.mu.Unlock()
	if b == nil {
		return
	}
	ctx, cancel := t.writeCtx()
	err := b.StashCreate(ctx, "auto-stash before checking out "+shortRev(rev))
	cancel()
	if err != nil {
		t.repoErr("stash before checkout", err)
		return
	}
	t.checkoutRef(rev)
}

// createBranchAt creates a branch at rev without moving the worktree.
func (t *workspaceTab) createBranchAt(name, rev string) {
	t.mu.Lock()
	b := t.backend
	t.mu.Unlock()
	if b == nil {
		return
	}
	ctx, cancel := t.writeCtx()
	err := b.CreateBranchAt(ctx, name, rev)
	cancel()
	if err != nil {
		t.repoErr("create branch "+name, err)
		return
	}
	t.loadBranches()
	t.loadRefs()
	t.app.toast("success", i18n.Sprintf("Branch %s created", name))
	t.app.invalidate()
}

// createBranchAtAndSwitch creates the branch at rev and checks it out.
// The caller owns the dirty-tree gate.
func (t *workspaceTab) createBranchAtAndSwitch(name, rev string) {
	t.mu.Lock()
	b := t.backend
	t.mu.Unlock()
	if b == nil {
		return
	}
	ctx, cancel := t.writeCtx()
	err := b.CreateBranchAt(ctx, name, rev)
	if err == nil {
		err = b.CheckoutBranch(ctx, name)
	}
	cancel()
	if err != nil {
		t.repoErr("create branch "+name, err)
		t.loadBranches()
		return
	}
	t.refreshAll()
	t.refreshBranch()
	t.loadBranches()
	t.loadRefs()
	t.app.toast("success", i18n.Sprintf("Switched to new branch %s", name))
	t.app.invalidate()
}

// stashAndCreateBranchAt stashes, creates the branch at rev and switches.
func (t *workspaceTab) stashAndCreateBranchAt(name, rev string) {
	t.mu.Lock()
	b := t.backend
	t.mu.Unlock()
	if b == nil {
		return
	}
	ctx, cancel := t.writeCtx()
	err := b.StashCreate(ctx, "auto-stash before switching to "+name)
	cancel()
	if err != nil {
		t.repoErr("stash before switch", err)
		return
	}
	t.createBranchAtAndSwitch(name, rev)
}
