package crosswords

import (
	"reflect"
	"testing"

	"github.com/antgroup/hugescm/modules/graphics"
)

func TestFilterGraphicsClearsDroppedTail(t *testing.T) {
	term := newTerm(4, 10, 0)
	term.graphics = []graphics.PlacedImage{
		{AnchorRow: 0, Data: graphics.GraphicData{Pixels: []byte{1}}},
		{AnchorRow: 5, Data: graphics.GraphicData{Pixels: []byte{2}}},
	}
	term.filterGraphics(func(p graphics.PlacedImage) bool { return p.AnchorRow == 0 })
	if len(term.graphics) != 1 || term.graphics[0].AnchorRow != 0 {
		t.Fatalf("kept = %+v", term.graphics)
	}
	full := term.graphics[:cap(term.graphics)]
	for i := len(term.graphics); i < len(full); i++ {
		if !reflect.DeepEqual(full[i], graphics.PlacedImage{}) {
			t.Fatalf("dropped tail slot %d still holds %+v", i, full[i])
		}
	}
}
