package crosswords

import (
	"bytes"
	"compress/zlib"
	"encoding/base64"
	"strings"
	"testing"
)

func TestKittyControlData_ParseRoundTrip(t *testing.T) {
	cmd := defaultKittyCommand()
	parseKittyControlData(&cmd, []byte("a=T,f=24,s=2,v=2,i=7,p=3,C=1,z=-5"))

	if cmd.action != kittyTransmitAndDisplay {
		t.Errorf("action=%v, want TransmitAndDisplay", cmd.action)
	}
	if cmd.format != kittyRgb24 {
		t.Errorf("format=%v, want Rgb24", cmd.format)
	}
	if cmd.width != 2 || cmd.height != 2 {
		t.Errorf("dims=%dx%d, want 2x2 (s=2/v=2)", cmd.width, cmd.height)
	}
	if cmd.imageID != 7 || cmd.placementID != 3 {
		t.Errorf("imageID=%d placementID=%d, want 7/3", cmd.imageID, cmd.placementID)
	}
	if cmd.cursorMove != 1 {
		t.Errorf("cursorMove=%d, want 1 (C=1)", cmd.cursorMove)
	}
	if cmd.zIndex != -5 {
		t.Errorf("zIndex=%d, want -5 (z=-5)", cmd.zIndex)
	}
}

func TestKittyControlData_DefaultMediumDirect(t *testing.T) {
	// No t= -> Direct; default format Rgba32; default action Transmit.
	cmd := defaultKittyCommand()
	parseKittyControlData(&cmd, []byte("a=t,i=1,s=1,v=1"))
	if cmd.medium != kittyDirect {
		t.Errorf("medium=%v, want Direct (default)", cmd.medium)
	}
	if cmd.format != kittyRgba32 {
		t.Errorf("format=%v, want Rgba32 (default)", cmd.format)
	}
}

func TestKittyEncodeResponse(t *testing.T) {
	// imageID=1, OK → ESC _ Gi=1;OK ST (the kitty response form: ESC 'G').
	if got, want := encodeKittyResponse(1, 0, 0, "OK", 0, false), "\x1b_Gi=1;OK\x1b\\"; got != want {
		t.Errorf("encodeResponse(1,OK)=%q, want %q", got, want)
	}
	// image_id 0 + image_number 0 → no caller to reply to → silent.
	if got := encodeKittyResponse(0, 0, 0, "OK", 0, false); got != "" {
		t.Errorf("encodeResponse(0/0...)= %q, want empty", got)
	}
	// quiet=2 → silent (no reply at all).
	if got := encodeKittyResponse(1, 0, 0, "OK", 2, false); got != "" {
		t.Errorf("quiet=2 reply=%q, want empty", got)
	}
	// quiet=1 emits errors only → OK (a success) is silent.
	if got := encodeKittyResponse(1, 0, 0, "OK", 1, false); got != "" {
		t.Errorf("quiet=1 OK reply=%q, want empty", got)
	}
	// quiet=1 errors emit.
	if got, want := encodeKittyResponse(1, 0, 0, "EINVAL", 1, true), "\x1b_Gi=1;EINVAL\x1b\\"; got != want {
		t.Errorf("quiet=1 EINVAL reply=%q, want %q", got, want)
	}
	// image_number only (I=, no i=).
	if got, want := encodeKittyResponse(0, 5, 0, "OK", 0, false), "\x1b_GI=5;OK\x1b\\"; got != want {
		t.Errorf("encodeResponse(I=5)=%q, want %q", got, want)
	}
}

func TestKittyParseAPC_TransmitAndDisplayRGBA(t *testing.T) {
	// One 1x1 red RGBA pixel, base64-encoded.
	b64 := base64.StdEncoding.EncodeToString([]byte{0xFF, 0x00, 0x00, 0xFF})
	buf := []byte("Ga=T,f=32,s=1,v=1,i=1;" + b64)
	term := New(4, 8, 10, CursorShapeBlock)
	rsp, ok := term.parseKittyAPC(buf)
	if !ok {
		t.Fatalf("parseKittyAPC ok=false, want true")
	}
	if rsp.graphicData == nil {
		t.Fatal("graphicData nil, want a 1×1 RGBA")
	}
	if !rsp.display {
		t.Error("display=false, want true (action a=T)")
	}
	if rsp.graphicData.Width != 1 || rsp.graphicData.Height != 1 {
		t.Errorf("dims=%dx%d, want 1×1", rsp.graphicData.Width, rsp.graphicData.Height)
	}
	want := []byte{0xFF, 0x00, 0x00, 0xFF}
	if len(rsp.graphicData.Pixels) != len(want) {
		t.Fatalf("pixels len=%d, want %d", len(rsp.graphicData.Pixels), len(want))
	}
	for i, b := range want {
		if rsp.graphicData.Pixels[i] != b {
			t.Errorf("pixels[%d]=%#x, want %#x", i, rsp.graphicData.Pixels[i], b)
		}
	}
	// The OK handshake reply is keyed on i=1 (Explicit; not implicit).
	if got, want := rsp.response, "\x1b_Gi=1;OK\x1b\\"; got != want {
		t.Errorf("response=%q, want %q", got, want)
	}
}

