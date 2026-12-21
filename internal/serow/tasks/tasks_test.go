package tasks

import (
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"strings"
	"testing"
)

func TestParseJSONCAndGroups(t *testing.T) {
	body := []byte(`{
		// a comment
		"version": "2.0.0",
		"tasks": [
			{
				"label": "build",
				"type": "process",
				"command": "make",
				"args": ["build",],
				"group": {"kind": "build", "isDefault": true},
				"options": {"cwd": "${workspaceFolder}/sub", "env": {"B": "2", "A": "1"}, "shell": {"executable": "/bin/bash"}},
			},
			{"label": "lint", "command": "golangci-lint run", "group": "test", /* inline */ "type": "shell"},
		],
	}`)
	list, err := Parse(body)
	if err != nil {
		t.Fatalf("parse: %v", err)
	}
	if len(list) != 2 {
		t.Fatalf("tasks = %d, want 2", len(list))
	}
	b := list[0]
	if b.Label != "build" || b.Type != "process" || b.Command != "make" || !reflect.DeepEqual(b.Args, []string{"build"}) {
		t.Errorf("build task = %+v", b)
	}
	if b.Group.Kind != "build" || !b.Group.IsDefault {
		t.Errorf("group = %+v", b.Group)
	}
	if b.Options.Cwd != "${workspaceFolder}/sub" || b.Options.Env["A"] != "1" || b.Options.Shell != "/bin/bash" {
		t.Errorf("options = %+v", b.Options)
	}
	if list[1].Type != "shell" || list[1].Group.Kind != "test" || list[1].Group.IsDefault {
		t.Errorf("lint task = %+v", list[1])
	}
}

func TestParseErrors(t *testing.T) {
	for name, body := range map[string]string{
		"missing label":   `{"version":"2.0.0","tasks":[{"command":"echo hi"}]}`,
		"missing command": `{"version":"2.0.0","tasks":[{"label":"x"}]}`,
		"bad type":        `{"version":"2.0.0","tasks":[{"label":"x","type":"npm","command":"x"}]}`,
		"bad version":     `{"version":"1.0.0","tasks":[]}`,
	} {
		if _, err := Parse([]byte(body)); err == nil {
			t.Errorf("%s: expected error", name)
		}
	}
}

