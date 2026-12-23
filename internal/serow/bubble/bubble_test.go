// Copyright ©️ Ant Group. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package bubble

import (
	"fmt"
	"math"
	"reflect"
	"testing"

	"github.com/antgroup/hugescm/internal/serow/git"
	"github.com/antgroup/hugescm/modules/strengthen"
)

func bubbleTestNode(name string, bytes int64, dirs []*git.DiagnosticMapNode, files []*git.DiagnosticMapFile) *git.DiagnosticMapNode {
	return &git.DiagnosticMapNode{Name: name, Bytes: bytes, Children: dirs, Files: files}
}

// bubbleTestPaths assigns worktree-style paths to nodes.
func bubbleTestPaths(prefix string, node *git.DiagnosticMapNode) {
	for _, kid := range node.Children {
		kid.Path = prefix + kid.Name
		bubbleTestPaths(kid.Path+"/", kid)
	}
	for _, f := range node.Files {
		f.Path = prefix + f.Name
	}
}

func squareBubblePolygon(size float64) Polygon {
	return Polygon{{0, 0}, {size, 0}, {size, size}, {0, size}}
}

func TestBubblePolygonBasics(t *testing.T) { // layout_test.go:16-51
	square := squareBubblePolygon(100)
	if got := polyArea(square); math.Abs(got-10000) > 1e-6 {
		t.Fatalf("area = %v, want 10000", got)
	}
	c := polyCentroid(square)
	if math.Abs(c.X-50) > 1e-9 || math.Abs(c.Y-50) > 1e-9 {
		t.Fatalf("centroid = %v, want (50,50)", c)
	}
	if !polyContains(square, Point{10, 90}) || polyContains(square, Point{110, 50}) {
		t.Fatal("contains wrong")
	}
	if got := polyArea(polyInset(square, 10)); math.Abs(got-6400) > 1e-6 {
		t.Fatalf("inset 10 area = %v, want 6400", got)
	}
	if p := polyInset(square, 60); len(p) != 0 {
		t.Fatalf("inset 60 should be empty, got %d corners", len(p))
	}
	soft := softenPoly(square, 12, 3)
	if a := polyArea(soft); !(a > 9300 && a <= 10000) {
		t.Fatalf("softened area = %v, want in (9300, 10000]", a)
	}
	if len(soft) <= len(square) {
		t.Fatalf("soften should add corners: %d vs %d", len(soft), len(square))
	}
}

func TestBubblePowerDiagramSplitsEvenly(t *testing.T) { // layout_test.go:39-49
	region := squareBubblePolygon(100)
	cells := powerCells([]Point{{25, 50}, {75, 50}}, []float64{0, 0}, region)
	if len(cells) != 2 || polyArea(cells[0]) == 0 || polyArea(cells[1]) == 0 {
		t.Fatalf("cells empty")
	}
	if math.Abs(polyArea(cells[0])-5000) > 1e-6 || math.Abs(polyArea(cells[1])-5000) > 1e-6 {
		t.Fatalf("areas = %v, %v want 5000 each", polyArea(cells[0]), polyArea(cells[1]))
	}
}

func TestBubbleSquarifyMatchesShares(t *testing.T) { // layout_test.go:51-63
	values := []float64{6, 6, 4, 3, 2, 2, 1}
	rects := squarify(values, Rect{0, 0, 600, 400})
	total := sum(values)
	for i, r := range rects {
		want := values[i] / total * 240000
		if math.Abs(r.W*r.H-want) >= 1 {
			t.Fatalf("rect %d area %v, want ~%v", i, r.W*r.H, want)
		}
		if r.MinX() < -0.01 || r.MinY() < -0.01 || r.MaxX() > 600.01 || r.MaxY() > 400.01 {
			t.Fatalf("rect %d outside region: %+v", i, r)
		}
	}
}

