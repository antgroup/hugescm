package tasks

// model.go owns the task model, tasks.json parsing and task discovery:
// explicit .vscode/tasks.json tasks followed by auto-detected Go, Make and
// npm tasks, deduped by label.

import (
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
)

var taskVarRE = regexp.MustCompile(`\$\{[^}]+\}`)

// Task is one runnable task after discovery, before variable expansion.
type Task struct {
	Label           string
	Type            string // "shell" (default) or "process"
	Command         string
	Args            []string
	Options         Options
	Group           Group
	DependsOn       []string
	DependsOrder    string // "" or "parallel" (default), "sequence"
	ProblemMatchers []ProblemMatcher
	Source          string // "config", "go", "make" or "npm"
}

// Options are the task's launch options.
type Options struct {
	Cwd   string
	Env   map[string]string
	Shell string // shell executable override for shell tasks
}

// Group marks a task's role in the build/test workflow.
type Group struct {
	Kind      string // "", "build" or "test"
	IsDefault bool
}

// Context resolves task variables against a workspace and active file.
type Context struct {
	Root       string
	ActiveFile string
	Getenv     func(string) string
}

// Spec is a fully expanded, ready-to-run task.
type Spec struct {
	Label           string
	Type            string // "shell" or "process"
	Command         string
	Args            []string
	Dir             string
	Env             []string // KEY=VALUE, sorted by key
	Shell           string   // shell executable override for shell tasks
	ProblemMatchers []ProblemMatcher
}

type tasksFile struct {
	Version         string                     `json:"version"`
	Tasks           []taskJSON                 `json:"tasks"`
	ProblemMatchers map[string]json.RawMessage `json:"problemMatcher"`
}

type taskJSON struct {
	Label          string          `json:"label"`
	Type           string          `json:"type"`
	Command        string          `json:"command"`
	Args           []string        `json:"args"`
	Options        *optionsJSON    `json:"options"`
	Group          json.RawMessage `json:"group"`
	DependsOn      json.RawMessage `json:"dependsOn"`
	DependsOrder   string          `json:"dependsOrder"`
	ProblemMatcher json.RawMessage `json:"problemMatcher"`
}

type optionsJSON struct {
	Cwd   string            `json:"cwd"`
	Env   map[string]string `json:"env"`
	Shell json.RawMessage   `json:"shell"`
}

// Discover reads the root's explicit tasks.json plus auto-detected
// providers. A malformed resp. unreadable tasks.json is an error; provider
// files that fail to parse are ignored.
func Discover(root string) ([]Task, error) {
	if root == "" {
		return nil, errors.New("no workspace")
	}
	var explicit []Task
	path := filepath.Join(root, ".vscode", "tasks.json")
	if body, err := os.ReadFile(path); err == nil {
		explicit, err = Parse(body)
		if err != nil {
			return nil, fmt.Errorf(".vscode/tasks.json: %w", err)
		}
	} else if !os.IsNotExist(err) {
		return nil, fmt.Errorf(".vscode/tasks.json: %w", err)
	}
	out := append([]Task(nil), explicit...)
	seen := make(map[string]bool, len(out))
	for _, t := range out {
		seen[t.Label] = true
	}
	for _, list := range [][]Task{goTasks(root), makeTasks(root), npmTasks(root)} {
		for _, t := range list {
			if seen[t.Label] {
				continue
			}
			seen[t.Label] = true
			out = append(out, t)
		}
	}
	return out, nil
}

