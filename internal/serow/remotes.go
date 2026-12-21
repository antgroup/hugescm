package serow

// remotes.go owns the remote management dialog's verbs: opening the
// list, adding and removing configured remotes.

import (
	"strings"

	"github.com/antgroup/hugescm/internal/serow/i18n"
)

// openRemotes opens the remotes dialog for the active repository.
func (a *App) openRemotes() {
	t := a.tab()
	if t == nil {
		return
	}
	b := t.remoteBackend()
	if b == nil || !b.CanRemoteManage() {
		return
	}
	a.ensureRemoteSignals()
	a.closePickers()
	r := &a.remotes
	r.root = t.root
	r.rows = nil
	r.err = ""
	r.editing = ""
	r.name.Set("")
	r.url.Set("")
	r.editURL.Set("")
	r.open.Set(true)
	a.invalidate()
	go a.loadRemotes(t, t.root)
}

// loadRemotes reads the configured remotes and lands them on the dialog.
func (a *App) loadRemotes(t *workspaceTab, root string) {
	b := t.remoteBackend()
	if b == nil {
		return
	}
	ctx, cancel := t.readCtx()
	rows, err := b.RemoteList(ctx)
	cancel()
	a.postUI(func() {
		if a.remotes.root != root {
			return
		}
		if err != nil {
			a.remotes.err = err.Error()
		} else {
			a.remotes.rows = rows
		}
		a.invalidate()
	})
}

// submitAddRemote validates the add form and runs AddRemote.
func (a *App) submitAddRemote() {
	r := &a.remotes
	if r.open == nil || !r.open.Peek() {
		return
	}
	name := strings.TrimSpace(r.name.Peek())
	url := strings.TrimSpace(r.url.Peek())
	if name == "" || url == "" {
		r.err = i18n.T("Remote name and URL are required.")
		a.invalidate()
		return
	}
	t := a.tab()
	if t == nil || t.root != r.root {
		r.open.Set(false)
		a.invalidate()
		return
	}
	r.err = ""
	a.invalidate()
	go t.addRemote(r.root, name, url)
}

// confirmRemoveRemote asks before a remote leaves the config.
func (a *App) confirmRemoveRemote(name string) {
	a.ensureDialogSignals()
	a.confirm.remoteName = name
	a.confirm.remote.Set(true)
	a.invalidate()
}

// addRemote writes the remote and refreshes the dialog and the refs.
func (t *workspaceTab) addRemote(root, name, url string) {
	b := t.remoteBackend()
	if b == nil {
		return
	}
	ctx, cancel := t.writeCtx()
	err := b.AddRemote(ctx, name, url)
	cancel()
	if err != nil {
		t.app.postUI(func() {
			if a := t.app; a != nil && a.remotes.root == root {
				a.remotes.err = err.Error()
				a.invalidate()
			}
		})
		return
	}
	t.app.postUI(func() {
		if a := t.app; a != nil && a.remotes.root == root {
			a.remotes.err = ""
			a.remotes.name.Set("")
			a.remotes.url.Set("")
			a.invalidate()
		}
	})
	t.loadRefs()
	t.loadSync()
	t.app.toast("success", i18n.Sprintf("Remote %s added", name))
	if a := t.app; a != nil {
		go a.loadRemotes(t, root)
	}
	t.app.invalidate()
}

// removeRemote drops the remote and refreshes the dialog, refs and sync.
func (t *workspaceTab) removeRemote(root, name string) {
	b := t.remoteBackend()
	if b == nil {
		return
	}
	ctx, cancel := t.writeCtx()
	err := b.RemoveRemote(ctx, name)
	cancel()
	if err != nil {
		t.repoErr("remove remote "+name, err)
		return
	}
	t.loadRefs()
	t.loadSync()
	t.loadBranches()
	t.app.toast("success", i18n.Sprintf("Remote %s removed", name))
	if a := t.app; a != nil {
		go a.loadRemotes(t, root)
	}
	t.app.invalidate()
}

// fetchRemoteRow runs FetchRemote for one dialog row.
func (a *App) fetchRemoteRow(name string) {
	t := a.tab()
	if t == nil || (a.remotes.root != "" && t.root != a.remotes.root) {
		return
	}
	t.fetchRemoteNamed(name)
}

// startEditRemote opens the inline URL editor on one row.
func (a *App) startEditRemote(name, url string) {
	r := &a.remotes
	if r.open == nil || !r.open.Peek() {
		return
	}
	a.ensureRemoteSignals()
	r.editing = name
	r.err = ""
	r.editURL.Set(url)
	a.invalidate()
}

// cancelEditRemote closes the inline URL editor.
func (a *App) cancelEditRemote() {
	r := &a.remotes
	if r.open == nil {
		return
	}
	r.editing = ""
	r.err = ""
	r.editURL.Set("")
	a.invalidate()
}

// submitEditRemote validates the inline URL field and writes the remote.
func (a *App) submitEditRemote() {
	r := &a.remotes
	if r.open == nil || !r.open.Peek() || r.editing == "" {
		return
	}
	url := strings.TrimSpace(r.editURL.Peek())
	if url == "" {
		r.err = i18n.T("Remote URL is required.")
		a.invalidate()
		return
	}
	t := a.tab()
	if t == nil || t.root != r.root {
		r.editing = ""
		r.err = ""
		a.invalidate()
		return
	}
	name := r.editing
	r.err = ""
	a.invalidate()
	go t.setRemoteURL(r.root, name, url)
}

// setRemoteURL rewrites one remote's URL and refreshes the dialog.
func (t *workspaceTab) setRemoteURL(root, name, url string) {
	b := t.remoteBackend()
	if b == nil {
		return
	}
	ctx, cancel := t.writeCtx()
	err := b.SetRemoteURL(ctx, name, url)
	cancel()
	if err != nil {
		t.app.postUI(func() {
			if a := t.app; a != nil && a.remotes.root == root {
				a.remotes.err = err.Error()
				a.invalidate()
			}
		})
		return
	}
	t.app.postUI(func() {
		if a := t.app; a != nil && a.remotes.root == root {
			a.remotes.err = ""
			a.remotes.editing = ""
			a.remotes.editURL.Set("")
			a.invalidate()
		}
	})
	t.loadSync()
	t.loadRefs()
	t.app.toast("success", i18n.Sprintf("Remote %s updated", name))
	if a := t.app; a != nil {
		go a.loadRemotes(t, root)
	}
	t.app.invalidate()
}
