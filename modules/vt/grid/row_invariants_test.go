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
func checkRowInvariants(t *testing.T, step, op int, r *Row) {
	t.Helper()
	if r.occ < 0 || r.occ > len(r.Inner) {
		t.Fatalf("step %d op %d: occ %d out of [0,%d]", step, op, r.occ, len(r.Inner))
	}
	if r.tailZero {
		for i := r.occ; i < len(r.Inner); i++ {
			if r.Inner[i] != 0 {
				t.Fatalf("step %d op %d: tailZero lies at %d (occ %d)", step, op, i, r.occ)
			}
		}
	}
	if r.blank {
		if !r.tailZero {
			t.Fatalf("step %d op %d: blank without tailZero", step, op)
		}
		for i := range r.Inner {
			if r.Inner[i] != 0 {
				t.Fatalf("step %d op %d: blank lies at %d", step, op, i)
			}
		}
	}
}

// checkReset pins Reset's contract: every cell becomes fill.
func checkReset(t *testing.T, step int, r *Row, fill Cell) {
	t.Helper()
	r.Reset(fill)
	for i := range r.Inner {
		if r.Inner[i] != fill {
			t.Fatalf("step %d: Reset(%v) left %v at %d (occ %d, tailZero %v)", step, fill, r.Inner[i], i, r.occ, r.tailZero)
		}
	}
	if r.occ != 0 {
		t.Fatalf("step %d: Reset(%v) occ %d", step, fill, r.occ)
	}
}

// TestRowResetClearsTailPastWatermark pins Reset when reflow content sits past occ with zero tail ends.
func TestRowResetClearsTailPastWatermark(t *testing.T) {
	prepend := func(r *Row, cells ...Cell) {
		src := NewRow(len(cells))
		for i, c := range cells {
			src.Put(Column(i), c)
		}
		r.AppendFrontOf(&src, len(cells))
	}
	cases := []struct {
		name string
		prep func(*Row)
	}{
		{"prepend", func(r *Row) {
			prepend(r, MakeCell('x', 0, 0, 0, WideNarrow), 0) // tail ends zero, 'x' between
		}},
		{"clear-tail", func(r *Row) {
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
			n := len(r.Inner)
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
				for i := 0; i < len(src.Inner) && rng.Intn(2) == 0; i++ {
					src.Put(Column(i), randCell(rng))
				}
				count := 1 + rng.Intn(len(src.Inner))
				if len(r.Inner)+count > 64 {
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
}
