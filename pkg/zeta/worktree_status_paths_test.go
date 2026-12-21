// SPDX-License-Identifier: Apache-2.0

package zeta

import (
	"slices"
	"testing"
)

func TestStatusPathScope(t *testing.T) {
	scope, full := statusPathScope([]string{"a.txt", "sub//b.txt", "a.txt"})
	if full {
		t.Fatalf("scope fell back to the full tree")
	}
	if want := []string{"a.txt", "sub/b.txt"}; !slices.Equal(scope, want) {
		t.Fatalf("scope = %v, want %v", scope, want)
	}

	for _, paths := range [][]string{nil, {}, {"."}, {"a/../../b"}, {"/abs/x"}} {
		if _, full := statusPathScope(paths); !full {
			t.Errorf("statusPathScope(%v) did not fall back to the full tree", paths)
		}
	}
}

func TestPathInScope(t *testing.T) {
	scope := []string{"a.txt", "sub"}
	for _, name := range []string{"a.txt", "sub", "sub/b.txt", "sub/deep/c.txt"} {
		if !pathInScope(name, scope) {
			t.Errorf("pathInScope(%q) = false, want true", name)
		}
	}
	for _, name := range []string{"a.txt.bak", "subway/x", "b.txt", "sub2"} {
		if pathInScope(name, scope) {
			t.Errorf("pathInScope(%q) = true, want false", name)
		}
	}
}
