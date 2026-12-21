package tasks

import (
	"path/filepath"
	"strings"
	"testing"
)

func TestParseDependsAndProblemMatchers(t *testing.T) {
	body := []byte(`{
		"version": "2.0.0",
		"problemMatcher": {
			"$mine": {
				"owner": "mine", "source": "tool", "severity": "warning",
				"fileLocation": ["relative", "${workspaceFolder}"],
				"pattern": {
					"regexp": "^(\\S+):(\\d+):(\\d+): (error|warning): (.*)$",
					"file": 1, "line": 2, "column": 3, "severity": 4, "message": 5
				}
			}
		},
		"tasks": [
			{
				"label": "app", "command": "echo",
				"dependsOn": ["build", "gen"], "dependsOrder": "sequence",
				"problemMatcher": ["$go", "$mine"]
			},
			{
				"label": "single", "command": "echo", "dependsOn": "app",
				"problemMatcher": {
					"owner": "inline",
					"pattern": {
						"regexp": "FILE (?<file>.+) LINE (?<line>\\d+) (?<message>.+)",
						"file": "file", "line": "line", "message": "message"
					}
				}
			},
		],
	}`)
	list, err := Parse(body)
	if err != nil {
		t.Fatalf("parse: %v", err)
	}
	if len(list) != 2 {
		t.Fatalf("tasks = %d", len(list))
	}
	app := list[0]
	if strings.Join(app.DependsOn, ",") != "build,gen" || app.DependsOrder != "sequence" {
		t.Errorf("depends = %v order %q", app.DependsOn, app.DependsOrder)
	}
	if len(app.ProblemMatchers) != 2 || app.ProblemMatchers[0].Owner != "$go" || app.ProblemMatchers[1].Owner != "mine" {
		t.Fatalf("matchers = %+v", app.ProblemMatchers)
	}
	if app.ProblemMatchers[1].Severity != "warning" {
		t.Errorf("custom matcher severity = %q", app.ProblemMatchers[1].Severity)
	}
	single := list[1]
	if len(single.DependsOn) != 1 || single.DependsOn[0] != "app" {
		t.Errorf("single depends = %v", single.DependsOn)
	}
	if len(single.ProblemMatchers) != 1 || single.ProblemMatchers[0].Owner != "inline" {
		t.Errorf("inline matchers = %+v", single.ProblemMatchers)
	}
	root := filepath.Join(t.TempDir(), "repo")
	spec, err := app.Resolve(Context{Root: root})
	if err != nil {
		t.Fatalf("resolve: %v", err)
	}
	if len(spec.ProblemMatchers) != 2 {
		t.Fatalf("spec matchers = %d", len(spec.ProblemMatchers))
	}
	if got := spec.ProblemMatchers[1].FileBase; got != root {
		t.Errorf("custom base = %q, want %q", got, root)
	}
	if got := spec.ProblemMatchers[0].FileBase; got != root {
		t.Errorf("default base = %q, want %q", got, root)
	}
}

func TestParseRejectsBadTaskFields(t *testing.T) {
	cases := map[string]string{
		"unknown matcher":    `{"version":"2.0.0","tasks":[{"label":"x","command":"x","problemMatcher":"$nope"}]}`,
		"bad regexp":         `{"version":"2.0.0","tasks":[{"label":"x","command":"x","problemMatcher":{"pattern":{"regexp":"(","message":1}}}]}`,
		"bad group index":    `{"version":"2.0.0","tasks":[{"label":"x","command":"x","problemMatcher":{"pattern":{"regexp":"(a)","file":2}}}]}`,
		"bad named group":    `{"version":"2.0.0","tasks":[{"label":"x","command":"x","problemMatcher":{"pattern":{"regexp":"(a)","file":"nope"}}}]}`,
		"bad dependsOrder":   `{"version":"2.0.0","tasks":[{"label":"x","command":"x","dependsOn":"y","dependsOrder":"shuffled"}]}`,
		"bad dependsOn type": `{"version":"2.0.0","tasks":[{"label":"x","command":"x","dependsOn":3}]}`,
		"empty dependsOn":    `{"version":"2.0.0","tasks":[{"label":"x","command":"x","dependsOn":[""]}]}`,
		"bad fileLocation":   `{"version":"2.0.0","tasks":[{"label":"x","command":"x","problemMatcher":{"fileLocation":"remote","pattern":{"regexp":"(a)"}}}]}`,
	}
	for name, body := range cases {
		if _, err := Parse([]byte(body)); err == nil {
			t.Errorf("%s: expected error", name)
		}
	}
}

