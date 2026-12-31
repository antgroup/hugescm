package vt

import (
	"strings"
	"testing"
)

func BenchmarkMouseButtonReport(b *testing.B) {
	s := newBenchSurface(120, 40, 2000, 10)
	s.Inject([]byte("\x1b[?1000h\x1b[?1006h"))
	b.ReportAllocs()
	for b.Loop() {
		if !s.MouseButton(10, 10, 0, true, 0) {
			b.Fatal("mouse report refused")
		}
		s.MouseButton(10, 10, 0, false, 0)
	}
}

func BenchmarkMouseMotionReport(b *testing.B) {
	s := newBenchSurface(120, 40, 2000, 10)
	s.Inject([]byte("\x1b[?1003h\x1b[?1006h"))
	b.ReportAllocs()
	for i := range b.N {
		if !s.MouseMotion(uint16(i%120), uint16(i%40), 0, 0) {
			b.Fatal("motion report refused")
		}
	}
}

func BenchmarkSelectionTextScrollback(b *testing.B) {
	s := newBenchSurface(120, 40, 4000, 1000)
	s.SelectionAll()
	text := s.SelectionText()
	if text == "" {
		b.Fatal("empty selection")
	}
	b.SetBytes(int64(len(text)))
	b.ReportAllocs()
	b.ResetTimer()
	for b.Loop() {
		if n := len(s.SelectionText()); n != len(text) {
			b.Fatalf("selection length changed: %d != %d", n, len(text))
		}
	}
}

func BenchmarkStateSnapshotBinarySurface(b *testing.B) {
	s := newBenchSurface(120, 40, 4000, 500)
	b.ReportAllocs()
	for b.Loop() {
		blob, ok := s.StateSnapshotBinary()
		if !ok || len(blob) == 0 {
			b.Fatal("snapshot refused")
		}
	}
}

func BenchmarkApplyStateBinarySurface(b *testing.B) {
	src := newBenchSurface(120, 40, 4000, 500)
	blob, ok := src.StateSnapshotBinary()
	if !ok {
		b.Fatal("snapshot refused")
	}
	b.ReportAllocs()
	for b.Loop() {
		dst := newBenchSurface(120, 40, 4000, 0)
		if err := dst.ApplyStateBinary(blob); err != nil {
			b.Fatal(err)
		}
	}
}

func BenchmarkHistorySGR(b *testing.B) {
	s := newBenchSurface(120, 40, 4000, 1000)
	out := s.HistorySGR(200, 64<<10)
	if out == "" {
		b.Fatal("empty history")
	}
	b.SetBytes(int64(len(out)))
	b.ReportAllocs()
	b.ResetTimer()
	for b.Loop() {
		_ = s.HistorySGR(200, 64<<10)
	}
}

func BenchmarkInputLargePaste(b *testing.B) {
	payload := []byte(strings.Repeat("paste line with 世界 and é\r\n", 4096))
	s := newBenchSurface(120, 40, 4000, 0)
	b.SetBytes(int64(len(payload)))
	b.ReportAllocs()
	for b.Loop() {
		s.Inject(payload)
	}
}
