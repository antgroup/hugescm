package crosswords

import (
	"errors"
	"fmt"
	"reflect"
	"testing"

	"github.com/antgroup/hugescm/modules/vt/grid"
)

func TestStateBinaryRoundTrip(t *testing.T) {
	const rows, cols, scrollback = 6, 20, 100
	src := New(rows, cols, scrollback, CursorShapeBlock)
	src.Advance([]byte("plain " +
		"\x1b[31m\x1b[1mred-bold\x1b[0m " +
		"\x1b]8;id=lnk;http://example\x1b\\linked\x1b]8;;\x1b\\ " +
		"中é " +
		"\x1b]4;1;rgb:11/22/33\x1b\\" +
		"\x1b]10;rgb:44/55/66\x1b\\" +
		"\x1b[?25l\x1b[3 q" +
		"\x1b[?9001h" +
		"\x1b[2;4r" +
		"\x1b[?69h\x1b[2;9s" +
		"\x1b(0\x1b)0" +
		"\r\nsecond\r\nthird"))
	for range 8 {
		src.Advance([]byte("scroll-line\r\n"))
	}
	src.Advance([]byte("\x1b[44;33m"))
	src.Advance([]byte("\x1b7\x1b[1;1H\x1b[35mZ"))
	src.Advance([]byte("\x1b[?1049halt-content\x1b[?1049l"))
	src.sixelPalette = []ColorRGB{{R: 1, G: 2, B: 3}, {R: 9, G: 8, B: 7}}

	blob, ok := src.EncodeStateBinary()
	if !ok {
		t.Fatal("EncodeStateBinary refused a graphics-free terminal")
	}
	dst := New(rows, cols, scrollback, CursorShapeBlock)
	if err := dst.ApplyStateBinary(blob); err != nil {
		t.Fatalf("ApplyStateBinary: %v", err)
	}
	assertSameState(t, src, dst)

	// Live bytes after the snapshot must keep both emulators identical.
	next := []byte("Q\x1b8R\x1b[2;3H\x1b[5b\x1b[31mS\x0e")
	src.Advance(next)
	dst.Advance(next)
	assertSameState(t, src, dst)
}

func TestStateBinaryContinuesPendingSequence(t *testing.T) {
	const rows, cols, scrollback = 6, 20, 100
	cases := []struct {
		name   string
		prefix string
		suffix string
	}{
		{"csi", "a\x1b[3", "1mX"},
		{"osc", "a\x1b]0;tit", "\x07Y"},
		{"utf8", "a\xe5\xa5", "\xbdY"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			src := New(rows, cols, scrollback, CursorShapeBlock)
			src.Advance([]byte(tc.prefix))
			blob, ok := src.EncodeStateBinary()
			if !ok {
				t.Fatalf("EncodeStateBinary refused %q", tc.prefix)
			}
			dst := New(rows, cols, scrollback, CursorShapeBlock)
			if err := dst.ApplyStateBinary(blob); err != nil {
				t.Fatalf("ApplyStateBinary: %v", err)
			}
			assertSameState(t, src, dst)
			src.Advance([]byte(tc.suffix))
			dst.Advance([]byte(tc.suffix))
			assertSameState(t, src, dst)
		})
	}
}

