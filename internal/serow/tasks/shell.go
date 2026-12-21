package tasks

// shell.go turns a resolved Spec into the executable and argv a PTY or
// process launch can run, with cross-platform argument quoting for shell
// tasks.

import (
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
)

// Spawn returns the executable and argv for the spec. defaultShell is
// used by shell tasks when options.shell is empty; empty defaultShell
// falls back to $SHELL / /bin/sh (COMSPEC / cmd.exe on Windows).
func (s Spec) Spawn(defaultShell string) (string, []string, error) {
	typ := strings.ToLower(strings.TrimSpace(s.Type))
	if typ == "" {
		typ = "shell"
	}
	if strings.TrimSpace(s.Command) == "" {
		return "", nil, fmt.Errorf("task %q has no command", s.Label)
	}
	if typ == "process" {
		return s.Command, append([]string(nil), s.Args...), nil
	}
	if typ != "shell" {
		return "", nil, fmt.Errorf("task %q has unsupported type %q", s.Label, typ)
	}
	line := CommandLine(s.Command, s.Args, runtime.GOOS)
	shell := strings.TrimSpace(s.Shell)
	if shell == "" {
		shell = strings.TrimSpace(defaultShell)
	}
	if shell == "" {
		if runtime.GOOS == "windows" {
			shell = os.Getenv("COMSPEC")
			if shell == "" {
				shell = "cmd.exe"
			}
		} else {
			shell = os.Getenv("SHELL")
			if shell == "" {
				shell = "/bin/sh"
			}
		}
	}
	base := strings.ToLower(filepath.Base(shell))
	switch {
	case runtime.GOOS == "windows" && (base == "powershell" || base == "powershell.exe" || base == "pwsh" || base == "pwsh.exe"):
		return shell, []string{"-NoLogo", "-Command", line}, nil
	case runtime.GOOS == "windows" && (base == "cmd" || base == "cmd.exe"):
		return shell, []string{"/d", "/s", "/c", line}, nil
	default:
		return shell, []string{"-c", line}, nil
	}
}

// CommandLine joins a shell command and its arguments for goos. The
// command itself is a shell line; each argument is quoted as one word.
func CommandLine(command string, args []string, goos string) string {
	var b strings.Builder
	b.WriteString(command)
	for _, a := range args {
		b.WriteByte(' ')
		b.WriteString(quoteArg(a, goos))
	}
	return b.String()
}

func quoteArg(arg, goos string) string {
	if goos == "windows" {
		return windowsQuote(arg)
	}
	return posixQuote(arg)
}

func posixQuote(arg string) string {
	if arg == "" {
		return "''"
	}
	safe := true
	for _, r := range arg {
		if (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9') ||
			strings.ContainsRune("_@%+=:,./-", r) {
			continue
		}
		safe = false
		break
	}
	if safe {
		return arg
	}
	return "'" + strings.ReplaceAll(arg, "'", `'\''`) + "'"
}

func windowsQuote(arg string) string {
	if arg == "" {
		return `""`
	}
	need := false
	for _, r := range arg {
		if r == ' ' || r == '\t' || r == '\n' || r == '"' || strings.ContainsRune(`&|<>()^%!`, r) {
			need = true
			break
		}
	}
	if !need {
		return arg
	}
	var b strings.Builder
	b.WriteByte('"')
	for i := 0; i < len(arg); i++ {
		switch arg[i] {
		case '"':
			b.WriteString(`\"`)
		case '\\':
			// Escape backslashes that precede a quote or the closing quote.
			j := i
			for j < len(arg) && arg[j] == '\\' {
				j++
			}
			if j == len(arg) || arg[j] == '"' {
				for k := i; k < j; k++ {
					b.WriteString(`\\`)
				}
				i = j - 1
			} else {
				b.WriteString(`\`)
			}
		default:
			b.WriteByte(arg[i])
		}
	}
	b.WriteByte('"')
	return b.String()
}
