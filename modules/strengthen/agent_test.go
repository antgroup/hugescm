package strengthen

import "testing"

func TestDetectAgent(t *testing.T) {
	cases := []struct {
		name string
		comm string
		argv []string
		want string
	}{
		{"exact comm", "claude", nil, "claude"},
		{"case folded", "Claude", nil, "claude"},
		{"exe suffix", "codex.exe", nil, "codex"},
		{"hyphen prefix", "claude-2", nil, "claude"},
		{"cursor-agent exact", "cursor-agent", nil, "cursor-agent"},
		{"codebuddy exact", "codebuddy", nil, "codebuddy"},
		{"short exact amp", "amp", nil, "amp"},
		{"short exact omp", "omp", nil, "omp"},
		{"pi exact", "pi", nil, "pi"},
		{"pi does not prefix-match", "pi-something", nil, ""},
		{"pig exact", "pig", nil, "pig"},
		{"non-agent", "vim", []string{"vim", "main.go"}, ""},
		{"node script", "node", []string{"node", "/opt/tool/bin/codex.js"}, "codex"},
		{"python script", "python3", []string{"python3", "/srv/agents/aider.py"}, "aider"},
		{"argv beyond index 2 ignored", "node", []string{"node", "a", "b", "claude"}, ""},
		{"npm scoped shim", "node", []string{"node", "/usr/local/lib/node_modules/@anthropic-ai/claude-code/cli.js"}, "claude"},
		{"npm node_modules shim", "node", []string{"node", "/usr/lib/node_modules/gemini/index.js"}, "gemini"},
		{"windows npm shim", "node", []string{"node", `C:\Users\x\AppData\Roaming\npm\node_modules\@anthropic-ai\claude-code\cli.js`}, "claude"},
		{"agent-code shim", "node", []string{"node", "/opt/droid-code/run.js"}, "droid"},
	}
	for _, c := range cases {
		if got := DetectAgent(c.comm, c.argv); got != c.want {
			t.Errorf("%s: DetectAgent(%q, %v) = %q, want %q", c.name, c.comm, c.argv, got, c.want)
		}
	}
}

func TestDetectAgentEveryTableEntry(t *testing.T) {
	for _, a := range agentNames {
		if got := DetectAgent(a, nil); got != a {
			t.Errorf("DetectAgent(%q) = %q, want exact table hit", a, got)
		}
	}
}

func TestRuntimeName(t *testing.T) {
	cases := map[string]string{
		"node":                "node",
		"node.exe":            "node",
		"/usr/local/bin/node": "node",
		"bun":                 "bun",
		"deno":                "deno",
		"python":              "python",
		"python3":             "python",
		"/usr/bin/python3":    "python",
		"ruby":                "ruby",
		"perl":                "perl",
		"php":                 "php",
		"bash":                "",
		"":                    "",
		"python3.11":          "",
	}
	for name, want := range cases {
		if got := RuntimeName(name); got != want {
			t.Errorf("RuntimeName(%q) = %q, want %q", name, got, want)
		}
	}
}
