//go:build unix

package procosta

import (
	"bytes"
	"errors"
	"io"
	"os"
	"os/signal"
	"strconv"
	"syscall"
	"testing"
	"time"
)

// commandStart starts `sh -c body` with sensible hand-rolled defaults for the
// smoke tests.
func commandStart(body string) Command {
	return Command{
		Path: "/bin/sh",
		Args: []string{"sh", "-c", body},
		Size: DefaultSize,
	}
}

func readAll(t *testing.T, term *Terminal) string {
	t.Helper()
	var buf bytes.Buffer
	tmp := make([]byte, 1024)
	for {
		n, err := term.Read(tmp)
		buf.Write(tmp[:n])
		if errors.Is(err, io.EOF) {
			return buf.String()
		}
		if err != nil {
			t.Fatalf("read: %v (buffer %q)", err, buf.String())
		}
	}
}

func readSome(t *testing.T, term *Terminal, timeout time.Duration) []byte {
	t.Helper()
	ch := make(chan string, 1)
	go func() {
		var buf bytes.Buffer
		tmp := make([]byte, 2048)
		for {
			n, err := term.Read(tmp)
			buf.Write(tmp[:n])
			if err != nil || n > 0 {
				ch <- buf.String()
				return
			}
		}
	}()
	select {
	case s := <-ch:
		return []byte(s)
	case <-time.After(timeout):
		t.Fatal("read timed out")
		return nil
	}
}

func TestStartEcho(t *testing.T) {
	term, err := Start(helperCommand(t, "echo"))
	if err != nil {
		t.Fatal(err)
	}
	defer term.Close()
	if out := readAll(t, term); out != "hello" {
		t.Errorf("output = %q, want %q", out, "hello")
	}
	status, err := term.Wait()
	if err != nil {
		t.Errorf("Wait error: %v", err)
	}
	if status.Code != 0 || status.Signal != 0 {
		t.Errorf("status = %+v, want exit code 0", status)
	}
}

func TestStartExitStatus(t *testing.T) {
	term, err := Start(commandStart("exit 42"))
	if err != nil {
		t.Fatal(err)
	}
	defer term.Close()
	readAll(t, term)
	status, err := term.Wait()
	if err != nil || status.Code != 42 {
		t.Errorf("Wait = (%+v, %v), want exit code 42", status, err)
	}
}

func TestStartWrite(t *testing.T) {
	term, err := Start(commandStart("cat"))
	if err != nil {
		t.Fatal(err)
	}
	defer term.Close()
	if _, err := term.Write([]byte("ping\n")); err != nil {
		t.Fatalf("write: %v", err)
	}
	b := readSome(t, term, 5*time.Second)
	if !bytes.Contains(b, []byte("ping")) {
		t.Errorf("read back = %q, want it to contain ping", b)
	}
}

func TestStartResizeAndSize(t *testing.T) {
	term, err := Start(helperCommand(t, "hold"))
	if err != nil {
		t.Fatal(err)
	}
	defer term.Close()
	sizes := []Size{
		{Cols: 100, Rows: 30, XPixel: 400, YPixel: 800},
		{Cols: 80, Rows: 24, XPixel: 320, YPixel: 640},
	}
	for _, i := range sizes {
		if err := term.Resize(i); err != nil {
			t.Fatalf("resize %+v: %v", i, err)
		}
		got, err := term.Size()
		if err != nil {
			t.Fatalf("size: %v", err)
		}
		if got != i {
			t.Errorf("size = %+v, want %+v", got, i)
		}
	}
	if err := term.Resize(Size{Cols: 0, Rows: 0}); err == nil {
		t.Errorf("resizing to 0x0 passed validation")
	}
}

func TestStartReadDeadline(t *testing.T) {
	term, err := Start(helperCommand(t, "hold"))
	if err != nil {
		t.Fatal(err)
	}
	defer term.Close()
	if err := term.SetReadDeadline(time.Now().Add(100 * time.Millisecond)); err != nil {
		t.Fatalf("set deadline: %v", err)
	}
	start := time.Now()
	b := make([]byte, 16)
	_, err = term.Read(b)
	if !isDeadlineErr(err) {
		t.Errorf("read error = %v, want a deadline error", err)
	}
	if d := time.Since(start); d > 2*time.Second {
		t.Errorf("deadline interrupted the read after %v", d)
	}
	if err := term.SetReadDeadline(time.Time{}); err != nil {
		t.Fatalf("unset deadline: %v", err)
	}
}