func TestBubbleAreasMatchTheirSizes(t *testing.T) { // layout_test.go:65-96
	counts := []int{2, 5, 12, 26}
	for _, count := range counts {
		sizes := make([]float64, count)
		for i := range sizes {
			sizes[i] = 1000/float64((i+1)*(i+1)) + 3
		}
		region := roundedRectPoly(Rect{0, 0, 900, 600}, 40, 8)
		cells := ordered(sizes, region)
		if len(cells) != count {
			t.Fatalf("count %d: got %d cells", count, len(cells))
		}
		regionArea := polyArea(region)
		total := sum(sizes)
		covered := 0.0
		for i, cell := range cells {
			area := polyArea(cell)
			if area <= 0 {
				t.Fatalf("count %d, cell %d has zero area", count, i)
			}
			covered += area
			share := sizes[i] / total
			if share > 0.01 && math.Abs(area/regionArea-share)/share >= 0.03 {
				t.Fatalf("count %d, cell %d area error: %v vs share %v", count, i, area, share*regionArea)
			}
		}
		if math.Abs(covered-regionArea)/regionArea >= 1e-6 {
			t.Fatalf("count %d: coverage %v, region %v", count, covered, regionArea)
		}
	}
}

func TestBubbleLargerNeverSmaller(t *testing.T) { // layout_test.go:97-109
	region := roundedRectPoly(Rect{0, 0, 900, 600}, 40, 8)
	sizes := []float64{274, 230, 191, 63.5, 44.8, 17.4, 16.9, 16.6, 16.6, 12.7, 11.6, 10.4, 8.9, 8.3}
	areas := make([]float64, len(sizes))
	for i, cell := range ordered(sizes, region) {
		areas[i] = polyArea(cell)
	}
	for i := 1; i < len(areas); i++ {
		if sizes[i-1] > sizes[i]*1.05 && !(areas[i-1] > areas[i]) {
			t.Fatalf("size %v (cell %d) not larger than %v (cell %d)", sizes[i-1], i-1, sizes[i], i)
		}
	}
}

func TestBubbleFollowsReadingOrder(t *testing.T) { // layout_test.go:111-120
	region := roundedRectPoly(Rect{0, 0, 900, 600}, 40, 8)
	sizes := make([]float64, 14)
	for i := range sizes {
		sizes[i] = 1000/float64((i+1)*(i+1)) + 3
	}
	cells := ordered(sizes, region)
	first, last := polyCentroid(cells[0]), polyCentroid(cells[13])
	if first.X+first.Y >= last.X+last.Y {
		t.Fatalf("reading order broken: first %v, last %v", first, last)
	}
}

// testOverlap checks sibling cell interiors are disjoint.
func testOverlap(t *testing.T, a, b Polygon, label string) {
	t.Helper()
	const hair = 0.5
	for _, shape := range []struct{ in, out Polygon }{
		{polyInset(a, hair), b},
		{polyInset(b, hair), a},
	} {
		if len(shape.in) < 3 {
			continue
		}
		for _, corner := range shape.in {
			if polyContains(shape.out, corner) {
				t.Fatalf("%s: siblings overlap, corner %v inside the other", label, corner)
			}
		}
	}
}

func TestBubbleSceneTwoChildrenEnclosed(t *testing.T) {
	root := bubbleTestNode("root", 1000,
		[]*git.DiagnosticMapNode{bubbleTestNode("big", 600, nil, nil), bubbleTestNode("small", 400, nil, nil)}, nil)
	bubbleTestPaths("", root)
	scene := BuildScene(root, "", Rect{0, 0, 900, 600})
	if len(scene.Top) != 2 {
		t.Fatalf("top = %d cells, want 2", len(scene.Top))
	}
	region := roundedRectPoly(Rect{1, 1, 898, 598}, 30, 8)
	for _, index := range scene.Top {
		cell := scene.Cells[index]
		if cell.Level != 1 {
			t.Fatalf("cell %s at level %d, want 1", cell.Name, cell.Level)
		}
		for _, corner := range cell.Raw {
			if !polyContains(region, corner) {
				t.Fatalf("cell %s corner %v outside region", cell.Name, corner)
			}
		}
		box := polyBounds(cell.Raw)
		if box.MinX() < -0.01 || box.MinY() < -0.01 || box.MaxX() > 900.01 || box.MaxY() > 600.01 {
			t.Fatalf("cell %s box %+v outside region", cell.Name, box)
		}
	}
	testOverlap(t, scene.Cells[scene.Top[0]].Raw, scene.Cells[scene.Top[1]].Raw, "top level")
}

