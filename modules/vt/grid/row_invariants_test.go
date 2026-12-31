package grid

import (
	"math/rand"
	"testing"
)

// randCell returns a cell that is sometimes zero, sometimes content.
func randCell(rng *rand.Rand) Cell {
	switch rng.Intn(4) {
	case 0:
		return 0
	case 1:
		return MakeCell(rune('a'+rng.Intn(26)), 0, 0, 0, WideNarrow)
	case 2:
		return MakeCell(rune('A'+rng.Intn(26)), uint32(rng.Intn(4)), 0, 0, WideNarrow)
	default:
		return MakeCell(' ', uint32(rng.Intn(4)), 0, CellMark(rng.Intn(4)), WideNarrow)
	}
}

// checkRowInvariants pins the documented shape of occ/tailZero/blank.
func checkRowInvariants(t *testing.T, step, op int, r *RowBuf) {
	t.Helper()
	if r.Occ() < 0 || r.Occ() > len(r.Cells) {
		t.Fatalf("step %d op %d: occ %d out of [0,%d]", step, op, r.Occ(), len(r.Cells))
	}
	if r.TailZero() {
		for i := r.Occ(); i < len(r.Cells); i++ {
			if r.Cells[i] != 0 {
				t.Fatalf("step %d op %d: tailZero lies at %d (occ %d)", step, op, i, r.Occ())
			}
		}
	}
	if r.Blank() {
		if !r.TailZero() {
			t.Fatalf("step %d op %d: blank without tailZero", step, op)
		}
		for i := range r.Cells {
			if r.Cells[i] != 0 {
				t.Fatalf("step %d op %d: blank lies at %d", step, op, i)
			}
		}
	}
	lo := min(int(r.loVal()), len(r.Cells))
	for i := range lo {
		if r.Cells[i] != 0 {
			t.Fatalf("step %d op %d: lo %d hides nonzero cell at %d", step, op, r.loVal(), i)
		}
	}
}

// checkReset pins Reset's contract: every cell becomes fill.
func checkReset(t *testing.T, step int, r *RowBuf, fill Cell) {
	t.Helper()
	r.Reset(fill)
	for i := range r.Cells {
		if r.Cells[i] != fill {
			t.Fatalf("step %d: Reset(%v) left %v at %d (occ %d, tailZero %v)", step, fill, r.Cells[i], i, r.Occ(), r.TailZero())
		}
	}
	if r.Occ() != 0 {
		t.Fatalf("step %d: Reset(%v) occ %d", step, fill, r.Occ())
	}
}

// TestRowBufPrependsKeepBacking pins AppendFront and AppendFrontOf shifting in place without dropping slack.
func TestRowBufPrependsKeepBacking(t *testing.T) {
	back := make([]Cell, 1, 4)
	back[0] = MakeCell('a', 0, 0, 0, WideNarrow)
	r := FromVec(back, 1)
	r.AppendFront([]Cell{MakeCell('x', 0, 0, 0, WideNarrow)})
	if r.Len() != 2 || r.At(0).Char() != 'x' || r.At(1).Char() != 'a' {
		t.Fatalf("AppendFront = %q%q", r.At(0).Char(), r.At(1).Char())
	}
	if cap(r.Cells) != 4 || &r.Cells[0] != &back[0] {
		t.Fatalf("AppendFront reallocated: cap=%d", cap(r.Cells))
	}
	srcBack := make([]Cell, 3, 5)
	for i, ch := range "bcd" {
		srcBack[i] = MakeCell(ch, 0, 0, 0, WideNarrow)
	}
	src := FromVec(srcBack, 3)
	r.AppendFrontOf(&src, 1)
	if r.Len() != 3 || r.At(2).Char() != 'b' {
		t.Fatalf("AppendFrontOf head = %q%q%q", r.At(0).Char(), r.At(1).Char(), r.At(2).Char())
	}
	if src.Len() != 2 || src.At(0).Char() != 'c' || src.At(1).Char() != 'd' || cap(src.Cells) != 5 {
		t.Fatalf("AppendFrontOf src len=%d cap=%d", src.Len(), cap(src.Cells))
	}
}

// TestRowGrowExtendsFillTail pins Grow extending a non-default fill and leaving default tails zero.
func TestRowGrowExtendsFillTail(t *testing.T) {
	fill := BackgroundCell(NamedColorOf(1))
	r := NewRow(4)
	r.Reset(fill)
	r.Put(Column(1), MakeCell('a', 0, 0, 0, WideNarrow))
	r.Grow(6)
	if r.At(Column(1)) != MakeCell('a', 0, 0, 0, WideNarrow) {
		t.Fatalf("content changed on Grow: %+v", r.At(Column(1)))
	}
	for _, c := range []int{4, 5} {
		if got := r.At(Column(c)); got != fill {
			t.Fatalf("grown col %d = %+v, want fill", c, got)
		}
	}
	r2 := NewRow(2)
	r2.Put(Column(0), MakeCell('a', 0, 0, 0, WideNarrow))
	r2.Grow(4)
	if got := r2.At(Column(3)); got != 0 {
		t.Fatalf("default tail grew to %+v, want zero", got)
	}
}

