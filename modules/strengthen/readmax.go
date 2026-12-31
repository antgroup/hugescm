package strengthen

import (
	"io"

	"github.com/antgroup/hugescm/modules/readmax"
)

// ReadMax reads at most n bytes from r into a fresh buffer pre-grown to n.
func ReadMax(r io.Reader, n int64) ([]byte, error) { return readmax.ReadMax(r, n) }

// GrowReadMax reads at most n bytes from r into a buffer pre-grown to grow.
func GrowReadMax(r io.Reader, n int64, grow int) ([]byte, error) {
	return readmax.GrowReadMax(r, n, grow)
}

// ReadFileMax reads the whole file, erroring when it exceeds maxVal bytes.
func ReadFileMax(path string, maxVal int64) ([]byte, error) {
	return readmax.ReadFileMax(path, maxVal)
}
