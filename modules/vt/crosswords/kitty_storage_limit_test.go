package crosswords

// kitty_storage_limit_test.go pins ghostty's pre-decode storage limit: encoded payloads,
// PNG headers, zlib output and file media are refused before allocation.

import (
	"bytes"
	"encoding/base64"
	"image"
	"image/color"
	"image/png"
	"strings"
	"testing"
)

// shrinkKittyStorageLimit lowers the storage limit for one test.
func shrinkKittyStorageLimit(t *testing.T, n int) {
	t.Helper()
	old := kittyStorageLimit
	kittyStorageLimit = n
	t.Cleanup(func() { kittyStorageLimit = old })
}

// TestKittyStorageLimitBeforeDecode: encoded compressed data over the limit fails both
// transmit and query even though the decoded pixels would fit.
func TestKittyStorageLimitBeforeDecode(t *testing.T) {
	const input = "a=%s,f=24,s=1,v=1,i=1,o=z;eJxjZ2cHAAAtABY=" // 11-byte compressed payload, 3 decoded bytes
	for _, action := range []string{"t", "q"} {
		shrinkKittyStorageLimit(t, 10)
		term := newTerm(4, 8, 10)
		rsp, ok := term.parseKittyAPC([]byte("G" + strings.Replace(input, "%s", action, 1)))
		if !ok {
			t.Fatalf("a=%s: ok=false", action)
		}
		if got, want := rsp.response, "\x1b_Gi=1;ENOMEM: out of memory\x1b\\"; got != want {
			t.Fatalf("a=%s below limit: response=%q want %q", action, got, want)
		}

		kittyStorageLimit = 11
		term = newTerm(4, 8, 10)
		rsp, ok = term.parseKittyAPC([]byte("G" + strings.Replace(input, "%s", action, 1)))
		if !ok {
			t.Fatalf("a=%s at limit: ok=false", action)
		}
		if !strings.HasSuffix(rsp.response, ";OK\x1b\\") {
			t.Fatalf("a=%s at limit: response=%q want OK", action, rsp.response)
		}
	}
}

// TestKittyStorageLimitRawAndZlibOutput: raw RGBA and zlib-inflated output are bounded too.
func TestKittyStorageLimitRawAndZlibOutput(t *testing.T) {
	shrinkKittyStorageLimit(t, 15)
	term := newTerm(4, 8, 10)
	px := bytes.Repeat([]byte{0x11}, 16)
	rsp, _ := term.parseKittyAPC([]byte("Ga=t,f=32,s=4,v=1,i=2;" + base64.StdEncoding.EncodeToString(px)))
	if !strings.Contains(rsp.response, "ENOMEM: out of memory") {
		t.Fatalf("raw over limit response=%q want ENOMEM", rsp.response)
	}
	kittyStorageLimit = 16
	term = newTerm(4, 8, 10)
	rsp, _ = term.parseKittyAPC([]byte("Ga=t,f=32,s=4,v=1,i=2;" + base64.StdEncoding.EncodeToString(px)))
	if !strings.HasSuffix(rsp.response, ";OK\x1b\\") {
		t.Fatalf("raw at limit response=%q want OK", rsp.response)
	}

	// The compressed body fits but the inflated pixels do not.
	shrinkKittyStorageLimit(t, 15)
	comp := kittyZlibCompress(t, bytes.Repeat([]byte{0x22}, 256))
	if len(comp) > 15 {
		t.Fatalf("test fixture compressed to %d bytes, need <= 15", len(comp))
	}
	term = newTerm(4, 8, 10)
	rsp, _ = term.parseKittyAPC([]byte("Ga=t,f=32,s=256,v=1,i=3,o=z;" + base64.StdEncoding.EncodeToString(comp)))
	if !strings.Contains(rsp.response, "ENOMEM: out of memory") {
		t.Fatalf("inflated over limit response=%q want ENOMEM", rsp.response)
	}
}

// TestKittyStorageLimitPNGHeaderBeforeDecode: the PNG IHDR is checked before decode.
func TestKittyStorageLimitPNGHeaderBeforeDecode(t *testing.T) {
	img := image.NewNRGBA(image.Rect(0, 0, 100, 100))
	for y := range 100 {
		for x := range 100 {
			img.SetNRGBA(x, y, color.NRGBA{R: 1, G: 2, B: 3, A: 255})
		}
	}
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		t.Fatalf("png encode: %v", err)
	}
	payload := base64.StdEncoding.EncodeToString(buf.Bytes())
	if len(buf.Bytes()) >= 100*100*4 {
		t.Fatalf("fixture PNG too large (%d bytes)", buf.Len())
	}

	for _, action := range []string{"t", "q"} {
		shrinkKittyStorageLimit(t, 100*100*4-1)
		term := newTerm(4, 8, 10)
		rsp, _ := term.parseKittyAPC([]byte("Ga=" + action + ",f=100,i=4;" + payload))
		if !strings.Contains(rsp.response, "ENOMEM: out of memory") {
			t.Fatalf("a=%s PNG over limit response=%q want ENOMEM", action, rsp.response)
		}
		kittyStorageLimit = 100 * 100 * 4
		term = newTerm(4, 8, 10)
		rsp, _ = term.parseKittyAPC([]byte("Ga=" + action + ",f=100,i=4;" + payload))
		if !strings.HasSuffix(rsp.response, ";OK\x1b\\") {
			t.Fatalf("a=%s PNG at limit response=%q want OK", action, rsp.response)
		}
	}
}

// TestKittyStorageLimitChunked: chunked transmissions share the same ceiling.
func TestKittyStorageLimitChunked(t *testing.T) {
	shrinkKittyStorageLimit(t, 100)
	term := newTerm(4, 8, 0)
	chunk := base64.StdEncoding.EncodeToString(make([]byte, 60))
	if _, ok := term.parseKittyAPC(kittyChunkAPC("a=t,f=24,s=1,v=1,i=5,m=1", chunk)); !ok {
		t.Fatal("first chunk ok=false")
	}
	rsp, ok := term.parseKittyAPC(kittyChunkAPC("m=1,i=5", chunk))
	if !ok || !strings.Contains(rsp.response, "ENOMEM: chunked transmission exceeds the graphics storage limit") {
		t.Fatalf("chunk over limit response=%q ok=%v", rsp.response, ok)
	}
}
