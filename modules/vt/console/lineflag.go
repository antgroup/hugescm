package console

import "github.com/antgroup/hugescm/modules/vt/grid"

// LineFlag is the row metadata bitset shared with grid storage.
type LineFlag = grid.LineFlag

// Console row flag bits (Windows Terminal values).
const (
	LineWrappable          = grid.LineWrappable
	LineWrapped            = grid.LineWrapped
	LineMarked             = grid.LineMarked
	LineOutputStart        = grid.LineOutputStart
	LineDoubleWidth        = grid.LineDoubleWidth
	LineDoubleHeightTop    = grid.LineDoubleHeightTop
	LineDoubleHeightBottom = grid.LineDoubleHeightBottom
	LineCommandEnd         = grid.LineCommandEnd
	LinePromptEnd          = grid.LinePromptEnd
	LineUserMark           = grid.LineUserMark
	LineWrap               = grid.LineWrap
)
