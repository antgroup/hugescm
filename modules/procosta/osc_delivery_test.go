package procosta

// osc_delivery_test.go — end-to-end pty INPUT delivery check for the "OSC 11
// reply arrives late" report. A child writes the query, then reads stdin with a
// deadline; the master writes the reply IMMEDIATELY (like the responder's
// sendInput does). If this passes on Linux, the host->pty-input->child hop is
// instant — the late-echo symptom lives above that hop (WS/event-loop) or in
// the reader tool (stdin not in raw mode: a newline-less reply sits in the
// canonical line buffer until the next line, echoed/read late — matches the
// report exactly).
import (
	"bytes"
	"context"
	"fmt"
	"strings"
	"testing"
	"time"
)

func TestOscReplyDeliveryLatency(t *testing.T) {
	if testing.Short() {
		t.Skip("short")
	}
	ctx := context.Background()
	// The child writes the query to stdout, then reads stdin for ~300ms in raw
	// mode and prints exactly what arrived (escaped).
	script := `import sys, termios, tty, select, time
q = b"\x1b]11;?\x07"
sys.stdout.buffer.write(q); sys.stdout.buffer.flush()
fd = sys.stdin.fileno()
old = termios.tcgetattr(fd)
tty.setraw(fd)
try:
    end = time.time() + 0.3
    got = b""
    while time.time() < end:
        r, _, _ = select.select([fd], [], [], 0.05)
        if r:
            got += __import__("os").read(fd, 1024)
    print("GOT=" + repr(got), flush=True)
finally:
    termios.tcsetattr(fd, termios.TCSADRAIN, old)
`
	m := &Manager{sessions: map[string]SessionPort{}}
	sess, err := m.Start(ctx, "python3", "", []string{"-c", script}, []string{}, 80, 24)
	if err != nil {
		t.Fatalf("start: %v", err)
	}
	defer func() { _ = sess.Close() }()

	// Read the query from the output, then reply like the responder does —
	// measure the time from query-seen to reply-written.
	deadline := time.Now().Add(3 * time.Second)
	buf := make([]byte, 4096)
	var acc bytes.Buffer
	var writeLag time.Duration
	for time.Now().Before(deadline) {
		n, err := sess.Read(buf)
		if n > 0 {
			acc.Write(buf[:n])
			if bytes.Contains(acc.Bytes(), []byte("\x1b]11;?")) {
				t0 := time.Now()
				if _, werr := sess.Write([]byte("\x1b]11;rgb:fa/fa/fa\x07")); werr != nil {
					t.Fatalf("write reply: %v", werr)
				}
				writeLag = time.Since(t0)
				break
			}
		}
		if err != nil {
			break
		}
	}
	if writeLag == 0 {
		t.Fatal("never saw the query from the child")
	}

	// The child must report the reply fast (it polls for 300ms).
	deadline = time.Now().Add(2 * time.Second)
	var got string
	for time.Now().Before(deadline) {
		n, err := sess.Read(buf)
		if n > 0 {
			acc.Write(buf[:n])
			if i := strings.Index(acc.String(), "GOT="); i >= 0 {
				got = acc.String()[i:]
				break
			}
		}
		if err != nil {
			break
		}
	}
	t.Logf("reply write took %v", writeLag)
	if !strings.Contains(got, "GOT=") {
		t.Fatalf("child never reported: %q", got)
	}
	if !strings.Contains(strings.ReplaceAll(got, "\\\\x1b", "\\x1b"), "\\x1b]11;rgb:fa/fa/fa") {
		t.Fatalf("reply bytes mangled on the way back: %q", got)
	}
	fmt.Println("child reported:", strings.TrimSpace(got))
}

