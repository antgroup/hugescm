package grid

// Cell packs payload|wide|markers|tag|style|extras into 8 bytes; zero is a valid blank cell.
type Cell uint64

const (
	charShift   = 0
	charMask    = (1<<21 - 1) << charShift
	wideShift   = 21
	wideMask    = 0b11 << wideShift
	markShift   = 23
	markMask    = 0x7F << markShift // 7 bits: 7 markers
	tagShift    = 30
	tagMask     = 0b11 << tagShift
	styleShift  = 32
	styleMask   = 0xFFFF << styleShift
	extrasShift = 48
	extrasMask  = 0xFFFF << extrasShift
)

// contentTag discriminates the cell payload.
type contentTag uint64

const (
	tagCodepoint contentTag = iota // text cell: char + style + extras
	tagBgIndexed                   // bg-only: ColorIndexed value in bits 32..39
	tagBgRgb                       // bg-only: R,G,B in bits 32..55
	tagBgNamed                     // bg-only: NamedColor in bits 32..40; tag 3 stays distinguishable from BgIndexed (format re-emits the original form), named slots reach 268
)

// packedMarks rebases CellMark bits 11..17 into the packed field at bits 23..29.
func packedMarks(m CellMark) Cell {
	return Cell(uint64(m)>>11) & (markMask >> markShift) << markShift
}

// unpackMarks is packedMarks's inverse.
func unpackMarks(c Cell) CellMark {
	return CellMark(((c >> markShift) & (markMask >> markShift)) << 11)
}

// maxTableIDs is the 16-bit per-table id ceiling; a still-full table drops new content.
const maxTableIDs = 0xFFFF

// MakeCell builds a text cell (tag=Codepoint).
func MakeCell(char rune, style, extras uint32, marks CellMark, wide Wide) Cell {
	return ((Cell(uint64(uint32(char))&charMask) |
		Cell(uint64(wide))<<wideShift |
		packedMarks(marks)) |
		Cell(uint64(style))<<styleShift) |
		Cell(uint64(extras))<<extrasShift
}

// BackgroundCell builds a bg-only fill cell; a default color returns 0.
func BackgroundCell(color Color) Cell { return bgOnlyCell(color) }

// bgOnlyCell returns the zero cell for a default color (a bg-only cell with no color IS the zero cell).
func bgOnlyCell(color Color) Cell {
	switch color.Kind() {
	case ColorIndexed:
		return Cell(uint64(tagBgIndexed)<<tagShift | uint64(color.Index())<<styleShift)
	case ColorSpec:
		return Cell(uint64(tagBgRgb)<<tagShift |
			uint64(color.R())<<styleShift |
			uint64(color.G())<<(styleShift+8) |
			uint64(color.B())<<extrasShift)
	case ColorNamed:
		return Cell(uint64(tagBgNamed)<<tagShift | uint64(color.Named())<<styleShift)
	}
	return 0
}

// Char returns the cell's codepoint (0 for bg-only and never-written cells).
func (c Cell) Char() rune {
	return rune(c & charMask)
}

// StyleID returns the interned style id (0 = default), valid only for Codepoint cells.
func (c Cell) StyleID() uint32 {
	return uint32((c & styleMask) >> styleShift)
}

// ExtrasID returns the extras-table reference (0 = none).
func (c Cell) ExtrasID() uint32 {
	return uint32((c & extrasMask) >> extrasShift)
}

// Marks returns the cell-only marker bits (at their untyped-constant bit positions — see [CellMark]).
func (c Cell) Marks() CellMark { return unpackMarks(c) }

// Wide returns the wide-character placement state.
func (c Cell) Wide() Wide { return Wide((c & wideMask) >> wideShift) }

// ContentTag reports how the payload decodes (diagnostics/tests).
func (c Cell) ContentTag() contentTag { return contentTag((c & tagMask) >> tagShift) }

// IsBGOnly reports a bg-only fill (no codepoint payload; bg rides inline).
func (c Cell) IsBGOnly() bool {
	return c&tagMask != 0
}

