package crane

import (
	"testing"

	"github.com/antgroup/hugescm/internal/crane/git"
)

func TestLayoutGraphLaneReuse(t *testing.T) {
	// A root frees its lane and the next tip claims the freed lane 0.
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
		t.Errorf("lanes = %d/%d, want 1 throughout (no widening)", g[0].lanes, g[2].lanes)
	}
	// A claimed free slot starts its line AT the dot: nothing above it.
	if g[2].topHashes[0] != "" {
		t.Errorf("Q's fresh lane carries a stub above the dot (top %q)", g[2].topHashes[0])
	}
}

func TestLayoutGraphDiamondZombie(t *testing.T) {
	rows := []git.CommitRow{
		{Hash: "M", Parents: []string{"A", "B"}},
		{Hash: "B", Parents: []string{"Z"}},
		{Hash: "A", Parents: []string{"Z"}},
		{Hash: "Z"},
	}
	g := layoutGraph(rows)
	if g[3].lane != 0 && g[3].lane != 1 {
		t.Fatalf("Z landed on lane %d; the merge's children claim 0 and 1", g[3].lane)
	}
	reclaimed := 0
	for _, r := range g {
		reclaimed += len(r.dead)
	}
	if reclaimed != 2 {
		t.Errorf("the walk freed %d slots, want both of the diamond's two", reclaimed)
	}
	// Every hash drops out, so a later tip reopens lane 0.
	rows = append(rows, git.CommitRow{Hash: "T", Parents: []string{"T0"}}, git.CommitRow{Hash: "T0"})
	g = layoutGraph(rows)
	if g[4].lane != 0 {
		t.Errorf("the post-diamond tip claimed lane %d, want the recycled slot 0", g[4].lane)
	}
	if g[4].lanes > 2 {
		t.Errorf("lanes = %d, want ≤2 after the diamond closed", g[4].lanes)
	}
}

func TestLayoutGraphMergeParents(t *testing.T) { // Two merges sharing the first parent; the second merge's extra
	// parent must still join its lane — the review's finding 5.
	rows := []git.CommitRow{
		{Hash: "M2", Parents: []string{"A", "C"}},
		{Hash: "M1", Parents: []string{"A", "B"}},
		{Hash: "C", Parents: []string{"A"}},
		{Hash: "B", Parents: []string{"A"}},
		{Hash: "A", Parents: nil},
	}
	g := layoutGraph(rows)
	// B keeps M1's second-parent edge; M1's own slot dies.
	m1 := g[1]
	if len(m1.links) != 2 {
		t.Fatalf("M1 links = %v, want the first parent plus B", m1.links)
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
	// The root's column dies.
	root := g[4]
	if len(root.dead) != 1 {
		t.Errorf("root dead lanes = %v", root.dead)
	}
}
