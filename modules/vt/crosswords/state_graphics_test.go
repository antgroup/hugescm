package crosswords

import (
	"bytes"
	"encoding/base64"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"strings"
	"testing"

	"github.com/antgroup/hugescm/modules/graphics"
	"github.com/antgroup/hugescm/modules/vt/grid"
)

func stateNGraphicPNG(t *testing.T, w, h int) []byte {
	t.Helper()
	img := image.NewNRGBA(image.Rect(0, 0, w, h))
	for y := range h {
		for x := range w {
			img.SetNRGBA(x, y, color.NRGBA{R: uint8(20 + x), G: uint8(40 + y), B: 90, A: 255})
		}
	}
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		t.Fatalf("png.Encode: %v", err)
	}
	return buf.Bytes()
}

func replayState(t *testing.T, source *Crosswords) *Crosswords {
	t.Helper()
	blob := source.FormatState()
	if len(blob) == 0 {
		t.Fatal("empty state snapshot")
	}
	dest := New(source.grid.ScreenLines(), source.grid.Columns(), 1000, CursorShapeBlock)
	feed(dest, string(blob))
	return dest
}

func TestFormatStateHyperlinkRoundTrip(t *testing.T) {
	source := newTerm(4, 30, 10)
	feed(source, "\x1b]8;id=doc;https://example.com/doc\x1b\\linked\x1b]8;;\x1b\\ plain")

	dest := replayState(t, source)
	for col := range 6 {
		cell := dest.grid.Row(0).At(grid.Column(col))
		ex := dest.grid.ExtrasContent(cell.ExtrasID())
		if ex == nil || ex.Hyperlink == nil || ex.Hyperlink.URI() != "https://example.com/doc" {
			t.Fatalf("col %d lost the hyperlink: %+v", col, ex)
		}
		if got := ex.Hyperlink.ID(); got != "doc" {
			t.Fatalf("col %d id=%q want doc", col, got)
		}
	}
	cell := dest.grid.Row(0).At(grid.Column(7))
	if ex := dest.grid.ExtrasContent(cell.ExtrasID()); ex != nil && ex.Hyperlink != nil {
		t.Fatalf("trailing text kept the hyperlink: %+v", ex)
	}
}

func TestFormatStateITerm2RoundTrip(t *testing.T) {
	payload := stateNGraphicPNG(t, 2, 2)
	source := newTerm(6, 20, 10)
	feed(source, "A\r\n\x1b]1337;File=inline=1;width=2;height=1:"+base64.StdEncoding.EncodeToString(payload)+"\x1b\\")
	if len(source.graphics) != 1 {
		t.Fatalf("source placements=%d want 1", len(source.graphics))
	}

	dest := replayState(t, source)
	if len(dest.graphics) != 1 {
		t.Fatalf("dest placements=%d want 1", len(dest.graphics))
	}
	got := dest.graphics[0]
	want := source.graphics[0]
	if got.AnchorRow != want.AnchorRow || got.AnchorCol != want.AnchorCol {
		t.Fatalf("anchor=%d,%d want %d,%d", got.AnchorRow, got.AnchorCol, want.AnchorRow, want.AnchorCol)
	}
	if got.Data.Width != want.Data.Width || got.Data.Height != want.Data.Height {
		t.Fatalf("size=%dx%d want %dx%d", got.Data.Width, got.Data.Height, want.Data.Width, want.Data.Height)
	}
}

func TestFormatStateAltScreenGraphicsRoundTrip(t *testing.T) {
	payload := stateNGraphicPNG(t, 1, 1)
	image := "\x1b]1337;File=inline=1;width=1;height=1:" + base64.StdEncoding.EncodeToString(payload) + "\x1b\\"
	source := newTerm(6, 20, 10)
	feed(source, "main\r\n\x1b]8;;https://main\x1b\\M\x1b]8;;\x1b\\"+image)
	feed(source, "\x1b[?1049h")
	feed(source, "alt\r\n\x1b]8;;https://alt\x1b\\A\x1b]8;;\x1b\\"+image)
	if len(source.graphics) != 1 || len(source.inactiveGraphicsScreen.graphics) != 1 {
		t.Fatalf("source placements active=%d parked=%d", len(source.graphics), len(source.inactiveGraphicsScreen.graphics))
	}

	dest := replayState(t, source)
	if !gridHasHyperlink(source.grid, "https://alt") || !gridHasHyperlink(source.mainGrid, "https://main") {
		t.Fatal("source lost a screen's hyperlink")
	}
	if len(dest.graphics) != 1 || len(dest.inactiveGraphicsScreen.graphics) != 1 {
		t.Fatalf("dest placements active=%d parked=%d", len(dest.graphics), len(dest.inactiveGraphicsScreen.graphics))
	}
	if !gridHasHyperlink(dest.grid, "https://alt") {
		t.Fatal("dest alt hyperlink lost")
	}
	if !gridHasHyperlink(dest.mainGrid, "https://main") {
		t.Fatal("dest main hyperlink lost")
	}
}

