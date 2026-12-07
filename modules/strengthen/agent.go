package strengthen

import (
	"path/filepath"
	"strings"
)

// agentNames are the coding agents the pane header recognizes by executable or
// script name.
var agentNames = []string{
	"claude", "codex", "gemini", "opencode", "amp", "aider", "cursor-agent", "droid",
	"qwen", "goose", "crush", "copilot", "kiro-cli", "cline", "auggie", "kimi", "pi", "omp",
	"codebuddy", "pig",
}

var agentSet = func() map[string]bool {
	m := make(map[string]bool, len(agentNames))
	for _, a := range agentNames {
		m[a] = true
	}
	return m
}()

// DetectAgent returns the coding agent a foreground process is, from its comm
// name and argv; candidates are name + argv[0..2] basenames (lowercased, extension
// stripped); a match is exact, an "<agent>-" prefix (pi exact only), or an npm
// shim path under node_modules/<agent>/ or <agent>-code/. "" when none.
func DetectAgent(name string, argv []string) string {
	cands := make([]string, 0, 4)
	cands = append(cands, name)
	for i, a := range argv {
		if i >= 3 {
			break
		}
		cands = append(cands, filepath.Base(strings.ReplaceAll(a, `\`, "/")))
	}
	for _, c := range cands {
		c = strings.ToLower(c)
		if ext := filepath.Ext(c); ext != "" {
			c = strings.TrimSuffix(c, ext)
		}
		if c == "" {
			continue
		}
		if agentSet[c] {
			return c
		}
		for _, a := range agentNames {
			if a != "pi" && strings.HasPrefix(c, a+"-") {
				return a
			}
		}
	}
	for i, a := range argv {
		if i >= 3 {
			break
		}
		a = strings.ReplaceAll(a, `\`, "/")
		for _, ag := range agentNames {
			if strings.Contains(a, "/node_modules/"+ag+"/") || strings.Contains(a, "/"+ag+"-code/") {
				return ag
			}
		}
	}
	return ""
}

// RuntimeName normalizes a script interpreter's program/comm name (python3 →
// python); "" when name is not an interpreter.
func RuntimeName(name string) string {
	name = strings.ToLower(filepath.Base(strings.ReplaceAll(name, `\`, "/")))
	name = strings.TrimSuffix(name, ".exe")
	switch name {
	case "node":
		return "node"
	case "bun":
		return "bun"
	case "deno":
		return "deno"
	case "python", "python3":
		return "python"
	case "ruby":
		return "ruby"
	case "perl":
		return "perl"
	case "php":
		return "php"
	}
	return ""
}
