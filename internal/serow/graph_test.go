package serow

// graph_test.go pins the commit graph row layout and lane recycling.

import (
	"testing"

	"github.com/antgroup/hugescm/internal/serow/git"
)

func TestLayoutGraphLaneReuse(t *testing.T) {
	rows := []git.CommitRow{
		{Hash: "R", Parents: []string{"P"}},
		{Hash: "P"},
		{Hash: "Q", Parents: []string{"Q0"}},
		{Hash: "Q0"},
	}
	g := layoutGraph(rows)
	if g[2].lane != 0 {
		t.Errorf("Q claimed lane %d, want the recycled slot 0", g[2].lane)
	}
	if g[0].lanes != 1 || g[2].lanes != 1 {
		t.Errorf("lanes = %d/%d, want 1 throughout", g[0].lanes, g[2].lanes)
	}
	if g[2].topHashes[0] != "" {
		t.Errorf("fresh lane carries a stub above the dot: %q", g[2].topHashes[0])
	}
}

func TestLayoutGraphDiamond(t *testing.T) {
	rows := []git.CommitRow{
		{Hash: "M", Parents: []string{"A", "B"}},
		{Hash: "B", Parents: []string{"Z"}},
		{Hash: "A", Parents: []string{"Z"}},
		{Hash: "Z"},
	}
	g := layoutGraph(rows)
	if g[3].lane != 0 && g[3].lane != 1 {
		t.Fatalf("Z landed on lane %d; children claim 0 and 1", g[3].lane)
	}
	reclaimed := 0
	for _, r := range g {
		reclaimed += len(r.dead)
	}
	if reclaimed != 2 {
		t.Errorf("walk freed %d slots, want 2", reclaimed)
	}
	rows = append(rows, git.CommitRow{Hash: "T", Parents: []string{"T0"}}, git.CommitRow{Hash: "T0"})
	g = layoutGraph(rows)
	if g[4].lane != 0 {
		t.Errorf("post-diamond tip claimed lane %d, want 0", g[4].lane)
	}
	if g[4].lanes > 2 {
		t.Errorf("lanes = %d, want <= 2 after the diamond closed", g[4].lanes)
	}
}

func TestLayoutGraphMergeParents(t *testing.T) {
	rows := []git.CommitRow{
		{Hash: "M2", Parents: []string{"A", "C"}},
		{Hash: "M1", Parents: []string{"A", "B"}},
		{Hash: "C", Parents: []string{"A"}},
		{Hash: "B", Parents: []string{"A"}},
		{Hash: "A"},
	}
	g := layoutGraph(rows)
	m1 := g[1]
	if len(m1.links) != 2 {
		t.Fatalf("M1 links = %v, want first parent plus B", m1.links)
	}
	found := false
	for _, l := range m1.links {
		if g[3].lane == l || g[3].lane == m1.lane {
			found = found || l != -1
		}
	}
	if !found {
		t.Errorf("M1 links %v do not reach B's lane %d", m1.links, g[3].lane)
	}
	if len(g[4].dead) != 1 {
		t.Errorf("root dead lanes = %v, want 1", g[4].dead)
	}
}

func TestGraphWidth(t *testing.T) {
	rows := []git.CommitRow{
		{Hash: "M", Parents: []string{"A", "B"}},
		{Hash: "A", Parents: []string{"R"}},
		{Hash: "B", Parents: []string{"R"}},
		{Hash: "R"},
	}
	g := layoutGraph(rows)
	if g[0].lanes != 2 {
		t.Errorf("merge graph width = %d, want 2", g[0].lanes)
	}
	if got := graphWidth(nil); got != 0 {
		t.Errorf("empty graph width = %d, want 0", got)
	}
}