func gridHasHyperlink(g *grid.Grid, uri string) bool {
	for row := 0; row < g.ScreenLines(); row++ {
		line := g.Row(grid.Line(row))
		for col := 0; col < g.Columns(); col++ {
			cell := line.At(grid.Column(col))
			if ex := g.ExtrasContent(cell.ExtrasID()); ex != nil && ex.Hyperlink != nil && ex.Hyperlink.URI() == uri {
				return true
			}
		}
	}
	return false
}

func TestFormatStateKittyPlacementRoundTrip(t *testing.T) {
	pixels := []byte{255, 0, 0, 255, 0, 255, 0, 255}
	source := newTerm(6, 20, 10)
	feed(source, "\x1b_Ga=T,f=32,s=2,v=1,i=7,z=3,C=1,c=2,r=1;"+base64.StdEncoding.EncodeToString(pixels)+"\x1b\\")
	if len(source.graphics) != 1 {
		t.Fatalf("source placements=%d want 1", len(source.graphics))
	}

	dest := replayState(t, source)
	if len(dest.graphics) != 1 {
		t.Fatalf("dest placements=%d want 1", len(dest.graphics))
	}
	got := dest.graphics[0]
	if got.ID != graphics.NewGraphicID(graphics.KittyImageKey(7)) {
		t.Fatalf("id=%#x want kitty 7", got.ID.Get())
	}
	if got.ZIndex != 3 {
		t.Fatalf("z=%d want 3", got.ZIndex)
	}
	if !bytes.Equal(got.Data.Pixels, pixels) {
		t.Fatalf("pixels=%v want %v", got.Data.Pixels, pixels)
	}
	if got.Data.Resize == nil || got.Data.Resize.Width.Kind != graphics.ResizeCells || got.Data.Resize.Width.N != 2 ||
		got.Data.Resize.Height.Kind != graphics.ResizeCells || got.Data.Resize.Height.N != 1 {
		t.Fatalf("resize=%+v", got.Data.Resize)
	}
}

// stateGraphicParams returns the APC parameter segment (`i=...;` before the payload) of the graphics command carrying id.
func stateGraphicParams(t *testing.T, blob string, id int) string {
	t.Helper()
	needle := fmt.Sprintf("i=%d", id)
	idx := strings.Index(blob, needle)
	if idx < 0 {
		t.Fatalf("graphics id %d not in state blob", id)
	}
	if start := strings.LastIndex(blob[:idx], "\x1b_G"); start < 0 {
		t.Fatalf("graphics id %d has no APC introducer", id)
	}
	semi := strings.IndexByte(blob[idx:], ';')
	if semi < 0 {
		t.Fatalf("graphics id %d has no payload separator", id)
	}
	return blob[idx : idx+semi]
}