// hierarchyScene builds a four-directory standing tree.
func hierarchyScene(t *testing.T, size Rect) *Scene {
	t.Helper()
	leaves := func(tag string, base int64, count int) []*git.DiagnosticMapNode {
		out := make([]*git.DiagnosticMapNode, 0, count)
		for i := range count {
			out = append(out, bubbleTestNode(tag+"-"+string(rune('a'+i)), base*int64(count-i), nil, nil))
		}
		return out
	}
	nested := func(name string, bytes int64, tag string, base int64, leafCount int) *git.DiagnosticMapNode {
		return bubbleTestNode(name, bytes, leaves(tag, base, leafCount), nil)
	}
	root := bubbleTestNode("root", 4, // bytes field is only the naming input here; children carry the real ones
		[]*git.DiagnosticMapNode{
			bubbleTestNode("assets", 400,
				[]*git.DiagnosticMapNode{
					nested("asset-a", 120, "deep", 40, 3), // 120/80/40 leaves → nests a third level
					nested("asset-b", 110, "wide", 20, 4), // 80/60/40/20 leaves → nests a third level
					bubbleTestNode("asset-c", 90, nil, nil),
					bubbleTestNode("asset-d", 80, nil, nil),
				}, nil),
			bubbleTestNode("build", 200,
				[]*git.DiagnosticMapNode{
					bubbleTestNode("bld-a", 80, nil, nil),
					bubbleTestNode("bld-b", 60, nil, nil),
				}, nil),
			bubbleTestNode("docs", 200, nil, nil),
			bubbleTestNode("src", 100, nil, nil),
		},
		[]*git.DiagnosticMapFile{
			{Name: "README.md", Size: 10},
			{Name: "one.tmp", Size: 3}, // below the 0.4% top share → folds into the bucket
			{Name: "two.tmp", Size: 3},
		})
	bubbleTestPaths("", root)
	scene := BuildScene(root, "", size)
	if scene == nil || len(scene.Top) == 0 {
		t.Fatalf("scene empty (top=%d)", len(scene.Top))
	}
	return scene
}

func TestBubbleSceneHierarchyInvariants(t *testing.T) {
	scene := hierarchyScene(t, Rect{0, 0, 900, 600})

	inside := func(parent, child Polygon, label string) {
		t.Helper()
		if len(child) < 3 {
			t.Fatalf("%s: degenerate child polygon", label)
		}
		for _, corner := range child {
			if !polyContains(parent, corner) {
				t.Fatalf("%s: child corner %v outside parent (spec: child cells sit inside their parent's region)", label, corner)
			}
		}
	}

	checkedNested, checkedTriple := 0, 0
	for _, top := range scene.Top {
		parent := scene.Cells[top]
		for _, childIdx := range parent.Children {
			child := scene.Cells[childIdx]
			if child.Parent != top {
				t.Fatalf("child %s parent link %d, want %d", child.Name, child.Parent, top)
			}
			inside(parent.Raw, child.Raw, child.Name)
			for _, siblingIdx := range parent.Children {
				if siblingIdx <= childIdx {
					continue
				}
				testOverlap(t, child.Raw, scene.Cells[siblingIdx].Raw, child.Name+"/"+scene.Cells[siblingIdx].Name)
			}
			if child.Level == 3 && child.Label != nil && child.Label.Size != "" {
				t.Fatalf("third level draws a size line on %s (spec §11.3: labels only)", child.Name)
			}
			checkedNested++
			if child.Level == 2 && len(child.Children) > 0 {
				checkedTriple++
			}
		}
	}
	if checkedNested < 6 {
		t.Fatalf("only %d nested cells checked, tree too flat", checkedNested)
	}
	if checkedTriple == 0 {
		t.Fatal("no third level materialized; size the fixture tree bigger")
	}
}

