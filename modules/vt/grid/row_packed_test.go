package grid

import (
	"math/rand"
	"testing"
	"unsafe"
)

func TestRowPackedLayout(t *testing.T) {
	if size := unsafe.Sizeof(Row{}); size != 8 {
		t.Fatalf("Row size = %d, want 8", size)
	}
}

func TestRowPackedMetaSaturation(t *testing.T) {
	r := NewRow(maxColumns)
	if r.loVal() != loSaturated || !r.Blank() || !r.TailZero() || r.loc() != noRowLoc {
		t.Fatalf("new wide row lo=%#x blank=%v tailZero=%v loc=%#x", r.loVal(), r.Blank(), r.TailZero(), r.loc())
	}
	content := MakeCell('a', 0, 0, 0, WideNarrow)
	r.Put(Column(maxColumns-1), content)
	if r.loVal() != uint16(maxColumns-1) || r.Occ() != maxColumns {
		t.Fatalf("write at last col: lo=%#x occ=%d", r.loVal(), r.Occ())
	}
	checkRowInvariants(t, 0, 0, &r)
	r.Reset(0)
	if r.loVal() != loSaturated || r.Occ() != 0 || !r.Blank() || r.At(Column(maxColumns-1)) != 0 {
		t.Fatalf("reset after wide write: lo=%#x occ=%d blank=%v", r.loVal(), r.Occ(), r.Blank())
	}
	r.setLo(loSaturated)
	r.lowerLo(maxColumns)
	if r.loVal() != loSaturated {
		t.Fatalf("lowerLo at uint16 max = %#x", r.loVal())
	}
	r.setLo(1)
	r.lowerLo(0x1_0000)
	if r.loVal() != 1 {
		t.Fatalf("lowerLo past uint16 changed lo to %#x", r.loVal())
	}

	src := NewRow(4)
	src.setLo(loSaturated)
	dst := NewRow(1)
	dst.AppendFrontOf(&src, 1)
	if src.loVal() != loSaturated-1 {
		t.Fatalf("shifted saturated lo = %#x want %#x", src.loVal(), loSaturated-1)
	}
}

func TestRowResetBottomRowsWideSaturation(t *testing.T) {
	s := NewStorage(2, maxColumns)
	bottom := s.rowAtPhysical(int(s.bottom))
	other := s.rowAtPhysical(int((s.bottom + 1) % uint(len(s.rows))))
	content := MakeCell('x', 0, 0, 0, WideNarrow)
	bottom.Put(Column(maxColumns-1), content)
	other.Put(Column(maxColumns-1), content)
	s.ResetBottomRows(1, 0)
	if bottom.Occ() != 0 || !bottom.Blank() || bottom.loVal() != loSaturated || bottom.At(Column(maxColumns-1)) != 0 {
		t.Fatalf("bottom row not reset: occ=%d blank=%v lo=%#x", bottom.Occ(), bottom.Blank(), bottom.loVal())
	}
	if other.At(Column(maxColumns-1)) != content {
		t.Fatal("ResetBottomRows touched a row above the bottom")
	}
}

type rowPackedRef struct {
	occ                                       int
	lo                                        uint32
	dirty, blank, tailZero, hasExtras, styled bool
	prompt                                    SemanticPrompt
	loc                                       uint32
	lineFlags                                 LineFlag
	exitCode                                  int
}

func checkPackedRef(t *testing.T, step int, r *RowBuf, ref rowPackedRef, cols int) {
	t.Helper()
	effLo := min(int(r.loVal()), cols)
	if r.Occ() != ref.occ || effLo != int(ref.lo) || r.Dirty() != ref.dirty || r.Blank() != ref.blank ||
		r.TailZero() != ref.tailZero || r.HasExtras() != ref.hasExtras || r.Styled() != ref.styled ||
		r.SemanticPrompt() != ref.prompt || r.loc() != ref.loc || r.LineFlags() != ref.lineFlags ||
		r.CommandExitCode() != ref.exitCode {
		t.Fatalf("step %d: got occ=%d lo=%#x(eff %d) dirty=%v blank=%v tail=%v extras=%v styled=%v prompt=%d loc=%#x flags=%#x exit=%d, want %+v",
			step, r.Occ(), r.loVal(), effLo, r.Dirty(), r.Blank(), r.TailZero(), r.HasExtras(), r.Styled(),
			r.SemanticPrompt(), r.loc(), r.LineFlags(), r.CommandExitCode(), ref)
	}
}

