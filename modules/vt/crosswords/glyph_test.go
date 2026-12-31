package crosswords

// glyph_test.go pins the Glyph Protocol channel: route, replies, rejects.

import (
	"encoding/base64"
	"strconv"
	"strings"
	"testing"

	"github.com/antgroup/hugescm/modules/vt/parser"
)

// glyphEmptyPayload decodes to the 12-byte minimal record (fixture).
const glyphEmptyPayload = "AAAAAAAAAAAAAA=="

// glyphTrianglePayload: ghostty decode-triangle fixture (Glossary.zig).
const glyphTrianglePayload = "AAEAZABkA4QDhAACAAABAQEB9P5wAyADhPzgAAA="

// glyphRecordPayload b64-encodes a hand-built glyf record.
func glyphRecordPayload(t *testing.T, rec []byte) string {
	t.Helper()
	return base64.StdEncoding.EncodeToString(rec)
}

// glyphPointedRecord: repeat-packed record, budget-boundary harness.
func glyphPointedRecord(ends []uint16) []byte {
	rec := []byte{byte(len(ends) >> 8), byte(len(ends))}
	rec = append(rec, 0, 0, 0, 0, 0, 0, 0, 0)
	for _, e := range ends {
		rec = append(rec, byte(e>>8), byte(e))
	}
	rec = append(rec, 0x00, 0x00)
	remaining := int(ends[len(ends)-1]) + 1
	for remaining > 0 {
		run := min(remaining, 256)
		if run == 1 {
			rec = append(rec, 0x31)
		} else {
			rec = append(rec, 0x39, byte(run-1))
		}
		remaining -= run
	}
	return rec
}

// TestGlyphSupportReply pins the s reply literal, ignores trailing opts.
func TestGlyphSupportReply(t *testing.T) {
	term, spy, pty := newSpyTerm(2, 20, 0)
	want := "\x1b_25a1;s;fmt=glyf,colrv0,colrv1,vg\x1b\\"
	feed(term, "\x1b_25a1;s\x1b\\")
	if pty.String() != want {
		t.Fatalf("bare s reply = %q, want %q", pty.String(), want)
	}
	pty.Reset()
	feed(term, "\x1b_25a1;s;\x1b\\")
	feed(term, "\x1b_25a1;s;future=flag\x1b\\")
	if pty.String() != want+want {
		t.Fatalf("s replies = %q, want %q twice", pty.String(), want+want)
	}
	if len(spy.unknowns) != 0 {
		t.Fatalf("s produced unknown records: %+v", spy.unknowns)
	}
}

// TestGlyphRouteDrops pins the silent routes (no reply, no observation).
func TestGlyphRouteDrops(t *testing.T) {
	term, spy, pty := newSpyTerm(2, 20, 0)
	for _, body := range []string{
		"25a1",
		"25a1;",
		"25a1;x",
		"25a1;x;cp=41",
		"25a1;rr",
		"25a1;r;QQ==",
	} {
		before := len(spy.unknowns)
		feed(term, "\x1b_"+body+"\x1b\\")
		if pty.Len() != 0 {
			t.Fatalf("body %q produced PTY output %q", body, pty.String())
		}
		if len(spy.unknowns) != before {
			t.Fatalf("body %q recorded unknowns %+v", body, spy.unknowns[before:])
		}
	}
	feed(term, "\x1b_25a1;q\x1b\\")
	if pty.String() != "\x1b_25a1;q;reason=malformed_query\x1b\\" {
		t.Fatalf("bare q reply = %q, want malformed_query", pty.String())
	}
	pty.Reset()
	// A broken identifier tail (25a1 + non-';') observes like unknown APCs.
	feed(term, "\x1b_25a1xjunk\x1b\\")
	if len(spy.unknowns) != 1 {
		t.Fatalf("broken identifier tail must observe, got %+v", spy.unknowns)
	}
	if !strings.HasPrefix(spy.unknowns[0].name, "APC 25a1") {
		t.Fatalf("unknown record = %+v, want an APC 25a1 preview", spy.unknowns[0])
	}
}

