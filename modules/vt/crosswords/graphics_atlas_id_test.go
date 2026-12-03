// graphics_atlas_id_test.go pins the atlas-id scheme for the two non-referenceable inline-image protocols: sixel + iTerm2 OSC 1337 File=. Both parsers carry no image id on the wire, so the store boundary assigns each placement a fresh sequential key via [nextAtlasGraphicID] — the pre-fix hardcoded GraphicID(1) made placeInlineImage's dedup-by-ID REPLACE every prior graphic (one live overlay per protocol at best), and 1 is also a legal kitty id, so a kitty i=1 image was displaced too.
package crosswords

import (
	"bytes"
	"encoding/base64"
	"image"
	"image/color"
	"image/png"
	"testing"

	"github.com/antgroup/hugescm/modules/graphics"
)

// TestITerm2AtlasIDPerPlacement drives the full 1337 File= arm twice: each placement must land a DISTINCT id in the AtlasImageKey range (> 2^32, above kitty's u32 id space) and both must stay live in the store.
func TestITerm2AtlasIDPerPlacement(t *testing.T) {
	src := image.NewNRGBA(image.Rect(0, 0, 1, 1))
	src.SetNRGBA(0, 0, color.NRGBA{R: 0xFF, A: 0xFF})
	var pngBuf bytes.Buffer
	if err := png.Encode(&pngBuf, src); err != nil {
		t.Fatalf("png encode: %v", err)
	}
	b64 := base64.StdEncoding.EncodeToString(pngBuf.Bytes())

	term := New(4, 8, 0, CursorShapeBlock)
	params := [][]byte{[]byte("1337"), []byte("File=inline=1:" + b64)}
	term.OscDispatch(params, false)
	term.OscDispatch(params, false)

	gfx := term.ReadGraphics()
	if len(gfx) != 2 {
		t.Fatalf("store holds %d graphics, want 2 (both placements live)", len(gfx))
	}
	id1, id2 := gfx[0].ID.Get(), gfx[1].ID.Get()
	if id1 == id2 {
		t.Fatalf("both placements share id %d — the dedup-by-ID replace the hardcoded id hit", id1)
	}
	for _, id := range []uint64{id1, id2} {
		if id <= uint64(1)<<32 {
			t.Errorf("placement id %d outside the AtlasImageKey range (>2^32) — collides with kitty's u32 id space", id)
		}
	}
}

// TestSixelFinishLeavesIDUnassigned pins the parser half: sixel's finish hands out a NON-referenceable id-0 GraphicData — the real identity is assigned at the store boundary (dcs_sixel Unhook → nextAtlasGraphicID).
func TestSixelFinishLeavesIDUnassigned(t *testing.T) {
	p := &sixelParser{}
	if err := p.ensureSize(2, 2); err != nil {
		t.Fatalf("ensureSize: %v", err)
	}
	gd, _, err := p.finish()
	if err != nil {
		t.Fatalf("finish: %v", err)
	}
	if gd.ID != graphics.NewGraphicID(0) {
		t.Errorf("finish id=%d, want 0 (assigned at the store boundary)", gd.ID.Get())
	}
	if gd.Width != 2 || gd.Height != 2 {
		t.Errorf("dims=%dx%d, want 2x2", gd.Width, gd.Height)
	}
}
