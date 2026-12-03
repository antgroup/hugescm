// scroll_offset_test.go — ScrollToOffset + the RenderState.HistorySize ring semantics: the scrollbar thumb's entire contract (absolute offset axis, clamping, no-op == no re-damage, history means RING content not evicted total).

package vt

import (
	"fmt"
	"strings"
	"sync"
	"testing"
)

// fillScrollback writes n numbered lines so row content pins the offset.
func fillScrollback(t *testing.T, s *Surface, n int) {
	t.Helper()
	for i := range n {
		s.Inject(fmt.Appendf(nil, "line-%04d\r\n", i))
	}
}

func TestScrollToOffsetClampsAndReaches(t *testing.T) {
	s := newTestSurface(t, 10, 5)
	fillScrollback(t, s, 3000) // well past the ring → eviction kicks in
	hist := s.term.Grid().HistorySize()
	if hist <= 0 {
		t.Fatalf("expected scrollback history, got %d", hist)
	}

	// Below zero clamps to the live bottom; past the top clamps to the top.
	s.ScrollToOffset(-5)
	if got := s.term.Grid().DisplayOffset(); got != 0 {
		t.Fatalf("negative offset: DisplayOffset = %d, want 0", got)
	}
	s.ScrollToOffset(hist + 100)
	if got := s.term.Grid().DisplayOffset(); got != hist {
		t.Fatalf("overshoot offset: DisplayOffset = %d, want %d", got, hist)
	}

	// offset = HistorySize shows the topmost line — the first one ever written.
	rs := s.NewRenderState()
	rs.Update()
	top := rs.TextRow(0)
	// A full ring has evicted the first lines; pin the top row to the ring's first survivor instead.
	survivor := 0
	if ev := s.term.Grid().LinesEvicted(); ev > 0 {
		survivor = int(ev)
	}
	want := fmt.Sprintf("line-%04d", survivor)
	if top != want {
		t.Fatalf("top row at full offset: got %q, want %q (evicted=%d)", top, want, s.term.Grid().LinesEvicted())
	}
}

func TestScrollToOffsetNoOpIsZeroDamage(t *testing.T) {
	s := newTestSurface(t, 10, 5)
	fillScrollback(t, s, 200)
	off := 40
	s.ScrollToOffset(off)
	s.term.ConsumeFullDamage() // drain the move's damage
	s.ScrollToOffset(off)      // already there
	if s.term.ConsumeFullDamage() {
		t.Fatal("no-op ScrollToOffset re-damaged the surface")
	}
}

func TestRenderStateHistorySizeIsRingContent(t *testing.T) {
	s := newTestSurface(t, 10, 5)
	fillScrollback(t, s, 3000) // evicted total >> ring cap — the old formula would over-count
	rs := s.NewRenderState()
	rs.Update()
	if got, want := rs.HistorySize(), s.term.Grid().HistorySize(); got != want {
		t.Fatalf("RenderState.HistorySize = %d, want grid ring HistorySize %d (not evicted-inclusive)", got, want)
	}
	if rs.HistorySize() == 0 {
		t.Fatal("expected non-zero ring history")
	}
}

func feedLines(t *testing.T, s *Surface, n int) {
	t.Helper()
	for i := range n {
		s.Inject(fmt.Appendf(nil, "line-%04d\r\n", i))
	}
}

func snapshotRow(rs *RenderState, i int) string {
	rs.Update()
	if i >= len(rs.rows) {
		return "«out of range»"
	}
	var b strings.Builder
	for _, c := range rs.rows[i] {
		if c.C == 0 {
			b.WriteByte(' ')
		} else {
			b.WriteRune(c.C)
		}
	}
	return strings.TrimRight(b.String(), " ")
}

