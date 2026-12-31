package crosswords

import (
	"errors"
	"strings"
	"testing"
)

func gvTestVB() gvViewBox { return gvViewBox{0, 0, 24, 24} }

func gvTestParse(payload string, fit uint8) (*GlyphVector, error) {
	return parseGlyphVector([]byte(payload), gvTestVB(), fit)
}

func TestGlyphVectorViewBox(t *testing.T) {
	for _, ok := range []string{"0,-960,960,960", "0 0 24 24", "0,0,24 24"} {
		if _, good := parseGVViewBox([]byte(ok)); !good {
			t.Fatalf("viewBox %q rejected", ok)
		}
	}
	for _, bad := range []string{"0,0,0,24", "0,0,24", "0,0,24,24,1", "0,0,1e7,24", "0,0,1,4097"} {
		if _, good := parseGVViewBox([]byte(bad)); good {
			t.Fatalf("viewBox %q accepted", bad)
		}
	}
}

func TestGlyphVectorLayersAndHeaders(t *testing.T) {
	g, err := gvTestParse("fill=nonzero,fg:M0 0h4v4z|fill=evenodd,#e5534b:M1 1h2v2z|stroke=2,fg@0.2:M0 0l4 4", uint8(glyphSizeContain))
	if err != nil {
		t.Fatal(err)
	}
	if len(g.Layers) != 3 {
		t.Fatalf("layers=%d", len(g.Layers))
	}
	l0 := g.Layers[0]
	if l0.Op != GlyphVectorOpFill || l0.Rule != GlyphVectorNonZero || !l0.Color.Solid.Foreground || l0.Color.Solid.Alpha != 255 {
		t.Fatalf("layer0=%+v", l0)
	}
	l1 := g.Layers[1]
	if l1.Rule != GlyphVectorEvenOdd || l1.Color.Solid.RGBA != [4]uint8{0xe5, 0x53, 0x4b, 0xff} {
		t.Fatalf("layer1=%+v", l1)
	}
	l2 := g.Layers[2]
	if l2.Op != GlyphVectorOpStroke || l2.Width != 2 || l2.Cap != GlyphVectorCapRound || l2.Join != GlyphVectorJoinRound || l2.MiterLimit != 4 || l2.Color.Solid.Alpha != 51 {
		t.Fatalf("layer2=%+v", l2)
	}
	if g.IsMonochrome() || !g.UsesForeground() {
		t.Fatalf("mono=%v usesFg=%v", g.IsMonochrome(), g.UsesForeground())
	}
}

func TestGlyphVectorBadHeaders(t *testing.T) {
	for _, payload := range []string{
		"M0 0h4",
		"fill,fg:M0 0h4",
		"fill=winding,fg:M0 0h4",
		"fill=nonzero:M0 0h4",
		"fill=nonzero,red:M0 0h4",
		"fill=nonzero,#fff:M0 0h4",
		"fill=nonzero,#+f+f+f:M0 0h4",
		"fill=nonzero,#ff00zz:M0 0h4",
		"fill=nonzero,fg@1.5:M0 0h4",
		"stroke=0,fg:M0 0h4",
		"stroke=25,fg:M0 0h4",
		"stroke=-1,fg:M0 0h4",
		"stroke=2/flat,fg:M0 0h4",
		"stroke=2/butt/sharp,fg:M0 0h4",
		"stroke=2/butt/miter0.5,fg:M0 0h4",
		"stroke=2/butt/miter/x,fg:M0 0h4",
		"stroke=2/,fg:M0 0h4",
		"clip=0,nonzero:M0 0h4",
		"clip=x,nonzero:M0 0h4",
		"clip=1,fg:M0 0h4",
		"fill=nonzero,fg:M0 0h4\n",
		"fill=nonzero,fg:M0 0\th4",
	} {
		if _, err := gvTestParse(payload, uint8(glyphSizeContain)); err == nil {
			t.Fatalf("payload %q accepted", payload)
		}
	}
}

func TestGlyphVectorPathGrammar(t *testing.T) {
	check := func(path string, want int) []GlyphVectorSegment {
		t.Helper()
		g, err := gvTestParse("fill=nonzero,fg:"+path, uint8(glyphSizeContain))
		if err != nil {
			t.Fatalf("%q: %v", path, err)
		}
		return g.Layers[0].Segments
	}
	segs := check("M1e1 1E1l.5.5-1+1", 3)
	if segs[0].Op != GlyphVectorMove || segs[0].X != 10 || segs[0].Y != 10 || segs[1].X != 10.5 || segs[2].X != 9.5 || segs[2].Y != 11.5 {
		t.Fatalf("edges=%+v", segs)
	}
	segs = check("m1 1 2 0 0 2", 3)
	if segs[0].X != 1 || segs[1].X != 3 || segs[1].Y != 1 || segs[2].X != 3 || segs[2].Y != 3 {
		t.Fatalf("relative move=%+v", segs)
	}
	if got := check("M2 12a4 4 0 0010 0", 2); len(got) <= 1 {
		t.Fatalf("packed arc=%+v", got)
	}
	two := check("M2 12a4 4 0 0 0 4 0 4 4 0 0 0 4 0", 3)
	last := two[len(two)-1]
	if last.X != 10 || last.Y != 12 {
		t.Fatalf("arc end=%+v", last)
	}
	for _, bad := range []string{
		"", "L1 1", "M0 0L1", "M0 0L10. 10", "M0 0L1 1,",
		"M0 0X1 1", "M0 0a4 4 0 2 0 4 0", "M0 0,L1 1", "M0 0L1e 1",
	} {
		if _, err := gvTestParse("fill=nonzero,fg:"+bad, uint8(glyphSizeContain)); err == nil {
			t.Fatalf("bad path %q accepted", bad)
		}
	}
}

