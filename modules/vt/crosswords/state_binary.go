// Binary state snapshot: exact terminal state for a client running the same emulator.

package crosswords

import (
	"encoding/binary"
	"errors"
	"fmt"
	"sort"
	"time"
	"unicode/utf8"

	"github.com/antgroup/hugescm/modules/vt/codec"
	"github.com/antgroup/hugescm/modules/vt/grid"
	"github.com/antgroup/hugescm/modules/vt/parser"
)

// BinaryStateVersion is the KSS1 state snapshot format revision.
const BinaryStateVersion = 1

// stateVersionSupported reports whether version is the one current KSS1 revision.
func stateVersionSupported(version uint64) bool {
	return version == BinaryStateVersion
}

// History rows are grouped into independently compressed pages; the active screen stays raw.
const (
	stateHistoryPageRows = 64
	stateMaxPageBytes    = 8 << 20
	stateCompressMinRaw  = 256
)

// stateHistoryCompress is a test seam for measuring the page-compression win.
var stateHistoryCompress = true

// codecGet resolves the history-page codec; tests override it to simulate a host without flate.
var codecGet = codec.Get

// ErrBadState reports a malformed or unsupported binary state snapshot.
var ErrBadState = errors.New("crosswords: bad state snapshot")

const stateBinaryMagic = "KSS1"

const (
	stateMaxString    = 1 << 20
	stateMaxRows      = 1 << 20
	stateMaxTable     = 1 << 16
	stateMaxRunes     = 1 << 12
	stateMaxGridCells = 32 << 20
	stateMaxTail      = 2 << 20
	// stateMaxContinuation must cover parser's maxStringContinuationBytes (the OSC accumulator cap).
	stateMaxContinuation = 8 << 20
)

// stateWriter is the append-only encoder for the binary state snapshot; bad records a value the decoder would reject.
type stateWriter struct {
	buf []byte
	bad bool
}

func (w *stateWriter) fail() { w.bad = true }

func (w *stateWriter) putByte(b byte)      { w.buf = append(w.buf, b) }
func (w *stateWriter) putBool(v bool)      { w.putByte(boolByte(v)) }
func (w *stateWriter) putUvarint(v uint64) { w.buf = binary.AppendUvarint(w.buf, v) }
func (w *stateWriter) putVarint(v int64)   { w.buf = binary.AppendVarint(w.buf, v) }
func (w *stateWriter) putRaw(p string)     { w.buf = append(w.buf, p...) }
func (w *stateWriter) putBytes(p []byte) {
	w.putUvarint(uint64(len(p)))
	w.buf = append(w.buf, p...)
}
func (w *stateWriter) putBytesMax(p []byte, maxVal int) {
	if len(p) > maxVal {
		w.fail()
		return
	}
	w.putBytes(p)
}
func (w *stateWriter) putString(s string) {
	if len(s) > stateMaxString {
		w.fail()
		return
	}
	w.putUvarint(uint64(len(s)))
	w.buf = append(w.buf, s...)
}
func (w *stateWriter) putRunes(rs []rune) {
	if len(rs) > stateMaxRunes {
		w.fail()
		return
	}
	w.putUvarint(uint64(len(rs)))
	for _, r := range rs {
		w.putUvarint(uint64(r))
	}
}

func boolByte(v bool) byte {
	if v {
		return 1
	}
	return 0
}

// stateReader is the bounds-checked decoder for the binary state snapshot.
type stateReader struct {
	buf []byte
	off int
	err bool
}

func (r *stateReader) fail() {
	r.err = true
}

func (r *stateReader) bad() error {
	return fmt.Errorf("%w (byte %d of %d)", ErrBadState, r.off, len(r.buf))
}

func (r *stateReader) raw(n int) []byte {
	if r.err || n < 0 || r.off+n > len(r.buf) {
		r.fail()
		return nil
	}
	p := r.buf[r.off : r.off+n]
	r.off += n
	return p
}

func (r *stateReader) byteVal() byte {
	p := r.raw(1)
	if p == nil {
		return 0
	}
	return p[0]
}

func (r *stateReader) boolVal() bool { return r.byteVal() != 0 }

func (r *stateReader) uvarint() uint64 {
	if r.err {
		return 0
	}
	v, n := binary.Uvarint(r.buf[r.off:])
	if n <= 0 {
		r.fail()
		return 0
	}
	r.off += n
	return v
}

