package crosswords

// Pure parse/encode tables for the OSC 5522 kitty clipboard protocol.

import (
	"encoding/base64"
	"strings"
	"testing"
)

func b64s(s string) string { return base64.StdEncoding.EncodeToString([]byte(s)) }

func TestKittyClipMetadataParse(t *testing.T) {
	// Dropped packets answer nothing.
	drops := []string{
		"",               // empty: one empty record, no '='
		"type=read:bare", // a record without '='
		"bare:type=read", // …at any position
		"loc=primary",    // no type
		"type=y=0",       // unknown type
	}
	for _, raw := range drops {
		if meta, st := parseKittyClipMetadata([]byte(raw)); st != kittyClipMetaDropped {
			t.Errorf("%q: status=%v meta=%+v, want dropped", raw, st, meta)
		}
	}

	// Invalid values classify by the raw operation, never a plain drop.
	invalids := []string{
		"type=read:mime=!!!",                                // invalid base64 value
		"type=read:mime=Zm9v\x00",                           // NUL in a value
		"type=read:mime=" + b64s("\xff\xfe"),                // not UTF-8
		"type=write:mime=" + b64s(strings.Repeat("m", 257)), // over cap
		"type=read:name=" + b64s(strings.Repeat("n", 257)),  // over cap
	}
	for _, raw := range invalids {
		if _, st := parseKittyClipMetadata([]byte(raw)); st != kittyClipMetaInvalid {
			t.Errorf("%q: status=ok, want invalid", raw)
		}
	}

	// Valid shapes.
	meta, st := parseKittyClipMetadata([]byte("loc=primary:id=5c07*6ad9-d36f:id=42:type=read:pw=" + b64s("pw1") + ":name=" + b64s("vim")))
	if st != kittyClipMetaOK {
		t.Fatalf("valid metadata: status=%v", st)
	}
	switch {
	case meta.op != KittyClipRead:
		t.Errorf("op=%v, want read", meta.op)
	case meta.loc != KittyClipPrimary:
		t.Errorf("loc=%v, want primary", meta.loc)
	case meta.id != "42": // '*' stripped on the record that survives (last wins)
		t.Errorf("id=%q", meta.id)
	case meta.pw != "pw1" || meta.name != "vim":
		t.Errorf("pw=%q name=%q", meta.pw, meta.name)
	}

	// Last duplicate value wins (upstream validates pre-decode).
	meta, st = parseKittyClipMetadata([]byte("type=wdata:type=walias:id=a:id=b"))
	if st != kittyClipMetaOK || meta.op != KittyClipWalias || meta.id != "b" {
		t.Errorf("duplicates: op=%v id=%q st=%v", meta.op, meta.id, st)
	}

	// Over-long password = no password; other over-long values invalidate.
	meta, st = parseKittyClipMetadata([]byte("type=read:pw=" + b64s(strings.Repeat("p", 129))))
	if st != kittyClipMetaOK || meta.pw != "" {
		t.Errorf("over-long pw: st=%v pw=%q, want ok", st, meta.pw)
	}
}

func TestKittyClipSanitizeId(t *testing.T) {
	if got := sanitizeKittyClipId("*42*"); got != "42" {
		t.Errorf("sanitize *42* = %q, want 42", got)
	}
	if got := sanitizeKittyClipId(strings.Repeat("a", 600)); len(got) != kittyClipMaxIdLen {
		t.Errorf("long id len = %d, want %d", len(got), kittyClipMaxIdLen)
	}
	if got := sanitizeKittyClipId(""); got != "" {
		t.Errorf("empty id = %q", got)
	}
}

func TestKittyClipRawOperation(t *testing.T) {
	if op, ok := kittyClipRawOperation([]byte("type=read:mime=!!!")); !ok || op != KittyClipRead {
		t.Errorf("raw op on invalid values = %q %v, want read", op, ok)
	}
	if _, ok := kittyClipRawOperation([]byte("bare")); ok {
		t.Error("raw op on bare record returned ok")
	}
}

