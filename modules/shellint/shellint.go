// Package shellint embeds and injects minimal zsh, bash, and fish integration scripts that report OSC 133, OSC 7, title, and cursor shape.
package shellint

import (
	_ "embed"
	"errors"
	"fmt"
	"os"
	"os/user"
	"path/filepath"
	"slices"
	"strings"
	"sync"

	"github.com/antgroup/hugescm/modules/strengthen"
)

//go:embed scripts/zsh/.zshenv
var zshZshEnv string

//go:embed scripts/zsh/integration.zsh
var zshIntegration string

//go:embed scripts/bash/integration.bash
var bashIntegration string

//go:embed scripts/fish/vendor_conf.d/serow-shell-integration.fish
var fishIntegration string

var scripts = []struct {
	path string
	body string
}{
	{"zsh/.zshenv", zshZshEnv},
	{"zsh/integration.zsh", zshIntegration},
	{"bash/integration.bash", bashIntegration},
	{"fish/vendor_conf.d/serow-shell-integration.fish", fishIntegration},
}

var (
	ensureMu        sync.Mutex
	ensureRequested string
	ensureDir       string
	ensureDone      bool
	ensureErr       error
)

// DefaultDir is SEROW_SHELL_DIR, else <UserCacheDir>/serow/shell, else the temp dir.
func DefaultDir() string {
	if dir := strings.TrimSpace(os.Getenv("SEROW_SHELL_DIR")); dir != "" {
		return dir
	}
	if base, err := os.UserCacheDir(); err == nil && base != "" {
		return filepath.Join(base, "serow", "shell")
	}
	return filepath.Join(os.TempDir(), "serow-shell")
}

// Ensure installs the scripts in DefaultDir once per process and returns the directory.
func Ensure() (string, error) {
	ensureMu.Lock()
	defer ensureMu.Unlock()
	dir := DefaultDir()
	if ensureDone && ensureRequested == dir {
		return ensureDir, ensureErr
	}
	ensureRequested = dir
	if err := Install(dir); err != nil {
		fallback := filepath.Join(os.TempDir(), fmt.Sprintf("serow-shell-%d", os.Getpid()))
		if ferr := Install(fallback); ferr == nil {
			ensureDir, ensureErr = fallback, nil
		} else {
			ensureDir, ensureErr = dir, err
		}
	} else {
		ensureDir, ensureErr = dir, nil
	}
	ensureDone = true
	return ensureDir, ensureErr
}

// Install atomically writes every embedded script below dir, leaving identical files untouched.
func Install(dir string) error {
	if dir == "" {
		return errors.New("shellint: empty dir")
	}
	for _, script := range scripts {
		if err := writeAtomic(filepath.Join(dir, filepath.FromSlash(script.path)), []byte(script.body)); err != nil {
			return err
		}
	}
	return nil
}

