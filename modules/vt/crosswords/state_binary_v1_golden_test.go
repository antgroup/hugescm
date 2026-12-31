package crosswords

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"testing"
)

const (
	stateBinaryV1GoldenFull       = "16ff9a10b3eeb10c35dc475cc01b8fc6d337a02e6638943c878eeb0c396465f0"
	stateBinaryV1GoldenPrefix     = "158efade5abe2b69fd8be566356f39fe2788e4c895f53400c779f33ee5921bf0"
	stateBinaryV1GoldenRichFull   = "0eaac6dcb6a27f5b85af0caa9f9b0ef11a512825c1a79c2e58a5daf3e87b68ff"
	stateBinaryV1GoldenRichPrefix = "ea320631d9ed617cf05f576840023c329015cd1eec31ff1ca48f71e2ae2e29fd"
)

func TestStateBinaryV1GoldenAndDeterministic(t *testing.T) {
	src := New(2, 3, 0, CursorShapeBlock)
	src.Advance([]byte("ab\x1b[31mC"))
	blob, screenLen, ok := src.EncodeStateBinarySplit()
	if !ok {
		t.Fatal("EncodeStateBinarySplit refused")
	}
	blob2, screenLen2, ok2 := src.EncodeStateBinarySplit()
	if !ok2 || screenLen2 != screenLen || string(blob2) != string(blob) {
		t.Fatal("KSS1 v1 encoder is not deterministic")
	}
	full := sha256.Sum256(blob)
	prefix := sha256.Sum256(blob[:screenLen])
	if hex.EncodeToString(full[:]) != stateBinaryV1GoldenFull {
		t.Fatalf("KSS1 v1 full golden = %s", hex.EncodeToString(full[:]))
	}
	if hex.EncodeToString(prefix[:]) != stateBinaryV1GoldenPrefix || screenLen != 120 || len(blob) != 171 {
		t.Fatalf("KSS1 v1 prefix golden = %s screenLen=%d len=%d",
			hex.EncodeToString(prefix[:]), screenLen, len(blob))
	}

	for cut := range len(blob) {
		dst := New(2, 3, 0, CursorShapeBlock)
		if err := dst.ApplyStateBinary(blob[:cut]); !errors.Is(err, ErrBadState) {
			t.Fatalf("truncated snapshot cut=%d: err=%v, want ErrBadState", cut, err)
		}
		prefixDst := New(2, 3, 0, CursorShapeBlock)
		if cut < screenLen {
			if err := prefixDst.ApplyStateBinaryScreenPrefix(blob[:cut]); !errors.Is(err, ErrBadState) {
				t.Fatalf("truncated prefix cut=%d: err=%v, want ErrBadState", cut, err)
			}
		}
	}
	if err := New(2, 3, 0, CursorShapeBlock).ApplyStateBinary(append(append([]byte(nil), blob...), 0)); !errors.Is(err, ErrBadState) {
		t.Fatalf("trailing garbage: err=%v, want ErrBadState", err)
	}
}

func richKSS1Fixture() *Crosswords {
	src := New(4, 20, 100, CursorShapeBlock)
	src.Advance([]byte("\x1b]133;A\x07$ "))
	src.Advance([]byte("\x1b]8;id=golden;https://example.test\x07link\x1b]8;;\x07\r\n"))
	for range 12 {
		src.Advance([]byte("scrollback line\r\n"))
	}
	src.Advance([]byte("\x1b_Ga=t,f=32,s=1,v=1,i=7;/wAA/w==\x1b\\"))
	src.Advance([]byte("\x1b[?2026h"))
	src.Advance([]byte("\x1b[31mbuffered\x1b[0m"))
	return src
}

func TestStateBinaryV1GoldenRich(t *testing.T) {
	src := richKSS1Fixture()
	blob, screenLen, ok := src.EncodeStateBinarySplit()
	if !ok {
		t.Fatal("EncodeStateBinarySplit refused")
	}
	full := sha256.Sum256(blob)
	prefix := sha256.Sum256(blob[:screenLen])
	if hex.EncodeToString(full[:]) != stateBinaryV1GoldenRichFull {
		t.Fatalf("rich golden full = %s", hex.EncodeToString(full[:]))
	}
	if hex.EncodeToString(prefix[:]) != stateBinaryV1GoldenRichPrefix {
		t.Fatalf("rich golden prefix = %s", hex.EncodeToString(prefix[:]))
	}
	if screenLen != 216 || len(blob) != 435 {
		t.Fatalf("rich golden screenLen=%d len=%d", screenLen, len(blob))
	}
	dst := New(4, 20, 100, CursorShapeBlock)
	if err := dst.ApplyStateBinary(blob); err != nil {
		t.Fatalf("ApplyStateBinary: %v", err)
	}
}
