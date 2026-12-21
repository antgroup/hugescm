package diagnostics

import (
	"testing"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"github.com/antgroup/hugescm/internal/serow/bubble"
	"github.com/antgroup/hugescm/internal/serow/git"
)

// TestLabelInkQuadrants exercises the anchor mapping directly: pale
// (oklch L≥0.55) and deep (L<0.55) fills against both appearances.
func TestLabelInkQuadrants(t *testing.T) {
	pale := s.Hex("#99bfe6") // the light map's family fill the finder measured (L 0.791)
	deep := s.Hex("#2050a0")
	if lp := bubble.OKColorFromStyle(pale).L; lp < 0.55 {
		t.Fatalf("pale fixture L=%.3f < 0.55 — fixture left the quadrant", lp)
	}
	if ld := bubble.OKColorFromStyle(deep).L; ld >= 0.55 {
		t.Fatalf("deep fixture L=%.3f ≥ 0.55 — fixture left the quadrant", ld)
	}
	lightTk, darkTk := testTheme(false), testTheme(true)
	// Written out rather than table-driven over a local struct: the
	// four quadrants are the contract.
	if got := labelInk(pale, lightTk); got != lightTk.Ink {
		t.Errorf("pale+light: labelInk = %s, want ink %s", gcol(got), gcol(lightTk.Ink))
	}
	if got := labelInk(pale, darkTk); got != darkTk.Sunken {
		t.Errorf("pale+dark: labelInk = %s, want sunken %s", gcol(got), gcol(darkTk.Sunken))
	}
	if got := labelInk(deep, lightTk); got != lightTk.Sunken {
		t.Errorf("deep+light: labelInk = %s, want sunken %s", gcol(got), gcol(lightTk.Sunken))
	}
	if got := labelInk(deep, darkTk); got != darkTk.Ink {
		t.Errorf("deep+dark: labelInk = %s, want ink %s", gcol(got), gcol(darkTk.Ink))
	}
}

func gcol(c s.Color) string {
	return "#" + hex2(c.R) + hex2(c.G) + hex2(c.B)
}

func hex2(v uint8) string {
	const digits = "0123456789abcdef"
	return string([]byte{digits[v>>4], digits[v&0xf]})
}

// TestRectsOverlap pins the label collision margins.
func TestRectsOverlap(t *testing.T) {
	base := ui.Rect{X: 0, Y: 0, W: 10, H: 10}
	cases := []struct {
		other ui.Rect
		want  bool
	}{
		{ui.Rect{X: 9, Y: 0, W: 10, H: 10}, true},    // 1px true overlap
		{ui.Rect{X: 11, Y: 4, W: 10, H: 10}, true},   // 1.4px gap: a kiss
		{ui.Rect{X: 7, Y: 7, W: 10, H: 10}, true},    // corner graze
		{ui.Rect{X: 2, Y: 13, W: 10, H: 10}, false},  // 3px clear below
		{ui.Rect{X: 14, Y: 0, W: 10, H: 10}, false},  // 4px clear right
		{ui.Rect{X: 40, Y: 40, W: 10, H: 10}, false}, // far away
	}
	for i, tc := range cases {
		if got := rectsOverlap(tc.other, []ui.Rect{base}); got != tc.want {
			t.Errorf("case %d: other %v over base %v = %v, want %v", i, tc.other, base, got, tc.want)
		}
	}
}

