package serow

import "testing"

// TestTermSearchFloatWidthFitsPane pins the find bar inside narrow panes:
// it shrinks with the paper instead of overhanging the left edge, and
// keeps its preferred width when the pane is wide.
func TestTermSearchFloatWidthFitsPane(t *testing.T) {
	sz := sizes()
	if got := termSearchFloatWidth(0, sz); got != termSearchFindW {
		t.Errorf("unmeasured width = %v, want %v", got, termSearchFindW)
	}
	if got := termSearchFloatWidth(800, sz); got != termSearchFindW {
		t.Errorf("wide pane width = %v, want %v", got, termSearchFindW)
	}
	if got := termSearchFloatWidth(200, sz); got != 200-2*sz.Mid {
		t.Errorf("narrow pane width = %v, want %v", got, 200-2*sz.Mid)
	}
	if got := termSearchFloatWidth(20, sz); got != 0 {
		t.Errorf("tiny pane width = %v, want 0", got)
	}
}
