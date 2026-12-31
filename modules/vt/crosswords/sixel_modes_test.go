package crosswords

import (
	"bytes"
	"testing"

	"github.com/antgroup/hugescm/modules/vt/parser"
)

// sixel_modes_test.go — the sixel device-palette carry and the DEC private placement modes: the palette a raster builds rides into the next one (xterm keeps one set of registers across images), ?80 (DECSDM) anchors the raster at the screen's top-left with the cursor untouched, and ?8452 lands the cursor on the raster's last row one column past its right edge.

// feedSixel drives one DCS sixel session through the parser exactly as the Williams Machine would.
func feedSixel(t *testing.T, term *Crosswords, body string) {
	t.Helper()
	parser.New().Advance(term, []byte("\x1bPq"+body+"\x1b\\"))
}

// TestSixelPaletteCarriesAcrossImages — the second image draws register 1 WITHOUT defining it and gets the first image's definition (a device palette, not a per-image default).
func TestSixelPaletteCarriesAcrossImages(t *testing.T) {
	term, _, _ := newSpyTerm(5, 20, 0)
	feedSixel(t, term, "\"1;1;1;6#1;2;100;0;0~") // define register 1 as saturated red, draw a 1×6 red band
	feedSixel(t, term, "\"1;1;1;6#1~")           // draw a 1×6 band on register 1, defined nowhere

	images := term.ReadGraphics()
	if len(images) != 2 {
		t.Fatalf("graphics=%d, want 2", len(images))
	}
	pix := images[1].Data.Pixels
	if len(pix) < 4 {
		t.Fatal("second image has no pixels")
	}
	if pix[0] != 255 || pix[1] != 0 || pix[2] != 0 || pix[3] != 255 {
		t.Fatalf("second image's register 1 = (%d,%d,%d,%d), want the carried red (255,0,0,255)", pix[0], pix[1], pix[2], pix[3])
	}
}

// TestSixel8452CursorBesideImage — ?8452: the cursor lands on the raster's last placed row, one column past its right edge.
func TestSixel8452CursorBesideImage(t *testing.T) {
	term, _, _ := newSpyTerm(5, 20, 0)
	term.SetCellSize(10, 6, 200, 30, 1)
	// A 1-px-wide, 12-px-high raster booked over two 6-px rows at cursor (1,2): the endpoint is the
	// second booked row, column 3.
	feedDCS(t, term, "\x1b[2;3H\x1b[?8452h\x1bPq\"1;1;1;12#1;2;100;0;0?\x1b\\")

	images := term.ReadGraphics()
	if len(images) != 1 {
		t.Fatalf("graphics=%d, want 1", len(images))
	}
	// Raster attrs `#!12` size the picture 1 wide × 12 high so the footprint math has real dims.
	if got := images[0].Data.Width; got != 1 || images[0].Data.Height != 12 {
		t.Fatalf("raster %dx%d, want 1x12", got, images[0].Data.Height)
	}
	pos := term.grid.CursorPos()
	if pos.Row != 2 || pos.Col != 3 {
		t.Fatalf("?8452 cursor = (%d,%d), want the raster's last row at its right edge (2,3)", pos.Row, pos.Col)
	}
}

// TestSixelModesDECRQM — both modes report real state, unknown-by-default.
func TestSixelModesDECRQM(t *testing.T) {
	term, _, pty := newSpyTerm(5, 20, 0)
	feedDCS(t, term, "\x1b[?80$p\x1b[?8452$p")
	want := []byte("\x1b[?80;2$y\x1b[?8452;2$y")
	if !bytes.Equal(pty.Bytes(), want) {
		t.Fatalf("DECRQM defaults = %q, want %q", pty.Bytes(), want)
	}
	pty.Reset()
	feedDCS(t, term, "\x1b[?80h\x1b[?8452h\x1b[?80$p\x1b[?8452$p")
	want = []byte("\x1b[?80;1$y\x1b[?8452;1$y")
	if !bytes.Equal(pty.Bytes(), want) {
		t.Fatalf("DECRQM set = %q, want %q", pty.Bytes(), want)
	}
}

// TestSixelPaletteSurvivesDECSTRAndRIS pins the accepted divergence: the shared sixel registers are device state and survive DECSTR/RIS (rio parity; Windows Terminal resets its first 16 on soft reset).
func TestSixelPaletteSurvivesDECSTRAndRIS(t *testing.T) {
	for _, tc := range []struct {
		name string
		seq  string
	}{
		{"DECSTR", "\x1b[!p"},
		{"RIS", "\x1bc"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			term, _, _ := newSpyTerm(5, 20, 0)
			feedSixel(t, term, "\"1;1;1;6#1;2;100;0;0~")
			feed(term, tc.seq)
			feedSixel(t, term, "\"1;1;1;6#1~")
			images := term.ReadGraphics()
			if len(images) == 0 {
				t.Fatalf("no graphics after %s", tc.name)
			}
			pix := images[len(images)-1].Data.Pixels
			if len(pix) < 4 || pix[0] != 255 || pix[1] != 0 || pix[2] != 0 || pix[3] != 255 {
				t.Fatalf("%s: register 1 = %v, want the carried red (255,0,0,255)", tc.name, pix[:min(4, len(pix))])
			}
		})
	}
}
