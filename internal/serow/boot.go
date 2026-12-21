package serow

// boot.go resolves the command line into a form plan and prepares the
// app state each form needs before the first frame.

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"

	"github.com/antgroup/hugescm/internal/serow/tasks"
)

// bootPlan is the resolved launch: which window, and what it opens.
type bootPlan struct {
	form      surfaceForm
	path      string // absolute: repository dir, file or terminal base
	explicit  bool   // the path came from the command line, not the cwd
	shell     string
	profile   string
	cwd       string
	newWindow bool
	task      *tasks.Spec // task terminal window (internal launch)
}

// resolveBoot maps flags and the positional path to a form. base is the
// working directory relative paths resolve against (the second-instance
// handler passes the sender's directory).
func resolveBoot(cli *CLI, base string) (bootPlan, error) {
	if err := validateBootFlags(cli); err != nil {
		return bootPlan{}, err
	}
	raw := cli.Path
	if raw == "" {
		raw = base
	}
	abs, err := filepath.Abs(joinBase(base, raw))
	if err != nil {
		return bootPlan{}, err
	}
	form, err := resolveBootForm(cli, abs)
	if err != nil {
		return bootPlan{}, err
	}
	abs, err = validateBootFormPath(cli, form, abs)
	if err != nil {
		return bootPlan{}, err
	}
	plan := bootPlan{
		form:      form,
		path:      abs,
		explicit:  cli.Path != "",
		shell:     cli.Shell,
		profile:   cli.Profile,
		newWindow: cli.NewWindow,
	}
	if cli.CWD != "" {
		plan.cwd, err = filepath.Abs(joinBase(base, cli.CWD))
		if err != nil {
			return bootPlan{}, err
		}
	}
	return plan, nil
}

// validateBootFlags refuses flags that only make sense on another form.
func validateBootFlags(cli *CLI) error {
	if (cli.Shell != "" || cli.Profile != "" || cli.CWD != "") && !cli.Terminal {
		return errors.New("--shell, --profile and --cwd only apply to --terminal")
	}
	if cli.JSON && !cli.Diagnostics {
		return errors.New("--json requires --diagnostics")
	}
	return nil
}

// resolveBootForm picks the window form; without a flag a directory is
// the full workbench and a file is the editor.
func resolveBootForm(cli *CLI, abs string) (surfaceForm, error) {
	switch {
	case cli.Terminal:
		return surfaceTerminal, nil
	case cli.Diagnostics:
		return surfaceDiagnostics, nil
	case cli.Editor:
		return surfaceEditor, nil
	}
	info, err := os.Stat(abs)
	if err != nil {
		return surfaceFull, err
	}
	if !info.IsDir() {
		return surfaceEditor, nil
	}
	return surfaceFull, nil
}

// validateBootFormPath checks the resolved path against the form and
// returns the path the plan should carry (--editor with no file is
// untitled: no path, no repository).
func validateBootFormPath(cli *CLI, form surfaceForm, abs string) (string, error) {
	switch form {
	case surfaceDiagnostics:
		info, err := os.Stat(abs)
		if err != nil {
			return "", err
		}
		if !info.IsDir() {
			return "", fmt.Errorf("--diagnostics needs a repository directory, got %s", abs)
		}
	case surfaceEditor:
		if cli.Path == "" {
			return "", nil
		}
		info, err := os.Stat(abs)
		if err != nil {
			return "", err
		}
		if info.IsDir() {
			return "", fmt.Errorf("--editor needs a file, got directory %s", abs)
		}
	case surfaceTerminal:
		if cli.Path != "" {
			info, err := os.Stat(abs)
			if err != nil {
				return "", err
			}
			if !info.IsDir() {
				return "", fmt.Errorf("--terminal needs a directory, got %s", abs)
			}
		}
	}
	return abs, nil
}

// joinBase resolves a relative path against base; an absolute path wins.
func joinBase(base, path string) string {
	if filepath.IsAbs(path) {
		return path
	}
	return filepath.Join(base, path)
}