// TestScrollbackSnapshotFollowsViewport guards the trackpad-scroll main path: once ScrollWheel pushes displayOffset, the RenderState snapshot must follow the viewport immediately. An incremental-snapshot change serving a stale slice across row swaps / viewport shifts goes red here first.
func TestScrollbackSnapshotFollowsViewport(t *testing.T) {
	s := newTestSurface(t, 40, 6)
	rs := s.NewRenderState()
	feedLines(t, s, 30) // 30 > 6 screen rows → 24 lines into scrollback

	// Full bottom screen + the trailing \r\n scrolled one more row.
	if got := snapshotRow(rs, 0); !strings.HasPrefix(got, "line-0025") {
		t.Fatalf("top row = %q, want line-0025*", got)
	}
	if got := snapshotRow(rs, 4); !strings.HasPrefix(got, "line-0029") {
		t.Fatalf("row 4 = %q, want line-0029*", got)
	}

	// Each step: ScrollWheel → Update → assert the snapshot row-by-row against the expected in-viewport numbers. lines>0 = the viewport moves up into history.
	top := 25 // line number of the current viewport top (trailing \r\n scrolled one more)
	steps := []int{1, 4, 9, -2, -7}
	for step, want := range steps {
		// The scrollback branch always returns false (the bool only flags the key path); the per-row content asserts below are the real verdict.
		s.ScrollWheel(int32(want), 0, 0, 0)
		top -= want
		for i := range 6 {
			expect := fmt.Sprintf("line-%04d", top+i)
			if got := snapshotRow(rs, i); !strings.HasPrefix(got, expect[:8]) {
				t.Fatalf("step %d (=%d) row %d = %q, want %s*", step, want, i, got, expect)
			}
		}
	}
}

// TestScrollWheelAltScreenSendsKeys: alt-screen two-finger scroll = the PTY cursor-key path. ScrollWheel returns true and the key sequence crosses host Output — input semantics must not be swallowed by the unlock-replay changes.
func TestScrollWheelAltScreenSendsKeys(t *testing.T) {
	rec := &outputRecorder{}
	s := newTestSurfaceWith(t, rec, 40, 6, 1000)
	s.Inject([]byte("\x1b[?1049h\x1b[2J\x1b[H")) // alt screen + clear + home

	rec.reset()
	// lines>0 = scroll up into history → the alt screen sends Up arrows (same sign convention as the scrollback branch).
	if !s.ScrollWheel(2, 0, 0, 0) {
		t.Fatalf("alt-screen ScrollWheel 应走键路径返回 true")
	}
	if got := strings.Count(rec.String(), "\x1b[A"); got != 2 {
		t.Fatalf("alt-scroll 上滚输出 = %q, want 2×\\x1b[A", rec.String())
	}
	if !s.ScrollWheel(-3, 0, 0, 0) {
		t.Fatalf("alt-screen ScrollWheel(-3) 应返回 true")
	}
	if got := strings.Count(rec.String(), "\x1b[B"); got != 3 {
		t.Fatalf("alt-scroll 下滚输出 = %q, want 3×\\x1b[B", rec.String())
	}
}

// outputRecorder captures delegate.Output (key sequences and reply bytes both go through it).
type outputRecorder struct {
	DefaultSurfaceDelegate
	mu  sync.Mutex
	buf []byte
}

func (r *outputRecorder) Output(_ SurfaceID, p []byte) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.buf = append(r.buf, p...)
}

func (r *outputRecorder) String() string {
	r.mu.Lock()
	defer r.mu.Unlock()
	return string(r.buf)
}

func (r *outputRecorder) reset() {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.buf = nil
}

// TestScrollAfterInlineImageIsAlive pins the scrollback pipeline with an inline image in the store: a placement + a screenful of linefeeds must leave the wheel free to scroll into history and back, with the overlay's anchor riding the scroll.
func TestScrollAfterInlineImageIsAlive(t *testing.T) {
	s := newTestSurface(t, 16, 4) // 16 cols, 4 visible rows
	rs := s.NewRenderState()
	s.SetCellSize(8, 16, 128, 64, 1)

	s.Inject(cellsize1337)                     // the image places + books its footprint
	s.Inject([]byte(strings.Repeat("\n", 40))) // linefeeds push content into history

	rs.Update()
	// The wheel reports "the scrollback moved" (false = consumed by the view).
	if consumed := s.ScrollWheel(3, 0, 0, 0); consumed {
		t.Fatal("wheel event reported consumed by the program — no mouse mode is set; want the scrollback branch")
	}
	rs.Update()
	if got := rs.DisplayOffset(); got == 0 {
		t.Fatal("displayOffset still 0 after wheel-up with a full history — the scroll is dead")
	}
	// The overlay's anchor stays put in grid space while the view moves; the mapped viewport row shifts by the same offset.
	before := 0
	for _, p := range rs.Overlays() {
		before = p.AnchorRow
	}
	s.ScrollWheel(int32(-rs.DisplayOffset()), 0, 0, 0) // wheel back down to the bottom
	rs.Update()
	if got := rs.DisplayOffset(); got != 0 {
		t.Fatalf("displayOffset=%d after wheel-down-to-bottom, want 0", got)
	}
	for _, p := range rs.Overlays() {
		if p.AnchorRow != before {
			t.Fatalf("overlay anchor wandered (%d → %d) on a display-only scroll", before, p.AnchorRow)
		}
	}
}
