package tasks

// providers.go derives tasks from common repository files when no
// explicit tasks.json entry covers them: Go modules, Makefile targets and
// npm scripts.

import (
	"bufio"
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"sort"
	"strings"
)

const providerTaskLimit = 80

func goTasks(root string) []Task {
	if info, err := os.Stat(filepath.Join(root, "go.mod")); err != nil || info.IsDir() {
		return nil
	}
	return []Task{
		{Label: "go: build", Type: "process", Command: "go", Args: []string{"build", "./..."}, Group: Group{Kind: "build"}, Source: "go"},
		{Label: "go: test", Type: "process", Command: "go", Args: []string{"test", "./..."}, Group: Group{Kind: "test"}, Source: "go"},
		{Label: "go: vet", Type: "process", Command: "go", Args: []string{"vet", "./..."}, Source: "go"},
	}
}

func makeTasks(root string) []Task {
	var body []byte
	for _, name := range []string{"Makefile", "makefile", "GNUmakefile"} {
		if b, err := os.ReadFile(filepath.Join(root, name)); err == nil {
			body = b
			break
		}
	}
	if body == nil {
		return nil
	}
	targets := makeTargets(body)
	out := make([]Task, 0, len(targets))
	for _, name := range targets {
		g := Group{}
		switch name {
		case "build":
			g.Kind = "build"
		case "test":
			g.Kind = "test"
		}
		out = append(out, Task{
			Label: "make: " + name, Type: "process",
			Command: "make", Args: []string{name},
			Group: g, Source: "make",
		})
	}
	return out
}

func makeTargets(body []byte) []string {
	seen := map[string]bool{}
	var out []string
	sc := bufio.NewScanner(bytes.NewReader(body))
	for sc.Scan() {
		line := sc.Text()
		if line == "" || line[0] == '\t' || line[0] == ' ' || line[0] == '#' {
			continue
		}
		colon := strings.IndexByte(line, ':')
		if colon <= 0 {
			continue
		}
		// :=, ::= and :: are assignments or pattern rules; skip :=/::=
		if colon+1 < len(line) && (line[colon+1] == '=' || line[colon+1] == ':') {
			continue
		}
		lhs := strings.TrimSpace(line[:colon])
		if lhs == "" || strings.ContainsAny(lhs, "=$%") {
			continue
		}
		for name := range strings.FieldsSeq(lhs) {
			if !validMakeTarget(name) || seen[name] {
				continue
			}
			seen[name] = true
			out = append(out, name)
			if len(out) >= providerTaskLimit {
				return out
			}
		}
	}
	return out
}

func validMakeTarget(name string) bool {
	if name == "" || name[0] == '.' {
		return false
	}
	for _, r := range name {
		if (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9') ||
			r == '_' || r == '-' || r == '.' {
			continue
		}
		return false
	}
	return true
}

func npmTasks(root string) []Task {
	body, err := os.ReadFile(filepath.Join(root, "package.json"))
	if err != nil {
		return nil
	}
	var pkg struct {
		Scripts map[string]string `json:"scripts"`
	}
	if err := json.Unmarshal(body, &pkg); err != nil || len(pkg.Scripts) == 0 {
		return nil
	}
	names := make([]string, 0, len(pkg.Scripts))
	for name := range pkg.Scripts {
		if strings.TrimSpace(name) != "" {
			names = append(names, name)
		}
	}
	sort.Strings(names)
	out := make([]Task, 0, len(names))
	for _, name := range names {
		g := Group{}
		switch name {
		case "build":
			g.Kind = "build"
		case "test":
			g.Kind = "test"
		}
		out = append(out, Task{
			Label: "npm: " + name, Type: "process",
			Command: "npm", Args: []string{"run", name},
			Group: g, Source: "npm",
		})
		if len(out) >= providerTaskLimit {
			break
		}
	}
	return out
}