func writeAtomic(path string, body []byte) error {
	if old, err := strengthen.ReadFileMax(path, int64(len(body))); err == nil && string(old) == string(body) {
		return nil
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, body, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}

// Inject rewrites a shell spawn to load the scripts in dir; false leaves args and env untouched.
func Inject(program string, args []string, env []string, dir string) ([]string, []string, bool) {
	shell := shellName(program)
	if shell == "" || dir == "" {
		return args, env, false
	}
	if value, ok := envLookup(env, "SEROW_SHELL_INTEGRATION"); ok {
		low := strings.ToLower(strings.TrimSpace(value))
		switch low {
		case "", "0", "off", "false", "no", "disabled":
			return args, env, false
		}
		for token := range strings.FieldsSeq(low) {
			if token == "disabled" || token == "off" || token == "false" || token == "0" {
				return args, env, false
			}
		}
	}
	env = envSet(env, "SEROW_SHELL_INTEGRATION", "1")
	switch shell {
	case "zsh":
		return injectZsh(args, env, dir)
	case "bash":
		return injectBash(args, env, dir, strings.HasPrefix(program, "-"))
	case "fish":
		return injectFish(args, env, dir)
	}
	return args, env, false
}

func shellName(program string) string {
	name := filepath.Base(program)
	name = strings.TrimPrefix(name, "-")
	name = strings.ToLower(strings.TrimSuffix(name, ".exe"))
	switch name {
	case "zsh", "bash", "fish":
		return name
	}
	return ""
}

func injectZsh(args []string, env []string, dir string) ([]string, []string, bool) {
	if zshReadsCommandOrScript(args) {
		return args, env, false
	}
	if _, ok := envLookup(env, "ZDOTDIR"); ok {
		orig, _ := envLookup(env, "ZDOTDIR")
		env = envSet(env, "SEROW_ORIG_ZDOTDIR", orig)
	}
	startup := envValue(env, "ZDOTDIR")
	if startup == "" {
		startup = homeDir(env)
	}
	if !hasZshStartup(startup) {
		return args, env, false
	}
	env = envSet(env, "ZDOTDIR", filepath.Join(dir, "zsh"))
	return args, env, true
}

func zshReadsCommandOrScript(args []string) bool {
	for i := 0; i < len(args); i++ {
		arg := args[i]
		if arg == "--" {
			return i+1 < len(args)
		}
		if arg == "-" {
			continue
		}
		if strings.HasPrefix(arg, "--") {
			switch arg {
			case "--login", "--interactive", "--no-rcs", "--no-globalrcs", "--shinstdin":
				continue
			}
			return true
		}
		if strings.HasPrefix(arg, "-") || strings.HasPrefix(arg, "+") {
			letters := strings.TrimLeft(arg, "-+")
			if strings.ContainsAny(letters, "c") {
				return true
			}
			// -o takes a following option word.
			if strings.Contains(letters, "o") && i+1 < len(args) {
				i++
			}
			continue
		}
		return true
	}
	return false
}

func hasZshStartup(dir string) bool {
	for _, name := range []string{".zshrc", ".zshenv", ".zprofile", ".zlogin"} {
		if _, err := os.Stat(filepath.Join(dir, name)); err == nil {
			return true
		}
	}
	return false
}

func injectBash(args []string, env []string, dir string, programLogin bool) ([]string, []string, bool) {
	var out []string
	login := programLogin
	noRC, noProfile, rcfile := false, false, ""
	posix := false
	for i := 0; i < len(args); i++ {
		arg := args[i]
		if arg == "--" {
			if i+1 < len(args) {
				return args, env, false
			}
			break
		}
		if arg == "-" {
			continue
		}
		if strings.HasPrefix(arg, "--") {
			switch arg {
			case "--login":
				login = true
				out = append(out, arg)
			case "--posix":
				posix = true
				out = append(out, arg)
			case "--norc":
				noRC = true
			case "--noprofile":
				noProfile = true
			case "--rcfile", "--init-file":
				if i+1 >= len(args) {
					return args, env, false
				}
				rcfile = args[i+1]
				i++
			default:
				out = append(out, arg)
			}
			continue
		}
		if strings.HasPrefix(arg, "-") || strings.HasPrefix(arg, "+") {
			letters := strings.TrimLeft(arg, "-+")
			if strings.ContainsAny(letters, "cs") {
				return args, env, false
			}
			// Strip rc-affecting long/short? bash only has long for rc/noprofile.
			if strings.Contains(letters, "l") {
				login = true
			}
			if strings.Contains(letters, "o") || strings.Contains(letters, "O") {
				if strings.HasSuffix(letters, "o") || strings.HasSuffix(letters, "O") {
					if i+1 >= len(args) {
						return args, env, false
					}
					out = append(out, arg, args[i+1])
					i++
					continue
				}
			}
			out = append(out, arg)
			continue
		}
		// A non-option argument runs a script, not an interactive shell.
		return args, env, false
	}
	if !posix {
		out = append([]string{"--posix"}, out...)
	}
	env = envSet(env, "ENV", filepath.Join(dir, "bash", "integration.bash"))
	if noRC {
		env = envSet(env, "SEROW_BASH_NO_RC", "1")
	}
	if noProfile {
		env = envSet(env, "SEROW_BASH_NO_PROFILE", "1")
	}
	if rcfile != "" {
		env = envSet(env, "SEROW_BASH_RCFILE", rcfile)
	}
	if login {
		if _, ok := envLookup(env, "HISTFILE"); !ok {
			if home := homeDir(env); home != "" {
				env = envSet(env, "HISTFILE", filepath.Join(home, ".bash_history"))
				env = envSet(env, "SEROW_BASH_UNEXPORT_HISTFILE", "1")
			}
		}
	}
	return out, env, true
}

func injectFish(args []string, env []string, dir string) ([]string, []string, bool) {
	for _, arg := range args {
		if arg == "-c" || arg == "--command" || strings.HasPrefix(arg, "--command=") {
			return args, env, false
		}
		if !strings.HasPrefix(arg, "-") {
			return args, env, false
		}
		if strings.HasPrefix(arg, "-") && !strings.HasPrefix(arg, "--") && strings.Contains(arg[1:], "c") {
			return args, env, false
		}
	}
	root := filepath.Clean(dir)
	existing := envValue(env, "XDG_DATA_DIRS")
	parts := make([]string, 0, 4)
	parts = append(parts, root)
	for _, part := range filepath.SplitList(existing) {
		if part != "" && part != root {
			parts = append(parts, part)
		}
	}
	env = envSet(env, "SEROW_FISH_DIR", root)
	env = envSet(env, "XDG_DATA_DIRS", strings.Join(parts, string(os.PathListSeparator)))
	return args, env, true
}

func envLookup(env []string, key string) (string, bool) {
	for _, e := range slices.Backward(env) {
		k, v, ok := strings.Cut(e, "=")
		if ok && k == key {
			return v, true
		}
	}
	return "", false
}

func envValue(env []string, key string) string {
	v, _ := envLookup(env, key)
	return v
}

func envSet(env []string, key, value string) []string {
	out := make([]string, 0, len(env)+1)
	for _, entry := range env {
		k, _, ok := strings.Cut(entry, "=")
		if ok && k == key {
			continue
		}
		out = append(out, entry)
	}
	return append(out, key+"="+value)
}

func homeDir(env []string) string {
	if home := envValue(env, "HOME"); home != "" {
		return home
	}
	if home := os.Getenv("HOME"); home != "" {
		return home
	}
	if u, err := user.Current(); err == nil {
		return u.HomeDir
	}
	return ""
}