// TestMapFiguresHelpers checks counts, largest and hot share.
func TestMapFiguresHelpers(t *testing.T) {
	const mb = 1 << 20
	tree := mapTree()

	// File count includes real files recursively, ignored ones included.
	if got := mapCountFiles(tree); got != 5 {
		t.Errorf("mapCountFiles(root) = %d, want 5", got)
	}
	if assets := tree.Children[0]; assets.Name != "assets" || mapCountFiles(assets) != 2 {
		t.Errorf("mapCountFiles(assets) miscounted: %v", assets)
	}
	// The focus walk answers root, child, and nil for missing.
	if n := mapNodeAt(tree, ""); n != tree {
		t.Error("mapNodeAt(root, \"\") walked past the root")
	}
	if n := mapNodeAt(tree, "src"); n != tree.Children[1] {
		t.Errorf("mapNodeAt(src) landed elsewhere: %v", n)
	}
	if n := mapNodeAt(tree, "gone/missing"); n != nil {
		t.Errorf("mapNodeAt(missing) invented a node: %v", n)
	}
	if n := mapNodeAt(nil, ""); n != nil {
		t.Error("mapNodeAt(nil) panicked safe guardian, returned a node")
	}

	// The largest file of the subtree wins.
	f := mapLargestFile(tree)
	if f == nil || f.Path != "build/cache.bin" || f.Size != 100*mb {
		t.Errorf("mapLargestFile(root) = %v, want build/cache.bin at 100MiB", f)
	}
	if f := mapLargestFile(tree.Children[0]); f == nil || f.Path != "assets/video.mp4" {
		t.Errorf("mapLargestFile(assets) = %v, want assets/video.mp4", f)
	}

	// The hot share uses root totals, not the focus.
	share := hotShare(tree)
	if want := float32(296.0 * mb / (346.0 * mb)); share < want-0.0001 || share > want+0.0001 {
		t.Errorf("hotShare(root) = %f, want ~%f", share, want)
	}
	// The zero faces: an empty tree reads 0, no tree reads 0.
	if got := hotShare(&git.DiagnosticMapNode{Name: "empty"}); got != 0 {
		t.Errorf("hotShare(empty) = %f, want 0", got)
	}
	if got := hotShare(nil); got != 0 {
		t.Errorf("hotShare(nil) = %f, want 0", got)
	}
	// The figure's text: a bare zero at rest, one decimal elsewhere.
	if got := hotShareText(0); got != "0%" {
		t.Errorf("hotShareText(0) = %q, want 0%%", got)
	}
	if got := hotShareText(296.0 / 346.0); got != "85.5%" {
		t.Errorf("hotShareText(296/346) = %q, want 85.5%%", got)
	}

	// The folded bucket counts no real file.
	folded := &git.DiagnosticMapNode{
		Name:  "hoard",
		Bytes: 3 * mb,
		Children: []*git.DiagnosticMapNode{
			{Name: git.DiagnosticMapFoldName, Bytes: 2 * mb},
		},
		Files: []*git.DiagnosticMapFile{
			{Name: git.DiagnosticMapFoldName, Size: 2 * mb},
			{Name: "tiny.txt", Size: 12, Path: "hoard/tiny.txt"},
		},
	}
	if got := mapCountFiles(folded); got != 1 {
		t.Errorf("the folded bucket lied about the count: %d, want 1", got)
	}
	if f := mapLargestFile(folded); f == nil || f.Name != "tiny.txt" {
		t.Errorf("the folded bucket's aggregate won as a file: %v", f)
	}
	if got := hotShare(folded); got != 0 {
		t.Errorf("the folded bucket's bytes counted as hot: %f", got)
	}
}

// TestMapFamilyIndex mirrors the scene's family slots.
func TestMapFamilyIndex(t *testing.T) {
	const mb = 1 << 20
	tree := mapTree()
	// Root entries in size order: assets 0, src 1.
	if slot, ok := familyIndex(tree, "assets/video.mp4"); !ok || slot != 0 {
		t.Errorf("assets subtree slot = %d, %v; want 0, true (familyA)", slot, ok)
	}
	if slot, ok := familyIndex(tree, "src/main.go"); !ok || slot != 1 {
		t.Errorf("src subtree slot = %d, %v; want 1, true (familyB)", slot, ok)
	}
	// The ignored ancestor takes no chip.
	if _, ok := familyIndex(tree, "build/cache.bin"); ok {
		t.Error("the ignored ancestor's subtree took a family slot; want none")
	}
	// Not found: a path outside the map, no tree, the root itself.
	if _, ok := familyIndex(tree, "gone/missing"); ok {
		t.Error("a path outside the map took a slot")
	}
	if _, ok := familyIndex(nil, "assets"); ok {
		t.Error("a nil tree took a slot")
	}
	if _, ok := familyIndex(tree, ""); ok {
		t.Error("the root itself took a slot; want none (rows are files)")
	}

	// A root-level file competes for its own slot.
	flat := &git.DiagnosticMapNode{
		Name:  "flat",
		Path:  "",
		Bytes: 292 * mb,
		Children: []*git.DiagnosticMapNode{
			{Name: "assets", Path: "assets", Bytes: 146 * mb, Files: []*git.DiagnosticMapFile{
				{Name: "video.mp4", Path: "assets/video.mp4", Size: 96 * mb},
			}},
			{Name: "src", Path: "src", Bytes: 50 * mb, Files: []*git.DiagnosticMapFile{
				{Name: "main.go", Path: "src/main.go", Size: 30 * mb},
			}},
		},
		Files: []*git.DiagnosticMapFile{
			{Name: "README.bin", Path: "README.bin", Size: 96 * mb},
		},
	}
	if slot, ok := familyIndex(flat, "README.bin"); !ok || slot != 1 {
		t.Errorf("root file slot = %d, %v; want 1, true (its own top entry)", slot, ok)
	}
	if slot, ok := familyIndex(flat, "assets/video.mp4"); !ok || slot != 0 {
		t.Errorf("flat assets slot = %d, %v; want 0", slot, ok)
	}
	if slot, ok := familyIndex(flat, "src/main.go"); !ok || slot != 2 {
		t.Errorf("flat src slot = %d, %v; want 2", slot, ok)
	}

	// A folded ancestor takes no slot.
	small := &git.DiagnosticMapNode{
		Name:  "one-big",
		Path:  "",
		Bytes: 900*mb + 512*1024,
		Children: []*git.DiagnosticMapNode{
			{Name: "idle", Path: "idle", Bytes: 900 * mb, Files: []*git.DiagnosticMapFile{
				{Name: "big.pack", Path: "idle/big.pack", Size: 900 * mb},
			}},
			{Name: "crumbs", Path: "crumbs", Bytes: 512 * 1024, Files: []*git.DiagnosticMapFile{
				{Name: "bit.dat", Path: "crumbs/bit.dat", Size: 512 * 1024},
			}},
		},
	}
	if slot, ok := familyIndex(small, "idle/big.pack"); !ok || slot != 0 {
		t.Errorf("idle slot = %d, %v; want 0, true", slot, ok)
	}
	if _, ok := familyIndex(small, "crumbs/bit.dat"); ok {
		t.Error("the folded ancestor's subtree took a family slot; want none")
	}

	// The mirror holds across two real scenes.
	fixtures := map[string]*git.DiagnosticMapNode{"small": tree, "rich": mapRichTree()}
	for name, root := range fixtures {
		scene := bubble.BuildScene(root, "", bubble.Rect{W: 800, H: 600})
		if scene == nil {
			t.Fatalf("%s: the scene never built", name)
		}
		for _, idx := range scene.Top {
			cell := &scene.Cells[idx]
			if cell.Path == "" || cell.Tone.Role != bubble.RoleFamily {
				continue
			}
			slot, ok := familyIndex(root, cell.Path)
			if !ok || slot != cell.Tone.Family {
				t.Errorf("%s: the scene put %q in slot %d; the helper says slot %d, %v",
					name, cell.Path, cell.Tone.Family, slot, ok)
			}
		}
	}
}