func isDeadlineErr(err error) bool {
	return errors.Is(err, os.ErrDeadlineExceeded) || errors.Is(err, syscall.ETIMEDOUT)
}

func TestStartReadAvailable(t *testing.T) {
	term, err := Start(commandStart("cat"))
	if err != nil {
		t.Fatal(err)
	}
	defer term.Close()

	n, err := term.ReadAvailable(make([]byte, 64))
	if err != nil {
		t.Fatalf("ReadAvailable on an empty terminal: %v", err)
	}
	if n != 0 {
		t.Fatalf("ReadAvailable returned %d non-empty bytes", n)
	}
	if _, err := term.Write([]byte("abc")); err != nil {
		t.Fatal(err)
	}

	deadline := time.Now().Add(time.Second)
	var b []byte
	for time.Now().Before(deadline) {
		tmp := make([]byte, 64)
		n, err = term.ReadAvailable(tmp)
		if err != nil {
			t.Fatalf("ReadAvailable: %v", err)
		}
		b = append(b, tmp[:n]...)
		if len(b) > 0 {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	if !bytes.HasPrefix(b, []byte("abc")) {
		t.Errorf("ReadAvailable = %q, want it to start with abc", b)
	}
	if err := term.SetWriteDeadline(time.Now().Add(time.Second)); err != nil {
		t.Errorf("SetWriteDeadline: %v", err)
	}
}

func TestStartCloseKillsChildren(t *testing.T) {
	term, err := Start(helperCommand(t, "spawnchild"))
	if err != nil {
		t.Fatal(err)
	}
	// Read the first line, which holds the pid of the background sleep.
	b := readSome(t, term, 5*time.Second)
	for line := range bytes.SplitSeq(b, []byte("\n")) {
		f := bytes.TrimSpace(line)
		n, ok := bytes.CutPrefix(f, []byte("started "))
		if !ok {
			continue
		}
		pid, err := strconv.Atoi(string(n))
		if err != nil {
			t.Fatalf("bad pid %q: %v", n, err)
		}
		if err := term.Close(); err != nil {
			t.Fatalf("close: %v", err)
		}
		if status, err := term.Wait(); err != nil || status.Code == 0 {
			t.Errorf("Wait = (%+v, %v), want a killed status", status, err)
		}
		if _, err := os.Stat("/proc/" + strconv.Itoa(pid)); os.IsNotExist(err) {
			return // the background child died with the session
		}
		t.Fatal("the background child is still alive after Close")
	}
	t.Fatalf("no pid found in output %q", b)
}

// setsidPath finds the setsid binary; the escape test needs it to make a
// process leave the session on purpose.
func setsidPath(t *testing.T) string {
	t.Helper()
	for _, p := range []string{"/usr/bin/setsid", "/bin/setsid", "/sbin/setsid"} {
		if _, err := os.Stat(p); err == nil {
			return p
		}
	}
	t.Skip("no setsid binary")
	return ""
}

// TestStartCloseKillsSetsID covers the ppid-pass kill: a setsid escapee is
// invisible to the session scan and dies with Close only through the
// descendant pass. setsid needs --wait so its wrapper keeps running in the
// session while the escapee holds the wrapper as its parent.
func TestStartCloseKillsSetsID(t *testing.T) {
	setsid := setsidPath(t)
	term, err := Start(commandStart(setsid + " --wait sleep 41 & wait"))
	if err != nil {
		t.Fatal(err)
	}

	waitFor := func(fn func() bool, d time.Duration) bool {
		deadline := time.Now().Add(d)
		for time.Now().Before(deadline) {
			if fn() {
				return true
			}
			time.Sleep(50 * time.Millisecond)
		}
		return false
	}
	// escapedUp reports whether some process still runs `sleep 41`, the
	// marker of the setsid escapee.
	escapedUp := func() bool {
		dir, err := os.Open("/proc")
		if err != nil {
			return false
		}
		names, _ := dir.Readdirnames(-1)
		dir.Close()
		for _, name := range names {
			b, err := os.ReadFile("/proc/" + name + "/cmdline")
			if err == nil && bytes.Contains(b, []byte("sleep 41")) {
				return true
			}
		}
		return false
	}
	if !waitFor(escapedUp, 5*time.Second) {
		t.Fatal("the escapee never started")
	}
	if err := term.Close(); err != nil {
		t.Fatalf("close: %v", err)
	}
	if waitFor(escapedUp, 300*time.Millisecond) {
		t.Fatal("the setsid escapee survived Close")
	}
}

// TestStartCloseGraceful is the observable contract of the hup mode: the
// program ends because of the hangup (SIGHUP), not because the forced pass
// reached it (SIGKILL). The child prints a marker first so the master is only
// closed after it has attached the terminal; closing earlier sends no hangup.
// A handler installed here makes exec reset an inherited SIG_IGN (nohup) to default.
func TestStartCloseGraceful(t *testing.T) {
	hupGuard := make(chan os.Signal, 1)
	signal.Notify(hupGuard, syscall.SIGHUP)
	term, err := Start(helperCommand(t, "readyhold"), WithCloseHup(time.Second))
	signal.Stop(hupGuard)
	if err != nil {
		t.Fatal(err)
	}
	if err := term.SetReadDeadline(time.Now().Add(10 * time.Second)); err != nil {
		t.Fatalf("set deadline: %v", err)
	}
	var got []byte
	buf := make([]byte, 64)
	for !bytes.Contains(got, []byte("ready")) {
		n, rerr := term.Read(buf)
		got = append(got, buf[:n]...)
		if rerr != nil {
			t.Fatalf("waiting for the child: %v (got %q)", rerr, got)
		}
	}
	if err := term.SetReadDeadline(time.Time{}); err != nil {
		t.Fatalf("unset deadline: %v", err)
	}
	done := make(chan bool, 1)
	go func() {
		if err := term.Close(); err != nil {
			t.Errorf("close: %v", err)
		}
		done <- true
	}()
	select {
	case <-done:
	case <-time.After(15 * time.Second):
		t.Fatal("graceful close did not finish in time")
	}
	status, err := term.Wait()
	if err != nil {
		t.Fatalf("Wait: %v", err)
	}
	if status.Signal != syscall.SIGHUP {
		t.Errorf("status = %+v, want SIGHUP (the hangup decided)", status)
	}
}

// TestStartCloseGracefulKillsStubborn: a program that ignores hangup still
// dies at the window expiry, through the forced pass. python3 sets
// SIG_IGN for SIGHUP explicitly (dash's trap timing is not dependable).
func TestStartCloseGracefulKillsStubborn(t *testing.T) {
	if _, err := os.Stat("/usr/local/python3/bin/python3"); err != nil {
		t.Skip("no python3 binary")
	}
	term, err := Start(Command{
		Path: "/usr/local/python3/bin/python3",
		Args: []string{"python3", "-c", "import signal, time\nsignal.signal(signal.SIGHUP, signal.SIG_IGN)\nwhile True:\n    time.sleep(0.2)"},
		Size: DefaultSize,
	}, WithCloseHup(300*time.Millisecond))
	if err != nil {
		t.Fatal(err)
	}
	// Let the program install its SIG_IGN before the hangup lands; a Close
	// racing interpreter startup would hit a default-HUP instead.
	time.Sleep(300 * time.Millisecond)
	done := make(chan bool, 1)
	go func() {
		if err := term.Close(); err != nil {
			t.Errorf("close: %v", err)
		}
		done <- true
	}()
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("graceful close did not finish in time")
	}
	status, _ := term.Wait()
	if status.Signal != syscall.SIGKILL {
		t.Errorf("status = %+v, want SIGKILL after the window", status)
	}
}

// TestStartProcessEventsUnix: Unix has no event mechanism; Methods et al
// poll instead, so the channel is nil there.
func TestStartProcessEventsUnix(t *testing.T) {
	term, err := Start(helperCommand(t, "hold"))
	if err != nil {
		t.Fatal(err)
	}
	defer term.Close()
	if term.ProcessEvents() != nil {
		t.Errorf("ProcessEvents should be nil on Unix")
	}
}

func TestStartCloseEOF(t *testing.T) {
	term, err := Start(commandStart("echo bye"))
	if err != nil {
		t.Fatal(err)
	}
	defer term.Close()
	if _, err := term.Write([]byte("ignored")); err != nil {
		t.Fatalf("write: %v", err)
	}
	readAll(t, term) // up to io.EOF
	if _, err := term.Read(make([]byte, 8)); !errors.Is(err, io.EOF) {
		t.Errorf("read after EOF = %v, want io.EOF", err)
	}
	if err := term.Close(); err != nil {
		t.Errorf("close: %v", err)
	}
}
