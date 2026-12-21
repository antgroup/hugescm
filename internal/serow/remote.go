package serow

// remote.go owns the workbench's one remote-verb slot (fetch, pull,
// push): the off-frame call, the busy face the status chip reads, the
// cancel verb and the refresh after a landing.

import (
	"context"
	"errors"
	"time"

	"github.com/antgroup/hugescm/internal/serow/files"
	"github.com/antgroup/hugescm/internal/serow/git"
	"github.com/antgroup/hugescm/internal/serow/i18n"
	"github.com/egoist/mygo/ui"
)

// remoteVerbLabel names one verb for the chip, menu and toast.
func remoteVerbLabel(op string) string {
	switch op {
	case "fetch":
		return i18n.T("Fetch")
	case "pull":
		return i18n.T("Pull")
	case "push":
		return i18n.T("Push")
	case "publish":
		return i18n.T("Publish Branch")
	case "push-tags":
		return i18n.T("Push tags")
	}
	return i18n.T("Sync")
}

// repoRemoteTimeout is wider than a local verb's: a fetch or push of a
// large repository legitimately runs for minutes. Cancel remains the
// user's answer to a hung remote.
const repoRemoteTimeout = 15 * time.Minute

// remoteBackend snapshots the tab's backend for an off-frame verb.
func (t *workspaceTab) remoteBackend() git.RepoBackend {
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.backend
}

// beginRemote claims the tab's remote slot. A second verb while one is
// in flight is dropped, not queued.
func (t *workspaceTab) beginRemote(op string) (context.Context, uint64, bool) {
	t.mu.Lock()
	if t.remoteBusy != "" {
		t.mu.Unlock()
		return nil, 0, false
	}
	ctx, cancel := context.WithTimeout(t.baseCtx(), repoRemoteTimeout)
	t.remoteBusy = op
	t.remoteCancel = cancel
	t.remoteGen++
	gen := t.remoteGen
	t.mu.Unlock()
	t.publishRemote(op)
	t.app.invalidate()
	return ctx, gen, true
}

// publishRemote moves the busy face into its signal on the frame.
func (t *workspaceTab) publishRemote(op string) {
	if t.remoteOut == nil {
		return
	}
	sig := t.remoteOut
	t.app.postUI(func() { sig.Set(op) })
}

// cancelRemote stops the in-flight verb; its landing clears the slot
// and stays quiet about the cancellation.
func (t *workspaceTab) cancelRemote() {
	t.mu.Lock()
	cancel := t.remoteCancel
	t.mu.Unlock()
	if cancel != nil {
		cancel()
	}
}

// landRemote clears the slot and reports one remote verb's outcome.
func (t *workspaceTab) landRemote(op string, gen uint64, err error) {
	t.mu.Lock()
	if t.remoteGen != gen || t.remoteBusy != op {
		t.mu.Unlock()
		return
	}
	cancel := t.remoteCancel
	t.remoteBusy, t.remoteCancel = "", nil
	t.mu.Unlock()
	if cancel != nil {
		cancel()
	}
	t.publishRemote("")
	if t.closed.Load() {
		return
	}
	if err != nil {
		if errors.Is(err, context.Canceled) {
			// A canceled pull or sync may have stopped between fetch and
			// merge; refresh the rows so the worktree is read as it stands.
			if op == "pull" || op == "sync" {
				t.refreshAll()
				msg := "Pull canceled; check the working tree"
				if op == "sync" {
					msg = "Sync canceled; check the working tree"
				}
				t.app.toast("info", msg)
			}
			t.app.invalidate()
			return
		}
		errMsg := friendlyRemoteErr(err)
		if op == "push-tags" && errors.Is(err, git.ErrPushRejected) {
			errMsg = errors.New("tag push rejected; the remote has a different tag with the same name")
		}
		t.repoErr(op, errMsg)
		if errors.Is(err, git.ErrPullConflicts) {
			// The conflict markers are in the worktree; show the rows.
			t.refreshAll()
		}
		t.app.invalidate()
		return
	}
	switch op {
	case "fetch":
		t.loadSync()
		t.loadBranches()
		t.loadRefs()
	case "pull", "sync":
		t.refreshAll()
		t.refreshBranch()
	case "push", "publish":
		t.loadSync()
	}
	t.app.toast("success", remoteDoneLabel(op))
	t.app.invalidate()
}

