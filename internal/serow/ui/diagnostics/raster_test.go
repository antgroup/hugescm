package diagnostics

import (
	"image"
	"testing"

	s "github.com/egoist/mygo/style"

	"github.com/antgroup/hugescm/internal/serow/bubble"
)

// TestRasterBakesAndCaches pins the baked map's slot: one bake per key,
// the pixels kept alive beside the bitmap.
func TestRasterBakesAndCaches(t *testing.T) {
	root := mapTree()
	if root == nil {
		t.Fatalf("the fixture's map never landed")
	}
	tk := testTheme(true)
	scene := bubble.BuildScene(root, "", bubble.Rect{W: 420, H: 300})
	if len(scene.Cells) == 0 {
		t.Fatalf("the fixture scene laid no cells")
	}
	st := &State{}

	bmp := rasterFor(st, scene, 420, 300, 1, tk, 1, testMapTheme(true), true)
	if bmp == nil {
		t.Fatalf("the map never baked a bitmap")
	}
	r := st.raster
	if r == nil || r.img == nil {
		t.Fatalf("the baked pixels did not stay referenced (the bitmap's source is weak)")
	}
	painted := 0
	for i := 3; i < len(r.img.Pix); i += 4 {
		if r.img.Pix[i] != 0 {
			painted++
		}
	}
	if painted < 1000 {
		t.Errorf("the baked map painted %d pixels — the fills never landed", painted)
	}
	// The first cell's centre wears its fill, not transparency.
	cx := int(scene.Cells[0].Center.X)
	cy := int(scene.Cells[0].Center.Y)
	if cx < 0 || cy < 0 || cx >= r.img.Bounds().Dx() || cy >= r.img.Bounds().Dy() {
		t.Fatalf("the first cell's centre (%d,%d) fell outside the bake", cx, cy)
	}
	if a := r.img.Pix[cy*r.img.Stride+4*cx+3]; a == 0 {
		t.Errorf("the first cell's centre baked transparent (centre %d,%d)", cx, cy)
	}

	// A key hit hands back the same bitmap (a frame does not re-rasterize).
	if again := rasterFor(st, scene, 420, 300, 1, tk, 1, testMapTheme(true), true); again != bmp {
		t.Errorf("the same scene re-baked on a key hit")
	}

	// A different appearance re-bakes.
	if light := rasterFor(st, scene, 420, 300, 1, testTheme(false), 1, testMapTheme(false), false); light == bmp {
		t.Errorf("the light appearance reused the dark bake")
	}

	// A different box re-bakes.
	if resized := rasterFor(st, scene, 500, 300, 1, tk, 1, testMapTheme(true), true); resized == bmp {
		t.Errorf("a resized stage reused the old bake")
	}
}

// TestRasterStrokeStaysThin pins that the hidden leaf's hairline is a
// quad run, not a filled blob.
func TestRasterStrokeStaysThin(t *testing.T) {
	img := image.NewRGBA(image.Rect(0, 0, 40, 40))
	poly := bubble.Polygon{{X: 8, Y: 8}, {X: 32, Y: 8}, {X: 32, Y: 32}, {X: 8, Y: 32}}
	rasterStroke(img, poly, 1, 1, s.RGB(255, 0, 0))
	inside := 0
	for i := 3; i < len(img.Pix); i += 4 {
		if img.Pix[i] != 0 {
			inside++
		}
	}
	// A 24x24 outline at 1px is ~96 pixels; anti-aliasing spreads each edge
	// across ~2 rows, so ~190; a filled square would be 576. The band is the
	// pin.
	if inside == 0 || inside > 300 {
		t.Errorf("the hairline painted %d pixels — want a thin outline, not a fill", inside)
	}
}