func TestBubbleHitChainDepth(t *testing.T) {
	scene := hierarchyScene(t, Rect{0, 0, 900, 600})
	innerHits, topCells, grandHits := 0, 0, 0
	for _, top := range scene.Top {
		topCells++
		for _, childIdx := range scene.Cells[top].Children {
			child := scene.Cells[childIdx]
			chain := scene.Hit(child.Center)
			// a child center can sit inside one of ITS children (inner cells tile the
			// parent) — so the chain must root at the top and CONTAIN the child.
			ilm := -1
			for pos, idx := range chain {
				if idx == childIdx {
					ilm = pos
					break
				}
			}
			if len(chain) < 2 || chain[0] != top || ilm < 0 {
				t.Fatalf("hit(%v) = %v, want chain rooted at %d containing %d", child.Center, chain, top, childIdx)
			}
			innerHits++
			for _, grandIdx := range child.Children {
				grand := scene.Cells[grandIdx]
				chain := scene.Hit(grand.Center)
				if len(chain) != 3 || chain[2] != grandIdx {
					t.Fatalf("hit(%v) = %v, want a three-deep chain ending at %d", grand.Center, chain, grandIdx)
				}
				grandHits++
			}
		}
	}
	if innerHits == 0 || topCells == 0 || grandHits == 0 {
		t.Fatalf("scene too flat: %d top cells, %d inner hits, %d grand hits", topCells, innerHits, grandHits)
	}
	if chain := scene.Hit(Point{-40, -40}); chain != nil {
		t.Fatalf("hit outside region = %v, want nil", chain)
	}
	if chain := scene.Hit(polyCentroid(roundedRectPoly(Rect{1, 1, 898, 598}, 30, 8))); chain == nil {
		t.Fatal("hit at region center misses everything")
	}
	// deepestCell picks the zoom target by depth.
	assets := scene.Cells[scene.Top[0]]
	if assets.Name != "assets" {
		t.Fatalf("first top cell %s, want assets (fixture is size-desc)", assets.Name)
	}
	deepest := scene.DeepestCell(assets.Path)
	if deepest < 0 || scene.Cells[deepest].Level < 2 {
		t.Fatalf("deepestCell(assets) = index %d level %d, want a nested cell",
			deepest, scene.Cells[deepest].Level)
	}
	if got := scene.DeepestCell("/no/such/path"); got != -1 {
		t.Fatalf("deepestCell of a foreign path = %d, want -1", got)
	}
}

func TestBubbleSceneDeterminism(t *testing.T) {
	sceneA := hierarchyScene(t, Rect{0, 0, 900, 600})
	sceneB := hierarchyScene(t, Rect{0, 0, 900, 600})
	if !reflect.DeepEqual(sceneA, sceneB) {
		t.Fatal("two runs of the same scene disagree")
	}
}

