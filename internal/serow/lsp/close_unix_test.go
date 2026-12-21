//go:build !windows

package lsp

// close_unix_test.go pins the window close budget: a server's grandchild
// can inherit its stdout pipe and hold it after the server is killed, so
// Close must not wait for the reader loop to notice.

import (
	"bufio"
	"os/exec"
	"syscall"
	"testing"
	"time"
)

func TestClientCloseDoesNotBlockOnAGrandchildPipe(t *testing.T) {
	// sh exits on kill, but the backgrounded sleep inherits the stdout
	// pipe and keeps it open; the reader loop therefore cannot finish.
	cmd := exec.Command("sh", "-c", "sleep 30 & wait")
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	stdin, err := cmd.StdinPipe()
	if err != nil {
		t.Fatal(err)
	}
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	pid := cmd.Process.Pid
	t.Cleanup(func() { _ = syscall.Kill(-pid, syscall.SIGKILL) })

	c := &client{
		cmd: cmd, w: stdin, r: bufio.NewReader(stdout),
		pending: map[string]chan response{}, docs: map[string]docState{},
		done: make(chan struct{}),
	}
	go c.readLoop()

	start := time.Now()
	c.Close()
	if d := time.Since(start); d > 500*time.Millisecond {
		t.Fatalf("Close blocked for %v on a grandchild-held pipe", d)
	}
}
