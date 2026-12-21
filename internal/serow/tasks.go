package serow

// tasks.go owns the task runner's host-side half: task discovery and
// variable context, task windows, the per-process running-task registry
// and the terminal menu entries. The task model and shell quoting live
// in internal/serow/tasks.

import (
	"os"
	"path/filepath"
	"time"

	"github.com/egoist/mygo/ui"

	"github.com/antgroup/hugescm/internal/serow/i18n"
	"github.com/antgroup/hugescm/internal/serow/tasks"
	"github.com/antgroup/hugescm/internal/serow/term"
)

// taskState is one window's task identity: a task window carries the
// spec it runs and the registry entry id; other windows leave it empty.
type taskState struct {
	taskSpec  *tasks.Spec
	taskTab   *termTabState
	taskRunID uint64
	// taskPlans are the dependsOn executions advanced once per frame.
	taskPlans []*taskPlanExec
}

// taskRun is one live task in the shared host registry. Workbench tasks
// run in a terminal pane (app is the workbench, pane the task leaf);
// standalone task windows carry their pane in the task tab.
type taskRun struct {
	id      uint64
	label   string
	root    string
	app     *App
	pane    *termPane
	started time.Time
}

// taskRoot names the repository tasks resolve against: the current
// workbench repo, or the terminal window's directory when it sits in a
// repository. Task windows themselves do not offer the task list.
func (a *App) taskRoot() string {
	if a.taskSpec != nil {
		return ""
	}
	if root := a.repoRoot(); root != "" {
		return root
	}
	if a.surface == surfaceTerminal {
		if root := findRepoRoot(a.terminalWindowDir()); root != "" {
			return root
		}
	}
	return ""
}

// taskActiveFile returns the active code/preview file as an absolute path
// for ${file} and friends.
func (a *App) taskActiveFile() string {
	t := a.tab()
	if t == nil {
		return ""
	}
	if ft := t.activeFileTab(); ft != nil && (ft.kind == fileCode || ft.kind == filePreview) {
		if abs := a.fileTabAbsPath(t, ft); abs != "" {
			return abs
		}
	}
	if path := t.activeDocPath(); path != "" {
		if filepath.IsAbs(path) {
			return path
		}
		return filepath.Join(t.root, filepath.FromSlash(path))
	}
	return ""
}

// taskRunTask resolves t against the current repository and opens its
// task terminal window in this process. A task with dependsOn runs its
// dependencies first, advancing through taskPlanTick on later frames.
func (a *App) taskRunTask(t tasks.Task) {
	root := a.taskRoot()
	if root == "" {
		return
	}
	ctx := tasks.Context{Root: root, ActiveFile: a.taskActiveFile()}
	if len(t.DependsOn) > 0 {
		list, err := tasks.Discover(root)
		if err != nil {
			a.toastDesc("error", i18n.T("Could not run task"), err.Error())
			return
		}
		replaced := false
		for i := range list {
			if list[i].Label == t.Label {
				list[i] = t
				replaced = true
				break
			}
		}
		if !replaced {
			list = append(list, t)
		}
		plan, err := tasks.BuildPlan(list, t.Label, ctx)
		if err != nil {
			a.toastDesc("error", i18n.T("Could not run task"), err.Error())
			return
		}
		var spawnErr error
		plan.Walk(func(n *tasks.PlanNode) {
			if spawnErr != nil {
				return
			}
			if _, _, err := n.Spec.Spawn(a.taskDefaultShell()); err != nil {
				spawnErr = err
			}
		})
		if spawnErr != nil {
			a.toastDesc("error", i18n.T("Could not run task"), spawnErr.Error())
			return
		}
		a.taskPlans = append(a.taskPlans, newTaskPlanExec(plan, root))
		a.taskPlanTick()
		a.invalidate()
		return
	}
	spec, err := t.Resolve(ctx)
	if err != nil {
		a.toastDesc("error", i18n.T("Could not run task"), err.Error())
		return
	}
	if _, err := a.startTaskSpec(&spec, root); err != nil {
		a.toastDesc("error", i18n.T("Could not run task"), err.Error())
	}
}

