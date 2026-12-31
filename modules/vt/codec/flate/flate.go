// Package flate registers the stdlib flate codec for KSS1 snapshot pages.
package flate

import (
	"bytes"
	stdf "compress/flate"
	"io"

	"github.com/antgroup/hugescm/modules/vt/codec"
)

func init() {
	codec.Register(codec.Codec{ID: codec.Flate, EncodeAll: encodeAll, DecodeAll: decodeAll, DecodeAllBounded: decodeAllBounded})
}

func encodeAll(src, dst []byte) []byte {
	var buf bytes.Buffer
	zw, err := stdf.NewWriter(&buf, stdf.BestSpeed)
	if err != nil {
		return nil
	}
	if _, err := zw.Write(src); err != nil {
		return nil
	}
	if err := zw.Close(); err != nil {
		return nil
	}
	return append(dst, buf.Bytes()...)
}

func decodeAll(src, dst []byte) ([]byte, error) {
	zr := stdf.NewReader(bytes.NewReader(src))
	defer zr.Close() // nolint:errcheck // read-only decompressor
	data, err := io.ReadAll(zr)
	if err != nil {
		return nil, err
	}
	return append(dst, data...), nil
}

func decodeAllBounded(src, dst []byte, limit int) ([]byte, error) {
	if limit < 0 {
		limit = 0
	}
	zr := stdf.NewReader(bytes.NewReader(src))
	defer zr.Close() // nolint:errcheck // read-only decompressor
	var r io.Reader = zr
	if limit < int(^uint(0)>>1) {
		r = io.LimitReader(zr, int64(limit)+1)
	}
	data, err := io.ReadAll(r)
	if err != nil {
		return nil, err
	}
	if len(data) > limit {
		return nil, codec.ErrOutputLimit
	}
	return append(dst, data...), nil
}
