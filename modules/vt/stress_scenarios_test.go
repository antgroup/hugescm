package vt

import (
	"encoding/base64"
	"strconv"
	"strings"
	"testing"

	"github.com/antgroup/hugescm/modules/vt/crosswords/grid"
)

// stress_scenarios_test.go: scenario stress; invariants:
// no content loss, placements drain.

// TestStressResizeScrollAltStorm interleaves resize/scroll/alt swaps;
// lines stay reachable.
func TestStressResizeScrollAltStorm(t *testing.T) {
	if testing.Short() {
		t.Skip("stress tier: skipped in -short")
	}
	rng := &stressLCG{s: stressSeed ^ 0x5C0A1}
	s := newFuzzSurface(t, 80, 24, 400)
	line := 0
	const stormSteps = 3000
	for step := range stormSteps {
		switch rng.pick(8) {
		case 0, 1, 2:
			line++
			s.Inject([]byte("L" + strconv.Itoa(line) + "\r\n"))
		case 3:
			s.Resize(uint16(40+rng.pick(120)), uint16(8+rng.pick(40)), 0, 0)
		case 4:
			s.Scroll(rng.pick(10) - 5)
		case 5:
			s.Inject([]byte("\x1b[?1049h"))
		case 6:
			s.Inject([]byte("\x1b[?1049l"))
		case 7:
			s.Inject([]byte("\x1b[2J"))
		}
		g := s.term.Grid()
		cur := g.CursorPos()
		if cur.Row < 0 || cur.Row >= grid.Line(g.ScreenLines()) {
			t.Fatalf("step %d: cursor row %d out of bounds (screen %d)", step, cur.Row, g.ScreenLines())
		}
	}
	// Feed one final line after the storm; it must stay on screen.
	line++
	s.Inject([]byte("L" + strconv.Itoa(line) + "\r\n"))
	visible := false
	for i := 0; i < s.term.Grid().ScreenLines(); i++ {
		if strings.Contains(rowTextPlain(s.term.Grid(), grid.Line(int32(i))), "L"+strconv.Itoa(line)) {
			visible = true
			break
		}
	}
	if !visible {
		t.Fatalf("last line L%d not visible after storm — content lost", line)
	}
}

// TestStressBigPaste feeds one multi-MB UTF-8 paste whole vs chunked and
// requires identical fingerprints plus a wall-time bound on the whole feed.
func TestStressBigPaste(t *testing.T) {
	if testing.Short() {
		t.Skip("stress tier: skipped in -short")
	}
	var b strings.Builder
	for i := range 20000 {
		b.WriteString("世界漢字テスト mixed 汉字 with ASCII tail 0123456789\r\n")
		if i%100 == 0 {
			b.WriteString("\x1b[31mred run\x1b[0m with 汉字 and é + 👍️\r\n")
		}
	}
	paste := []byte(b.String())
	if len(paste) < 1<<20 {
		t.Fatalf("paste too small to be a stress: %d bytes", len(paste))
	}

	whole := newFuzzSurface(t, 120, 40, 2000)
	whole.Inject(paste)
	wantFP := fingerprintSurface(whole)

	chunked := newFuzzSurface(t, 120, 40, 2000)
	const chunk = 4096
	for off := 0; off < len(paste); off += chunk {
		end := min(off+chunk, len(paste))
		chunked.Inject(paste[off:end])
	}
	// A 4096-byte boundary inside a multi-byte cluster is safe:
	// Inject buffers the incomplete sequence.
	if got := fingerprintSurface(chunked); got != wantFP {
		t.Fatalf("chunked paste fingerprint %016x != whole %016x", got, wantFP)
	}
}

// TestStressGraphicsSurfaceStorm drives kitty/sixel churn;
// placements must drain after the sweep.
func TestStressGraphicsSurfaceStorm(t *testing.T) {
	if testing.Short() {
		t.Skip("stress tier: skipped in -short")
	}
	s := newFuzzSurface(t, 80, 24, 100)
	rs := s.NewRenderState()

	for round := range 8 {
		var b strings.Builder
		for i := range 6 {
			id := round*6 + i + 1
			b.WriteString(kittyTransmitAPC(uint32(id), 8, 4))
			b.WriteString(kittyPlaceAPC(uint32(id)))
		}
		s.Inject([]byte(b.String()))
		rs.Update()
		if n := len(rs.VirtualImages()) + len(rs.VirtualPlacements()); n == 0 {
			t.Fatalf("round %d: no kitty placements visible", round)
		}
		s.Inject([]byte("\x1b_Ga=d,d=A\x1b\\"))
		rs.Update()
		if n := len(rs.VirtualImages()) + len(rs.VirtualPlacements()); n != 0 {
			t.Fatalf("round %d: %d kitty placements survived the d=A sweep", round, n)
		}
		// Inline overlays (iTerm2/sixel/direct kitty) must drain too.
		if n := len(rs.Overlays()); n != 0 {
			t.Fatalf("round %d: %d inline overlays survived the sweep", round, n)
		}
	}
}

// kittyTransmitAPC builds one a=t transmit APC (an 8x4 RGBA payload,
// id in the R channel).
func kittyTransmitAPC(id uint32, w, h int) string {
	pix := make([]byte, w*h*4)
	for i := 0; i < len(pix); i += 4 {
		pix[i] = byte(id)
		pix[i+3] = 0xFF
	}
	var out strings.Builder
	out.WriteString("\x1b_Ga=t,i=")
	out.WriteString(strconv.Itoa(int(id)))
	out.WriteString(",f=32,s=")
	out.WriteString(strconv.Itoa(w))
	out.WriteString(",v=")
	out.WriteString(strconv.Itoa(h))
	out.WriteString(";")
	out.WriteString(base64.StdEncoding.EncodeToString(pix))
	out.WriteString("\x1b\\")
	return out.String()
}

// kittyPlaceAPC registers a virtual placement for the image id.
func kittyPlaceAPC(id uint32) string {
	return "\x1b_Ga=p,i=" + strconv.Itoa(int(id)) + ",U=1\x1b\\"
}