// startTaskSpec validates and launches one resolved task, in the panel
// when there is room and in its own window otherwise. It returns the
// spawned view so dependsOn plans can watch the exit.
func (a *App) startTaskSpec(spec *tasks.Spec, root string) (*term.View, error) {
	if _, _, err := spec.Spawn(a.taskDefaultShell()); err != nil {
		return nil, err
	}
	if tv := a.taskRunInPanel(spec, root); tv != nil {
		return tv, nil
	}
	w, err := a.openWindow(bootPlan{form: surfaceTerminal, path: spec.Dir, task: spec, newWindow: true})
	if err != nil {
		return nil, err
	}
	if a.Host != nil && w != nil {
		a.Host.addTaskRun(spec.Label, root, w, w.taskLeaf())
	}
	if w == nil {
		return nil, nil
	}
	w.ensureTermTree()
	if p := w.taskLeaf(); p != nil {
		return p.tv, nil
	}
	return nil, nil
}

// taskRunInPanel runs a task as a new split pane in the workbench's
// bottom terminal panel. It falls back (nil) outside the full workbench
// or when the pane cap is already reached.
func (a *App) taskRunInPanel(spec *tasks.Spec, root string) *term.View {
	if a.surface != surfaceFull {
		return nil
	}
	if len(a.tabTermLeaves()) >= termMaxPanes {
		return nil
	}
	a.termOpen, a.termCollapsed, a.termZoom = true, false, false
	a.ensureTermTree()
	if len(a.tabTermLeaves()) >= termMaxPanes {
		return nil
	}
	p := a.focusedTermPane()
	if p != nil && a.termFloatOf(p) != nil {
		p = nil
	}
	if p == nil {
		for _, q := range termLeaves(a.termRoot) {
			if q.tv != nil {
				p = q
				break
			}
		}
	}
	if p == nil || p.tv == nil {
		return nil
	}
	leaf := &termPane{id: a.nextTermPaneID(), task: spec}
	leaf.tv = a.newTaskTermView(leaf)
	leaf.tv.Restart = func() { a.restartTermPane(leaf) }
	split := &termPane{id: a.nextTermPaneID(), axis: termAxisCols, ratio: ui.NewSignal[float32](50), first: p, second: leaf}
	a.termRoot = replaceTermLeaf(a.termRoot, p, split)
	a.termPaneZoom = nil
	a.setTermFocus(leaf)
	a.wakePersonaBeat()
	a.invalidate()
	if a.Host != nil {
		a.Host.addTaskRun(spec.Label, root, a, leaf)
	}
	return leaf.tv
}

// taskDefaultShell is the shell a shell-type task uses when neither
// options.shell nor the environment names one.
func (a *App) taskDefaultShell() string {
	sp := a.termSpawnSpecFor("")
	if sp.Shell != "" {
		return sp.Shell
	}
	if shell := os.Getenv("SHELL"); shell != "" {
		return shell
	}
	return ""
}

// taskSpawnSpec turns a resolved task spec into the PTY spawn.
func (a *App) taskSpawnSpec(spec *tasks.Spec) term.Spawn {
	shell, args, err := spec.Spawn(a.taskDefaultShell())
	if err != nil {
		debugLog("task %q spawn: %v", spec.Label, err)
		shell, args = spec.Command, append([]string(nil), spec.Args...)
	}
	a.mu.Lock()
	pipeless := a.cfg.Terminal.Pipeless
	a.mu.Unlock()
	return term.Spawn{
		Shell: shell, Args: args, Dir: spec.Dir,
		Env:     append([]string(nil), spec.Env...),
		Version: appVersion(), Pipeless: pipeless,
	}
}

