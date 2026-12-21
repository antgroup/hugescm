package files

// reader_test.go pins the doc fold and the media classification: hex,
// sniffed binary, text banners, image decode and the fallback reasons.

import (
	"bytes"
	"context"
	"image"
	"image/color"
	"image/png"
	"math"
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"

	"github.com/antgroup/hugescm/internal/serow/git"
	"github.com/antgroup/hugescm/modules/imgview"
)

// mediaFakeBackend answers only ReadRawAt: the probe window gets probe,
// the hex window gets raw. The embedded interface covers the rest (the
// test never calls it).
type mediaFakeBackend struct {
	git.RepoBackend
	probe []byte
	raw   []byte
	cut   bool
	full  int64
}

func (f *mediaFakeBackend) ReadRawAt(ctx context.Context, rev, path string, maxBytes int64) (git.Blob, error) {
	if maxBytes <= git.BlobSniffLen {
		return git.Blob{Content: f.probe, Size: int64(len(f.probe))}, nil
	}
	return git.Blob{Content: f.raw, Truncated: f.cut, Size: f.full}, nil
}

// TestNewDocKeepsRawText pins the save-fidelity carrier: Text is the
// exact bytes read, while Lines is the display split (CR stripped, the
// final newline's empty tail dropped).
func TestNewDocKeepsRawText(t *testing.T) {
	cases := []struct {
		in    string
		lines int
		last  string
	}{
		{"one\r\ntwo\r\n", 2, "two"},
		{"one\ntwo", 2, "two"},
		{"a\r\nb\nc\r", 3, "c"},
		{"\n", 1, ""},
		{"", 0, ""},
	}
	for _, c := range cases {
		doc := NewDoc("f.txt", "h", git.Blob{Content: []byte(c.in), Size: int64(len(c.in))})
		if doc.Text != c.in {
			t.Errorf("Text = %q, want the raw %q", doc.Text, c.in)
		}
		if len(doc.Lines) != c.lines {
			t.Errorf("%q split into %d lines, want %d: %q", c.in, len(doc.Lines), c.lines, doc.Lines)
			continue
		}
		if c.lines > 0 && doc.Lines[c.lines-1] != c.last {
			t.Errorf("%q's last line = %q, want %q", c.in, doc.Lines[c.lines-1], c.last)
		}
		for _, line := range doc.Lines {
			if strings.Contains(line, "\r") {
				t.Errorf("%q kept a CR in a display line: %q", c.in, line)
			}
		}
	}
}

// TestAttachMediaDoc checks hex, sniffed binary and text banners.
func TestAttachMediaDoc(t *testing.T) {
	// A small binary.
	raw := []byte("PNG\x00\x01\x02payload")
	doc := &Doc{Path: "logo.bin", Binary: true, Size: int64(len(raw))}
	if err := AttachMediaDoc(context.Background(), &mediaFakeBackend{raw: raw}, doc, ""); err != nil {
		t.Fatalf("small binary: %v", err)
	}
	if doc.Media != MediaHex || doc.HexCut || !strings.HasPrefix(doc.HexText, "00000000  50 4e 47") {
		t.Fatalf("small binary doc = media %d cut %v text %q", doc.Media, doc.HexCut, doc.HexText)
	}
	if doc.Truncated || !doc.Binary {
		t.Errorf("small binary flipped its flags: trunc=%v bin=%v", doc.Truncated, doc.Binary)
	}

	// An over-cap worktree binary: the probe says binary, the head is cut.
	big := &Doc{Path: "huge.bin", Truncated: true, Size: git.MaxHexBytes + 16}
	fake := &mediaFakeBackend{probe: []byte("ab\x00"), raw: raw, cut: true, full: git.MaxHexBytes + 16}
	if err := AttachMediaDoc(context.Background(), fake, big, ""); err != nil {
		t.Fatalf("over-cap binary: %v", err)
	}
	if big.Media != MediaHex || !big.HexCut || big.Truncated || !big.Binary || big.HexText == "" {
		t.Fatalf("over-cap binary doc = media %d cut %v trunc %v bin %v text %q",
			big.Media, big.HexCut, big.Truncated, big.Binary, big.HexText)
	}

	// An over-cap worktree TEXT file keeps the text banner.
	text := &Doc{Path: "big.log", Truncated: true, Size: git.MaxHexBytes + 16}
	if err := AttachMediaDoc(context.Background(), &mediaFakeBackend{probe: []byte("plain text")}, text, ""); err != nil {
		t.Fatalf("over-cap text: %v", err)
	}
	if text.Media != MediaText || !text.Truncated || text.HexText != "" {
		t.Errorf("over-cap text doc = media %d trunc %v text %q", text.Media, text.Truncated, text.HexText)
	}

	// A committed over-cap file never probes: the too-large banner stands.
	committed := &Doc{Path: "big.bin", Truncated: true, Size: git.MaxHexBytes + 16}
	if err := AttachMediaDoc(context.Background(), &mediaFakeBackend{probe: []byte("ab\x00")}, committed, "HEAD"); err != nil {
		t.Fatalf("committed over-cap: %v", err)
	}
	if committed.Media != MediaText || !committed.Truncated {
		t.Errorf("committed over-cap doc = media %d trunc %v", committed.Media, committed.Truncated)
	}
}