func TestBuildPlanOrderAndErrors(t *testing.T) {
	root := t.TempDir()
	list := []Task{
		{Label: "app", Type: "process", Command: "echo", DependsOn: []string{"build", "gen"}, DependsOrder: "sequence"},
		{Label: "build", Type: "process", Command: "echo", DependsOn: []string{"codegen"}},
		{Label: "gen", Type: "process", Command: "echo"},
		{Label: "codegen", Type: "process", Command: "echo"},
	}
	plan, err := BuildPlan(list, "app", Context{Root: root})
	if err != nil {
		t.Fatalf("build plan: %v", err)
	}
	if plan.Order != "sequence" || len(plan.Deps) != 2 || plan.Deps[0].Task.Label != "build" || plan.Deps[1].Task.Label != "gen" {
		t.Fatalf("plan = %+v", plan)
	}
	if plan.Deps[0].Order != "parallel" || len(plan.Deps[0].Deps) != 1 || plan.Deps[0].Deps[0].Task.Label != "codegen" {
		t.Fatalf("build deps = %+v", plan.Deps[0])
	}
	var labels []string
	plan.Walk(func(n *PlanNode) { labels = append(labels, n.Spec.Label) })
	if strings.Join(labels, ",") != "codegen,build,gen,app" {
		t.Errorf("walk = %v", labels)
	}
	if _, err := BuildPlan(list, "missing", Context{Root: root}); err == nil {
		t.Error("missing root task accepted")
	}
	missing := append([]Task(nil), list...)
	missing = append(missing, Task{Label: "broken", Type: "process", Command: "echo", DependsOn: []string{"ghost"}})
	if _, err := BuildPlan(missing, "broken", Context{Root: root}); err == nil || !strings.Contains(err.Error(), `unknown task "ghost"`) {
		t.Errorf("missing dependency error = %v", err)
	}
	cycle := append([]Task(nil), list...)
	cycle = append(cycle,
		Task{Label: "a", Type: "process", Command: "echo", DependsOn: []string{"b"}},
		Task{Label: "b", Type: "process", Command: "echo", DependsOn: []string{"a"}},
	)
	if _, err := BuildPlan(cycle, "a", Context{Root: root}); err == nil || !strings.Contains(err.Error(), "cycle") {
		t.Errorf("cycle error = %v", err)
	}
	self := []Task{{Label: "a", Type: "process", Command: "echo", DependsOn: []string{"a"}}}
	if _, err := BuildPlan(self, "a", Context{Root: root}); err == nil || !strings.Contains(err.Error(), "cycle") {
		t.Errorf("self cycle error = %v", err)
	}
}

func TestProblemScannerBuiltinsAndANSI(t *testing.T) {
	root := t.TempDir()
	body := []byte(`{
		"version": "2.0.0",
		"tasks": [
			{"label": "go", "command": "go", "problemMatcher": "$go"},
			{"label": "tsc", "command": "tsc", "problemMatcher": "$tsc"},
			{"label": "eslint", "command": "eslint", "problemMatcher": "$eslint"},
		],
	}`)
	list, err := Parse(body)
	if err != nil {
		t.Fatal(err)
	}
	resolve := func(label string) []ProblemMatcher {
		for _, task := range list {
			if task.Label == label {
				spec, err := task.Resolve(Context{Root: root})
				if err != nil {
					t.Fatal(err)
				}
				return spec.ProblemMatchers
			}
		}
		t.Fatalf("task %q not found", label)
		return nil
	}

	sc := NewProblemScanner(resolve("go"))
	sc.Write([]byte("\x1b[31mmain.go:12:4: und"))
	sc.Write([]byte("efined: x\x1b[0m\nmain.go:12:4: undefined: x\n"))
	sc.Flush()
	got := sc.Problems()
	if len(got) != 1 {
		t.Fatalf("go problems = %+v", got)
	}
	p := got[0]
	if p.File != filepath.Join(root, "main.go") || p.Line != 12 || p.Column != 4 || p.Message != "undefined: x" || p.Severity != "error" || p.Owner != "$go" {
		t.Errorf("go problem = %+v", p)
	}

	sc = NewProblemScanner(resolve("tsc"))
	sc.Write([]byte("web/app.ts(7,3): error TS2322: Type 'string' is not assignable to 'number'\n"))
	p = sc.Problems()[0]
	if p.File != filepath.Join(root, "web", "app.ts") || p.Line != 7 || p.Column != 3 || p.Code != "TS2322" || p.Message != "Type 'string' is not assignable to 'number'" {
		t.Errorf("tsc problem = %+v", p)
	}

	sc = NewProblemScanner(resolve("eslint"))
	sc.Write([]byte("src/a.js: line 2, col 5, Error - Unexpected console statement (no-console)\n"))
	p = sc.Problems()[0]
	if p.File != filepath.Join(root, "src", "a.js") || p.Line != 2 || p.Column != 5 || p.Code != "no-console" || p.Severity != "error" {
		t.Errorf("eslint problem = %+v", p)
	}
	if !strings.HasPrefix(p.Message, "Unexpected console statement") {
		t.Errorf("eslint message = %q", p.Message)
	}
}

func TestProblemScannerCustomMultiLineAndFlush(t *testing.T) {
	root := filepath.Join(t.TempDir(), "repo")
	body := []byte(`{
		"version": "2.0.0",
		"tasks": [{
			"label": "multi", "command": "tool",
			"problemMatcher": {
				"owner": "multi", "severity": "warning",
				"fileLocation": ["relative", "${workspaceFolder}/sub"],
				"pattern": [
					{"regexp": "^START (?<file>.+):(?<line>\\d+)$", "file": "file", "line": "line"},
					{"regexp": "^\\s+warn: (?<message>.+)$", "message": "message"}
				]
			}
		}]
	}`)
	list, err := Parse(body)
	if err != nil {
		t.Fatal(err)
	}
	spec, err := list[0].Resolve(Context{Root: root})
	if err != nil {
		t.Fatal(err)
	}
	sc := NewProblemScanner(spec.ProblemMatchers)
	sc.Write([]byte("START ../src/x.go:9\n   warn: unused variable\nnot a match\n"))
	sc.Write([]byte("START y.go:1\n   warn: no newline"))
	sc.Flush()
	got := sc.Problems()
	if len(got) != 2 {
		t.Fatalf("problems = %+v", got)
	}
	if got[0].File != filepath.Join(root, "src", "x.go") || got[0].Line != 9 || got[0].Message != "unused variable" || got[0].Severity != "warning" {
		t.Errorf("first = %+v", got[0])
	}
	if got[1].File != filepath.Join(root, "sub", "y.go") || got[1].Line != 1 || got[1].Message != "no newline" {
		t.Errorf("second = %+v", got[1])
	}
}
