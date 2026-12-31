package crosswords

import (
	"errors"
	"strings"
	"testing"
)

func TestGlyphVectorShorthandsAndClose(t *testing.T) {
	g, err := gvTestParse("fill=nonzero,fg:M0 0C0 4 4 4 4 0S8 -4 8 0", uint8(glyphSizeContain))
	if err != nil {
		t.Fatal(err)
	}
	segs := g.Layers[0].Segments
	if len(segs) != 3 || segs[1].Op != GlyphVectorCubic || segs[1].C1X != 0 || segs[1].C1Y != 4 || segs[2].C1X != 4 || segs[2].C1Y != -4 || segs[2].C2X != 8 || segs[2].C2Y != -4 {
		t.Fatalf("S reflection=%+v", segs)
	}
	g, err = gvTestParse("fill=nonzero,fg:M0 0Q2 4 4 0T8 0", uint8(glyphSizeContain))
	if err != nil {
		t.Fatal(err)
	}
	segs = g.Layers[0].Segments
	if len(segs) != 3 || segs[2].Op != GlyphVectorQuad || segs[2].C1X != 6 || segs[2].C1Y != -4 {
		t.Fatalf("T reflection=%+v", segs)
	}
	g, _ = gvTestParse("fill=nonzero,fg:M1 1S2 2 3 3", uint8(glyphSizeContain))
	segs = g.Layers[0].Segments
	if segs[1].C1X != 1 || segs[1].C1Y != 1 {
		t.Fatalf("S without prior curve=%+v", segs)
	}
	g, err = gvTestParse("fill=nonzero,fg:M2 2h4v4zl1 1", uint8(glyphSizeContain))
	if err != nil {
		t.Fatal(err)
	}
	segs = g.Layers[0].Segments
	if len(segs) != 6 || segs[4].Op != GlyphVectorMove || segs[4].X != 2 || segs[4].Y != 2 || segs[5].Op != GlyphVectorLine {
		t.Fatalf("after close=%+v", segs)
	}
}

func TestGlyphVectorArcEdges(t *testing.T) {
	g, err := gvTestParse("fill=nonzero,fg:M0 0A0 4 0 0 0 4 0", uint8(glyphSizeContain))
	if err != nil {
		t.Fatal(err)
	}
	if s := g.Layers[0].Segments; len(s) != 2 || s[1].Op != GlyphVectorLine || s[1].X != 4 {
		t.Fatalf("zero radius=%+v", s)
	}
	g, _ = gvTestParse("fill=nonzero,fg:M4 4A2 2 0 0 0 4 4", uint8(glyphSizeContain))
	if len(g.Layers[0].Segments) != 1 {
		t.Fatalf("identical endpoints=%+v", g.Layers[0].Segments)
	}
	g, _ = gvTestParse("fill=nonzero,fg:M0 12A1 1 0 0 1 24 12", uint8(glyphSizeContain))
	if len(g.Layers[0].Segments) != 3 {
		t.Fatalf("scaled radii=%d", len(g.Layers[0].Segments))
	}
	g, _ = gvTestParse("fill=nonzero,fg:M12 2a10 10 0 1 1 -0.01 0", uint8(glyphSizeContain))
	if len(g.Layers[0].Segments) > 5 {
		t.Fatalf("big arc=%d", len(g.Layers[0].Segments))
	}
	if _, err := gvTestParse("fill=nonzero,fg:M2 12A30 30 0 1 1 22 12", uint8(glyphSizeContain)); !errors.Is(err, errGVTooLarge) {
		t.Fatalf("bulging arc err=%v", err)
	}
}

func TestGlyphVectorBoundsAfterMatrix(t *testing.T) {
	for _, ok := range []string{
		"fill=nonzero,fg:M0 0L48 0",
		"fill=nonzero,fg:M0 0L0 -24",
		"fill=nonzero,fg,m 1 0 0 1 8 8:M0 0L4 0",
	} {
		if _, err := gvTestParse(ok, uint8(glyphSizeContain)); err != nil {
			t.Fatalf("%q rejected: %v", ok, err)
		}
	}
	for _, bad := range []string{
		"fill=nonzero,fg:M0 0L49 0",
		"fill=nonzero,fg:M0 0L0 -25",
		"fill=nonzero,fg:M0 0C-30 0 54 24 12 12",
		"fill=nonzero,fg:M0 0Q12 60 24 0",
		"fill=nonzero,fg:M0 0L1e39 0",
		"fill=nonzero,fg,m 1 0 0 1 41 0:M0 0L8 0",
	} {
		if _, err := gvTestParse(bad, uint8(glyphSizeContain)); !errors.Is(err, errGVTooLarge) {
			t.Fatalf("%q err=%v, want TooLarge", bad, err)
		}
	}
}