func TestKittyParseAPC_MutuallyExclusiveIDsEINVAL(t *testing.T) {
	// i= + I= both set → EINVAL reply (permutation check).
	term := New(4, 8, 10, CursorShapeBlock)
	rsp, ok := term.parseKittyAPC([]byte("Ga=T,i=1,I=2;AAAA"))
	if !ok {
		t.Fatal("ok=false, want true (EINVAL is a real reply, not a drop)")
	}
	if rsp.response == "" {
		t.Error("response empty, want an EINVAL reply")
	}
	if !strings.Contains(rsp.response, "EINVAL") {
		t.Errorf("response=%q, want an EINVAL message", rsp.response)
	}
}

func TestKittyParseAPC_QueryRequiresImageID(t *testing.T) {
	// a=q without i= is EINVAL; id 0 unaddressable, ok=true empty reply.
	term := New(4, 8, 10, CursorShapeBlock)
	rsp, ok := term.parseKittyAPC([]byte("Ga=q;"))
	if !ok {
		t.Fatal("ok=false, want true (the EINVAL arm returns a (empty) response)")
	}
	if rsp.response != "" {
		t.Errorf("query w/o id response=%q, want empty (encode_response can't address a 0 id)", rsp.response)
	}
}

// TestKittyParseAPC_QueryRawNeedsDimensions pins raw queries not OK.

func TestKittyParseAPC_QueryRawNeedsDimensions(t *testing.T) {
	term := New(4, 8, 10, CursorShapeBlock)
	rsp, ok := term.parseKittyAPC([]byte("Ga=q,i=5;"))
	if !ok {
		t.Fatal("ok=false, want true")
	}
	if got, want := rsp.response, "\x1b_Gi=5;EINVAL: dimensions required\x1b\\"; got != want {
		t.Errorf("query a=q,i=5 (raw, no dims) response=%q, want %q", got, want)
	}
}

// TestKittyParseAPC_QueryDecodesPayload pins q running the real decode.

func TestKittyParseAPC_QueryDecodesPayload(t *testing.T) {
	term := New(4, 8, 10, CursorShapeBlock)
	probe := base64.StdEncoding.EncodeToString(make([]byte, 16)) // 1×1 RGBA32
	cases := []struct {
		name string
		apc  string
		want string
	}{
		{"valid rgba probe", "Ga=q,i=5,f=24,s=1,v=1;" + probe, "\x1b_Gi=5;OK\x1b\\"},
		{"corrupt zlib stream", "Ga=q,i=5,f=24,o=z;" + probe, "\x1b_Gi=5;EINVAL: decompression failed\x1b\\"},
		{"file medium disabled", "Ga=q,i=5,t=f,f=100;AAAA", "\x1b_Gi=5;EBADF:Failed to read image file\x1b\\"},
		{"short payload", "Ga=q,i=5,f=24,s=1,v=1;AA", "\x1b_Gi=5;EINVAL: invalid data\x1b\\"},
		{"bad png", "Ga=q,i=5,f=100;AAAA", "\x1b_Gi=5;EINVAL: invalid data\x1b\\"},
	}
	for _, tc := range cases {
		rsp, ok := term.parseKittyAPC([]byte(tc.apc))
		if !ok {
			t.Fatalf("%s: ok=false, want true (an error reply is still a reply)", tc.name)
		}
		if got := rsp.response; got != tc.want {
			t.Errorf("%s: response=%q, want %q", tc.name, got, tc.want)
		}
		if len(term.kittyImages) != 0 {
			t.Fatalf("%s: query stored %d images, want none (a query never stores)", tc.name, len(term.kittyImages))
		}
	}
}

// TestKittyParseAPC_ChunkStashes: an m=1 command ACKs silently.
func TestKittyParseAPC_ChunkStashes(t *testing.T) {
	term := New(4, 8, 10, CursorShapeBlock)
	rsp, ok := term.parseKittyAPC([]byte("Ga=T,f=32,s=1,v=1,i=5,m=1;AAAA"))
	if !ok {
		t.Fatal("ok=false, want true (a stashed chunk acknowledges silently)")
	}
	if rsp.response != "" || rsp.graphicData != nil || rsp.storeOnly {
		t.Fatalf("rsp=%+v, want the empty pending acknowledgment", rsp)
	}
	if term.kittyCurrentChunkKey != 5 {
		t.Errorf("kittyCurrentChunkKey=%d, want 5 (pinned by the chunked command)", term.kittyCurrentChunkKey)
	}
}

