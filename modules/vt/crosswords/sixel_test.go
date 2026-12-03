package crosswords

import (
	"fmt"
	"testing"
)

// Sixel-decoder parity tests; fixture loading (external files) skipped.

// putBytes feeds each byte of s to the sixel decoder.
func putBytes(p *sixelParser, s string) {
	for i := 0; i < len(s); i++ {
		_ = p.put(s[i])
	}
}

// TestSixelCommandParams: params accumulate with saturating arithmetic.
func TestSixelCommandParams(t *testing.T) {
	cp := newSixelCommandParser(cmdColorIntroducer)
	putBytesCmd := func(s string) {
		for i := 0; i < len(s); i++ {
			cp.put(s[i])
		}
	}
	putBytesCmd("65535;1;2;3;4;5")

	if cp.pos != 5 {
		t.Fatalf("params_position=%d, want 5", cp.pos)
	}
	want := [maxCommandParams]uint16{65535, 1, 2, 3, 4}
	for i := range maxCommandParams {
		if cp.params[i] != want[i] {
			t.Errorf("params[%d]=%d, want %d", i, cp.params[i], want[i])
		}
	}
}

// TestSixelColorRegisters: color-introducer defines + selects registers.
func TestSixelColorRegisters(t *testing.T) {
	p := &sixelParser{}
	putBytes(p, "#1;2;30;100;0#200;1;20;75;50.")

	if len(p.colorRegisters) < 200 {
		t.Fatalf("color_registers len=%d, want ≥200 (lazy extension to reg 200)", len(p.colorRegisters))
	}
	if got, want := p.colorRegisters[1], (ColorRGB{R: 77, G: 255, B: 0}); got != want {
		t.Errorf("color_registers[1]=%+v, want %+v (rgb(30,100,0,100))", got, want)
	}
	if got, want := p.colorRegisters[200], (ColorRGB{R: 213, G: 255, B: 128}); got != want {
		t.Errorf("color_registers[200]=%+v, want %+v (hlsToRGB(20,75,50))", got, want)
	}
	if p.selectedColorRegister != colorRegister(200) {
		t.Errorf("selected_color_register=%d, want 200", p.selectedColorRegister)
	}
	// HLS hue reaches 360 (DEC: only lum/sat are 0..=100).
	p2 := &sixelParser{}
	putBytes(p2, "#3;1;180;50;50.")
	want := hlsToRGB(180, 50, 50)
	if want == (ColorRGB{}) {
		t.Fatalf("hlsToRGB(180,50,50) is the zero value; pick a hue that renders non-gray")
	}
	if got := p2.colorRegisters[3]; got != want {
		t.Errorf("color_registers[3]=%+v, want %+v (hlsToRGB(180,50,50))", got, want)
	}
}

// TestSixelHLS: HLS triple → RGB within 4-unit tolerance vs libsixel.
func TestSixelHLS(t *testing.T) {
	cases := []struct{ h, l, s, r, g, b uint16 }{
		{282, 33, 87, 10, 156, 112},
		{45, 36, 78, 128, 18, 163},
		{279, 9, 93, 0, 43, 28},
		{186, 27, 54, 97, 105, 31},
		{93, 66, 75, 107, 230, 173},
		{60, 51, 90, 125, 133, 125},
		{141, 39, 78, 176, 74, 20},
		{273, 30, 48, 38, 112, 79},
		{270, 15, 57, 15, 59, 38},
		{84, 21, 99, 105, 0, 64},
		{162, 81, 93, 59, 145, 352}, // literal kept verbatim (352 as u8 = 96).
		{96, 30, 72, 130, 20, 64},
		{222, 21, 90, 33, 99, 5},
		{306, 33, 39, 51, 110, 115},
		{144, 30, 72, 130, 64, 20},
		{27, 0, 42, 0, 0, 0},
		{123, 10, 0, 26, 26, 26},
		{279, 6, 93, 0, 28, 18},
		{270, 45, 69, 33, 194, 115},
		{225, 39, 45, 77, 143, 54},
	}
	for i, c := range cases {
		left := hlsToRGB(c.h, c.l, c.s)
		right := rgb(c.r, c.g, c.b, 255)
		if absDiffU8(left.R, right.R) >= 4 || absDiffU8(left.G, right.G) >= 4 || absDiffU8(left.B, right.B) >= 4 {
			t.Errorf("case %d hls(%d,%d,%d)=%+v, want≈%+v (tol 4)", i, c.h, c.l, c.s, left, right)
		}
	}
}

