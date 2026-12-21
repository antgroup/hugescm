package views

import (
	"reflect"
	"testing"

	"github.com/egoist/mygo/ui/editor"

	"github.com/antgroup/hugescm/internal/diff"
)

// TestDiffSeatRefreshesSameKey pins the mygo 1.0.0-beta.10 semantics:
// the same key landing a new pair refreshes the resident viewer in place
// instead of remaking it, so its options and identity survive.
func TestDiffSeatRefreshesSameKey(t *testing.T) {
	first := diff.NewPair(diff.Side{Content: []byte("a\n"), Size: 2}, diff.Side{Content: []byte("b\n"), Size: 2})
	second := diff.NewPair(diff.Side{Content: []byte("a\n"), Size: 2}, diff.Side{Content: []byte("c\n"), Size: 2})

	seat := &DiffSeat{}
	sync := func(fn func()) { fn() } // run the posted relayout now

	if !seat.ensure(first, "W:a.go", false, sync) {
		t.Fatal("the first pair should make a fresh state")
	}
	made := seat.State
	if seat.State.New.String() != "b\n" {
		t.Fatalf("fresh state shows %q, want b", seat.State.New.String())
	}

	if seat.ensure(second, "W:a.go", false, sync) {
		t.Fatal("the same key with a new pair should refresh, not remake")
	}
	if seat.State != made {
		t.Fatal("the resident state was replaced")
	}
	if seat.State.New.String() != "c\n" {
		t.Fatalf("refreshed state shows %q, want c", seat.State.New.String())
	}
	if seat.Pair != second {
		t.Fatal("the resident pair was not updated")
	}

	// A new key still makes a fresh state.
	if !seat.ensure(second, "S:a.go", false, sync) {
		t.Fatal("a new key should make a fresh state")
	}
	if seat.State == made {
		t.Fatal("a new key reused the old state")
	}
}

// TestConflictFlagsMarkMarkerBlocks pins the diff conflict flags: each
// marker block on either side becomes one warning flag over its lines,
// a plain pair carries none, and a refresh clears them again.
func TestConflictFlagsMarkMarkerBlocks(t *testing.T) {
	marked := "a\n<<<<<<< HEAD\nmine\n=======\ntheirs\n>>>>>>> side\nb\n"
	plain := diff.NewPair(diff.Side{Content: []byte("a\nb\n"), Size: 4}, diff.Side{Content: []byte("a\nb\n"), Size: 4})
	flagging := diff.NewPair(
		diff.Side{Content: []byte(marked), Size: int64(len(marked))},
		diff.Side{Content: []byte(marked), Size: int64(len(marked))},
	)
	want := []editor.DiffFlag{
		{Side: editor.DiffOld, First: 1, Last: 5},
		{Side: editor.DiffNew, First: 1, Last: 5},
	}
	if got := conflictFlags(flagging); !reflect.DeepEqual(got, want) {
		t.Fatalf("conflictFlags = %#v, want %#v", got, want)
	}
	if got := conflictFlags(plain); got != nil {
		t.Fatalf("a plain pair carries flags %#v", got)
	}
	st := NewDiffState(flagging, "a.txt", false)
	if !reflect.DeepEqual(st.Flagged, want) {
		t.Fatalf("NewDiffState flags = %#v, want %#v", st.Flagged, want)
	}
	prepareDiffState(st, plain, "a.txt", false)
	if st.Flagged != nil {
		t.Fatalf("a refreshed plain pair kept flags %#v", st.Flagged)
	}
}
