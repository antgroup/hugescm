package crosswords

import (
	"encoding/base64"
	"strings"
	"testing"
)

func TestGlyphSupportGraphemeCapability(t *testing.T) {
	term, _, pty := newSpyTerm(2, 20, 0)
	feed(term, "\x1b_25a1;s\x1b\\")
	if pty.String() != "\x1b_25a1;s;fmt=glyf,colrv0,colrv1,vg\x1b\\" {
		t.Fatalf("no-probe support reply = %q", pty.String())
	}
	pty.Reset()
	term.SetGlyphGraphemeProbe(func([]rune) bool { return true })
	feed(term, "\x1b_25a1;s\x1b\\")
	if pty.String() != "\x1b_25a1;s;fmt=glyf,colrv0,colrv1,vg;cap=grapheme\x1b\\" {
		t.Fatalf("probed support reply = %q", pty.String())
	}
}

func TestGlyphGraphemeQuery(t *testing.T) {
	term, _, pty := newSpyTerm(2, 20, 0)
	// Without the probe capability, grapheme queries answer unsupported.
	feed(term, "\x1b_25a1;q;grapheme=1f468,200d,1f469\x1b\\")
	if pty.String() != "\x1b_25a1;q;grapheme=1f468,200d,1f469;reason=unsupported\x1b\\" {
		t.Fatalf("unsupported grapheme reply = %q", pty.String())
	}
	pty.Reset()
	var got []rune
	term.SetGlyphGraphemeProbe(func(cps []rune) bool {
		got = append([]rune(nil), cps...)
		return true
	})
	feed(term, "\x1b_25a1;q;grapheme=1F468,200D,1F469\x1b\\")
	if pty.String() != "\x1b_25a1;q;grapheme=1f468,200d,1f469;status=system\x1b\\" {
		t.Fatalf("grapheme system reply = %q", pty.String())
	}
	if len(got) != 3 || got[0] != 0x1F468 || got[2] != 0x1F469 {
		t.Fatalf("probe cps = %v", got)
	}
	// Registered block codepoint alone: glossary; with a visible mark: empty.
	pty.Reset()
	feed(term, "\x1b_25a1;r;cp=100000;"+glyphEmptyPayload+"\x1b\\")
	pty.Reset()
	feed(term, "\x1b_25a1;q;grapheme=100000\x1b\\")
	if pty.String() != "\x1b_25a1;q;grapheme=100000;status=glossary\x1b\\" {
		t.Fatalf("registered grapheme reply = %q", pty.String())
	}
	pty.Reset()
	feed(term, "\x1b_25a1;q;grapheme=100000,301\x1b\\")
	if pty.String() != "\x1b_25a1;q;grapheme=100000,301;status=\x1b\\" {
		t.Fatalf("registered+mark reply = %q", pty.String())
	}
	pty.Reset()
	feed(term, "\x1b_25a1;q;grapheme=100000,fe0f\x1b\\")
	if pty.String() != "\x1b_25a1;q;grapheme=100000,fe0f;status=glossary\x1b\\" {
		t.Fatalf("registered+VS16 reply = %q", pty.String())
	}
	// A second visible base does not render as one unit.
	pty.Reset()
	feed(term, "\x1b_25a1;q;grapheme=61,62\x1b\\")
	if pty.String() != "\x1b_25a1;q;grapheme=61,62;status=\x1b\\" {
		t.Fatalf("two-base grapheme reply = %q", pty.String())
	}
}

func TestGlyphQueryMalformedFace(t *testing.T) {
	term, _, pty := newSpyTerm(2, 20, 0)
	want := "\x1b_25a1;q;reason=malformed_query\x1b\\"
	for _, body := range []string{
		"q",
		"q;cp=61;grapheme=61",
		"q;cp=110000",
		"q;cp=d800",
		"q;cp=61,62",
		"q;grapheme=",
		"q;grapheme=61,,62",
		"q;grapheme=61," + strings.Repeat("301,", 31) + "301",
	} {
		pty.Reset()
		feed(term, "\x1b_25a1;"+body+"\x1b\\")
		if pty.String() != want {
			t.Fatalf("%s reply = %q, want %q", body, pty.String(), want)
		}
	}
	// Query ordering: replies leave in request order.
	pty.Reset()
	feed(term, "\x1b_25a1;q;cp=61\x1b\\\x1b_25a1;q;cp=4e2d\x1b\\")
	if pty.String() != "\x1b_25a1;q;cp=61;status=\x1b\\\x1b_25a1;q;cp=4e2d;status=\x1b\\" {
		t.Fatalf("ordered replies = %q", pty.String())
	}
}

