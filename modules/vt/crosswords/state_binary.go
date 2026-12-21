// Binary state snapshot: exact terminal state for a client running the same emulator.
package crosswords

import (
	"bytes"
	"compress/flate"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"slices"
	"sort"
	"time"

	"github.com/antgroup/hugescm/modules/graphics"
	"github.com/antgroup/hugescm/modules/vt/grid"
	"github.com/antgroup/hugescm/modules/vt/parser"
)

// BinaryStateVersion is the format version of EncodeStateBinary's payload.
const BinaryStateVersion = 5

// History rows are grouped into independently compressed pages; the active screen stays raw so
// ApplyStateBinaryScreenPrefix can stop at the screen boundary.
const (
	stateHistoryPageRows = 64
	stateMaxPageBytes    = 8 << 20
	stateCompressMinRaw  = 256
)

// stateHistoryCompress is a test seam for measuring the page-compression win.
var stateHistoryCompress = true

// ErrBadState reports a malformed or unsupported binary state snapshot.
var ErrBadState = errors.New("crosswords: bad state snapshot")

const stateBinaryMagic = "KSS1"

const (
	stateMaxString = 1 << 20
	stateMaxRows   = 1 << 20
	stateMaxTable  = 1 << 16
	stateMaxRunes  = 1 << 12
	stateMaxTail   = 2 << 20
	// stateMaxContinuation must cover parser's maxStringContinuationBytes (the OSC accumulator cap).
	stateMaxContinuation = 8 << 20
)

// stateWriter is the append-only encoder for the binary state snapshot.
type stateWriter struct{ buf []byte }

