package serow

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"github.com/antgroup/hugescm/internal/serow/tasks"
)

func writeTaskConfig(t *testing.T, dir, body string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Join(dir, ".vscode"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, ".vscode", "tasks.json"), []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
}

// TestTaskMenuRunsTaskInPanel drives the terminal dropdown's task
// entries: the menu lists explicit tasks, Build/Test defaults, and the
// picked task opens as a split pane in the workbench terminal panel,
// staying out of session persistence, and can be terminated from the
// same dropdown.
func TestTaskMenuRunsTaskInPanel(t *testing.T) {
	resetAppState()
	t.Cleanup(resetAppState)
	withConfigFile(t, t.TempDir())
	got := stubWindowPresent(t)
	tr, dir := openTermMenuPanel(t, nil, "")
	writeTaskConfig(t, dir, `{
		// comment
		"version": "2.0.0",
		"tasks": [
			{
				"label": "hello",
				"type": "process",
				"command": "sh",
				"args": ["-c", "sleep 30; echo ${workspaceFolderBasename}"],
				"group": {"kind": "build", "isDefault": true},
			},
			{"label": "check", "type": "shell", "command": "echo check", "group": "test"},
		],
	}`)

	if err := tr.Click("Terminal menu"); err != nil {
		t.Fatalf("open terminal menu: %v", err)
	}
	pump(tr, 4)
	for _, label := range []string{"Run Task", "Run Build Task", "Run Test Task"} {
		if !tr.HasText(label) {
			t.Errorf("terminal menu lost %q: %v", label, tr.Texts())
		}
	}
	if err := tr.Hover("Run Task"); err != nil {
		t.Fatalf("hover run task: %v", err)
	}
	pump(tr, 2)
	for _, label := range []string{"hello", "check"} {
		if !tr.HasText(label) {
			t.Errorf("run task submenu lost %q: %v", label, tr.Texts())
		}
	}
	if os.MkdirAll("../../bin/serow", 0o755) == nil {
		writeShot(t, "../../bin/serow/terminal-menu-tasks.png", tr)
	}
	if err := tr.Click("hello"); err != nil {
		t.Fatalf("pick task: %v", err)
	}
	pump(tr, 8)
	if len(*got) != 0 {
		t.Fatalf("workbench task opened %d separate windows, want an in-panel pane", len(*got))
	}
	if !app.termOpen || app.termCollapsed || app.termZoom {
		t.Errorf("terminal panel state = open %v collapsed %v zoom %v", app.termOpen, app.termCollapsed, app.termZoom)
	}
	leaves := termLeaves(app.termRoot)
	if len(leaves) != 2 {
		t.Fatalf("panel leaves = %d, want shell + task: %+v", len(leaves), leaves)
	}
	leaf := leaves[1]
	if leaf.task == nil || leaf.task.Label != "hello" || leaf.tv == nil {
		t.Fatalf("task pane = task %+v tv %v", leaf.task, leaf.tv)
	}
	if want := "sleep 30; echo " + filepath.Base(dir); len(leaf.task.Args) != 2 || leaf.task.Args[1] != want {
		t.Errorf("task args = %v, want [%q]", leaf.task.Args, want)
	}
	if leaf.task.Dir != dir {
		t.Errorf("task dir = %q, want %q", leaf.task.Dir, dir)
	}
	if app.termFocus != leaf {
		t.Error("new task pane did not take the terminal focus")
	}
	if app.taskSpec != nil || app.taskTab != nil {
		t.Errorf("panel task leaked task-window identity: spec=%v tab=%v", app.taskSpec, app.taskTab)
	}
	runs := app.Host.taskRunsSnapshot()
	if len(runs) != 1 || runs[0].label != "hello" || runs[0].root != dir || runs[0].app != app || runs[0].pane != leaf {
		t.Fatalf("task runs = %+v", runs)
	}
	if !runs[0].running() {
		t.Error("fresh task pane is not running")
	}

	// Task panes are transient: the session snapshot keeps the shell leaf
	// and its display, dropping the task split and output.
	if d := app.sessionSnapshot(); d.TermPanes == nil || d.TermPanes.Axis != "" {
		t.Errorf("session tree kept the task pane: %+v", d.TermPanes)
	}
	if hs := app.termHistorySnapshots(); len(hs[dir]) != 1 {
		t.Errorf("terminal history kept %d displays, want 1 shell", len(hs[dir]))
	}
	if os.MkdirAll("../../bin/serow", 0o755) == nil {
		writeShot(t, "../../bin/serow/task-panel.png", tr)
	}

	// The running task shows up under Show Running Tasks and can be
	// terminated from the same submenu.
	if err := tr.Click("Terminal menu"); err != nil {
		t.Fatalf("reopen terminal menu: %v", err)
	}
	pump(tr, 4)
	if err := tr.Hover("Show Running Tasks"); err != nil {
		t.Fatalf("hover running tasks: %v", err)
	}
	pump(tr, 2)
	if !tr.HasText("hello") {
		t.Errorf("running tasks submenu lost the task: %v", tr.Texts())
	}
	tr.Key(0, ui.KeyEscape)
	pump(tr, 2)
	if err := tr.Click("Terminal menu"); err != nil {
		t.Fatalf("reopen terminal menu for terminate: %v", err)
	}
	pump(tr, 4)
	if err := tr.Hover("Terminate Task"); err != nil {
		t.Fatalf("hover terminate task: %v", err)
	}
	pump(tr, 2)
	if err := tr.Click("hello"); err != nil {
		t.Fatalf("terminate task: %v", err)
	}
	pump(tr, 4)
	if len(app.Host.taskRunsSnapshot()) != 0 {
		t.Errorf("registry still has the terminated task: %+v", app.Host.taskRunsSnapshot())
	}
	if leaves := termLeaves(app.termRoot); len(leaves) != 1 || leaves[0] == leaf {
		t.Errorf("terminated task pane remained: %d leaves", len(leaves))
	}
}