func (r *stateReader) varint() int64 {
	if r.err {
		return 0
	}
	v, n := binary.Varint(r.buf[r.off:])
	if n <= 0 {
		r.fail()
		return 0
	}
	r.off += n
	return v
}

func (r *stateReader) bytes(maxVal int) []byte {
	n := r.uvarint()
	if r.err || n > uint64(maxVal) || n > uint64(len(r.buf)-r.off) {
		r.fail()
		return nil
	}
	return r.raw(int(n))
}

func (r *stateReader) string() string { return string(r.bytes(stateMaxString)) }

func (r *stateReader) uint32Val() uint32 {
	v := r.uvarint()
	if r.err || v > 1<<32-1 {
		r.fail()
		return 0
	}
	return uint32(v)
}

func (r *stateReader) uint8Val() uint8 {
	v := r.uvarint()
	if r.err || v > 1<<8-1 {
		r.fail()
		return 0
	}
	return uint8(v)
}

func (r *stateReader) lineVal() grid.Line {
	v := r.varint()
	if r.err || int64(int32(v)) != v {
		r.fail()
		return 0
	}
	return grid.Line(v)
}

func (r *stateReader) runes() []rune {
	n := r.uvarint()
	if r.err || n > stateMaxRunes {
		r.fail()
		return nil
	}
	out := make([]rune, n)
	for i := range out {
		rn := rune(r.uvarint())
		if !utf8.ValidRune(rn) {
			r.fail()
			return nil
		}
		out[i] = rn
	}
	return out
}

// EncodeStateBinary serializes the full terminal state at any parser boundary; false means the state exceeds snapshot limits.
func (t *Crosswords) EncodeStateBinary() ([]byte, bool) {
	blob, _, ok := t.EncodeStateBinarySplit()
	return blob, ok
}

// EncodeStateBinarySplit also returns the prefix offset after the active screen rows.
func (t *Crosswords) EncodeStateBinarySplit() ([]byte, int, bool) {
	cont, ok := t.parser.Continuation()
	if !ok {
		return nil, 0, false
	}
	return t.encodeStateBinary(cont)
}

func (t *Crosswords) encodeStateBinary(continuation []byte) ([]byte, int, bool) {
	if t.hasOversizedGraphicsStash() {
		return nil, 0, false
	}
	w := &stateWriter{}
	w.putRaw(stateBinaryMagic)
	w.putUvarint(uint64(BinaryStateVersion))
	w.putUvarint(uint64(t.mode))
	w.putVarint(int64(t.scrollStart))
	w.putVarint(int64(t.scrollEnd))
	w.putUvarint(uint64(t.marginLeft))
	w.putUvarint(uint64(t.marginRightEx))
	for _, charset := range t.charsets {
		w.putByte(byte(charset))
	}
	w.putByte(byte(t.activeCharset))
	w.putByte(byte(t.singleShift))
	w.putByte(byte(t.cursorShape))
	w.putByte(byte(t.defaultCursorShape))
	w.putBool(t.blinkingCursor)

	keys := make([]int, 0, len(t.savedPrivate))
	for key := range t.savedPrivate {
		keys = append(keys, int(key))
	}
	sort.Ints(keys)
	w.putUvarint(uint64(len(keys)))
	for _, key := range keys {
		w.putUvarint(uint64(key))
		w.putBool(t.savedPrivate[uint16(key)])
	}

	paletteCount := 0
	if t.palette != nil {
		for _, color := range t.palette {
			if color != nil {
				paletteCount++
			}
		}
	}
	w.putUvarint(uint64(paletteCount))
	if t.palette != nil {
		for index, color := range t.palette {
			if color == nil {
				continue
			}
			w.putUvarint(uint64(index))
			w.putByte(color.R)
			w.putByte(color.G)
			w.putByte(color.B)
		}
	}
	specialCount := 0
	for _, color := range t.specialColors {
		if color != nil {
			specialCount++
		}
	}
	w.putUvarint(uint64(specialCount))
	for index, color := range t.specialColors {
		if color == nil {
			continue
		}
		w.putUvarint(uint64(index))
		w.putByte(color.R)
		w.putByte(color.G)
		w.putByte(color.B)
	}
	w.putBool(t.colorSchemeKnown)
	w.putBool(t.colorSchemeDark)
	w.putUvarint(uint64(len(t.sixelPalette)))
	for _, color := range t.sixelPalette {
		w.putByte(color.R)
		w.putByte(color.G)
		w.putByte(color.B)
	}
	w.putUvarint(uint64(t.precedingChar))
	w.putByte(byte(t.protectedMode))
	w.putBool(t.anyTextBlocks)
	w.putRunes(t.pendingPrepend)

	w.putUvarint(uint64(t.keyboardModeIdx))
	for _, mode := range t.keyboardModeStack {
		w.putByte(mode)
	}
	w.putUvarint(uint64(t.inactiveKeyboardModeIdx))
	for _, mode := range t.inactiveKeyboardModeStack {
		w.putByte(mode)
	}
	w.putByte(t.modifyOtherKeys)

	w.putUvarint(uint64(len(t.tabs.set)))
	for i := 0; i < len(t.tabs.set); i += 8 {
		var bits byte
		for bit := 0; bit < 8 && i+bit < len(t.tabs.set); bit++ {
			if t.tabs.set[i+bit] {
				bits |= 1 << bit
			}
		}
		w.putByte(bits)
	}
	putOsc133State(w, t)

	screenEnd := putGridState(w, t.grid)
	// The second slot is the hidden screen: the primary when the alternate or a console buffer is active, the VT alternate otherwise.
	if isAPIPage(t.activePage) || t.activePage == grid.PageAlt {
		putGridState(w, t.mainGrid)
	} else {
		putGridState(w, t.inactiveGrid)
	}
	w.putBool(t.syncArmed())
	w.putBytesMax(t.SyncTail(), stateMaxTail)
	w.putBytesMax(continuation, stateMaxContinuation)
	budget := stateMaxGraphicBytes
	putGraphicsScreen(w, &t.graphicsScreen, &budget)
	putGraphicsScreen(w, &t.inactiveGraphicsScreen, &budget)
	putKittyChunked(w, t)
	w.putUvarint(t.atlasGraphicSeq)
	if w.bad {
		return nil, 0, false
	}
	return w.buf, screenEnd, true
}

