package parser_test

// parser_bench_test.go — the end-to-end Advance benchmark: parser throughput over a realistic chunk of terminal output (SGR-heavy colored lines + escape dispatches + long printable runs), one fresh model per iteration. UNTAGGED on purpose: benchmarks only run under -bench, so the default gate never pays for it, and `go test -bench` answers identically in the SWAR build and the crane_simd build — the A/B IS the two builds (GOEXPERIMENT=simd go test -tags crane_simd -bench BenchmarkAdvance; add GODEBUG=simd=+512 to force the 64-lane AVX-512 path).

import (
	"fmt"
	"testing"

	"github.com/antgroup/hugescm/modules/vt/crosswords"
	"github.com/antgroup/hugescm/modules/vt/parser"
)

// benchCorpus builds n KiB of parser-plausible output: colored ls-style rows (SGR runs break the printable run every few words — the run scanners see escapes and terminators between wide printable runs) plus title lines.
func benchCorpus(kib int) []byte {
	seed := uint64(0x9E3779B97F4A7C15)
	next := func() uint64 { // LCG, deterministic
		seed ^= seed << 13
		seed ^= seed >> 7
		seed ^= seed << 17
		return seed
	}
	words := []string{"cmd", "grid", "render", "parser", "texture", "atlas", "scroll",
		"kitty", "glyph", "queue", "surface", "instance", "shadow", "pass", "edge"}
	colors := []string{"\x1b[32m", "\x1b[1;34m", "\x1b[0m", "\x1b[90m", "\x1b[33;1m"}
	var out []byte
	want := kib << 10
	for len(out) < want {
		out = append(out, []byte("\x1b[H")...)
		for i := 0; i < 60 && len(out) < want; i++ {
			for range 6 {
				if next()&3 == 0 {
					out = append(out, colors[next()%uint64(len(colors))]...)
				}
				out = append(out, words[next()%uint64(len(words))]...)
				out = append(out, ' ')
			}
			out = append(out, "\r\n"...)
		}
		out = append(out, fmt.Sprintf("\x1b]0;bench %d\x07", next()%1000)...)
	}
	return out[:want]
}

// BenchmarkAdvance is the money number: whole-parse throughput per build; the corpus resets the screen per row-block so the arena state stays comparable across iterations.
func BenchmarkAdvance(b *testing.B) {
	for _, kib := range []int{32, 512} {
		b.Run(fmt.Sprintf("corpus%dKiB", kib), func(b *testing.B) {
			corpus := benchCorpus(kib)
			b.SetBytes(int64(len(corpus)))
			b.ReportAllocs()
			for i := 0; i < b.N; i++ {
				// rows-first: New(rows, cols, scrollback, cursorShape) — the vt-oracle posture (24×80 + scrollback).
				term := crosswords.New(24, 80, 1024, crosswords.CursorShapeBlock)
				parser.New().Advance(term, corpus)
			}
		})
	}
}
