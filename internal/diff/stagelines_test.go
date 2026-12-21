package diff

import (
	"context"
	"reflect"
	"testing"

	"github.com/antgroup/hugescm/modules/diferenco"
)

// TestSplitJoinRoundTrip pins the text shape used by the splice.
func TestSplitJoinRoundTrip(t *testing.T) {
	for _, text := range []string{"", "a", "a\n", "a\nb", "a\nb\n"} {
		lines, nl := SplitKeepNewline(text)
		if got := JoinLines(lines, nl); got != text {
			t.Errorf("round trip %q -> %q", text, got)
		}
	}
}

// TestAlignNewToOld pins replacements and pure additions.
func TestAlignNewToOld(t *testing.T) {
	diff := func(old, next []string) []int {
		changes, err := diferenco.DiffSlices(context.Background(), old, next, diferenco.Histogram)
		if err != nil {
			t.Fatal(err)
		}
		return AlignNewToOld(old, next, changes)
	}
	if got, want := diff([]string{"a", "bravo", "c"}, []string{"a", "BRAVO", "c"}), []int{0, 1, 2}; !reflect.DeepEqual(got, want) {
		t.Errorf("replacement align = %v, want %v", got, want)
	}
	if got, want := diff([]string{"a", "c"}, []string{"a", "b", "c"}), []int{0, -1, 1}; !reflect.DeepEqual(got, want) {
		t.Errorf("addition align = %v, want %v", got, want)
	}
}

// TestStageSplice pins a replacement and an old-side deletion.
func TestStageSplice(t *testing.T) {
	old := []string{"a", "bravo", "c"}
	if got := StageSplice(old, []string{"a", "BRAVO", "c"}, true, 1, 1); !reflect.DeepEqual(got, []string{"a", "BRAVO", "c"}) {
		t.Errorf("replace = %v", got)
	}
	if got := StageSplice(old, nil, false, 1, 1); !reflect.DeepEqual(got, []string{"a", "c"}) {
		t.Errorf("delete = %v", got)
	}
}

// TestRevertSplice pins the line-discard splice: new-side ranges restore
// old lines or drop insertions, old-side ranges restore deletions, and
// untouched hunks stay.
func TestRevertSplice(t *testing.T) {
	old := []string{"a", "bravo", "c", "d", "e", "f"}
	next := []string{"a", "BRAVO", "c", "d", "e", "F", "new"}
	// The second hunk (f -> F plus an added line) stays when the first
	// hunk's new line is reverted.
	if got, want := RevertSplice(old, next, true, 1, 1), []string{"a", "bravo", "c", "d", "e", "F", "new"}; !reflect.DeepEqual(got, want) {
		t.Errorf("revert modified line = %v, want %v", got, want)
	}
	// A whole new-side insertion is dropped.
	if got, want := RevertSplice(old, next, true, 6, 6), []string{"a", "BRAVO", "c", "d", "e", "F"}; !reflect.DeepEqual(got, want) {
		t.Errorf("drop insertion = %v, want %v", got, want)
	}
	// A mixed range reverts both the modification and the insertion.
	if got, want := RevertSplice(old, next, true, 1, 6), old; !reflect.DeepEqual(got, want) {
		t.Errorf("mixed range = %v, want %v", got, want)
	}
	// An old-side range restores a line deleted from the new side.
	deleted := []string{"a", "c"}
	if got, want := RevertSplice(old, deleted, false, 1, 1), []string{"a", "bravo", "c"}; !reflect.DeepEqual(got, want) {
		t.Errorf("restore deletion = %v, want %v", got, want)
	}
	// An old-side range on a modified line puts the old line back.
	if got, want := RevertSplice(old, next, false, 1, 1), []string{"a", "bravo", "c", "d", "e", "F", "new"}; !reflect.DeepEqual(got, want) {
		t.Errorf("old-side modify = %v, want %v", got, want)
	}
	// Nothing selected on a change is a no-op.
	if got := RevertSplice(old, next, true, 0, 0); !reflect.DeepEqual(got, next) {
		t.Errorf("unchanged selection = %v, want the new side", got)
	}
}