// remoteDoneLabel is the success toast's verb.
func remoteDoneLabel(op string) string {
	switch op {
	case "fetch":
		return "Remote fetched"
	case "pull":
		return "Pulled"
	case "push":
		return "Pushed"
	case "publish":
		return "Branch published"
	case "sync":
		return "Synced"
	case "push-tags":
		return "Tags pushed"
	}
	return "Done"
}

// friendlyRemoteErr turns the backend's sentinels into a sentence the
// banner can carry.
func friendlyRemoteErr(err error) error {
	switch {
	case errors.Is(err, git.ErrPullConflicts):
		return errors.New("pull stopped with conflicts; resolve them from the Changes banner")
	case errors.Is(err, git.ErrPushRejected):
		return errors.New("push rejected; pull first or push from a terminal")
	case errors.Is(err, git.ErrNoUpstream):
		return errors.New("the branch has no upstream; set one from the branch menu")
	case errors.Is(err, git.ErrNoRemote):
		return errors.New("the repository has no remote")
	}
	return err
}

// fetchRemote updates the remote-tracking refs.
func (t *workspaceTab) fetchRemote() {
	b := t.remoteBackend()
	if b == nil {
		return
	}
	ctx, gen, ok := t.beginRemote("fetch")
	if !ok {
		return
	}
	go func() {
		err := b.Fetch(ctx)
		t.landRemote("fetch", gen, err)
	}()
}

// fetchRemoteNamed fetches one configured remote.
func (t *workspaceTab) fetchRemoteNamed(remote string) {
	b := t.remoteBackend()
	if b == nil {
		return
	}
	ctx, gen, ok := t.beginRemote("fetch")
	if !ok {
		return
	}
	go func() {
		err := b.FetchRemote(ctx, remote)
		t.landRemote("fetch", gen, err)
	}()
}

// pullRemote gates a dirty set behind the stash confirm.
func (t *workspaceTab) pullRemote() {
	if t.remoteBackend() == nil {
		return
	}
	staged, unstaged := t.stagedSnapshot(), t.unstagedSnapshot()
	t.mu.Lock()
	configured, busy := t.sync.Configured(), t.remoteBusy
	t.mu.Unlock()
	if busy != "" {
		return
	}
	if !configured {
		t.app.toast("error", "No upstream branch; set one from the branch menu")
		return
	}
	if n := len(files.MergeChanges(staged, unstaged)); n > 0 {
		t.app.confirmPullDirty(n)
		return
	}
	t.pullRemoteNow()
}

// pullRemoteNow runs the pull with a clean worktree.
func (t *workspaceTab) pullRemoteNow() {
	b := t.remoteBackend()
	if b == nil {
		return
	}
	ctx, gen, ok := t.beginRemote("pull")
	if !ok {
		return
	}
	go func() {
		err := b.Pull(ctx)
		t.landRemote("pull", gen, err)
	}()
}

// stashAndPull stashes the dirty set, then pulls. The stash stays for
// the user, as the dirty branch switch's does.
func (t *workspaceTab) stashAndPull() {
	b := t.remoteBackend()
	if b == nil {
		return
	}
	ctx, cancel := t.writeCtx()
	err := b.StashCreate(ctx, "auto-stash before pull")
	cancel()
	if err != nil {
		t.repoErr("stash before pull", err)
		return
	}
	t.app.toast("info", "Stashed changes; pulling")
	t.loadStatus()
	t.loadStashes(true)
	t.pullRemoteNow()
}

// pushRemote publishes the current branch; a branch without an upstream
// publishes as VS Code's Publish Branch and starts tracking.
func (t *workspaceTab) pushRemote() {
	b := t.remoteBackend()
	if b == nil {
		return
	}
	t.mu.Lock()
	configured := t.sync.Configured()
	t.mu.Unlock()
	op := "push"
	if !configured {
		op = "publish"
	}
	ctx, gen, ok := t.beginRemote(op)
	if !ok {
		return
	}
	go func() {
		err := b.Push(ctx)
		t.landRemote(op, gen, err)
	}()
}

