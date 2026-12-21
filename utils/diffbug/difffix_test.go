package diffbug

import (
	"bytes"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"runtime"
	"testing"
	"unicode/utf8"

	"github.com/antgroup/hugescm/modules/diferenco"
	"github.com/antgroup/hugescm/modules/diferenco/color"
)

func TestDiffText(t *testing.T) {
	_, filename, _, _ := runtime.Caller(0)
	dir := filepath.Dir(filename)
	bytesA, err := os.ReadFile(filepath.Join(dir, "a.txt"))
	if err != nil {
		fmt.Fprintf(os.Stderr, "read a error: %v\n", err)
		return
	}
	bytesB, err := os.ReadFile(filepath.Join(dir, "b.txt"))
	if err != nil {
		fmt.Fprintf(os.Stderr, "read b error: %v\n", err)
		return
	}
	p, err := diferenco.Unified(t.Context(), &diferenco.Options{
		From: &diferenco.File{
			Name: "a.txt",
		},
		To: &diferenco.File{
			Name: "b.txt",
		},
		R1: bytes.NewReader(bytesA),
		R2: bytes.NewReader(bytesB),
	})
	if err != nil {
		fmt.Fprintf(os.Stderr, "binary diff\n")
		return
	}
	e := diferenco.NewUnifiedEncoder(os.Stderr, diferenco.WithColor(color.NewColorConfig()))
	_ = e.Encode([]*diferenco.Patch{p})
}

func TestRuneToString(t *testing.T) {
	rs := []rune{0xD800 + 1, 0xDFFF - 1, 1, 2, 3, utf8.MaxRune, math.MaxInt32}
	s := string(rs)
	rs2 := []rune(s)
	for _, c := range s {
		fmt.Fprintf(os.Stderr, "%04X\n", c)
	}
	for i, c := range rs2 {
		fmt.Fprintf(os.Stderr, "%d %04X\n", i, c)
	}
}
