package term

import (
	"testing"

	"github.com/antgroup/hugescm/modules/graphics"
)

// TestStrikeCacheBounded keeps the strike cache under 128MB.
func TestStrikeCacheBounded(t *testing.T) {
	base := strikeBytes
	over := 40
	big := graphics.GraphicData{Width: 1024, Height: 1024, ColorType: graphics.ColorTypeRGBA, IsOpaque: true}
	big.Pixels = make([]byte, 1024*1024*4)
	for i := range over {
		plate := graphics.PlacedImage{
			ID:    graphics.NewGraphicID(uint64(9000 + i)),
			Data:  big,
			Layer: graphics.ImageLayerAboveText,
		}
		plate.Data.Pixels = make([]byte, 1024*1024*4) // one per plate
		strikeBitmap(plate)
	}
	if strikeBytes-base > strikeBudget {
		t.Errorf("the strike cache held %d bytes, want <= %d after %d huge plates", strikeBytes-base, strikeBudget, over)
	}
	// Stop referencing and the cache does not grow.
	for k := range strikeCache {
		delete(strikeCache, k)
	}
	strikeBytes = base
}

// TestTerminalOverlayCropPane keeps placements inside the pane band.
