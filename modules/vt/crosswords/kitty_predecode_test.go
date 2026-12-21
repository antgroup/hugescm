package crosswords

// kitty_predecode_test.go pins the off-lock decode memo, no-residue.

import (
	"bytes"
	"encoding/base64"
	"math/rand"
	"testing"
)

func TestKittyPredecodeParityAndOffLockCallable(t *testing.T) {
	// 2x1 RGBA32 raw payload — f=32 rides the raw conv arm.
	pixels := []byte{0xFF, 0x00, 0x00, 0x80, 0x00, 0xFF, 0x00, 0xFF}
	b64 := base64.StdEncoding.EncodeToString(pixels)
	frame := []byte("\x1b_Ga=T,f=32,s=2,v=1;" + b64 + "\x1b\\")

	// Off-lock invariant: the pre-pass fills the memo with no surface lock.
	pre := New(4, 8, 0, CursorShapeBlock)
	pre.PrematchKittyTransmit(frame)
	if pre.kittyPredec.gd == nil {
		t.Fatal("the pre-pass must fill the memo for a complete direct frame")
	}
	if pre.kittyPredec.gd.Width != 2 || pre.kittyPredec.gd.Height != 1 {
		t.Fatalf("memo dims %dx%d, want 2x1", pre.kittyPredec.gd.Width, pre.kittyPredec.gd.Height)
	}

	// Parity: prematch-then-advance builds the same model as advance alone.
	a := New(4, 8, 0, CursorShapeBlock)
	a.PrematchKittyTransmit(frame)
	a.Advance(frame)
	b := New(4, 8, 0, CursorShapeBlock)
	b.Advance(frame)
	ga, gb := a.ReadGraphics(), b.ReadGraphics()
	if len(ga) != 1 || len(gb) != 1 {
		t.Fatalf("store shapes differ: prematch %d vs plain %d (want 1/1)", len(ga), len(gb))
	}
	if ga[0].AnchorCol != gb[0].AnchorCol || ga[0].AnchorRow != gb[0].AnchorRow ||
		ga[0].MoveAfter != gb[0].MoveAfter {
		t.Fatal("placement geometry differs between prematch and plain advance")
	}
	if ga[0].Data.Width != gb[0].Data.Width || ga[0].Data.Height != gb[0].Data.Height {
		t.Fatalf("graphic dims differ: %dx%d vs %dx%d",
			ga[0].Data.Width, ga[0].Data.Height, gb[0].Data.Width, gb[0].Data.Height)
	}
	if !bytes.Equal(ga[0].Data.Pixels, gb[0].Data.Pixels) {
		t.Fatal("decoded pixels differ between prematch and plain advance")
	}

	// A second advance re-hits the memo; copy-per-take keeps takes free.
	a.Advance(frame)
	after := a.ReadGraphics()
	if len(after) < 1 {
		t.Fatalf("second advance lost the image (store=%d)", len(after))
	}
}

// Deleting the store must release the memoized decoded frame with it.
func TestKittyPredecodeClearedWithStore(t *testing.T) {
	pixels := []byte{0xFF, 0x00, 0x00, 0x80, 0x00, 0xFF, 0x00, 0xFF}
	b64 := base64.StdEncoding.EncodeToString(pixels)
	term := New(4, 8, 0, CursorShapeBlock)
	term.PrematchKittyTransmit([]byte("\x1b_Ga=T,f=32,s=2,v=1;" + b64 + "\x1b\\"))
	if term.kittyPredec.gd == nil {
		t.Fatal("setup: memo not filled")
	}
	term.Advance([]byte("\x1b_Ga=d,d=A\x1b\\"))
	if term.kittyPredec.gd != nil || term.kittyPredec.payload != nil || term.kittyPredec.payloadB64 != nil {
		t.Fatal("store delete left the decoded frame memoized")
	}
}