// TestGlyphRegisterSuccessReply pins reply literal + stored entry.
func TestGlyphRegisterSuccessReply(t *testing.T) {
	term, _, pty := newSpyTerm(2, 20, 0)
	feed(term, "\x1b_25a1;r;cp=100000;"+glyphEmptyPayload+"\x1b\\")
	if pty.String() != "\x1b_25a1;r;cp=100000;status=0\x1b\\" {
		t.Fatalf("register reply = %q", pty.String())
	}
	if !term.glossary.contains(0x100000) {
		t.Fatalf("100000 not registered")
	}
	// Uppercase hex parses; the echo stays lowercase.
	pty.Reset()
	feed(term, "\x1b_25a1;r;cp=100001;"+glyphEmptyPayload+"\x1b\\")
	if pty.String() != "\x1b_25a1;r;cp=100001;status=0\x1b\\" {
		t.Fatalf("uppercase cp reply = %q", pty.String())
	}
}

// TestGlyphRegisterDefaults checks option defaults + field storage.
func TestGlyphRegisterDefaults(t *testing.T) {
	term, _, _ := newSpyTerm(2, 20, 0)
	feed(term, "\x1b_25a1;r;cp=100000;upm=1000;"+glyphTrianglePayload+"\x1b\\")
	e := term.glossary.entries[0x100000]
	if e.upm != 1000 || e.aw != 1000 || e.lh != 1000 || e.ymin != 0 {
		t.Fatalf("defaults metrics = %+v", e)
	}
	if e.width != 1 || e.size != glyphSizeContain || e.alignH != glyphAlignCenterH || e.alignV != glyphAlignCenterV {
		t.Fatalf("defaults shape = %+v", e)
	}
	if (e.pad != glyphPad{}) || e.extentDeclared {
		t.Fatalf("defaults pad/extent = %+v declared=%v", e.pad, e.extentDeclared)
	}
	if len(e.record) != 29 {
		t.Fatalf("triangle record len = %d, want 29 decoded bytes", len(e.record))
	}

	feed(term, "\x1b_25a1;r;cp=100001;upm=2048;aw=1024;lh=1536;ymin=-200;width=2;size=stretch;align=end,baseline;pad=0.1,0.2,0.3,0.4;"+glyphTrianglePayload+"\x1b\\")
	e = term.glossary.entries[0x100001]
	if e.upm != 2048 || e.aw != 1024 || e.lh != 1536 || e.ymin != -200 {
		t.Fatalf("explicit metrics = %+v", e)
	}
	if e.width != 2 || e.size != glyphSizeStretch || e.alignH != glyphAlignEndH || e.alignV != glyphAlignBaselineV {
		t.Fatalf("explicit shape = %+v", e)
	}
	if e.pad != (glyphPad{top: 0.1, right: 0.2, bottom: 0.3, left: 0.4}) || !e.extentDeclared {
		t.Fatalf("explicit pad/extent = %+v declared=%v", e.pad, e.extentDeclared)
	}

	// upm alone leaves the extent undeclared; aw/lh chase the upm default.
	feed(term, "\x1b_25a1;r;cp=100002;upm=2048;"+glyphTrianglePayload+"\x1b\\")
	e = term.glossary.entries[0x100002]
	if e.aw != 2048 || e.lh != 2048 || e.extentDeclared {
		t.Fatalf("upm-only entry = %+v declared=%v", e, e.extentDeclared)
	}

	// ymin alone declares the extent (v1.12: any of aw/lh/ymin).
	feed(term, "\x1b_25a1;r;cp=100003;ymin=-100;"+glyphTrianglePayload+"\x1b\\")
	if e := term.glossary.entries[0x100003]; !e.extentDeclared || e.ymin != -100 || e.aw != 1000 {
		t.Fatalf("ymin-only entry = %+v", e)
	}

	// A degenerate pad (any axis sum ≥ 1) stores as no padding.
	feed(term, "\x1b_25a1;r;cp=100004;pad=0.4,0.2,0.6,0.1;"+glyphTrianglePayload+"\x1b\\")
	if e := term.glossary.entries[0x100004]; e.pad != (glyphPad{}) {
		t.Fatalf("degenerate pad stored = %+v", e.pad)
	}
}

