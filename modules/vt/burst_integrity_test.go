package vt

// Burst-integrity gate: N numbered lines fed in one write must read
// back hole-free and ordered.

import (
	"fmt"
	"regexp"
	"strconv"
	"strings"
	"testing"

	"github.com/antgroup/hugescm/modules/vt/crosswords/grid"
)

// numberedLineRe matches one fed line: 9-digit zero-padded ("L000000123X").
var numberedLineRe = regexp.MustCompile(`^L(\d{9})X$`)

// rowTextPlain renders one logical line (negative = history) as text.
func rowTextPlain(g *grid.Grid, l grid.Line) string {
	var b strings.Builder
	row := g.Row(l)
	for c := range g.Columns() {
		cell := row.At(grid.Column(c))
		if cell.IsSpacer() {
			continue
		}
		ch := cell.Char()
		if ch == 0 {
			ch = ' '
		}
		b.WriteRune(ch)
	}
	return b.String()
}

// scanNumberedLines walks the full buffer (history top .. viewport bottom)
// and returns the fed line numbers in display order plus any duplicates.
func scanNumberedLines(g *grid.Grid) (nums, dup []int) {
	seen := map[int]bool{}
	for l := g.TopmostLine(); l <= g.BottommostLine(); l++ {
		txt := strings.TrimRight(rowTextPlain(g, l), " ")
		m := numberedLineRe.FindStringSubmatch(txt)
		if m == nil {
			continue
		}
		n, _ := strconv.Atoi(m[1])
		if seen[n] {
			dup = append(dup, n)
		}
		seen[n] = true
		nums = append(nums, n)
	}
	return nums, dup
}

// feedNumberedLines feeds lines lo..hi inclusive in ONE write (the burst).
func feedNumberedLines(s *Surface, lo, hi int) {
	var b strings.Builder
	for i := lo; i <= hi; i++ {
		fmt.Fprintf(&b, "L%09dX\r\n", i)
	}
	s.Inject([]byte(b.String())) // one burst, one lock round-trip
}

// assertContiguousRun asserts nums is exactly the strictly-ascending run
// lo..hi — no hole, no dupe, no disorder, no crop.
func assertContiguousRun(t *testing.T, what string, nums []int, lo, hi int) {
	t.Helper()
	if len(nums) != hi-lo+1 {
		t.Fatalf("%s: %d numbered lines in the buffer, want %d (%d..%d)",
			what, len(nums), hi-lo+1, lo, hi)
	}
	for i, n := range nums {
		if n != lo+i {
			t.Fatalf("%s: position %d holds L%09d, want L%09d", what, i, n, lo+i)
		}
	}
}

// BurstFeedReadback pins burst integrity at the audit geometries:
// hole-free ordered readback.
func TestBurstFeedReadback(t *testing.T) {
	cases := []struct{ cols, rows, sb, feed int }{
		{190, 45, 10000, 700},
		{190, 45, 10000, 1400},
		{190, 45, 10000, 3000},
		{120, 40, 10000, 1170},
		{80, 24, 10000, 1170}, // the historical no-tear control geometry
	}
	for _, tc := range cases {
		name := fmt.Sprintf("%dx%dsb%dn%d", tc.cols, tc.rows, tc.sb, tc.feed)
		t.Run(name, func(t *testing.T) {
			s := newTestSurfaceWith(t, nil, tc.cols, tc.rows, tc.sb)
			feedNumberedLines(s, 0, tc.feed-1)
			g := s.term.Grid()
			if got, want := g.HistorySize(), tc.feed-tc.rows+1; got != want {
				t.Fatalf("history carry-over %d, want %d (N=%d rows=%d incl. the trailing blank row)",
					got, want, tc.feed, tc.rows)
			}
			nums, dup := scanNumberedLines(g)
			if len(dup) > 0 {
				t.Fatalf("duplicate lines: %v", dup)
			}
			assertContiguousRun(t, "burst", nums, 0, tc.feed-1)
		})
	}
}

// BurstDrainInterleave runs burst chunks against a frame-time consumer;
// neither may disturb the other.
func TestBurstDrainInterleave(t *testing.T) {
	s := newTestSurfaceWith(t, nil, 190, 45, 10000)
	rs := s.NewRenderState()
	const feed = 3000
	for lo := 0; lo < feed; lo += 100 {
		hi := min(lo+99, feed-1)
		feedNumberedLines(s, lo, hi)
		rs.Update() // the frame-time drain holds the same lock
		s.ScrollDisplayPage(true)
		s.ScrollDisplayPage(false)
	}
	g := s.term.Grid()
	nums, dup := scanNumberedLines(g)
	if len(dup) > 0 {
		t.Fatalf("duplicate lines after interleave: %v", dup)
	}
	assertContiguousRun(t, "interleave", nums, 0, feed-1)
}

