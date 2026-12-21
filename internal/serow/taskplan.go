package serow

// taskplan.go owns the dependsOn execution state machine and the
// terminal menu's Task Problems surface.

import (
	"fmt"
	"path/filepath"

	"github.com/egoist/mygo/ui"

	"github.com/antgroup/hugescm/internal/serow/i18n"
	"github.com/antgroup/hugescm/internal/serow/tasks"
	"github.com/antgroup/hugescm/internal/serow/term"
)

type taskPlanState uint8

const (
	taskPlanPending taskPlanState = iota
	taskPlanRunning
	taskPlanDone
	taskPlanFailed
	taskPlanBlocked
)

// taskPlanExec is one frame-driven dependsOn execution tree.
type taskPlanExec struct {
	node    *tasks.PlanNode
	rootDir string
	deps    []*taskPlanExec
	state   taskPlanState
	view    *term.View
	fail    string
}

func newTaskPlanExec(node *tasks.PlanNode, root string) *taskPlanExec {
	e := &taskPlanExec{node: node, rootDir: root}
	for _, d := range node.Deps {
		e.deps = append(e.deps, newTaskPlanExec(d, root))
	}
	return e
}

// taskPlanTick advances every dependsOn plan once per frame: it polls
// running views, starts whatever dependencies are now ready, and drops
// finished or failed plans. Starting, pane changes and toasts all stay
// on the UI thread.
func (a *App) taskPlanTick() {
	if len(a.taskPlans) == 0 {
		return
	}
	active := a.taskPlans[:0]
	changed := false
	for _, p := range a.taskPlans {
		pollTaskPlan(p)
		a.advanceTaskExec(p)
		switch p.state {
		case taskPlanDone:
			changed = true
			continue
		case taskPlanFailed, taskPlanBlocked:
			a.toastDesc("error", i18n.T("Task failed"), p.failureDetail())
			changed = true
			continue
		}
		active = append(active, p)
	}
	a.taskPlans = active
	if changed {
		a.invalidate()
	}
}

func pollTaskPlan(e *taskPlanExec) {
	if e.state == taskPlanRunning && e.view != nil && e.view.Exited.Load() {
		code := int(e.view.ExitCode.Load())
		if code != -2 {
			if code == 0 {
				e.state = taskPlanDone
			} else {
				e.state = taskPlanFailed
				e.fail = fmt.Sprintf("%s: exit code %d", e.node.Spec.Label, code)
			}
		}
	}
	for _, d := range e.deps {
		pollTaskPlan(d)
	}
}

func (a *App) advanceTaskExec(e *taskPlanExec) {
	if e.state != taskPlanPending {
		return
	}
	for _, d := range e.deps {
		if d.state == taskPlanFailed || d.state == taskPlanBlocked {
			e.state = taskPlanBlocked
			e.fail = fmt.Sprintf("%s: dependency %q failed", e.node.Spec.Label, d.node.Spec.Label)
			return
		}
	}
	if len(e.deps) > 0 {
		if e.node.Order == "sequence" {
			for _, d := range e.deps {
				if d.state == taskPlanDone {
					continue
				}
				if d.state == taskPlanPending {
					a.advanceTaskExec(d)
				}
				return
			}
		} else {
			for _, d := range e.deps {
				if d.state == taskPlanPending {
					a.advanceTaskExec(d)
				}
			}
			for _, d := range e.deps {
				if d.state == taskPlanFailed || d.state == taskPlanBlocked {
					e.state = taskPlanBlocked
					e.fail = fmt.Sprintf("%s: dependency %q failed", e.node.Spec.Label, d.node.Spec.Label)
					return
				}
				if d.state != taskPlanDone {
					return
				}
			}
		}
	}
	a.startTaskExec(e)
}

func (a *App) startTaskExec(e *taskPlanExec) {
	tv, err := a.startTaskSpec(&e.node.Spec, e.rootDir)
	if err != nil {
		e.state = taskPlanFailed
		e.fail = fmt.Sprintf("%s: %v", e.node.Spec.Label, err)
		return
	}
	if tv == nil {
		e.state = taskPlanFailed
		e.fail = fmt.Sprintf("%s: no terminal opened", e.node.Spec.Label)
		return
	}
	e.view = tv
	e.state = taskPlanRunning
}

func (e *taskPlanExec) failureDetail() string {
	if e.fail != "" {
		return e.fail
	}
	for _, d := range e.deps {
		if s := d.failureDetail(); s != "" {
			return s
		}
	}
	return ""
}

const (
	taskProblemMenuLimit = 50
)

// taskProblemPanes lists this window's task leaves carrying a scanner,
// focused pane first, each leaf once.
func (a *App) taskProblemPanes() []*termPane {
	seen := map[*termPane]bool{}
	var out []*termPane
	add := func(p *termPane) {
		if p == nil || p.scan == nil || seen[p] {
			return
		}
		seen[p] = true
		out = append(out, p)
	}
	add(a.focusedTermPane())
	for _, p := range a.tabTermLeaves() {
		add(p)
	}
	if a.taskSpec != nil {
		add(a.taskLeaf())
	}
	for _, r := range a.taskRunsSnapshot() {
		if r != nil && r.app == a {
			add(r.pane)
		}
	}
	return out
}

// taskProblemsNow collects the deduplicated problems from the window's
// matcher-enabled task panes in output order.
func (a *App) taskProblemsNow() []tasks.Problem {
	var out []tasks.Problem
	seen := map[string]bool{}
	for _, p := range a.taskProblemPanes() {
		for _, prob := range p.scan.Problems() {
			key := fmt.Sprintf("%s\x00%s\x00%d\x00%d\x00%s\x00%s", prob.File, prob.Severity, prob.Line, prob.Column, prob.Code, prob.Message)
			if seen[key] {
				continue
			}
			seen[key] = true
			out = append(out, prob)
		}
	}
	return out
}

func (a *App) taskProblemLabel(prob tasks.Problem) string {
	path, _ := relToRoot(a.repoRoot(), prob.File)
	if path == "" {
		path = filepath.Base(prob.File)
	}
	loc := path
	if prob.Line > 0 {
		loc = fmt.Sprintf("%s:%d", loc, prob.Line)
		if prob.Column > 0 {
			loc = fmt.Sprintf("%s:%d", loc, prob.Column)
		}
	}
	if prob.Message == "" {
		return loc
	}
	return loc + "  " + prob.Message
}

func (a *App) openTaskProblem(prob tasks.Problem) {
	t := a.tab()
	if t == nil || prob.File == "" {
		return
	}
	path, external := relToRoot(a.repoRoot(), prob.File)
	line := max(prob.Line-1, 0)
	col := max(prob.Column-1, 0)
	a.jumpToEntry(t, symbolEntry{
		Name: filepath.Base(prob.File), Path: path,
		Line: line, Col: col, External: external,
	})
}

// taskProblemsMenu adds the Task Problems submenu when any task pane in
// this window matched a problemMatcher.
func (a *App) taskProblemsMenu(m *ui.Menu) {
	probs := a.taskProblemsNow()
	if len(probs) == 0 {
		return
	}
	m.Submenu(i18n.Sprintf("Task Problems (%d)", len(probs)), func(sub *ui.Menu) {
		limit := min(len(probs), taskProblemMenuLimit)
		for _, prob := range probs[:limit] {
			sub.Item(a.taskProblemLabel(prob)).OnClick(func() { a.openTaskProblem(prob) })
		}
		if len(probs) > limit {
			sub.Item(i18n.Sprintf("%d more…", len(probs)-limit)).Disabled(true)
		}
	})
}