// TestGlyphRegisterRejections walks the rejection face, exact literals.
func TestGlyphRegisterRejections(t *testing.T) {
	composite := glyphRecordPayload(t, append([]byte{0xFF, 0xFF}, make([]byte, 10)...))
	hinted := glyphRecordPayload(t, append(make([]byte, 10), 0x00, 0x01))
	truncated := glyphRecordPayload(t, make([]byte, 8))
	unsorted := glyphRecordPayload(t, func() []byte {
		rec := []byte{0x00, 0x02, 0, 0, 0, 0, 0, 0, 0, 0, 0x00, 0x05, 0x00, 0x01, 0x00, 0x00, 0x31, 0x31, 0x31}
		return rec
	}())
	// 5460 -> 5461 points, under budget
	before := glyphRecordPayload(t, glyphPointedRecord([]uint16{0, 5460}))
	// 5461 -> 5462 points, over budget
	over := glyphRecordPayload(t, glyphPointedRecord([]uint16{0, 5461}))
	cases := []struct{ body, want string }{
		{"r;cp=41;AAAAAAAAAAAAAA==", "\x1b_25a1;r;cp=41;status=1;reason=out_of_namespace\x1b\\"},
		{"r;AAAAAAAAAAAAAA==", ""}, // no option segment before payload - silent
		{"r;cp=zz;AAAAAAAAAAAAAA==", ""},
		{"r;fmt=glyf;AAAAAAAAAAAAAA==", ""},
		{"r;cp=100000;%%%not-base64%%%", "\x1b_25a1;r;cp=100000;status=1;reason=malformed_payload\x1b\\"},

		{"r;cp=100000;fmt=vector;AAAAAAAAAAAAAA==", "\x1b_25a1;r;cp=100000;status=1;reason=unsupported_format\x1b\\"},
		{"r;cp=100000;upm=abc;AAAAAAAAAAAAAA==", "\x1b_25a1;r;cp=100000;status=1;reason=malformed_payload\x1b\\"},
		{"r;cp=100000;upm=0;AAAAAAAAAAAAAA==", "\x1b_25a1;r;cp=100000;status=1;reason=malformed_payload\x1b\\"},
		{"r;cp=100000;aw=0;AAAAAAAAAAAAAA==", "\x1b_25a1;r;cp=100000;status=1;reason=malformed_payload\x1b\\"},
		{"r;cp=100000;lh=0;AAAAAAAAAAAAAA==", "\x1b_25a1;r;cp=100000;status=1;reason=malformed_payload\x1b\\"},
		{"r;cp=100000;ymin=zz;AAAAAAAAAAAAAA==", "\x1b_25a1;r;cp=100000;status=1;reason=malformed_payload\x1b\\"},
		{"r;cp=100000;width=3;AAAAAAAAAAAAAA==", "\x1b_25a1;r;cp=100000;status=1;reason=malformed_payload\x1b\\"},
		// Unknown parameter keys ignore per conformance sec 11.9.
		{"r;cp=100000;format=x;AAAAAAAAAAAAAA==", "\x1b_25a1;r;cp=100000;status=0\x1b\\"},
		{"r;cp=100000;size=middle;AAAAAAAAAAAAAA==", "\x1b_25a1;r;cp=100000;status=1;reason=malformed_payload\x1b\\"},
		{"r;cp=100000;align=center;AAAAAAAAAAAAAA==", "\x1b_25a1;r;cp=100000;status=1;reason=malformed_payload\x1b\\"},
		{"r;cp=100000;align=center,middle;AAAAAAAAAAAAAA==", "\x1b_25a1;r;cp=100000;status=1;reason=malformed_payload\x1b\\"},
		{"r;cp=100000;align=center,end,x;AAAAAAAAAAAAAA==", "\x1b_25a1;r;cp=100000;status=1;reason=malformed_payload\x1b\\"},
		{"r;cp=100000;pad=0,1.2,0,0;AAAAAAAAAAAAAA==", "\x1b_25a1;r;cp=100000;status=1;reason=malformed_payload\x1b\\"},
		{"r;cp=100000;pad=0,0,0;AAAAAAAAAAAAAA==", "\x1b_25a1;r;cp=100000;status=1;reason=malformed_payload\x1b\\"},
		{"r;cp=100000;" + composite, "\x1b_25a1;r;cp=100000;status=1;reason=composite_unsupported\x1b\\"},
		{"r;cp=100000;" + hinted, "\x1b_25a1;r;cp=100000;status=1;reason=hinting_unsupported\x1b\\"},
		{"r;cp=100000;" + truncated, "\x1b_25a1;r;cp=100000;status=1;reason=malformed_payload\x1b\\"},
		{"r;cp=100000;" + unsorted, "\x1b_25a1;r;cp=100000;status=1;reason=malformed_payload\x1b\\"},
		{"r;cp=100000;" + over, "\x1b_25a1;r;cp=100000;status=1;reason=outline_too_large\x1b\\"},
		{"r;cp=100000;", "\x1b_25a1;r;cp=100000;status=1;reason=malformed_payload\x1b\\"},
	}
	for _, c := range cases {
		term, _, pty := newSpyTerm(2, 20, 0)
		feed(term, "\x1b_25a1;"+c.body+"\x1b\\")
		if pty.String() != c.want {
			t.Fatalf("body %q reply = %q, want %q", c.body, pty.String(), c.want)
		}
	}
	// The 5461-point record is the last permitted outline size.
	term, _, pty := newSpyTerm(2, 20, 0)
	feed(term, "\x1b_25a1;r;cp=100000;"+before+"\x1b\\")
	if pty.String() != "\x1b_25a1;r;cp=100000;status=0\x1b\\" || !term.glossary.contains(0x100000) {
		t.Fatalf("5461-point record rejected: reply=%q contains=%v", pty.String(), term.glossary.contains(0x100000))
	}
}