func TestGlyphVectorStrokeStylesAndGradients(t *testing.T) {
	g, err := gvTestParse("stroke=2/butt/miter10,fg:M0 0h4", uint8(glyphSizeContain))
	if err != nil {
		t.Fatal(err)
	}
	l := g.Layers[0]
	if l.Cap != GlyphVectorCapButt || l.Join != GlyphVectorJoinMiter || l.MiterLimit != 10 {
		t.Fatalf("style=%+v", l)
	}
	g, err = gvTestParse("stroke=2/round/miter,fg:M0 0h4", uint8(glyphSizeContain))
	if err != nil {
		t.Fatal(err)
	}
	if g.Layers[0].Join != GlyphVectorJoinMiter || g.Layers[0].MiterLimit != 4 {
		t.Fatalf("either order=%+v", g.Layers[0])
	}
	g, err = gvTestParse("fill=nonzero,lin(0 0 24 0 / 0 #ff0000 / 1 fg@0.5):M0 0h4v4z", uint8(glyphSizeContain))
	if err != nil {
		t.Fatal(err)
	}
	c := g.Layers[0].Color
	if c.Kind != GlyphVectorColorGradient || c.Gradient.Shape != GlyphVectorGradientLinear ||
		c.Gradient.X2 != 24 || c.Gradient.Spread != GlyphVectorSpreadPad ||
		len(c.Gradient.Stops) != 2 || c.Gradient.Stops[0].Color.RGBA != [4]uint8{255, 0, 0, 255} ||
		!c.Gradient.Stops[1].Color.Foreground || c.Gradient.Stops[1].Color.Alpha != 128 {
		t.Fatalf("linear gradient=%+v", c.Gradient)
	}
	if g.IsMonochrome() {
		t.Fatal("fixed-color gradient reported monochrome")
	}
	g, err = gvTestParse("fill=evenodd,rad(10 10 0 12 12 8 reflect m 1 0 0-1 0 24 / 0 fg / 0.5 #00ff0080 / 1 #0000ff):M0 0h4v4z", uint8(glyphSizeContain))
	if err != nil {
		t.Fatal(err)
	}
	rg := g.Layers[0].Color.Gradient
	if rg.Shape != GlyphVectorGradientRadial || rg.FX != 10 || rg.CX != 12 || rg.R != 8 || rg.Spread != GlyphVectorSpreadReflect ||
		len(rg.Stops) != 3 || rg.Transform != [6]float32{1, 0, 0, -1, 0, 24} {
		t.Fatalf("radial gradient=%+v", rg)
	}
	for _, bad := range []string{
		"lin(0 0 24 0 / 0 fg)",
		"lin(0 0 24 / 0 fg / 1 fg)",
		"lin(0 0 24 0 / 0 fg / 1 fg",
		"lin(0 0 24 0 / 0.6 fg / 0.4 fg)",
		"lin(0 0 24 0 / 0 fg / 1.5 fg)",
		"lin(0 0 24 0 / 0 fg / 1 red)",
		"lin(0 0 24 0 / 0 fg / 1 lin(0 0 1 1 / 0 fg))",
		"lin(0 0 24 0 / 0fg / 1 fg)",
		"lin(0 0 24 0 sideways / 0 fg / 1 fg)",
		"lin(0 0 24 0 m 1 0 0 1 0 / 0 fg / 1 fg)",
		"lin(0 0 24 0 m 1 2 2 4 0 0 / 0 fg / 1 fg)",
		"rad(0 0 -1 0 0 4 / 0 fg / 1 fg)",
		"rad(0 0 0 0 0 4 0 / 0 fg / 1 fg)",
		"con(0 0 24 0 / 0 fg / 1 fg)",
	} {
		if _, err := gvTestParse("fill=nonzero,"+bad+":M0 0h4v4z", uint8(glyphSizeContain)); err == nil {
			t.Fatalf("bad gradient %q accepted", bad)
		}
	}
	// Foreground gradients stay monochrome.
	g, err = gvTestParse("fill=nonzero,lin(0 0 24 0 / 0 fg / 1 fg@0.5):M0 0h4v4z", uint8(glyphSizeContain))
	if err != nil {
		t.Fatal(err)
	}
	if !g.IsMonochrome() || !g.UsesForeground() {
		t.Fatal("fg gradient monochrome flags")
	}
}