// BGOnlyColor decodes a bg-only cell's color (invalid for Text cells).
func (c Cell) BGOnlyColor() Color {
	switch c.ContentTag() {
	case tagBgIndexed:
		return IndexedColor(uint8(c >> styleShift))
	case tagBgRgb:
		return RGBColor(uint8(c>>styleShift), uint8(c>>(styleShift+8)), uint8(c>>extrasShift))
	case tagBgNamed:
		return NamedColorOf(NamedColor(c >> styleShift))
	}
	return Color(0)
}

// WithChar returns the cell with the codepoint replaced, tag left intact.
func (c Cell) WithChar(ch rune) Cell {
	return (c &^ charMask) | Cell(uint64(uint32(ch))&charMask)
}

// WithoutChar clears the codepoint, leaving tag/wide/marks/style/extras intact.
func (c Cell) WithoutChar() Cell { return c &^ charMask }

// WithWide returns the cell with the wide state replaced.
func (c Cell) WithWide(w Wide) Cell {
	return (c &^ wideMask) | Cell(uint64(w)<<wideShift)
}

// WithStyleID returns the cell with the style id replaced (Text cells only).
func (c Cell) WithStyleID(id uint32) Cell {
	return (c &^ styleMask) | Cell(uint64(id)<<styleShift)
}

// WithExtrasID returns the cell with the extras id replaced (Text cells only).
func (c Cell) WithExtrasID(id uint32) Cell {
	return (c &^ extrasMask) | Cell(uint64(id)<<extrasShift)
}

// WithMarks returns the cell with the marker bits replaced.
func (c Cell) WithMarks(m CellMark) Cell {
	return (c &^ markMask) | packedMarks(m)
}

// AddMarks returns the cell with marker bits set.
func (c Cell) AddMarks(m CellMark) Cell { return c.WithMarks(c.Marks() | m) }

// CellMark is the cell-only inline bitset, distinct from [CellFlags] (SGR state); uint32 keeps the packed field's full 7 bits (unpacked 11..17) reachable.
type CellMark uint32

const (
	FlagWrapLine  = 1 << 11
	FlagHyperlink = 1 << 12
	FlagGrapheme  = 1 << 13
	// FlagProtected is the DECSCA/SPA guarded-area marker honored by the erase family.
	FlagProtected = 1 << 14
	// FlagTextBlockRow marks an OSC 66 block cell in the lead's own row; the lead (TextBlock extras) is the walk-left terminus.
	FlagTextBlockRow = 1 << 15
	// FlagTextBlockBelow marks an OSC 66 block cell in a continuation row; the block's first row lies above (walk up over these, then left over row cells).
	FlagTextBlockBelow = 1 << 16
	// FlagSemanticNonOutput marks an OSC 133 prompt/input cell (command-output boundaries skip it).
	FlagSemanticNonOutput = 1 << 17
)

// Has reports whether all the flagged bits are set.
func (f CellMark) Has(mask CellMark) bool { return f&mask == mask }

// MarkFlagsSnapshot is the [CellMark] subset snapshots mirror into [RenderCell.Flags]; text-block roles travel via [RenderCell.Block] instead.
const MarkFlagsSnapshot = FlagWrapLine | FlagHyperlink | FlagGrapheme | FlagProtected

// Wide is the wide-character placement state of a cell.
type Wide uint8

const (
	// WideNarrow is a normal single-cell character.
	WideNarrow Wide = iota
	// WideWide is the first cell of a double-wide character.
	WideWide
	// WideSpacer is the second cell of a double-wide character.
	WideSpacer
	// WideLeadingSpacer is a trailing spacer at end of a soft-wrapped line indicating a wide character continues on the next line.
	WideLeadingSpacer
)

// String renders Wide for diagnostics.
func (w Wide) String() string {
	switch w {
	case WideNarrow:
		return "Narrow"
	case WideWide:
		return "Wide"
	case WideSpacer:
		return "Spacer"
	case WideLeadingSpacer:
		return "LeadingSpacer"
	}
	return "?"
}

// CellFlags is the SGR bitset an interned [Style] carries; bits 11..14 reserved for [CellMark].
type CellFlags uint16

