package serow

// repolifecycle.go owns V5's repository lifecycle verbs: the
// Initialize / Clone repository dialog, its background run and the
// capability seams the welcome page and repo menu hide unsupported
// verbs with.

import (
	"context"
	"path/filepath"
	"strings"

	"github.com/antgroup/hugescm/internal/serow/git"
	"github.com/antgroup/hugescm/internal/serow/i18n"
	"github.com/egoist/mygo"
)

// initKindsFn and cloneKindsFn are the capability queries behind the
// lifecycle entries; tests replace them to exercise the hidden states.
var (
	initKindsFn  = git.InitKinds
	cloneKindsFn = git.CloneKinds
)

// openInitDialog opens Initialize repository when some kind can init.
func (a *App) openInitDialog() {
	kinds := initKindsFn()
	if len(kinds) == 0 {
		return
	}
	a.showRepoDialog("init", kinds)
}

// openCloneDialog opens Clone repository when some kind can clone.
func (a *App) openCloneDialog() {
	kinds := cloneKindsFn()
	if len(kinds) == 0 {
		return
	}
	a.showRepoDialog("clone", kinds)
}

// showRepoDialog resets the shared dialog into mode with the supported
// kinds.
func (a *App) showRepoDialog(mode string, kinds []string) {
	a.closePickers()
	a.ensureRepoDialogSignals()
	r := &a.repoDialog
	r.mode = mode
	r.kinds = append([]string(nil), kinds...)
	r.err, r.busy = "", false
	r.kind.Set(0)
	r.url.Set("")
	r.path.Set("")
	r.open.Set(true)
	a.invalidate()
}

// submitRepoDialog validates the fields and starts the lifecycle verb.
func (a *App) submitRepoDialog() {
	r := &a.repoDialog
	if r.open == nil || !r.open.Peek() || r.busy {
		return
	}
	path := strings.TrimSpace(r.path.Peek())
	url := strings.TrimSpace(r.url.Peek())
	switch r.mode {
	case "init":
		if path == "" {
			r.err = i18n.T("A repository folder is required.")
			a.invalidate()
			return
		}
	case "clone":
		if url == "" {
			r.err = i18n.T("A repository URL is required.")
			a.invalidate()
			return
		}
		if path == "" {
			r.err = i18n.T("A destination folder is required.")
			a.invalidate()
			return
		}
	default:
		return
	}
	kind := ""
	if idx := r.kind.Peek(); idx >= 0 && idx < len(r.kinds) {
		kind = r.kinds[idx]
	}
	if kind == "" {
		return
	}
	abs, err := filepath.Abs(path)
	if err != nil {
		r.err = err.Error()
		a.invalidate()
		return
	}
	mode := r.mode
	r.err = ""
	r.busy = true
	a.invalidate()
	go a.runRepoDialog(mode, kind, url, abs)
}

// runRepoDialog runs the backend verb off the frame and lands its
// outcome: a refusal stays inline, a success closes and opens the tab.
func (a *App) runRepoDialog(mode, kind, url, path string) {
	ctx, cancel := context.WithTimeout(context.Background(), repoRemoteTimeout)
	var err error
	if mode == "init" {
		err = git.InitRepository(ctx, kind, path)
	} else {
		err = git.CloneRepository(ctx, kind, url, path)
	}
	cancel()
	if err != nil {
		msg := lifecycleErrText(err)
		a.postUI(func() {
			r := &a.repoDialog
			if r.open == nil || !r.open.Peek() || r.mode != mode {
				return
			}
			r.busy = false
			r.err = msg
			a.invalidate()
		})
		return
	}
	a.postUI(func() {
		r := &a.repoDialog
		if r.open != nil && r.open.Peek() {
			r.open.Set(false)
		}
		r.busy = false
		a.invalidate()
		a.requestOpenTab(path)
	})
}

// lifecycleErrText keeps an inline backend refusal one line long.
func lifecycleErrText(err error) string {
	msg := strings.TrimSpace(err.Error())
	if i := strings.IndexByte(msg, '\n'); i >= 0 {
		msg = msg[:i] + "…"
	}
	return msg
}

// browseRepoDialogPath fills the dialog's path from the native folder
// chooser.
func (a *App) browseRepoDialogPath() {
	r := &a.repoDialog
	if r.open == nil || !r.open.Peek() || r.busy {
		return
	}
	title := "Choose repository folder"
	if r.mode == "clone" {
		title = "Choose destination folder"
	}
	paths, err := mygo.Dialog.Open(mygo.OpenDialogOptions{
		Directory:         true,
		Title:             i18n.T(title),
		CreateDirectories: true,
	})
	if err != nil || len(paths) == 0 {
		return
	}
	r.path.Set(paths[0])
	r.err = ""
	a.invalidate()
}