// Parse reads a tasks.json document (JSONC comments and trailing commas
// allowed).
func Parse(body []byte) ([]Task, error) {
	clean := stripJSONC(body)
	var doc tasksFile
	if err := json.Unmarshal(clean, &doc); err != nil {
		return nil, err
	}
	if v := strings.TrimSpace(doc.Version); v != "" && v != "2.0.0" {
		return nil, fmt.Errorf("unsupported version %q (want 2.0.0)", v)
	}
	defs := make(map[string]ProblemMatcher, len(doc.ProblemMatchers))
	for name, raw := range doc.ProblemMatchers {
		m, err := parseProblemMatcher(raw)
		if err != nil {
			return nil, fmt.Errorf("problemMatcher %q: %w", name, err)
		}
		defs[name] = m
	}
	out := make([]Task, 0, len(doc.Tasks))
	for i, raw := range doc.Tasks {
		label := strings.TrimSpace(raw.Label)
		if label == "" {
			return nil, fmt.Errorf("task %d has no label", i+1)
		}
		typ := strings.ToLower(strings.TrimSpace(raw.Type))
		if typ == "" {
			typ = "shell"
		}
		if typ != "shell" && typ != "process" {
			return nil, fmt.Errorf("task %q has unsupported type %q", label, typ)
		}
		cmd := strings.TrimSpace(raw.Command)
		if cmd == "" {
			return nil, fmt.Errorf("task %q has no command", label)
		}
		depends, err := parseDependsOn(raw.DependsOn)
		if err != nil {
			return nil, fmt.Errorf("task %q: %w", label, err)
		}
		order := strings.ToLower(strings.TrimSpace(raw.DependsOrder))
		if order != "" && order != "parallel" && order != "sequence" {
			return nil, fmt.Errorf("task %q has unsupported dependsOrder %q", label, raw.DependsOrder)
		}
		matchers, err := parseTaskProblemMatchers(raw.ProblemMatcher, defs)
		if err != nil {
			return nil, fmt.Errorf("task %q: %w", label, err)
		}
		t := Task{
			Label: label, Type: typ, Command: cmd,
			Args:            append([]string(nil), raw.Args...),
			Group:           parseGroup(raw.Group),
			DependsOn:       depends,
			DependsOrder:    order,
			ProblemMatchers: matchers,
			Source:          "config",
		}
		if raw.Options != nil {
			t.Options.Cwd = raw.Options.Cwd
			if raw.Options.Env != nil {
				t.Options.Env = make(map[string]string, len(raw.Options.Env))
				maps.Copy(t.Options.Env, raw.Options.Env)
			}
			t.Options.Shell = parseShell(raw.Options.Shell)
		}
		out = append(out, t)
	}
	return out, nil
}

// parseGroup accepts a group string ("build"/"test") or an object
// {"kind":"build","isDefault":true}.
func parseGroup(raw json.RawMessage) Group {
	if len(raw) == 0 || string(raw) == "null" {
		return Group{}
	}
	var word string
	if err := json.Unmarshal(raw, &word); err == nil {
		if g := normalizeGroupKind(word); g != "" {
			return Group{Kind: g}
		}
		return Group{}
	}
	var obj struct {
		Kind      string `json:"kind"`
		IsDefault bool   `json:"isDefault"`
	}
	if err := json.Unmarshal(raw, &obj); err == nil {
		if g := normalizeGroupKind(obj.Kind); g != "" {
			return Group{Kind: g, IsDefault: obj.IsDefault}
		}
	}
	return Group{}
}

func normalizeGroupKind(word string) string {
	switch strings.ToLower(strings.TrimSpace(word)) {
	case "build":
		return "build"
	case "test":
		return "test"
	}
	return ""
}

// parseShell accepts a shell path or an object with an executable field.
func parseShell(raw json.RawMessage) string {
	if len(raw) == 0 || string(raw) == "null" {
		return ""
	}
	var word string
	if err := json.Unmarshal(raw, &word); err == nil {
		return strings.TrimSpace(word)
	}
	var obj struct {
		Executable string `json:"executable"`
	}
	if err := json.Unmarshal(raw, &obj); err == nil {
		return strings.TrimSpace(obj.Executable)
	}
	return ""
}

// DefaultTask picks the default task for kind ("build" or "test"): an
// explicit isDefault wins, else the first task in that group.
func DefaultTask(list []Task, kind string) (Task, bool) {
	for _, t := range list {
		if t.Group.Kind == kind && t.Group.IsDefault {
			return t, true
		}
	}
	for _, t := range list {
		if t.Group.Kind == kind {
			return t, true
		}
	}
	return Task{}, false
}