// TestRowShrinkKeepsMismatchedFillTail pins that only cells a later Grow would recreate are trimmed.
func TestRowShrinkKeepsMismatchedFillTail(t *testing.T) {
	fill := BackgroundCell(NamedColorOf(1))
	other := BackgroundCell(NamedColorOf(2))
	r := NewRow(6)
	r.Reset(fill)
	for c := 4; c < 6; c++ {
		r.Put(Column(c), other)
	}
	got := r.Shrink(4)
	if len(got) != 2 || got[0] != other || got[1] != other {
		t.Fatalf("mismatched fill tail = %+v, want two other cells", got)
	}
	uniform := NewRow(6)
	uniform.Reset(fill)
	if got := uniform.Shrink(4); got != nil {
		t.Fatalf("uniform fill tail = %+v, want nil", got)
	}
}

// TestRowResetClearsTailPastWatermark pins Reset when reflow content sits past occ with zero tail ends.
func TestRowResetClearsTailPastWatermark(t *testing.T) {
	prepend := func(r *RowBuf, cells ...Cell) {
		src := NewRow(len(cells))
		for i, c := range cells {
			src.Put(Column(i), c)
		}
		r.AppendFrontOf(&src, len(cells))
	}
	cases := []struct {
		name string
		prep func(*RowBuf)
	}{
		{"prepend", func(r *RowBuf) {
			prepend(r, MakeCell('x', 0, 0, 0, WideNarrow), 0) // tail ends zero, 'x' between
		}},
		{"clear-tail", func(r *RowBuf) {
			prepend(r, MakeCell('x', 0, 0, 0, WideNarrow), MakeCell('y', 0, 0, 0, WideNarrow))
			r.ClearTail(6) // drop the last cell, leaving both tail ends zero
		}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			r := NewRow(5)
			tc.prep(&r)
			r.Reset(0)
			for i, c := range r.All() {
				if c != 0 {
					t.Fatalf("stale cell %v survived Reset at %d", c, i)
				}
			}
		})
	}
}

// TestRowRandomInvariants drives random public-API edits and re-checks the row contract.
func TestRowRandomInvariants(t *testing.T) {
	for seed := range int64(16) {
		rng := rand.New(rand.NewSource(seed))
		r := NewRow(1 + rng.Intn(12))
		for step := range 4000 {
			n := len(r.Cells)
			op := rng.Intn(10)
			switch op {
			case 0:
				r.Put(Column(rng.Intn(n)), randCell(rng))
			case 1:
				*r.Mut(Column(rng.Intn(n))) = randCell(rng)
			case 2:
				a := rng.Intn(n)
				b := a + 1 + rng.Intn(n-a)
				slc := r.MutRange(Column(a), Column(b))
				for i := range slc {
					slc[i] = randCell(rng)
				}
			case 3:
				r.ClearTail(Column(rng.Intn(n + 1)))
			case 4:
				checkReset(t, step, &r, 0)
			case 5:
				checkReset(t, step, &r, randCell(rng))
			case 6:
				vec := make([]Cell, 1+rng.Intn(4))
				for i := range vec {
					vec[i] = randCell(rng)
				}
				r.AppendFront(vec)
			case 7:
				src := NewRow(1 + rng.Intn(6))
				for i := 0; i < len(src.Cells) && rng.Intn(2) == 0; i++ {
					src.Put(Column(i), randCell(rng))
				}
				count := 1 + rng.Intn(len(src.Cells))
				if len(r.Cells)+count > 64 {
					break
				}
				r.AppendFrontOf(&src, count)
			case 8:
				if n > 1 {
					r.TruncateColumns(1 + rng.Intn(n))
				}
			case 9:
				r.Grow(n + rng.Intn(6))
			}
			checkRowInvariants(t, step, op, &r)
		}
	}
	rng := rand.New(rand.NewSource(31))
	r := NewRow(maxColumns)
	for step := range 300 {
		op := rng.Intn(6)
		cols := []int{0, 1, maxColumns - 2, maxColumns - 1, r.Len() - 1}
		switch op {
		case 0:
			r.Put(Column(cols[rng.Intn(len(cols))]), randCell(rng))
		case 1:
			*r.Mut(Column(cols[rng.Intn(len(cols))])) = randCell(rng)
		case 2:
			r.ClearTail(Column(cols[rng.Intn(len(cols))]))
		case 3:
			r.Reset(0)
		case 4:
			checkReset(t, step, &r, randCell(rng))
		case 5:
			if r.Len()+4 <= maxColumns {
				r.Grow(r.Len() + 4)
			}
		}
		checkRowInvariants(t, step, op, &r)
	}
}