// newTaskTermView builds the terminal view for one task leaf, tapping
// its output into the matcher scanner when the task declares one.
func (a *App) newTaskTermView(p *termPane) *term.View {
	spec := p.task
	var scan *tasks.ProblemScanner
	var onOut func([]byte)
	var onExit func(int)
	if spec != nil && len(spec.ProblemMatchers) > 0 {
		scan = tasks.NewProblemScanner(spec.ProblemMatchers)
		onOut = scan.Write
		onExit = func(int) { scan.Flush() }
	}
	p.scan = scan
	tv := term.New(term.Options{
		Spawn:      a.taskSpawnSpec(spec),
		Look:       a.termLook(),
		Scrollback: a.termScrollbackLines(),
		Clipboard:  term.Clipboard{Read: a.clipboardFn, Write: a.setClipboardFn},
		OnWake:     a.invalidate,
		OnOutput:   onOut,
		OnExit:     onExit,
	})
	tv.KeepOutput = true
	tv.RestartLabel = "Restart Task"
	return a.adoptTermView(tv)
}

// taskTabIndex returns the task tab's current index, -1 when it is gone.
func (a *App) taskTabIndex() int {
	if a.taskTab == nil {
		return -1
	}
	for i, st := range a.termTabSet {
		if st == a.taskTab {
			return i
		}
	}
	return -1
}

// taskLeaf returns the active task tab's task leaf, if any.
func (a *App) taskLeaf() *termPane {
	i := a.taskTabIndex()
	if i < 0 {
		return nil
	}
	for _, p := range termLeaves(a.termTabSet[i].root) {
		if p.task != nil {
			return p
		}
	}
	return nil
}

// headTaskPane names the task leaf a lone terminal head should offer to
// restart: the focused task pane, or a task window's task leaf.
func (a *App) headTaskPane() *termPane {
	if p := a.focusedTermPane(); p != nil && p.task != nil {
		return p
	}
	if a.taskSpec != nil {
		return a.taskLeaf()
	}
	return nil
}

// taskRestart restarts the focused task pane, or the task window's task
// command (switching to its tab when another tab is active).
func (a *App) taskRestart() {
	if a.taskSpec == nil {
		if p := a.focusedTermPane(); p != nil && p.task != nil {
			a.restartTermPane(p)
		}
		return
	}
	if i := a.taskTabIndex(); i >= 0 && i != a.termTabActive {
		a.activateTermTab(i)
	}
	p := a.taskLeaf()
	if p == nil {
		return
	}
	a.restartTermPane(p)
}

// taskFocusPane focuses a task pane inside its window, switching tabs
// for a task window when needed.
func (a *App) taskFocusPane(p *termPane) {
	if p == nil {
		return
	}
	if a.surface == surfaceTerminal {
		if i := a.taskTabIndex(); i >= 0 && i != a.termTabActive {
			a.activateTermTab(i)
		}
	}
	if a.termFloatOf(p) != nil || paneInTree(a.termRoot, p) {
		a.setTermFocus(p)
		return
	}
	if a.mainWin != nil {
		a.mainWin.Focus()
	}
}

// terminateTaskRun ends one task: panel tasks close their pane, task
// windows close their task tab/window, and parked panes just lose their
// shell.
func (a *App) terminateTaskRun(pane *termPane) {
	if a == nil {
		return
	}
	if a.taskSpec != nil {
		a.taskTerminate()
		return
	}
	if pane == nil {
		return
	}
	if paneInTree(a.termRoot, pane) || a.termFloatOf(pane) != nil {
		a.closeTermPane(pane)
		return
	}
	if pane.tv != nil {
		pane.tv.Close()
		a.forgetTermTab(pane.tv)
	}
	if a.Host != nil {
		a.Host.removeTaskRun(a, pane)
	}
}

// taskTerminate closes the window's task tab (which closes the window
// when the task is its only tab); without a task tab it closes the
// window that owns the run.
func (a *App) taskTerminate() {
	if i := a.taskTabIndex(); i >= 0 {
		a.closeTermTab(i)
		return
	}
	if a.mainWin != nil {
		a.mainWin.Close()
	}
}

// taskIsRunning reports whether the window's task command is still alive.
func (a *App) taskIsRunning() bool {
	p := a.taskLeaf()
	if p == nil {
		return false
	}
	if p.tv == nil {
		return true
	}
	return !p.tv.Exited.Load()
}

// clearTaskState drops the window's task registration and identity when
// its task tab closes.
func (a *App) clearTaskState() {
	if a.Host != nil {
		a.Host.removeTaskRun(a, nil)
	}
	a.taskSpec = nil
	a.taskTab = nil
}

