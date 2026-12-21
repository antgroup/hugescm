package settings

// metrics.go holds the window's geometry and the shared control widths.

// The settings window's geometry, aligned with kosca's settings sheet:
// a wide sidebar beside one island surface, a page heading inside it,
// and roomy 44px rows.
const (
	WinW = 763
	WinH = 471

	// MinWinW/MinWinH are the resize floor the window options carry.
	MinWinW = 560
	MinWinH = 420

	NavW    = 250
	NavRowH = 44
	NavPad  = 8
	NavGap  = 6

	// PageHeadH is the island's fixed heading band: 24 top + 32 title
	// + 16 bottom.
	PageHeadH    float32 = 72
	PageTitlePx  float32 = 20
	IslandGap    float32 = 12
	IslandRadius float32 = 12
	CardTitleH   float32 = 28
	CardPad      float32 = 16
	CardGap      float32 = 20
	RowH         float32 = 44
	FieldH       float32 = 32
	ContentW     float32 = 0
)

// ControlW is the settings rows' control column: the select cap from
// the kosca form language.
const ControlW float32 = 240

// SelectRows caps the scrolling popup at eight rows.
const SelectRows = 8
