package serow

// overlaystate.go groups the App's overlay state. Every confirm, picker
// and float owns a struct of its own, so a field's name only has to be
// unique inside its overlay rather than across all of them.

import (
	"github.com/egoist/mygo/ui"

	"github.com/antgroup/hugescm/internal/serow/git"
)

// overlayState groups the confirms, pickers and popovers.
type overlayState struct {
	confirm       confirmState
	saveConflict  saveConflictState
	branchPicker  branchPickerState
	refCreate     refCreateState
	stashPrompt   stashPromptState
	remotes       remoteState
	repoDialog    repoDialogState
	commandCenter commandCenterState
	symbol        symbolState
	search        searchState
	recents       recentsState
	help          helpState
	anchor        anchorState
}

// confirmState is every confirmation dialog's state.
type confirmState struct {
	path           string // the one-file confirm's path; kept for the caption
	open           *ui.Signal[bool]
	discardTargets []discardTarget
	discardRoot    string
	// discardTrash is true while every untracked target can reach the
	// platform trash; false makes the confirm promise a permanent delete.
	discardTrash bool

	undo        *ui.Signal[bool]
	undoSubject string
	undoHash    string

	// pull asks before stashing a dirty set for a pull (pullSync switches
	// the same dialog to the pull-then-push sync).
	pull      *ui.Signal[bool]
	pullCount int
	pullSync  bool

	// refs asks before deleting a branch or a tag.
	refs     *ui.Signal[bool]
	refsKind string
	refsName string

	// remote asks before removing a configured remote.
	remote     *ui.Signal[bool]
	remoteName string

	// mergeOp asks before continuing or aborting the operation in
	// progress; action is "continue" or "abort".
	mergeOp       *ui.Signal[bool]
	mergeOpAction string

	// mergeStart asks before stashing a dirty set for a merge, rebase,
	// cherry-pick or revert; op names the verb and label the target.
	mergeStart      *ui.Signal[bool]
	mergeStartOp    string
	mergeStartRev   string
	mergeStartLabel string
	mergeStartCount int

	drop     *ui.Signal[bool]
	dropName string
	dropIdx  int

	// dropAll asks before every stash entry leaves.
	dropAll *ui.Signal[bool]

	// lineDiscard asks before reverting selected diff lines.
	lineDiscard *ui.Signal[bool]
	lineRoot    string
	linePath    string
	lineNewSide bool
	lineStart   int
	lineEnd     int

	diagnostics     *ui.Signal[bool]
	diagnosticsKind git.DiagnosticActionKind
	diagnosticsTgt  string

	dirty    *ui.Signal[bool]
	dirtyIdx int
	dirtyKey string
	closeIdx int
	closeKey string
}

// saveConflictState is the save conflict's state: pending is guarded by
// App.mu; open and reload are UI-thread only.
type saveConflictState struct {
	pending *saveConflict
	open    *ui.Signal[bool]
	reload  *conflictReload
}

// branchPickerState is the branch picker float.
type branchPickerState struct {
	open       *ui.Signal[bool]
	query      *ui.Signal[string]
	sel        *ui.Signal[int]
	listScroll ui.ScrollState
	revealed   *ui.Signal[int]
	creating   bool
	newName    string
	// switchOpen asks before checking out a branch with work in flight.
	switchOpen   *ui.Signal[bool]
	switchBranch string
	switchCount  int
	// switchRemote names the remote of a pending remote-branch check
	// out; empty for a local switch.
	switchRemote string
	// switchDetached names a commit for a pending detached checkout and
	// switchCreateRev names a commit for a pending create-branch-and-
	// switch; both empty for an existing-branch switch.
	switchDetached  string
	switchCreateRev string
	// mode is "", "tag" or "rename": the picker's filter becomes the
	// name field and Enter submits it. renameFrom holds the source.
	mode       string
	renameFrom string
	// compareFor names the head revision when the picker chooses a
	// comparison base; compareLabel is what the placeholder shows.
	compareFor   string
	compareLabel string
	// placeholder is the filter's placeholder text; a signal so a mode
	// switch while open remounts the field with the right hint.
	placeholder *ui.Signal[string]
}

