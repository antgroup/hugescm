package crosswords

import "github.com/antgroup/hugescm/modules/graphics"

func testGlyphRasterizer(reg graphics.GlyphRegistration, spanW, spanH, baselineY int, fg [4]uint8) (graphics.Glyph, bool) {
	return graphics.Glyph{Width: 1, Height: 1, Bytes: []byte{255}, BPP: 1}, true
}

func init() {
	for _, f := range []uint8{graphics.GlyphFormatGlyf, graphics.GlyphFormatColrv0, graphics.GlyphFormatColrv1, graphics.GlyphFormatVG} {
		if !graphics.GlyphFormatSupported(f) {
			graphics.RegisterGlyphRasterizer(f, testGlyphRasterizer)
		}
	}
}
