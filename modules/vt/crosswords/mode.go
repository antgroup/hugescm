// Package crosswords: pure-Go terminal core driving a grid from VT bytes.
package crosswords

import (
	"github.com/antgroup/hugescm/modules/vt/grid"
	"github.com/antgroup/hugescm/modules/vt/parser"
)

// Mode is the terminal mode bitset; private modes map by bit position.
type Mode uint64

// Mode bits.
const (
	ModeNone                 Mode = 0
	ModeShowCursor           Mode = 1
	ModeAppCursor            Mode = 1 << 1
	ModeAppKeypad            Mode = 1 << 2
	ModeMouseReportClick     Mode = 1 << 3
	ModeBracketedPaste       Mode = 1 << 4
	ModeSgrMouse             Mode = 1 << 5
	ModeMouseMotion          Mode = 1 << 6
	ModeLineWrap             Mode = 1 << 7
	ModeLineFeedNewLine      Mode = 1 << 8
	ModeOrigin               Mode = 1 << 9
	ModeInsert               Mode = 1 << 10
	ModeFocusInOut           Mode = 1 << 11
	ModeAltScreen            Mode = 1 << 12
	ModeMouseDrag            Mode = 1 << 13
	ModeUtf8Mouse            Mode = 1 << 14
	ModeAlternateScroll      Mode = 1 << 15
	ModeVi                   Mode = 1 << 16
	ModeUrgencyHints         Mode = 1 << 17
	ModeDisambiguateEscCodes Mode = 1 << 18
	ModeReportEventTypes     Mode = 1 << 19
	ModeReportAlternateKeys  Mode = 1 << 20
	ModeReportAllKeysAsEsc   Mode = 1 << 21
	ModeReportAssociatedText Mode = 1 << 22
	ModeMouseReportX10       Mode = 1 << 23
	ModeGraphemeCluster      Mode = 1 << 24
	// ModeUrxvtMouse: urxvt-1015 (decimal coords, no +32); serow extension.
	ModeUrxvtMouse Mode = 1 << 25
	// ModeReportColorScheme is kitty mode 2031 (?997;n on host scheme flip).
	ModeReportColorScheme Mode = 1 << 26
	// ModeInBandSizeReports is kitty's mode 2048 in-band resize reports.
	ModeInBandSizeReports Mode = 1 << 27

	// ModeReverseWrap / ModeReverseWrapExtended (?45/?1045): reverse-wrap.
	ModeReverseWrap         Mode = 1 << 28
	ModeReverseWrapExtended Mode = 1 << 29
	// ModeLeftRightMargin is DECLRMM (DECSET 69): arms DECSLRM column margins.
	ModeLeftRightMargin Mode = 1 << 30
	// ModeSixelDisplay is DECSDM (?80): rasters anchor at screen top-left.
	ModeSixelDisplay Mode = 1 << 31
	// ModeSixelCursorRight (?8452): cursor lands beside raster right edge.
	ModeSixelCursorRight Mode = 1 << 32
	// ModeColumn132 tracks the DECCOLM (?3) selection for DECRQM (the side effects run either way).
	ModeColumn132 Mode = 1 << 33
	// ModeSmoothScroll (?4, DECSCLM) / ModeReverseVideo (?5, DECSCNM) and the reportable xterm toggles below hold state only — the model has no smooth scroll, screen reverse video, printer, Hebrew/NRC charsets or keypad alt encode, so DECRQM reports what was last set. ModeKAM/ModeSRM likewise; ?68 (DECKBUM) stays untracked — xterm doesn't support it and esctest pins that.
	ModeSmoothScroll    Mode = 1 << 34
	ModeReverseVideo    Mode = 1 << 35
	ModePrintFormFeed   Mode = 1 << 36
	ModePrintExtent     Mode = 1 << 37
	ModeHebrewEchoMode  Mode = 1 << 38
	ModeNationalCharset Mode = 1 << 39
	ModeNumericKeypad   Mode = 1 << 40
	ModeBackarrowKey    Mode = 1 << 41
	ModeKAM             Mode = 1 << 42
	ModeSRM             Mode = 1 << 43
	// ModeNCSM is DECNCSM (?95): suppress the screen clear on a DECCOLM switch (honored at conformance level 5 / unset).
	ModeNCSM Mode = 1 << 44
	// ModeWin32Input is win32-input-mode (?9001): the console host asks for full Win32 key events.
	ModeWin32Input Mode = 1 << 45
	// ModePasteEvents is kitty mode 5522 (?5522): pastes arrive as OSC 5522 paste events.
	ModePasteEvents Mode = 1 << 46
	// ModeEnableMode3 is DECSET 40 (?40): enables DECCOLM (?3) side effects and resize requests.
	ModeEnableMode3 Mode = 1 << 47
	// ModeSixelPrivPalette is xterm ?1070: sixel rasters use a private palette and leave the shared one alone.
	ModeSixelPrivPalette Mode = 1 << 48
)