func TestStateBinaryScreenSkipsHistory(t *testing.T) {
	const rows, cols, scrollback = 24, 80, 500
	src := New(rows, cols, scrollback, CursorShapeBlock)
	for i := range 200 {
		src.Advance([]byte("line-" + string(rune('a'+i%26)) + " repeated repeated repeated\r\n"))
	}
	blob, ok := src.EncodeStateBinary()
	if !ok {
		t.Fatal("EncodeStateBinary refused")
	}
	full := New(rows, cols, scrollback, CursorShapeBlock)
	if err := full.ApplyStateBinary(blob); err != nil {
		t.Fatalf("ApplyStateBinary: %v", err)
	}
	screen := New(rows, cols, scrollback, CursorShapeBlock)
	if err := screen.ApplyStateBinaryScreen(blob); err != nil {
		t.Fatalf("ApplyStateBinaryScreen: %v", err)
	}
	if screen.grid.HistorySize() != 0 {
		t.Fatalf("screen-only history=%d want 0", screen.grid.HistorySize())
	}
	if screen.grid.ScreenLines() != rows {
		t.Fatalf("screen-only lines=%d want %d", screen.grid.ScreenLines(), rows)
	}
	if full.grid.CursorPos() != screen.grid.CursorPos() || full.grid.CursorShouldWrap() != screen.grid.CursorShouldWrap() {
		t.Fatalf("cursor differs: full=%+v/%v screen=%+v/%v", full.grid.CursorPos(), full.grid.CursorShouldWrap(), screen.grid.CursorPos(), screen.grid.CursorShouldWrap())
	}
	if full.grid.PenStyle() != screen.grid.PenStyle() {
		t.Fatal("pen style differs")
	}
	for i := range rows {
		fr := full.grid.Row(full.grid.BottommostLine() - grid.Line(i))
		sr := screen.grid.Row(screen.grid.BottommostLine() - grid.Line(i))
		if fr.SemanticPrompt != sr.SemanticPrompt || fr.Occ() != sr.Occ() {
			t.Fatalf("row %d shape differs: full occ=%d prompt=%d screen occ=%d prompt=%d", i, fr.Occ(), fr.SemanticPrompt, sr.Occ(), sr.SemanticPrompt)
		}
		for col := range fr.Occ() {
			if a, b := fr.At(grid.Column(col)), sr.At(grid.Column(col)); a != b {
				t.Fatalf("row %d col %d cell=%#x want %#x", i, col, uint64(b), uint64(a))
			}
		}
	}
	if full.parser.AtGround() != screen.parser.AtGround() {
		t.Fatal("parser ground state differs")
	}
}

func TestStateBinaryRejectsRevision1(t *testing.T) {
	src := New(4, 8, 10, CursorShapeBlock)
	src.Advance([]byte("ok"))
	blob, ok := src.EncodeStateBinary()
	if !ok {
		t.Fatal("EncodeStateBinary refused a plain terminal")
	}
	blob[len(stateBinaryMagic)] = 1 // magic bytes, then the revision uvarint
	dst := New(4, 8, 10, CursorShapeBlock)
	if err := dst.ApplyStateBinary(blob); !errors.Is(err, ErrBadState) {
		t.Fatalf("ApplyStateBinary(rev1) err=%v want %v", err, ErrBadState)
	}
}

func TestStateBinaryRefusesOversizeStash(t *testing.T) {
	old := stateMaxGraphicBytes
	stateMaxGraphicBytes = 4
	t.Cleanup(func() { stateMaxGraphicBytes = old })
	term := New(4, 8, 10, CursorShapeBlock)
	term.kittyChunked = map[uint32]*kittyChunkedTransmission{
		1: {cmd: kittyCommand{payload: make([]byte, 5)}},
	}
	if _, ok := term.EncodeStateBinary(); ok {
		t.Fatal("EncodeStateBinary accepted an oversized in-flight stash")
	}
}

