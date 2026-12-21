package serow

// stashactions.go owns the stash menu's verbs: staged-only, message,
// default all-changes sweep, single apply/pop/drop and drop-all, plus
// the stash message prompt's handlers.

import (
	"strings"

	"github.com/antgroup/hugescm/internal/serow/git"
	"github.com/antgroup/hugescm/internal/serow/i18n"
)

// ---- stash actions ----

// stashAll tucks the whole working set away (untracked included).
func (t *workspaceTab) stashAll() {
	t.stashWith(git.StashOptions{}, "Stashed all changes")
}

// stashStaged tucks only the staged changes away.
func (t *workspaceTab) stashStaged() {
	t.stashWith(git.StashOptions{StagedOnly: true}, "Stashed staged changes")
}

// stashWithMessage stashes the working set with the user's message.
func (t *workspaceTab) stashWithMessage(msg string) {
	t.stashWith(git.StashOptions{Message: msg}, "Stashed all changes")
}

// stashWith runs one stash push with its switches and refreshes.
func (t *workspaceTab) stashWith(opts git.StashOptions, toast string) {
	t.mu.Lock()
	b := t.backend
	t.mu.Unlock()
	if b == nil {
		return
	}
	ctx, cancel := t.writeCtx()
	err := b.StashCreateWith(ctx, opts)
	cancel()
	if err != nil {
		t.repoErr("stash", err)
	} else {
		t.app.toast("success", toast)
	}
	t.loadStatus()
	t.loadStashes()
}

// stashDropAllApply removes every stash entry after the confirm.
func (t *workspaceTab) stashDropAllApply() {
	t.mu.Lock()
	b := t.backend
	t.mu.Unlock()
	if b == nil {
		return
	}
	ctx, cancel := t.writeCtx()
	err := b.StashDropAll(ctx)
	cancel()
	if err != nil {
		t.repoErr("drop all stashes", err)
		return
	}
	t.app.toast("success", "All stashes dropped")
	t.loadStashes()
}

// openStashPrompt opens the stash-with-message dialog.
func (a *App) openStashPrompt() {
	a.ensureStashPromptSignals()
	r := &a.stashPrompt
	r.err = ""
	r.text.Set("")
	r.open.Set(true)
	a.invalidate()
}

// submitStashPrompt validates the message and starts the stash.
func (a *App) submitStashPrompt() {
	r := &a.stashPrompt
	if r.open == nil || !r.open.Peek() {
		return
	}
	msg := strings.TrimSpace(r.text.Peek())
	if msg == "" {
		r.err = i18n.T("Enter a message.")
		a.invalidate()
		return
	}
	r.open.Set(false)
	r.err = ""
	a.invalidate()
	if t := a.tab(); t != nil {
		go t.stashWithMessage(msg)
	}
}

// askDropAllStashes opens the drop-all-stashes confirm.
func (a *App) askDropAllStashes() {
	a.mu.Lock()
	if a.confirm.dropAll.Peek() {
		a.mu.Unlock()
		return
	}
	a.confirm.dropAll.Set(true)
	a.mu.Unlock()
	a.invalidate()
}

// stashApplyApply applies or pops stash@{i} and re-aims the pick by
// content hash.
func (t *workspaceTab) stashApplyApply(i int, pop bool) {
	t.mu.Lock()
	b := t.backend
	kept := ""
	if t.selStash >= 0 && t.selStash < len(t.stashes) {
		kept = t.stashes[t.selStash].HashHex // the pane's stash, by content
	}
	t.mu.Unlock()
	if b == nil {
		return
	}
	ctx, cancel := t.writeCtx()
	err := b.StashApply(ctx, i, pop)
	cancel()
	if err != nil {
		verb := "stash apply"
		if pop {
			verb = "stash pop"
		}
		t.repoErr(verb, err)
	} else {
		word := "applied"
		if pop {
			word = "popped"
		}
		t.app.toast("success", i18n.Sprintf("Stash %s", word))
		t.loadStatus()
	}
	t.loadStashes()
	t.refocusStash(kept)
}

// stashDropApply deletes stash@{i} and refreshes the list.
func (t *workspaceTab) stashDropApply(i int) {
	t.mu.Lock()
	b := t.backend
	kept := ""
	if t.selStash >= 0 && t.selStash < len(t.stashes) {
		kept = t.stashes[t.selStash].HashHex // the pane's stash, by content
	}
	t.mu.Unlock()
	if b == nil {
		return
	}
	ctx, cancel := t.writeCtx()
	err := b.StashDrop(ctx, i)
	cancel()
	if err != nil {
		t.repoErr("stash drop", err)
	} else {
		t.app.toast("success", "Stash dropped")
		t.loadStashes()
	}
	t.refocusStash(kept)
}

// refocusStash moves the pick to where the stash with this hash sits.
func (t *workspaceTab) refocusStash(hash string) {
	t.mu.Lock()
	defer t.mu.Unlock()
	if hash == "" {
		return
	}
	t.selStash, t.selStashID = -1, ""
	for _, s := range t.stashes {
		if s.HashHex == hash {
			t.selStash, t.selStashID = s.Index, s.HashHex
			// The moved pick fetches its own copy next pass.
			t.stashKey = ""
			break
		}
	}
}
