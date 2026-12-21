package term

// decorations_test.go pins the underline masks, the kind priority,
// the per-cell skip rules, colour resolution and the mask cache.

import (
	"image"
	"image/color"
	"testing"

	"github.com/antgroup/hugescm/modules/vt/grid"
)

// maskInkRows lists the inked rows of one mask column.
func maskInkRows(img *image.RGBA, x int) []int {
	var rows []int
	for y := img.Bounds().Min.Y; y < img.Bounds().Max.Y; y++ {
		if c := img.RGBAAt(x, y); c.A > 0 {
			rows = append(rows, y)
		}
	}
	return rows
}

// TestDecorationMaskUndercurlMetrics checks the undercurl mask.
func TestDecorationMaskUndercurlMetrics(t *testing.T) {
	img := SynthDecorationMask(DecorationUndercurl, 20, 2)
	if img.Bounds().Dx() != 20 || img.Bounds().Dy() != 8 {
		t.Fatalf("undercurl mask is %v, want 20x8 (4*ulH)", img.Bounds())
	}
	for x := range 20 {
		rows := maskInkRows(img, x)
		if len(rows) != 2 {
			t.Fatalf("column %d has %d ink rows, want exactly ul=2", x, len(rows))
		}
	}
	// phase 0 at x=0: cy = mid + amp·sin(0) − ul/2 = 4 − 1 = 3 → rows 3,4.
	if rows := maskInkRows(img, 0); rows[0] != 3 || rows[1] != 4 {
		t.Errorf("x=0 ink rows %v, want [3 4] (the sine's mid band)", rows)
	}
	// crest at x=pw/4: sin=+1 → cy=6 → rows 6,7 (the stroke's band at
	// the mask's bottom edge — sin pushes cy down).
	if rows := maskInkRows(img, 5); rows[0] != 6 || rows[1] != 7 {
		t.Errorf("x=5 (crest) ink rows %v, want [6 7]", rows)
	}
	// trough at x=3pw/4: sin=−1 → cy=0 → rows 0,1.
	if rows := maskInkRows(img, 15); rows[0] != 0 || rows[1] != 1 {
		t.Errorf("x=15 (trough) ink rows %v, want [0 1]", rows)
	}
	// continuity: adjacent columns' tops never jump more than one row.
	for x := 1; x < 20; x++ {
		a, b := maskInkRows(img, x-1), maskInkRows(img, x)
		if d := a[0] - b[0]; d > 1 || d < -1 {
			t.Errorf("top jumps %d rows between columns %d and %d (%v → %v)", d, x-1, x, a, b)
		}
	}
}

// TestDecorationMaskDottedMetrics — round dots of diameter ul spaced
// 2·ul apart: full-height at the dot centers, partial at the rims,
// transparent in the gaps.
func TestDecorationMaskDottedMetrics(t *testing.T) {
	img := SynthDecorationMask(DecorationDotted, 10, 4)
	if img.Bounds().Dy() != 4 {
		t.Fatalf("dotted mask height %d, want ul=4", img.Bounds().Dy())
	}
	// dot at cx=0, radius 2: columns 1,2 pass near the center (all 4
	// rows), column 0 clips the rim (2 rows).
	if rows := maskInkRows(img, 1); len(rows) != 4 {
		t.Errorf("dot-center column 1 has %d ink rows, want 4", len(rows))
	}
	if rows := maskInkRows(img, 0); len(rows) != 2 {
		t.Errorf("dot-rim column 0 has %d ink rows, want 2", len(rows))
	}
	// pitch 2·h = 8: the gap columns 4..7 stay empty, the next dot
	// starts at 8.
	for x := 4; x < 8; x++ {
		if rows := maskInkRows(img, x); len(rows) != 0 {
			t.Errorf("gap column %d has ink, want empty", x)
		}
	}
	if rows := maskInkRows(img, 9); len(rows) != 4 {
		t.Errorf("second dot's near-center column 9 has %d ink rows, want 4", len(rows))
	}
}

// TestDecorationMaskDashedMetrics checks the dashed underline mask.
func TestDecorationMaskDashedMetrics(t *testing.T) {
	img := SynthDecorationMask(DecorationDashed, 15, 2)
	for x := range 6 {
		if rows := maskInkRows(img, x); len(rows) != 2 {
			t.Errorf("dash column %d has %d ink rows, want 2", x, len(rows))
		}
	}
	for x := 6; x < 10; x++ {
		if rows := maskInkRows(img, x); len(rows) != 0 {
			t.Errorf("gap column %d has ink, want empty", x)
		}
	}
	for x := 10; x < 15; x++ {
		if rows := maskInkRows(img, x); len(rows) != 2 {
			t.Errorf("second dash column %d has %d ink rows, want 2", x, len(rows))
		}
	}
	// every mask pixel is opaque premultiplied white — the draw's Tint
	// supplies the color.
	for _, px := range []image.Point{{0, 0}, {5, 1}, {10, 1}} {
		if c := img.RGBAAt(px.X, px.Y); c != (color.RGBA{R: 255, G: 255, B: 255, A: 255}) {
			t.Fatalf("mask ink pixel %v is %v, want opaque white", px, c)
		}
	}
}

