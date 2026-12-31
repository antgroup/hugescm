package crosswords

import (
	"bytes"
	"errors"
	"strings"
	"testing"

	"github.com/antgroup/hugescm/modules/graphics"
)

func kss1MinimalHeader(w *stateWriter, rows, cols int) {
	kss1HeaderWithPrepend(w, rows, cols, nil)
}

// kss1HeaderWithPrepend builds the minimal header with an explicit pendingPrepend rune list.
func kss1HeaderWithPrepend(w *stateWriter, rows, cols int, prepend []rune) {
	w.putRaw(stateBinaryMagic)
	w.putUvarint(BinaryStateVersion)
	w.putUvarint(0)
	w.putVarint(0)
	w.putVarint(int64(rows))
	w.putUvarint(0)
	w.putUvarint(uint64(cols))
	for range 4 {
		w.putByte(0)
	}
	w.putByte(0)
	w.putByte(0xFF)
	w.putByte(0)
	w.putByte(0)
	w.putBool(false)
	w.putUvarint(0)
	w.putUvarint(0)
	w.putUvarint(0)
	w.putBool(false)
	w.putBool(false)
	w.putUvarint(0)
	w.putUvarint(0)
	w.putByte(0)
	w.putBool(false)
	w.putRunes(prepend)
	w.putUvarint(0)
	for range keyboardModeStackMaxDepth {
		w.putByte(0)
	}
	w.putUvarint(0)
	for range keyboardModeStackMaxDepth {
		w.putByte(0)
	}
	w.putByte(0)
	w.putUvarint(0)
	putOsc133State(w, &Crosswords{})
}

func kss1TestGrid(w *stateWriter, cols, visible, total int, history func(*stateWriter)) {
	w.putUvarint(uint64(cols))
	w.putUvarint(uint64(visible))
	w.putUvarint(0)
	w.putVarint(0)
	w.putUvarint(0)
	w.putBool(false)
	w.putVarint(0)
	w.putUvarint(0)
	w.putBool(false)
	w.putBool(false)
	for range 2 {
		w.putByte(0)
		w.putByte(0)
		w.putByte(0)
		w.putUvarint(0)
	}
	w.putUvarint(0)
	w.putUvarint(0)
	w.putUvarint(0)
	w.putUvarint(0)
	w.putUvarint(0)
	w.putUvarint(0)
	w.putUvarint(uint64(total))
	for range visible {
		kss1TestRow(w)
	}
	if history != nil {
		history(w)
	}
}

func kss1TestRow(w *stateWriter) {
	w.putByte(0)
	w.putByte(0)
	w.putUvarint(0)
	w.putVarint(0)
	w.putBool(false)
	w.putUvarint(0)
	w.putUvarint(0)
}

func kss1TestTail(w *stateWriter) {
	w.putBool(false)
	w.putBytes(nil)
	w.putBytes(nil)
	for range 2 {
		for range 6 {
			w.putUvarint(0)
		}
	}
	w.putUvarint(0)
	w.putUvarint(0)
	w.putUvarint(0)
}

func kss1MinimalBlob(t *testing.T, cols, visible, total int, history func(*stateWriter)) []byte {
	t.Helper()
	w := &stateWriter{}
	kss1MinimalHeader(w, visible, cols)
	kss1TestGrid(w, cols, visible, total, history)
	kss1TestGrid(w, cols, visible, visible, nil)
	kss1TestTail(w)
	if w.bad {
		t.Fatal("test fixture encoder failed")
	}
	return w.buf
}

func TestStateBinaryRejectsOversizedGrid(t *testing.T) {
	blob := kss1MinimalBlob(t, 65535, 65535, 65535, nil)
	if err := New(2, 4, 0, CursorShapeBlock).ApplyStateBinary(blob); !errors.Is(err, ErrBadState) {
		t.Fatalf("oversized grid err = %v, want ErrBadState", err)
	}
	blob = kss1MinimalBlob(t, 100, 1, 50000, nil)
	if err := New(2, 4, 0, CursorShapeBlock).ApplyStateBinary(blob); !errors.Is(err, ErrBadState) {
		t.Fatalf("oversized history grid err = %v, want ErrBadState", err)
	}
}