// boot prepares the app for the plan. The window opens later in Main's
// WhenReady callback.
func (a *App) boot(p bootPlan) error {
	// The boot path reads the open/close gates before the window mounts,
	// and the mount reuses these signals.
	a.ensureViewSignals()
	a.surface = p.form
	a.surfaceDir = p.path
	a.newWindow = p.newWindow
	switch p.form {
	case surfaceFull:
		if err := a.openRepo(p.path); err != nil {
			return err
		}
		if !p.newWindow {
			// An explicit CLI repo keeps its own face; otherwise the session's wins.
			a.loadSessionFor(p.explicit)
		}
	case surfaceDiagnostics:
		if err := a.openRepo(p.path); err != nil {
			return err
		}
		if t := a.tab(); t != nil {
			t.viewSel = viewDiagnostics
		}
	case surfaceEditor:
		if p.path == "" {
			// No file named: an empty editor window with one untitled tab.
			t := a.openDetachedWorkspaceTab()
			a.openUntitledTab(t)
			break
		}
		if root := findRepoRoot(filepath.Dir(p.path)); root != "" {
			// A repository file keeps the full face: LSP, diff and blame.
			if err := a.openRepo(root); err != nil {
				return err
			}
			rel, err := filepath.Rel(root, p.path)
			if err != nil {
				return err
			}
			a.openCodeTab(a.tab(), filepath.ToSlash(rel))
			break
		}
		// Outside any repository the simple face edits the file alone.
		t := a.openDetachedWorkspaceTab()
		a.openSimpleTab(t, p.path)
	case surfaceTerminal:
		if p.task != nil {
			a.surfaceDir = p.path
			a.termOpen, a.termZoom, a.termCollapsed = true, true, false
			root := &termPane{id: a.nextTermPaneID(), task: p.task}
			st := &termTabState{label: p.task.Label, root: root, focus: root}
			a.termRoot, a.termFocus, a.termView = root, root, nil
			a.termFloats, a.termPaneZoom = nil, nil
			a.termTabSet = []*termTabState{st}
			a.termTabActive, a.termTabSeq = 0, 1
			a.taskSpec, a.taskTab = p.task, st
			break
		}
		// A repository path gives the title and status context; a plain
		// directory simply starts the shell there.
		if info, err := os.Stat(p.path); err == nil && info.IsDir() {
			_ = a.openRepo(p.path)
		}
		a.mu.Lock()
		profiles := append([]ProfileConfig(nil), a.cfg.Terminal.Profiles...)
		a.mu.Unlock()
		if p.profile != "" {
			if findProfile(profiles, p.profile) == nil {
				return fmt.Errorf("no terminal profile named %q", p.profile)
			}
			a.termProfileOverride = p.profile
		}
		a.termShellOverride = p.shell
		a.termCWDOverride = p.path
		if p.cwd != "" {
			a.termCWDOverride = p.cwd
		}
		a.surfaceDir = p.path
		// The terminal form opens straight into the zoomed face; with
		// remember_sessions on, the last run's tabs restore, else one
		// fresh session.
		a.termOpen, a.termZoom, a.termCollapsed = true, true, false
		if p.newWindow || !(a.termRememberSessions && a.loadTermFormSession()) {
			a.termTabSet = []*termTabState{{label: "Terminal 1"}}
			a.termTabActive, a.termTabSeq = 0, 1
		}
		a.appendResumeTabs()
	}
	if p.form == surfaceFull && !p.newWindow {
		a.restoreWorkbenchResumes()
	}
	return nil
}

// appendResumeTabs adds one terminal-form tab per surviving OSC 7577
// record; the tab spawns the program when its leaf is first built.
func (a *App) appendResumeTabs() {
	recs := a.resumePending()
	for i := range recs {
		if len(a.termTabSet) >= termFormMaxTabs {
			break
		}
		rec := recs[i]
		label := "Resume"
		if len(rec.Argv) > 0 {
			label = "Resume " + filepath.Base(rec.Argv[0])
		}
		a.termTabSeq++
		a.termTabSet = append(a.termTabSet, &termTabState{
			label: label,
			root:  &termPane{axis: termAxisLeaf, resume: &rec},
		})
	}
}

// restoreWorkbenchResumes parks surviving OSC 7577 records as the
// workbench terminal panel's leaves; the shells start when the panel
// first paints.
func (a *App) restoreWorkbenchResumes() {
	if a.termRoot != nil || len(a.termFloats) > 0 {
		return
	}
	recs := a.resumePending()
	if len(recs) == 0 {
		return
	}
	if len(recs) > termMaxPanes {
		recs = recs[:termMaxPanes]
	}
	leaves := make([]*termPane, 0, len(recs))
	for i := range recs {
		rec := recs[i]
		leaves = append(leaves, &termPane{axis: termAxisLeaf, resume: &rec})
	}
	a.termRoot = chainTermLeaves(leaves)
	a.termFocus = leaves[0]
}

