package diff

import (
	"reflect"
	"testing"
)

func TestAnchorLine(t *testing.T) {
	align := []int{0, -1, 1, -1, -1, 2}
	want := []int{1, 1, 2, 2, 2, 3}
	for i, w := range want {
		if got := AnchorLine(align, i); got != w {
			t.Errorf("AnchorLine(align, %d) = %d, want %d", i, got, w)
		}
	}
	if got := AnchorLine([]int{-1, -1}, 1); got != 0 {
		t.Errorf("AnchorLine with no mapped line = %d, want 0", got)
	}
}

func TestStageSpliceEdges(t *testing.T) {
	old := []string{"a", "b"}
	added := []string{"a", "X", "b"}
	if got := StageSplice(old, added, true, 1, 1); !reflect.DeepEqual(got, added) {
		t.Errorf("stage addition = %v, want %v", got, added)
	}
	if got := StageSplice(old, added, true, 0, 0); !reflect.DeepEqual(got, old) {
		t.Errorf("stage unchanged line = %v, want %v", got, old)
	}
	if got := StageSplice(old, added, true, -5, 99); !reflect.DeepEqual(got, added) {
		t.Errorf("stage clamped to all = %v, want %v", got, added)
	}
	if got := StageSplice(old, added, true, 2, 1); !reflect.DeepEqual(got, added) {
		t.Errorf("stage reversed range = %v, want %v", got, added)
	}
	if got := StageSplice(old, nil, true, 0, 0); !reflect.DeepEqual(got, old) {
		t.Errorf("stage empty new side = %v, want %v", got, old)
	}
	if got := StageSplice(old, added, true, 9, 9); !reflect.DeepEqual(got, old) {
		t.Errorf("stage out-of-range start = %v, want %v", got, old)
	}

	long := []string{"a", "b", "c", "d"}
	if got := StageSplice(long, nil, false, 3, 1); !reflect.DeepEqual(got, []string{"a"}) {
		t.Errorf("unstage reversed range = %v, want [a]", got)
	}
	if got := StageSplice(old, nil, false, -5, 99); len(got) != 0 {
		t.Errorf("unstage clamped to all = %v, want empty", got)
	}
	if got := StageSplice(nil, nil, false, 0, 0); len(got) != 0 {
		t.Errorf("unstage empty old side = %v", got)
	}
}

func TestRevertSpliceEdges(t *testing.T) {
	old := []string{"a", "b"}
	next := []string{"a", "X", "b"}
	if got := RevertSplice(old, next, true, 9, 8); !reflect.DeepEqual(got, next) {
		t.Errorf("revert outside range = %v, want %v", got, next)
	}
	if got := RevertSplice(old, nil, true, 0, 0); len(got) != 0 {
		t.Errorf("revert empty new side = %v", got)
	}
	if got := RevertSplice([]string{"a", "b"}, []string{"a"}, false, -5, 99); !reflect.DeepEqual(got, []string{"a", "b"}) {
		t.Errorf("revert old-side clamped all = %v, want [a b]", got)
	}
	if got := RevertSplice(old, old, true, 0, 1); !reflect.DeepEqual(got, old) {
		t.Errorf("revert identical sides = %v, want %v", got, old)
	}
}
