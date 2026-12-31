package grid

import "testing"

// The row blank memo: true never lies (every cell zero), false is allowed on an all-zero row, and blank implies tailZero — the invariant the erase family's skip-the-memset-and-dirty fast path rests on.
func TestBlankBitBookkeeping(t *testing.T) {
	r := NewRow(8)
	if !r.Blank() || !r.TailZero() {
		t.Fatal("NewRow must be blank with a zero tail")
	}
	r.SetDirty(false)
	r.Put(2, 0)
	if !r.Blank() || r.Dirty() {
		t.Fatal("a zero Put into a blank row keeps the memo and books no dirty")
	}
	r.Put(3, MakeCell('x', 0, 0, 0, WideNarrow))
	if r.Blank() {
		t.Fatal("a content Put must drop the memo")
	}
	r.Reset(0)
	if !r.Blank() || !r.TailZero() || r.Occ() != 0 || !r.Dirty() {
		t.Fatal("def-fill Reset of a written row re-derives blank and books dirty")
	}
	r.SetDirty(false)
	r.Reset(0)
	if r.Dirty() {
		t.Fatal("Reset of an already-blank promptless row must stay bit-identical (no dirty)")
	}
	bg := BackgroundCell(NamedColorOf(1))
	if bg == 0 {
		t.Fatal("bg-only cell of a named color must be non-zero")
	}
	r.Reset(bg)
	if r.Blank() || !r.Dirty() {
		t.Fatal("an erase carrying a background writes non-zero cells: not blank, dirty booked")
	}
	r.Reset(0)
	if !r.Blank() || r.IsClear() != true {
		t.Fatal("def-fill Reset re-derives blank")
	}
	r.Mut(1)
	if r.Blank() || !r.Dirty() {
		t.Fatal("pointer writes clear the memo conservatively (the callee is unobservable)")
	}
}

// Prompt marks are row-level: a prompt-marked blank row is NOT blank-for-reset — Reset must run to clear the mark.
func TestBlankPromptMarkInteraction(t *testing.T) {
	r := NewRow(4)
	r.SetSemanticPrompt(SemanticPromptPrompt)
	r.SetDirty(false)
	r.Reset(0)
	if !r.Dirty() || r.SemanticPrompt() != SemanticPromptNone {
		t.Fatal("a prompt-marked blank row erased to def blank must book dirty and clear the mark")
	}
	if !r.Blank() {
		t.Fatal("def-fill Reset re-derives blank")
	}
}

// TestRowClearTail pins the erase fast path's watermark contract.
func TestRowClearTail(t *testing.T) {
	r := NewRow(8)
	for i := range 5 {
		r.Put(Column(i), MakeCell(rune('a'+i), 0, 0, 0, WideNarrow))
	}
	r.SetDirty(false)
	r.ClearTail(5)
	if r.Occ() != 5 || !r.TailZero() || r.Blank() || !r.Dirty() {
		t.Fatalf("clear at the watermark: occ=%d tailZero=%v blank=%v dirty=%v", r.Occ(), r.TailZero(), r.Blank(), r.Dirty())
	}
	r.Put(5, MakeCell('f', 0, 0, 0, WideNarrow))
	r.ClearTail(3)
	if r.Occ() != 3 || !r.TailZero() {
		t.Fatalf("clear below the watermark: occ=%d tailZero=%v", r.Occ(), r.TailZero())
	}
	for i := 3; i < 8; i++ {
		if r.All()[i] != 0 {
			t.Fatalf("cell %d survived ClearTail", i)
		}
	}
	if r.All()[2] == 0 {
		t.Fatal("ClearTail erased content before its start")
	}
}

// TestRowClearTailPastWatermark keeps the tail marker honest when the clear starts past occ.
func TestRowClearTailPastWatermark(t *testing.T) {
	cells := []Cell{
		MakeCell('a', 0, 0, 0, WideNarrow),
		MakeCell('b', 0, 0, 0, WideNarrow),
		MakeCell('c', 0, 0, 0, WideNarrow),
		MakeCell('d', 0, 0, 0, WideNarrow),
	}
	r := FromVec(cells, 2)
	r.ClearTail(3)
	if r.TailZero() {
		t.Fatal("ClearTail past the watermark must not claim a zero tail")
	}
	r.Reset(0)
	if r.At(2) != 0 {
		t.Fatalf("stale cell survived Reset: %v", r.At(2))
	}
}
