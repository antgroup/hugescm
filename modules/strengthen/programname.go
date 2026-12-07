package strengthen

import (
	"path/filepath"
	"strings"
)

// ProgramName returns the name a foreground process is best known by, from its
// comm + argv — the GoRex pane-header model (internal/rex/proc.go programName,
// ported verbatim): a longer argv[0] basename wins over the 16-byte-truncated
// p_comm, and interpreters running a script out of a bin/node_modules path name
// the SCRIPT (node …/bin/codex.js → codex) while ad-hoc scripts (node demo.mjs)
// keep the interpreter name. Pure + cross-platform (no sysctl at this layer).
func ProgramName(name string, args []string) string {
	// GoRex programName (upstream 2026-10-08): Windows argv[0] basenames carry
	// a .exe the comm never does ("npm.cmd"/"node.exe" name the same program).
	name = strings.TrimPrefix(name, "-")
	if len(args) > 0 {
		base := strings.TrimPrefix(filepath.Base(args[0]), "-")
		if ext := filepath.Ext(base); strings.EqualFold(ext, ".exe") {
			base = strings.TrimSuffix(base, ext)
		}
		if base != "" && len(base) > len(name) && strings.HasPrefix(base, name) {
			// p_comm is cut at 16 bytes.
			name = base
		}
	}
	if interpreters[name] && len(args) > 1 {
		for _, a := range args[1:] {
			if strings.HasPrefix(a, "-") {
				continue
			}
			script := filepath.Base(a)
			if ext := filepath.Ext(script); ext == ".js" || ext == ".mjs" || ext == ".cjs" || ext == ".ts" || ext == ".py" || ext == ".rb" {
				script = strings.TrimSuffix(script, ext)
			}
			// npm runs …/npm/bin/npm-cli.js where no link names it npm.
			script = strings.TrimSuffix(script, "-cli")
			// node …/bin/codex.js; but node demo/snake.mjs stays node.
			// ToSlash first: a Windows argv path's backslashes miss "/bin/".
			if strings.Contains(filepath.ToSlash(a), "/bin/") || strings.Contains(a, "node_modules") {
				return script
			}
			break
		}
	}
	return name
}

// interpreters run a script named by their first argument, which names
// the program better than they do: node …/codex.js is codex.
var interpreters = map[string]bool{
	"node": true, "bun": true, "deno": true, "python": true, "python3": true,
	"ruby": true, "perl": true, "php": true, "sh": true, "bash": true,
}