// TestCellDecorationPriority — the five underline-kind bits are
// mutually exclusive, so the pick is a total order: Double >
// Undercurl > Dotted > Dashed, plain 4 falling to solid.
func TestCellDecorationPriority(t *testing.T) {
	all := grid.FlagUnderline | grid.FlagDoubleUnderline | grid.FlagUndercurl |
		grid.FlagDottedUnderline | grid.FlagDashedUnderline
	cases := []struct {
		flags grid.CellFlags
		want  Decoration
	}{
		{grid.FlagUnderline, DecorationSolid},
		{grid.FlagDoubleUnderline, DecorationDouble},
		{grid.FlagUndercurl, DecorationUndercurl},
		{grid.FlagDottedUnderline, DecorationDotted},
		{grid.FlagDashedUnderline, DecorationDashed},
		{all, DecorationDouble},
		{grid.FlagUndercurl | grid.FlagDottedUnderline | grid.FlagDashedUnderline, DecorationUndercurl},
		{grid.FlagDottedUnderline | grid.FlagDashedUnderline, DecorationDotted},
		{grid.FlagUnderline | grid.FlagDashedUnderline, DecorationDashed},
	}
	for _, c := range cases {
		if got := CellDecoration(grid.RenderCell{Flags: c.flags}); got != c.want {
			t.Errorf("flags %04x picked %d, want %d", c.flags, got, c.want)
		}
	}
}

// TestDecorationSkipRules — the per-cell fate: the kitty placeholder
// is never painted (the image replaces the ink), a hyperlink's plain
// SGR 4 stays with the accent hairline, fancy kinds paint over it, and
// strikeout is an independent mid strip.
func TestDecorationSkipRules(t *testing.T) {
	if u, drawU, drawS := CellDecorationPaint(grid.RenderCell{C: kittyPlaceholder,
		Flags: grid.FlagUnderline | grid.FlagStrikeout}); drawU || drawS {
		t.Errorf("placeholder cell paints underline=%v strikeout=%v, want both off", drawU, drawS)
	} else if u != 0 {
		t.Errorf("placeholder cell picked a kind %d", u)
	}
	if kind, want, _ := CellDecorationPaint(grid.RenderCell{Flags: grid.FlagUnderline}); !want || kind != DecorationSolid {
		t.Errorf("plain underline: kind=%d want=%v", kind, want)
	}
	if kind, want, _ := CellDecorationPaint(grid.RenderCell{Flags: grid.FlagUnderline | grid.FlagHyperlink}); want {
		t.Errorf("hyperlink ⊕ plain 4 drew kind=%d — the accent hairline already owns that band", kind)
	}
	if kind, want, _ := CellDecorationPaint(grid.RenderCell{Flags: grid.FlagDoubleUnderline | grid.FlagHyperlink}); !want || kind != DecorationDouble {
		t.Errorf("hyperlink ⊕ 4:2: kind=%d want=%v — fancy kinds ride over the accent line", kind, want)
	}
	if _, drawU, drawS := CellDecorationPaint(grid.RenderCell{Flags: grid.FlagStrikeout}); drawU || !drawS {
		t.Errorf("strikeout-only: underline=%v strikeout=%v, want off/on", drawU, drawS)
	}
	if _, drawU, drawS := CellDecorationPaint(grid.RenderCell{Flags: grid.FlagUndercurl | grid.FlagStrikeout}); !drawU || !drawS {
		t.Errorf("curl + strikeout coexist: underline=%v strikeout=%v, want on/on", drawU, drawS)
	}
}

// TestDecorationColorResolution checks explicit and default colors.
func TestDecorationColorResolution(t *testing.T) {
	tv := &View{Theme: ThemeByName("default")}
	spec := grid.Color{Kind: grid.ColorSpec, R: 0x51, G: 0xa6, B: 0xe5}
	cells := []grid.RenderCell{
		{FG: grid.Color{Kind: grid.ColorSpec, R: 1, G: 2, B: 3}, UnderlineColor: spec},
		{FG: grid.Color{Kind: grid.ColorSpec, R: 1, G: 2, B: 3}},
	}
	for i, cell := range cells {
		want := tv.ResolveColor(cell.UnderlineColor, true, nil)
		if cell.UnderlineColor.Kind == grid.ColorDefault {
			want = tv.ResolveCellFg(cell, nil)
		}
		if got := tv.DecorationColor(cell, nil); got != want {
			t.Errorf("cell %d color %v, want %v", i, got, want)
		}
	}
}

// TestDecorationCacheReuse — the same (kind, physical size) answers the
// same bitmap (one synth ever), a size change reads a new key, and the
// ledger counts what it cached.
func TestDecorationCacheReuse(t *testing.T) {
	a := DecorationMaskBitmap(DecorationUndercurl, 20, 2)
	b := DecorationMaskBitmap(DecorationUndercurl, 20, 2)
	if a != b {
		t.Fatal("same key answered two different bitmaps — the cache never hits")
	}
	c := DecorationMaskBitmap(DecorationUndercurl, 24, 2)
	if c == a {
		t.Fatal("a new physical width answered the old bitmap")
	}
	if d := DecorationMaskBitmap(DecorationDashed, 20, 2); d == a || d == c {
		t.Fatal("a new kind answered a cached bitmap from another kind")
	}
	if DecorationBytes == 0 || len(DecorationCache) < 3 {
		t.Fatalf("cache ledger: %d bytes / %d entries, want the masks booked",
			DecorationBytes, len(DecorationCache))
	}
}
