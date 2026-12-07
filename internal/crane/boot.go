package crane

// boot.go resolves the command line into a form plan and prepares the
// app state each form needs before the first frame.

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
)

// bootPlan is the resolved launch: which window, and what it opens.
type bootPlan struct {
	form     surfaceForm
	path     string // absolute: repository dir, file or terminal base
	explicit bool   // the path came from the command line, not the cwd
	shell    string
	profile  string
	cwd      string
}

// resolveBoot maps flags and the positional path to a form. base is the
// working directory relative paths resolve against (the second-instance
// handler passes the sender's directory).
func resolveBoot(cli *CLI, base string) (bootPlan, error) {
	if (cli.Shell != "" || cli.Profile != "" || cli.Cwd != "") && !cli.Terminal {
		return bootPlan{}, fmt.Errorf("--shell, --profile and --cwd only apply to --terminal")
	}
	if cli.JSON && !cli.Doctor {
		return bootPlan{}, fmt.Errorf("--json requires --doctor")
	}
	raw := cli.Path
	if raw == "" {
		raw = base
	}
	abs, err := filepath.Abs(joinBase(base, raw))
	if err != nil {
		return bootPlan{}, err
	}

	form := surfaceFull
	switch {
	case cli.Terminal:
		form = surfaceTerminal
	case cli.Doctor:
		form = surfaceDoctor
	case cli.Editor:
		form = surfaceEditor
	default:
		// No flag: a directory is the full workbench, a file is the
		// editor. The stat below names a missing path.
		info, err := os.Stat(abs)
		if err != nil {
			return bootPlan{}, err
		}
		if !info.IsDir() {
			form = surfaceEditor
		}
	}

	switch form {
	case surfaceDoctor:
		info, err := os.Stat(abs)
		if err != nil {
			return bootPlan{}, err
		}
		if !info.IsDir() {
			return bootPlan{}, fmt.Errorf("--doctor needs a repository directory, got %s", abs)
		}
	case surfaceEditor:
		if cli.Path == "" {
			// --editor without a file opens an untitled buffer; there is
			// nothing to stat and no repository to resolve.
			abs = ""
			break
		}
		info, err := os.Stat(abs)
		if err != nil {
			return bootPlan{}, err
		}
		if info.IsDir() {
			return bootPlan{}, fmt.Errorf("--editor needs a file, got directory %s", abs)
		}
	case surfaceTerminal:
		if cli.Path != "" {
			info, err := os.Stat(abs)
			if err != nil {
				return bootPlan{}, err
			}
			if !info.IsDir() {
				return bootPlan{}, fmt.Errorf("--terminal needs a directory, got %s", abs)
			}
		}
	}

	plan := bootPlan{
		form:     form,
		path:     abs,
		explicit: cli.Path != "",
		shell:    cli.Shell,
		profile:  cli.Profile,
	}
	if cli.Cwd != "" {
		plan.cwd, err = filepath.Abs(joinBase(base, cli.Cwd))
		if err != nil {
			return bootPlan{}, err
		}
	}
	return plan, nil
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
	a.surface = p.form
	a.surfaceDir = p.path
	switch p.form {
	case surfaceFull:
		if err := a.openRepo(p.path); err != nil {
			return err
		}
		// An explicit CLI repo keeps its own face; otherwise the session's wins.
		a.loadSessionFor(p.explicit)
	case surfaceDoctor:
		if err := a.openRepo(p.path); err != nil {
			return err
		}
		if t := a.tab(); t != nil {
			t.viewSel = viewDoctor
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
			a.termDefaultProfile = p.profile
		}
		a.termShellOverride = p.shell
		a.termCwdOverride = p.path
		if p.cwd != "" {
			a.termCwdOverride = p.cwd
		}
		a.surfaceDir = p.path
		// The terminal form opens straight into the zoomed face with one
		// session; more tabs come from the strip's plus.
		a.termOpen, a.termZoom, a.termCollapsed = true, true, false
		a.termTabSet = []*termTabState{{label: "Terminal 1"}}
		a.termTabActive, a.termTabSeq = 0, 1
	}
	return nil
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
	t.ctx, t.cancel = context.WithCancel(context.Background())
	a.mu.Lock()
	a.tabs = []*workspaceTab{t}
	a.active = 0
	a.mu.Unlock()
	a.invalidate()
	return t
}

// secondInstance routes a later launch's command line into the running
// window: focus it, switch to the requested form and open the requested
// repository. Forms not yet implemented are ignored after focusing.
func (a *App) secondInstance(args []string, wd string) {
	if a.mainWin != nil {
		a.mainWin.Focus()
	}
	cli, err := parseCLI(args)
	if err != nil {
		return
	}
	plan, err := resolveBoot(cli, wd)
	if err != nil {
		return
	}
	view := viewChanges
	switch plan.form {
	case surfaceFull:
	case surfaceDoctor:
		view = viewDoctor
	default:
		return
	}
	a.mu.Lock()
	a.pendingView, a.pendingViewSet = view, true
	a.mu.Unlock()
	if t := a.tab(); t != nil && t.root == plan.path {
		t.viewSel = view
		a.mu.Lock()
		a.pendingViewSet = false
		a.mu.Unlock()
		a.invalidate()
		return
	}
	// requestOpenTab keeps a repository replacement behind the unsaved
	// dialog, so a hand-off cannot trade a dirty buffer for a doctor view.
	a.requestOpenTab(plan.path)
}
