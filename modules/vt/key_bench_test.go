package vt

import "testing"

// key_bench_test.go pins the key encoder's cost across legacy, kitty and win32 modes.

var benchBytes []byte
var benchBool bool

func benchEncode(b *testing.B, ev KeyEvent, ctx EncodeContext) {
	b.Helper()
	b.ReportAllocs()
	for range b.N {
		benchBytes = Encode(&ev, &ctx)
	}
}

func BenchmarkEncodeLegacyLetter(b *testing.B) {
	benchEncode(b, KeyEvent{Key: CharKey('a'), Text: "a"}, EncodeContext{AltIsMeta: true})
}

func BenchmarkEncodeLegacyShiftLetter(b *testing.B) {
	benchEncode(b, KeyEvent{Key: CharKey('a'), Mods: ModShift, Text: "A"}, EncodeContext{AltIsMeta: true})
}

func BenchmarkEncodeLegacyCtrlLetter(b *testing.B) {
	benchEncode(b, KeyEvent{Key: CharKey('a'), Mods: ModCtrl}, EncodeContext{AltIsMeta: true})
}

func BenchmarkEncodeLegacyArrow(b *testing.B) {
	benchEncode(b, KeyEvent{Key: Up}, EncodeContext{AltIsMeta: true})
}

func BenchmarkEncodeLegacyF5(b *testing.B) {
	benchEncode(b, KeyEvent{Key: FuncKey(5)}, EncodeContext{AltIsMeta: true})
}

func BenchmarkEncodeWin32Letter(b *testing.B) {
	benchEncode(b, KeyEvent{Key: CharKey('a'), Text: "a"}, EncodeContext{AltIsMeta: true, Win32Input: true})
}

func BenchmarkEncodeWin32CtrlLetter(b *testing.B) {
	benchEncode(b, KeyEvent{Key: CharKey('a'), Mods: ModCtrl}, EncodeContext{AltIsMeta: true, Win32Input: true})
}

func BenchmarkEncodeWin32Arrow(b *testing.B) {
	benchEncode(b, KeyEvent{Key: Up}, EncodeContext{AltIsMeta: true, Win32Input: true})
}

func BenchmarkEncodeWin32Numpad(b *testing.B) {
	benchEncode(b, KeyEvent{Key: NumpadKey(Numpad5), Mods: ModNumLock, Text: "5"}, EncodeContext{AltIsMeta: true, Win32Input: true})
}

func BenchmarkEncodeKittyCtrlLetter(b *testing.B) {
	benchEncode(b, KeyEvent{Key: CharKey('a'), Mods: ModCtrl}, EncodeContext{AltIsMeta: true, Kitty: KittyDisambiguate | KittyReportEventTypes})
}

func benchSurfaceKey(b *testing.B, win32 bool) {
	e := NewEngine(DefaultSurfaceDelegate{})
	s, err := e.CreateSurface(&SurfaceDesc{Cols: 80, Rows: 24, Scrollback: 1000})
	if err != nil {
		b.Fatalf("CreateSurface: %v", err)
	}
	if win32 {
		s.SetWin32InputTrust(true)
		s.Inject([]byte("\x1b[?9001h"))
	}
	ev := KeyEvent{Key: CharKey('a'), Text: "a"}
	b.ReportAllocs()
	b.ResetTimer()
	for range b.N {
		s.Key(&ev)
	}
}

func BenchmarkSurfaceKeyLegacy(b *testing.B) { benchSurfaceKey(b, false) }
func BenchmarkSurfaceKeyWin32(b *testing.B)  { benchSurfaceKey(b, true) }

func BenchmarkSurfaceWin32InputCheck(b *testing.B) {
	e := NewEngine(DefaultSurfaceDelegate{})
	s, err := e.CreateSurface(&SurfaceDesc{Cols: 80, Rows: 24})
	if err != nil {
		b.Fatalf("CreateSurface: %v", err)
	}
	s.SetWin32InputTrust(true)
	s.Inject([]byte("\x1b[?9001h"))
	b.ReportAllocs()
	for range b.N {
		benchBool = s.Win32Input()
	}
}
