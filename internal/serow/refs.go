package serow

// refs.go owns the branch/tag management verbs the picker's remote
// section, row menus and tag rows call, plus their listing loader.

import (
	"context"

	"github.com/antgroup/hugescm/internal/serow/files"
	"github.com/antgroup/hugescm/internal/serow/i18n"
	"github.com/egoist/mygo/ui"
)

// refsConfirmDialog draws the branch/tag delete confirm.
func (a *App) refsConfirmDialog() {
	if !a.confirm.refs.Peek() {
		return
	}
	kind, name := a.confirm.refsKind, a.confirm.refsName
	noun := i18n.T("branch")
	title := i18n.T("Delete branch")
	if kind == "tag" {
		noun = i18n.T("tag")
		title = i18n.T("Delete tag")
	}
	msg := i18n.Sprintf("Delete %s %s? This cannot be undone.", noun, name)
	ui.AlertDialog(a.confirm.refs, title, msg,
		ui.AlertButton{Label: i18n.T("Cancel")},
		ui.AlertButton{Label: i18n.T("Delete"), Destructive: true, OnClick: func() {
			if t := a.tab(); t != nil {
				if kind == "tag" {
					go t.deleteTag(name)
				} else {
					go t.deleteBranch(name)
				}
			}
		}})
}

// loadRefs lists remote branches and tags for the picker.
func (t *workspaceTab) loadRefs() {
	t.mu.Lock()
	b := t.backend
	t.mu.Unlock()
	if b == nil {
		return
	}
	ctx, cancel := t.readCtx()
	go func() {
		defer cancel()
		remotes, rerr := b.RemoteBranches(ctx)
		tags, terr := b.Tags(ctx)
		if rerr != nil && terr != nil {
			return
		}
		t.app.postUI(func() {
			if t.remotesOut != nil {
				t.remotesOut.Set(remotes)
			}
			if t.tagsOut != nil {
				t.tagsOut.Set(tags)
			}
		})
		t.app.wake()
	}()
}

// promptNewTag puts the picker's filter into tag-name mode at HEAD.
func (a *App) promptNewTag() {
	a.branchPicker.mode = "tag"
	a.branchPicker.renameFrom = ""
	a.branchPicker.compareFor, a.branchPicker.compareLabel = "", ""
	a.branchPicker.placeholder.Set("Tag name…")
	a.branchPicker.query.Set("")
	a.branchPicker.open.Set(true)
	a.invalidate()
}

// promptRenameBranch puts the picker's filter into rename mode,
// prefilled with the branch's own name.
func (a *App) promptRenameBranch(name string) {
	a.branchPicker.mode = "rename"
	a.branchPicker.renameFrom = name
	a.branchPicker.compareFor, a.branchPicker.compareLabel = "", ""
	a.branchPicker.placeholder.Set("New branch name…")
	a.branchPicker.query.Set(name)
	a.branchPicker.open.Set(true)
	a.invalidate()
}

// submitBranchPrompt runs the picker's name field for its mode.
func (a *App) submitBranchPrompt(text string) {
	mode, from := a.branchPicker.mode, a.branchPicker.renameFrom
	a.branchPicker.mode, a.branchPicker.renameFrom = "", ""
	t := a.tab()
	if t == nil {
		return
	}
	switch mode {
	case "tag":
		go t.createTag(text)
	case "rename":
		go t.renameBranch(from, text)
	}
}

// pickRemoteBranch switches to a remote-tracking branch, gating a dirty
// set behind the same stash confirm the local switch uses.
func (a *App) pickRemoteBranch(remote, name string) {
	t := a.tab()
	if t == nil {
		return
	}
	staged, unstaged := t.stagedSnapshot(), t.unstagedSnapshot()
	if dirty := len(files.MergeChanges(staged, unstaged)); dirty > 0 {
		a.mu.Lock()
		a.branchPicker.switchRemote = remote
		a.branchPicker.switchDetached, a.branchPicker.switchCreateRev = "", ""
		a.branchPicker.switchBranch = name
		a.branchPicker.switchCount = dirty
		a.branchPicker.switchOpen.Set(true)
		a.mu.Unlock()
		a.invalidate()
		return
	}
	go t.checkoutRemoteBranch(remote, name)
}

// confirmRefDelete asks before a branch or tag leaves.
func (a *App) confirmRefDelete(kind, name string) {
	a.mu.Lock()
	if a.confirm.refs.Peek() {
		a.mu.Unlock()
		return
	}
	a.confirm.refsKind, a.confirm.refsName = kind, name
	a.confirm.refs.Set(true)
	a.mu.Unlock()
	a.invalidate()
}