func TestDiscoverProvidersAndDedupe(t *testing.T) {
	root := t.TempDir()
	if err := os.WriteFile(filepath.Join(root, "go.mod"), []byte("module example.com/x\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	makefile := []byte("# comment\n.PHONY: test\nbuild: deps\n\techo build\ntest: build\n\techo test\nrun:\n\techo run\nVERSION := 1\ncheck-%:\n\techo pattern\n")
	if err := os.WriteFile(filepath.Join(root, "Makefile"), makefile, 0o644); err != nil {
		t.Fatal(err)
	}
	pkg := `{"name":"x","scripts":{"test":"go test ./...","lint":"eslint ."}}`
	if err := os.WriteFile(filepath.Join(root, "package.json"), []byte(pkg), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(root, ".vscode"), 0o755); err != nil {
		t.Fatal(err)
	}
	cfg := `{"version":"2.0.0","tasks":[{"label":"go: test","command":"custom-go test"}]}`
	if err := os.WriteFile(filepath.Join(root, ".vscode", "tasks.json"), []byte(cfg), 0o644); err != nil {
		t.Fatal(err)
	}
	list, err := Discover(root)
	if err != nil {
		t.Fatalf("discover: %v", err)
	}
	byLabel := map[string]Task{}
	for _, task := range list {
		byLabel[task.Label] = task
	}
	if got := byLabel["go: test"]; got.Source != "config" || got.Command != "custom-go test" {
		t.Errorf("explicit go: test was not kept: %+v", got)
	}
	for _, want := range []string{"go: build", "go: vet", "make: build", "make: test", "make: run", "npm: lint", "npm: test"} {
		if _, ok := byLabel[want]; !ok {
			t.Errorf("missing provider task %q in %v", want, keys(byLabel))
		}
	}
	if _, ok := byLabel["make: .PHONY"]; ok {
		t.Error("make parser kept .PHONY")
	}
	if _, ok := byLabel["make: check-%"]; ok {
		t.Error("make parser kept pattern rule")
	}
	if got := byLabel["make: test"].Group; got.Kind != "test" {
		t.Errorf("make test group = %+v", got)
	}
	if got := byLabel["npm: test"].Group; got.Kind != "test" {
		t.Errorf("npm test group = %+v", got)
	}
	bt, ok := DefaultTask(list, "build")
	if !ok || bt.Label != "go: build" {
		t.Errorf("default build = %+v / %v", bt, ok)
	}
	tt, ok := DefaultTask(list, "test")
	if !ok || tt.Label != "make: test" {
		t.Errorf("default test = %+v / %v", tt, ok)
	}
}

func keys(m map[string]Task) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	return out
}

func TestExpandAndResolve(t *testing.T) {
	root := filepath.Join(t.TempDir(), "repo")
	if err := os.MkdirAll(filepath.Join(root, "pkg"), 0o755); err != nil {
		t.Fatal(err)
	}
	file := filepath.Join(root, "pkg", "main.go")
	ctx := Context{
		Root: root, ActiveFile: file,
		Getenv: func(k string) string {
			if k == "FOO" {
				return "bar"
			}
			return ""
		},
	}
	task := Task{
		Label: "run", Command: "echo ${workspaceFolder} ${relativeFile} ${fileBasename} ${fileExtname} ${env:FOO} ${HOME}",
		Args:    []string{"--dir=${fileDirname}", "${workspaceFolderBasename}"},
		Options: Options{Cwd: "${relativeFileDirname}", Env: map[string]string{"Z": "${fileBasenameNoExtension}", "A": "x"}},
	}
	got, err := task.Resolve(ctx)
	if err != nil {
		t.Fatalf("resolve: %v", err)
	}
	wantCmd := "echo " + root + " pkg/main.go main.go .go bar ${HOME}"
	if got.Command != wantCmd {
		t.Errorf("command = %q, want %q", got.Command, wantCmd)
	}
	wantArgs := []string{"--dir=" + filepath.Join(root, "pkg"), "repo"}
	if !reflect.DeepEqual(got.Args, wantArgs) {
		t.Errorf("args = %v, want %v", got.Args, wantArgs)
	}
	if got.Dir != filepath.Join(root, "pkg") {
		t.Errorf("dir = %q", got.Dir)
	}
	if !reflect.DeepEqual(got.Env, []string{"A=x", "Z=main"}) {
		t.Errorf("env = %v", got.Env)
	}
	if !strings.HasSuffix(got.Label, "run") {
		t.Errorf("label = %q", got.Label)
	}
}

func TestSpawnProcessAndShell(t *testing.T) {
	proc := Spec{Label: "p", Type: "process", Command: "go", Args: []string{"test", "./..."}}
	file, args, err := proc.Spawn("")
	if err != nil {
		t.Fatalf("process spawn: %v", err)
	}
	if file != "go" || !reflect.DeepEqual(args, []string{"test", "./..."}) {
		t.Errorf("process = %q %v", file, args)
	}

	sh := Spec{Label: "s", Type: "shell", Command: "echo", Args: []string{"hello world", "it's"}, Shell: "/bin/bash"}
	file, args, err = sh.Spawn("")
	if err != nil {
		t.Fatalf("shell spawn: %v", err)
	}
	if file != "/bin/bash" || len(args) != 2 || args[0] != "-c" {
		t.Fatalf("shell = %q %v", file, args)
	}
	if want := `echo 'hello world' 'it'\''s'`; args[1] != want {
		t.Errorf("shell line = %q, want %q", args[1], want)
	}

	if defaultShell := "/bin/zsh"; runtime.GOOS != "windows" {
		file, _, err = Spec{Type: "shell", Command: "true"}.Spawn(defaultShell)
		if err != nil || file != defaultShell {
			t.Errorf("default shell = %q err %v", file, err)
		}
	}

	if got := CommandLine("echo", []string{"a b", `x"y`}, "windows"); got != `echo "a b" "x\"y"` {
		t.Errorf("windows line = %q", got)
	}
}