// Resolve expands variables and returns the launch spec.
func (t Task) Resolve(ctx Context) (Spec, error) {
	typ := strings.ToLower(strings.TrimSpace(t.Type))
	if typ == "" {
		typ = "shell"
	}
	if typ != "shell" && typ != "process" {
		return Spec{}, fmt.Errorf("task %q has unsupported type %q", t.Label, typ)
	}
	cmd := strings.TrimSpace(Expand(t.Command, ctx))
	if cmd == "" {
		return Spec{}, fmt.Errorf("task %q has no command", t.Label)
	}
	args := make([]string, 0, len(t.Args))
	for _, a := range t.Args {
		args = append(args, Expand(a, ctx))
	}
	dir := Expand(t.Options.Cwd, ctx)
	if dir == "" {
		dir = ctx.Root
	}
	if ctx.Root != "" && !filepath.IsAbs(dir) {
		dir = filepath.Join(ctx.Root, dir)
	}
	env := make([]string, 0, len(t.Options.Env))
	keys := make([]string, 0, len(t.Options.Env))
	for k := range t.Options.Env {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, k := range keys {
		key := strings.TrimSpace(Expand(k, ctx))
		if key == "" {
			continue
		}
		env = append(env, key+"="+Expand(t.Options.Env[k], ctx))
	}
	shell := strings.TrimSpace(Expand(t.Options.Shell, ctx))
	var matchers []ProblemMatcher
	if len(t.ProblemMatchers) > 0 {
		matchers = make([]ProblemMatcher, len(t.ProblemMatchers))
		for i, m := range t.ProblemMatchers {
			base := strings.TrimSpace(Expand(m.FileBase, ctx))
			if base == "" {
				base = ctx.Root
			}
			if base == "" {
				base = dir
			}
			if ctx.Root != "" && !filepath.IsAbs(base) {
				base = filepath.Join(ctx.Root, base)
			}
			base = filepath.Clean(base)
			m.FileBase = base
			matchers[i] = m
		}
	}
	return Spec{
		Label: t.Label, Type: typ, Command: cmd, Args: args,
		Dir: dir, Env: env, Shell: shell,
		ProblemMatchers: matchers,
	}, nil
}

// parseDependsOn accepts a single task label or an array of labels.
func parseDependsOn(raw json.RawMessage) ([]string, error) {
	if len(raw) == 0 || string(raw) == "null" {
		return nil, nil
	}
	var one string
	if err := json.Unmarshal(raw, &one); err == nil {
		one = strings.TrimSpace(one)
		if one == "" {
			return nil, fmt.Errorf("dependsOn label is empty")
		}
		return []string{one}, nil
	}
	var many []string
	if err := json.Unmarshal(raw, &many); err != nil {
		return nil, fmt.Errorf("dependsOn must be a string or an array of strings")
	}
	out := make([]string, 0, len(many))
	for _, label := range many {
		label = strings.TrimSpace(label)
		if label == "" {
			return nil, fmt.Errorf("dependsOn label is empty")
		}
		out = append(out, label)
	}
	return out, nil
}

// Expand replaces the variables Serow supports and leaves unknown
// ${...} sequences untouched so shell parameter expansions survive.
func Expand(s string, ctx Context) string {
	if !strings.Contains(s, "${") {
		return s
	}
	return taskVarRE.ReplaceAllStringFunc(s, func(match string) string {
		name := match[2 : len(match)-1]
		val, ok := lookupVar(name, ctx)
		if !ok {
			return match
		}
		return val
	})
}

func lookupVar(name string, ctx Context) (string, bool) {
	if key, ok := strings.CutPrefix(name, "env:"); ok {
		if ctx.Getenv == nil {
			return os.Getenv(key), true
		}
		return ctx.Getenv(key), true
	}
	file := ctx.ActiveFile
	switch name {
	case "workspaceFolder", "workspaceRoot":
		return ctx.Root, true
	case "workspaceFolderBasename":
		if ctx.Root == "" {
			return "", true
		}
		return filepath.Base(ctx.Root), true
	case "fileWorkspaceFolder":
		if ctx.Root != "" {
			return ctx.Root, true
		}
		return "", true
	case "file":
		return file, true
	case "relativeFile", "relativeFileDirname":
		if file == "" || ctx.Root == "" {
			return "", true
		}
		rel, err := filepath.Rel(ctx.Root, file)
		if err != nil {
			return "", true
		}
		rel = filepath.ToSlash(rel)
		if name == "relativeFile" {
			return rel, true
		}
		return filepath.ToSlash(filepath.Dir(rel)), true
	case "fileDirname":
		if file == "" {
			return "", true
		}
		return filepath.Dir(file), true
	case "fileBasename":
		if file == "" {
			return "", true
		}
		return filepath.Base(file), true
	case "fileBasenameNoExtension":
		if file == "" {
			return "", true
		}
		base := filepath.Base(file)
		return strings.TrimSuffix(base, filepath.Ext(base)), true
	case "fileExtname":
		if file == "" {
			return "", true
		}
		return filepath.Ext(file), true
	case "pathSeparator":
		return string(filepath.Separator), true
	case "/":
		return string(filepath.Separator), true
	}
	return "", false
}