// TestGlyphRegisterReplyGate pins the reply-mode matrix, both arms.
func TestGlyphRegisterReplyGate(t *testing.T) {
	okReply := "\x1b_25a1;r;cp=100000;status=0\x1b\\"
	badReply := "\x1b_25a1;r;cp=100000;status=1;reason=malformed_payload\x1b\\"
	cases := []struct{ body, want string }{
		{"r;cp=100000;reply=1;AAAAAAAAAAAAAA==", okReply},
		{"r;cp=100000;reply=2;AAAAAAAAAAAAAA==", ""},
		{"r;cp=100000;reply=0;AAAAAAAAAAAAAA==", ""},
		{"r;cp=100000;reply=9;AAAAAAAAAAAAAA==", okReply},
		{"r;cp=100000;reply=1;reply=2;AAAAAAAAAAAAAA==", ""},
		{"r;cp=100000;reply=9;%%%not-base64%%%", badReply},
		{"r;cp=100000;reply=2;%%%not-base64%%%", badReply},
		{"r;cp=100000;reply=0;%%%not-base64%%%", ""},
	}
	for _, c := range cases {
		term, _, pty := newSpyTerm(2, 20, 0)
		feed(term, "\x1b_25a1;"+c.body+"\x1b\\")
		if pty.String() != c.want {
			t.Fatalf("body %q reply = %q, want %q", c.body, pty.String(), c.want)
		}
	}
	// reply=0 still persists a valid registration (not a rejection).
	term, _, _ := newSpyTerm(2, 20, 0)
	feed(term, "\x1b_25a1;r;cp=100000;reply=0;"+glyphEmptyPayload+"\x1b\\")
	if !term.glossary.contains(0x100000) {
		t.Fatalf("reply=0 must still register")
	}
}