func TestBubbleDegenerateInputs(t *testing.T) {
	region := roundedRectPoly(Rect{0, 0, 900, 600}, 30, 8)

	// nil tree and empty folders: no cells, never a panic
	if scene := BuildScene(nil, "", Rect{0, 0, 900, 600}); len(scene.Cells) != 0 {
		t.Fatal("nil tree gave cells")
	}
	if scene := BuildScene(bubbleTestNode("root", 0, nil, nil), "", Rect{0, 0, 900, 600}); len(scene.Cells) != 0 {
		t.Fatal("empty folder gave cells")
	}

	// one child: ordered hands back the whole region (squarify.go:122-124)
	one := ordered([]float64{42}, region)
	if len(one) != 1 || math.Abs(polyArea(one[0])-polyArea(region)) > 1e-6 {
		t.Fatalf("one child = %d cells, area delta %v", len(one), polyArea(one[0])-polyArea(region))
	}
	solo := BuildScene(bubbleTestNode("root", 42,
		[]*git.DiagnosticMapNode{bubbleTestNode("only", 42, nil, nil)}, nil), "", Rect{0, 0, 900, 600})
	if len(solo.Top) != 1 {
		t.Fatalf("single-child scene has %d top cells", len(solo.Top))
	}

	// equal sizes: the press-fit must land them near-identical
	equal := ordered([]float64{100, 100, 100, 100, 100, 100, 100, 100}, region)
	worst, best := 0.0, math.Inf(1)
	for _, cell := range equal {
		a := polyArea(cell)
		worst, best = math.Max(worst, a), math.Min(best, a)
	}
	if worst/best > 1.05 {
		t.Fatalf("equal sizes spread by %v", worst/best)
	}

	// The minimum share keeps a tiny cell visible at 0.15%.
	tinyCells := ordered([]float64{1e6, 1}, region)
	regArea := polyArea(region)
	if polyArea(tinyCells[1]) < 0.0012*regArea {
		t.Fatalf("tiny cell %v, want ≥ 0.12%% of region %v", polyArea(tinyCells[1]), regArea)
	}
}

func TestBubbleSceneKeepsTinyBucketVisible(t *testing.T) {
	// A tiny stray beside a large dir folds into the small bucket.
	root := bubbleTestNode("root", 1000001,
		[]*git.DiagnosticMapNode{bubbleTestNode("huge", 1000000, nil, nil)},
		[]*git.DiagnosticMapFile{{Name: "stray", Size: 1}})
	bubbleTestPaths("", root)
	scene := BuildScene(root, "", Rect{0, 0, 900, 600})
	found := false
	for _, index := range scene.Top {
		cell := scene.Cells[index]
		if cell.Small {
			found = true
			if polyArea(cell.Raw) < 0.0012*polyArea(roundedRectPoly(Rect{1, 1, 898, 598}, 30, 8)) {
				t.Fatalf("small bucket collapsed to %v px²", polyArea(cell.Raw))
			}
		}
	}
	if !found {
		t.Fatal("the folded bucket never made it to the scene")
	}
}

func TestBubbleCondensedFoldsSmallTail(t *testing.T) { // mapitem.go:261-306 semantics
	standIn := -100
	var items []Entry
	for i := range 20 { // sizes 20…1: entries 20…5 clear the 2% share, the rest fold
		items = append(items, Entry{Path: fmt.Sprintf("e%02d", i), Name: fmt.Sprintf("e%02d", i), Bytes: int64(20 - i)})
	}
	items = append(items, Entry{Path: "zz-ignored", Name: "zz-ignored", Bytes: 3, Ignored: true})
	kept := Condensed(items, 0.02, 16, &standIn)
	if len(kept) != 18 { // 16 kept + one folded bucket, the ignored special rides last
		t.Fatalf("kept %d entries, want 18", len(kept))
	}
	bucketIdx, ignoredIdx := -1, -1
	for i, item := range kept {
		if item.Small && bucketIdx < 0 {
			bucketIdx = i
			if item.Name != "…" {
				t.Fatalf("bucket named %q, want the ellipsis", item.Name)
			}
		}
		if item.Ignored {
			ignoredIdx = i
		}
	}
	if bucketIdx < 0 {
		t.Fatal("no folded bucket")
	}
	if ignoredIdx != len(kept)-1 {
		t.Fatalf("ignored entry at %d of %d, specials ride last", ignoredIdx, len(kept))
	}
	inputSum, keptSum := int64(0), int64(0)
	for _, item := range items {
		if !item.Ignored {
			inputSum += item.Bytes
		}
	}
	for _, item := range kept {
		if !item.Ignored {
			keptSum += item.Bytes
		}
	}
	if keptSum != inputSum {
		t.Fatalf("kept %d bytes vs input %d: bytes leaked in the fold", keptSum, inputSum)
	}
	standIn = -100 // the bucket's standIn identity differs otherwise, by design
	if again := Condensed(items, 0.02, 16, &standIn); !reflect.DeepEqual(kept, again) {
		t.Fatal("condensed is not deterministic")
	}
}

