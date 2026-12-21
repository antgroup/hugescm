//go:build windows

// Package conosta exercises the Windows ConPTY backends end-to-end on a real Windows host; cross-compile and run the test binary on Windows.
package conosta

import (
	"bytes"
	"fmt"
	"os"
	"os/exec"
	"strings"
	"syscall"
	"testing"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
)

// kernel32 procs used only by the diagnostics below. Defined locally so this test file is self-contained and doesn't perturb the package's prod procs.
var (
	k32PeekNamedPipe = syscall.NewLazyDLL("kernel32.dll").NewProc("PeekNamedPipe")
)

const stillActive uint32 = 259 // STILL_ACTIVE (STATUS_PENDING); a child that has NOT exited.

// Tests reuse the exported Session surface directly (no separate local copy): both backends — *sidecarSession and *pipelessSession — satisfy conosta.Session.

// childStatus returns the backend's child handle and its exit state (alive means still running).
func childStatus(p Session) (handle windows.Handle, alive bool, exitCode uint32) {
	switch h := p.(type) {
	case *sidecarSession:
		handle = h.console.ConPtyProcess
	case *pipelessSession:
		handle = h.hProcess
	default:
		return 0, false, 0
	}
	if handle == 0 {
		return 0, false, 0
	}
	var code uint32
	_ = windows.GetExitCodeProcess(handle, &code)
	return handle, code == stillActive, code
}

// peekOutput reports buffered output bytes without blocking; 0 means nothing has arrived yet.
func peekOutput(p Session) (int, error) {
	switch h := p.(type) {
	case *sidecarSession:
		var total uint32
		r, _, e := k32PeekNamedPipe.Call(uintptr(h.outR), 0, 0, 0, uintptr(unsafe.Pointer(&total)), 0)
		if r == 0 {
			return -1, e
		}
		return int(total), nil
	case *pipelessSession:
		// No OS pipe: output rides transport.output plus a partial-Read leftover, so >0 only means the child emitted something.
		if n := len(h.readLeftover); n > 0 {
			return n, nil
		}
		return len(h.transport.output), nil
	}
	return -1, fmt.Errorf("unknown backend %T", p)
}

// drainOut reads until idle elapses with no new bytes or maxWait passes; the blocking Read runs in a goroutine.
func drainOut(p Session, idle, maxWait time.Duration) []byte {
	var out bytes.Buffer
	done := make(chan struct{})
	go func() {
		buf := make([]byte, 4096)
		idleT := time.NewTimer(idle)
		defer idleT.Stop()
		for {
			select {
			case <-done:
				return
			case <-idleT.C:
				return
			default:
			}
			n, err := p.Read(buf)
			if n > 0 {
				out.Write(buf[:n])
				if !idleT.Stop() {
					select {
					case <-idleT.C:
					default:
					}
				}
				idleT.Reset(idle)
				continue
			}
			if err != nil {
				return
			}
			time.Sleep(5 * time.Millisecond)
		}
	}()
	t := time.NewTimer(maxWait)
	defer t.Stop()
	select {
	case <-done:
	case <-t.C:
		close(done)
	}
	return out.Bytes()
}

// shellCandidate is a resolved shell path plus its argv tail, mirroring the app's Shell=path + Args=[...] profile.
type shellCandidate struct {
	path string
	args []string
}

// label is the t.Run name + log line for the candidate.
func (c shellCandidate) label() string {
	if len(c.args) == 0 {
		return c.path
	}
	return c.path + " " + strings.Join(c.args, " ")
}

// shellLabels is label() over the slice, for the DIAGNOSE banner.
func shellLabels(cs []shellCandidate) []string {
	out := make([]string, len(cs))
	for i, c := range cs {
		out[i] = c.label()
	}
	return out
}

// shellCandidates returns shells to try, best first. PowerShell emits a prompt banner on spawn (a clean "the child is alive" signal); cmd falls back with /K.
func shellCandidates(t *testing.T) []shellCandidate {
	if s := os.Getenv("WINCONPTY_TEST_SHELL"); s != "" {
		return []shellCandidate{{path: s}}
	}
	var cands []shellCandidate
	for _, name := range []string{"pwsh.exe", "powershell.exe"} {
		if p, err := exec.LookPath(name); err == nil {
			cands = append(cands, shellCandidate{path: p, args: []string{"-NoExit"}})
		}
	}
	if s, ok := os.LookupEnv("ComSpec"); ok && s != "" {
		cands = append(cands, shellCandidate{path: s, args: []string{"/K"}})
	}
	if len(cands) == 0 {
		t.Skip("no pwsh/powershell/cmd.exe found; set WINCONPTY_TEST_SHELL")
	}
	return cands
}

// TestOpenNilOptions pins the pointer contract: Open rejects a nil options pointer instead of panicking.
func TestOpenNilOptions(t *testing.T) {
	if _, err := Open(nil); err == nil {
		t.Fatal("Open(nil) returned no error")
	}
}