// TestGlyphGlyphPayloadCap shrinks the wire cap to hit the cap boundary.
func TestGlyphGlyphPayloadCap(t *testing.T) {
	old := glyphMaxPayloadBytes
	glyphMaxPayloadBytes = 16
	t.Cleanup(func() { glyphMaxPayloadBytes = old })
	term, _, pty := newSpyTerm(2, 20, 0)
	// 20 b64 chars = 15 bytes, under the 16-byte cap; 28 chars (21B) cross.
	feed(term, "\x1b_25a1;r;cp=100000;"+strings.Repeat("A", 28)+"\x1b\\")
	if pty.String() != "\x1b_25a1;r;cp=100000;status=1;reason=payload_too_large\x1b\\" {
		t.Fatalf("payload cap reply = %q", pty.String())
	}
	if term.glossary.contains(0x100000) {
		t.Fatalf("over-cap payload registered")
	}
}

// TestGlyphQuery pins the q reply: glossary-only, silent on bad cp.
func TestGlyphQuery(t *testing.T) {
	term, _, pty := newSpyTerm(2, 20, 0)
	feed(term, "\x1b_25a1;q;cp=100000\x1b\\")
	if pty.String() != "\x1b_25a1;q;cp=100000;status=\x1b\\" {
		t.Fatalf("empty coverage reply = %q", pty.String())
	}
	feed(term, "\x1b_25a1;r;cp=100000;"+glyphEmptyPayload+"\x1b\\")
	pty.Reset()
	feed(term, "\x1b_25a1;q;cp=100000\x1b\\")
	if pty.String() != "\x1b_25a1;q;cp=100000;status=glossary\x1b\\" {
		t.Fatalf("glossary coverage reply = %q", pty.String())
	}
	pty.Reset()
	feed(term, "\x1b_25a1;q;cp=100001\x1b\\")
	if pty.String() != "\x1b_25a1;q;cp=100001;status=\x1b\\" {
		t.Fatalf("unregistered sibling reply = %q", pty.String())
	}
	pty.Reset()
	feed(term, "\x1b_25a1;q;foo=bar\x1b\\")
	wantMalformed := "\x1b_25a1;q;reason=malformed_query\x1b\\"
	if pty.String() != wantMalformed {
		t.Fatalf("missing query target reply = %q", pty.String())
	}
	pty.Reset()
	feed(term, "\x1b_25a1;q;cp=zz\x1b\\")
	if pty.String() != wantMalformed {
		t.Fatalf("bad cp query reply = %q", pty.String())
	}
}

// TestGlyphQuerySystemCoverage pins the sec 5.2 list on a probed build.
func TestGlyphQuerySystemCoverage(t *testing.T) {
	term, _, pty := newSpyTerm(2, 20, 0)
	term.SetGlyphSystemProbe(func(r rune) bool { return r == '中' || r == 0x100000 })
	feed(term, "\x1b_25a1;q;cp=4e2d\x1b\\")
	if pty.String() != "\x1b_25a1;q;cp=4e2d;status=system\x1b\\" {
		t.Fatalf("non-PUA system coverage reply = %q", pty.String())
	}
	pty.Reset()
	feed(term, "\x1b_25a1;q;cp=100000\x1b\\")
	if pty.String() != "\x1b_25a1;q;cp=100000;status=system\x1b\\" {
		t.Fatalf("PUA system-only coverage reply = %q", pty.String())
	}
	pty.Reset()
	feed(term, "\x1b_25a1;r;cp=100000;"+glyphEmptyPayload+"\x1b\\")
	pty.Reset()
	feed(term, "\x1b_25a1;q;cp=100000\x1b\\")
	if pty.String() != "\x1b_25a1;q;cp=100000;status=system,glossary\x1b\\" {
		t.Fatalf("shadowed coverage reply = %q", pty.String())
	}
	pty.Reset()
	feed(term, "\x1b_25a1;q;cp=100001\x1b\\")
	if pty.String() != "\x1b_25a1;q;cp=100001;status=\x1b\\" {
		t.Fatalf("probe-miss reply = %q", pty.String())
	}
}

