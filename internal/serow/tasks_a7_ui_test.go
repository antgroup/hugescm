package serow

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"
)

func waitTaskPanes(t *testing.T, tr *ui.Tester, n int, what string) []*termPane {
	t.Helper()
	var leaves []*termPane
	pumpUntil(t, tr, func() bool {
		leaves = termLeaves(app.termRoot)
		return len(leaves) == n
	}, what)
	return leaves
}

func findTaskLeaf(leaves []*termPane, label string) *termPane {
	for _, p := range leaves {
		if p.task != nil && p.task.Label == label {
			return p
		}
	}
	return nil
}

// TestTaskDependsOnRunsSequentially drives a tasks.json task with two
// ordered dependencies: only the first starts, the second follows its
// exit, and the root runs only after both finished.
func TestTaskDependsOnRunsSequentially(t *testing.T) {
	resetAppState()
	t.Cleanup(resetAppState)
	withConfigFile(t, t.TempDir())
	tr, dir := openTermMenuPanel(t, nil, "")
	writeTaskConfig(t, dir, `{
		"version": "2.0.0",
		"tasks": [
			{"label": "prep", "type": "process", "command": "sh", "args": ["-c", "sleep 0.3; echo prep >> log.txt"]},
			{"label": "gen", "type": "process", "command": "sh", "args": ["-c", "echo gen >> log.txt"]},
			{
				"label": "all", "type": "process", "command": "sh", "args": ["-c", "cat log.txt"],
				"dependsOn": ["prep", "gen"], "dependsOrder": "sequence"
			}
		],
	}`)
	if err := tr.Click("Terminal menu"); err != nil {
		t.Fatalf("open terminal menu: %v", err)
	}
	pump(tr, 4)
	if err := tr.Hover("Run Task"); err != nil {
		t.Fatalf("hover run task: %v", err)
	}
	pump(tr, 2)
	if err := tr.Click("all"); err != nil {
		t.Fatalf("pick task: %v", err)
	}
	pump(tr, 2)
	first := termLeaves(app.termRoot)
	if len(first) != 2 || first[1].task == nil || first[1].task.Label != "prep" {
		t.Fatalf("after start leaves = %d, want shell + prep only", len(first))
	}
	leaves := waitTaskPanes(t, tr, 4, "all task panes")
	order := make([]string, 0, len(leaves))
	for _, p := range leaves[1:] {
		if p.task != nil {
			order = append(order, p.task.Label)
		}
	}
	if strings.Join(order, ",") != "prep,gen,all" {
		t.Fatalf("pane order = %v, want prep,gen,all", order)
	}
	main := findTaskLeaf(leaves, "all")
	pumpUntil(t, tr, func() bool {
		if main == nil || main.tv == nil {
			return false
		}
		return main.tv.Exited.Load() && strings.Contains(main.tv.GridText(), "prep") && strings.Contains(main.tv.GridText(), "gen")
	}, "root task output")
	body, err := os.ReadFile(filepath.Join(dir, "log.txt"))
	if err != nil {
		t.Fatalf("read log: %v", err)
	}
	if string(body) != "prep\ngen\n" {
		t.Errorf("dependency order log = %q, want prep\\ngen\\n", body)
	}
}

// TestTaskDependsOnRunsParallel pins the default order: both
// dependencies start together and the root waits for both to finish.
func TestTaskDependsOnRunsParallel(t *testing.T) {
	resetAppState()
	t.Cleanup(resetAppState)
	withConfigFile(t, t.TempDir())
	tr, dir := openTermMenuPanel(t, nil, "")
	writeTaskConfig(t, dir, `{
		"version": "2.0.0",
		"tasks": [
			{"label": "slow", "type": "process", "command": "sh", "args": ["-c", "sleep 0.4; echo one >> log.txt"]},
			{"label": "fast", "type": "process", "command": "sh", "args": ["-c", "echo two >> log.txt"]},
			{"label": "all", "type": "process", "command": "sh", "args": ["-c", "cat log.txt"], "dependsOn": ["slow", "fast"]}
		],
	}`)
	if err := tr.Click("Terminal menu"); err != nil {
		t.Fatalf("open terminal menu: %v", err)
	}
	pump(tr, 4)
	if err := tr.Hover("Run Task"); err != nil {
		t.Fatalf("hover run task: %v", err)
	}
	pump(tr, 2)
	if err := tr.Click("all"); err != nil {
		t.Fatalf("pick task: %v", err)
	}
	leaves := waitTaskPanes(t, tr, 3, "parallel dependency panes")
	if findTaskLeaf(leaves, "slow") == nil || findTaskLeaf(leaves, "fast") == nil {
		t.Fatalf("parallel deps did not both start: %+v", leaves)
	}
	if findTaskLeaf(leaves, "all") != nil {
		t.Fatal("root task started before its dependencies finished")
	}
	leaves = waitTaskPanes(t, tr, 4, "root task pane")
	main := findTaskLeaf(leaves, "all")
	pumpUntil(t, tr, func() bool {
		if main == nil || main.tv == nil {
			return false
		}
		grid := main.tv.GridText()
		return main.tv.Exited.Load() && strings.Contains(grid, "one") && strings.Contains(grid, "two")
	}, "root task output")
	body, err := os.ReadFile(filepath.Join(dir, "log.txt"))
	if err != nil {
		t.Fatalf("read log: %v", err)
	}
	if !strings.Contains(string(body), "one") || !strings.Contains(string(body), "two") {
		t.Errorf("parallel log = %q, want both dependency outputs", body)
	}
}