func TestStateBinaryHistoryPageCompression(t *testing.T) {
	const rows, cols, scrollback = 24, 80, 500
	src := New(rows, cols, scrollback, CursorShapeBlock)
	for i := range 500 {
		src.Advance([]byte(fmt.Sprintf("log line %d: the quick brown fox jumps over the lazy dog %d\r\n", i, i%17)))
	}

	raw, ok := func() ([]byte, bool) {
		old := stateHistoryCompress
		stateHistoryCompress = false
		defer func() { stateHistoryCompress = old }()
		return src.EncodeStateBinary()
	}()
	if !ok {
		t.Fatal("raw history encode refused")
	}
	comp, ok := src.EncodeStateBinary()
	if !ok {
		t.Fatal("compressed history encode refused")
	}
	if len(comp) >= len(raw) {
		t.Fatalf("page compression did not shrink the state: raw=%d compressed=%d", len(raw), len(comp))
	}
	t.Logf("history pages: raw=%d compressed=%d (%.1f%%)", len(raw), len(comp), 100*float64(len(comp))/float64(len(raw)))

	dst := New(rows, cols, scrollback, CursorShapeBlock)
	if err := dst.ApplyStateBinary(comp); err != nil {
		t.Fatalf("ApplyStateBinary: %v", err)
	}
	assertSameState(t, src, dst)
}

func TestStateBinaryCompressesRepeatedRows(t *testing.T) {
	const rows, cols, scrollback = 24, 80, 400
	src := New(rows, cols, scrollback, CursorShapeBlock)
	for range 200 {
		src.Advance([]byte("log line with repeated padding                    \r\n"))
	}
	v2, ok := src.EncodeStateBinary()
	if !ok {
		t.Fatal("state encode refused")
	}
	if len(v2) > 1000 {
		t.Fatalf("repeated rows encoded to %d bytes; want the repeat/RLE tags to keep it under 1000", len(v2))
	}
	t.Logf("repeated rows: %d bytes", len(v2))
	dst := New(rows, cols, scrollback, CursorShapeBlock)
	if err := dst.ApplyStateBinary(v2); err != nil {
		t.Fatalf("ApplyStateBinary: %v", err)
	}
	assertSameState(t, src, dst)
}

// TestStateBinaryLazyHistoryIgnoresVisibleEdits: a history page decodes from its own bytes, so edits
// to the visible row after apply cannot leak into a page whose first row matched it at encode time.
func TestStateBinaryLazyHistoryIgnoresVisibleEdits(t *testing.T) {
	const rows, cols, scrollback = 3, 20, 200
	src := New(rows, cols, scrollback, CursorShapeBlock)
	for range 200 {
		src.Advance([]byte("same\r\n"))
	}
	src.Advance([]byte("same")) // bottom visible row equals the first history row
	blob, ok := src.EncodeStateBinary()
	if !ok {
		t.Fatal("state encode refused")
	}
	dst := New(rows, cols, scrollback, CursorShapeBlock)
	if err := dst.ApplyStateBinary(blob); err != nil {
		t.Fatalf("ApplyStateBinary: %v", err)
	}
	dst.Advance([]byte("\x1b[3;1HDIFFERENT"))
	for line := src.grid.TopmostLine(); line < 0; line++ {
		wr, gr := src.grid.Row(line), dst.grid.Row(line)
		if wr.Occ() != gr.Occ() {
			t.Fatalf("line %d occ=%d want %d", line, gr.Occ(), wr.Occ())
		}
		for col := 0; col < wr.Occ(); col++ {
			if wc, gc := wr.At(grid.Column(col)), gr.At(grid.Column(col)); wc != gc {
				t.Fatalf("line %d col %d cell=%#x want %#x", line, col, uint64(gc), uint64(wc))
			}
		}
	}
}

func TestStateBinaryRejectsGarbage(t *testing.T) {
	term := New(4, 8, 10, CursorShapeBlock)
	if err := term.ApplyStateBinary([]byte("not-a-state")); !errors.Is(err, ErrBadState) {
		t.Fatalf("ApplyStateBinary err=%v want %v", err, ErrBadState)
	}
}