// TestLabelCollisionRect pins the label collision rect anchor.
func TestLabelCollisionRect(t *testing.T) {
	tk := testTheme(true)
	var steady, hovered ui.Rect
	var nameOnly ui.Rect
	var nameH, h float32
	tr := ui.NewTester(func() {
		ui.Box().Style(s.Width(400), s.Height(400)).Draw(func(p *ui.Painter, r ui.Rect) {
			both := &bubble.Cell{
				Name:   "modules",
				Center: bubble.Point{X: 200, Y: 200},
				Label:  &bubble.MarkLabel{Name: "modules", Size: "8.24 MiB", FontSize: 13, MaxWidth: 380},
			}
			just := &bubble.Cell{
				Name:   "modules",
				Center: bubble.Point{X: 200, Y: 200},
				Label:  &bubble.MarkLabel{Name: "modules", FontSize: 13, MaxWidth: 380},
			}
			b := labelGeometry(both, tk.Ink, tk, false)
			nameH, h = b.nameH, b.h
			steady = cellLabelRect(r, both, false, tk)
			hovered = cellLabelRect(r, both, true, tk)
			nameOnly = cellLabelRect(r, just, false, tk)
		})
	}, float32(400), float32(400))
	tr.Image()

	cy := float32(200)
	if h <= nameH {
		t.Fatalf("the size line never rode along: nameH %v, block h %v", nameH, h)
	}
	symY := cy - h/2
	hungY := cy - nameH/2
	if hungY <= symY {
		t.Fatalf("the discriminating gap collapsed: hung %v vs symmetric %v", hungY, symY)
	}
	if steady.Y != hungY {
		t.Errorf("the collision rect anchored at %v, want the name's top %v (not the symmetric %v)", steady.Y, hungY, symY)
	}
	if steady.H != h {
		t.Errorf("the collision rect is %v tall, want the full block %v", steady.H, h)
	}
	if bottom := steady.Y + steady.H; bottom != hungY+h {
		t.Errorf("the rect's bottom overhang under-reported: %v, want %v", bottom, hungY+h)
	}
	// The hovered 600 voice widens the rect.
	if hovered.W < steady.W {
		t.Errorf("the hovered rect narrowed: %v < steady %v", hovered.W, steady.W)
	}
	// Without a size line the block is just the name, symmetric again.
	if nameOnly.Y+nameOnly.H/2 != cy {
		t.Errorf("the name-only rect lost its centering: %v", nameOnly.Y)
	}
}