func kittyZlibCompress(t *testing.T, raw []byte) []byte {
	t.Helper()
	var buf bytes.Buffer
	zw := zlib.NewWriter(&buf)
	if _, err := zw.Write(raw); err != nil {
		t.Fatalf("zlib write: %v", err)
	}
	if err := zw.Close(); err != nil {
		t.Fatalf("zlib close: %v", err)
	}
	return buf.Bytes()
}

// TestKittyChunkedZlibCompression: zlib payload across chunks, o=z first.

func TestKittyChunkedZlibCompression(t *testing.T) {
	raw := []byte{0xFF, 0x00, 0x00, 0xFF, 0x00, 0xFF, 0x00, 0xFF}
	encoded := base64.StdEncoding.EncodeToString(kittyZlibCompress(t, raw))
	if len(encoded) < 4 {
		t.Fatalf("test payload not chunkable: %q", encoded)
	}
	splitAt := (len(encoded) / 2) &^ 0x3 // nearest lower multiple of 4
	first, second := encoded[:splitAt], encoded[splitAt:]

	term := newTerm(4, 8, 10)
	rsp1, ok := term.parseKittyAPC([]byte("Ga=t,f=32,s=2,v=1,o=z,m=1,i=600;" + first))
	if !ok {
		t.Fatalf("first chunk ok=false (%.0q)", rsp1.response)
	}
	if rsp1.response != "" || rsp1.graphicData != nil {
		t.Fatalf("first chunk rsp=%+v, want the silent stash ack", rsp1)
	}

	final, ok := term.parseKittyAPC([]byte("Gm=0,i=600;" + second))
	if !ok {
		t.Fatal("final chunk ok=false — must parse, stitch and decompress")
	}
	if final.graphicData == nil {
		t.Fatal("final chunk produced no GraphicData (o=z lost on the stitch or failed to inflate)")
	}
	if final.graphicData.Width != 2 || final.graphicData.Height != 1 {
		t.Fatalf("dims=%dx%d, want 2x1 (the FIRST chunk's metadata)",
			final.graphicData.Width, final.graphicData.Height)
	}
	if !bytes.Equal(final.graphicData.Pixels, raw) {
		t.Fatalf("pixels=%X, want %X — zlib-compressed chunked payload must decompress to the original",
			final.graphicData.Pixels, raw)
	}
	if len(term.kittyChunked) != 0 || term.kittyCurrentChunkKey != 0 {
		t.Fatalf("transmission state left: chunked=%d key=%d", len(term.kittyChunked), term.kittyCurrentChunkKey)
	}
	// The stitch hands the FIRST chunk's command to the a=t store arm.
	if !final.storeOnly || final.imageID != 600 {
		t.Fatalf("final rsp=%+v, want a store-only transmission under id 600", final)
	}
}

// TestKittyChunkedZlibContinuationOFlagPreserved: m=-only keeps o= flag.
func TestKittyChunkedZlibContinuationOFlagPreserved(t *testing.T) {
	raw := []byte{0x01, 0x02, 0x03, 0x04}
	encoded := base64.StdEncoding.EncodeToString(kittyZlibCompress(t, raw))
	splitAt := (len(encoded) / 2) &^ 0x3
	first, second := encoded[:splitAt], encoded[splitAt:]

	term := newTerm(4, 8, 10)
	if _, ok := term.parseKittyAPC([]byte("Ga=t,f=32,s=1,v=1,o=z,m=1,i=7;")); !ok {
		t.Fatal("first chunk ok=false")
	}
	if _, ok := term.parseKittyAPC([]byte("Gi=7,m=1;" + first)); !ok {
		t.Fatal("continuation chunk ok=false")
	}
	final, ok := term.parseKittyAPC([]byte("Gi=7,m=0;" + second))
	if !ok {
		t.Fatal("final chunk ok=false")
	}
	if final.graphicData == nil || !bytes.Equal(final.graphicData.Pixels, raw) {
		t.Fatalf("final rsp=%+v pixels=%X, want the inflated 1x1 raster (o preserved through m=1 chain)",
			final, final.graphicData.Pixels)
	}
}