func FuzzRowPackedMeta(f *testing.F) {
	f.Add(uint64(0), []byte{0, 1, 2, 3, 4, 5, 6, 7, 8, 9})
	f.Add(uint64(1), []byte{255, 128, 64, 32, 16, 8, 4, 2, 1, 0})
	f.Fuzz(func(t *testing.T, seed uint64, ops []byte) {
		if len(ops) > 128 {
			t.Skip()
		}
		cols := int(seed%64) + 1
		rng := rand.New(rand.NewSource(int64(seed)))
		occVals := []int{0, 1, 0x7fff, 0xfffe, maxColumns}
		loVals := []uint16{0, 1, 0x7fff, 0xfffe, loSaturated}
		colVals := []int{0, 1, cols - 1, cols, 0xfffe, maxColumns, 0x1_0000, 0xffff_ffff}
		flagVals := []LineFlag{0, 1, 1 << 15, 0xffff}
		promptVals := []SemanticPrompt{SemanticPromptNone, SemanticPromptPrompt, SemanticPromptContinuation, 3}
		locVals := []uint32{noRowLoc, 0, 1, 100, (1 << rowLocBits) - 2}
		exitVals := []int{0, 1, -1, 127, -128, int(1<<47 - 1), int(-(1 << 47))}

		r := NewRow(cols)
		if r.loVal() != loSaturated || r.loc() != noRowLoc {
			t.Fatalf("new row lo=%#x loc=%#x", r.loVal(), r.loc())
		}
		ref := rowPackedRef{lo: uint32(cols), dirty: true, blank: true, tailZero: true, loc: noRowLoc}
		checkPackedRef(t, -1, &r, ref, cols)

		base := ref
		for _, v := range occVals {
			got := base
			got.occ = v
			x := r
			x.setOcc(v)
			checkPackedRef(t, 100, &x, got, cols)
		}
		for _, v := range loVals {
			got := base
			got.lo = uint32(min(v, uint16(cols)))
			x := r
			x.setLo(v)
			if x.loVal() != v {
				t.Fatalf("lo round-trip %#x -> %#x", v, x.loVal())
			}
			checkPackedRef(t, 101, &x, got, cols)
		}
		for _, v := range locVals {
			got := base
			got.loc = v
			x := r
			x.setLoc(v)
			checkPackedRef(t, 102, &x, got, cols)
		}
		for _, v := range flagVals {
			got := base
			got.lineFlags = v
			x := r
			x.SetLineFlags(v)
			checkPackedRef(t, 103, &x, got, cols)
		}
		for _, v := range promptVals {
			got := base
			got.prompt = v & 0x3
			x := r
			x.SetSemanticPrompt(v)
			checkPackedRef(t, 104, &x, got, cols)
		}
		for _, v := range exitVals {
			got := base
			got.exitCode = v
			x := r
			x.SetCommandExitCode(v)
			checkPackedRef(t, 105, &x, got, cols)
		}
		for _, on := range []bool{false, true} {
			got := base
			got.dirty = on
			x := r
			x.SetDirty(on)
			checkPackedRef(t, 106, &x, got, cols)
			got = base
			got.blank = on
			x = r
			x.setBlank(on)
			checkPackedRef(t, 107, &x, got, cols)
			got = base
			got.tailZero = on
			x = r
			x.setTailZero(on)
			checkPackedRef(t, 108, &x, got, cols)
			got = base
			got.hasExtras = on
			x = r
			x.SetHasExtras(on)
			checkPackedRef(t, 109, &x, got, cols)
			got = base
			got.styled = on
			x = r
			x.SetStyled(on)
			checkPackedRef(t, 110, &x, got, cols)
		}

		for step, b := range ops {
			switch int(b) % 11 {
			case 0:
				v := occVals[rng.Intn(len(occVals))]
				r.setOcc(v)
				ref.occ = v
			case 1:
				v := loVals[rng.Intn(len(loVals))]
				r.setLo(v)
				ref.lo = uint32(min(v, uint16(cols)))
			case 2:
				col := colVals[rng.Intn(len(colVals))]
				r.lowerLo(col)
				ref.lo = min(ref.lo, uint32(col))
			case 3:
				r.SetDirty(b&1 != 0)
				ref.dirty = b&1 != 0
			case 4:
				r.SetSemanticPrompt(promptVals[rng.Intn(len(promptVals))])
				ref.prompt = r.SemanticPrompt()
			case 5:
				v := flagVals[rng.Intn(len(flagVals))]
				r.SetLineFlags(v)
				ref.lineFlags = v
			case 6:
				v := exitVals[rng.Intn(len(exitVals))]
				r.SetCommandExitCode(v)
				ref.exitCode = v
			case 7:
				r.SetHasExtras(b&2 != 0)
				ref.hasExtras = b&2 != 0
				r.SetStyled(b&4 != 0)
				ref.styled = b&4 != 0
			case 8:
				r.setBlank(b&1 != 0)
				ref.blank = b&1 != 0
				r.setTailZero(b&2 != 0)
				ref.tailZero = b&2 != 0
			case 9:
				col := rng.Intn(cols)
				r.touch(col)
				ref.occ = max(ref.occ, col+1)
				ref.lo = min(ref.lo, uint32(col))
				ref.styled = true
				ref.dirty = true
				ref.blank = false
			case 10:
				v := locVals[rng.Intn(len(locVals))]
				r.setLoc(v)
				ref.loc = v
			}
			checkPackedRef(t, step, &r, ref, cols)
		}
	})
}