// TestTaskFallsBackToWindow pins the fallback when the workbench panel
// cannot take the task (outside surfaceFull or at the pane cap): the
// task opens as a standalone terminal window with its task identity.
func TestTaskFallsBackToWindow(t *testing.T) {
	resetAppState()
	t.Cleanup(resetAppState)
	withConfigFile(t, t.TempDir())
	got := stubWindowPresent(t)
	dir := newTestRepo(t)
	if err := app.openTab(dir); err != nil {
		t.Fatalf("open: %v", err)
	}
	app.surface = surfaceEditor
	app.taskRunTask(tasks.Task{
		Label: "fallback", Type: "process",
		Command: "echo", Args: []string{"ok"},
	})
	if len(*got) != 1 {
		t.Fatalf("fallback windows = %d, want 1", len(*got))
	}
	w := (*got)[0]
	if w.surface != surfaceTerminal || w.taskSpec == nil || w.taskSpec.Label != "fallback" {
		t.Fatalf("task window = surface %v spec %+v", w.surface, w.taskSpec)
	}
	if len(w.termTabSet) != 1 || w.termTabSet[0].label != "fallback" || w.taskTab != w.termTabSet[0] {
		t.Errorf("task tabs = %+v taskTab=%v", w.termTabSet, w.taskTab)
	}
	if w.Host != app.Host {
		t.Error("task window did not share the host")
	}
	if opts := w.windowOptions(); opts.Title != "Task: fallback — Serow" {
		t.Errorf("task window title = %q", opts.Title)
	}
	runs := app.Host.taskRunsSnapshot()
	if len(runs) != 1 || runs[0].label != "fallback" || runs[0].root != dir || runs[0].app != w || runs[0].pane != w.taskLeaf() {
		t.Fatalf("task runs = %+v", runs)
	}
	if !w.taskIsRunning() {
		t.Error("fresh task window is not running")
	}
	w.taskTerminate()
	if len(app.Host.taskRunsSnapshot()) != 0 {
		t.Errorf("terminated task window stayed registered: %+v", app.Host.taskRunsSnapshot())
	}
	if w.taskSpec != nil || w.taskTab != nil {
		t.Errorf("terminated task kept identity: spec=%v tab=%v", w.taskSpec, w.taskTab)
	}
}

// TestTaskWindowRunsCommand boots a task terminal without a native
// window, lets its shell print output, and checks the grid, exit state
// and in-place restart.
func TestTaskWindowRunsCommand(t *testing.T) {
	resetAppState()
	t.Cleanup(resetAppState)
	withConfigFile(t, t.TempDir())
	sh, err := exec.LookPath("sh")
	if err != nil {
		t.Skip("no sh on this machine")
	}
	dir := t.TempDir()
	spec := &tasks.Spec{Label: "say", Type: "process", Command: sh, Args: []string{"-c", "printf task-ok\n"}, Dir: dir}
	w, err := app.Host.newWindowState(bootPlan{form: surfaceTerminal, path: dir, task: spec, newWindow: true})
	if err != nil {
		t.Fatalf("task window state: %v", err)
	}
	t.Cleanup(func() {
		for _, tv := range w.termTabs {
			if tv != nil {
				tv.Close()
			}
		}
		w.termTabs = nil
	})
	app.Host.addTaskRun(spec.Label, dir, w, w.taskLeaf())
	tr := ui.NewTester(w.view, float32(820), float32(600))
	pump(tr, 8)
	p := w.taskLeaf()
	if p == nil || p.tv == nil {
		t.Fatalf("task shell never spawned: %+v", p)
	}
	old := p.tv
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		pump(tr, 2)
		if strings.Contains(old.GridText(), "task-ok") && old.Exited.Load() {
			break
		}
	}
	if !strings.Contains(old.GridText(), "task-ok") {
		t.Fatalf("task output missing from grid:\n%s", old.GridText())
	}
	if os.MkdirAll("../../bin/serow", 0o755) == nil {
		writeShot(t, "../../bin/serow/task-window.png", tr)
	}
	if !old.Exited.Load() {
		t.Error("task command exited but the view did not notice")
	}
	if !old.Command("selectAll", true) {
		t.Error("exited task output refused text selection")
	}
	if sel := old.Surf.SelectionText(); !strings.Contains(sel, "task-ok") {
		t.Errorf("exited task selection = %q, want task output", sel)
	}
	if w.taskIsRunning() {
		t.Error("exited task still reports running")
	}

	w.taskRestart()
	pump(tr, 4)
	if p.tv == old || p.tv == nil {
		t.Fatalf("task restart did not replace the view: old=%p new=%p", old, p.tv)
	}
	deadline = time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		pump(tr, 2)
		if strings.Contains(p.tv.GridText(), "task-ok") && p.tv.Exited.Load() {
			break
		}
	}
	if !strings.Contains(p.tv.GridText(), "task-ok") {
		t.Fatalf("restarted task output missing from grid:\n%s", p.tv.GridText())
	}
}
