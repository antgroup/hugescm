package crane

// composerstate.go groups the commit composer's state: the draft text,
// amend mode and the one-shot clear hand-off. The workspaceTab embeds
// it so the lanes and actions keep their short field names.

// composerState is one tab's draft and amend mode.
type composerState struct {
	commitMsg string // the UI thread owns the TextArea binding

	amending    bool   // the composer is in amend mode
	draftBackup string // the draft as it stood before amend mode began
	amendBase   string // the tip amend mode was entered on

	committing string // the in-flight commit's verb

	// clearCommitMsg asks the UI thread to empty the composer.
	clearCommitMsg bool
}