func assertSameState(t *testing.T, want, got *Crosswords) {
	t.Helper()
	if want.mode != got.mode {
		t.Fatalf("mode=%#x want %#x", got.mode, want.mode)
	}
	if want.scrollStart != got.scrollStart || want.scrollEnd != got.scrollEnd {
		t.Fatalf("scroll region=%d..%d want %d..%d", got.scrollStart, got.scrollEnd, want.scrollStart, want.scrollEnd)
	}
	if want.marginLeft != got.marginLeft || want.marginRightEx != got.marginRightEx {
		t.Fatalf("margins=%d..%d want %d..%d", got.marginLeft, got.marginRightEx, want.marginLeft, want.marginRightEx)
	}
	if want.charsets != got.charsets || want.activeCharset != got.activeCharset || want.singleShift != got.singleShift {
		t.Fatalf("charsets=%v/%d/%d want %v/%d/%d", got.charsets, got.activeCharset, got.singleShift, want.charsets, want.activeCharset, want.singleShift)
	}
	if want.cursorShape != got.cursorShape || want.defaultCursorShape != got.defaultCursorShape || want.blinkingCursor != got.blinkingCursor {
		t.Fatalf("cursor shape=%d/%d/%v want %d/%d/%v", got.cursorShape, got.defaultCursorShape, got.blinkingCursor, want.cursorShape, want.defaultCursorShape, want.blinkingCursor)
	}
	if !reflect.DeepEqual(want.savedPrivate, got.savedPrivate) {
		t.Fatalf("savedPrivate=%v want %v", got.savedPrivate, want.savedPrivate)
	}
	assertSamePalette(t, want, got)
	if want.colorSchemeKnown != got.colorSchemeKnown || want.colorSchemeDark != got.colorSchemeDark {
		t.Fatalf("color scheme=%v/%v want %v/%v", got.colorSchemeKnown, got.colorSchemeDark, want.colorSchemeKnown, want.colorSchemeDark)
	}
	if !reflect.DeepEqual(want.sixelPalette, got.sixelPalette) {
		t.Fatalf("sixel palette=%v want %v", got.sixelPalette, want.sixelPalette)
	}
	if want.precedingChar != got.precedingChar || want.protectedMode != got.protectedMode || want.anyTextBlocks != got.anyTextBlocks {
		t.Fatalf("preceding=%q protected=%d blocks=%v want %q/%d/%v", got.precedingChar, got.protectedMode, got.anyTextBlocks, want.precedingChar, want.protectedMode, want.anyTextBlocks)
	}
	if want.keyboardModeIdx != got.keyboardModeIdx || want.inactiveKeyboardModeIdx != got.inactiveKeyboardModeIdx ||
		want.keyboardModeStack != got.keyboardModeStack || want.inactiveKeyboardModeStack != got.inactiveKeyboardModeStack ||
		want.modifyOtherKeys != got.modifyOtherKeys {
		t.Fatal("keyboard mode state diverged")
	}
	if !reflect.DeepEqual(want.tabs.set, got.tabs.set) {
		t.Fatal("tab stops diverged")
	}
	assertSameGridState(t, want.grid, got.grid)
	assertSameGridState(t, want.inactiveGrid, got.inactiveGrid)
}

func assertSamePalette(t *testing.T, want, got *Crosswords) {
	t.Helper()
	for i := range paletteColorSlots {
		var a, b *ColorRGB
		if want.palette != nil {
			a = want.palette[i]
		}
		if got.palette != nil {
			b = got.palette[i]
		}
		if (a == nil) != (b == nil) || (a != nil && *a != *b) {
			t.Fatalf("palette slot %d=%v want %v", i, b, a)
		}
	}
	for i := range specialColorSlots {
		a, b := want.specialColors[i], got.specialColors[i]
		if (a == nil) != (b == nil) || (a != nil && *a != *b) {
			t.Fatalf("special color %d=%v want %v", i, b, a)
		}
	}
}