func TestBubbleDeepToneKeepsAncestorSlot(t *testing.T) { // tone inheritance
	scene := hierarchyScene(t, Rect{0, 0, 900, 600})
	sawFamily, sawSmall, sawNested := false, false, false
	for _, index := range scene.Top {
		parent := scene.Cells[index]
		switch {
		case parent.Small:
			if parent.Tone.Role != RoleSmall {
				t.Fatalf("bucket tone role %d, want small", parent.Tone.Role)
			}
			sawSmall = true
		case parent.Ignored:
			if parent.Tone.Role != RoleHidden {
				t.Fatalf("ignored tone role %d, want hidden", parent.Tone.Role)
			}
		default:
			if parent.Tone.Role != RoleFamily {
				t.Fatalf("family tone role %d, want family", parent.Tone.Role)
			}
			sawFamily = true
		}
		for _, childIdx := range parent.Children {
			child := scene.Cells[childIdx]
			if child.Tone.Family != parent.Tone.Family {
				t.Fatalf("%s tone family %d, ancestor %d (§11.4: deep keeps slot)",
					child.Name, child.Tone.Family, parent.Tone.Family)
			}
			if math.Abs(child.Tone.Lightness-parent.Tone.Lightness) > 0.062+1e-9 {
				t.Fatalf("%s lightness drift %v exceeds InnerShifts range",
					child.Name, math.Abs(child.Tone.Lightness-parent.Tone.Lightness))
			}
			if child.Tone.Chroma > parent.Tone.Chroma+1e-9 {
				t.Fatalf("%s chroma %v above ancestor %v", child.Name, child.Tone.Chroma, parent.Tone.Chroma)
			}
			if !child.Small {
				sawNested = true
			}
		}
	}
	if !sawFamily || !sawSmall || !sawNested {
		t.Fatalf("fixture too thin: family %v, small %v, nested %v", sawFamily, sawSmall, sawNested)
	}
}

func TestBubbleOKColorRainbowSanity(t *testing.T) { // theme_format.go:16-38 port
	r, g, b := (OKColor{L: 0.5, C: 0, H: 0}).RGB()
	for _, ch := range []float64{r, g, b} {
		if math.Abs(ch-0.38857) > 1e-3 {
			t.Fatalf("neutral gray channel %v, want ≈0.38857", ch)
		}
	}
	r2, g2, b2 := (OKColor{L: 0.9, C: 0, H: 0}).RGB()
	if !(r2 > r && g2 > g && b2 > b) {
		t.Fatalf("lightness up should lift every channel: (%v,%v,%v) vs (%v,%v,%v)", r2, g2, b2, r, g, b)
	}
	for _, ch := range []float64{r2, g2, b2} {
		if ch < 0 || ch > 1 {
			t.Fatalf("channel %v out of 0…1", ch)
		}
	}
	// Fill resolves the family wrap and clamps like the theme.
	theme := &Theme{
		Families: []OKColor{{0.7, 0.06, 238}},
		Hidden:   OKColor{0.3, 0.03, 252},
		Small:    OKColor{0.33, 0.03, 252},
	}
	fill := theme.Fill(MakeTone(RoleFamily, 7)) // 7 % 1 = 0 → the one slot
	if math.Abs(fill.L-0.7) > 1e-9 {
		t.Fatalf("family wrap lost the slot: %+v", fill)
	}
	if deep := theme.Fill(MakeTone(RoleFamily, 0).shifted(-2, 0, 1)); deep.L != 0.08 {
		t.Fatalf("lightness floor should clamp to 0.08, got %v", deep.L)
	}
}

