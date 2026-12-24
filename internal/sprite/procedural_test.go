package sprite

import "testing"

func countInk(data []byte) int {
	n := 0
	for _, v := range data {
		if v != 0 {
			n++
		}
	}
	return n
}

func TestFaceIDClamp(t *testing.T) {
	if got, want := FaceID(boxFamilyID, -5), FaceID(boxFamilyID, 0); got != want {
		t.Errorf("negative light = %v, want %v", got, want)
	}
	if got, want := FaceID(boxFamilyID, 300), FaceID(boxFamilyID, 255); got != want {
		t.Errorf("oversized light = %v, want %v", got, want)
	}
	if FaceID(boxFamilyID, 0) == FaceID(boxFamilyID, 1) {
		t.Error("stroke weights share a face id")
	}
	if got := FaceID(100, 1) - FaceID(100, 0); got != 256 {
		t.Errorf("light packing delta = %d, want 256", got)
	}
}

func TestDrawBoxCoversFamily(t *testing.T) {
	for cp := rune(0x2500); cp <= 0x257F; cp++ {
		if _, _, ok := Family(cp); !ok {
			t.Fatalf("U+%04X not in the box family", cp)
		}
		m, ok := Draw(cp, 10, 20, 0)
		if !ok || m.W != 10 || m.H != 20 || len(m.Data) != 200 {
			t.Fatalf("Draw(U+%04X) = %dx%d/%d ok=%v", cp, m.W, m.H, len(m.Data), ok)
		}
		if countInk(m.Data) == 0 {
			t.Errorf("Draw(U+%04X) produced a blank mask", cp)
		}
	}
	if _, ok := Draw(0x24FF, 10, 20, 0); ok {
		t.Error("non-box codepoint drew")
	}
	if _, ok := Draw(0x2500, 0, 20, 0); ok {
		t.Error("zero-width box drew")
	}
}

func TestDrawBlockElements(t *testing.T) {
	const w, h = 8, 16
	for cp := rune(0x2580); cp <= 0x259F; cp++ {
		m, ok := Draw(cp, w, h, 0)
		if !ok || countInk(m.Data) == 0 {
			t.Errorf("Draw(U+%04X) failed: ok=%v", cp, ok)
		}
	}
	pixel := func(m Mask, x, y int) byte { return m.Data[y*m.W+x] }

	full, _ := Draw(0x2588, w, h, 0)
	if got := countInk(full.Data); got != w*h {
		t.Errorf("full block ink = %d, want %d", got, w*h)
	}
	for cp, shade := range map[rune]byte{0x2591: 0x40, 0x2592: 0x80, 0x2593: 0xBF} {
		m, _ := Draw(cp, w, h, 0)
		for i, v := range m.Data {
			if v != shade {
				t.Fatalf("U+%04X pixel %d = %02x, want %02x", cp, i, v, shade)
			}
		}
	}

	upper, _ := Draw(0x2580, w, h, 0)
	if pixel(upper, 0, 0) != 0xFF || pixel(upper, 0, h-1) != 0 {
		t.Errorf("upper half ink = %02x/%02x", pixel(upper, 0, 0), pixel(upper, 0, h-1))
	}
	lower, _ := Draw(0x2584, w, h, 0)
	if pixel(lower, 0, 0) != 0 || pixel(lower, 0, h-1) != 0xFF {
		t.Errorf("lower half ink = %02x/%02x", pixel(lower, 0, 0), pixel(lower, 0, h-1))
	}
	left, _ := Draw(0x258C, w, h, 0)
	if pixel(left, 0, 0) != 0xFF || pixel(left, w-1, 0) != 0 {
		t.Errorf("left half ink = %02x/%02x", pixel(left, 0, 0), pixel(left, w-1, 0))
	}
	right, _ := Draw(0x2590, w, h, 0)
	if pixel(right, 0, 0) != 0 || pixel(right, w-1, 0) != 0xFF {
		t.Errorf("right half ink = %02x/%02x", pixel(right, 0, 0), pixel(right, w-1, 0))
	}
	quad, _ := Draw(0x259A, w, h, 0) // upper-left + lower-right
	if pixel(quad, 1, 2) != 0xFF || pixel(quad, w-2, h-2) != 0xFF ||
		pixel(quad, w-2, 2) != 0 || pixel(quad, 1, h-2) != 0 {
		t.Errorf("quadrant mask wrong")
	}
}

func TestDrawBraille(t *testing.T) {
	blank, ok := Draw(0x2800, 8, 16, 0)
	if !ok || countInk(blank.Data) != 0 {
		t.Errorf("blank braille ok=%v ink=%d", ok, countInk(blank.Data))
	}
	one, ok := Draw(0x2801, 8, 16, 0)
	if !ok || countInk(one.Data) == 0 {
		t.Fatalf("single-dot braille failed")
	}
	all, ok := Draw(0x28FF, 8, 16, 0)
	if !ok || countInk(all.Data) <= countInk(one.Data) {
		t.Errorf("full braille ink = %d, single = %d", countInk(all.Data), countInk(one.Data))
	}
	for bit := uint32(0); bit < 8; bit++ {
		m, ok := Draw(rune(0x2800+1<<bit), 8, 16, 0)
		if !ok || countInk(m.Data) == 0 {
			t.Errorf("braille dot bit %d failed", bit)
		}
	}
}

func TestDrawPowerline(t *testing.T) {
	wedge, ok := Draw(0xE0B0, 10, 20, 0)
	if !ok || countInk(wedge.Data) == 0 || countInk(wedge.Data) == 200 {
		t.Fatalf("right wedge ok=%v ink=%d", ok, countInk(wedge.Data))
	}
	if countInk(wedge.Data) >= 200 {
		t.Error("a right wedge filled the whole cell")
	}
	leftWedge, ok := Draw(0xE0B2, 10, 20, 0)
	if !ok || countInk(leftWedge.Data) == 0 {
		t.Fatalf("left wedge failed: ok=%v", ok)
	}
	diffs := 0
	for i := range wedge.Data {
		if wedge.Data[i] != leftWedge.Data[i] {
			diffs++
		}
	}
	if diffs == 0 {
		t.Error("left and right wedges drew identically")
	}
	for _, cp := range []rune{0xE0B1, 0xE0B3, 0xE0B8, 0xE0B9, 0xE0BA, 0xE0BB, 0xE0BC, 0xE0BD, 0xE0BE, 0xE0BF} {
		if m, ok := Draw(cp, 10, 20, 0); !ok || countInk(m.Data) == 0 {
			t.Errorf("Draw(U+%04X) failed: ok=%v", cp, ok)
		}
	}
	for _, cp := range []rune{0xE0B4, 0xE0B5, 0xE0B6, 0xE0B7, 0xE0C0} {
		if _, ok := Draw(cp, 10, 20, 0); ok {
			t.Errorf("Draw(U+%04X) claimed an undrawn codepoint", cp)
		}
	}
	if _, ok := Draw(0xE0B0, 0, 20, 0); ok {
		t.Error("zero-size powerline drew")
	}
}

func TestBoxThickness(t *testing.T) {
	cases := map[int]int{-1: 1, 0: 1, 8: 1, 16: 1, 24: 2, 32: 2, 40: 3}
	for h, want := range cases {
		if got := BoxThickness(h); got != want {
			t.Errorf("BoxThickness(%d) = %d, want %d", h, got, want)
		}
	}
}