// TestKittyParseAPCZlibInline: single-chunk o=z inflates and answers.
func TestKittyParseAPCZlibInline(t *testing.T) {
	raw := []byte{0xFF, 0x00, 0x00, 0xFF, 0x00, 0xFF, 0x00, 0xFF}
	b64 := base64.StdEncoding.EncodeToString(kittyZlibCompress(t, raw))
	term := newTerm(4, 8, 10)
	rsp, ok := term.parseKittyAPC([]byte("Ga=T,f=32,s=2,v=1,i=9,o=z;" + b64))
	if !ok {
		t.Fatal("ok=false, want true")
	}
	if rsp.graphicData == nil || !rsp.display {
		t.Fatalf("rsp=%+v, want an a=T display with pixels", rsp)
	}
	if !bytes.Equal(rsp.graphicData.Pixels, raw) {
		t.Fatalf("pixels=%X, want %X", rsp.graphicData.Pixels, raw)
	}
	if got, want := rsp.response, "\x1b_Gi=9;OK\x1b\\"; got != want {
		t.Errorf("response=%q, want %q", got, want)
	}
}

// TestKittyParseAPCZlibCorrupt: non-zlib fails, no raw fallthrough.

func TestKittyParseAPCZlibCorrupt(t *testing.T) {
	nonZlib := base64.StdEncoding.EncodeToString([]byte{0xFF, 0x00, 0x00, 0xFF, 0x00, 0xFF, 0x00, 0xFF})
	term := newTerm(4, 8, 10)
	rsp, ok := term.parseKittyAPC([]byte("Ga=T,f=32,s=2,v=1,i=4,o=z;" + nonZlib))
	if !ok {
		t.Fatal("ok=false, want true (an error reply is a reply)")
	}
	if got, want := rsp.response, "\x1b_Gi=4;EINVAL: decompression failed\x1b\\"; got != want {
		t.Errorf("response=%q, want %q", got, want)
	}
	if rsp.graphicData != nil {
		t.Error("graphicData built from a corrupt zlib stream")
	}
}

// TestKittyParseAPCZlibShortInflated: short inflated body is invalid.

func TestKittyParseAPCZlibShortInflated(t *testing.T) {
	// Inflates to only 4 bytes, but 2×1 RGBA32 wants 8.
	b64 := base64.StdEncoding.EncodeToString(kittyZlibCompress(t, []byte{1, 2, 3, 4}))
	term := newTerm(4, 8, 10)
	rsp, ok := term.parseKittyAPC([]byte("Ga=T,f=32,s=2,v=1,i=4,o=z;" + b64))
	if !ok {
		t.Fatal("ok=false, want true")
	}
	if got, want := rsp.response, "\x1b_Gi=4;EINVAL: invalid data\x1b\\"; got != want {
		t.Errorf("response=%q, want %q", got, want)
	}
}

// TestKittyQueryZlibProbeOK: valid zlib a=q reports OK; no store.

func TestKittyQueryZlibProbeOK(t *testing.T) {
	raw := []byte{0xFF, 0x00, 0x00, 0xFF, 0x00, 0xFF, 0x00, 0xFF}
	b64 := base64.StdEncoding.EncodeToString(kittyZlibCompress(t, raw))
	term := newTerm(4, 8, 10)
	rsp, ok := term.parseKittyAPC([]byte("Ga=q,i=5,f=32,s=2,v=1,o=z;" + b64))
	if !ok {
		t.Fatal("ok=false, want true")
	}
	if got, want := rsp.response, "\x1b_Gi=5;OK\x1b\\"; got != want {
		t.Fatalf("valid zlib a=q probe response=%q, want %q", got, want)
	}
	if rsp.graphicData != nil {
		t.Error("a=q probe built a GraphicData — queries must not store")
	}
	if len(term.kittyImages) != 0 {
		t.Fatalf("a=q probe stored %d images, want none", len(term.kittyImages))
	}
}

// TestKittyTransmitZlibStoresToReadback drives the dispatcher: a=t + o=z.
func TestKittyTransmitZlibStoresToReadback(t *testing.T) {
	raw := []byte{0xFF, 0x00, 0x00, 0xFF, 0x00, 0xFF, 0x00, 0xFF}
	b64 := base64.StdEncoding.EncodeToString(kittyZlibCompress(t, raw))
	term := newTerm(4, 8, 10)
	sendKittyAPC(term, "a=t,f=32,s=2,v=1,i=42,o=z;"+b64)

	stored, ok := term.kittyImages[42]
	if !ok {
		t.Fatal("zlib a=t did not store image 42")
	}
	if stored.Width != 2 || stored.Height != 1 {
		t.Fatalf("stored dims=%dx%d, want 2x1", stored.Width, stored.Height)
	}
	if !bytes.Equal(stored.Pixels, raw) {
		t.Fatalf("stored pixels=%X, want %X (the inflated raster, not the zlib bytes)",
			stored.Pixels, raw)
	}
}