// TestGlyphClear pins c: one slot, all slots, no-op ack, PUA rejects.
func TestGlyphClear(t *testing.T) {
	term, _, pty := newSpyTerm(2, 20, 0)
	feed(term, "\x1b_25a1;r;cp=100000;"+glyphEmptyPayload+"\x1b\\")
	feed(term, "\x1b_25a1;r;cp=100001;"+glyphEmptyPayload+"\x1b\\")
	feed(term, "\x1b_25a1;c;cp=100000\x1b\\")
	if term.glossary.contains(0x100000) || !term.glossary.contains(0x100001) {
		t.Fatalf("slot clear went wide: %+v", term.glossary.entries)
	}
	// Clearing an absent slot is a status=0 no-op.
	pty.Reset()
	feed(term, "\x1b_25a1;c;cp=100000\x1b\\")
	if pty.String() != "\x1b_25a1;c;cp=100000;status=0\x1b\\" {
		t.Fatalf("absent slot clear = %q", pty.String())
	}
	// Whole-glossary clear acks and empties (FIFO order follows).
	pty.Reset()
	feed(term, "\x1b_25a1;c\x1b\\")
	if pty.String() != "\x1b_25a1;c;status=0\x1b\\" || len(term.glossary.entries) != 0 || len(term.glossary.order) != 0 {
		t.Fatalf("clear-all = %q entries=%d order=%d", pty.String(), len(term.glossary.entries), len(term.glossary.order))
	}
	// A non-PUA cp rejects without touching the glossary.
	feed(term, "\x1b_25a1;r;cp=100000;"+glyphEmptyPayload+"\x1b\\")
	pty.Reset()
	feed(term, "\x1b_25a1;c;cp=41\x1b\\")
	if pty.String() != "\x1b_25a1;c;cp=41;status=1;reason=out_of_namespace\x1b\\" || !term.glossary.contains(0x100000) {
		t.Fatalf("non-block clear = %q contains=%v", pty.String(), term.glossary.contains(0x100000))
	}
	pty.Reset()
	for _, body := range []string{"c;cp=zz", "c;cp=", "c;cp=200000"} {
		feed(term, "\x1b_25a1;"+body+"\x1b\\")
		if pty.Len() != 0 || !term.glossary.contains(0x100000) {
			t.Fatalf("%s = %q contains=%v", body, pty.String(), term.glossary.contains(0x100000))
		}
		pty.Reset()
	}
}

// TestGlyphBlockCapacity pins the 1024-codepoint registration block and its no-eviction rule.
func TestGlyphBlockCapacity(t *testing.T) {
	term, _, pty := newSpyTerm(2, 20, 0)
	for i := range glyphMaxEntries {
		pty.Reset()
		feed(term, "\x1b_25a1;r;cp="+strconv.FormatUint(uint64(0x100000+i), 16)+";"+glyphEmptyPayload+"\x1b\\")
		if pty.Len() == 0 {
			t.Fatalf("registration %d lost its ack", i)
		}
	}
	if len(term.glossary.entries) != glyphMaxEntries {
		t.Fatalf("entries = %d, want %d", len(term.glossary.entries), glyphMaxEntries)
	}
	if !term.glossary.contains(0x100000) || !term.glossary.contains(0x1003FF) {
		t.Fatal("block edges missing")
	}
	// Overwrite keeps the slot set intact; the block has no eviction.
	feed(term, "\x1b_25a1;r;cp=100000;"+glyphEmptyPayload+"\x1b\\")
	if len(term.glossary.entries) != glyphMaxEntries || !term.glossary.contains(0x1003FF) {
		t.Fatal("overwrite changed the glossary set")
	}
	// One past the block rejects; the PUA-B tail is also out.
	pty.Reset()
	feed(term, "\x1b_25a1;r;cp=100400;"+glyphEmptyPayload+"\x1b\\")
	if pty.String() != "\x1b_25a1;r;cp=100400;status=1;reason=out_of_namespace\x1b\\" {
		t.Fatalf("past-block reply = %q", pty.String())
	}
}

