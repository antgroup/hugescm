package transfer

import (
	"bytes"
	"errors"
	"testing"
)

// Ported from Tern lib/term/src/transfer/zlib.rs tests.

func compressInPieces(data []byte) []byte {
	z := newZlibCompressor()
	var compressed []byte
	for offset := 0; offset < len(data); offset += 1000 {
		end := min(offset+1000, len(data))
		z.compress(data[offset:end], &compressed)
	}
	z.finish(&compressed)
	return compressed
}

func decompressInPieces(compressed []byte) ([]byte, error) {
	d := newZlibDecompressor()
	defer d.Close()
	var out []byte
	sink := func(chunk []byte) error {
		out = append(out, chunk...)
		return nil
	}
	for offset := 0; offset < len(compressed); {
		end := min(offset+7, len(compressed))
		if err := d.decompress(compressed[offset:end], end == len(compressed), sink); err != nil {
			return out, err
		}
		offset = end
	}
	return out, nil
}

func TestZlibRoundTripsVariousSizes(t *testing.T) {
	for _, size := range []int{0, 1, 2, 4095, 4096, 4097, 100_000} {
		data := make([]byte, size)
		for i := range data {
			data[i] = byte(i % 251)
		}
		compressed := compressInPieces(data)
		if len(compressed) < 2 || compressed[0] != 0x78 || compressed[1] != 0x9c {
			t.Fatalf("size %d: header %x", size, compressed[:min(2, len(compressed))])
		}
		got, err := decompressInPieces(compressed)
		if err != nil {
			t.Fatalf("size %d: %v", size, err)
		}
		if !bytes.Equal(got, data) {
			t.Fatalf("size %d: round trip mismatch", size)
		}
	}
}

func TestZlibRoundTripsLargeIncompressible(t *testing.T) {
	state := uint64(0x1234_5678_9abc_def0)
	data := make([]byte, 300_000)
	for i := range data {
		state ^= state << 13
		state ^= state >> 7
		state ^= state << 17
		data[i] = byte(state >> 24)
	}
	compressed := compressInPieces(data)
	if len(compressed) <= 4*zlibChunk {
		t.Fatalf("payload should need several passes, got %d", len(compressed))
	}
	got, err := decompressInPieces(compressed)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(got, data) {
		t.Fatal("large round trip mismatch")
	}
}

func TestZlibDecompressesOneCallLarge(t *testing.T) {
	data := make([]byte, 100_000)
	for i := range data {
		data[i] = byte(uint32(i) * 7 % 251)
	}
	compressed := compressInPieces(data)
	d := newZlibDecompressor()
	defer d.Close()
	var out []byte
	if err := d.decompress(compressed, true, func(chunk []byte) error {
		out = append(out, chunk...)
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(out, data) {
		t.Fatal("one-call mismatch")
	}
}

func TestZlibCompressedOutputActuallyCompressed(t *testing.T) {
	compressed := compressInPieces(bytes.Repeat([]byte{'a'}, 10_000))
	if len(compressed) >= 200 {
		t.Fatalf("unexpectedly large output: %d", len(compressed))
	}
}

func TestZlibRejectsDamaged(t *testing.T) {
	d := newZlibDecompressor()
	defer d.Close()
	err := d.decompress([]byte{0x78, 0x9c, 0x00, 0x01, 0x02}, true, func([]byte) error { return nil })
	if err == nil {
		t.Fatal("damaged stream accepted")
	}
}

func TestZlibRejectsTruncated(t *testing.T) {
	compressed := compressInPieces([]byte("hello world, this is a payload"))
	d := newZlibDecompressor()
	defer d.Close()
	err := d.decompress(compressed[:len(compressed)-1], true, func([]byte) error { return nil })
	if err == nil {
		t.Fatal("truncated stream accepted")
	}
}

func TestZlibRejectsWrongAdler32(t *testing.T) {
	compressed := compressInPieces([]byte("some payload data"))
	compressed[len(compressed)-1] ^= 0xff
	d := newZlibDecompressor()
	defer d.Close()
	err := d.decompress(compressed, true, func([]byte) error { return nil })
	if err == nil {
		t.Fatal("wrong adler stream accepted")
	}
}

func TestZlibEmptyEndDataAfterEndIgnored(t *testing.T) {
	compressed := compressInPieces([]byte("payload"))
	var out []byte
	d := newZlibDecompressor()
	defer d.Close()
	sink := func(chunk []byte) error {
		out = append(out, chunk...)
		return nil
	}
	if err := d.decompress(compressed, true, sink); err != nil {
		t.Fatal(err)
	}
	before := len(out)
	if err := d.decompress(nil, true, sink); err != nil {
		t.Fatal(err)
	}
	if len(out) != before || string(out) != "payload" {
		t.Fatalf("out %q", out)
	}
}

func TestZlibEmptyStreamFinishes(t *testing.T) {
	compressed := compressInPieces(nil)
	if len(compressed) <= 4 {
		t.Fatalf("empty stream framing too short: %d", len(compressed))
	}
	got, err := decompressInPieces(compressed)
	if err != nil || len(got) != 0 {
		t.Fatalf("got %q err=%v", got, err)
	}
}

func TestZlibSinkErrorPropagates(t *testing.T) {
	compressed := compressInPieces(bytes.Repeat([]byte("abc"), 10_000))
	d := newZlibDecompressor()
	defer d.Close()
	sentinel := errors.New("sink failed")
	err := d.decompress(compressed, true, func([]byte) error { return sentinel })
	if !errors.Is(err, sentinel) {
		t.Fatalf("err %v", err)
	}
}

func TestZlibCloseMidStream(t *testing.T) {
	compressed := compressInPieces(bytes.Repeat([]byte("abc"), 10_000))
	d := newZlibDecompressor()
	if err := d.decompress(compressed[:10], false, func([]byte) error { return nil }); err != nil {
		t.Fatal(err)
	}
	d.Close()
	d.Close()
}