// TestTaskDependsOnFailureSkipsRoot pins the failure gate: a dependency
// exiting non-zero blocks the task that depends on it and toasts.
func TestTaskDependsOnFailureSkipsRoot(t *testing.T) {
	resetAppState()
	t.Cleanup(resetAppState)
	withConfigFile(t, t.TempDir())
	tr, dir := openTermMenuPanel(t, nil, "")
	writeTaskConfig(t, dir, `{
		"version": "2.0.0",
		"tasks": [
			{"label": "bad", "type": "process", "command": "sh", "args": ["-c", "exit 3"]},
			{"label": "after", "type": "process", "command": "sh", "args": ["-c", "echo ran > after.txt"], "dependsOn": "bad"}
		],
	}`)
	if err := tr.Click("Terminal menu"); err != nil {
		t.Fatalf("open terminal menu: %v", err)
	}
	pump(tr, 4)
	if err := tr.Hover("Run Task"); err != nil {
		t.Fatalf("hover run task: %v", err)
	}
	pump(tr, 2)
	if err := tr.Click("after"); err != nil {
		t.Fatalf("pick task: %v", err)
	}
	pumpUntil(t, tr, func() bool { return len(app.taskPlans) == 0 }, "failed plan cleanup")
	pump(tr, 4)
	if _, err := os.Stat(filepath.Join(dir, "after.txt")); !os.IsNotExist(err) {
		t.Errorf("dependent task ran after dependency failure: stat err=%v", err)
	}
	if p := findTaskLeaf(termLeaves(app.termRoot), "after"); p != nil {
		t.Errorf("blocked dependent task opened a pane: %+v", p)
	}
	if !tr.HasText("Task failed") {
		t.Errorf("failure toast missing: %v", tr.Texts())
	}
}

// TestTaskProblemMatcherMenuJumps drives a task with a problemMatcher:
// its output becomes a Task Problems menu entry whose click opens the
// file at the captured line and column.
func TestTaskProblemMatcherMenuJumps(t *testing.T) {
	resetAppState()
	t.Cleanup(resetAppState)
	withConfigFile(t, t.TempDir())
	tr, dir := openTermMenuPanel(t, nil, "")
	src := "package main\n\nfunc main() {\n\tx := 1\n}\n"
	if err := os.WriteFile(filepath.Join(dir, "main.go"), []byte(src), 0o644); err != nil {
		t.Fatal(err)
	}
	writeTaskConfig(t, dir, `{
		"version": "2.0.0",
		"problemMatcher": {
			"$demo": {
				"owner": "demo", "source": "demo",
				"fileLocation": ["relative", "${workspaceFolder}"],
				"pattern": {
					"regexp": "^(?<file>[^:]+):(?<line>\\d+):(?<col>\\d+): (?<severity>error|warning): (?<message>.+)$",
					"file": "file", "line": "line", "column": "col",
					"severity": "severity", "message": "message"
				}
			}
		},
		"tasks": [
			{
				"label": "lint", "type": "process", "command": "sh",
				"args": ["-c", "printf '\\033[31mmain.go:4:2: error: undefined: x\\033[0m\\n'"],
				"problemMatcher": "$demo"
			}
		],
	}`)
	if err := tr.Click("Terminal menu"); err != nil {
		t.Fatalf("open terminal menu: %v", err)
	}
	pump(tr, 4)
	if err := tr.Hover("Run Task"); err != nil {
		t.Fatalf("hover run task: %v", err)
	}
	pump(tr, 2)
	if err := tr.Click("lint"); err != nil {
		t.Fatalf("pick task: %v", err)
	}
	pumpUntil(t, tr, func() bool {
		leaves := termLeaves(app.termRoot)
		p := findTaskLeaf(leaves, "lint")
		return p != nil && p.tv != nil && p.tv.Exited.Load() && len(p.scan.Problems()) == 1
	}, "lint problem capture")
	pump(tr, 4)
	if err := tr.Click("Terminal menu"); err != nil {
		t.Fatalf("reopen terminal menu: %v", err)
	}
	pump(tr, 4)
	if !tr.HasText("Task Problems (1)") {
		t.Fatalf("Task Problems submenu missing: %v", tr.Texts())
	}
	if err := tr.Hover("Task Problems (1)"); err != nil {
		t.Fatalf("hover task problems: %v", err)
	}
	pump(tr, 2)
	itemLabel := "main.go:4:2  undefined: x"
	if !tr.HasText(itemLabel) {
		t.Fatalf("problem row missing: %v", tr.Texts())
	}
	if os.MkdirAll("../../bin/serow", 0o755) == nil {
		writeShot(t, "../../bin/serow/task-problems-menu.png", tr)
	}
	if err := tr.Click(itemLabel); err != nil {
		t.Fatalf("click problem: %v", err)
	}
	pumpUntil(t, tr, func() bool {
		ft := app.tab().activeFileTab()
		return ft != nil && ft.ed != nil && ft.path == "main.go"
	}, "problem jump opens main.go")
	pump(tr, 4)
	ft := app.tab().activeFileTab()
	if ft == nil || ft.ed == nil {
		t.Fatalf("active tab after problem click = %+v", ft)
	}
	if pos := ft.ed.CursorPos(); pos.Line != 3 || pos.Col != 1 {
		t.Errorf("caret = %+v, want line 3 col 1 (0-based)", pos)
	}
}