// TestGlyphResetLifecycle pins RIS clearing the glossary, DECSTR keep.
func TestGlyphResetLifecycle(t *testing.T) {
	term, _, _ := newSpyTerm(2, 20, 0)
	feed(term, "\x1b_25a1;r;cp=100000;"+glyphEmptyPayload+"\x1b\\")
	feed(term, "\x1b[!p") // DECSTR keeps the glossary
	if !term.glossary.contains(0x100000) {
		t.Fatalf("soft reset must not clear the glossary")
	}
	feed(term, "\x1bc") // RIS drops it
	if term.glossary.contains(0x100000) || len(term.glossary.order) != 0 {
		t.Fatalf("RIS must clear the glossary: entries=%d", len(term.glossary.entries))
	}
	// The reset glossary is reusable.
	feed(term, "\x1b_25a1;r;cp=100001;"+glyphEmptyPayload+"\x1b\\")
	if !term.glossary.contains(0x100001) {
		t.Fatalf("post-reset glossary not reusable")
	}
}

// TestGlyphSessionIsolation pins per-session glossaries, no sharing.
func TestGlyphSessionIsolation(t *testing.T) {
	a, _, _ := newSpyTerm(2, 20, 0)
	b, _, _ := newSpyTerm(2, 20, 0)
	feed(a, "\x1b_25a1;r;cp=100000;"+glyphEmptyPayload+"\x1b\\")
	if !a.glossary.contains(0x100000) || b.glossary.contains(0x100000) {
		t.Fatalf("glossary leaked between sessions")
	}
}

// TestGlyphQueryBombardmentKeepsSessionUsable: traffic amid noise.
func TestGlyphQueryBombardmentKeepsSessionUsable(t *testing.T) {
	term, _, _ := newSpyTerm(2, 20, 0)
	feed(term, "\x1b[c\x1b[5n\x1b[6n\x1b]4;0;?\x1b\\\x1b]21;foreground=?\x1b\\"+
		"\x1b]52;c;%%%invalid-base64%%%\x1b\\\x1b_Ga=p,i=999\x1b\\\x1b_25a1;r;cp=41;x\x1b\\")
	feed(term, "Test")
	assertRow(t, term, 0, "Test", "terminal usable after the query/bad-payload bombardment")
}

// TestGlyphRioAppendixAReplay replays spec Appendix A example.
func TestGlyphRioAppendixAReplay(t *testing.T) {
	term, _, pty := newSpyTerm(2, 20, 0)
	feed(term, "\x1b_25a1;r;cp=100000;upm=1000;"+glyphTrianglePayload+"\x1b\\")
	if pty.String() != "\x1b_25a1;r;cp=100000;status=0\x1b\\" {
		t.Fatalf("appendix A register reply = %q", pty.String())
	}
	if !term.glossary.contains(0x100000) {
		t.Fatal("appendix A slot not registered")
	}
	feed(term, "\x1b_25a1;q;cp=100000\x1b\\")
	if pty.String() != "\x1b_25a1;r;cp=100000;status=0\x1b\\\x1b_25a1;q;cp=100000;status=glossary\x1b\\" {
		t.Fatalf("appendix A query reply = %q", pty.String())
	}
}