// TestGridStructSizes pins the packed data-structure budget: Cell and Row headers stay 8 bytes, Color 4, Style 16, RenderCell 40.
func TestGridStructSizes(t *testing.T) {
	cases := []struct {
		name string
		got  uintptr
		want uintptr
	}{
		{"Cell", unsafe.Sizeof(Cell(0)), 8},
		{"Row", unsafe.Sizeof(Row{}), 8},
		{"Color", unsafe.Sizeof(Color(0)), 4},
		{"Style", unsafe.Sizeof(Style{}), 16},
		{"BlockRef", unsafe.Sizeof(BlockRef{}), 8},
		{"RenderCell", unsafe.Sizeof(RenderCell{}), 40},
		{"CellExtra", unsafe.Sizeof(CellExtra{}), 32},
		{"RowBuf", unsafe.Sizeof(RowBuf{}), 64},
	}
	for _, tc := range cases {
		if tc.got != tc.want {
			t.Errorf("%s size = %d, want %d", tc.name, tc.got, tc.want)
		}
	}
}

// TestRowBufAppendClearsTailZeroOnNonzeroCells pins Append keeping tailZero sound for Reset's sparse clear.
func TestRowBufAppendClearsTailZeroOnNonzeroCells(t *testing.T) {
	b := NewRow(5)
	b.Put(Column(0), MakeCell('a', 0, 0, 0, 0))
	b.Append([]Cell{MakeCell('b', 0, 0, 0, 0), MakeCell('b', 0, 0, 0, 0)})
	if b.TailZero() {
		t.Fatal("Append of nonzero cells must clear tailZero")
	}
	b.Reset(0)
	for i, c := range b.All() {
		if c != 0 {
			t.Fatalf("Reset left stale cell %d: %#x", i, c)
		}
	}
	_ = b.Shrink(6)
	b.Append(make([]Cell, 6))
	b.SetSemanticPrompt(SemanticPromptPrompt)
	b.Reset(0)
	for i, c := range b.All() {
		if c != 0 {
			t.Fatalf("final Reset left stale cell %d: %#x", i, c)
		}
	}
}
