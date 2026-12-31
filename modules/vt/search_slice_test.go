package vt

// search_slice_test.go pins [SearchGridSlice]'s continuation form: the slices
// concatenate into the full scan, the from/next/done bookkeeping clamps into
// the live range, and the stamp is the same lock-pinned epoch the stamped full
// scan publishes.

import (
	"math"
	"slices"
	"strings"
	"testing"
)

// sliceFixture deepens a surface with NEEDLE on every 500th line of 5000 and returns it with the full-scan reference.
func sliceFixture(t *testing.T) (*Surface, []GridMatch) {
	t.Helper()
	surf, err := NewEngine(nil).CreateSurface(&SurfaceDesc{Cols: 40, Rows: 3, Scrollback: 6000})
	if err != nil {
		t.Fatalf("CreateSurface: %v", err)
	}
	var blob []byte
	for i := 1; i <= 5000; i++ {
		if i%500 == 0 {
			blob = append(blob, "NEEDLE here\r\n"...)
		} else {
			blob = append(blob, "padding line\r\n"...)
		}
	}
	surf.Inject(blob)
	ref, _ := surf.SearchGridStamped("needle", SearchOptions{})
	if len(ref) != 10 {
		t.Fatalf("fixture built %d needle hits, want 10 (one per 500th line)", len(ref))
	}
	return surf, ref
}

// TestGridMatchLegacyZeroEndLine pins the pre-EndLine literal: a negative Line with an unset EndLine stays single-row.
func TestGridMatchLegacyZeroEndLine(t *testing.T) {
	m := GridMatch{Line: -3, StartCol: 4, EndCol: 6}
	if got := m.LastLine(); got != -3 {
		t.Fatalf("LastLine=%d want -3 for the legacy zero-value EndLine", got)
	}
	if s, e, ok := m.SegmentAt(-3, 80); !ok || s != 4 || e != 6 {
		t.Fatalf("SegmentAt=%d..%d ok=%v want 4..6", s, e, ok)
	}
}

// TestGridMatchWrappedToScreenTop pins that the scan's explicit EndLine still spans scrollback into row 0.
func TestGridMatchWrappedToScreenTop(t *testing.T) {
	m := GridMatch{Line: -1, StartCol: 4, EndLine: 0, EndCol: 6, endSet: true}
	if got := m.LastLine(); got != 0 {
		t.Fatalf("LastLine=%d want 0 for an explicit scrollback-to-top wrap", got)
	}
}

// TestSearchGridSlice_SlicesEqualFullScan drives the whole range in 400-row slices and asserts the concatenation reproduces the full scan exactly (order included).
func TestSearchGridSlice_SlicesEqualFullScan(t *testing.T) {
	surf, ref := sliceFixture(t)
	top, _ := surf.SearchLineRange()
	var got []GridMatch
	for from, done := top, false; !done; {
		m, next, d, _ := surf.SearchGridSlice("needle", SearchOptions{}, from, 400)
		got = append(got, m...)
		from, done = next, d
	}
	if !slices.Equal(got, ref) {
		t.Fatalf("sliced scan = %d hits, want the full scan's %d identical hits", len(got), len(ref))
	}
}

// TestSearchGridSlice_LogicalLineBoundaries pins that a one-row budget extends to the logical end and still equals the full scan.
func TestSearchGridSlice_LogicalLineBoundaries(t *testing.T) {
	line := strings.Repeat("0123456789", 4)
	surf := searchSurface(t, 16, 4, 200, strings.Repeat(line+"\r\n", 50))
	ref, _ := surf.SearchGridStamped("01234567890123456789", SearchOptions{})
	wrapped := false
	for _, m := range ref {
		if m.EndLine > m.Line {
			wrapped = true
			break
		}
	}
	if !wrapped {
		t.Fatalf("fixture produced no wrapped hit: %+v", ref[:min(len(ref), 4)])
	}
	top, _ := surf.SearchLineRange()
	var got []GridMatch
	for from, done := top, false; !done; {
		m, next, d, _ := surf.SearchGridSlice("01234567890123456789", SearchOptions{}, from, 1)
		got = append(got, m...)
		from, done = next, d
	}
	if !slices.Equal(got, ref) {
		t.Fatalf("sliced scan = %d hits, want the full scan's %d identical hits", len(got), len(ref))
	}
}

// TestSearchGridSlice_ClampAndDone asserts the from/next/done bookkeeping: a below-top from clamps up, a spent range reports done past the bottom, a one-row slice advances exactly one line.
func TestSearchGridSlice_ClampAndDone(t *testing.T) {
	surf, ref := sliceFixture(t)
	top, bot := surf.SearchLineRange()
	m, next, done, _ := surf.SearchGridSlice("needle", SearchOptions{}, top-100, 1)
	if done || next != top+1 {
		t.Fatalf("one-row slice from the clamped top: next=%d done=%v, want next=top+1 not done", next, done)
	}
	if len(m) > 1 {
		t.Fatalf("a one-row slice returned %d hits", len(m))
	}
	m, next, done, _ = surf.SearchGridSlice("needle", SearchOptions{}, bot+1, 400)
	if !done || next != bot+1 || m != nil {
		t.Fatalf("spent range: matches=%v next=%d done=%v, want nil/bot+1/true", m, next, done)
	}
	// a one-row slice walked over every line still finds every hit.
	full, _, _, _ := surf.SearchGridSlice("needle", SearchOptions{}, top, 1<<30)
	if !slices.Equal(full, ref) {
		t.Fatalf("an over-wide slice = %d hits, want the full %d", len(full), len(ref))
	}
}

// TestSearchGridSlice_StampedEpoch asserts the slice's stamp is the lock-pinned grid epoch, identical to the stamped full scan's on a quiet grid.
func TestSearchGridSlice_StampedEpoch(t *testing.T) {
	surf, _ := sliceFixture(t)
	_, _, _, epoch := surf.SearchGridSlice("needle", SearchOptions{}, 0, 400)
	if _, stamped := surf.SearchGridStamped("needle", SearchOptions{}); epoch != stamped {
		t.Fatalf("slice epoch %d != stamped full scan's %d", epoch, stamped)
	}
	if epoch != surf.SearchEpoch() {
		t.Fatalf("slice epoch %d != the surface's %d", epoch, surf.SearchEpoch())
	}
}

func TestSearchGridSliceHugeRowsBudgetDoesNotOverflow(t *testing.T) {
	surf := searchSurface(t, 10, 3, 0, "one\r\ntwo\r\nthree")
	top, _ := surf.SearchLineRange()
	m, _, _, _ := surf.SearchGridSlice("two", SearchOptions{}, top, math.MaxInt32)
	if len(m) != 1 || m[0].Line != 1 {
		t.Fatalf("huge-budget matches = %+v, want line 1", m)
	}
}