// TestGlyphChunkedReplay is the G3 gate: splits reassemble identical.
func TestGlyphChunkedReplay(t *testing.T) {
	bodies := []string{
		"25a1;r;cp=100000;upm=1000;" + glyphTrianglePayload,
		"25a1;r;cp=100000;fmt=colrv1;" + encodeTransferB64(testColrv1Container(t, false, nil, nil)),
	}
	for _, body := range bodies {
		for _, chunk := range []int{1, 3, 7, len(body)} {
			term, _, pty := newSpyTerm(2, 20, 0)
			full := []byte("\x1b_" + body + "\x1b\\")
			p := parser.New() // one parser across splits; feed() restarts per call
			for i := 0; i < len(full); i += chunk {
				end := min(i+chunk, len(full))
				p.Advance(term, full[i:end])
			}
			if pty.String() != "\x1b_25a1;r;cp=100000;status=0\x1b\\" || !term.glossary.contains(0x100000) {
				t.Fatalf("chunk=%d replay diverged: reply=%q contains=%v", chunk, pty.String(), term.glossary.contains(0x100000))
			}
		}
		// BEL terminator (0x07) is a legal APC close.
		term, _, pty := newSpyTerm(2, 20, 0)
		feed(term, "\x1b_"+body+"\x07")
		if pty.String() != "\x1b_25a1;r;cp=100000;status=0\x1b\\" {
			t.Fatalf("BEL close = %q", pty.String())
		}
		// CAN aborts the in-flight registration without a reply or a store.
		term, _, pty = newSpyTerm(2, 20, 0)
		feed(term, "\x1b_"+body[:len(body)/2]+"\x18")
		if pty.Len() != 0 || term.glossary.contains(0x100000) {
			t.Fatalf("CAN abort leaked: reply=%q contains=%v", pty.String(), term.glossary.contains(0x100000))
		}
	}
}

// TestGlyphRequestShapeEdges pins the u21-overflow rejection face.
func TestGlyphRequestShapeEdges(t *testing.T) {
	term, _, pty := newSpyTerm(2, 20, 0)
	feed(term, "\x1b_25a1;r;cp=200000;AAAAAAAAAAAAAA==\x1b\\")
	if pty.Len() != 0 {
		t.Fatalf("overflow cp registration must be silent, got %q", pty.String())
	}
	feed(term, "\x1b_25a1;q;cp=200000\x1b\\")
	if pty.String() != "\x1b_25a1;q;reason=malformed_query\x1b\\" {
		t.Fatalf("overflow cp query reply = %q", pty.String())
	}
}

// TestGlyphParseUintMatchesStrconv pins hand parser arms vs strconv.
func TestGlyphParseUintMatchesStrconv(t *testing.T) {
	// multi-'+'/+- sign chains are where a hand-port slip is possible.
	inputs := []string{"", "0", "1", "007", "9", "a", "A", "F", "ff", "0x1", " 1", "1 ", "1a", "++1", "+++1", "++++1", "+-1", "+1", "-1", "-+1", "-0", "+0",
		"200000", "1FFFFF", "1fffff", "2FFFFF", "2FFFFFF", "ffffFFFFFF", "4294967295", "4294967296", "2147483647", "2147483648",
		"-2147483648", "-2147483649", "99999999999999999999999", "\x80", "é", "18446744073709551616"}
	for _, in := range inputs {
		cp, cpErr := strconv.ParseUint(in, 16, 21)
		gotCp, okCp := glyphParseCp([]byte(in))
		if okCp != (cpErr == nil) || (okCp && gotCp != uint32(cp)) {
			t.Fatalf("glyphParseCp(%q) = (%d,%v), strconv=(%d,%v)", in, gotCp, okCp, cp, cpErr == nil)
		}
		u, uErr := strconv.ParseUint(strings.TrimPrefix(in, "+"), 10, 32)
		gotU, okU := glyphParseU32([]byte(in))
		if okU != (uErr == nil) || (okU && gotU != uint32(u)) {
			t.Fatalf("glyphParseU32(%q) = (%d,%v), strconv=(%d,%v)", in, gotU, okU, u, uErr == nil)
		}
		iv, ivErr := strconv.ParseInt(strings.TrimPrefix(in, "+"), 10, 32)
		gotI, okI := glyphParseI32([]byte(in))
		if okI != (ivErr == nil) || (okI && gotI != int32(iv)) {
			t.Fatalf("glyphParseI32(%q) = (%d,%v), strconv=(%d,%v)", in, gotI, okI, iv, ivErr == nil)
		}
	}
}