func TestGlyphV122NamespaceAndFormatOrder(t *testing.T) {
	term, _, pty := newSpyTerm(2, 20, 0)
	// Legacy PUA ranges are out of namespace.
	for _, cp := range []string{"e0a0", "f0000", "1003ff"} {
		pty.Reset()
		feed(term, "\x1b_25a1;r;cp="+cp+";"+glyphEmptyPayload+"\x1b\\")
		want := "\x1b_25a1;r;cp=" + cp + ";status=1;reason=out_of_namespace\x1b\\"
		if cp == "1003ff" {
			want = "\x1b_25a1;r;cp=1003ff;status=0\x1b\\"
		}
		if pty.String() != want {
			t.Fatalf("cp=%s reply = %q, want %q", cp, pty.String(), want)
		}
	}
	pty.Reset()
	feed(term, "\x1b_25a1;r;cp=100000;fmt=svg;AAAA\x1b\\")
	if pty.String() != "\x1b_25a1;r;cp=100000;status=1;reason=unsupported_format\x1b\\" {
		t.Fatalf("unsupported fmt reply = %q", pty.String())
	}
	// cp out of namespace wins over unsupported fmt.
	pty.Reset()
	feed(term, "\x1b_25a1;r;cp=41;fmt=svg;AAAA\x1b\\")
	if pty.String() != "\x1b_25a1;r;cp=41;status=1;reason=out_of_namespace\x1b\\" {
		t.Fatalf("order reply = %q", pty.String())
	}
	// Placement error wins over payload size.
	pty.Reset()
	big := strings.Repeat("A", 50000)
	feed(term, "\x1b_25a1;r;cp=100000;width=3;"+big+"\x1b\\")
	if pty.String() != "\x1b_25a1;r;cp=100000;status=1;reason=malformed_payload\x1b\\" {
		t.Fatalf("placement-before-payload reply = %q", pty.String())
	}
	// Oversize payload is payload_too_large.
	pty.Reset()
	feed(term, "\x1b_25a1;r;cp=100000;"+big+"\x1b\\")
	if pty.String() != "\x1b_25a1;r;cp=100000;status=1;reason=payload_too_large\x1b\\" {
		t.Fatalf("oversize reply = %q", pty.String())
	}
}

func TestGlyphV122PayloadCap32K(t *testing.T) {
	term, _, pty := newSpyTerm(2, 20, 0)
	ok := base64.StdEncoding.EncodeToString(make([]byte, 32*1024))
	feed(term, "\x1b_25a1;r;cp=100000;"+ok+"\x1b\\")
	if pty.String() != "\x1b_25a1;r;cp=100000;status=0\x1b\\" {
		t.Fatalf("32KiB payload reply = %q", pty.String())
	}
	pty.Reset()
	over := base64.StdEncoding.EncodeToString(make([]byte, 32*1024+1))
	feed(term, "\x1b_25a1;r;cp=100001;"+over+"\x1b\\")
	if pty.String() != "\x1b_25a1;r;cp=100001;status=1;reason=payload_too_large\x1b\\" {
		t.Fatalf("32KiB+1 payload reply = %q", pty.String())
	}
}

func TestGlyphClearReplyModes(t *testing.T) {
	term, _, pty := newSpyTerm(2, 20, 0)
	feed(term, "\x1b_25a1;r;cp=100000;"+glyphEmptyPayload+"\x1b\\")
	pty.Reset()
	feed(term, "\x1b_25a1;c;cp=100000;reply=2\x1b\\")
	if pty.Len() != 0 || term.glossary.contains(0x100000) {
		t.Fatalf("reply=2 success = %q contains=%v", pty.String(), term.glossary.contains(0x100000))
	}
	pty.Reset()
	feed(term, "\x1b_25a1;c;cp=41;reply=2\x1b\\")
	if pty.String() != "\x1b_25a1;c;cp=41;status=1;reason=out_of_namespace\x1b\\" {
		t.Fatalf("reply=2 failure = %q", pty.String())
	}
	pty.Reset()
	feed(term, "\x1b_25a1;c;cp=41;reply=0\x1b\\")
	if pty.Len() != 0 {
		t.Fatalf("reply=0 clear = %q", pty.String())
	}
}