func TestStateBinaryValidatesHistoryPages(t *testing.T) {
	valid := kss1MinimalBlob(t, 4, 1, 2, func(w *stateWriter) {
		w.putByte(0) // raw page
		w.putUvarint(1)
		w.putByte(1) // RLE row
		w.putByte(0)
		putRowMeta(w, rowMeta{})
		w.putUvarint(4)
		w.putUvarint(4)
		w.putUvarint(1)
		w.putUvarint(4)
		w.putUvarint(0)
	})
	if err := New(2, 4, 0, CursorShapeBlock).ApplyStateBinary(valid); err != nil {
		t.Fatalf("valid history page rejected: %v", err)
	}
	badRuns := kss1MinimalBlob(t, 4, 1, 2, func(w *stateWriter) {
		w.putByte(0)
		w.putUvarint(1)
		w.putByte(1)
		w.putByte(0)
		putRowMeta(w, rowMeta{})
		w.putUvarint(4)
		w.putUvarint(4)
		w.putUvarint(1)
		w.putUvarint(2)
		w.putUvarint(0)
	})
	if err := New(2, 4, 0, CursorShapeBlock).ApplyStateBinary(badRuns); !errors.Is(err, ErrBadState) {
		t.Fatalf("short RLE run err = %v, want ErrBadState", err)
	}
	tooMany := kss1MinimalBlob(t, 4, 1, 66, func(w *stateWriter) {
		w.putByte(0)
		w.putUvarint(65)
	})
	if err := New(2, 4, 0, CursorShapeBlock).ApplyStateBinary(tooMany); !errors.Is(err, ErrBadState) {
		t.Fatalf("page row count err = %v, want ErrBadState", err)
	}
}

func TestStateBinaryPrefixRejectsTrailingBytes(t *testing.T) {
	src := New(2, 3, 0, CursorShapeBlock)
	src.Advance([]byte("ab"))
	blob, screenLen, ok := src.EncodeStateBinarySplit()
	if !ok {
		t.Fatal("EncodeStateBinarySplit refused")
	}
	prefix := append(append([]byte(nil), blob[:screenLen]...), 0)
	if err := New(2, 3, 0, CursorShapeBlock).ApplyStateBinaryScreenPrefix(prefix); !errors.Is(err, ErrBadState) {
		t.Fatalf("prefix trailing byte err = %v, want ErrBadState", err)
	}
	if err := New(2, 3, 0, CursorShapeBlock).ApplyStateBinaryScreenPrefix(blob[:screenLen]); err != nil {
		t.Fatalf("clean prefix rejected: %v", err)
	}
}

func TestStateBinaryRestoresArmedSync(t *testing.T) {
	src := newTerm(4, 20, 0)
	src.Advance([]byte("\x1b[?2026h"))
	src.Advance([]byte("buffered-frame"))
	blob, ok := src.EncodeStateBinary()
	if !ok {
		t.Fatal("EncodeStateBinary refused")
	}
	dst := newTerm(4, 20, 0)
	if err := dst.ApplyStateBinary(blob); err != nil {
		t.Fatalf("ApplyStateBinary: %v", err)
	}
	_, wantPending := src.SyncTimeout()
	_, gotPending := dst.SyncTimeout()
	if !wantPending || !gotPending {
		t.Fatalf("sync pending want=%v got=%v", wantPending, gotPending)
	}
	if !bytes.Equal(src.SyncTail(), dst.SyncTail()) {
		t.Fatalf("sync tail want=%q got=%q", src.SyncTail(), dst.SyncTail())
	}
	assertSameState(t, src, dst)
	src.StopSync()
	dst.StopSync()
	assertSameState(t, src, dst)
}

func TestStateBinaryEncoderRejectsUndecodableState(t *testing.T) {
	src := newTerm(2, 4, 0)
	src.commandLine = strings.Repeat("x", stateMaxString+1)
	if _, ok := src.EncodeStateBinary(); ok {
		t.Fatal("ordered encoder accepted an oversized command line")
	}

	src = newTerm(2, 4, 0)
	oldBudget := stateMaxGraphicBytes
	stateMaxGraphicBytes = 10
	t.Cleanup(func() { stateMaxGraphicBytes = oldBudget })
	gd := graphics.GraphicData{ID: graphics.NewGraphicID(1), Width: 2, Height: 1, ColorType: graphics.ColorTypeRGBA, Pixels: make([]byte, 8)}
	src.graphics = []graphics.PlacedImage{{Data: gd}}
	src.inactiveGraphicsScreen.graphics = []graphics.PlacedImage{{Data: gd}}
	if _, ok := src.EncodeStateBinary(); ok {
		t.Fatal("encoder accepted combined graphics above budget")
	}
}