// TestFormatStateImpliedKittyStaysImplied: an implied-size image must not be baked into c/r cells, or restore pins it to the old cell metrics (and ceil rounding distorts it).
func TestFormatStateImpliedKittyStaysImplied(t *testing.T) {
	payload := stateNGraphicPNG(t, 40, 30)
	source := newTerm(24, 80, 10)
	source.SetCellSize(10, 20, 800, 480, 1)
	feed(source, "\x1b_Ga=T,f=100,i=7001,C=1;"+base64.StdEncoding.EncodeToString(payload)+"\x1b\\")
	if len(source.graphics) != 1 || source.graphics[0].Data.DisplayWidth == nil {
		t.Fatalf("source implied image was not fitted: %+v", source.graphics)
	}
	blob := source.FormatState()
	params := stateGraphicParams(t, string(blob), 7001)
	if strings.Contains(params, ",c=") || strings.Contains(params, ",r=") {
		t.Fatalf("implied image replay baked cell metrics: %q", params)
	}

	dest := New(24, 80, 1000, CursorShapeBlock)
	dest.SetCellSize(20, 40, 1600, 960, 1)
	feed(dest, string(blob))
	if len(dest.graphics) != 1 {
		t.Fatalf("dest placements=%d want 1", len(dest.graphics))
	}
	got := dest.graphics[0].Data
	if got.DisplayWidth == nil || got.DisplayHeight == nil || *got.DisplayWidth != 40 || *got.DisplayHeight != 30 {
		t.Fatalf("restored implied image display=%v,%v want 40,30", got.DisplayWidth, got.DisplayHeight)
	}
}

// TestFormatStateImpliedKittyFitsWhenMetricsArrive: a state replayed before any client profile has cell metrics must fit the implied image once metrics arrive.
func TestFormatStateImpliedKittyFitsWhenMetricsArrive(t *testing.T) {
	payload := stateNGraphicPNG(t, 400, 300)
	source := newTerm(24, 80, 10)
	feed(source, "\x1b_Ga=T,f=100,i=7002,C=1;"+base64.StdEncoding.EncodeToString(payload)+"\x1b\\")
	if len(source.graphics) != 1 || source.graphics[0].Data.DisplayWidth != nil {
		t.Fatalf("unexpected source fit without metrics: %+v", source.graphics)
	}

	dest := New(24, 80, 1000, CursorShapeBlock)
	feed(dest, string(source.FormatState()))
	if len(dest.graphics) != 1 || dest.graphics[0].Data.DisplayWidth != nil {
		t.Fatalf("dest fitted before metrics: %+v", dest.graphics)
	}
	dest.SetCellSize(10, 20, 800, 480, 1)
	got := dest.graphics[0].Data
	if got.DisplayWidth == nil || got.DisplayHeight == nil || *got.DisplayWidth != 400 || *got.DisplayHeight != 300 {
		t.Fatalf("fit after metrics=%v,%v want 400,300", got.DisplayWidth, got.DisplayHeight)
	}
}

// TestFormatStateImpliedKittyRefitKeepsPlacementFit: a restored implied image's late fit uses the same live-grid law as placement, so the restored size matches the source.
func TestFormatStateImpliedKittyRefitKeepsPlacementFit(t *testing.T) {
	payload := stateNGraphicPNG(t, 500, 500)
	source := newTerm(30, 100, 10)
	feed(source, strings.Repeat("\n", 10))
	source.SetCellSize(10, 20, 1000, 600, 1)
	feed(source, "\x1b_Ga=T,f=100,i=7101,C=1;"+base64.StdEncoding.EncodeToString(payload)+"\x1b\\")
	if len(source.graphics) != 1 || source.graphics[0].Data.DisplayHeight == nil || *source.graphics[0].Data.DisplayHeight != 500 {
		t.Fatalf("source implied image was not fitted to the live grid: %+v", source.graphics)
	}

	dest := New(30, 100, 1000, CursorShapeBlock)
	feed(dest, string(source.FormatState()))
	dest.SetCellSize(10, 20, 1000, 600, 1)
	if len(dest.graphics) != 1 {
		t.Fatalf("placements=%d want 1", len(dest.graphics))
	}
	got := dest.graphics[0].Data
	if got.DisplayWidth == nil || *got.DisplayWidth != 500 || got.DisplayHeight == nil || *got.DisplayHeight != 500 {
		t.Fatalf("restored display=%v,%v want 500,500 (placement law, not the remaining rows)", got.DisplayWidth, got.DisplayHeight)
	}
}

func TestFormatStateKittyStoreAndVirtualRoundTrip(t *testing.T) {
	pixels := []byte{1, 2, 3, 255}
	source := newTerm(6, 20, 10)
	feed(source, "\x1b_Ga=t,f=32,s=1,v=1,i=9;"+base64.StdEncoding.EncodeToString(pixels)+"\x1b\\")
	feed(source, "\x1b_Ga=p,U=1,i=9,p=4,c=3,r=2,z=1\x1b\\")
	if _, ok := source.kittyImages[9]; !ok {
		t.Fatal("source lost the stored kitty image")
	}

	dest := replayState(t, source)
	if _, ok := dest.kittyImages[9]; !ok {
		t.Fatal("dest lost the stored kitty image")
	}
	placement, ok := dest.kittyVirtualPlacements[kittyVPKey{9, 4}]
	if !ok {
		t.Fatal("dest lost the virtual placement")
	}
	if placement.columns != 3 || placement.rows != 2 || placement.zIndex != 1 {
		t.Fatalf("placement=%+v", placement)
	}
}