// chainTermLeaves joins leaves by side-by-side splits.
func chainTermLeaves(leaves []*termPane) *termPane {
	if len(leaves) == 0 {
		return nil
	}
	if len(leaves) == 1 {
		return leaves[0]
	}
	root := leaves[0]
	for _, l := range leaves[1:] {
		root = &termPane{axis: termAxisCols, first: root, second: l}
	}
	return root
}

// findProfile resolves a profile by its exact name.
func findProfile(profiles []ProfileConfig, name string) *ProfileConfig {
	for i := range profiles {
		if profiles[i].Name == name {
			return &profiles[i]
		}
	}
	return nil
}

// findRepoRoot walks up from dir looking for a repository marker. Both
// backends are accepted; the backend probe later picks the nearer root.
func findRepoRoot(dir string) string {
	for {
		for _, marker := range []string{".zeta", ".git"} {
			if _, err := os.Stat(filepath.Join(dir, marker)); err == nil {
				return dir
			}
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			return ""
		}
		dir = parent
	}
}

// openDetachedWorkspaceTab installs a repository-less workspace for one
// simple editor tab. The tab has no backend, watcher or session.
func (a *App) openDetachedWorkspaceTab() *workspaceTab {
	t := &workspaceTab{
		app:         a,
		viewSel:     viewChanges,
		sidebarW:    sizes().List,
		activeFile:  -1,
		changesTree: true,
	}
	t.initScrolls()
	t.ctx, t.cancel = context.WithCancel(context.Background())
	a.mu.Lock()
	a.tabs = []*workspaceTab{t}
	a.active = 0
	a.mu.Unlock()
	a.invalidate()
	return t
}

// secondInstance routes a later launch's command line into the running
// process: a separate in-process window when asked (or when the form has
// no shared handoff), otherwise the classic workbench handoff.
func (a *App) secondInstance(args []string, wd string) {
	cli, err := parseCLI(args)
	if err != nil {
		return
	}
	plan, err := resolveBoot(cli, wd)
	if err != nil {
		return
	}
	target := a
	if a.Host != nil {
		if w := a.Host.liveWorkbench(); w != nil {
			target = w
		}
	}
	// Editor and terminal launches always open their own window; a
	// secondary full/diagnostics window opens when --new-window asks, or
	// when no full workbench is live to receive the handoff.
	hasWorkbench := target != nil && target.surface == surfaceFull
	openNew := plan.form == surfaceEditor || plan.form == surfaceTerminal || plan.newWindow || !hasWorkbench
	if plan.form == surfaceFull && !hasWorkbench {
		// The first workbench window owns the session even when the
		// process was rooted in another single-face form.
		plan.newWindow = false
	}
	if plan.form == surfaceEditor || plan.form == surfaceTerminal ||
		(plan.form == surfaceDiagnostics && openNew) {
		plan.newWindow = true
	}
	if openNew {
		if plan.form == surfaceFull || plan.form == surfaceDiagnostics ||
			plan.form == surfaceEditor || plan.form == surfaceTerminal {
			if _, err := a.openWindow(plan); err != nil {
				a.setErr("open window: %v", err)
			}
		}
		return
	}
	if target.mainWin != nil {
		target.mainWin.Focus()
	}
	view := viewChanges
	switch plan.form {
	case surfaceFull:
	case surfaceDiagnostics:
		view = viewDiagnostics
	default:
		return
	}
	target.mu.Lock()
	target.pendingView, target.pendingViewSet = view, true
	target.mu.Unlock()
	if t := target.tab(); t != nil && t.root == plan.path {
		t.viewSel = view
		target.mu.Lock()
		target.pendingViewSet = false
		target.mu.Unlock()
		target.invalidate()
		return
	}
	// requestOpenTab keeps a repository replacement behind the unsaved
	// dialog, so a hand-off cannot trade a dirty buffer for a diagnostics view.
	target.requestOpenTab(plan.path)
}