// setUpstream points a local branch at a remote-tracking branch and
// refreshes the sync readout.
func (t *workspaceTab) setUpstream(localBranch, remote, remoteBranch string) {
	b := t.remoteBackend()
	if b == nil {
		return
	}
	ctx, cancel := t.writeCtx()
	err := b.SetUpstream(ctx, localBranch, remote, remoteBranch)
	cancel()
	if err != nil {
		t.repoErr("set upstream", err)
		return
	}
	t.app.toast("success", i18n.Sprintf("Upstream of %s set to %s/%s", localBranch, remote, remoteBranch))
	t.loadSync()
	t.loadBranches()
	t.app.invalidate()
}

// renameBranch renames a local branch and refreshes its readouts.
func (t *workspaceTab) renameBranch(from, to string) {
	t.mu.Lock()
	b := t.backend
	t.mu.Unlock()
	if b == nil {
		return
	}
	ctx, cancel := t.writeCtx()
	err := b.RenameBranch(ctx, from, to)
	cancel()
	if err != nil {
		t.repoErr("rename branch", err)
		return
	}
	t.refreshBranch()
	t.loadBranches()
	t.loadSync()
	t.app.toast("success", "Branch renamed")
	t.app.invalidate()
}

// deleteBranch removes a local branch after the confirm.
func (t *workspaceTab) deleteBranch(name string) {
	t.mu.Lock()
	b := t.backend
	t.mu.Unlock()
	if b == nil {
		return
	}
	ctx, cancel := t.writeCtx()
	err := b.DeleteBranch(ctx, name)
	cancel()
	if err != nil {
		t.repoErr("delete branch", err)
		return
	}
	t.loadBranches()
	t.app.toast("success", "Branch deleted")
	t.app.invalidate()
}

// createTag writes a lightweight tag at HEAD.
func (t *workspaceTab) createTag(name string) {
	t.createTagAt(name, "HEAD")
}

// createTagAt writes a lightweight tag at target.
func (t *workspaceTab) createTagAt(name, target string) {
	t.createTagAtWithMessage(name, target, "")
}

// createTagAtWithMessage writes an annotated tag when message is
// non-empty and a lightweight one otherwise.
func (t *workspaceTab) createTagAtWithMessage(name, target, message string) {
	t.mu.Lock()
	b := t.backend
	t.mu.Unlock()
	if b == nil {
		return
	}
	ctx, cancel := t.writeCtx()
	err := b.CreateTag(ctx, name, target, message)
	cancel()
	if err != nil {
		t.repoErr("create tag "+name, err)
		return
	}
	t.loadRefs()
	t.app.toast("success", "Tag created")
	t.app.invalidate()
}

// deleteTag removes a tag after the confirm.
func (t *workspaceTab) deleteTag(name string) {
	t.mu.Lock()
	b := t.backend
	t.mu.Unlock()
	if b == nil {
		return
	}
	ctx, cancel := t.writeCtx()
	err := b.DeleteTag(ctx, name)
	cancel()
	if err != nil {
		t.repoErr("delete tag", err)
		return
	}
	t.loadRefs()
	t.app.toast("success", "Tag deleted")
	t.app.invalidate()
}

// checkoutRemoteBranch creates the tracking branch and switches; the
// remote fetch can outlast a local verb, so it uses the remote deadline.
func (t *workspaceTab) checkoutRemoteBranch(remote, name string) {
	t.mu.Lock()
	b := t.backend
	t.mu.Unlock()
	if b == nil {
		return
	}
	ctx, cancel := context.WithTimeout(t.baseCtx(), repoRemoteTimeout)
	err := b.CheckoutRemoteBranch(ctx, remote, name)
	cancel()
	if err != nil {
		t.repoErr("checkout remote branch", err)
		return
	}
	t.refreshAll()
	t.refreshBranch()
	t.loadBranches()
	t.loadRefs()
	t.app.toast("success", i18n.Sprintf("Switched to %s/%s", remote, name))
	t.app.invalidate()
}

// stashAndCheckoutRemote stashes the dirty set, then checks out the
// remote branch. The stash stays for the user.
func (t *workspaceTab) stashAndCheckoutRemote(remote, name string) {
	t.mu.Lock()
	b := t.backend
	t.mu.Unlock()
	if b == nil {
		return
	}
	ctx, cancel := t.writeCtx()
	err := b.StashCreate(ctx, "auto-stash before switching to "+remote+"/"+name)
	cancel()
	if err != nil {
		t.repoErr("stash before switch", err)
		return
	}
	t.app.toast("info", "Stashed changes; switching")
	t.loadStatus()
	t.loadStashes(true)
	t.checkoutRemoteBranch(remote, name)
}
