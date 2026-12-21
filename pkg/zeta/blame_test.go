package zeta

import (
	"testing"

	"github.com/antgroup/hugescm/modules/plumbing"
)

// TestBlame is a developer-machine smoke check against a local checkout of
// the zeta repository itself. It must SKIP loudly when that fixture is
// absent (CI, any other contributor) instead of silently passing, and it
// does not replace the attribution regression coverage: see
// TestBlameAttribution, which builds its own repository in a temp dir.
func TestBlame(t *testing.T) {
	const worktree = "/private/tmp/hugescm-dev"
	r, err := Open(t.Context(), &OpenOptions{Worktree: worktree})
	if err != nil {
		t.Skipf("open local fixture %s: %v (developer-only smoke test)", worktree, err)
	}
	defer r.Close() // nolint

	cc, err := r.odb.Commit(t.Context(), plumbing.NewHash("4b2982c5c8835dfc3c1a8d0eddca9100e1aee1b7e7b9da44160bc9de99aa0b77"))
	if err != nil {
		t.Fatalf("open commit: %v", err)
	}
	b, err := Blame(t.Context(), cc, "pkg/zeta/worktree_diff.go")
	if err != nil {
		t.Fatalf("blame: %v", err)
	}
	if len(b.Lines) == 0 {
		t.Fatal("blame result has no lines")
	}
}
