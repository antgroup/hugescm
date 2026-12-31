//go:build unix

package procosta

import (
	"fmt"
	"os"
	"os/exec"
	"strings"
	"testing"
	"time"
)

// TestMain also serves the PTY tests as a self-contained child program selected by PROCOSTA_TEST_HELPER.
func TestMain(m *testing.M) {
	switch os.Getenv("PROCOSTA_TEST_HELPER") {
	case "hold":
		if dir := os.Getenv("PROCOSTA_TEST_HELPER_DIR"); dir != "" {
			if err := os.Chdir(dir); err != nil {
				_, _ = fmt.Fprintln(os.Stderr, err)
				os.Exit(2)
			}
		}
		time.Sleep(time.Hour)
		os.Exit(0)
	case "echo":
		_, _ = os.Stdout.WriteString("hello")
		os.Exit(0)
	case "readyhold":
		_, _ = os.Stdout.WriteString("ready\n")
		time.Sleep(time.Hour)
		os.Exit(0)
	case "spawnchild":
		exe, err := os.Executable()
		if err != nil {
			_, _ = fmt.Fprintln(os.Stderr, err)
			os.Exit(2)
		}
		child := exec.Command(exe, "-test.run=^$")
		child.Env = helperEnv("hold")
		if err := child.Start(); err != nil {
			_, _ = fmt.Fprintln(os.Stderr, err)
			os.Exit(2)
		}
		_, _ = fmt.Fprintf(os.Stdout, "started %d\n", child.Process.Pid)
		_ = child.Wait()
		os.Exit(0)
	}
	os.Exit(m.Run())
}

func helperExe(t *testing.T) string {
	t.Helper()
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	return exe
}

func helperVars(mode string, extra ...string) []string {
	out := []string{"PROCOSTA_TEST_HELPER=" + mode}
	return append(out, extra...)
}

func helperEnv(mode string, extra ...string) []string {
	env := make([]string, 0, len(os.Environ())+len(extra)+1)
	for _, e := range os.Environ() {
		if strings.HasPrefix(e, "PROCOSTA_TEST_HELPER=") {
			continue
		}
		env = append(env, e)
	}
	return append(env, helperVars(mode, extra...)...)
}

func helperCommand(t *testing.T, mode string) Command {
	t.Helper()
	return Command{
		Path: helperExe(t),
		Args: []string{"-test.run=^$"},
		Env:  helperEnv(mode),
		Size: DefaultSize,
	}
}