func assertSameGridState(t *testing.T, want, got *grid.Grid) {
	t.Helper()
	if want.Columns() != got.Columns() || want.ScreenLines() != got.ScreenLines() ||
		want.HistorySize() != got.HistorySize() || want.MaxScrollLimit() != got.MaxScrollLimit() {
		t.Fatalf("grid shape=%dx%d+%d/%d want %dx%d+%d/%d",
			got.Columns(), got.ScreenLines(), got.HistorySize(), got.MaxScrollLimit(),
			want.Columns(), want.ScreenLines(), want.HistorySize(), want.MaxScrollLimit())
	}
	if want.CursorPos() != got.CursorPos() || want.CursorShouldWrap() != got.CursorShouldWrap() {
		t.Fatalf("cursor=%+v/%v want %+v/%v", got.CursorPos(), got.CursorShouldWrap(), want.CursorPos(), want.CursorShouldWrap())
	}
	if want.PenStyle() != got.PenStyle() {
		t.Fatalf("pen=%+v want %+v", got.PenStyle(), want.PenStyle())
	}
	wp, ww, wo, ws := want.SavedCursorState()
	gp, gw, go_, gs := got.SavedCursorState()
	if wp != gp || ww != gw || wo != go_ || ws != gs {
		t.Fatalf("saved cursor=%+v/%v/%v/%+v want %+v/%v/%v/%+v", gp, gw, go_, gs, wp, ww, wo, ws)
	}
	for line := want.TopmostLine(); line <= want.BottommostLine(); line++ {
		wr, gr := want.Row(line), got.Row(line)
		if wr.SemanticPrompt != gr.SemanticPrompt {
			t.Fatalf("line %d prompt=%d want %d", line, gr.SemanticPrompt, wr.SemanticPrompt)
		}
		if wr.Occ() != gr.Occ() {
			t.Fatalf("line %d occ=%d want %d", line, gr.Occ(), wr.Occ())
		}
		for col := 0; col < wr.Occ(); col++ {
			if wc, gc := wr.At(grid.Column(col)), gr.At(grid.Column(col)); wc != gc {
				t.Fatalf("line %d col %d cell=%#x want %#x", line, col, uint64(gc), uint64(wc))
			}
		}
	}
}

func assertVisibleSame(t *testing.T, full, screen *Crosswords) {
	t.Helper()
	if full.grid.CursorPos() != screen.grid.CursorPos() || full.grid.CursorShouldWrap() != screen.grid.CursorShouldWrap() {
		t.Fatalf("cursor differs: full=%+v screen=%+v", full.grid.CursorPos(), screen.grid.CursorPos())
	}
	if full.grid.PenStyle() != screen.grid.PenStyle() {
		t.Fatal("pen style differs")
	}
	for i := range full.grid.ScreenLines() {
		fr := full.grid.Row(full.grid.BottommostLine() - grid.Line(i))
		sr := screen.grid.Row(screen.grid.BottommostLine() - grid.Line(i))
		if fr.Occ() != sr.Occ() || fr.SemanticPrompt != sr.SemanticPrompt {
			t.Fatalf("visible row %d differs", i)
		}
		for col := range fr.Occ() {
			if fr.At(grid.Column(col)) != sr.At(grid.Column(col)) {
				t.Fatalf("visible row %d col %d differs", i, col)
			}
		}
	}
}

func FuzzApplyStateBinary(f *testing.F) {
	src := New(6, 20, 100, CursorShapeBlock)
	src.Advance([]byte("seed\x1b[31 red\x1b]0;title\x07\r\nline two\x1b[3"))
	blob, ok := src.EncodeStateBinary()
	if !ok {
		f.Fatal("seed snapshot refused")
	}
	f.Add(blob)
	f.Add([]byte{})
	f.Add([]byte("KSS1"))
	f.Fuzz(func(t *testing.T, data []byte) {
		full := New(6, 20, 100, CursorShapeBlock)
		fullErr := full.ApplyStateBinary(data)
		screen := New(6, 20, 100, CursorShapeBlock)
		screenErr := screen.ApplyStateBinaryScreen(data)
		if fullErr != nil && !errors.Is(fullErr, ErrBadState) {
			t.Fatalf("ApplyStateBinary err=%v", fullErr)
		}
		if screenErr != nil && !errors.Is(screenErr, ErrBadState) {
			t.Fatalf("ApplyStateBinaryScreen err=%v", screenErr)
		}
		if fullErr != nil || screenErr != nil {
			return
		}
		assertVisibleSame(t, full, screen)
	})
}