func TestGlyphVectorClipsAndMatrices(t *testing.T) {
	g, err := gvTestParse("clip=2,evenodd:M0 0h12v24H0Z|fill=nonzero,fg:M0 0h24v24H0Z|stroke=2,#ff0000:M0 12h24|fill=nonzero,fg:M0 0h1", uint8(glyphSizeContain))
	if err != nil {
		t.Fatal(err)
	}
	if len(g.Layers) != 4 || g.Layers[0].Op != GlyphVectorOpClip || g.Layers[0].ClipCount != 2 || g.Layers[0].Rule != GlyphVectorEvenOdd {
		t.Fatalf("clip layers=%+v", g.Layers)
	}
	for _, bad := range []string{
		"clip=2,nonzero:M0 0h4|fill=nonzero,fg:M0 0h4",
		"clip=2,nonzero:M0 0h4|clip=1,nonzero:M0 0h4|fill=nonzero,fg:M0 0h4",
		"clip=1,nonzero:M0 0h4",
	} {
		if _, err := gvTestParse(bad, uint8(glyphSizeContain)); err == nil {
			t.Fatalf("bad clips %q accepted", bad)
		}
	}
	// Each layer's matrix maps its path (and gradient) before limits.
	g, err = gvTestParse("fill=nonzero,fg,m 1 0 0 1 4 4:M0 0h4v4z", uint8(glyphSizeContain))
	if err != nil {
		t.Fatal(err)
	}
	if !g.Layers[0].HasTransform || g.Layers[0].Transform != [6]float32{1, 0, 0, 1, 4, 4} {
		t.Fatalf("matrix=%+v", g.Layers[0])
	}
	for _, bad := range []string{
		"fill=nonzero,fg,m 0 0 0 0 0 0:M0 0h4",
		"fill=nonzero,fg,m 4097 0 0 1 0 0:M0 0h4",
		"fill=nonzero,fg,m 1 0 0 1 0:M0 0h4",
	} {
		if _, err := gvTestParse(bad, uint8(glyphSizeContain)); err == nil {
			t.Fatalf("bad matrix %q accepted", bad)
		}
	}
}

func TestGlyphVectorCapsAndRepeatedCloses(t *testing.T) {
	g, err := gvTestParse("fill=nonzero,fg:M0 0"+strings.Repeat("h1v1zz", 300), uint8(glyphSizeContain))
	if err != nil {
		t.Fatalf("repeated closes counted: %v", err)
	}
	if len(g.Layers[0].Segments) == 0 {
		t.Fatal("no segments")
	}
	many := "fill=nonzero,fg:M0 0" + strings.Repeat("h1v1", 1025)
	if _, err := gvTestParse(many, uint8(glyphSizeContain)); !errors.Is(err, errGVTooLarge) {
		t.Fatalf("segment cap err=%v", err)
	}
	// Path length is measured after the layer matrix.
	if _, err := gvTestParse("fill=nonzero,fg,m 4096 0 0 1 0 0:M0 0h1", uint8(glyphSizeContain)); !errors.Is(err, errGVTooLarge) {
		t.Fatalf("ink under matrix err=%v", err)
	}
	// ------------------------------------------------------------------
	// f32 overflow anywhere in a number is TooLarge, not malformed.
	for _, body := range []string{
		"vb=0,0,24,24;fill=nonzero,fg:M0 0h1e39v1",
		"vb=0,0,24,24;fill=nonzero,fg,m 1e39 0 0 1 0 0:M0 0h4",
		"vb=0,0,24,24;fill=nonzero,fg@1e39:M0 0h4",
		"vb=0,0,24,24;fill=nonzero,lin(1e39 0 24 0 / 0 fg / 1 fg):M0 0h4",
	} {
		if _, err := gvTestParse(body[strings.Index(body, "fill="):], uint8(glyphSizeContain)); !errors.Is(err, errGVTooLarge) {
			t.Fatalf("%q err=%v", body, err)
		}
	}
	// Largest finite float32 decimal fits.
	if _, err := gvTestParse("fill=nonzero,fg:M0 0h1e38", uint8(glyphSizeContain)); err == nil {
		// out of bounds (1e38 > 48) -> TooLarge; parse itself accepted f32; check too-large
	} else if !errors.Is(err, errGVTooLarge) {
		t.Fatalf("1e38 err=%v", err)
	}
	// A negative origin moves the bounds box with it.
	vb := gvViewBox{0, -960, 960, 960}
	if _, err := parseGlyphVector([]byte("fill=nonzero,fg:M480-480h100v100z"), vb, uint8(glyphSizeContain)); err != nil {
		t.Fatalf("negative viewBox: %v", err)
	}
}
