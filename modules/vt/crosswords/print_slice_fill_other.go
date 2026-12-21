//go:build !amd64 && !arm64

package crosswords

import "github.com/antgroup/hugescm/modules/vt/grid"

const asciiStoreEnabled = false

// storeASCII is unreachable when asciiStoreEnabled is false.
func storeASCII(dst *grid.Cell, src string, base grid.Cell) {}