func TestKittyClipPayloadStrictB64(t *testing.T) {
	// Strict RFC 4648: whitespace not skipped (Go decoder ignores \r\n).
	for _, payload := range []string{"!!!", "SGVs!!!bG8=", "\nZGF0YSB3aXRoIGEgbmV3bGluZQ==", "SGVsbG8"} {
		if _, ok := kittyClipB64Decode([]byte(payload)); ok {
			t.Errorf("payload %q decoded, want rejected", payload)
		}
	}
	if got, ok := kittyClipB64Decode([]byte("R2hvc3R0eQ==")); !ok || string(got) != "Ghostty" {
		t.Errorf("Ghostty decode = %q ok=%v", got, ok)
	}
	// "SGVsbG8" lacks its terminal padding.
	if _, ok := kittyClipB64Decode([]byte("SGVsbG8")); ok {
		t.Error("unpadded single-quantum stream decoded at packet level")
	}
}

func TestKittyClipPayloadMimeList(t *testing.T) {
	got := kittyClipMimeList([]byte("text/plain  text/html\ntext/uri-list\t."))
	want := []string{"text/plain", "text/html", "text/uri-list", "."}
	if len(got) != len(want) {
		t.Fatalf("mime list = %q, want %q", got, want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Errorf("mime[%d] = %q, want %q", i, got[i], want[i])
		}
	}
}

func TestKittyClipReadPromptExempt(t *testing.T) {
	if !kittyClipReadPromptExempt(0) {
		t.Error("a listings-only read is prompt-exempt")
	}
	if kittyClipReadPromptExempt(1) {
		t.Error("a data read is not exempt")
	}
}

func TestKittyClipResponseEncode(t *testing.T) {
	cases := []struct {
		name string
		resp kittyClipResponse
		want string
	}{
		{
			name: "status only",
			resp: kittyClipResponse{op: KittyClipWrite, status: KittyClipStatusDONE, id: "42", terminator: "\x1b\\"},
			want: "\x1b]5522;type=write:status=DONE:id=42\x1b\\",
		},
		{
			name: "primary + BEL terminator echo",
			resp: kittyClipResponse{op: KittyClipWrite, status: KittyClipStatusDONE, primary: true, terminator: "\x07"},
			want: "\x1b]5522;type=write:status=DONE:loc=primary\x07",
		},
		{
			name: "mime + pw are base64, id is not",
			resp: kittyClipResponse{op: KittyClipRead, status: KittyClipStatusDATA, id: "42", mime: "text/plain", pw: "pw1", payload: []byte("hi"), terminator: "\x1b\\"},
			want: "\x1b]5522;type=read:status=DATA:id=42:mime=dGV4dC9wbGFpbg==:pw=cHcx;aGk=\x1b\\",
		},
		{
			name: "empty payload has no payload section",
			resp: kittyClipResponse{op: KittyClipRead, status: KittyClipStatusDATA, mime: "text/plain", terminator: "\x1b\\"},
			want: "\x1b]5522;type=read:status=DATA:mime=dGV4dC9wbGFpbg==\x1b\\",
		},
	}
	for _, tc := range cases {
		if got := string(KittyClipEncodeResponse(nil, &tc.resp)); got != tc.want {
			t.Errorf("%s: encode = %q, want %q", tc.name, got, tc.want)
		}
	}
}