// ModeMouse is the union of the mouse-reporting bits.
const ModeMouse Mode = ModeMouseReportClick | ModeMouseMotion | ModeMouseDrag | ModeMouseReportX10

// ModeDefault is the default mode set; grapheme clustering is on.
const ModeDefault Mode = ModeShowCursor | ModeLineWrap | ModeAlternateScroll |
	ModeUrgencyHints | ModeGraphemeCluster

// Has reports whether all the masked mode bits are set.
func (m Mode) Has(mask Mode) bool { return m&mask == mask }

// Set sets the masked bits; returns the new value for chaining.
func (m Mode) Set(mask Mode, on bool) Mode {
	if on {
		m |= mask
	} else {
		m &^= mask
	}
	return m
}

// NamedMode is an ANSI (non-private) mode.
type NamedMode uint16

const (
	NamedModeKAM             NamedMode = 2
	NamedModeInsert          NamedMode = 4
	NamedModeSRM             NamedMode = 12
	NamedModeLineFeedNewLine NamedMode = 20
)

// NamedPrivateMode is a DEC private mode (CSI ? … h/l).
type NamedPrivateMode uint16

const (
	PrivateCursorKeys            NamedPrivateMode = 1
	PrivateColumnMode            NamedPrivateMode = 3
	PrivateEnableMode3           NamedPrivateMode = 40
	PrivateOrigin                NamedPrivateMode = 6
	PrivateLineWrap              NamedPrivateMode = 7
	PrivateReportX10MouseClicks  NamedPrivateMode = 9
	PrivateBlinkingCursor        NamedPrivateMode = 12
	PrivateShowCursor            NamedPrivateMode = 25
	PrivateReportMouseClicks     NamedPrivateMode = 1000
	PrivateReportCellMouseMotion NamedPrivateMode = 1002
	PrivateReportAllMouseMotion  NamedPrivateMode = 1003
	PrivateReportFocusInOut      NamedPrivateMode = 1004
	PrivateUtf8Mouse             NamedPrivateMode = 1005
	PrivateSgrMouse              NamedPrivateMode = 1006
	PrivateAlternateScroll       NamedPrivateMode = 1007
	// PrivateUrxvtMouse (?1015): urxvt decimal coords, a serow extension.
	PrivateUrxvtMouse   NamedPrivateMode = 1015
	PrivateUrgencyHints NamedPrivateMode = 1042
	// PrivateUseLegacyAlternateScreen (?47): buffer swap, no save/clear.
	PrivateUseLegacyAlternateScreen NamedPrivateMode = 47
	// PrivateUseAlternateScreen (?1047): buffer swap; alt clears on exit.
	PrivateUseAlternateScreen NamedPrivateMode = 1047
	// PrivateSaveRestoreCursor (?1048): DECSC on set, DECRC on reset.
	PrivateSaveRestoreCursor             NamedPrivateMode = 1048
	PrivateSwapScreenAndSetRestoreCursor NamedPrivateMode = 1049
	PrivateBracketedPaste                NamedPrivateMode = 2004
	PrivateSyncUpdate                    NamedPrivateMode = 2026
	PrivateGraphemeCluster               NamedPrivateMode = 2027
	// PrivateReverseWrap (?45) / Extended (?1045): xterm reverse-wraparound.
	PrivateReverseWrap         NamedPrivateMode = 45
	PrivateReverseWrapExtended NamedPrivateMode = 1045
	// PrivateLeftRightMargin (?69, DECLRMM) arms DECSLRM; reset clears both.
	PrivateLeftRightMargin NamedPrivateMode = 69
	// PrivateReportColorScheme (kitty 2031) arms ?997;n scheme report.
	PrivateReportColorScheme NamedPrivateMode = 2031
	// PrivateInBandSizeReports (kitty 2048) arms the in-band resize report.
	PrivateInBandSizeReports NamedPrivateMode = 2048
	// PrivateSixelDisplayMode (?80, DECSDM): rasters anchor screen top-left.
	PrivateSixelDisplayMode NamedPrivateMode = 80
	// PrivateSixelCursorRight (?8452): cursor beside raster right edge.
	PrivateSixelCursorRight NamedPrivateMode = 8452
	// PrivateSixelPrivPalette (?1070): sixel rasters keep a private palette.
	PrivateSixelPrivPalette NamedPrivateMode = 1070
	// The reportable xterm/DEC toggles below track set/reset state only; xterm answers DECRQM for each (?68 DECKBUM excepted — xterm doesn't support it).
	PrivateSmoothScroll    NamedPrivateMode = 4
	PrivateReverseVideo    NamedPrivateMode = 5
	PrivatePrintFormFeed   NamedPrivateMode = 18
	PrivatePrintExtent     NamedPrivateMode = 19
	PrivateHebrewEchoMode  NamedPrivateMode = 35
	PrivateNationalCharset NamedPrivateMode = 42
	PrivateNumericKeypad   NamedPrivateMode = 66
	PrivateBackarrowKey    NamedPrivateMode = 67
	// PrivateHorizontalCursorCoupling (?60): xterm reports it permanently reset.
	PrivateHorizontalCursorCoupling NamedPrivateMode = 60
	// PrivateNoClearOnColumnMode (?95, DECNCSM) suppresses the DECCOLM clear (level-5 feature).
	PrivateNoClearOnColumnMode NamedPrivateMode = 95
	// PrivateWin32Input (?9001) is win32-input-mode, set by the Windows console host.
	PrivateWin32Input NamedPrivateMode = 9001
	// PrivatePasteEvents (?5522): pastes arrive as OSC 5522 paste events.
	PrivatePasteEvents NamedPrivateMode = 5522
)

// NamedPrivateModeFromRaw decodes a raw mode to constant or sentinel.
func NamedPrivateModeFromRaw(raw uint16) NamedPrivateMode { return NamedPrivateMode(raw) }

// ClearMode selects what ED clears, relative to the cursor.
type ClearMode uint8

const (
	ClearBelow ClearMode = iota
	ClearAbove
	ClearAll
	ClearSaved
)

// LineClearMode selects what EL clears, relative to the cursor.
type LineClearMode uint8

const (
	LineClearRight LineClearMode = iota
	LineClearLeft
	LineClearAll
)

// TabulationClearMode selects what TBC clears.
type TabulationClearMode uint8

const (
	TabClearCurrent TabulationClearMode = iota
	TabClearAll
)

// CursorShape is the cursor glyph.
type CursorShape uint8

const (
	CursorShapeBlock CursorShape = iota
	CursorShapeUnderline
	CursorShapeBeam
	CursorShapeHidden
)

var _ parser.Perform = (*Crosswords)(nil)
var _ grid.Dimensions = (*grid.Grid)(nil)