const (
	// SGR attributes preserved by Reset; bits 11..14 stay free for the cell markers.
	FlagBold            CellFlags = 1 << 0
	FlagItalic          CellFlags = 1 << 1
	FlagDim             CellFlags = 1 << 2
	FlagUnderline       CellFlags = 1 << 3
	FlagDoubleUnderline CellFlags = 1 << 4
	FlagUndercurl       CellFlags = 1 << 5
	FlagDottedUnderline CellFlags = 1 << 6
	FlagDashedUnderline CellFlags = 1 << 7
	FlagStrikeout       CellFlags = 1 << 8
	FlagInverse         CellFlags = 1 << 9
	FlagHide            CellFlags = 1 << 10
	// FlagBlink is SGR 5; carried for console legacy styles, not rendered by the terminal.
	FlagBlink CellFlags = 1 << 15
)

// sgrFlagsMask is the set of SGR flags Reset preserves; cell-only markers excluded.
const sgrFlagsMask CellFlags = FlagBold | FlagItalic | FlagDim | FlagUnderline |
	FlagDoubleUnderline | FlagUndercurl | FlagDottedUnderline |
	FlagDashedUnderline | FlagStrikeout | FlagInverse | FlagHide | FlagBlink

// allUnderlinesMask is the set of mutually-exclusive underline-kind bits.
const allUnderlinesMask CellFlags = FlagUnderline | FlagDoubleUnderline |
	FlagUndercurl | FlagDottedUnderline | FlagDashedUnderline

// Has reports whether all the flagged bits are set.
func (f CellFlags) Has(mask CellFlags) bool { return f&mask == mask }

// AllUnderlinesMask is the exported mask of every underline-kind bit.
func AllUnderlinesMask() CellFlags { return allUnderlinesMask }

// SgrFlagsMask is the exported mask of every SGR-attribute bit.
func SgrFlagsMask() CellFlags { return sgrFlagsMask }

// ColorKind selects the payload of a Color.
type ColorKind uint8

const (
	// ColorDefault is "no explicit color", resolved contextually; the zero value.
	ColorDefault ColorKind = iota
	ColorNamed
	ColorIndexed
	ColorSpec
)

// NamedColor is a named palette slot; the TermColors palette has COUNT=269.
type NamedColor uint16

const (
	// ANSI colors 0..7.
	NamedBlack NamedColor = iota
	NamedRed
	NamedGreen
	NamedYellow
	NamedBlue
	NamedMagenta
	NamedCyan
	NamedWhite
	// Bright ANSI colors 8..15 (Light*).
	NamedLightBlack
	NamedLightRed
	NamedLightGreen
	NamedLightYellow
	NamedLightBlue
	NamedLightMagenta
	NamedLightCyan
	NamedLightWhite
)

const (
	// Named cursor/theme colors start at 256 to leave the indexed cube/grayscale palette room at 16..255.
	NamedForeground      NamedColor = 256
	NamedBackground      NamedColor = 257
	NamedCursor          NamedColor = 258
	NamedDimBlack        NamedColor = 259
	NamedDimRed          NamedColor = 260
	NamedDimGreen        NamedColor = 261
	NamedDimYellow       NamedColor = 262
	NamedDimBlue         NamedColor = 263
	NamedDimMagenta      NamedColor = 264
	NamedDimCyan         NamedColor = 265
	NamedDimWhite        NamedColor = 266
	NamedLightForeground NamedColor = 267
	NamedDimForeground   NamedColor = 268
)

// ToLight returns the bright counterpart of a named color. Non-pairable colors pass through.
func (n NamedColor) ToLight() NamedColor {
	switch {
	case n <= NamedLightWhite:
		return n ^ 8
	case n == NamedForeground:
		return NamedLightForeground
	case n == NamedLightForeground, n == NamedDimForeground:
		return NamedForeground
	}
	return n
}

// ToDim returns the dim counterpart of a named color. Non-pairable colors pass through.
func (n NamedColor) ToDim() NamedColor {
	switch {
	case n <= NamedWhite:
		return n + NamedDimBlack
	case n <= NamedLightWhite:
		return n - 8
	case n == NamedForeground:
		return NamedDimForeground
	case n == NamedLightForeground, n == NamedDimForeground:
		return NamedForeground
	}
	return n
}