func TestGlyphVectorLimits(t *testing.T) {
	// Segment cap.
	many := "fill=nonzero,fg:M0 0" + strings.Repeat("h1", 2048)
	if _, err := gvTestParse(many, uint8(glyphSizeContain)); !errors.Is(err, errGVTooLarge) {
		t.Fatalf("segment cap err=%v", err)
	}
	// Ink cap: a long line well inside the extent box only when the box is big.
	long := "fill=nonzero,fg:M0 0L100 0"
	if _, err := gvTestParse(long, uint8(glyphSizeContain)); err == nil {
		t.Fatal("out-of-bounds point accepted")
	}
	// Stroke wider than the viewBox.
	if _, err := gvTestParse("stroke=25,fg:M0 0h4", uint8(glyphSizeContain)); err == nil {
		t.Fatal("oversized stroke accepted")
	}
	// Gradient stops.
	if _, err := gvTestParse("fill=nonzero,lin(0 0 24 0 / 0 fg / 1 #ff0000):M0 0h4", uint8(glyphSizeContain)); err != nil {
		t.Fatalf("linear gradient rejected: %v", err)
	}
	if _, err := gvTestParse("fill=nonzero,rad(12 12 0 12 12 12 / 0 fg / 1 #ff0000):M0 0h4", uint8(glyphSizeContain)); err != nil {
		t.Fatalf("radial gradient rejected: %v", err)
	}
	if _, err := gvTestParse("fill=nonzero,lin(0 0 24 0 / 0 fg):M0 0h4", uint8(glyphSizeContain)); err == nil {
		t.Fatal("one-stop gradient accepted")
	}
	if _, err := gvTestParse("fill=nonzero,fg,m 1 0 0 1 0 0:M0 0h4", uint8(glyphSizeContain)); err != nil {
		t.Fatalf("matrix rejected: %v", err)
	}
	if _, err := gvTestParse("fill=nonzero,fg,m 0 0 0 0 0 0:M0 0h4", uint8(glyphSizeContain)); err == nil {
		t.Fatal("singular matrix accepted")
	}
}

func TestGlyphVectorVGLimitFit(t *testing.T) {
	// The limits are measured in the side fit maps onto the cell; a thin viewBox under cover is measured in its short side.
	vb := gvViewBox{0, 0, 1000, 1}
	fit := uint8(glyphSizeCover)
	if _, err := parseGlyphVector([]byte("fill=nonzero,fg:M0 0h1000"), vb, fit); !errors.Is(err, errGVTooLarge) {
		t.Fatalf("thin cover payload err=%v", err)
	}
	if _, err := parseGlyphVector([]byte("fill=nonzero,fg:M0 0h1000"), vb, uint8(glyphSizeContain)); err != nil {
		t.Fatalf("thin contain payload rejected: %v", err)
	}
}

func TestGlyphVectorWireRegister(t *testing.T) {
	term, _, pty := newSpyTerm(2, 20, 0)
	feed(term, "\x1b_25a1;r;cp=100000;fmt=vg;vb=0,0,24,24;fill=nonzero,fg:M2 2h20v20H2Z\x1b\\")
	if pty.String() != "\x1b_25a1;r;cp=100000;status=0\x1b\\" {
		t.Fatalf("vg register reply=%q", pty.String())
	}
	if !term.glossary.contains(0x100000) {
		t.Fatal("vg slot missing")
	}
	reg := term.ReadGlossary()[0]
	if reg.Fmt != GlyphFmtVG || reg.VG == nil || len(reg.VG.Layers) != 1 {
		t.Fatalf("exported vg registration=%+v", reg)
	}
}

func TestGlyphVectorFormatRequiresRegistration(t *testing.T) {
	term, _, pty := newSpyTerm(2, 20, 0)
	term.SetGlyphFormats([]uint8{GlyphFmtGlyf, GlyphFmtColrv0, GlyphFmtColrv1})
	feed(term, "\x1b_25a1;s\x1b\\")
	if pty.String() != "\x1b_25a1;s;fmt=glyf,colrv0,colrv1\x1b\\" {
		t.Fatalf("unregistered support reply = %q", pty.String())
	}
	pty.Reset()
	feed(term, "\x1b_25a1;r;cp=100000;fmt=vg;vb=0,0,24,24;fill=nonzero,fg:M2 2h20v20H2Z\x1b\\")
	if pty.String() != "\x1b_25a1;r;cp=100000;status=1;reason=unsupported_format\x1b\\" {
		t.Fatalf("unregistered vg reply = %q", pty.String())
	}
}