type stateHeader struct {
	mode                      Mode
	scrollStart, scrollEnd    grid.Line
	marginLeft, marginRightEx grid.Column
	charsets                  [4]StandardCharset
	activeCharset             CharsetIndex
	singleShift               int8
	cursorShape               CursorShape
	defaultCursorShape        CursorShape
	blinkingCursor            bool
	savedPrivate              map[uint16]bool
	palette                   paletteTable
	paletteSet                bool
	specialColors             [specialColorSlots]*ColorRGB
	colorSchemeKnown          bool
	colorSchemeDark           bool
	sixelPalette              []ColorRGB
	precedingChar             rune
	protected                 protectedModeClass
	anyTextBlocks             bool
	pendingPrepend            []rune
	keyboardStack             [keyboardModeStackMaxDepth]uint8
	keyboardIdx               int
	inactiveKeyboardStack     [keyboardModeStackMaxDepth]uint8
	inactiveKeyboardIdx       int
	modifyOtherKeys           byte
	tabs                      tabStops
	osc133                    osc133Flow
	osc133Redraw              promptRedrawMode
	osc133InputSaved          bool
	osc133PasteEvents         bool
	osc133EndsReported        bool
	commandRunning            bool
	commandLine               string
	commandLineExpanded       string
	promptSpecialKey          bool
	promptClickEvents         uint8
	shellStatus               ShellStatus
}

// putOsc133State writes the OSC 133 semantic flow and command metadata.
func putOsc133State(w *stateWriter, t *Crosswords) {
	w.putByte(byte(t.osc133.kind))
	w.putBool(t.osc133.seen)
	w.putBool(t.osc133.clearEol)
	w.putByte(byte(t.osc133Redraw))
	w.putBool(t.osc133InputSaved)
	w.putBool(t.osc133PasteEvents)
	w.putBool(t.osc133EndsReported)
	w.putBool(t.commandRunning)
	w.putString(t.commandLine)
	w.putString(t.commandLineExpanded)
	w.putBool(t.promptSpecialKey)
	w.putByte(t.promptClickEvents)
	w.putByte(byte(t.shellStatus.Phase))
	w.putVarint(int64(t.shellStatus.ExitCode))
	w.putBool(t.shellStatus.HasExitCode)
}