// Color packs a terminal color into a uint32: 2-bit kind in the low bits, payload above.
type Color uint32

const (
	colorKindMask    = Color(0x3)
	colorIndexShift  = 2
	colorSpecRShift  = 2
	colorSpecGShift  = 10
	colorSpecBShift  = 18
	colorPayloadMask = Color(1<<26 - 1)
)

// Kind returns the color's discriminant.
func (c Color) Kind() ColorKind { return ColorKind(c & colorKindMask) }

// Index returns the palette index of a ColorIndexed value.
func (c Color) Index() uint8 { return uint8(c >> colorIndexShift) }

// R returns the red channel of a ColorSpec value.
func (c Color) R() uint8 { return uint8(c >> colorSpecRShift) }

// G returns the green channel of a ColorSpec value.
func (c Color) G() uint8 { return uint8(c >> colorSpecGShift) }

// B returns the blue channel of a ColorSpec value.
func (c Color) B() uint8 { return uint8(c >> colorSpecBShift) }

// Named returns the slot of a ColorNamed value.
func (c Color) Named() NamedColor { return NamedColor(c >> colorIndexShift) }

// RGBColor builds a direct-color value.
func RGBColor(r, g, b uint8) Color {
	return Color(ColorSpec) | Color(r)<<colorSpecRShift | Color(g)<<colorSpecGShift | Color(b)<<colorSpecBShift
}

// IndexedColor builds a palette-indexed color.
func IndexedColor(index uint8) Color { return Color(ColorIndexed) | Color(index)<<colorIndexShift }

// NamedColorOf builds a named-slot color.
func NamedColorOf(named NamedColor) Color {
	return Color(ColorNamed) | Color(named)<<colorIndexShift
}

// IsDefault reports whether co is the context-default color.
func (co Color) IsDefault() bool { return co.Kind() == ColorDefault }

// RenderCell is the render-start snapshot; the contract with pkg/render/terminal.
type RenderCell struct {
	C              rune
	FG             Color
	BG             Color
	UnderlineColor Color
	Extra          *CellExtra
	// Block locates the OSC 66 text block owning this cell; Role none = outside any block.
	Block BlockRef
	Flags CellFlags
	Wide  Wide
}

// BlockRole is the OSC 66 text-block role a snapshot cell plays (RenderCell mirror of the block markers).
type BlockRole uint8

const (
	// BlockNone is a cell outside any text block.
	BlockNone BlockRole = iota
	// BlockLead is the anchor cell; its Extra carries the [TextBlock] params.
	BlockLead
	// BlockFollowerRow is a block cell in the lead's own row.
	BlockFollowerRow
	// BlockFollowerBelow is a block cell in a continuation row.
	BlockFollowerBelow
)

// BlockRef back-references the OSC 66 text block owning a snapshot cell.
type BlockRef struct {
	// Line/Col are the lead's viewport coordinates, self-referential on the lead; Line < 0 marks a follower whose lead left the snapshot (fail closed).
	Line int32
	Col  uint16
	Role BlockRole
}

// IsBlockLead reports the anchor cell of an OSC 66 text block; the params ride Extra.Block().
func (rc RenderCell) IsBlockLead() bool { return rc.Block.Role == BlockLead }

// IsBlockFollower reports a block cell that renders no glyph and no decoration of its own.
func (rc RenderCell) IsBlockFollower() bool {
	return rc.Block.Role == BlockFollowerRow || rc.Block.Role == BlockFollowerBelow
}

// HasHyperlink reports the hyperlink marker (RenderCell mirror of Cell's).
func (rc RenderCell) HasHyperlink() bool { return rc.Flags&FlagHyperlink != 0 }

// HasGrapheme reports the multi-codepoint grapheme-cluster marker (RenderCell mirror of Cell's).
func (rc RenderCell) HasGrapheme() bool { return rc.Flags&FlagGrapheme != 0 }

// IsWide reports whether the cell is the first cell of a double-wide char.
func (rc RenderCell) IsWide() bool { return rc.Wide == WideWide }

