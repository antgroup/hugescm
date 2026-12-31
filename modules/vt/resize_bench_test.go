package vt

import (
	"fmt"
	"strings"
	"testing"
)

// resize_bench_test.go: realistic resize shapes against a large scrollback.
const (
	resizeBenchCols    = 120
	resizeBenchRows    = 40
	resizeBenchHistory = 10_000
)

var resizeBenchWrappedTail = strings.Repeat("abcdefghijklmnopqrstuvwxyz", 7) + "abcdefgh"

type resizeBenchShape uint8

const (
	resizeShapePlain resizeBenchShape = iota
	resizeShapeEL
	resizeShapeELBG
	resizeShapeWrapped
)

func (s resizeBenchShape) String() string {
	switch s {
	case resizeShapePlain:
		return "plain"
	case resizeShapeEL:
		return "el"
	case resizeShapeELBG:
		return "el_bg"
	default:
		return "wrapped"
	}
}

type resizeBenchMode uint8

const (
	resizeModeCols resizeBenchMode = iota
	resizeModeColsNoReflow
	resizeModeRows
	resizeModeBoth
)

func (m resizeBenchMode) String() string {
	switch m {
	case resizeModeCols:
		return "cols"
	case resizeModeColsNoReflow:
		return "cols_no_reflow"
	case resizeModeRows:
		return "rows"
	default:
		return "both"
	}
}

func writeResizeBenchLine(b *strings.Builder, shape resizeBenchShape, i int) {
	switch shape {
	case resizeShapePlain:
		fmt.Fprintf(b, "line %05d compiling crate v0.1.0\r\n", i)
	case resizeShapeEL:
		fmt.Fprintf(b, "line %05d compiling crate v0.1.0\x1b[K\r\n", i)
	case resizeShapeELBG:
		fmt.Fprintf(b, "\x1b[44mline %05d compiling crate\x1b[K\x1b[0m\r\n", i)
	default:
		fmt.Fprintf(b, "line %05d %s\r\n", i, resizeBenchWrappedTail)
	}
}

// newResizeBenchSurface fills a history-sized scrollback through the VT stream, then disables autowrap for the no-reflow mode.
func newResizeBenchSurface(shape resizeBenchShape, mode resizeBenchMode) *Surface {
	e := NewEngine(DefaultSurfaceDelegate{})
	s, err := e.CreateSurface(&SurfaceDesc{
		Cols:       resizeBenchCols,
		Rows:       resizeBenchRows,
		Scrollback: resizeBenchHistory,
	})
	if err != nil {
		panic(err)
	}
	var b strings.Builder
	for i := range resizeBenchHistory + resizeBenchRows {
		writeResizeBenchLine(&b, shape, i)
	}
	s.Inject([]byte(b.String()))
	if mode == resizeModeColsNoReflow {
		s.Inject([]byte("\x1b[?7l"))
	}
	return s
}

// BenchmarkResizeMatrix measures the four content shapes across column, no-reflow, row and diagonal resize modes.
func BenchmarkResizeMatrix(b *testing.B) {
	shapes := []resizeBenchShape{resizeShapePlain, resizeShapeEL, resizeShapeELBG, resizeShapeWrapped}
	modes := []resizeBenchMode{resizeModeCols, resizeModeColsNoReflow, resizeModeRows, resizeModeBoth}
	for _, shape := range shapes {
		for _, mode := range modes {
			b.Run(fmt.Sprintf("%s/%s/%dk", shape, mode, resizeBenchHistory/1000), func(b *testing.B) {
				s := newResizeBenchSurface(shape, mode)
				b.ReportAllocs()
				for b.Loop() {
					switch mode {
					case resizeModeCols, resizeModeColsNoReflow:
						s.Resize(resizeBenchCols-1, resizeBenchRows, 0, 0)
						s.Resize(resizeBenchCols, resizeBenchRows, 0, 0)
					case resizeModeRows:
						s.Resize(resizeBenchCols, resizeBenchRows+10, 0, 0)
						s.Resize(resizeBenchCols, resizeBenchRows, 0, 0)
					case resizeModeBoth:
						s.Resize(resizeBenchCols-1, resizeBenchRows-1, 0, 0)
						s.Resize(resizeBenchCols, resizeBenchRows, 0, 0)
					}
				}
			})
		}
	}
}