func openBackend(t *testing.T, cols, rows uint16, c shellCandidate) Session {
	// A real host always supplies an environment block; shells need SystemRoot and friends to stay up.
	env := os.Environ()
	if os.Getenv("WINCONPTY_BACKEND") == "inprocess" {
		pc, err := Open(&Options{Command: c.path, Args: c.args, Env: env, Cols: cols, Rows: rows, Pipeless: true})
		if err != nil {
			t.Fatalf("Open(inprocess) %q: %v", c.label(), err)
		}
		return pc
	}
	sc, err := Open(&Options{Command: c.path, Args: c.args, Env: env, Cols: cols, Rows: rows})
	if err != nil {
		t.Fatalf("Open(sidecar) %q: %v", c.label(), err)
	}
	return sc
}

// TestDiagnoseLifecycle walks the PTY lifecycle step by step, logging where the chain fails; run it on Windows with -test.run TestDiagnoseLifecycle.
func TestDiagnoseLifecycle(t *testing.T) {
	backend := os.Getenv("WINCONPTY_BACKEND")
	if backend == "" {
		backend = "system"
	}
	t.Logf("=== DIAGNOSE: backend=%s shells=%v env=%d(parent) ===", backend, shellLabels(shellCandidates(t)), len(os.Environ()))

	for _, c := range shellCandidates(t) {
		t.Run(c.label(), func(t *testing.T) {
			pc := openBackend(t, 80, 24, c)
			defer func() { _ = pc.Close() }()

			// CHECKPOINT A: an exit code other than STILL_ACTIVE means the child died during init.
			h, alive, code := childStatus(pc)
			t.Logf("A) after Open: handle=%#x alive=%v exitCode=%d", h, alive, code)
			if !alive {
				t.Errorf("A) child NOT alive after Open (exitCode=%d) — spawn/env issue, "+
					"not a Write problem. This is why every pipe op fails.", code)
			}

			// CHECKPOINT B: any output buffered 200ms after spawn, WITHOUT reading? PeekNamedPipe is non-blocking; >0 proves the child wrote a banner.
			time.Sleep(200 * time.Millisecond)
			n, perr := peekOutput(pc)
			t.Logf("B) peekOutput after 200ms: bytes=%d err=%v", n, perr)

			// CHECKPOINT C: drain the banner for up to 600ms (idle 150ms).
			banner := drainOut(pc, 150*time.Millisecond, 600*time.Millisecond)
			t.Logf("C) banner drained: %d bytes\n%s", len(banner), bytesOrHex(banner))
			if len(banner) == 0 {
				t.Errorf("C) NO banner output — child never emitted anything (alive=%v). "+
					"Subsequent Write will fail 'pipe is being closed'.", alive)
			}

			// CHECKPOINT D: Write "@echo off\r" — does the input pipe accept it?
			wn, werr := pc.Write([]byte("@echo off\r"))
			t.Logf("D) Write(@echo off): n=%d err=%v", wn, werr)

			// CHECKPOINT E: child STILL alive after that Write? (proves Write didn't kill it via a closed pipe race, and the input reached conhost.)
			_, alive2, code2 := childStatus(pc)
			t.Logf("E) after Write: alive=%v exitCode=%d", alive2, code2)
			if sc, ok := pc.(*sidecarSession); ok {
				var cc uint32
				aliveConhost := windows.GetExitCodeProcess(sc.console.ConPtyProcess, &cc) == nil && cc == stillActive
				t.Logf("E) conhost alive=%v exitCode=%d", aliveConhost, cc)
			}

			// CHECKPOINT F: Write echo + read result.
			if wn > 0 && werr == nil {
				_ = drainOut(pc, 150*time.Millisecond, 400*time.Millisecond) // discard post-@echo-off prompt
				_, _ = pc.Write([]byte("echo basco-diag-marker\r"))
				out := drainOut(pc, 150*time.Millisecond, 800*time.Millisecond)
				t.Logf("F) after echo: output %d bytes\n%s", len(out), bytesOrHex(out))
				if bytes.Contains(out, []byte("basco-diag-marker")) {
					t.Logf("F) ✓ echo round-trip SUCCEEDED")
				} else {
					t.Errorf("F) echo marker NOT in output (Write→shell→Read broken)")
				}
			} else {
				t.Errorf("D/F) skipped echo — Write already failed, pipe closed")
			}

			// CHECKPOINT G: Resize, is it accepted? (errno 0 here = HPCON already 0 = dead)
			rerr := pc.Resize(120, 30)
			t.Logf("G) Resize(120,30): err=%v", rerr)
			if rerr != nil {
				t.Errorf("G) Resize failed: %v (if 'operation completed successfully' = errno 0, HPCON already torn down)", rerr)
			}

			// CHECKPOINT H: `exit` fires Done within 3s?
			if _, werr2 := pc.Write([]byte("exit\r")); werr2 != nil {
				t.Logf("H) Write(exit) err=%v (pipe may already be dead)", werr2)
			}
			select {
			case <-pc.Done():
				t.Logf("H) ✓ Done fired after `exit`")
			case <-time.After(3 * time.Second):
				t.Errorf("H) Done did NOT fire within 3s of `exit` (process still alive or already dead-but-unwaited)")
			}

			// If we got ANY of A/C/F green, this shell works — report and stop trying.
			if alive && len(banner) > 0 {
				t.Logf("=== shell %q: SPAWN+BANNER OK, lifecycle viable ===", c.label())
				return
			}
		})
	}
}

