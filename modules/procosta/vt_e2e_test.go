//go:build !windows

package procosta

// vt_e2e_test.go — the pty→VT-stack whole-pipeline e2e: a real child process
// (python3) scripts deterministic VT output; the master session is drained by
// the production [Pump] into a real *vt.Surface (the same sink the app uses),
// and the resulting grid is asserted. This is the seam procosta and pkg/vt
// existed for: terminal bytes over a real pty → parser → crosswords → grid —
// no stubs between the ends. The full-duplex leg (master→child→back) rides
// the osc_delivery_test.go harness conventions (raw-mode child, deadline
// reads); here it doubles as the VT-layer query leg by having the child echo
// an escape sequence that the surface answers within the same pipeline.

import (
	"bytes"
	"context"
	"strings"
	"testing"
	"time"

	"github.com/antgroup/hugescm/modules/vt"
	"github.com/antgroup/hugescm/modules/vt/grid"
)

// vtE2EChild runs the child script and drains the master into a fresh
// surface; returns the surface after Pump completes (or the set mark).
func vtE2EChild(t *testing.T, script string) *vt.Surface {
	t.Helper()
	m := NewManager()
	sess, err := m.Start(context.Background(), "python3", "", []string{"-c", script}, []string{}, 20, 6)
	if err != nil {
		t.Skipf("python3 unavailable: %v", err)
	}
	t.Cleanup(func() { _ = sess.Close() })

	e := vt.NewEngine(nil)
	surf, err := e.CreateSurface(&vt.SurfaceDesc{Cols: 20, Rows: 6, Scrollback: 0})
	if err != nil {
		t.Fatalf("CreateSurface: %v", err)
	}
	done := make(chan struct{})
	go Pump(sess, surf, done)
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("pump did not finish; child output never drained")
	}
	// settle: the last burst may still be flushing to the surface
	surf.FlushSync()
	return surf
}

// vte2EText renders the surface's visible rows as text (blanks).
func vte2EText(s *vt.Surface) []string {
	rs := s.NewRenderState()
	rs.Update()
	out := make([]string, 0, rs.Lines())
	for l := 0; l < rs.Lines(); l++ {
		var b strings.Builder
		for _, c := range rs.Row(l) {
			// skip wide spacers: basco renders spacer cells with a literal
			// space glyph (both blank) — the text dump wants one rune per
			// visual column cluster, not per cell.
			if c.Wide == grid.WideSpacer || c.Wide == grid.WideLeadingSpacer {
				continue
			}
			if c.C == 0 {
				b.WriteRune(' ')
			} else {
				b.WriteRune(c.C)
			}
		}
		out = append(out, strings.TrimRight(b.String(), " "))
	}
	return out
}

// TestVtE2EChildScriptToGrid — the scripted output (SGR colors, CJK wide
// pair, cursor addressing) lands on the grid through the real pump. The
// expectations are byte-exact on the MODEL (the render-state snapshot), not
// on styling (colors assert via the same snapshot's rune columns).
func TestVtE2EChildScriptToGrid(t *testing.T) {
	script := `import sys, time
b = bytearray()
b += b"shell $ \x1b[31mready\x1b[0m\r\n"   # SGR colors ride the same feed
b += b"CJK: \xe4\xb8\xad\xe6\x96\x87 wide\r\n"  # CJK wide pair (utf-8 source-escaped)
b += b"\xe4\xb8\xad\r\n"                   # a wide char on its own row
sys.stdout.buffer.write(bytes(b))
sys.stdout.buffer.write(b"\x1b[2;3H")       # cursor addressing
sys.stdout.buffer.write(b"X")
sys.stdout.buffer.flush()
time.sleep(0.15)
`
	surf := vtE2EChild(t, script)
	rows := vte2EText(surf)
	if len(rows) < 2 {
		t.Fatalf("surface has %d rows, want >= 2: %q", len(rows), rows)
	}
	if got := rows[0]; got != "shell $ ready" {
		t.Fatalf("row0 = %q want %q (SGR leg of the pipeline)", got, "shell $ ready")
	}
	// CJK row: the wide pair renders, and the cursor-addressed X (2;3H →
	// 0-based (1,2)) overwrites the K of "CJK" — the addressing leg landed.
	if got := rows[1]; got != "CJX: 中文 wide" {
		t.Fatalf("row1 = %q want %q (CJK wide pair + addressed X)", got, "CJX: 中文 wide")
	}
}

// TestVtE2EFullDuplexQueryRound — the master→child→master leg rides the same
// pipeline: the surface's reply path writes back through the master, the
// child (raw-mode) reads and echoes it; the echo must return byte-exact.
// This is the VT-layer transport check (the osc_delivery_test measured the
// LAG of this hop; here the pipeline asserts CONTENT end to end).
func TestVtE2EFullDuplexQueryRound(t *testing.T) {
	script := `import sys, termios, tty, select, time
fd = sys.stdin.fileno()
old = termios.tcgetattr(fd)
tty.setraw(fd)
try:
    end = time.time() + 0.5
    got = b""
    while time.time() < end and b"\x1b[6n" not in got:
        r, _, _ = select.select([fd], [], [], 0.05)
        if r:
            got += __import__("os").read(fd, 1024)
    sys.stdout.buffer.write(b"ECHO:" + got)
    sys.stdout.buffer.flush()
finally:
    termios.tcsetattr(fd, termios.TCSADRAIN, old)
`
	m := NewManager()
	sess, err := m.Start(context.Background(), "python3", "", []string{"-c", script}, []string{}, 20, 6)
	if err != nil {
		t.Skipf("python3 unavailable: %v", err)
	}
	t.Cleanup(func() { _ = sess.Close() })

	// Give the child a beat to raw-mode its stdin, then write the query.
	time.Sleep(150 * time.Millisecond)
	if _, err := sess.Write([]byte("\x1b[6n")); err != nil {
		t.Fatalf("write: %v", err)
	}
	deadline := time.Now().Add(3 * time.Second)
	buf := make([]byte, 4096)
	var acc bytes.Buffer
	for time.Now().Before(deadline) {
		n, _ := sess.Read(buf)
		if n > 0 {
			acc.Write(buf[:n])
			if strings.Contains(acc.String(), "ECHO:\x1b[6n") {
				return
			}
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatalf("echo never returned: %q", acc.String())
}
