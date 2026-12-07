package settings

// metrics.go holds the window's geometry and the shared control widths.

// The settings window's geometry: the nav column and the sheet.
const (
	WinW    = 680
	WinH    = 680
	NavW    = 132
	NavRowH = 40
)

// ControlW is the settings rows' control column.
const ControlW float32 = 280

// ContentW caps the cards column: the shipped window is narrower than
// this, so nothing moves there; a wider window centres the sheet
// instead of pulling labels and controls to opposite edges.
const ContentW float32 = 560

// SelectRows caps the scrolling popup at eight rows.
const SelectRows = 8
