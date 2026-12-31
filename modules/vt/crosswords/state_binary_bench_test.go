package crosswords

import (
	"testing"
)

func benchTerminalForSnapshot(b *testing.B) *Crosswords {
	b.Helper()
	t := New(24, 80, 2000, CursorShapeBlock)
	line := []byte("0123456789abcdefghijklmnopqrstuvwxyz \x1b[31mred\x1b[0m \x1b[1;4mbold\x1b[0m\r\n")
	for range 200 {
		t.Advance(line)
	}
	return t
}

func BenchmarkEncodeStateBinaryV1(b *testing.B) {
	term := benchTerminalForSnapshot(b)
	b.ReportAllocs()
	b.ResetTimer()
	for b.Loop() {
		blob, ok := term.EncodeStateBinary()
		if !ok || len(blob) == 0 {
			b.Fatal("encode failed")
		}
	}
}

func BenchmarkApplyStateBinaryV1(b *testing.B) {
	term := benchTerminalForSnapshot(b)
	blob, ok := term.EncodeStateBinary()
	if !ok {
		b.Fatal("encode failed")
	}
	b.ReportAllocs()
	b.ResetTimer()
	for b.Loop() {
		dst := New(24, 80, 2000, CursorShapeBlock)
		if err := dst.ApplyStateBinary(blob); err != nil {
			b.Fatal(err)
		}
	}
}

func benchTerminalLargeHistory(b *testing.B) *Crosswords {
	b.Helper()
	t := New(24, 80, 4000, CursorShapeBlock)
	var line []byte
	for i := range 3000 {
		line = append(line[:0],
			"0123456789abcdefghijklmnopqrstuvwxyz \x1b[31mred\x1b[0m "+
				"\x1b[1;4mbold\x1b[0m line="+itoaBench(i)+"\r\n"...)
		t.Advance(line)
	}
	return t
}

func itoaBench(v int) string {
	if v == 0 {
		return "0"
	}
	var buf [20]byte
	i := len(buf)
	for ; v > 0; v /= 10 {
		i--
		buf[i] = byte('0' + v%10)
	}
	return string(buf[i:])
}

func BenchmarkEncodeStateBinaryV1LargeHistory(b *testing.B) {
	term := benchTerminalLargeHistory(b)
	b.ReportAllocs()
	b.ResetTimer()
	for b.Loop() {
		blob, ok := term.EncodeStateBinary()
		if !ok || len(blob) == 0 {
			b.Fatal("encode failed")
		}
	}
}

func BenchmarkApplyStateBinaryV1LargeHistory(b *testing.B) {
	term := benchTerminalLargeHistory(b)
	blob, ok := term.EncodeStateBinary()
	if !ok {
		b.Fatal("encode failed")
	}
	b.ReportAllocs()
	b.ResetTimer()
	for b.Loop() {
		dst := New(24, 80, 4000, CursorShapeBlock)
		if err := dst.ApplyStateBinary(blob); err != nil {
			b.Fatal(err)
		}
	}
}