// TestOscChunkedPayloadFidelity — the "chunking corrupts nothing" proof for the browser
// sendInput splitter: a 10MB deterministic payload with CJK/emoji runs seeded at/near the
// 256KiB chunk edges (multibyte sequences straddle boundaries) is written to the master in
// 256KiB chunks, mirroring sendInput; the child sets raw stdin and echoes every byte read,
// asserted BYTE-FOR-BYTE. Protocol invariant: WS message boundaries never enter the pty byte
// stream. Orchestration: ONE reader goroutine consumes the no-newline READY sentinel then the
// echo (a second blocking read would deadlock); main waits for READY, streams, waits for echo.
func TestOscChunkedPayloadFidelity(t *testing.T) {
	if testing.Short() {
		t.Skip("short")
	}
	total := 10 << 20
	payload := make([]byte, total)
	fa := uint32(12345)
	next := func() uint32 { fa = fa*1664525 + 1013904223; return fa >> 8 }
	for i := range total {
		payload[i] = byte(next())
	}
	// seed multi-byte UTF-8 runs at/near chunk edges (CJK 3B + emoji 4B)
	emoji := []byte{0xF0, 0x9F, 0x98, 0x80}
	for _, off := range []int{255, 65281, 131071, 131073, 262142, 262145, 393215, 524285, 786430, 1048573} {
		if off+13 < total {
			copy(payload[off:], "你")
			copy(payload[off+3:], emoji)
			copy(payload[off+7:], emoji)
			copy(payload[off+11:], "你")
		}
	}

	ctx := context.Background()
	script := `import sys, termios, tty, os
fd = sys.stdin.fileno()
old = termios.tcgetattr(fd)
tty.setraw(fd)
sys.stdout.write("READY")
sys.stdout.flush()
try:
    want = int(sys.argv[1])
    seen = 0
    while seen < want:
        b = os.read(fd, 1 << 20)
        if not b:
            break
        sys.stdout.buffer.write(b)
        sys.stdout.buffer.flush()
        seen += len(b)
finally:
    termios.tcsetattr(fd, termios.TCSADRAIN, old)
`
	m := &Manager{sessions: map[string]SessionPort{}}
	sess, err := m.Start(ctx, "python3", "", []string{"-c", script, fmt.Sprint(total)}, []string{}, 80, 24)
	if err != nil {
		t.Fatalf("start: %v", err)
	}
	defer func() { _ = sess.Close() }()

	ready := make(chan error, 1)
	done := make(chan error, 1)
	echoed := make([]byte, 0, total)
	go func() {
		const wantSentinel = "READY"
		eb := make([]byte, 64<<10)
		state := 0
		for {
			n, err := sess.Read(eb)
			if err != nil {
				if state == len(wantSentinel) && len(echoed) >= total {
					done <- nil
				} else {
					done <- err
				}
				return
			}
			for i := range n {
				b := eb[i]
				if state < len(wantSentinel) {
					if b != wantSentinel[state] {
						ready <- fmt.Errorf("sentinel mismatch at state %d: got %#02x want %#02x", state, b, wantSentinel[state])
						return
					}
					state++
					if state == len(wantSentinel) {
						ready <- nil
					}
					continue
				}
				echoed = append(echoed, b)
				if len(echoed) >= total {
					done <- nil
					return
				}
			}
		}
	}()

	select {
	case err := <-ready:
		if err != nil {
			t.Fatalf("sentinel: %v", err)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("no READY from child within 10s")
	}

	const chunk = 256 << 10
	start := time.Now()
	for off := 0; off < total; off += chunk {
		end := min(off+chunk, total)
		if _, err := sess.Write(payload[off:end]); err != nil {
			t.Fatalf("write chunk at %d: %v", off, err)
		}
	}

	select {
	case err := <-done:
		if err != nil {
			t.Fatalf("echo failed at %d bytes: %v", len(echoed), err)
		}
	case <-time.After(60 * time.Second):
		t.Fatalf("timeout: echo at %d of %d bytes", len(echoed), total)
	}
	if len(echoed) < total {
		t.Fatalf("short echo: got %d of %d", len(echoed), total)
	}
	if !bytes.Equal(echoed[:total], payload) {
		for i := range payload {
			if echoed[i] != payload[i] {
				t.Fatalf("payload corrupted at byte %d: want %#02x got %#02x", i, payload[i], echoed[i])
			}
		}
	}
	t.Logf("10MB round-trip byte-exact in %v", time.Since(start))
}
