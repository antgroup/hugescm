package grid

import (
	"math/rand"
	"slices"
	"testing"
)

func rowResetReference(r *RowBuf, fill Cell) {
	if len(r.Cells) == 0 {
		return
	}
	def := fill == 0
	if def && r.Blank() && r.SemanticPrompt() == SemanticPromptNone {
		r.setOcc(0)
		r.setLo(loSaturated)
		r.SetHasExtras(false)
		r.SetStyled(false)
		r.SetLineFlags(0)
		r.SetCommandExitCode(0)
		r.setTailZero(true)
		return
	}
	length := len(r.Cells)
	occ := r.Occ()
	if occ < length && (!r.TailZero() || !def) {
		occ = length
	}
	if occ == length {
		if def {
			clear(r.Cells)
		} else {
			for i := range r.Cells {
				r.Cells[i] = fill
			}
		}
	} else if def {
		clear(r.Cells[:occ])
	} else {
		for i := 0; i < occ; i++ {
			r.Cells[i] = fill
		}
	}
	r.setOcc(0)
	if def {
		r.setLo(loSaturated)
	} else {
		r.setLo(0)
	}
	r.SetHasExtras(false)
	r.SetStyled(!def)
	r.SetSemanticPrompt(SemanticPromptNone)
	r.SetLineFlags(0)
	r.SetCommandExitCode(0)
	r.SetDirty(true)
	r.setTailZero(def && (occ == length || r.TailZero()))
	r.setBlank(def)
}

func rowClone(r *RowBuf) RowBuf {
	c := *r
	c.Cells = slices.Clone(r.Cells)
	return c
}

func FuzzRowResetEquivalent(f *testing.F) {
	f.Add([]byte{1, 2, 3, 4, 5}, byte(0), byte(12))
	f.Add([]byte{9, 8, 7, 6}, byte(1), byte(4))
	f.Fuzz(func(t *testing.T, ops []byte, fillSeed, cols byte) {
		if len(ops) > 256 {
			t.Skip()
		}
		n := int(cols%24) + 1
		rng := rand.New(rand.NewSource(int64(fillSeed)*131 + int64(cols)))
		r := NewRow(n)
		for i, op := range ops {
			if len(r.Cells) == 0 {
				r.Grow(n)
			}
			switch op % 12 {
			case 0:
				r.Put(Column(rng.Intn(len(r.Cells))), randCell(rng))
			case 1:
				*r.Mut(Column(rng.Intn(len(r.Cells)))) = randCell(rng)
			case 2:
				a := rng.Intn(len(r.Cells))
				b := a + rng.Intn(len(r.Cells)-a)
				slc := r.MutRange(Column(a), Column(b))
				for j := range slc {
					slc[j] = randCell(rng)
				}
			case 3:
				r.ClearTail(Column(rng.Intn(len(r.Cells) + 1)))
			case 4:
				vec := make([]Cell, rng.Intn(4))
				for j := range vec {
					vec[j] = randCell(rng)
				}
				r.AppendFront(vec)
			case 5:
				src := NewRow(1 + rng.Intn(6))
				for j := 0; j < len(src.Cells) && rng.Intn(2) == 0; j++ {
					src.Put(Column(j), randCell(rng))
				}
				count := 1 + rng.Intn(len(src.Cells))
				if len(r.Cells)+count <= 64 {
					r.AppendFrontOf(&src, count)
				}
			case 6:
				if len(r.Cells) > 1 {
					r.TruncateColumns(1 + rng.Intn(len(r.Cells)))
				}
			case 7:
				if len(r.Cells) < 32 {
					r.Grow(len(r.Cells) + rng.Intn(4))
				}
			case 8:
				slc := r.MutAll()
				for j := range slc {
					if rng.Intn(2) == 0 {
						slc[j] = randCell(rng)
					}
				}
			case 9:
				src := rowClone(&r)
				r.Reset(0)
				src.CopyFrom(&r)
				r = src
			case 10:
				r.Shrink(1 + rng.Intn(len(r.Cells)))
			case 11:
				var fill Cell
				if fillSeed%2 == 0 {
					fill = 0
				} else {
					fill = randCell(rng)
				}
				ref := rowClone(&r)
				rowResetReference(&ref, fill)
				r.Reset(fill)
				if !slices.Equal(r.Cells, ref.Cells) || r.Occ() != ref.Occ() || r.HasExtras() != ref.HasExtras() ||
					r.Styled() != ref.Styled() || r.SemanticPrompt() != ref.SemanticPrompt() || r.LineFlags() != ref.LineFlags() ||
					r.CommandExitCode() != ref.CommandExitCode() || r.Dirty() != ref.Dirty() || r.TailZero() != ref.TailZero() ||
					r.Blank() != ref.Blank() || r.loVal() != ref.loVal() {
					t.Fatalf("step %d op %d fill %v: got cells=%v meta occ=%d lo=%d extras=%v styled=%v prompt=%v flags=%v exit=%d dirty=%v tailZero=%v blank=%v, want %v occ=%d lo=%d extras=%v styled=%v prompt=%v flags=%v exit=%d dirty=%v tailZero=%v blank=%v",
						i, i, fill, r.Cells, r.Occ(), r.loVal(), r.HasExtras(), r.Styled(), r.SemanticPrompt(), r.LineFlags(), r.CommandExitCode(), r.Dirty(), r.TailZero(), r.Blank(),
						ref.Cells, ref.Occ(), ref.loVal(), ref.HasExtras(), ref.Styled(), ref.SemanticPrompt(), ref.LineFlags(), ref.CommandExitCode(), ref.Dirty(), ref.TailZero(), ref.Blank())
				}
				checkRowInvariants(t, i, 11, &r)
			}
			checkRowInvariants(t, i, int(op%12), &r)
		}
	})
}