// refCreateState is the create-branch / create-tag dialog at a commit.
type refCreateState struct {
	open      *ui.Signal[bool]
	text      *ui.Signal[string]
	switchNew *ui.Signal[bool]
	annotated *ui.Signal[bool]   // tag only: create an annotated tag
	message   *ui.Signal[string] // tag only: annotation message
	kind      string             // "branch" | "tag"
	root      string
	rev       string
	label     string
	err       string
	busy      bool
}

// remoteState is the remotes dialog: the configured rows, the add form,
// the inline URL editor and its error.
type remoteState struct {
	open    *ui.Signal[bool]
	name    *ui.Signal[string]
	url     *ui.Signal[string]
	editURL *ui.Signal[string]
	editing string // remote row being edited; "" when none
	rows    []git.Remote
	root    string
	err     string
}

// stashPromptState is the stash-with-message dialog.
type stashPromptState struct {
	open *ui.Signal[bool]
	text *ui.Signal[string]
	err  string
}

// repoDialogState is the Initialize / Clone repository dialog: the
// mode, the form fields, the supported kinds and the inline error.
type repoDialogState struct {
	open  *ui.Signal[bool]
	mode  string // "init" | "clone"
	url   *ui.Signal[string]
	path  *ui.Signal[string]
	kind  *ui.Signal[int]
	kinds []string
	err   string
	busy  bool
}

// commandCenterState is the Command Center float: its open state, query
// and pick drive the widget directly, so typing and arrow keys never
// rebuild the window.
type commandCenterState struct {
	open     *ui.Signal[bool]
	query    *ui.Signal[string]
	sel      *ui.Signal[int]
	revealed *ui.Signal[int]
	scroll   ui.ScrollState
	walkKey  *ui.Signal[ccWalkKey] // the walk's tab and tree-index generation
	recent   []string              // command ids run this session, newest first
}

// symbolState is the Go to Symbol / definition / reference picker.
type symbolState struct {
	open  *ui.Signal[bool]
	mode  symbolMode
	query *ui.Signal[string]
	sel   *ui.Signal[int]
	note  string
	hint  string
	// static carries definition/reference picks (not fetched); fetch
	// modes read async instead.
	static   []symbolEntry
	job      *ui.Signal[symbolJob]
	fetchOn  bool
	async    *ui.Async[[]symbolEntry]
	path     string
	scroll   ui.ScrollState
	revealed *ui.Signal[int]
	ver      *ui.Signal[uint64] // a landing or a mode change moved the picker
	src      symbolSource       // test seam; nil means the real LSP source
}

// searchState is the workspace search float and its counted replace.
type searchState struct {
	open        *ui.Signal[bool]
	query       *ui.Signal[string]
	replaceText *ui.Signal[string]
	include     *ui.Signal[string] // comma-separated ripgrep globs
	exclude     *ui.Signal[string]
	matchCase   bool // force case sensitivity; off keeps smart case
	wholeWord   bool
	regex       bool
	// chordText asks the query field to drop the character an Option
	// chord types after the key the toggle took (macOS).
	chordText *ui.Signal[bool]
	history   []string // most recent first; persisted in the session
	sel       *ui.Signal[int]
	note      string
	hint      string
	// The scan is an async value keyed on job; fetchOn gates it.
	job      *ui.Signal[searchJob]
	fetchOn  bool
	async    *ui.Async[searchResult]
	scroll   ui.ScrollState
	revealed *ui.Signal[int]
	ver      *ui.Signal[uint64] // a key change moved the results
	src      searchSource       // test seam; nil means ripgrep

	// The counted replace waiting on its confirmation. The landing
	// pointer and the generations are guarded by App.mu.
	planOpen    *ui.Signal[bool]
	plan        *searchPlan
	planLanding *searchPlanLanding
	planGen     uint64
	replacing   bool
	replaceRes  *searchReplaceResult
	replaceGen  uint64
}

// recentsState is the recent-repositories picker.
type recentsState struct {
	open     *ui.Signal[bool]
	query    *ui.Signal[string]
	sel      *ui.Signal[int]
	revealed *ui.Signal[int]
	scroll   ui.ScrollState
}

// helpState is the keyboard cheat sheet (Cmd+/).
type helpState struct {
	open   *ui.Signal[bool]
	scroll ui.ScrollState
}

// anchorState records the tool row's and status bar's anchor boxes as
// they paint: a remade view's element has no box yet when a float places
// itself.
type anchorState struct {
	search, repo, branch ui.Rect
}