// bytesOrHex renders output for logging: printable as text, else a hex-ish truncate so we see what the shell actually emitted without flooding the log.
func bytesOrHex(b []byte) []byte {
	if len(b) == 0 {
		return []byte("(empty)")
	}
	const limit = 400
	out := b
	if len(out) > limit {
		out = out[:limit]
	}
	// keep as-is; test logs accept raw bytes. Caller wraps in %s.
	return fmt.Appendf(out, " …(%d total)", len(b))
}

// TestCloseIdempotent guards teardown's closeOnce: double-Close must not panic or double-free (pty manager Close + ws disconnect both call Remove).
func TestCloseIdempotent(t *testing.T) {
	pc := openBackend(t, 80, 24, shellCandidates(t)[0]) // argv tail comes from the candidate
	if err := pc.Close(); err != nil {
		t.Fatalf("first Close: %v", err)
	}
	if err := pc.Close(); err != nil {
		t.Fatalf("second Close: %v", err)
	}
}

// TestSpawnNoArgs reproduces the app's spawn shape (bare shell path, nil args) to isolate an args=[] failure from the live app.
func TestSpawnNoArgs(t *testing.T) {
	// Default: the first shellCandidate's PATH (full path), but with args=nil (drop the -NoExit / /K that the lifecycle test adds).
	c := shellCandidates(t)[0]
	c.args = nil
	t.Logf("spawning bare: path=%q env=nil args=nil", c.path)

	if os.Getenv("WINCONPTY_BACKEND") == "inprocess" {
		pc, err := Open(&Options{Command: c.path, Cols: 80, Rows: 24, Pipeless: true}) // ← args explicitly nil
		if err != nil {
			t.Fatalf("Open(inprocess) no-args: %v (ERROR_INVALID_PARAMETER=87 = CreateProcess rejected the cmdline/attr combo)", err)
		}
		t.Logf("Open(inprocess) no-args: OK, dumping banner")
		banner := drainOut(pc, 200*time.Millisecond, 1500*time.Millisecond)
		t.Logf("banner: %d bytes\n%s", len(banner), bytesOrHex(banner))
		_ = pc.Close()
		return
	}
	sc, err := Open(&Options{Command: c.path, Cols: 80, Rows: 24}) // ← args explicitly nil (app shape)
	if err != nil {
		t.Fatalf("Open(sidecar) no-args: %v (ERROR_INVALID_PARAMETER=87 = CreateProcess rejected the cmdline/attr combo — reproduces the app)", err)
	}
	t.Logf("Open(sidecar) no-args: OK, dumping banner")
	defer func() { _ = sc.Close() }()
	banner := drainOut(sc, 200*time.Millisecond, 1500*time.Millisecond)
	t.Logf("banner: %d bytes\n%s", len(banner), bytesOrHex(banner))
	if len(banner) == 0 {
		t.Errorf("no banner — shell didn't emit (but spawn returned nil err, so CreateProcess accepted it)")
	} else {
		t.Logf("no-args spawn + banner OK — the app's ERROR_INVALID_PARAMETER is NOT reproducible here, so it's something about the live app's call (env/cwd/frontend), not args=[]")
	}
}

// TestBackendSmoke checks that the sidecar backend can at least spawn through Open.
func TestBackendSmoke(t *testing.T) {
	c := shellCandidates(t)[0]
	if os.Getenv("WINCONPTY_BACKEND") == "inprocess" {
		pc, err := Open(&Options{Command: c.path, Args: c.args, Cols: 80, Rows: 24, Pipeless: true})
		if err != nil {
			t.Fatalf("Open(inprocess) %q: %v (ConDrv/attr/CreateProcessW failed)", c.label(), err)
		}
		_ = pc.Close()
		return
	}
	sc, err := Open(&Options{Command: c.path, Args: c.args, Cols: 80, Rows: 24})
	if err != nil {
		t.Fatalf("Open(sidecar) %q: %v (ConDrv-server/conhost-spawn/attr/CreateProcessW failed)", c.label(), err)
	}
	_ = sc.Close()
}