// addTaskRun registers a task pane in the process-wide registry.
func (h *Host) addTaskRun(label, root string, app *App, pane *termPane) uint64 {
	if h == nil || app == nil {
		return 0
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	h.taskSeq++
	id := h.taskSeq
	h.taskRuns = append(h.taskRuns, &taskRun{
		id: id, label: label, root: root, app: app, pane: pane, started: time.Now(),
	})
	app.taskRunID = id
	return id
}

// removeTaskRun drops app's registry entries; a nil pane removes all of
// the window's tasks, a non-nil pane only that task.
func (h *Host) removeTaskRun(app *App, pane *termPane) {
	if h == nil || app == nil {
		return
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	out := h.taskRuns[:0]
	for _, r := range h.taskRuns {
		if r == nil || r.app != app {
			continue
		}
		if pane != nil && r.pane != pane {
			out = append(out, r)
			continue
		}
		// dropped
	}
	h.taskRuns = out
	app.taskRunID = 0
}

// taskRunsSnapshot copies the running-task registry.
func (h *Host) taskRunsSnapshot() []*taskRun {
	if h == nil {
		return nil
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	return append([]*taskRun(nil), h.taskRuns...)
}

// taskFocus raises the task's pane or window.
func (r *taskRun) taskFocus() {
	if r == nil || r.app == nil {
		return
	}
	if r.pane != nil {
		r.app.taskFocusPane(r.pane)
		return
	}
	if r.app.mainWin != nil {
		r.app.mainWin.Focus()
	}
}

// running reports whether the task's command has not exited.
func (r *taskRun) running() bool {
	if r == nil || r.app == nil {
		return false
	}
	if r.pane != nil {
		if r.pane.tv == nil {
			return true
		}
		return !r.pane.tv.Exited.Load()
	}
	return r.app.taskIsRunning()
}

// terminate ends the task through its owning window.
func (r *taskRun) terminate() {
	if r == nil || r.app == nil {
		return
	}
	r.app.terminateTaskRun(r.pane)
}

// taskTerminalMenu adds Run Task / Build / Test and running-task entries
// to the terminal dropdown.
func (a *App) taskTerminalMenu(m *ui.Menu) {
	if a.taskSpec != nil {
		m.Item(i18n.T("Restart Task")).OnClick(func() { a.taskRestart() })
		m.Item(i18n.T("Terminate Task")).OnClick(func() { a.taskTerminate() })
		m.Separator()
	}
	root := a.taskRoot()
	if root == "" {
		return
	}
	list, err := tasks.Discover(root)
	if err != nil {
		debugLog("tasks: %v", err)
		it := m.Item(i18n.T("Tasks unavailable")).Disabled(true)
		it.Tooltip(err.Error())
		m.Separator()
		return
	}
	if len(list) == 0 {
		return
	}
	m.Submenu(i18n.T("Run Task"), func(sub *ui.Menu) {
		for _, t := range list {
			task := t
			sub.Item(task.Label).OnClick(func() { a.taskRunTask(task) })
		}
	})
	if task, ok := tasks.DefaultTask(list, "build"); ok {
		t := task
		m.Item(i18n.T("Run Build Task")).OnClick(func() { a.taskRunTask(t) })
	}
	if task, ok := tasks.DefaultTask(list, "test"); ok {
		t := task
		m.Item(i18n.T("Run Test Task")).OnClick(func() { a.taskRunTask(t) })
	}
	runs := a.taskRunsSnapshot()
	running := make([]*taskRun, 0, len(runs))
	for _, r := range runs {
		if r.running() {
			running = append(running, r)
		}
	}
	if len(running) > 0 {
		m.Submenu(i18n.T("Show Running Tasks"), func(sub *ui.Menu) {
			for _, r := range running {
				run := r
				sub.Item(run.label).OnClick(func() { run.taskFocus() })
			}
		})
		m.Submenu(i18n.T("Terminate Task"), func(sub *ui.Menu) {
			for _, r := range running {
				run := r
				sub.Item(run.label).OnClick(func() { run.terminate() })
			}
		})
	}
	a.taskProblemsMenu(m)
	m.Separator()
}
