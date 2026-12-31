package vt

import (
	"testing"

	"github.com/antgroup/hugescm/modules/graphics"
)

func TestGlyphFormatsCapabilityOverride(t *testing.T) {
	r := &outputRecorder{}
	e := NewEngine(r)
	s, err := e.CreateSurface(&SurfaceDesc{Cols: 20, Rows: 4})
	if err != nil {
		t.Fatal(err)
	}
	s.SetGlyphFormats([]uint8{graphics.GlyphFormatGlyf, graphics.GlyphFormatColrv0, graphics.GlyphFormatColrv1})
	s.Inject([]byte("\x1b_25a1;s\x1b\\"))
	if got := r.String(); got != "\x1b_25a1;s;fmt=glyf,colrv0,colrv1\x1b\\" {
		t.Fatalf("override support reply = %q", got)
	}
	r.reset()
	s.Inject([]byte("\x1b_25a1;r;cp=100000;fmt=vg;vb=0,0,24,24;fill=nonzero,fg:M0 0h4v4z\x1b\\"))
	if got := r.String(); got != "\x1b_25a1;r;cp=100000;status=1;reason=unsupported_format\x1b\\" {
		t.Fatalf("override vg reply = %q", got)
	}
	r.reset()
	s.SetGlyphFormats(nil)
	s.Inject([]byte("\x1b_25a1;s\x1b\\"))
	if got := r.String(); got != "\x1b_25a1;s;fmt=glyf,colrv0,colrv1,vg\x1b\\" {
		t.Fatalf("registered support reply = %q", got)
	}
}