func TestStateBinaryChunkedPayloadDoesNotAliasInput(t *testing.T) {
	src := newTerm(2, 4, 0)
	cmd := defaultKittyCommand()
	cmd.payload = []byte{0xde, 0xad, 0xbe, 0xef}
	src.kittyChunked = map[uint32]*kittyChunkedTransmission{7: {cmd: cmd}}
	blob, ok := src.EncodeStateBinary()
	if !ok {
		t.Fatal("EncodeStateBinary refused")
	}
	dst := newTerm(2, 4, 0)
	if err := dst.ApplyStateBinary(blob); err != nil {
		t.Fatalf("ApplyStateBinary: %v", err)
	}
	idx := bytes.Index(blob, []byte{0xde, 0xad, 0xbe, 0xef})
	if idx < 0 {
		t.Fatal("payload not found in blob")
	}
	for i := range 4 {
		blob[idx+i] = 0
	}
	got := dst.kittyChunked[7].cmd.payload
	if !bytes.Equal(got, []byte{0xde, 0xad, 0xbe, 0xef}) {
		t.Fatalf("restored payload aliased input blob: %x", got)
	}
}

func TestStateBinaryDecoderRejectsIllegalEnums(t *testing.T) {
	r := &stateReader{buf: []byte{4}}
	if c := getColor(r); !r.err || c != 0 {
		t.Fatalf("unknown color kind accepted: c=%v err=%v", c, r.err)
	}
	r = &stateReader{buf: []byte{0, 0, 0, 0xFF, 0xFF, 0x04}}
	if getStyleState(r); !r.err {
		t.Fatal("oversized style flags accepted")
	}
	r = &stateReader{buf: []byte{0x08}}
	if getExtrasState(r); !r.err {
		t.Fatal("unknown extras flags accepted")
	}
	r = &stateReader{buf: []byte{0x80, 0x20, 0, 0}}
	if getRowMeta(r); !r.err {
		t.Fatal("unknown line flag accepted")
	}
	blob := kss1MinimalBlob(t, 4, 1, 1, nil)
	r = &stateReader{buf: blob}
	if string(r.raw(4)) != stateBinaryMagic {
		t.Fatal("bad fixture")
	}
	_ = r.uvarint()
	// Header corruption: cursorShape is the 15th header field; flip to an invalid enum.
	bad := append([]byte(nil), blob...)
	bad[16] = 99
	if err := New(2, 4, 0, CursorShapeBlock).ApplyStateBinary(bad); !errors.Is(err, ErrBadState) {
		t.Fatalf("illegal header enum err = %v, want ErrBadState", err)
	}
}

func TestStateBinaryRejectsAnimatedZeroAreaImage(t *testing.T) {
	src := newTerm(2, 4, 0)
	src.kittyImages = map[uint32]graphics.GraphicData{
		1: {Width: 0, Height: 0, ColorType: graphics.ColorTypeRGBA},
	}
	src.kittyAnimations = map[uint32]*kittyAnimation{
		1: {frames: []kittyAnimFrame{{}}, currentIdx: 0},
	}
	blob, ok := src.EncodeStateBinary()
	if !ok {
		t.Fatal("EncodeStateBinary refused fixture")
	}
	if err := New(2, 4, 0, CursorShapeBlock).ApplyStateBinary(blob); !errors.Is(err, ErrBadState) {
		t.Fatalf("animated zero-area image err = %v, want ErrBadState", err)
	}
	src = newTerm(2, 4, 0)
	src.kittyImages = map[uint32]graphics.GraphicData{
		1: {Width: 1, Height: 1, ColorType: graphics.ColorTypeRGBA, Pixels: []byte{1, 2, 3, 4}},
	}
	src.kittyAnimations = map[uint32]*kittyAnimation{
		1: {rootPixels: []byte{1, 2, 3, 4}, currentIdx: 1},
	}
	blob, ok = src.EncodeStateBinary()
	if !ok {
		t.Fatal("EncodeStateBinary refused fixture")
	}
	if err := New(2, 4, 0, CursorShapeBlock).ApplyStateBinary(blob); !errors.Is(err, ErrBadState) {
		t.Fatalf("out-of-range currentIdx err = %v, want ErrBadState", err)
	}
}

func TestKittyCommandDecoderValidatesEnums(t *testing.T) {
	budget := stateMaxGraphicBytes
	r := &stateReader{buf: []byte{99}}
	_ = getKittyCommand(r, &budget)
	if !r.err {
		t.Fatal("illegal kitty action accepted")
	}
}