// readStateHeader parses every field before the two grid states.
func readStateHeader(r *stateReader) (stateHeader, error) {
	var h stateHeader
	const modeKnownMask = Mode(1<<49 - 1)
	h.mode = Mode(r.uvarint())
	if h.mode&^modeKnownMask != 0 {
		return h, r.bad()
	}
	h.scrollStart = r.lineVal()
	h.scrollEnd = r.lineVal()
	left, right := r.uint32Val(), r.uint32Val()
	if left > 1<<31-1 || right > 1<<31-1 {
		return h, r.bad()
	}
	h.marginLeft, h.marginRightEx = grid.Column(left), grid.Column(right)
	for i := range h.charsets {
		h.charsets[i] = StandardCharset(r.byteVal())
		if h.charsets[i] > StdBritish {
			return h, r.bad()
		}
	}
	h.activeCharset = CharsetIndex(r.byteVal())
	h.singleShift = int8(r.byteVal())
	if h.activeCharset > CharsetG3 {
		return h, r.bad()
	}
	if h.singleShift != ssNone && (h.singleShift < 0 || h.singleShift > int8(CharsetG3)) {
		return h, r.bad()
	}
	h.cursorShape = CursorShape(r.byteVal())
	h.defaultCursorShape = CursorShape(r.byteVal())
	if h.cursorShape > CursorShapeHidden || h.defaultCursorShape > CursorShapeHidden {
		return h, r.bad()
	}
	h.blinkingCursor = r.boolVal()

	savedCount := int(r.uvarint())
	if savedCount < 0 || savedCount > 0x10000 {
		return h, r.bad()
	}
	if savedCount > 0 {
		h.savedPrivate = make(map[uint16]bool, savedCount)
		for range savedCount {
			key := r.uvarint()
			if key > 0xFFFF {
				return h, r.bad()
			}
			h.savedPrivate[uint16(key)] = r.boolVal()
		}
	}

	paletteCount := int(r.uvarint())
	if paletteCount < 0 || paletteCount > paletteColorSlots {
		return h, r.bad()
	}
	h.paletteSet = paletteCount > 0
	for range paletteCount {
		index := r.uvarint()
		if index >= uint64(paletteColorSlots) {
			return h, r.bad()
		}
		h.palette[index] = &ColorRGB{R: r.byteVal(), G: r.byteVal(), B: r.byteVal()}
	}
	specialCount := int(r.uvarint())
	if specialCount < 0 || specialCount > specialColorSlots {
		return h, r.bad()
	}
	for range specialCount {
		index := r.uvarint()
		if index >= uint64(specialColorSlots) {
			return h, r.bad()
		}
		h.specialColors[index] = &ColorRGB{R: r.byteVal(), G: r.byteVal(), B: r.byteVal()}
	}
	h.colorSchemeKnown = r.boolVal()
	h.colorSchemeDark = r.boolVal()
	sixelCount := int(r.uvarint())
	if sixelCount < 0 || sixelCount > 65536 {
		return h, r.bad()
	}
	if sixelCount > 0 {
		h.sixelPalette = make([]ColorRGB, sixelCount)
		for i := range h.sixelPalette {
			h.sixelPalette[i] = ColorRGB{R: r.byteVal(), G: r.byteVal(), B: r.byteVal()}
		}
	}
	h.precedingChar = rune(r.uvarint())
	if !utf8.ValidRune(h.precedingChar) {
		return h, r.bad()
	}
	h.protected = protectedModeClass(r.byteVal())
	if h.protected > protectedModeDEC {
		return h, r.bad()
	}
	h.anyTextBlocks = r.boolVal()
	h.pendingPrepend = r.runes()
	if len(h.pendingPrepend) > maxZeroWidthPerCell {
		return h, r.bad()
	}

	h.keyboardIdx = int(r.uvarint())
	if h.keyboardIdx < 0 || h.keyboardIdx >= keyboardModeStackMaxDepth {
		return h, r.bad()
	}
	for i := range keyboardModeStackMaxDepth {
		h.keyboardStack[i] = r.byteVal()
	}
	h.inactiveKeyboardIdx = int(r.uvarint())
	if h.inactiveKeyboardIdx < 0 || h.inactiveKeyboardIdx >= keyboardModeStackMaxDepth {
		return h, r.bad()
	}
	for i := range keyboardModeStackMaxDepth {
		h.inactiveKeyboardStack[i] = r.byteVal()
	}
	h.modifyOtherKeys = r.byteVal()
	if h.modifyOtherKeys > 2 {
		return h, r.bad()
	}

	tabCount := int(r.uvarint())
	if tabCount < 0 || tabCount > 65535 {
		return h, r.bad()
	}
	h.tabs = tabStops{set: make([]bool, tabCount)}
	for i := 0; i < tabCount; i += 8 {
		bits := r.byteVal()
		for bit := 0; bit < 8 && i+bit < tabCount; bit++ {
			h.tabs.set[i+bit] = bits&(1<<bit) != 0
		}
	}
	h.osc133.kind = osc133Kind(r.byteVal())
	if h.osc133.kind > osc133Input {
		return h, r.bad()
	}
	h.osc133.seen = r.boolVal()
	h.osc133.clearEol = r.boolVal()
	h.osc133Redraw = promptRedrawMode(r.byteVal())
	if h.osc133Redraw > promptRedrawLast {
		return h, r.bad()
	}
	h.osc133InputSaved = r.boolVal()
	h.osc133PasteEvents = r.boolVal()
	h.osc133EndsReported = r.boolVal()
	h.commandRunning = r.boolVal()
	h.commandLine = r.string()
	h.commandLineExpanded = r.string()
	h.promptSpecialKey = r.boolVal()
	h.promptClickEvents = r.byteVal()
	if h.promptClickEvents > 2 {
		return h, r.bad()
	}
	h.shellStatus.Phase = ShellPhase(r.byteVal())
	if h.shellStatus.Phase > ShellRunning {
		return h, r.bad()
	}
	ec := r.varint()
	if int64(int(ec)) != ec {
		return h, r.bad()
	}
	h.shellStatus.ExitCode = int(ec)
	h.shellStatus.HasExitCode = r.boolVal()
	if r.err {
		return h, r.bad()
	}
	return h, nil
}