func TestBubbleFormatSize(t *testing.T) { // the ONE size voice: labels = the panel's formatter
	lab := fitLabel("video.mp4", 4727, roundedRectPoly(Rect{W: 300, H: 120}, 12, 8), Point{X: 150, Y: 60}, 1, labelSizes(1, 300*120))
	if lab == nil || lab.Size != strengthen.FormatSize(4727) {
		got := "<nil>"
		if lab != nil {
			got = lab.Size
		}
		t.Fatalf("map label voice drifted: %q != %q", got, strengthen.FormatSize(4727))
	}
}

// bubble300Children builds the 300-directory fixture that exercises the
// condensation budget.
func bubble300Children() *git.DiagnosticMapNode {
	var kids []*git.DiagnosticMapNode
	total := int64(0)
	for i := range 300 {
		size := int64(100000 / (i + 1))
		total += size
		var leaves []*git.DiagnosticMapNode
		if i < 22 { // only the ones that survive the top condense get inner children
			for j := range 8 {
				leaves = append(leaves, bubbleTestNode(fmt.Sprintf("s%02d-%02d", i, j), size/10, nil, nil))
			}
		}
		kids = append(kids, bubbleTestNode(fmt.Sprintf("d%03d", i), size, leaves,
			[]*git.DiagnosticMapFile{{Name: "f.go", Size: 50}}))
	}
	root := bubbleTestNode("root", total, kids, nil)
	bubbleTestPaths("", root)
	return root
}

func TestBubbleSceneBuilds300Children(t *testing.T) {
	root := bubble300Children()
	scene := BuildScene(root, "", Rect{0, 0, 900, 600})
	if len(scene.Top) < 20 {
		t.Fatalf("only %d top cells for 300 children", len(scene.Top))
	}
	nested := 0
	for i := range scene.Cells {
		nested += len(scene.Cells[i].Children)
	}
	if nested < 40 {
		t.Fatalf("only %d nested cells for the 22 subdivided folders", nested)
	}
}

// BenchmarkBubbleSceneBuilds300Children keeps the build cost visible
// without making ordinary CI depend on a wall-clock threshold.
func BenchmarkBubbleSceneBuilds300Children(b *testing.B) {
	root := bubble300Children()
	b.ReportAllocs()
	for b.Loop() {
		_ = BuildScene(root, "", Rect{0, 0, 900, 600})
	}
}

// TestBubbleHotFloor pins the absolute and relative size floors.
func TestBubbleHotFloor(t *testing.T) {
	standIn := 0
	mk := func(name string, kb int64) Entry {
		return Entry{Path: name, Name: name, Bytes: kb << 10}
	}
	// A 2 MiB file beside three 512 KiB ones in an 8 GiB folder — the
	// share of every entry is negligible (0.02%), the absolute floor is
	// the only thing that keeps the big file standing.
	sibling := Entry{Path: "huge.bin", Name: "huge.bin", Bytes: 8 << 30}
	kids := Condensed([]Entry{
		sibling, mk("video.mp4", 2048), mk("a.bin", 512), mk("b.bin", 512), mk("c.bin", 512),
	}, 0.32, 9, &standIn)
	var hasVideo bool
	for _, k := range kids {
		if !k.Small && k.Name == "video.mp4" {
			hasVideo = true
		}
	}
	if !hasVideo {
		t.Fatalf("absolute floor must rescue video.mp4 despite 0.02%% share, kept %v", kids)
	}
	// A uniform small-file folder (the source-tree case): the share
	// floor keeps the mosaic — nothing collapses to a lone "…".
	kids = Condensed([]Entry{
		mk("main.go", 30), mk("util.go", 20), mk("tiny.go", 1),
	}, 0.32, 9, &standIn)
	if len(kids) < 2 {
		t.Fatalf("uniform small folder keeps its mosaic, got %d cells", len(kids))
	}
	for _, k := range kids {
		if !k.Small && k.Name == "…" {
			t.Fatalf("uniform small folder must not collapse into a bucket")
		}
	}
}