func TestKittyClipReadSuccessEncode(t *testing.T) {
	// OK + data + DONE, unavailable types absent.
	s := &kittyClipReadSuccess{
		id:         "42",
		contents:   []KittyClipContent{{Mime: "text/plain", Data: []byte("Ghostty")}},
		terminator: "\x1b\\",
	}
	got := string(KittyClipEncodeReadSuccess(nil, s))
	want := "\x1b]5522;type=read:status=OK:id=42\x1b\\" +
		"\x1b]5522;type=read:status=DATA:id=42:mime=dGV4dC9wbGFpbg==;R2hvc3R0eQ==\x1b\\" +
		"\x1b]5522;type=read:status=DONE:id=42\x1b\\"
	if got != want {
		t.Errorf("read success =\n%q\nwant\n%q", got, want)
	}

	// The targets listing ('.') packet: space-joined types + trailing \n.
	s = &kittyClipReadSuccess{
		list:       true,
		available:  []string{"text/plain", "text/html"},
		terminator: "\x1b\\",
	}
	got = string(KittyClipEncodeReadSuccess(nil, s))
	want = "\x1b]5522;type=read:status=OK\x1b\\" +
		"\x1b]5522;type=read:status=DATA:mime=Lg==;dGV4dC9wbGFpbiB0ZXh0L2h0bWwK\x1b\\" +
		"\x1b]5522;type=read:status=DONE\x1b\\"
	if got != want {
		t.Errorf("listing =\n%q\nwant\n%q", got, want)
	}

	// Empty listing: no payload section; listing packet always sent.
	s = &kittyClipReadSuccess{list: true, terminator: "\x1b\\"}
	got = string(KittyClipEncodeReadSuccess(nil, s))
	want = "\x1b]5522;type=read:status=OK\x1b\\" +
		"\x1b]5522;type=read:status=DATA:mime=Lg==\x1b\\" +
		"\x1b]5522;type=read:status=DONE\x1b\\"
	if got != want {
		t.Errorf("empty listing =\n%q\nwant\n%q", got, want)
	}

	// Chunking at read_chunk_size: 6KiB → 4096 + rest, in order.
	blob := make([]byte, 6000)
	for i := range blob {
		blob[i] = byte('A' + i%26)
	}
	s = &kittyClipReadSuccess{
		contents:   []KittyClipContent{{Mime: "application/octet-stream", Data: blob}},
		terminator: "\x1b\\",
	}
	out := string(KittyClipEncodeReadSuccess(nil, s))
	if got := strings.Count(out, ":mime=YXBwbGljYXRpb24vb2N0ZXQtc3RyZWFt"); got != 2 {
		t.Errorf("6KiB blob produced %d DATA packets, want 2", got)
	}
	first := b64s(string(blob[:kittyClipReadChunkSize]))
	second := b64s(string(blob[kittyClipReadChunkSize:]))
	if !strings.Contains(out, ";"+first) || !strings.Contains(out, ";"+second) {
		t.Error("chunk payloads out of order or missing")
	}
	if strings.Index(out, ";"+first) > strings.Index(out, ";"+second) {
		t.Error("chunks not in order")
	}
	// The DONE still closes.
	if !strings.HasSuffix(out, "\x1b]5522;type=read:status=DONE\x1b\\") {
		t.Errorf("read success does not end with DONE: %q", out[len(out)-60:])
	}

	// Empty data produces no packets (the unavailability answer).
	s = &kittyClipReadSuccess{
		contents:   []KittyClipContent{{Mime: "text/plain"}},
		terminator: "\x1b\\",
	}
	out = string(KittyClipEncodeReadSuccess(nil, s))
	if strings.Count(out, ":status=DATA") != 0 {
		t.Errorf("empty content produced DATA packets: %q", out)
	}
}

func TestKittyClipGrants(t *testing.T) {
	var g kittyClipGrants
	// No pw = no grant.
	if g.use("", kittyClipGrantRead) {
		t.Error("empty pw granted")
	}
	if g.use("missing", kittyClipGrantRead) {
		t.Error("unknown pw granted")
	}
	// A one-time grant is consumed by any use, even direction-mismatched.
	g.grant("pw1", kittyClipGrantRead, true)
	if g.use("pw1", kittyClipGrantWrite) {
		t.Error("ungranted direction allowed")
	}
	if g.use("pw1", kittyClipGrantRead) {
		t.Error("one-time pw survived its pop-on-check")
	}
	// A one-time direction added onto a session pw becomes session too.
	g.grant("pw2", kittyClipGrantRead, false)
	g.grant("pw2", kittyClipGrantWrite, true)
	if !g.use("pw2", kittyClipGrantRead) {
		t.Error("session read denied")
	}
	if !g.use("pw2", kittyClipGrantWrite) {
		t.Error("combined write denied")
	}
	if !g.use("pw2", kittyClipGrantWrite) {
		t.Error("the AND-combined write must stay session-scoped")
	}
	if !g.use("pw2", kittyClipGrantRead) {
		t.Error("session read lost")
	}
	// Eviction at the cap.
	for i := range kittyClipMaxGrantEntries {
		g.grant(strings.Repeat("k", i+1), kittyClipGrantRead, false)
	}
	g.grant("pw3", kittyClipGrantRead, false)
	if len(g.entries) > kittyClipMaxGrantEntries {
		t.Errorf("grant table grew past the cap: %d", len(g.entries))
	}
}
