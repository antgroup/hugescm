package crosswords

import (
	"bytes"
	"strings"
	"testing"

	"github.com/antgroup/hugescm/modules/vt/grid"
)

func TestOSC21ParserVectors(t *testing.T) {
	body := []byte("foreground=?;background=rgb:f0/f8/ff;cursor=aliceblue;cursor_text;visual_bell=;selection_foreground=#xxxyyzz;selection_background=?;selection_background=#aabbcc;2=?;3=rgbi:1.0/1.0/1.0")
	reqs, ok := parseKittyColorRequests(body)
	if !ok {
		t.Fatal("parseKittyColorRequests rejected the ghostty vector")
	}
	if len(reqs) != 9 {
		t.Fatalf("requests=%d want 9: %+v", len(reqs), reqs)
	}
	checks := []struct {
		idx    int
		action kittyColorAction
		target kittyColorTarget
		color  ColorRGB
	}{
		{0, kittyColorQuery, kittyColorTarget{special: kittyColorForeground}, ColorRGB{}},
		{1, kittyColorSet, kittyColorTarget{special: kittyColorBackground}, ColorRGB{0xf0, 0xf8, 0xff}},
		{2, kittyColorSet, kittyColorTarget{special: kittyColorCursor}, ColorRGB{0xf0, 0xf8, 0xff}},
		{3, kittyColorReset, kittyColorTarget{special: kittyColorCursorText}, ColorRGB{}},
		{4, kittyColorReset, kittyColorTarget{special: kittyColorVisualBell}, ColorRGB{}},
		{5, kittyColorQuery, kittyColorTarget{special: kittyColorSelectionBackground}, ColorRGB{}},
		{6, kittyColorSet, kittyColorTarget{special: kittyColorSelectionBackground}, ColorRGB{0xaa, 0xbb, 0xcc}},
		{7, kittyColorQuery, kittyColorTarget{palette: true, index: 2}, ColorRGB{}},
		{8, kittyColorSet, kittyColorTarget{palette: true, index: 3}, ColorRGB{0xff, 0xff, 0xff}},
	}
	for _, c := range checks {
		r := reqs[c.idx]
		if r.action != c.action || r.target != c.target || r.color != c.color {
			t.Fatalf("req[%d]=%+v want action=%d target=%+v color=%+v", c.idx, r, c.action, c.target, c.color)
		}
	}
	if reqs, ok := parseKittyColorRequests(nil); !ok || len(reqs) != 0 {
		t.Fatalf("empty body = %+v ok=%v", reqs, ok)
	}
	if _, ok := parseKittyColorRequests([]byte("21;")); !ok {
		t.Fatal("no-key body rejected")
	}
}

func TestKittyRGBParse(t *testing.T) {
	valid := []struct {
		in   string
		want ColorRGB
	}{
		{"rgbi:1.0/0/0", ColorRGB{255, 0, 0}},
		{"rgb:7f/a0a0/0", ColorRGB{127, 160, 0}},
		{"rgb:f/ff/fff", ColorRGB{255, 255, 255}},
		{"#ffffff", ColorRGB{255, 255, 255}},
		{"#fff", ColorRGB{255, 255, 255}},
		{"#fffffffff", ColorRGB{255, 255, 255}},
		{"#ffffffffffff", ColorRGB{255, 255, 255}},
		{"#ff0010", ColorRGB{255, 0, 16}},
		{"0A0B0C", ColorRGB{10, 11, 12}},
		{"FFFFFF", ColorRGB{255, 255, 255}},
		{"FFF", ColorRGB{255, 255, 255}},
		{"#345", ColorRGB{51, 68, 85}},
		{" #AABBCC   ", ColorRGB{170, 187, 204}},
		{"black", ColorRGB{0, 0, 0}},
		{"red", ColorRGB{255, 0, 0}},
		{"green", ColorRGB{0, 255, 0}},
		{"blue", ColorRGB{0, 0, 255}},
		{"white", ColorRGB{255, 255, 255}},
		{"LawnGreen", ColorRGB{124, 252, 0}},
		{"medium spring green", ColorRGB{0, 250, 154}},
		{" Forest Green ", ColorRGB{34, 139, 34}},
		{"\tForestGreen\t", ColorRGB{34, 139, 34}},
	}
	for _, tc := range valid {
		got, ok := parseKittyRGB([]byte(tc.in))
		if !ok || got != tc.want {
			t.Errorf("parseKittyRGB(%q) = (%+v,%v) want %+v", tc.in, got, ok, tc.want)
		}
	}
	for _, in := range []string{
		"", "  ", "rgb;", "rgb:", ":a/a/a", "a/a/a", "rgb:a/a/a/", "rgb:00000///",
		"rgb:000/", "rgbi:a/a/a", "rgb:0.5/0.0/1.0", "rgb:not/hex/zz", "#", "#ff",
		"#ffff", "#fffff", "#gggggg", "#12345", "12345", "nosuchcolor", "rgb:f_f/0/0",
		"#f_f000000",
	} {
		if got, ok := parseKittyRGB([]byte(in)); ok {
			t.Errorf("parseKittyRGB(%q) accepted as %+v", in, got)
		}
	}
}