func TestGlyphVGRegistration(t *testing.T) {
	term, _, pty := newSpyTerm(2, 20, 0)
	feed(term, "\x1b_25a1;r;cp=100000;fmt=vg;vb=0,0,24,24;fit=contain;align=start,end;width=2;fill=nonzero,fg:M2 2h20v20H2Z\x1b\\")
	if pty.String() != "\x1b_25a1;r;cp=100000;status=0\x1b\\" {
		t.Fatalf("vg reply = %q", pty.String())
	}
	list := term.ReadGlossary()
	if len(list) != 1 || list[0].Fmt != GlyphFmtVG || list[0].VG == nil || list[0].Width != 2 {
		t.Fatalf("vg export = %+v", list)
	}
	vg := list[0].VG
	if vg.AlignH != uint8(glyphAlignStartH) || vg.AlignV != uint8(glyphAlignStartV) || vg.Fit != uint8(glyphSizeContain) {
		t.Fatalf("vg layout = fit:%d align %d,%d", vg.Fit, vg.AlignH, vg.AlignV)
	}
	// Reject faces: missing vb, bad fit, baseline align, bad path.
	for _, body := range []string{
		"fill=nonzero,fg:M0 0h4",
		"vb=0,0,24,24;fit=height;fill=nonzero,fg:M0 0h4",
		"vb=0,0,24,24;align=center,baseline;fill=nonzero,fg:M0 0h4",
		"vb=0,0,24,24;fill=nonzero,fg:L1 1",
	} {
		pty.Reset()
		feed(term, "\x1b_25a1;r;cp=100001;fmt=vg;"+body+"\x1b\\")
		if pty.String() != "\x1b_25a1;r;cp=100001;status=1;reason=malformed_payload\x1b\\" {
			t.Fatalf("vg reject %q = %q", body, pty.String())
		}
	}
	// vg oversized payload / outline limits.
	pty.Reset()
	feed(term, "\x1b_25a1;r;cp=100001;fmt=vg;vb=0,0,24,24;"+strings.Repeat("M0 0h1", 6000)+"\x1b\\")
	if pty.String() != "\x1b_25a1;r;cp=100001;status=1;reason=payload_too_large\x1b\\" {
		t.Fatalf("vg oversize = %q", pty.String())
	}
	pty.Reset()
	feed(term, "\x1b_25a1;r;cp=100001;fmt=vg;vb=0,0,24,24;fill=nonzero,fg:M0 0"+strings.Repeat("h1", 2048)+"\x1b\\")
	if pty.String() != "\x1b_25a1;r;cp=100001;status=1;reason=outline_too_large\x1b\\" {
		t.Fatalf("vg segment cap = %q", pty.String())
	}
}

func TestGlyphVGPlacementIgnoresFontKeys(t *testing.T) {
	term, _, pty := newSpyTerm(2, 20, 0)
	// Invalid font keys are ignored for vg.
	for _, keys := range []string{"upm=0;", "upm=x;", "aw=0;lh=x;ymin=y;", "size=bogus;pad=9;"} {
		pty.Reset()
		feed(term, "\x1b_25a1;r;cp=100000;fmt=vg;vb=0,0,24,24;"+keys+"fill=nonzero,fg:M0 0h4v4z\x1b\\")
		if pty.String() != "\x1b_25a1;r;cp=100000;status=0\x1b\\" {
			t.Fatalf("vg keys %q rejected: %q", keys, pty.String())
		}
	}
	pty.Reset()
	feed(term, "\x1b_25a1;r;cp=100001;fmt=vg;vb=0,0,24,24;fit=cover;align=end,start;fill=nonzero,fg:M0 0h4v4z\x1b\\")
	reg := term.glossary.entries[0x100001]
	if reg.vg == nil || reg.vg.Fit != uint8(glyphSizeCover) || reg.vg.AlignH != uint8(glyphAlignEndH) || reg.vg.AlignV != uint8(glyphAlignEndV) {
		t.Fatalf("vg layout = %+v", reg.vg)
	}
	for _, keys := range []string{"align=center,baseline;", "fit=height;", "fit=advance;", "align=center;"} {
		pty.Reset()
		feed(term, "\x1b_25a1;r;cp=100002;fmt=vg;vb=0,0,24,24;"+keys+"fill=nonzero,fg:M0 0h4v4z\x1b\\")
		if pty.String() != "\x1b_25a1;r;cp=100002;status=1;reason=malformed_payload\x1b\\" {
			t.Fatalf("vg bad layout %q = %q", keys, pty.String())
		}
	}
}