// TestSixelResizePicture: grows a raster and asserts rows keep registers,
// new cells stay transparent.
func TestSixelResizePicture(t *testing.T) {
	p := &sixelParser{background: regTransparent}
	const w, h = 30, 20
	putBytes(p, fmt.Sprintf(`"1;1;%d;%d.`, w, h))

	if p.width != w || p.height != h {
		t.Fatalf("dims=%dx%d, want %dx%d", p.width, p.height, w, h)
	}
	if len(p.pixels) != w*h {
		t.Fatalf("pixels len=%d, want %d", len(p.pixels), w*h)
	}
	for i, px := range p.pixels {
		if px != regTransparent {
			t.Fatalf("pixels[%d]=%d, want reg-transparent (new raster)", i, px)
		}
	}

	// Fill each row with a different color register.
	for n := range h {
		for x := range w {
			p.pixels[n*w+x] = colorRegister(n)
		}
	}

	// Grow height: new rows must be transparent.
	if err := p.ensureSize(w, h+5); err != nil {
		t.Fatalf("ensureSize(w,h+5): %v", err)
	}
	if p.width != w || p.height != h+5 || len(p.pixels) != w*(h+5) {
		t.Fatalf("after h+5: dims=%dx%d len=%d, want %dx%d %d", p.width, p.height, len(p.pixels), w, h+5, w*(h+5))
	}
	for n := range h + 5 {
		var want colorRegister
		if n < h {
			want = colorRegister(n)
		} else {
			want = regTransparent
		}
		for x := range w {
			if got := p.pixels[n*w+x]; got != want {
				t.Errorf("pixels[%d][%d]=%d, want %d", n, x, got, want)
			}
		}
	}

	// Grow width + height: rows keep regs, new cols and rows transparent.
	if err := p.ensureSize(w+5, h+10); err != nil {
		t.Fatalf("ensureSize(w+5,h+10): %v", err)
	}
	if p.width != w+5 || p.height != h+10 {
		t.Fatalf("after w+5,h+10: dims=%dx%d, want %dx%d", p.width, p.height, w+5, h+10)
	}
	nw := w + 5
	for n := range h + 10 {
		if n < h {
			for x := range w {
				if got := p.pixels[n*nw+x]; got != colorRegister(n) {
					t.Errorf("relocate pixels[%d][%d]=%d, want %d", n, x, got, colorRegister(n))
				}
			}
			for x := w; x < nw; x++ {
				if got := p.pixels[n*nw+x]; got != regTransparent {
					t.Errorf("relocate new col pixels[%d][%d]=%d, want transparent", n, x, got)
				}
			}
		} else {
			for x := range nw {
				if got := p.pixels[n*nw+x]; got != regTransparent {
					t.Errorf("new row pixels[%d][%d]=%d, want transparent", n, x, got)
				}
			}
		}
	}

	gd, _, err := p.finish()
	if err != nil {
		t.Fatalf("finish: %v", err)
	}
	if gd.IsOpaque {
		t.Errorf("finished GraphicData.IsOpaque=true, want false (has transparent pixels)")
	}
}

// TestSixelHeight pins the height bits of the sixel parameter byte.
func TestSixelHeight(t *testing.T) {
	cases := []struct {
		in   sixelByte
		want int
	}{
		{0b000000, 0}, {0b000001, 1}, {0b000100, 3},
		{0b000101, 3}, {0b101111, 6},
	}
	for _, c := range cases {
		if got := c.in.height(); got != c.want {
			t.Errorf("sixel(%#b).height()=%d, want %d", uint8(c.in), got, c.want)
		}
	}
}

// TestSixelDots: the 6 dot bits, position 0 (top) → 5 (bottom).
func TestSixelDots(t *testing.T) {
	cases := []struct {
		in   sixelByte
		want [6]bool
	}{
		{0b000000, [6]bool{false, false, false, false, false, false}},
		{0b000001, [6]bool{true, false, false, false, false, false}},
		{0b000100, [6]bool{false, false, true, false, false, false}},
		{0b000101, [6]bool{true, false, true, false, false, false}},
		{0b101111, [6]bool{true, true, true, true, false, true}},
	}
	for _, c := range cases {
		if got := c.in.dots(); got != c.want {
			t.Errorf("sixel(%#b).dots()=%+v, want %+v", uint8(c.in), got, c.want)
		}
	}
}

// absDiffU8 is the HLS→RGB tolerance helper.
func absDiffU8(x, y uint8) uint8 {
	if x >= y {
		return x - y
	}
	return y - x
}