// stateHeaderGeometryValid reports whether the header's scrolling region and column margins fit a rows×cols screen.
func stateHeaderGeometryValid(h stateHeader, rows, cols int) bool {
	if h.scrollStart < 0 || h.scrollStart >= h.scrollEnd || int(h.scrollEnd) > rows {
		return false
	}
	if h.marginLeft < 0 || h.marginLeft > h.marginRightEx || int(h.marginRightEx) > cols {
		return false
	}
	return true
}

// applyStateHeader installs the scalar state shared by full and screen-only restores.
func (t *Crosswords) applyStateHeader(h stateHeader) {
	t.mode = h.mode
	t.scrollStart, t.scrollEnd = h.scrollStart, h.scrollEnd
	t.marginLeft, t.marginRightEx = h.marginLeft, h.marginRightEx
	t.charsets = h.charsets
	t.activeCharset = h.activeCharset
	t.singleShift = h.singleShift
	t.cursorShape = h.cursorShape
	t.defaultCursorShape = h.defaultCursorShape
	t.blinkingCursor = h.blinkingCursor
	t.savedPrivate = h.savedPrivate
	if h.paletteSet {
		palette := h.palette
		t.palette = &palette
	} else {
		t.palette = nil
	}
	t.specialColors = h.specialColors
	t.colorSchemeKnown = h.colorSchemeKnown
	t.colorSchemeDark = h.colorSchemeDark
	t.sixelPalette = h.sixelPalette
	t.precedingChar = h.precedingChar
	t.protectedMode = h.protected
	t.anyTextBlocks = h.anyTextBlocks
	t.keyboardModeStack = h.keyboardStack
	t.keyboardModeIdx = h.keyboardIdx
	t.inactiveKeyboardModeStack = h.inactiveKeyboardStack
	t.inactiveKeyboardModeIdx = h.inactiveKeyboardIdx
	t.modifyOtherKeys = h.modifyOtherKeys
	t.tabs = h.tabs
	t.osc133 = h.osc133
	t.osc133Redraw = h.osc133Redraw
	t.osc133InputSaved = h.osc133InputSaved
	t.osc133PasteEvents = h.osc133PasteEvents
	t.osc133EndsReported = h.osc133EndsReported
	t.commandRunning = h.commandRunning
	t.commandLine = h.commandLine
	t.commandLineExpanded = h.commandLineExpanded
	t.promptSpecialKey = h.promptSpecialKey
	t.promptClickEvents = h.promptClickEvents
	t.shellStatus = h.shellStatus
}

// resetStateRuntime clears parser residue, graphics, and host protocol state.
func (t *Crosswords) resetStateRuntime() {
	t.parser = parser.New()
	t.sync = syncState{}
	t.graphicsScreen = graphicsScreen{}
	t.inactiveGraphicsScreen = graphicsScreen{}
	t.sixel = nil
	t.kittyChunked = nil
	t.kittyTextureContents = nil
	t.kittyPendingImages = nil
	t.kittyCurrentChunkKey = 0
	t.selection = nil
	t.altScreenSelection = nil
	t.pendingPrepend = nil
	t.suppressJoin = false
	t.fullDamage = true
}

