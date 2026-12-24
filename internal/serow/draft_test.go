package serow

// draft_test.go pins the hot-exit draft budget.

import (
	"strings"
	"testing"

	"github.com/antgroup/hugescm/internal/session"
)

func TestDraftFits(t *testing.T) {
	var budget int
	if !draftFits("abc", &budget) || budget != 3 {
		t.Errorf("first draft: budget = %d, want 3", budget)
	}

	// One draft may not exceed the per-buffer cap.
	over := strings.Repeat("x", session.MaxDraftBytes+1)
	budget = 0
	if draftFits(over, &budget) || budget != 0 {
		t.Errorf("oversized draft accepted; budget = %d", budget)
	}

	// The session total cap rejects the draft that would cross it and
	// leaves the budget untouched.
	budget = session.MaxDraftTotal - 1
	if !draftFits("x", &budget) || budget != session.MaxDraftTotal {
		t.Errorf("exact total: budget = %d, want %d", budget, session.MaxDraftTotal)
	}
	if draftFits("x", &budget) || budget != session.MaxDraftTotal {
		t.Errorf("over-total draft accepted; budget = %d", budget)
	}

	budget = session.MaxDraftTotal - 1
	if draftFits("xy", &budget) || budget != session.MaxDraftTotal-1 {
		t.Errorf("draft crossing total accepted; budget = %d", budget)
	}
}
