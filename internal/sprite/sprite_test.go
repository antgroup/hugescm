package sprite

import "testing"

// TestFamilyWhitelist pins the draw-implemented codepoint domain.
func TestFamilyWhitelist(t *testing.T) {
	for _, cp := range []rune{0x2500, 0x250C, 0x256D, 0x257F} {
		if _, _, ok := Family(cp); !ok {
			t.Errorf("box U+%04X not claimed", cp)
		}
	}
	for _, cp := range []rune{0x2580, 0x2588, 0x259F} {
		if _, _, ok := Family(cp); !ok {
			t.Errorf("block U+%04X not claimed", cp)
		}
	}
	for _, cp := range []rune{0x2800, 0x28FF} {
		if _, _, ok := Family(cp); !ok {
			t.Errorf("braille U+%04X not claimed", cp)
		}
	}
	for _, cp := range []rune{0xE0B0, 0xE0B1, 0xE0B2, 0xE0B3, 0xE0B8, 0xE0B9,
		0xE0BA, 0xE0BB, 0xE0BC, 0xE0BD, 0xE0BE, 0xE0BF} {
		if _, _, ok := Family(cp); !ok {
			t.Errorf("powerline U+%04X not claimed", cp)
		}
	}
	for _, cp := range []rune{0xE0B4, 0xE0B5, 0xE0B6, 0xE0B7, 0xE0C0, 0xE0CC, 0xE0D2, 0xE0D7} {
		if _, _, ok := Family(cp); ok {
			t.Errorf("powerline U+%04X claimed but not drawn", cp)
		}
	}
	for _, cp := range []rune{'a', 0x2610, 0x10EEEE} {
		if _, _, ok := Family(cp); ok {
			t.Errorf("U+%04X claimed outside every family", cp)
		}
	}
}

// TestCanvasRectClampMaxBlend pins rect clamping, max-blend and snapRect.
func TestCanvasRectClampMaxBlend(t *testing.T) {
	c := newR8Canvas(10, 10)
	c.rect(-2, -2, 3, 3, 0x40)
	if c.data[0] != 0x40 || c.data[2*10+2] != 0x40 || c.data[3*10+3] != 0 {
		t.Fatal("negative-coord rect did not clamp to the canvas corner")
	}
	c.rect(8, 8, 40, 40, 0x40)
	if c.data[9*10+9] != 0x40 {
		t.Fatal("past-edge rect did not clamp")
	}
	if c.data[0] != 0x40 {
		t.Fatal("a far rect bled into filled ground")
	}
	c.rect(0, 0, 4, 4, 0xFF)
	if c.data[0] != 0xFF {
		t.Fatal("overlap darkened; rect must max-blend")
	}
	c.rect(4, 4, 6, 6, 0x40)
	if c.data[4*10+4] != 0x40 {
		t.Fatal("second fill lost")
	}
	s := newR8Canvas(20, 4)
	s.snapRect(4.2, 0, 5.6, 4, 0xFF)
	for x := range 20 {
		ink := s.data[x] != 0
		if want := x >= 4 && x < 10; ink != want {
			t.Fatalf("snapRect column %d ink=%v, want %v", x, ink, want)
		}
	}
}

// TestBoxMidlineThickness pins a full-width, two-row box midline.
func TestBoxMidlineThickness(t *testing.T) {
	g, ok := DrawBox('─', 20, 32, 0)
	if !ok {
		t.Fatal("box glyph did not draw")
	}
	if g.W != 20 || g.H != 32 {
		t.Fatalf("mask is %dx%d, want 20x32", g.W, g.H)
	}
	top := BoxThickness(32)
	if top != 2 {
		t.Fatalf("BoxThickness(32) = %d, want 2", top)
	}
	mid := (32 - top) / 2
	for x := range 20 {
		for y := range 32 {
			v := g.Data[y*20+x]
			if y >= mid && y < mid+top {
				if v != 0xFF {
					t.Fatalf("stroke row %d col %d = %02x, want 0xFF", y, x, v)
				}
			} else if v != 0 {
				t.Fatalf("row %d col %d = %02x, want empty", y, x, v)
			}
		}
	}
}
