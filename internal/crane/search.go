package crane

// search.go holds the search model: limits, hit/plan shapes and the
// source interface. The runner and the replace plan live in
// search_run.go; the float renders in internal/crane/ui/overlays.

import (
	"context"
	"time"

	rgsearch "github.com/antgroup/hugescm/internal/crane/search"
)

const (
	searchRowsVisible = ccRowsVisible
	searchCap         = 200 // display rows; the scan keeps more
	searchScanCap     = rgsearch.DefaultMaxHits
	// A replace re-runs the search with a wider cap, and refuses rather
	// than rewrite a slice it cannot count.
	searchReplaceCap = 5000
	searchDebounce   = 180 * time.Millisecond
	// A target file larger than this is searched but never rewritten.
	searchReplaceMaxBytes = 8 << 20
	searchHistoryMax      = 20
)

// searchSpan is a byte range of a match inside a hit's text.
type searchSpan struct{ Start, End int }

// searchHit is one matched line in editor coordinates.
type searchHit struct {
	Path  string
	Line  int // zero-based
	Col   int // byte column of the first match
	Text  string
	Spans []searchSpan
}

// searchOptions narrows one scan.
type searchOptions struct {
	max              int
	include, exclude string
	match            rgsearch.MatchOptions
}

// searchSource is the search seam. Tests replace it; production runs
// ripgrep.
type searchSource interface {
	Ready() (note, hint string, ok bool)
	Search(ctx context.Context, root, query string, opt searchOptions) ([]searchHit, bool, error)
}

type rgSearchSource struct{}

// searchLanding is a background search's answer, drained on the frame.
type searchLanding struct {
	gen    uint64
	query  string
	hits   []searchHit
	capped bool
	err    error
}

// searchPlan is a counted replace waiting for its confirmation. The
// match rule is frozen at counting time, so a toggle after the count
// cannot make the writer rewrite a different set than the dialog named.
type searchPlan struct {
	query, replacement string
	match              rgsearch.MatchOptions
	hits               []searchHit
}

// searchPlanLanding is the counted replace's answer.
type searchPlanLanding struct {
	gen    uint64
	plan   *searchPlan
	capped bool
	err    error
}

// searchReplaceResult is the writer's answer: what it rewrote, and the
// new text for each target that had an open editor.
type searchReplaceResult struct {
	gen        uint64
	root       string
	matches    int
	files      int
	path       string // the single replace's target
	single     bool
	contents   map[string]string
	failedPath string
	err        error
}
