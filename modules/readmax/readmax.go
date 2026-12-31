package readmax

import (
	"bytes"
	"fmt"
	"io"
	"os"
)

// ReadMax reads at most n bytes from r into a fresh buffer pre-grown to n.
func ReadMax(r io.Reader, n int64) ([]byte, error) {
	return GrowReadMax(r, n, int(n))
}

// GrowReadMax reads at most n bytes from r into a buffer pre-grown to grow — size the hint to the TYPICAL payload, not the bound, or every read pays the worst case.
func GrowReadMax(r io.Reader, n int64, grow int) ([]byte, error) {
	if grow <= 0 {
		grow = int(n)
	}
	var buf bytes.Buffer
	buf.Grow(grow)
	if _, err := buf.ReadFrom(io.LimitReader(r, n)); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

// ReadFileMax reads the whole file, erroring when it exceeds max bytes (the cap guards against pathological files, not the normal payload); the os.Open error passes through unwrapped so errors.Is(err, os.ErrNotExist) keeps working.
func ReadFileMax(path string, maxVal int64) ([]byte, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close() // nolint:errcheck // best-effort cleanup
	data, err := GrowReadMax(f, maxVal+1, int(maxVal/2)+512)
	if err != nil {
		return nil, err
	}
	if int64(len(data)) > maxVal {
		return nil, fmt.Errorf("readmax: %s exceeds the %d-byte read cap", path, maxVal)
	}
	return data, nil
}