// LongSessionChurn: burst rounds with ED 2J, alt churn and resize;
// survivors stay contiguous.
func TestLongSessionChurn(t *testing.T) {
	s := newTestSurfaceWith(t, nil, 190, 45, 10000)
	rs := s.NewRenderState()
	const perRound = 3000
	const rounds = 10
	// fillerFeed is churn noise with a prefix the numbered-line scan ignores.
	fillerFeed := func(s *Surface, lo, hi int) {
		var b strings.Builder
		for i := lo; i <= hi; i++ {
			fmt.Fprintf(&b, "K%09dX\r\n", i)
		}
		s.Inject([]byte(b.String()))
	}
	next := 0
	for r := range rounds {
		s.Inject([]byte("\x1b[2J")) // ED 2J: clear-to-viewport (archive)
		feedNumberedLines(s, next, next+perRound-1)
		next += perRound
		if r%2 == 0 {
			s.Inject([]byte("\x1b[?1049h")) // alt screen in
			fillerFeed(s, 0, 10)
			s.Inject([]byte("\x1b[?1049l")) // alt screen out
		}
		if r%3 == 0 {
			s.Resize(117, 45, 936, 360)
			s.Resize(190, 45, 1520, 360)
		}
		rs.Update()
	}
	g := s.term.Grid()
	nums, dup := scanNumberedLines(g)
	if len(dup) > 0 {
		t.Fatalf("duplicate lines after churn: %v", dup)
	}
	if len(nums) == 0 {
		t.Fatal("no numbered lines survived the churn")
	}
	for i, n := range nums {
		if i > 0 && n != nums[i-1]+1 {
			t.Fatalf("surviving run has a hole: index %d holds %d after %d", i, n, nums[i-1])
		}
	}
	if got := nums[len(nums)-1]; got != next-1 {
		t.Fatalf("newest line is L%09d, want L%09d — the last fed lines did not land", got, next-1)
	}
	t.Logf("churn: %d numbered lines survived contiguously (%d..%d)", len(nums), nums[0], nums[len(nums)-1])
}

// ClearArchivesHistory pins ED 2J (archives) / ED 3J (purges) and the
// pinned-viewport top boundary.
func TestClearArchivesHistory(t *testing.T) {
	s := newTestSurfaceWith(t, nil, 190, 45, 10000)
	g := s.term.Grid()
	const n = 500
	feedNumberedLines(s, 0, n-1)
	if got := g.HistorySize(); got != n-45+1 {
		t.Fatalf("pre-clear history %d, want %d", got, n-45+1)
	}

	s.Inject([]byte("\x1b[2J")) // main-screen ED 2J: clear-to-viewport archives
	if got := g.HistorySize(); got != n {
		t.Fatalf("after ED 2J history %d, want %d — the cleared screen must retire into history", got, n)
	}
	nums, dup := scanNumberedLines(g)
	if len(dup) > 0 {
		t.Fatalf("duplicate lines after ED 2J: %v", dup)
	}
	assertContiguousRun(t, "post-ED2", nums, 0, n-1)

	s.Inject([]byte("\x1b[3J")) // ED 3J: purge scrollback
	if got := g.HistorySize(); got != 0 {
		t.Fatalf("after ED 3J history %d, want 0", got)
	}
	if nums, _ := scanNumberedLines(g); len(nums) > 0 {
		t.Fatalf("ED 3J left %d numbered lines alive", len(nums))
	}

	// Pinned-viewport boundary: ED 2J under a pinned top view must
	// re-pin and keep every line.
	const m = 1000
	feedNumberedLines(s, 0, m-1)
	s.ScrollDisplayEdge(true)
	if got, want := g.DisplayOffset(), g.HistorySize(); got != want {
		t.Fatalf("viewport not pinned at top: offset %d, history %d", got, want)
	}
	s.Inject([]byte("\x1b[2J"))
	nums, dup = scanNumberedLines(g)
	if len(dup) > 0 {
		t.Fatalf("duplicate lines after pinned ED 2J: %v", dup)
	}
	assertContiguousRun(t, "post-ED2-at-top", nums, 0, m-1)
	if got, want := g.DisplayOffset(), g.HistorySize(); got != want {
		t.Fatalf("pinned viewport not re-pinned after ED 2J: offset %d, history %d", got, want)
	}
}