func TestKittyFractionParse(t *testing.T) {
	valid := map[string]float64{"0": 0, "1": 1, "0.5": 0.5, "0.25": 0.25, "1.0": 1, ".5": 0.5, "1.": 1, "+0.5": 0.5, "-0": 0, "-0.000": 0, "00.00": 0}
	for in, want := range valid {
		got, ok := kittyFraction([]byte(in))
		if !ok || got != want {
			t.Errorf("kittyFraction(%q) = (%v,%v) want %v", in, got, ok, want)
		}
	}
	for _, in := range []string{"", ".", "+", "-", "+.", "-0.5", "-1", "1.0000001", "2", "255", " 0.5", "0.5 ", "1e-1", "0x0.8", "0..5", "0.5.5", "0.5x", "abc"} {
		if got, ok := kittyFraction([]byte(in)); ok {
			t.Errorf("kittyFraction(%q) accepted as %v", in, got)
		}
	}
}

func TestOSC21RoundTripAndReplies(t *testing.T) {
	term, spy, pty := newSpyTerm(1, 4, 0)
	feed(term, "\x1b]21;2=#102030;foreground=rgb:aa/bb/cc;selection_background=#010203;cursor_text=red\x07")
	if c := term.ReadPaletteColor(2); c == nil || *c != (ColorRGB{0x10, 0x20, 0x30}) {
		t.Fatalf("palette 2=%v", c)
	}
	if c := term.ReadPaletteColor(int(grid.NamedForeground)); c == nil || *c != (ColorRGB{0xaa, 0xbb, 0xcc}) {
		t.Fatalf("foreground=%v", c)
	}
	if c := term.specialColorGet(SpecialHighlightBackground); c == nil || *c != (ColorRGB{1, 2, 3}) {
		t.Fatalf("selection_background=%v", c)
	}
	if c := term.specialColorGet(SpecialCursorText); c == nil || *c != (ColorRGB{0xff, 0, 0}) {
		t.Fatalf("cursor_text=%v", c)
	}

	feed(term, "\x1b]21;2=?;foreground=?;selection_background=?;cursor_text=?\x07")
	want := "\x1b]21;2=rgb:10/20/30;foreground=rgb:aa/bb/cc;selection_background=rgb:01/02/03;cursor_text=rgb:ff/00/00\x07"
	if got := pty.String(); got != want {
		t.Fatalf("reply=%q want %q", got, want)
	}
	pty.Reset()
	// ST terminator mirrors.
	feed(term, "\x1b]21;2=?\x1b\\")
	if got, want := pty.String(), "\x1b]21;2=rgb:10/20/30\x1b\\"; got != want {
		t.Fatalf("ST reply=%q want %q", got, want)
	}
	pty.Reset()
	// Bare key and key= both reset.
	feed(term, "\x1b]21;2;foreground;selection_background;cursor_text\x07")
	if term.ReadPaletteColor(2) != nil || term.ReadPaletteColor(int(grid.NamedForeground)) != nil ||
		term.specialColorGet(SpecialHighlightBackground) != nil || term.specialColorGet(SpecialCursorText) != nil {
		t.Fatal("reset did not clear all targets")
	}
	feed(term, "\x1b]21;2=?;foreground=?;selection_background=?;cursor_text=?\x07")
	if got := pty.String(); got != "" {
		t.Fatalf("unresolved query replied: %q", got)
	}
	_ = spy
}

type osc21QueryDelegate struct {
	spyDelegate
	colors   map[int]*ColorRGB
	specials map[SpecialColor]*ColorRGB
}

func (d *osc21QueryDelegate) OnColorQuery(index int) *ColorRGB             { return d.colors[index] }
func (d *osc21QueryDelegate) OnSpecialColorQuery(k SpecialColor) *ColorRGB { return d.specials[k] }