// TestFitImageRect pins the image face's one geometry rule: scale down
// to fit, never up past 1:1, centered with the same pad on every side.
func TestFitImageRect(t *testing.T) {
	area := ui.Rect{X: 100, Y: 50, W: 800, H: 600}
	// A big image scales down inside the padded box, aspect kept.
	dst, ok := FitImageRect(area, 1600, 1200, 16)
	if !ok {
		t.Fatal("big image did not fit")
	}
	if dst.W > 800-32 || dst.H > 600-32 {
		t.Errorf("big image = %+v, over the padded area", dst)
	}
	if math.Abs(float64(dst.W/dst.H)-1600.0/1200.0) > 0.01 {
		t.Errorf("big image aspect = %v, want 4:3", dst.W/dst.H)
	}
	if math.Abs(float64(dst.X+dst.W/2-(area.X+area.W/2))) > 0.01 ||
		math.Abs(float64(dst.Y+dst.H/2-(area.Y+area.H/2))) > 0.01 {
		t.Errorf("big image center = %v,%v, want the area's", dst.X+dst.W/2, dst.Y+dst.H/2)
	}
	// A small image keeps its pixels (no upscale), centered.
	dst, ok = FitImageRect(area, 100, 50, 16)
	if !ok || dst.W != 100 || dst.H != 50 {
		t.Errorf("small image = %+v ok=%v, want its own 100×50", dst, ok)
	}
	if dst.X != area.X+(area.W-100)/2 || dst.Y != area.Y+(area.H-50)/2 {
		t.Errorf("small image center = %v,%v", dst.X, dst.Y)
	}
	// Degenerate inputs answer false, never a negative rect.
	if _, ok := FitImageRect(area, 0, 10, 16); ok {
		t.Error("zero-width image fit")
	}
	if _, ok := FitImageRect(ui.Rect{W: 20, H: 20}, 10, 10, 16); ok {
		t.Error("area smaller than the pad fit")
	}
}

// TestAttachMediaDocImage checks image, cap and decode fallbacks.
func TestAttachMediaDocImage(t *testing.T) {
	pngBytes := testPNG(t, 4, 3)

	doc := &Doc{Path: "pic.png", Binary: true, Size: int64(len(pngBytes))}
	if err := AttachMediaDoc(context.Background(), &mediaFakeBackend{raw: pngBytes}, doc, ""); err != nil {
		t.Fatalf("image: %v", err)
	}
	if doc.Media != MediaImage || doc.Img == nil || doc.ImgW != 4 || doc.ImgH != 3 {
		t.Fatalf("image doc = media %d img %v %dx%d", doc.Media, doc.Img != nil, doc.ImgW, doc.ImgH)
	}
	if doc.MIME != "image/png" {
		t.Errorf("MIME = %q, want image/png", doc.MIME)
	}
	if doc.HexText != "" || doc.HexCut || doc.Note != "" {
		t.Errorf("image kept hex residue: text %q cut %v note %q", doc.HexText, doc.HexCut, doc.Note)
	}

	// The file cap: over 5 MiB falls back to hex with the reason.
	big := &Doc{Path: "big.png", Binary: true, Size: imgview.MaxImageBytes + 1}
	if err := AttachMediaDoc(context.Background(), &mediaFakeBackend{raw: pngBytes}, big, ""); err != nil {
		t.Fatalf("big image: %v", err)
	}
	if big.Media != MediaHex || !strings.Contains(big.Note, "too large") || big.HexText == "" {
		t.Errorf("big image doc = media %d note %q text %q", big.Media, big.Note, big.HexText)
	}

	// A PNG cut after its IHDR: the MIME sniff and DecodeConfig see a
	// PNG, the pixel decode cannot finish.
	broken := &Doc{Path: "broken.png", Binary: true, Size: 33}
	if err := AttachMediaDoc(context.Background(), &mediaFakeBackend{raw: pngBytes[:33]}, broken, ""); err != nil {
		t.Fatalf("broken image: %v", err)
	}
	if broken.Media != MediaHex || !strings.Contains(broken.Note, "could not be decoded") {
		t.Errorf("broken image doc = media %d note %q", broken.Media, broken.Note)
	}

	// The pixel-bomb guard is int64-safe and the ceiling is 32 Mi-pixels.
	if ImagePixelCapExceeded(100, 100) {
		t.Error("100×100 tripped the pixel cap")
	}
	if !ImagePixelCapExceeded(10000, 10000) {
		t.Error("100M pixels slipped the pixel cap")
	}
}

// testPNG encodes a w×h checkerboard PNG for the media decode tests.
func testPNG(t *testing.T, w, h int) []byte {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	for y := range h {
		for x := range w {
			r := uint8(40 + 200*x/max(w-1, 1))
			g := uint8(40 + 200*y/max(h-1, 1))
			b := uint8(80)
			if (x/8+y/8)%2 == 0 {
				r, g, b = 220, 90, 60
			}
			img.SetRGBA(x, y, color.RGBA{R: r, G: g, B: b, A: 255})
		}
	}
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		t.Fatalf("encode test png: %v", err)
	}
	return buf.Bytes()
}