// syncRemote runs pull then push behind the same dirty-tree gate as pull.
// A pull conflict stops the sync there and lands in the existing
// conflict flow; the push step never runs.
func (t *workspaceTab) syncRemote() {
	if t.remoteBackend() == nil {
		return
	}
	staged, unstaged := t.stagedSnapshot(), t.unstagedSnapshot()
	t.mu.Lock()
	configured, busy := t.sync.Configured(), t.remoteBusy
	t.mu.Unlock()
	if busy != "" {
		return
	}
	if !configured {
		t.app.toast("error", "No upstream branch; set one from the branch menu")
		return
	}
	if n := len(files.MergeChanges(staged, unstaged)); n > 0 {
		t.app.confirmSyncDirty(n)
		return
	}
	t.syncRemoteNow()
}

// syncRemoteNow runs pull then push on a clean worktree.
func (t *workspaceTab) syncRemoteNow() {
	b := t.remoteBackend()
	if b == nil {
		return
	}
	ctx, gen, ok := t.beginRemote("sync")
	if !ok {
		return
	}
	go func() {
		if err := b.Pull(ctx); err != nil {
			t.landRemote("sync", gen, err)
			return
		}
		err := b.Push(ctx)
		t.landRemote("sync", gen, err)
	}()
}

// stashAndSync stashes the dirty set, then syncs; like stashAndPull the
// stash stays for the user.
func (t *workspaceTab) stashAndSync() {
	b := t.remoteBackend()
	if b == nil {
		return
	}
	ctx, cancel := t.writeCtx()
	err := b.StashCreate(ctx, "auto-stash before sync")
	cancel()
	if err != nil {
		t.repoErr("stash before sync", err)
		return
	}
	t.app.toast("info", "Stashed changes; syncing")
	t.loadStatus()
	t.loadStashes(true)
	t.syncRemoteNow()
}

// pushTagsRemote publishes every local tag to the publishing remote.
func (t *workspaceTab) pushTagsRemote() {
	b := t.remoteBackend()
	if b == nil || !b.CanPushTags() {
		return
	}
	ctx, gen, ok := t.beginRemote("push-tags")
	if !ok {
		return
	}
	go func() {
		err := b.PushTags(ctx)
		t.landRemote("push-tags", gen, err)
	}()
}

// confirmPullDirty asks before stashing a counted change set for a pull.
func (a *App) confirmPullDirty(count int) {
	a.confirmDirtyChange(count, false)
}

// confirmSyncDirty asks before stashing a counted change set for a sync.
func (a *App) confirmSyncDirty(count int) {
	a.confirmDirtyChange(count, true)
}

// confirmDirtyChange parks the dirty-tree confirm; sync switches its
// wording and action to the pull-then-push flow.
func (a *App) confirmDirtyChange(count int, sync bool) {
	a.mu.Lock()
	if a.confirm.pull.Peek() {
		a.mu.Unlock()
		return
	}
	a.confirm.pullCount = count
	a.confirm.pullSync = sync
	a.confirm.pull.Set(true)
	a.mu.Unlock()
	a.invalidate()
}

// pullConfirmDialog draws the dirty-pull / dirty-sync stash confirm.
func (a *App) pullConfirmDialog() {
	if !a.confirm.pull.Peek() {
		return
	}
	count := a.confirm.pullCount
	if a.confirm.pullSync {
		msg := i18n.Sprintf("Your working set has %d changed file%s. Stash them and sync?",
			count, pluralSuffix(count))
		ui.AlertDialog(a.confirm.pull, i18n.T("Sync"), msg,
			ui.AlertButton{Label: i18n.T("Stash and sync"), OnClick: func() {
				if t := a.tab(); t != nil {
					go t.stashAndSync()
				}
			}},
			ui.AlertButton{Label: i18n.T("Cancel")})
		return
	}
	msg := i18n.Sprintf("Your working set has %d changed file%s. Stash them and pull?",
		count, pluralSuffix(count))
	ui.AlertDialog(a.confirm.pull, i18n.T("Pull"), msg,
		ui.AlertButton{Label: i18n.T("Stash and pull"), OnClick: func() {
			if t := a.tab(); t != nil {
				go t.stashAndPull()
			}
		}},
		ui.AlertButton{Label: i18n.T("Cancel")})
}