// TestFormatStateActiveAPIPage pins the wire replay of an active console buffer: the snapshot
// presents it as the alternate screen, so a reconnecting client sees what the host sees.
func TestFormatStateActiveAPIPage(t *testing.T) {
	source := newTerm(4, 20, 10)
	feed(source, "main")
	page, ok := source.NewPage()
	if !ok {
		t.Fatal("NewPage refused")
	}
	source.ApplyVTTo(page, []byte("API"))
	if !source.ActivatePage(page) {
		t.Fatal("ActivatePage refused")
	}

	dest := replayState(t, source)
	if dest.ActivePage() != grid.PageAlt {
		t.Fatalf("replayed active page = %d, want the alternate", dest.ActivePage())
	}
	if got := dest.grid.Row(0).At(0).Char(); got != 'A' {
		t.Fatalf("replayed visible cell = %q, want A", got)
	}
	if got := dest.mainGrid.Row(0).At(0).Char(); got != 'm' {
		t.Fatalf("replayed primary cell = %q, want m", got)
	}
}

// TestBinaryStateActiveAPIPage pins the binary snapshot while a console buffer is visible: the
// active content survives as the primary and the real primary is kept in the second slot.
func TestBinaryStateActiveAPIPage(t *testing.T) {
	source := newTerm(4, 20, 10)
	feed(source, "main")
	page, ok := source.NewPage()
	if !ok {
		t.Fatal("NewPage refused")
	}
	source.ApplyVTTo(page, []byte("API"))
	if !source.ActivatePage(page) {
		t.Fatal("ActivatePage refused")
	}
	blob, ok := source.EncodeStateBinary()
	if !ok {
		t.Fatal("EncodeStateBinary refused")
	}
	dest := New(4, 20, 10, CursorShapeBlock)
	if err := dest.ApplyStateBinary(blob); err != nil {
		t.Fatal(err)
	}
	if dest.ActivePage() != grid.PageMain {
		t.Fatalf("restored active page = %d, want main", dest.ActivePage())
	}
	if got := dest.grid.Row(0).At(0).Char(); got != 'A' {
		t.Fatalf("restored visible = %q, want A", got)
	}
	if got := dest.inactiveGrid.Row(0).At(0).Char(); got != 'm' {
		t.Fatalf("restored hidden primary = %q, want m", got)
	}
}

func TestFormatStatePreservesDynamicAndSpecialColors(t *testing.T) {
	source := newTerm(4, 20, 0)
	feed(source, "\x1b]10;rgb:ff/00/11\x07")  // foreground
	feed(source, "\x1b]11;rgb:00/ff/22\x07")  // background
	feed(source, "\x1b]12;rgb:33/44/55\x07")  // cursor
	feed(source, "\x1b]5;0;rgb:11/22/33\x07") // bold special
	feed(source, "\x1b]13;rgb:44/55/66\x07")  // pointer foreground
	feed(source, "\x1b]19;rgb:77/88/99\x07")  // highlight foreground

	dest := replayState(t, source)
	for _, slot := range []grid.NamedColor{grid.NamedForeground, grid.NamedBackground, grid.NamedCursor} {
		want, got := source.ReadPaletteColor(int(slot)), dest.ReadPaletteColor(int(slot))
		if (want == nil) != (got == nil) || (want != nil && *want != *got) {
			t.Fatalf("palette slot %d = %v, want %v", slot, got, want)
		}
	}
	for _, kind := range []SpecialColor{SpecialBold, SpecialMouseForeground, SpecialHighlightForeground} {
		want, got := source.specialColorGet(kind), dest.specialColorGet(kind)
		if (want == nil) != (got == nil) || (want != nil && *want != *got) {
			t.Fatalf("special color %d = %v, want %v", kind, got, want)
		}
	}
}
