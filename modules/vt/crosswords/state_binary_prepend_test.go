package crosswords

import (
	"errors"
	"testing"
)

// TestStateBinaryPreservesPendingPrepend pins the delayed Prepend cluster across a snapshot: the next attached codepoint must land on the same wide cluster after restore.
func TestStateBinaryPreservesPendingPrepend(t *testing.T) {
	src := New(2, 8, 0, CursorShapeBlock)
	src.Advance([]byte("\u0603"))
	blob, ok := src.EncodeStateBinary()
	if !ok {
		t.Fatal("EncodeStateBinary refused")
	}
	dst := New(2, 8, 0, CursorShapeBlock)
	if err := dst.ApplyStateBinary(blob); err != nil {
		t.Fatalf("ApplyStateBinary: %v", err)
	}
	next := []byte("\uFFFD")
	src.Advance(next)
	dst.Advance(next)
	sa, da := src.Grid().Row(0).All(), dst.Grid().Row(0).All()
	for col := range sa {
		if sa[col] != da[col] {
			t.Fatalf("cell %d: want %+v got %+v", col, sa[col], da[col])
		}
	}
}

// TestStateBinaryRejectsOversizedPendingPrepend pins the decoder clamp: a snapshot carrying more runes than the per-cell zero-width cap is rejected instead of overflowing the flush buffer.
func TestStateBinaryRejectsOversizedPendingPrepend(t *testing.T) {
	src := New(2, 4, 0, CursorShapeBlock)
	blob, ok := src.EncodeStateBinary()
	if !ok {
		t.Fatal("EncodeStateBinary refused")
	}
	// Locate the header's pendingPrepend runes list: after anyTextBlocks (1 byte false) the list is uvarint count 0.
	// Rebuild a valid full blob with a non-empty list via the writer path by substituting the count byte in an encoded blob:
	// easier: encode through encodeStateBinary with a temporarily overfull pendingPrepend (encoder write fails, so decoder clamp is tested from a handcrafted minimal blob).
	_ = blob
	w := &stateWriter{}
	kss1HeaderWithPrepend(w, 2, 4, make([]rune, maxZeroWidthPerCell+1))
	kss1TestGrid(w, 4, 2, 2, nil)
	kss1TestGrid(w, 4, 2, 2, nil)
	kss1TestTail(w)
	if w.bad {
		t.Fatal("fixture failed")
	}
	if err := New(2, 4, 0, CursorShapeBlock).ApplyStateBinary(w.buf); !errors.Is(err, ErrBadState) {
		t.Fatalf("oversized pendingPrepend err = %v, want ErrBadState", err)
	}
}
