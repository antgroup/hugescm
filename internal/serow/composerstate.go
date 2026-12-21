package serow

import (
	"github.com/egoist/mygo/ui"

	"github.com/antgroup/hugescm/internal/serow/git"
)

// composerstate.go groups the commit composer's state: the draft text,
// the per-commit switches, amend mode and the one-shot clear hand-off.
// The workspaceTab embeds it so the lanes and actions keep their short
// field names.

// composerState is one tab's draft and amend mode.
type composerState struct {
	commitMsg *ui.Signal[string] // the UI thread owns the TextArea binding

	amending    bool   // the composer is in amend mode
	draftBackup string // the draft as it stood before amend mode began
	amendBase   string // the tip amend mode was entered on

	committing string // the in-flight commit's verb

	// commitOpts are the commit box menu's switches. AllowEmpty is one-
	// shot (cleared after a landed commit); Sign and NoVerify persist per
	// tab. commitTemplate is the commit.template prefill parked by its
	// loader for the frame to seed into an empty draft.
	commitOpts     git.CommitOptions
	commitTemplate string

	// clearCommitMsg asks the UI thread to empty the composer.
	clearCommitMsg bool
}
