package strengthen

import (
	"os"
	"runtime"
	"testing"
)

// TestProgramName pins the GoRex programName() port (internal/rex/proc.go):
// the longer argv[0] basename beats the 16-byte-truncated p_comm, interpreter
// scripts under a bin/node_modules path rename the process, and ad-hoc scripts
// keep the interpreter name.
func TestProgramName(t *testing.T) {
	cases := []struct {
		name string
		comm string
		args []string
		want string
	}{
		{"comm alone", "vim", nil, "vim"},
		{"dash comm (login shell)", "-zsh", nil, "zsh"},
		{"longer argv0 beats truncated comm", "ht", []string{"/usr/bin/htop"}, "htop"},
		{"argv0 must extend the comm, not replace", "node", []string{"/usr/bin/weird"}, "node"},
		{"interpreter bin script", "node", []string{"node", "/opt/tool/bin/codex.js"}, "codex"},
		{"interpreter node_modules script", "node", []string{"node", "x/node_modules/.bin/serve.ts"}, "serve"},
		{"ad-hoc script keeps the interpreter", "node", []string{"node", "demo/snake.mjs"}, "node"},
		{"flags are skipped for scripts", "python3", []string{"python3", "-u", "/srv/app/bin/app.py"}, "app"},
		{"non-script wins", "python3", []string{"python3", "script.rb"}, "python3"},
		{"extension only strips for known exts", "node", []string{"node", "/bin/tool.sh"}, "tool.sh"},
		// GoRex 2026-10-08: .exe argv[0] basenames, npm-cli.js, drive-letter
		// paths. (The backslash /bin/ arm is GoRex-verbatim and only meaningful
		// at runtime on Windows, where filepath.Base splits it.)
		{"exe argv0 same program", "cmd", []string{`C:\WINDOWS\system32\cmd.exe`}, "cmd"},
		{"exe longer base beats truncated comm", "nod", []string{"/usr/local/bin/node.exe"}, "node"},
		{"npm-cli script names npm", "node", []string{"node", "/usr/local/bin/npm-cli.js"}, "npm"},
		{"drive-letter path still finds /bin/", "node", []string{"node", "C:/tools/bin/codex.js"}, "codex"},
	}
	for _, c := range cases {
		if got := ProgramName(c.comm, c.args); got != c.want {
			t.Errorf("%s: ProgramName(%q, %v) = %q, want %q", c.name, c.comm, c.args, got, c.want)
		}
	}
}

// TestProcReadersMustNotPanic: the /proc readers are live reads for the test's
// own pid where a reader exists, else the zero-value contract — either way a
// pane-header probe never panics and the stub platforms return empty (the
// frontend's Available=false fallback).
func TestProcReadersSelfOrStub(t *testing.T) {
	if runtime.GOOS != "linux" && runtime.GOOS != "darwin" {
		if c, a := ProcComm(1), ProcArgv(1); c != "" || a != nil {
			t.Fatalf("stub platform must return empty, got comm=%q argv=%v", c, a)
		}
		return
	}
	pid := os.Getpid()
	if ProcComm(pid) == "" {
		t.Fatalf("ProcComm(self %d) empty on %s", pid, runtime.GOOS)
	}
	if len(ProcArgv(pid)) == 0 {
		t.Fatalf("ProcArgv(self %d) empty on %s", pid, runtime.GOOS)
	}
}