// ApplyStateBinary replaces t's state with blob (receiver must be fresh); history pages stay encoded until first read.
func (t *Crosswords) ApplyStateBinary(blob []byte) error {
	return t.applyStateBinary(blob, false)
}

// ApplyStateBinaryScreen restores only the visible screen and parser state, skipping scrollback rows.
func (t *Crosswords) ApplyStateBinaryScreen(blob []byte) error {
	return t.applyStateBinary(blob, true)
}

func (t *Crosswords) applyStateBinary(blob []byte, screenOnly bool) error {
	r := &stateReader{buf: blob}
	if string(r.raw(len(stateBinaryMagic))) != stateBinaryMagic {
		return r.bad()
	}
	version := r.uvarint()
	if !stateVersionSupported(version) {
		return r.bad()
	}
	h, err := readStateHeader(r)
	if err != nil {
		return err
	}
	active, err := getGridState(r, screenOnly, false)
	if err != nil {
		return err
	}
	if !stateHeaderGeometryValid(h, active.ScreenLines(), active.Columns()) {
		return r.bad()
	}
	inactive, err := getGridState(r, screenOnly, false)
	if err != nil {
		return err
	}
	syncArmed := r.boolVal()
	tail := r.bytes(stateMaxTail)
	if !syncArmed && len(tail) > 0 {
		return r.bad()
	}
	continuation := r.bytes(stateMaxContinuation)
	budget := stateMaxGraphicBytes
	activeGfx, err := getGraphicsScreen(r, &budget)
	if err != nil {
		return err
	}
	inactiveGfx, err := getGraphicsScreen(r, &budget)
	if err != nil {
		return err
	}
	chunked, chunkKey := getKittyChunked(r)
	atlasSeq := r.uvarint()
	if r.err || r.off != len(blob) {
		return r.bad()
	}
	t.applyStateHeader(h)
	// The serialized active grid is whichever VT screen the header's alt bit names.
	if h.mode.Has(ModeAltScreen) {
		t.mainGrid, t.inactiveGrid, t.activePage = inactive, active, grid.PageAlt
	} else {
		t.mainGrid, t.inactiveGrid, t.activePage = active, inactive, grid.PageMain
	}
	t.grid = active
	t.extraPages = nil
	t.pageStates = map[grid.Page]pageState{}
	t.resetStateRuntime()
	t.pendingPrepend = append([]rune(nil), h.pendingPrepend...)
	t.graphicsScreen = activeGfx
	t.inactiveGraphicsScreen = inactiveGfx
	t.kittyChunked = chunked
	t.kittyCurrentChunkKey = chunkKey
	t.atlasGraphicSeq = atlasSeq
	t.kittyVirtualVersion++
	t.kittyImageVersion++
	t.reseatGraphicsLedger()
	t.refitPlacedImages(false)
	if syncArmed {
		t.sync.buffer = append([]byte(nil), tail...)
		t.sync.deadline = time.Now().Add(syncUpdateTimeout)
	}
	if len(continuation) > 0 {
		t.Advance(continuation)
	}
	return nil
}

// ApplyStateBinaryScreenPrefix restores the active visible screen from the split prefix; the inactive grid and parser stay fresh.
func (t *Crosswords) ApplyStateBinaryScreenPrefix(blob []byte) error {
	r := &stateReader{buf: blob}
	if string(r.raw(len(stateBinaryMagic))) != stateBinaryMagic {
		return r.bad()
	}
	version := r.uvarint()
	if !stateVersionSupported(version) {
		return r.bad()
	}
	h, err := readStateHeader(r)
	if err != nil {
		return err
	}
	active, err := getGridState(r, true, true)
	if err != nil {
		return err
	}
	if !stateHeaderGeometryValid(h, active.ScreenLines(), active.Columns()) {
		return r.bad()
	}
	if r.err || r.off != len(blob) {
		return r.bad()
	}
	inactive := grid.New(active.ScreenLines(), active.Columns(), active.MaxScrollLimit())
	t.applyStateHeader(h)
	if h.mode.Has(ModeAltScreen) {
		t.mainGrid, t.inactiveGrid, t.activePage = inactive, active, grid.PageAlt
	} else {
		t.mainGrid, t.inactiveGrid, t.activePage = active, inactive, grid.PageMain
	}
	t.grid = active
	t.extraPages = nil
	t.pageStates = map[grid.Page]pageState{}
	t.resetStateRuntime()
	t.pendingPrepend = append([]rune(nil), h.pendingPrepend...)
	return nil
}