func FuzzStateBinaryRoundTrip(f *testing.F) {
	for _, seed := range []string{
		"hello", "a\x1b[31mB\x1b[0m", "\x1b]0;title\x07", "line\r\nline\r\n",
		"\x1b[?1049halt\x1b[?1049l", "\x1b]8;;http://x\x07", "hi\xe5\xa5\xbd",
	} {
		f.Add([]byte(seed))
	}
	f.Fuzz(func(t *testing.T, data []byte) {
		src := New(6, 20, 200, CursorShapeBlock)
		src.Advance(data)
		src.StopSync()
		blob, screenLen, ok := src.EncodeStateBinarySplit()
		if !ok {
			return // graphics or an unsupported pending stream
		}
		dst := New(6, 20, 200, CursorShapeBlock)
		if err := dst.ApplyStateBinary(blob); err != nil {
			t.Fatalf("ApplyStateBinary: %v", err)
		}
		assertSameState(t, src, dst)
		if screenLen <= 0 || screenLen > len(blob) {
			t.Fatalf("screenLen=%d blob=%d", screenLen, len(blob))
		}
		prefix := New(6, 20, 200, CursorShapeBlock)
		if err := prefix.ApplyStateBinaryScreenPrefix(blob[:screenLen]); err != nil {
			t.Fatalf("ApplyStateBinaryScreenPrefix: %v", err)
		}
		assertVisibleSame(t, dst, prefix)
	})
}

func TestStateBinarySplitPrefix(t *testing.T) {
	const rows, cols, scrollback = 24, 80, 500
	src := New(rows, cols, scrollback, CursorShapeBlock)
	for i := range 200 {
		src.Advance([]byte("line-" + string(rune('a'+i%26)) + " \x1b[31mred\x1b[0m\r\n"))
	}
	src.Advance([]byte("screen-tail"))
	blob, screenLen, ok := src.EncodeStateBinarySplit()
	if !ok {
		t.Fatal("EncodeStateBinarySplit refused")
	}
	if screenLen <= 0 || screenLen >= len(blob) {
		t.Fatalf("screenLen=%d blob=%d", screenLen, len(blob))
	}
	full := New(rows, cols, scrollback, CursorShapeBlock)
	if err := full.ApplyStateBinary(blob); err != nil {
		t.Fatalf("ApplyStateBinary: %v", err)
	}
	prefix := New(rows, cols, scrollback, CursorShapeBlock)
	if err := prefix.ApplyStateBinaryScreenPrefix(blob[:screenLen]); err != nil {
		t.Fatalf("ApplyStateBinaryScreenPrefix: %v", err)
	}
	if prefix.grid.HistorySize() != 0 {
		t.Fatalf("prefix history=%d want 0", prefix.grid.HistorySize())
	}
	if full.grid.CursorPos() != prefix.grid.CursorPos() || full.grid.PenStyle() != prefix.grid.PenStyle() {
		t.Fatal("prefix cursor/pen differs from the full decode")
	}
	for i := range rows {
		fr := full.grid.Row(full.grid.BottommostLine() - grid.Line(i))
		pr := prefix.grid.Row(prefix.grid.BottommostLine() - grid.Line(i))
		if fr.Occ() != pr.Occ() || fr.SemanticPrompt != pr.SemanticPrompt {
			t.Fatalf("row %d shape differs", i)
		}
		for col := range fr.Occ() {
			if fr.At(grid.Column(col)) != pr.At(grid.Column(col)) {
				t.Fatalf("row %d col %d differs", i, col)
			}
		}
	}
}