func TestOSC21ResolverQueriesAndInvalidEntries(t *testing.T) {
	term := newTerm(1, 4, 0)
	pty := &bytes.Buffer{}
	term.SetPTYWriter(pty)
	pal := ColorRGB{0x11, 0x22, 0x33}
	fg := ColorRGB{0x44, 0x55, 0x66}
	sel := ColorRGB{0x77, 0x88, 0x99}
	ct := ColorRGB{0xaa, 0xbb, 0xcc}
	d := &osc21QueryDelegate{
		colors:   map[int]*ColorRGB{2: &pal, int(grid.NamedForeground): &fg},
		specials: map[SpecialColor]*ColorRGB{SpecialHighlightForeground: &sel, SpecialCursorText: &ct},
	}
	term.SetDelegate(d)
	feed(term, "\x1b]21;2=?;foreground=?;selection_foreground=?;cursor_text=?;bogus=?\x1b\\")
	want := "\x1b]21;2=rgb:11/22/33;foreground=rgb:44/55/66;selection_foreground=rgb:77/88/99;cursor_text=rgb:aa/bb/cc\x1b\\"
	if got := pty.String(); got != want {
		t.Fatalf("resolver reply=%q want %q", got, want)
	}
	// Invalid entries skip only themselves; later valid keys still apply.
	pty.Reset()
	feed(term, "\x1b]21;bogus=1;3=nope;4=#010203;999=red;foreground=\x07")
	if c := term.ReadPaletteColor(4); c == nil || *c != (ColorRGB{1, 2, 3}) {
		t.Fatalf("valid entry after invalid skipped: %v", c)
	}
	if c := term.ReadPaletteColor(3); c != nil {
		t.Fatalf("invalid entry applied: %v", c)
	}
	if c := term.ReadPaletteColor(int(grid.NamedForeground)); c != nil {
		t.Fatalf("foreground reset failed: %v", c)
	}
}

func TestKittyColorRequestLimit(t *testing.T) {
	body := []byte(strings.Repeat(";2", kittyColorMaxRequests))
	reqs, ok := parseKittyColorRequests(body)
	if !ok || len(reqs) != kittyColorMaxRequests {
		t.Fatalf("at limit: len=%d ok=%v", len(reqs), ok)
	}
	body = append(body, []byte(";2")...)
	if _, ok := parseKittyColorRequests(body); ok {
		t.Fatal("over-limit request list accepted")
	}
}

func TestOSC21SnapshotAndFormatStateRoundTrip(t *testing.T) {
	src := New(2, 10, 0, CursorShapeBlock)
	src.Advance([]byte("\x1b]21;cursor_text=#112233;visual_bell=#445566;second_transparent_background=#778899;selection_foreground=#aabbcc\x07"))
	blob, ok := src.EncodeStateBinary()
	if !ok {
		t.Fatal("EncodeStateBinary refused")
	}
	dst := New(2, 10, 0, CursorShapeBlock)
	if err := dst.ApplyStateBinary(blob); err != nil {
		t.Fatalf("ApplyStateBinary: %v", err)
	}
	for _, tc := range []struct {
		kind SpecialColor
		want ColorRGB
	}{
		{SpecialCursorText, ColorRGB{0x11, 0x22, 0x33}},
		{SpecialVisualBell, ColorRGB{0x44, 0x55, 0x66}},
		{SpecialSecondTransparentBackground, ColorRGB{0x77, 0x88, 0x99}},
		{SpecialHighlightForeground, ColorRGB{0xaa, 0xbb, 0xcc}},
	} {
		if c := dst.specialColorGet(tc.kind); c == nil || *c != tc.want {
			t.Fatalf("snapshot kind %d=%v want %+v", tc.kind, c, tc.want)
		}
	}
	replay := New(2, 10, 0, CursorShapeBlock)
	replay.Advance(src.FormatState())
	for _, tc := range []struct {
		kind SpecialColor
		want ColorRGB
	}{
		{SpecialCursorText, ColorRGB{0x11, 0x22, 0x33}},
		{SpecialVisualBell, ColorRGB{0x44, 0x55, 0x66}},
		{SpecialSecondTransparentBackground, ColorRGB{0x77, 0x88, 0x99}},
		{SpecialHighlightForeground, ColorRGB{0xaa, 0xbb, 0xcc}},
	} {
		if c := replay.specialColorGet(tc.kind); c == nil || *c != tc.want {
			t.Fatalf("replay kind %d=%v want %+v", tc.kind, c, tc.want)
		}
	}
}
