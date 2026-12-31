package zstd

import (
	"bytes"
	"errors"
	"testing"

	"github.com/antgroup/hugescm/modules/vt/codec"
)

func TestRegisteredZstdRoundTrip(t *testing.T) {
	c, ok := codec.Get(codec.Zstd)
	if !ok {
		t.Fatal("zstd codec not registered")
	}
	src := bytes.Repeat([]byte("scrollback page plane 0123456789 "), 256)
	enc := c.EncodeAll(src, nil)
	if len(enc) == 0 || bytes.Equal(enc, src) {
		t.Fatalf("unexpected page encoding len=%d", len(enc))
	}
	dec, err := c.DecodeAll(enc, nil)
	if err != nil {
		t.Fatalf("decode page: %v", err)
	}
	if !bytes.Equal(dec, src) {
		t.Fatal("page round trip mismatch")
	}
	if b := EncodeSnapshot(src); len(b) == 0 {
		t.Fatal("empty snapshot encode")
	}
	fast := EncodeFast(src)
	if len(fast) == 0 {
		t.Fatal("empty fast encode")
	}
	wire, err := DecodeWire(fast)
	if err != nil || !bytes.Equal(wire, src) {
		t.Fatalf("wire decode err=%v match=%v", err, bytes.Equal(wire, src))
	}
}

func TestZstdDecodeBounded(t *testing.T) {
	c, ok := codec.Get(codec.Zstd)
	if !ok {
		t.Fatal("zstd codec not registered")
	}
	small := bytes.Repeat([]byte("zstd bounded page "), 100)
	if _, err := codec.DecodeBounded(c, c.EncodeAll(small, nil), nil, 1024); !errors.Is(err, codec.ErrOutputLimit) {
		t.Fatalf("bounded decode err = %v, want ErrOutputLimit", err)
	}
	src := bytes.Repeat([]byte("zstd bounded page "), 64<<10)
	enc := c.EncodeAll(src, nil)
	if _, err := codec.DecodeBounded(c, enc, nil, 1024); err == nil {
		t.Fatal("bounded decode accepted oversized output")
	}
	out, err := codec.DecodeBounded(c, enc, []byte("pre"), len(src))
	if err != nil {
		t.Fatalf("bounded decode: %v", err)
	}
	if !bytes.Equal(out, append([]byte("pre"), src...)) {
		t.Fatal("bounded decode mismatch")
	}
}

func TestBoundedDecoderCacheIsBounded(t *testing.T) {
	for i := range boundedDecoderCacheMax + 4 {
		_, release, err := acquireBoundedDecoder(boundedDecoderBudget(1 << (20 + i)))
		if err != nil {
			t.Fatalf("acquireBoundedDecoder: %v", err)
		}
		release()
	}
	boundedDecoders.mu.Lock()
	n := len(boundedDecoders.byKey)
	boundedDecoders.mu.Unlock()
	if n > boundedDecoderCacheMax {
		t.Fatalf("bounded decoder cache holds %d entries, want <= %d", n, boundedDecoderCacheMax)
	}
}

func TestBoundedDecoderBudgetRoundsUp(t *testing.T) {
	for _, tc := range []struct {
		limit int
		want  uint64
	}{
		{0, 1 << 20},
		{1 << 20, 2 << 20},
		{1<<20 + 1, 4 << 20},
	} {
		if got := boundedDecoderBudget(tc.limit); got != tc.want {
			t.Fatalf("boundedDecoderBudget(%d) = %d, want %d", tc.limit, got, tc.want)
		}
	}
}
