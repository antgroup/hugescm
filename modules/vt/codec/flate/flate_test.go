package flate

import (
	"bytes"
	"errors"
	"testing"

	"github.com/antgroup/hugescm/modules/vt/codec"
)

func TestRegisteredFlateRoundTrip(t *testing.T) {
	c, ok := codec.Get(codec.Flate)
	if !ok {
		t.Fatal("flate codec not registered")
	}
	src := bytes.Repeat([]byte("scrollback page plane 0123456789 "), 128)
	enc := c.EncodeAll(src, nil)
	if len(enc) == 0 || bytes.Equal(enc, src) {
		t.Fatalf("unexpected encoding len=%d", len(enc))
	}
	dec, err := c.DecodeAll(enc, nil)
	if err != nil {
		t.Fatalf("decode: %v", err)
	}
	if !bytes.Equal(dec, src) {
		t.Fatal("round trip mismatch")
	}
	// Appending to a non-empty dst preserves the prefix.
	pre := []byte("pre")
	dec2, err := c.DecodeAll(enc, pre)
	if err != nil || !bytes.Equal(dec2, append(pre, src...)) {
		t.Fatalf("append decode err=%v len=%d", err, len(dec2))
	}
}

func TestFlateDecodeBounded(t *testing.T) {
	c, ok := codec.Get(codec.Flate)
	if !ok {
		t.Fatal("flate codec not registered")
	}
	src := bytes.Repeat([]byte{0}, 256<<10)
	enc := c.EncodeAll(src, nil)
	if _, err := codec.DecodeBounded(c, enc, nil, 1024); !errors.Is(err, codec.ErrOutputLimit) {
		t.Fatalf("bounded decode err = %v, want ErrOutputLimit", err)
	}
	out, err := codec.DecodeBounded(c, enc, []byte("pre"), len(src))
	if err != nil {
		t.Fatalf("bounded decode: %v", err)
	}
	if !bytes.Equal(out, append([]byte("pre"), src...)) {
		t.Fatal("bounded decode mismatch")
	}
}
