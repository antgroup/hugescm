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