func TestKittyPredecodeChunkedAndTruncationDecline(t *testing.T) {
	pixels := []byte{0xFF, 0x00, 0x00, 0x80, 0x00, 0xFF, 0x00, 0xFF}
	enc := base64.StdEncoding.EncodeToString(pixels)
	half := len(enc) / 2
	if half == 0 {
		t.Fatal("payload too small to split")
	}

	// Chunked (m=1) frames decline: the pre-pass can only see raw chunks.
	quantum := len(enc) / 3 // 12 chars → 4-char steps
	t.Run("chunked", func(t *testing.T) {
		c := New(4, 8, 0, CursorShapeBlock)
		c.PrematchKittyTransmit([]byte("\x1b_Ga=T,m=1,f=32,s=2,v=1;" + enc[:quantum] + "\x1b\\"))
		c.PrematchKittyTransmit([]byte("\x1b_Ga=T,m=0;" + enc[quantum:] + "\x1b\\"))
		if c.kittyPredec.gd != nil {
			t.Fatal("a chunked transmission must not prematch")
		}
		// The accumulator arm keeps working untouched.
		c.Advance([]byte("\x1b_Ga=T,m=1,f=32,s=2,v=1;" + enc[:quantum] + "\x1b\\"))
		c.Advance([]byte("\x1b_Ga=T,m=0;" + enc[quantum:] + "\x1b\\"))
		tail := c.ReadGraphics()
		if len(tail) != 1 {
			t.Fatalf("stitched transmit left %d graphics, want 1", len(tail))
		}
	})

	// A frame cut off by batch end declines (accumulator owns continuation).
	t.Run("truncated", func(t *testing.T) {
		c := New(4, 8, 0, CursorShapeBlock)
		// no terminator: declines prematch
		c.PrematchKittyTransmit([]byte("\x1b_Ga=T,f=32,s=2,v=1;" + enc[:half]))
		if c.kittyPredec.gd != nil {
			t.Fatal("a truncated frame must not prematch")
		}
		c.Advance([]byte("\x1b_Ga=T,f=32,s=2,v=1;" + enc + "\x1b\\"))
		if got := c.ReadGraphics(); len(got) != 1 {
			t.Fatalf("plain advance after a truncated pre-pass left %d graphics, want 1", len(got))
		}
	})
}

// BenchmarkPrematchPlainTextChunk prices the pre-pass on a no-ESC chunk.
func BenchmarkPrematchPlainTextChunk(b *testing.B) {
	term := newTerm(24, 80, 0)
	chunk := bytes.Repeat([]byte("serow: plain child output line with no escape sequences at all\r\n"), 16)
	b.ReportAllocs()

	for b.Loop() {
		term.PrematchKittyTransmit(chunk)
	}
}

// TestKittyPredecodeC0Body pins the SWAR body scan against embedded C0 bytes.
func TestKittyPredecodeC0Body(t *testing.T) {
	pixels := []byte{0xFF, 0x00, 0x00, 0x80, 0x00, 0xFF, 0x00, 0xFF}
	enc := base64.StdEncoding.EncodeToString(pixels)
	frame := []byte("\x1b_Ga=T,f=32,s=2,v=1;" + enc[:4] + "\x00\x1f" + enc[4:] + "\x1b\\")

	pre := New(4, 8, 0, CursorShapeBlock)
	pre.PrematchKittyTransmit(frame)
	if pre.kittyPredec.gd == nil {
		t.Fatal("embedded C0 bytes must not defeat the pre-pass")
	}

	a := New(4, 8, 0, CursorShapeBlock)
	a.PrematchKittyTransmit(frame)
	a.Advance(frame)
	b := New(4, 8, 0, CursorShapeBlock)
	b.Advance(frame)
	ga, gb := a.ReadGraphics(), b.ReadGraphics()
	if len(ga) != 1 || len(gb) != 1 {
		t.Fatalf("store shapes differ: prematch %d vs plain %d", len(ga), len(gb))
	}
	if !bytes.Equal(ga[0].Data.Pixels, gb[0].Data.Pixels) {
		t.Fatal("decoded pixels differ with embedded C0 bytes")
	}
}

// apcRunEndScalar is the pre-SWAR definition: first byte below 0x20.
func apcRunEndScalar(data []byte, i int) int {
	for i < len(data) && data[i] >= 0x20 {
		i++
	}
	return i
}

// TestApcRunEndMatchesScalar pins the SWAR stop test over C0, DEL, and high bytes.
func TestApcRunEndMatchesScalar(t *testing.T) {
	check := func(data []byte) {
		t.Helper()
		for i := 0; i <= len(data); i++ {
			if got, want := apcRunEnd(data, i), apcRunEndScalar(data, i); got != want {
				t.Fatalf("run end % x from %d = %d, want %d", data, i, got, want)
			}
		}
	}
	for a := range 256 {
		for b := range 256 {
			check([]byte{byte(a), byte(b)})
		}
	}
	rng := rand.New(rand.NewSource(20261203))
	for range 20000 {
		data := make([]byte, rng.Intn(40))
		for i := range data {
			switch rng.Intn(4) {
			case 0:
				data[i] = byte(rng.Intn(0x20))
			case 1:
				data[i] = 0x20
			case 2:
				data[i] = 0x7F
			default:
				data[i] = byte(rng.Intn(256))
			}
		}
		check(data)
	}
}