// IsSpacer reports whether the cell is the trailing second cell of a double-wide char.
func (rc RenderCell) IsSpacer() bool { return rc.Wide == WideSpacer }

// IsLeadingSpacer reports a trailing spacer continuing a wide char on the next line.
func (rc RenderCell) IsLeadingSpacer() bool { return rc.Wide == WideLeadingSpacer }

// IsEmpty reports a blank: any non-tab char, style, extras, wide state, or wrapline disqualifies.
func (c Cell) IsEmpty() bool {
	if ch := c.Char(); ch != 0 && ch != '\t' {
		return false
	}
	if c.IsBGOnly() {
		return false
	}
	return c.StyleID() == 0 &&
		c.ExtrasID() == 0 &&
		c.Wide() == WideNarrow &&
		c.Marks()&FlagWrapLine == 0
}

// IsFill reports a narrow, unmarked character-less fill cell that reflow trims and grow extends.
func (c Cell) IsFill() bool {
	if c.Marks() != 0 || c.Wide() != WideNarrow {
		return false
	}
	if c.IsBGOnly() {
		return true
	}
	return c.Char() == 0 && c.ExtrasID() == 0
}

// IsWide reports whether the cell is the first cell of a double-wide char.
func (c Cell) IsWide() bool { return c.Wide() == WideWide }

// IsSpacer reports whether the cell is the trailing second cell of a double-wide char.
func (c Cell) IsSpacer() bool { return c.Wide() == WideSpacer }

// IsLeadingSpacer reports a trailing spacer continuing a wide char on the next line.
func (c Cell) IsLeadingSpacer() bool { return c.Wide() == WideLeadingSpacer }

// NeedsWideCleanup reports whether overwriting needs wide-neighbour cleanup.
func (c Cell) NeedsWideCleanup() bool {
	return c.Wide() == WideWide || c.Wide() == WideSpacer
}

// WrapLine reports the soft-wrap continuation marker.
func (c Cell) WrapLine() bool { return c.Marks()&FlagWrapLine != 0 }

// SetWrapLine sets the soft-wrap continuation marker.
func (c *Cell) SetWrapLine(on bool) {
	if on {
		*c = c.AddMarks(FlagWrapLine)
	} else {
		*c = c.WithMarks(c.Marks() &^ FlagWrapLine)
	}
}

// HasHyperlink reports the hyperlink marker.
func (c Cell) HasHyperlink() bool { return c.Marks()&FlagHyperlink != 0 }

// HasGrapheme reports the multi-codepoint grapheme-cluster marker.
func (c Cell) HasGrapheme() bool { return c.Marks()&FlagGrapheme != 0 }

// HasProtected reports the DECSCA/SPA guarded-area marker (erases skip these).
func (c Cell) HasProtected() bool { return c.Marks()&FlagProtected != 0 }

// HasTextBlockRow reports an OSC 66 block cell in the lead's own row.
func (c Cell) HasTextBlockRow() bool { return c.Marks()&FlagTextBlockRow != 0 }

// HasTextBlockBelow reports an OSC 66 block cell in a continuation row.
func (c Cell) HasTextBlockBelow() bool { return c.Marks()&FlagTextBlockBelow != 0 }

// SemanticNonOutput reports an OSC 133 prompt/input cell.
func (c Cell) SemanticNonOutput() bool { return c.Marks()&FlagSemanticNonOutput != 0 }

// RebuildMarks is the mark subset preserved when a wide/blank cell is rebuilt in place.
func (c Cell) RebuildMarks() CellMark {
	return c.Marks() & (FlagWrapLine | FlagSemanticNonOutput)
}

// SetSemanticNonOutput sets or clears the OSC 133 non-output cell marker.
func (c *Cell) SetSemanticNonOutput(on bool) {
	if on {
		*c = c.AddMarks(FlagSemanticNonOutput)
	} else {
		*c = c.WithMarks(c.Marks() &^ FlagSemanticNonOutput)
	}
}

// HasExtra reports whether the cell carries extras (grapheme/hyperlink data).
func (c Cell) HasExtra() bool { return c.ExtrasID() != 0 }
