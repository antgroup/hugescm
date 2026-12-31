package crosswords

import (
	"errors"
	"fmt"
	"strings"
	"testing"

	"github.com/antgroup/hugescm/modules/vt/codec"
	_ "github.com/antgroup/hugescm/modules/vt/codec/flate"
)

func compressedHistoryBlob(t *testing.T) ([]byte, int) {
	t.Helper()
	src := New(4, 20, 400, CursorShapeBlock)
	var b strings.Builder
	for i := range 200 {
		fmt.Fprintf(&b, "row-%03d repeated scrollback line content\r\n", i)
	}
	src.Advance([]byte(b.String()))
	blob, ok := src.EncodeStateBinary()
	if !ok {
		t.Fatal("EncodeStateBinary refused")
	}
	return blob, src.grid.HistorySize()
}

func TestKSS1HistoryPageNeedsRegisteredCodec(t *testing.T) {
	blob, wantHistory := compressedHistoryBlob(t)

	// Sanity: with flate registered the snapshot restores and lazy history decodes.
	ok := New(4, 20, 400, CursorShapeBlock)
	if err := ok.ApplyStateBinary(blob); err != nil {
		t.Fatalf("ApplyStateBinary with flate: %v", err)
	}
	if ok.grid.HistorySize() != wantHistory {
		t.Fatalf("restored history = %d, want %d", ok.grid.HistorySize(), wantHistory)
	}
	_ = ok.grid.Row(ok.grid.TopmostLine()).Occ()

	oldGet := codecGet
	t.Cleanup(func() { codecGet = oldGet })

	codecGet = func(codec.ID) (codec.Codec, bool) { return codec.Codec{}, false }
	missing := New(4, 20, 400, CursorShapeBlock)
	if err := missing.ApplyStateBinary(blob); !errors.Is(err, ErrBadState) {
		t.Fatalf("missing-codec ApplyStateBinary err = %v, want ErrBadState", err)
	}
	missingScreen := New(4, 20, 400, CursorShapeBlock)
	if err := missingScreen.ApplyStateBinaryScreen(blob); !errors.Is(err, ErrBadState) {
		t.Fatalf("missing-codec ApplyStateBinaryScreen err = %v, want ErrBadState", err)
	}

	codecGet = func(codec.ID) (codec.Codec, bool) {
		return codec.Codec{
			ID: codec.Flate,
			DecodeAll: func([]byte, []byte) ([]byte, error) {
				return nil, errors.New("boom")
			},
			DecodeAllBounded: func([]byte, []byte, int) ([]byte, error) {
				return nil, codec.ErrOutputLimit
			},
		}, true
	}
	limitErr := New(4, 20, 400, CursorShapeBlock)
	if err := limitErr.ApplyStateBinary(blob); !errors.Is(err, ErrBadState) {
		t.Fatalf("decode-error ApplyStateBinary err = %v, want ErrBadState", err)
	}

	codecGet = func(codec.ID) (codec.Codec, bool) {
		return codec.Codec{
			ID:        codec.Flate,
			DecodeAll: func([]byte, []byte) ([]byte, error) { return nil, nil },
			DecodeAllBounded: func([]byte, []byte, int) ([]byte, error) {
				return make([]byte, stateMaxPageBytes+1), nil
			},
		}, true
	}
	wrongLen := New(4, 20, 400, CursorShapeBlock)
	if err := wrongLen.ApplyStateBinary(blob); !errors.Is(err, ErrBadState) {
		t.Fatalf("wrong-length ApplyStateBinary err = %v, want ErrBadState", err)
	}
}