func (w *stateWriter) putByte(b byte)      { w.buf = append(w.buf, b) }
func (w *stateWriter) putBool(v bool)      { w.putByte(boolByte(v)) }
func (w *stateWriter) putUvarint(v uint64) { w.buf = binary.AppendUvarint(w.buf, v) }
func (w *stateWriter) putVarint(v int64)   { w.buf = binary.AppendVarint(w.buf, v) }
func (w *stateWriter) putRaw(p string)     { w.buf = append(w.buf, p...) }
func (w *stateWriter) putBytes(p []byte) {
	w.putUvarint(uint64(len(p)))
	w.buf = append(w.buf, p...)
}
func (w *stateWriter) putString(s string) {
	w.putUvarint(uint64(len(s)))
	w.buf = append(w.buf, s...)
}
func (w *stateWriter) putRunes(rs []rune) {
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

func (r *stateReader) bytes(limit int) []byte {
	n := r.uvarint()
	if r.err || n > uint64(limit) || n > uint64(len(r.buf)-r.off) {
		r.fail()
		return nil
	}
	return r.raw(int(n))
}

func (r *stateReader) string() string { return string(r.bytes(stateMaxString)) }

func (r *stateReader) runes() []rune {
	n := r.uvarint()
	if r.err || n > stateMaxRunes {
		r.fail()
		return nil
	}
	out := make([]rune, n)
	for i := range out {
		out[i] = rune(r.uvarint())
	}
	return out
}

// EncodeStateBinary serializes the full terminal state at any parser boundary; false means the
// state carries graphics or a pending stream sequence this revision cannot encode.
func (t *Crosswords) EncodeStateBinary() ([]byte, bool) {
	blob, _, ok := t.EncodeStateBinarySplit()
	return blob, ok
}

// EncodeStateBinarySplit also returns the byte offset after the active screen rows; that prefix
// is independently decodable by ApplyStateBinaryScreenPrefix.
func (t *Crosswords) EncodeStateBinarySplit() ([]byte, int, bool) {
	cont, ok := t.parser.Continuation()
	if !ok {
		return nil, 0, false
	}
	return t.encodeStateBinary(cont)
}

func (t *Crosswords) encodeStateBinary(continuation []byte) ([]byte, int, bool) {
	if t.hasGraphics() {
		return nil, 0, false
	}
	w := &stateWriter{}
	w.putRaw(stateBinaryMagic)
	w.putUvarint(BinaryStateVersion)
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

	w.putUvarint(uint64(t.keyboardModeIdx))
	for i := 0; i < t.keyboardModeIdx; i++ {
		w.putByte(t.keyboardModeStack[i])
	}
	w.putUvarint(uint64(t.inactiveKeyboardModeIdx))
	for i := 0; i < t.inactiveKeyboardModeIdx; i++ {
		w.putByte(t.inactiveKeyboardModeStack[i])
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

	screenEnd := putGridState(w, t.grid)
	// The second slot is the hidden screen: the primary when a console buffer is active (its
	// identity flattens to main on restore), the VT alternate otherwise.
	if isAPIPage(t.activePage) {
		putGridState(w, t.mainGrid)
	} else {
		putGridState(w, t.inactiveGrid)
	}
	w.putBytes(t.SyncTail())
	w.putBytes(continuation)
	putGraphicsScreen(w, &t.graphicsScreen)
	putGraphicsScreen(w, &t.inactiveGraphicsScreen)
	putKittyChunked(w, t)
	w.putUvarint(t.atlasGraphicSeq)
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
	keyboardStack             [keyboardModeStackMaxDepth]uint8
	keyboardIdx               int
	inactiveKeyboardStack     [keyboardModeStackMaxDepth]uint8
	inactiveKeyboardIdx       int
	modifyOtherKeys           byte
	tabs                      tabStops
}

// readStateHeader parses every field before the two grid states.
func readStateHeader(r *stateReader) (stateHeader, error) {
	var h stateHeader
	h.mode = Mode(r.uvarint())
	h.scrollStart = grid.Line(r.varint())
	h.scrollEnd = grid.Line(r.varint())
	h.marginLeft = grid.Column(r.uvarint())
	h.marginRightEx = grid.Column(r.uvarint())
	for i := range h.charsets {
		h.charsets[i] = StandardCharset(r.byteVal())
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
	h.protected = protectedModeClass(r.byteVal())
	h.anyTextBlocks = r.boolVal()

	h.keyboardIdx = int(r.uvarint())
	if h.keyboardIdx < 0 || h.keyboardIdx > keyboardModeStackMaxDepth {
		return h, r.bad()
	}
	for i := range h.keyboardIdx {
		h.keyboardStack[i] = r.byteVal()
	}
	h.inactiveKeyboardIdx = int(r.uvarint())
	if h.inactiveKeyboardIdx < 0 || h.inactiveKeyboardIdx > keyboardModeStackMaxDepth {
		return h, r.bad()
	}
	for i := range h.inactiveKeyboardIdx {
		h.inactiveKeyboardStack[i] = r.byteVal()
	}
	h.modifyOtherKeys = r.byteVal()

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
	if r.err {
		return h, r.bad()
	}
	return h, nil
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
	t.fullDamage = true
}

// ApplyStateBinary replaces t's state with blob (receiver must be fresh); history pages stay encoded until first read.
func (t *Crosswords) ApplyStateBinary(blob []byte) error {
	return t.applyStateBinary(blob, false)
}

// ApplyStateBinaryScreen restores only the visible screen and parser state, skipping the
// scrollback rows; the receiver can paint immediately while a full decode runs in the background.
func (t *Crosswords) ApplyStateBinaryScreen(blob []byte) error {
	return t.applyStateBinary(blob, true)
}

func (t *Crosswords) applyStateBinary(blob []byte, screenOnly bool) error {
	r := &stateReader{buf: blob}
	if string(r.raw(len(stateBinaryMagic))) != stateBinaryMagic {
		return r.bad()
	}
	if r.uvarint() != BinaryStateVersion {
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
	inactive, err := getGridState(r, screenOnly, false)
	if err != nil {
		return err
	}
	tail := r.bytes(stateMaxTail)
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
	t.graphicsScreen = activeGfx
	t.inactiveGraphicsScreen = inactiveGfx
	t.kittyChunked = chunked
	t.kittyCurrentChunkKey = chunkKey
	t.atlasGraphicSeq = atlasSeq
	t.kittyVirtualVersion++
	t.kittyImageVersion++
	t.reseatGraphicsLedger()
	t.refitPlacedImages()
	if len(continuation) > 0 {
		t.Advance(continuation)
	}
	if len(tail) > 0 {
		t.Advance(tail)
	}
	return nil
}

// ApplyStateBinaryScreenPrefix restores the active visible screen from the independently
// decodable prefix returned by EncodeStateBinarySplit; the inactive grid stays blank and the
// parser starts fresh.
func (t *Crosswords) ApplyStateBinaryScreenPrefix(blob []byte) error {
	r := &stateReader{buf: blob}
	if string(r.raw(len(stateBinaryMagic))) != stateBinaryMagic {
		return r.bad()
	}
	if r.uvarint() != BinaryStateVersion {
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
	if r.err {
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
	return nil
}

// pendingStashBytes is the in-flight chunked-transfer payload this revision would encode.
func (t *Crosswords) pendingStashBytes() int {
	total := 0
	for _, tr := range t.kittyChunked {
		total += len(tr.cmd.payload)
	}
	return total
}

// putKittyChunked writes in-flight m=1 transmissions and the current chunk pin.
func putKittyChunked(w *stateWriter, t *Crosswords) {
	w.putUvarint(uint64(len(t.kittyChunked)))
	keys := make([]uint32, 0, len(t.kittyChunked))
	for key := range t.kittyChunked {
		keys = append(keys, key)
	}
	slices.Sort(keys)
	for _, key := range keys {
		w.putUvarint(uint64(key))
		putKittyCommand(w, &t.kittyChunked[key].cmd)
	}
	w.putUvarint(uint64(t.kittyCurrentChunkKey))
}

func putKittyCommand(w *stateWriter, cmd *kittyCommand) {
	w.putUvarint(uint64(cmd.action))
	w.putUvarint(uint64(cmd.quiet))
	w.putBool(cmd.implicitID)
	w.putUvarint(uint64(cmd.format))
	w.putUvarint(uint64(cmd.medium))
	w.putUvarint(uint64(cmd.compression))
	w.putUvarint(uint64(cmd.width))
	w.putUvarint(uint64(cmd.height))
	w.putUvarint(uint64(cmd.size))
	w.putUvarint(uint64(cmd.offset))
	w.putUvarint(uint64(cmd.imageID))
	w.putUvarint(uint64(cmd.imageNumber))
	w.putUvarint(uint64(cmd.placementID))
	w.putBool(cmd.more)
	w.putUvarint(uint64(cmd.sourceX))
	w.putUvarint(uint64(cmd.sourceY))
	w.putUvarint(uint64(cmd.sourceWidth))
	w.putUvarint(uint64(cmd.sourceHeight))
	w.putUvarint(uint64(cmd.cellXOffset))
	w.putUvarint(uint64(cmd.cellYOffset))
	w.putUvarint(uint64(cmd.columns))
	w.putUvarint(uint64(cmd.rows))
	w.putUvarint(uint64(cmd.cursorMove))
	w.putBool(cmd.virtualPlace)
	w.putVarint(int64(cmd.zIndex))
	w.putUvarint(uint64(cmd.frameNumber))
	w.putUvarint(uint64(cmd.editFrame))
	w.putVarint(int64(cmd.frameGapMS))
	w.putUvarint(uint64(cmd.compMode))
	w.putUvarint(uint64(cmd.compBG))
	w.putUvarint(uint64(cmd.animAction))
	w.putUvarint(uint64(cmd.animLoops))
	w.putBool(cmd.chunkOnly)
	w.putString(cmd.parseError)
	w.putUvarint(uint64(cmd.deletePolicy))
	w.putBool(cmd.deleteFreed)
	w.putBytes(cmd.payload)
}

// getKittyChunked reads in-flight m=1 transmissions and the current chunk pin.
func getKittyChunked(r *stateReader) (map[uint32]*kittyChunkedTransmission, uint32) {
	count := int(r.uvarint())
	if r.err || count < 0 || count > stateMaxTable {
		r.fail()
		return nil, 0
	}
	var chunked map[uint32]*kittyChunkedTransmission
	if count > 0 {
		chunked = make(map[uint32]*kittyChunkedTransmission, count)
	}
	for range count {
		key := uint32(r.uvarint())
		cmd := getKittyCommand(r)
		if r.err {
			return nil, 0
		}
		chunked[key] = &kittyChunkedTransmission{cmd: cmd, lastTouched: time.Now()}
	}
	chunkKey := uint32(r.uvarint())
	return chunked, chunkKey
}

func getKittyCommand(r *stateReader) kittyCommand {
	var cmd kittyCommand
	cmd.action = kittyAction(r.uvarint())
	cmd.quiet = uint8(r.uvarint())
	cmd.implicitID = r.boolVal()
	cmd.format = kittyFormat(r.uvarint())
	cmd.medium = kittyMedium(r.uvarint())
	cmd.compression = kittyCompression(r.uvarint())
	cmd.width = uint32(r.uvarint())
	cmd.height = uint32(r.uvarint())
	cmd.size = uint32(r.uvarint())
	cmd.offset = uint32(r.uvarint())
	cmd.imageID = uint32(r.uvarint())
	cmd.imageNumber = uint32(r.uvarint())
	cmd.placementID = uint32(r.uvarint())
	cmd.more = r.boolVal()
	cmd.sourceX = uint32(r.uvarint())
	cmd.sourceY = uint32(r.uvarint())
	cmd.sourceWidth = uint32(r.uvarint())
	cmd.sourceHeight = uint32(r.uvarint())
	cmd.cellXOffset = uint32(r.uvarint())
	cmd.cellYOffset = uint32(r.uvarint())
	cmd.columns = uint32(r.uvarint())
	cmd.rows = uint32(r.uvarint())
	cmd.cursorMove = uint8(r.uvarint())
	cmd.virtualPlace = r.boolVal()
	cmd.zIndex = int32(r.varint())
	cmd.frameNumber = uint32(r.uvarint())
	cmd.editFrame = uint32(r.uvarint())
	cmd.frameGapMS = int32(r.varint())
	cmd.compMode = uint8(r.uvarint())
	cmd.compBG = uint32(r.uvarint())
	cmd.animAction = uint8(r.uvarint())
	cmd.animLoops = uint32(r.uvarint())
	cmd.chunkOnly = r.boolVal()
	cmd.parseError = r.string()
	cmd.deletePolicy = kittyDeletePolicy(r.uvarint())
	cmd.deleteFreed = r.boolVal()
	cmd.payload = r.bytes(stateMaxGraphicBytes)
	return cmd
}

// hasGraphics reports transient graphics this revision cannot encode, forcing the VT replay fallback.
func (t *Crosswords) hasGraphics() bool {
	return t.pendingStashBytes() > stateMaxGraphicBytes
}

func putColor(w *stateWriter, color grid.Color) {
	w.putByte(byte(color.Kind))
	switch color.Kind {
	case grid.ColorSpec:
		w.putByte(color.R)
		w.putByte(color.G)
		w.putByte(color.B)
	case grid.ColorIndexed:
		w.putByte(color.Index)
	case grid.ColorNamed:
		w.putUvarint(uint64(color.Named))
	}
}

func getColor(r *stateReader) grid.Color {
	color := grid.Color{Kind: grid.ColorKind(r.byteVal())}
	switch color.Kind {
	case grid.ColorSpec:
		color.R = r.byteVal()
		color.G = r.byteVal()
		color.B = r.byteVal()
	case grid.ColorIndexed:
		color.Index = r.byteVal()
	case grid.ColorNamed:
		color.Named = grid.NamedColor(r.uvarint())
	}
	return color
}

func putStyleState(w *stateWriter, style grid.Style) {
	putColor(w, style.FG)
	putColor(w, style.BG)
	putColor(w, style.UnderlineColor)
	w.putUvarint(uint64(style.Flags))
}

func getStyleState(r *stateReader) grid.Style {
	return grid.Style{
		FG:             getColor(r),
		BG:             getColor(r),
		UnderlineColor: getColor(r),
		Flags:          grid.CellFlags(r.uvarint()),
	}
}

func putExtrasState(w *stateWriter, extra grid.CellExtra) {
	var flags byte
	if extra.Hyperlink != nil {
		flags |= 1
	}
	if len(extra.Zerowidth) > 0 {
		flags |= 2
	}
	if extra.TextBlock.Scale != 0 {
		flags |= 4
	}
	w.putByte(flags)
	if extra.Hyperlink != nil {
		w.putString(extra.Hyperlink.ID())
		w.putString(extra.Hyperlink.URI())
	}
	if len(extra.Zerowidth) > 0 {
		w.putRunes(extra.Zerowidth)
	}
	if extra.TextBlock.Scale != 0 {
		block := extra.TextBlock
		w.putString(block.Text)
		w.putByte(block.Scale)
		w.putByte(block.Width)
		w.putByte(block.Numerator)
		w.putByte(block.Denominator)
		w.putByte(block.VAlign)
		w.putByte(block.HAlign)
	}
}

func getExtrasState(r *stateReader) grid.CellExtra {
	flags := r.byteVal()
	var extra grid.CellExtra
	if flags&1 != 0 {
		id := r.string()
		uri := r.string()
		link := grid.NewHyperlink(&id, uri)
		extra.Hyperlink = &link
	}
	if flags&2 != 0 {
		extra.Zerowidth = r.runes()
	}
	if flags&4 != 0 {
		extra.TextBlock = grid.TextBlock{
			Text:        r.string(),
			Scale:       r.byteVal(),
			Width:       r.byteVal(),
			Numerator:   r.byteVal(),
			Denominator: r.byteVal(),
			VAlign:      r.byteVal(),
			HAlign:      r.byteVal(),
		}
	}
	return extra
}

// putGridState writes a grid and returns the buffer offset after its visible screen rows.
func putGridState(w *stateWriter, g *grid.Grid) int {
	w.putUvarint(uint64(g.Columns()))
	w.putUvarint(uint64(g.ScreenLines()))
	w.putUvarint(uint64(g.MaxScrollLimit()))
	cursor := g.CursorPos()
	w.putVarint(int64(cursor.Row))
	w.putUvarint(uint64(cursor.Col))
	w.putBool(g.CursorShouldWrap())
	savedPos, savedWrap, savedOrigin, savedStyle := g.SavedCursorState()
	w.putVarint(int64(savedPos.Row))
	w.putUvarint(uint64(savedPos.Col))
	w.putBool(savedWrap)
	w.putBool(savedOrigin)
	putStyleState(w, savedStyle)
	putStyleState(w, g.PenStyle())

	styleCount := g.StyleTableLen()
	w.putUvarint(uint64(styleCount))
	for id := 1; id <= styleCount; id++ {
		putStyleState(w, g.StyleContent(uint32(id)))
	}
	extrasCount := g.ExtrasTableLen()
	w.putUvarint(uint64(extrasCount))
	for id := 1; id <= extrasCount; id++ {
		extra := g.ExtrasContent(uint32(id))
		if extra == nil || extra.IsEmpty() {
			w.putByte(0)
			continue
		}
		w.putByte(1)
		putExtrasState(w, *extra)
	}

	total := g.ScreenLines() + g.HistorySize()
	visible := g.ScreenLines()
	w.putUvarint(uint64(total))
	putGridRows(w, g, g.BottommostLine(), visible, nil)
	screenEnd := len(w.buf)
	putHistoryPages(w, g, g.BottommostLine()-grid.Line(visible), total-visible)
	return screenEnd
}

// putHistoryPages writes the scrollback as page blocks; page 0 is raw, 1 is flate, and each page
// starts fresh so it decodes without its neighbours.
func putHistoryPages(w *stateWriter, g *grid.Grid, from grid.Line, remaining int) {
	var zw *flate.Writer
	if stateHistoryCompress {
		zw, _ = flate.NewWriter(io.Discard, flate.BestSpeed)
		defer func() {
			if zw != nil {
				_ = zw.Close()
			}
		}()
	}
	var page stateWriter
	var compBuf bytes.Buffer
	for remaining > 0 {
		n := min(remaining, stateHistoryPageRows)
		page.buf = page.buf[:0]
		putGridRows(&page, g, from, n, nil)
		comp, ok := compressHistoryPage(zw, page.buf, &compBuf)
		if ok {
			w.putByte(1)
			w.putUvarint(uint64(n))
			w.putUvarint(uint64(len(page.buf)))
			w.putUvarint(uint64(len(comp)))
			w.buf = append(w.buf, comp...)
		} else {
			w.putByte(0)
			w.putUvarint(uint64(n))
			w.buf = append(w.buf, page.buf...)
		}
		from -= grid.Line(n)
		remaining -= n
	}
}

// compressHistoryPage returns a flate body only when it beats the row encoding; zw is reused
// across pages because a fresh flate.Writer per 64-row page dominates the encode cost.
func compressHistoryPage(zw *flate.Writer, raw []byte, buf *bytes.Buffer) ([]byte, bool) {
	if zw == nil || len(raw) < stateCompressMinRaw || len(raw) > stateMaxPageBytes {
		return nil, false
	}
	buf.Reset()
	zw.Reset(buf)
	if _, err := zw.Write(raw); err != nil {
		return nil, false
	}
	if err := zw.Close(); err != nil {
		return nil, false
	}
	if buf.Len()+16 >= len(raw) {
		return nil, false
	}
	return buf.Bytes(), true
}

// putGridRows writes count rows descending from line, carrying the repeat-row reference.
func putGridRows(w *stateWriter, g *grid.Grid, from grid.Line, count int, prev *grid.Row) *grid.Row {
	for i := range count {
		row := g.Row(from - grid.Line(i))
		if prev != nil && rowsEqual(prev, row) {
			w.putByte(2) // identical to the previously written row
			continue
		}
		occ := row.Occ()
		runs := rowRunCount(row, occ)
		if runs*2 >= occ {
			w.putByte(0) // raw cells win: RLE metadata would cost more
			w.putByte(byte(row.SemanticPrompt))
			w.putUvarint(uint64(occ))
			for col := range occ {
				w.putUvarint(uint64(row.At(grid.Column(col))))
			}
			prev = row
			continue
		}
		w.putByte(1)
		w.putByte(byte(row.SemanticPrompt))
		w.putUvarint(uint64(occ))
		w.putUvarint(uint64(runs))
		for col := 0; col < occ; {
			cell := row.At(grid.Column(col))
			n := 1
			for col+n < occ && row.At(grid.Column(col+n)) == cell {
				n++
			}
			w.putUvarint(uint64(n))
			w.putUvarint(uint64(cell))
			col += n
		}
		prev = row
	}
	return prev
}

// rowsEqual reports whether two rows serialize identically (repeat-row tag).
func rowsEqual(a, b *grid.Row) bool {
	if a.SemanticPrompt != b.SemanticPrompt || a.Occ() != b.Occ() || a.TailZero() != b.TailZero() || a.Blank() != b.Blank() {
		return false
	}
	occ := a.Occ()
	for col := range occ {
		if a.At(grid.Column(col)) != b.At(grid.Column(col)) {
			return false
		}
	}
	return true
}

// rowRunCount counts maximal equal-cell runs up to occ.
func rowRunCount(row *grid.Row, occ int) int {
	runs := 0
	for col := 0; col < occ; {
		cell := row.At(grid.Column(col))
		col++
		for col < occ && row.At(grid.Column(col)) == cell {
			col++
		}
		runs++
	}
	return runs
}

// skipGridRows consumes encoded rows without materializing them.
func skipGridRows(r *stateReader, count int) {
	for range count {
		if r.err {
			return
		}
		switch tag := r.byteVal(); tag {
		case 2:
		case 0:
			_ = r.byteVal() // prompt
			occ := int(r.uvarint())
			if occ < 0 || occ > stateMaxRows {
				r.fail()
				return
			}
			for range occ {
				_ = r.uvarint()
			}
		case 1:
			_ = r.byteVal() // prompt
			occ := int(r.uvarint())
			runs := int(r.uvarint())
			if occ < 0 || runs < 0 || runs > occ {
				r.fail()
				return
			}
			for range runs {
				_ = r.uvarint()
				_ = r.uvarint()
			}
		default:
			r.fail()
			return
		}
	}
}

func getGridState(r *stateReader, screenOnly, prefix bool) (*grid.Grid, error) {
	columns := int(r.uvarint())
	visible := int(r.uvarint())
	maxScroll := int(r.uvarint())
	if columns < 1 || columns > 65535 || visible < 1 || visible > 65535 || maxScroll < 0 {
		return nil, r.bad()
	}
	cursorRow := grid.Line(r.varint())
	cursorCol := int(r.uvarint())
	cursorWrap := r.boolVal()
	savedRow := grid.Line(r.varint())
	savedCol := int(r.uvarint())
	savedWrap := r.boolVal()
	savedOrigin := r.boolVal()
	savedStyle := getStyleState(r)
	pen := getStyleState(r)

	styleCount := int(r.uvarint())
	if styleCount < 0 || styleCount > stateMaxTable {
		return nil, r.bad()
	}
	styles := make([]grid.Style, styleCount+1)
	for id := 1; id <= styleCount; id++ {
		styles[id] = getStyleState(r)
	}
	extrasCount := int(r.uvarint())
	if extrasCount < 0 || extrasCount > stateMaxTable {
		return nil, r.bad()
	}
	extras := make([]grid.CellExtra, extrasCount+1)
	for id := 1; id <= extrasCount; id++ {
		if r.byteVal() == 0 {
			continue
		}
		extras[id] = getExtrasState(r)
	}
	total := int(r.uvarint())
	if total < visible || total > stateMaxRows {
		return nil, r.bad()
	}
	if r.err {
		return nil, r.bad()
	}

	g := grid.New(visible, columns, maxScroll)
	g.LoadStyleTable(styles)
	g.LoadExtrasTable(extras)
	count := total
	if screenOnly || prefix {
		count = visible
	}
	rows := make([]grid.Row, count)
	var coldPages []grid.ColdPage
	var prev *grid.Row
	for line := range visible {
		row, err := readGridRow(r, columns, styles, extras, prev)
		if err != nil {
			return nil, err
		}
		rows[line] = row
		prev = &rows[line]
	}
	if screenOnly || prefix {
		if screenOnly && !prefix && visible < total {
			skipHistoryPages(r, total-visible)
		}
	} else {
		cold, err := readHistoryPages(r, columns, styles, extras, visible, total)
		if err != nil {
			return nil, err
		}
		coldPages = cold
	}
	if r.err {
		return nil, r.bad()
	}
	g.Raw().ReplaceInner(rows)
	if len(coldPages) != 0 {
		g.Raw().SetColdPages(coldPages)
	}
	if cursorRow < 0 || int(cursorRow) >= visible || cursorCol < 0 || cursorCol >= columns {
		return nil, r.bad()
	}
	if savedCol < 0 || savedCol >= columns {
		return nil, r.bad()
	}
	g.SetCursorPos(grid.NewPos(cursorRow, grid.Column(cursorCol)))
	g.SetCursorShouldWrap(cursorWrap)
	g.RestoreSavedCursor(grid.NewPos(savedRow, grid.Column(savedCol)), savedWrap, savedOrigin, savedStyle)
	g.SetPenStyle(pen)
	g.SyncPenStyle()
	return g, nil
}

// readGridRow decodes one row tag and body; tag 2 repeats prev.
func readGridRow(r *stateReader, columns int, styles []grid.Style, extras []grid.CellExtra, prev *grid.Row) (grid.Row, error) {
	tag := r.byteVal()
	if tag == 2 {
		if prev == nil || len(prev.Inner) != columns {
			return grid.Row{}, r.bad()
		}
		row := grid.NewRow(columns)
		row.CopyFrom(prev)
		return row, nil
	}
	if tag > 1 {
		return grid.Row{}, r.bad()
	}
	prompt := grid.SemanticPrompt(r.byteVal())
	occ := int(r.uvarint())
	if occ < 0 || occ > columns {
		return grid.Row{}, r.bad()
	}
	row := grid.NewRow(columns)
	row.SemanticPrompt = prompt
	switch tag {
	case 0:
		for col := range occ {
			cell := grid.Cell(r.uvarint())
			if !cell.IsBGOnly() && (int(cell.StyleID()) >= len(styles) || int(cell.ExtrasID()) >= len(extras)) {
				return grid.Row{}, r.bad()
			}
			row.Put(grid.Column(col), cell)
		}
	case 1:
		runCount := int(r.uvarint())
		if runCount < 0 || runCount > occ {
			return grid.Row{}, r.bad()
		}
		col := 0
		for range runCount {
			n := int(r.uvarint())
			cell := grid.Cell(r.uvarint())
			if n < 1 || n > occ-col {
				return grid.Row{}, r.bad()
			}
			if !cell.IsBGOnly() && (int(cell.StyleID()) >= len(styles) || int(cell.ExtrasID()) >= len(extras)) {
				return grid.Row{}, r.bad()
			}
			for range n {
				row.Put(grid.Column(col), cell)
				col++
			}
		}
		if col != occ {
			return grid.Row{}, r.bad()
		}
	}
	return row, nil
}

// readHistoryPages records page blocks for lazy row materialization; rows[filled:total] stay zero.
func readHistoryPages(r *stateReader, columns int, styles []grid.Style, extras []grid.CellExtra, filled, total int) ([]grid.ColdPage, error) {
	pages := make([]grid.ColdPage, 0, (total-filled+stateHistoryPageRows-1)/stateHistoryPageRows)
	for filled < total {
		tag := r.byteVal()
		n := int(r.uvarint())
		if n < 1 || n > total-filled {
			return nil, r.bad()
		}
		switch tag {
		case 0:
			start := r.off
			skipGridRows(r, n)
			if r.err {
				return nil, r.bad()
			}
			body := append([]byte(nil), r.buf[start:r.off]...)
			pages = append(pages, coldPage(filled, n, columns, styles, extras, body, 0))
		case 1:
			rawLen := int(r.uvarint())
			compLen := int(r.uvarint())
			if rawLen < 0 || rawLen > stateMaxPageBytes || compLen < 0 || compLen > stateMaxPageBytes {
				return nil, r.bad()
			}
			body := append([]byte(nil), r.raw(compLen)...)
			if r.err {
				return nil, r.bad()
			}
			pages = append(pages, coldPage(filled, n, columns, styles, extras, body, rawLen))
		default:
			return nil, r.bad()
		}
		filled += n
	}
	return pages, nil
}

// coldPage builds one independently decoded page; rawLen 0 marks an uncompressed body.
func coldPage(start, count, columns int, styles []grid.Style, extras []grid.CellExtra, body []byte, rawLen int) grid.ColdPage {
	return grid.ColdPage{
		Start: start,
		Count: count,
		Decode: func() []grid.Row {
			raw := body
			if rawLen != 0 {
				var zr io.ReadCloser
				var ok bool
				raw, ok = inflatePage(&zr, body, rawLen)
				if zr != nil {
					defer func() { _ = zr.Close() }()
				}
				if !ok {
					return nil
				}
			}
			return decodePageRows(raw, count, columns, styles, extras)
		},
	}
}

// decodePageRows decodes count rows in page order (newest first).
func decodePageRows(raw []byte, count, columns int, styles []grid.Style, extras []grid.CellExtra) []grid.Row {
	page := &stateReader{buf: raw}
	rows := make([]grid.Row, count)
	var last *grid.Row
	for i := range count {
		row, err := readGridRow(page, columns, styles, extras, last)
		if err != nil {
			return nil
		}
		rows[i] = row
		last = &rows[i]
	}
	if page.err || page.off != len(raw) {
		return nil
	}
	return rows
}

// skipHistoryPages consumes page blocks without materializing the rows.
func skipHistoryPages(r *stateReader, remaining int) {
	for remaining > 0 {
		tag := r.byteVal()
		n := int(r.uvarint())
		if n < 1 || n > remaining {
			r.fail()
			return
		}
		switch tag {
		case 0:
			skipGridRows(r, n)
		case 1:
			_ = r.uvarint() // raw length
			compLen := int(r.uvarint())
			if compLen < 0 || compLen > stateMaxPageBytes {
				r.fail()
				return
			}
			_ = r.raw(compLen)
		default:
			r.fail()
			return
		}
		remaining -= n
	}
}

// inflatePage returns exactly rawLen bytes or false; zr is reused across pages.
func inflatePage(zr *io.ReadCloser, comp []byte, rawLen int) ([]byte, bool) {
	if *zr == nil {
		*zr = flate.NewReader(bytes.NewReader(nil))
	}
	resetter, ok := (*zr).(flate.Resetter)
	if !ok {
		return nil, false
	}
	if err := resetter.Reset(bytes.NewReader(comp), nil); err != nil {
		return nil, false
	}
	raw, err := io.ReadAll(io.LimitReader(*zr, int64(rawLen)+1))
	if err != nil || len(raw) != rawLen {
		return nil, false
	}
	return raw, true
}

// stateMaxGraphicBytes caps the decoded graphics pool for one snapshot; variable so tests can shrink it.
var stateMaxGraphicBytes = 256 << 20

// putGraphicData writes one image payload; display dimensions are derived after restore.
func putGraphicData(w *stateWriter, gd graphics.GraphicData) {
	w.putUvarint(uint64(gd.ID))
	w.putUvarint(uint64(gd.Width))
	w.putUvarint(uint64(gd.Height))
	w.putByte(byte(gd.ColorType))
	w.putBytes(gd.Pixels)
	w.putBool(gd.IsOpaque)
	if gd.Resize == nil {
		w.putByte(0)
		return
	}
	w.putByte(1)
	w.putByte(byte(gd.Resize.Width.Kind))
	w.putUvarint(uint64(gd.Resize.Width.N))
	w.putByte(byte(gd.Resize.Height.Kind))
	w.putUvarint(uint64(gd.Resize.Height.N))
	w.putBool(gd.Resize.PreserveAspectRatio)
}

func getGraphicData(r *stateReader, budget *int) (graphics.GraphicData, error) {
	var gd graphics.GraphicData
	gd.ID = graphics.NewGraphicID(r.uvarint())
	gd.Width = int(r.uvarint())
	gd.Height = int(r.uvarint())
	gd.ColorType = graphics.ColorType(r.byteVal())
	if gd.Width < 0 || gd.Height < 0 ||
		gd.Width > graphics.MAX_GRAPHIC_DIMENSIONS[0] || gd.Height > graphics.MAX_GRAPHIC_DIMENSIONS[1] ||
		(gd.ColorType != graphics.ColorTypeRGB && gd.ColorType != graphics.ColorTypeRGBA) {
		return gd, r.bad()
	}
	n := gd.Width * gd.Height * gd.ColorType.BytesPerPixel()
	if n > *budget {
		return gd, r.bad()
	}
	gd.Pixels = append([]byte(nil), r.bytes(n)...)
	if r.err || len(gd.Pixels) != n {
		return gd, r.bad()
	}
	*budget -= n
	gd.IsOpaque = r.boolVal()
	if r.byteVal() != 0 {
		widthKind := graphics.ResizeKind(r.byteVal())
		widthN := uint32(r.uvarint())
		heightKind := graphics.ResizeKind(r.byteVal())
		heightN := uint32(r.uvarint())
		if widthKind < graphics.ResizeAuto || widthKind > graphics.ResizeWindowPercent ||
			heightKind < graphics.ResizeAuto || heightKind > graphics.ResizeWindowPercent {
			return gd, r.bad()
		}
		gd.Resize = &graphics.ResizeCommand{
			Width:               graphics.ResizeParameter{Kind: widthKind, N: widthN},
			Height:              graphics.ResizeParameter{Kind: heightKind, N: heightN},
			PreserveAspectRatio: r.boolVal(),
		}
	}
	if r.err {
		return gd, r.bad()
	}
	return gd, nil
}

// putGraphicsScreen writes one screen's placements, kitty store, numbers, virtual placements, and animations.
func putGraphicsScreen(w *stateWriter, g *graphicsScreen) {
	w.putUvarint(uint64(len(g.graphics)))
	for _, p := range g.graphics {
		w.putVarint(int64(p.AnchorCol))
		w.putVarint(int64(p.AnchorRow))
		w.putUvarint(p.ID.Get())
		w.putByte(p.MoveAfter)
		w.putUvarint(uint64(p.CellXOffset))
		w.putUvarint(uint64(p.CellYOffset))
		w.putVarint(int64(p.ZIndex))
		w.putByte(byte(p.Layer))
		putGraphicData(w, p.Data)
	}

	ids := make([]uint32, 0, len(g.kittyImages))
	for id := range g.kittyImages {
		ids = append(ids, id)
	}
	slices.Sort(ids)
	w.putUvarint(uint64(len(ids)))
	for _, id := range ids {
		w.putUvarint(uint64(id))
		putGraphicData(w, g.kittyImages[id])
	}

	numbers := make([]uint32, 0, len(g.kittyImageNumbers))
	for number := range g.kittyImageNumbers {
		numbers = append(numbers, number)
	}
	slices.Sort(numbers)
	w.putUvarint(uint64(len(numbers)))
	for _, number := range numbers {
		w.putUvarint(uint64(number))
		w.putUvarint(uint64(g.kittyImageNumbers[number]))
	}

	keys := make([]kittyVPKey, 0, len(g.kittyVirtualPlacements))
	for key := range g.kittyVirtualPlacements {
		keys = append(keys, key)
	}
	sort.Slice(keys, func(i, j int) bool {
		if keys[i].imageID != keys[j].imageID {
			return keys[i].imageID < keys[j].imageID
		}
		return keys[i].placementID < keys[j].placementID
	})
	w.putUvarint(uint64(len(keys)))
	for _, key := range keys {
		p := g.kittyVirtualPlacements[key]
		w.putUvarint(uint64(p.imageID))
		w.putUvarint(uint64(p.placementID))
		w.putUvarint(uint64(p.columns))
		w.putUvarint(uint64(p.rows))
		w.putUvarint(uint64(p.sourceX))
		w.putUvarint(uint64(p.sourceY))
		w.putUvarint(uint64(p.sourceWidth))
		w.putUvarint(uint64(p.sourceHeight))
		w.putUvarint(uint64(p.cellXOffset))
		w.putUvarint(uint64(p.cellYOffset))
		w.putVarint(int64(p.zIndex))
	}

	anims := make([]uint32, 0, len(g.kittyAnimations))
	for id := range g.kittyAnimations {
		anims = append(anims, id)
	}
	slices.Sort(anims)
	w.putUvarint(uint64(len(anims)))
	for _, id := range anims {
		anim := g.kittyAnimations[id]
		w.putUvarint(uint64(id))
		w.putUvarint(uint64(anim.rootGapMS))
		w.putBytes(anim.rootPixels)
		w.putUvarint(uint64(len(anim.frames)))
		for _, frame := range anim.frames {
			w.putUvarint(uint64(frame.gapMS))
			w.putBytes(frame.data)
		}
		w.putUvarint(uint64(anim.currentIdx))
	}
}

// getGraphicsScreen reads one screen's graphics state; playback restarts paused at the saved frame.
func getGraphicsScreen(r *stateReader, budget *int) (graphicsScreen, error) {
	var g graphicsScreen
	count := int(r.uvarint())
	if count < 0 || count > stateMaxTable {
		return g, r.bad()
	}
	for range count {
		p := graphics.PlacedImage{}
		p.AnchorCol = int(r.varint())
		p.AnchorRow = int(r.varint())
		p.ID = graphics.NewGraphicID(r.uvarint())
		p.MoveAfter = r.byteVal()
		p.CellXOffset = uint32(r.uvarint())
		p.CellYOffset = uint32(r.uvarint())
		p.ZIndex = int32(r.varint())
		p.Layer = graphics.ImageLayer(r.byteVal())
		gd, err := getGraphicData(r, budget)
		if err != nil {
			return g, err
		}
		p.Data = gd
		g.graphics = append(g.graphics, p)
	}

	count = int(r.uvarint())
	if count < 0 || count > stateMaxTable {
		return g, r.bad()
	}
	if count > 0 {
		g.kittyImages = make(map[uint32]graphics.GraphicData, count)
	}
	for range count {
		id := uint32(r.uvarint())
		gd, err := getGraphicData(r, budget)
		if err != nil {
			return g, err
		}
		g.kittyImages[id] = gd
	}

	count = int(r.uvarint())
	if count < 0 || count > stateMaxTable {
		return g, r.bad()
	}
	if count > 0 {
		g.kittyImageNumbers = make(map[uint32]uint32, count)
	}
	for range count {
		number := uint32(r.uvarint())
		g.kittyImageNumbers[number] = uint32(r.uvarint())
	}

	count = int(r.uvarint())
	if count < 0 || count > stateMaxTable {
		return g, r.bad()
	}
	if count > 0 {
		g.kittyVirtualPlacements = make(map[kittyVPKey]kittyVirtualPlacement, count)
	}
	for range count {
		p := kittyVirtualPlacement{
			imageID:      uint32(r.uvarint()),
			placementID:  uint32(r.uvarint()),
			columns:      uint32(r.uvarint()),
			rows:         uint32(r.uvarint()),
			sourceX:      uint32(r.uvarint()),
			sourceY:      uint32(r.uvarint()),
			sourceWidth:  uint32(r.uvarint()),
			sourceHeight: uint32(r.uvarint()),
			cellXOffset:  uint32(r.uvarint()),
			cellYOffset:  uint32(r.uvarint()),
			zIndex:       int32(r.varint()),
		}
		g.kittyVirtualPlacements[kittyVPKey{imageID: p.imageID, placementID: p.placementID}] = p
	}

	count = int(r.uvarint())
	if count < 0 || count > stateMaxTable {
		return g, r.bad()
	}
	if count > 0 {
		g.kittyAnimations = make(map[uint32]*kittyAnimation, count)
	}
	for range count {
		id := uint32(r.uvarint())
		anim := &kittyAnimation{rootGapMS: uint32(r.uvarint())}
		root := append([]byte(nil), r.bytes(*budget)...)
		if r.err {
			return g, r.bad()
		}
		*budget -= len(root)
		if *budget < 0 {
			return g, r.bad()
		}
		anim.rootPixels = root
		frameCount := int(r.uvarint())
		if frameCount < 0 || frameCount > stateMaxRows {
			return g, r.bad()
		}
		anim.frames = make([]kittyAnimFrame, 0, frameCount)
		for range frameCount {
			frame := kittyAnimFrame{gapMS: uint32(r.uvarint())}
			frame.data = append([]byte(nil), r.bytes(*budget)...)
			if r.err {
				return g, r.bad()
			}
			*budget -= len(frame.data)
			if *budget < 0 {
				return g, r.bad()
			}
			anim.frames = append(anim.frames, frame)
		}
		idx := uint32(r.uvarint())
		if idx > uint32(len(anim.frames)) {
			idx = 0
		}
		anim.currentIdx = idx
		g.kittyAnimations[id] = anim
	}
	if r.err {
		return g, r.bad()
	}
	return g, nil
}
