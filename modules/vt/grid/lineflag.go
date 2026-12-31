package grid

// LineFlag is ingress-specific row metadata; the bit values match Windows Terminal's line flags.
type LineFlag uint16

const (
	LineWrappable          LineFlag = 1 << 0
	LineWrapped            LineFlag = 1 << 1
	LineMarked             LineFlag = 1 << 2
	LineOutputStart        LineFlag = 1 << 3
	LineDoubleWidth        LineFlag = 1 << 4
	LineDoubleHeightTop    LineFlag = 1 << 5
	LineDoubleHeightBottom LineFlag = 1 << 6
	LineCommandEnd         LineFlag = 1 << 7
	LinePromptEnd          LineFlag = 1 << 8
	LineUserMark           LineFlag = 1 << 9
	LineWrap               LineFlag = 1 << 10
	// lineCommandStart rides RowBuf's lineFlags so RowBuf keeps its 48-byte layout.
	lineCommandStart LineFlag = 1 << 15
)
