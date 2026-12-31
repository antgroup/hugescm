package vt

import "github.com/antgroup/hugescm/modules/vt/crosswords"

// types.go holds the small shared types the pull-model layer threads across its entry points: key/mouse modifiers, the selection-kind enum, and the clipboard/side aliases.

// Modifiers is the input-modifier bitset a host plumbs from its platform key and mouse events; bit positions match the key encoder's expectations, so mouse reporting and key encoding consume the same values without translation. Zero = no modifiers.
type Modifiers uint8

// Modifier bits.
const (
	ModShift Modifiers = 1 << iota
	ModCtrl
	ModAlt
	ModSuper
	// ModCapsLock, ModNumLock and ModScrollLock mirror dispatch's lock bits; the
	// win32 input encoder carries them in the record's control-key state.
	ModCapsLock
	ModNumLock
	ModScrollLock
	ModEmpty Modifiers = 0
)

// Has reports whether all the masked modifier bits are set.
func (m Modifiers) Has(mask Modifiers) bool { return m&mask == mask }

// IsEmpty reports whether no modifier bits are set.
func (m Modifiers) IsEmpty() bool { return m == 0 }

// SelectionKind is what a host mousedown starts: a plain drag, a word (double-click), a whole line (triple), or a rectangular block (alt-drag); maps onto crosswords' SelectionType.
type SelectionKind uint8

const (
	// SelectionSimple is a plain character drag.
	SelectionSimple SelectionKind = iota
	// SelectionWord is a double-click word selection.
	SelectionWord
	// SelectionLine is a triple-click whole-line selection.
	SelectionLine
	// SelectionBlock is a rectangular column selection.
	SelectionBlock
)

func (k SelectionKind) toSelectionType() crosswords.SelectionType {
	switch k {
	case SelectionSimple:
		return crosswords.SelectionSimple
	case SelectionWord:
		return crosswords.SelectionSemantic
	case SelectionLine:
		return crosswords.SelectionLines
	case SelectionBlock:
		return crosswords.SelectionBlock
	}
	return crosswords.SelectionSimple
}

// ClipboardKind is the CSI/OSC 52 clipboard selector (system clipboard vs X11 "selection"), aliased from crosswords so the OSC handler and [SurfaceDelegate.ClipboardWrite] share one type.
type ClipboardKind = crosswords.ClipboardKind

// The OSC 5522 kitty clipboard protocol family, aliased so hosts implement [Surface.SetKittyClipboardReader/Writer] without importing crosswords.
type (
	KittyClipLocation     = crosswords.KittyClipLocation
	KittyClipStatus       = crosswords.KittyClipStatus
	KittyClipContent      = crosswords.KittyClipContent
	KittyClipReadRequest  = crosswords.KittyClipReadRequest
	KittyClipReadReply    = crosswords.KittyClipReadReply
	KittyClipWriteRequest = crosswords.KittyClipWriteRequest
	KittyClipWriteStatus  = crosswords.KittyClipWriteStatus
)

// The kitty clipboard location (the family's only selector spelling).
const (
	KittyClipStandard = crosswords.KittyClipStandard
	KittyClipPrimary  = crosswords.KittyClipPrimary
)

// The kitty clipboard statuses a host replies with.
const (
	KittyClipStatusDONE   = crosswords.KittyClipStatusDONE
	KittyClipStatusEPERM  = crosswords.KittyClipStatusEPERM
	KittyClipStatusENOSYS = crosswords.KittyClipStatusENOSYS
	KittyClipStatusEBUSY  = crosswords.KittyClipStatusEBUSY
	KittyClipStatusEINVAL = crosswords.KittyClipStatusEINVAL
	KittyClipStatusEIO    = crosswords.KittyClipStatusEIO
)

// NotifySupport is the OSC 99 capability set reported by p=?, aliased from crosswords.
type NotifySupport = crosswords.NotifySupport

// UserVar is one OSC 1337 SetUserVar entry, aliased from crosswords.
type UserVar = crosswords.UserVar

// PointerShape is an OSC 22 mouse pointer shape, aliased from crosswords.
type PointerShape = crosswords.PointerShape

// The OSC 22 pointer shapes.
const (
	PointerShapeDefault      = crosswords.PointerShapeDefault
	PointerShapeText         = crosswords.PointerShapeText
	PointerShapePointer      = crosswords.PointerShapePointer
	PointerShapeHelp         = crosswords.PointerShapeHelp
	PointerShapeWait         = crosswords.PointerShapeWait
	PointerShapeProgress     = crosswords.PointerShapeProgress
	PointerShapeCrosshair    = crosswords.PointerShapeCrosshair
	PointerShapeCell         = crosswords.PointerShapeCell
	PointerShapeVerticalText = crosswords.PointerShapeVerticalText
	PointerShapeMove         = crosswords.PointerShapeMove
	PointerShapeEResize      = crosswords.PointerShapeEResize
	PointerShapeNEResize     = crosswords.PointerShapeNEResize
	PointerShapeNWResize     = crosswords.PointerShapeNWResize
	PointerShapeNResize      = crosswords.PointerShapeNResize
	PointerShapeSEResize     = crosswords.PointerShapeSEResize
	PointerShapeSWResize     = crosswords.PointerShapeSWResize
	PointerShapeSResize      = crosswords.PointerShapeSResize
	PointerShapeWResize      = crosswords.PointerShapeWResize
	PointerShapeEWResize     = crosswords.PointerShapeEWResize
	PointerShapeNSResize     = crosswords.PointerShapeNSResize
	PointerShapeNESWResize   = crosswords.PointerShapeNESWResize
	PointerShapeNWSEResize   = crosswords.PointerShapeNWSEResize
	PointerShapeZoomIn       = crosswords.PointerShapeZoomIn
	PointerShapeZoomOut      = crosswords.PointerShapeZoomOut
	PointerShapeAlias        = crosswords.PointerShapeAlias
	PointerShapeCopy         = crosswords.PointerShapeCopy
	PointerShapeNotAllowed   = crosswords.PointerShapeNotAllowed
	PointerShapeNoDrop       = crosswords.PointerShapeNoDrop
	PointerShapeGrab         = crosswords.PointerShapeGrab
	PointerShapeGrabbing     = crosswords.PointerShapeGrabbing
)

// ColorRGB is the unified RGB color (uint8 channels) the OSC palette + the dynamic-color query reply carry; aliased from crosswords so a host's [Surface.SetColorResolver] returns *vt.ColorRGB without importing crosswords.
type ColorRGB = crosswords.ColorRGB

// CursorShape is the cursor glyph (Block/Underline/Beam/Hidden), aliased from crosswords so a host reads [RenderState.CursorShape] + the named glyphs without importing crosswords.
type CursorShape = crosswords.CursorShape

// Cursor glyphs (aliased from crosswords so hosts name them via vt).
const (
	CursorShapeBlock     = crosswords.CursorShapeBlock
	CursorShapeUnderline = crosswords.CursorShapeUnderline
	CursorShapeBeam      = crosswords.CursorShapeBeam
	CursorShapeHidden    = crosswords.CursorShapeHidden
)

// Re-export the two clipboard-kind values so hosts can name them without importing crosswords.
const (
	ClipboardClipboard = crosswords.ClipboardClipboard
	ClipboardSelection = crosswords.ClipboardSelection
)

// SpecialColor is the special + dynamic color family the OSC 5/10..19, OSC 4 256..260, and OSC 21 forms address (the non-palette overrides), aliased from crosswords so a host reads SpecialColorAction.Kind without importing crosswords.
type SpecialColor = crosswords.SpecialColor

// ProgramStatusRecord is one OSC 7501 program status record (a report applied to the terminal), aliased from crosswords so a host reads ProgramStatusAction.Records without importing crosswords.
type ProgramStatusRecord = crosswords.ProgramStatusRecord

// ProgramStatusState is the OSC 7501 `state` key (crosswords alias, same shape as the state consts below).
type ProgramStatusState = crosswords.ProgramStatusState

// Program status states (aliased from crosswords so hosts name them via vt).
const (
	ProgramStatusIdle    = crosswords.ProgramStatusIdle
	ProgramStatusWorking = crosswords.ProgramStatusWorking
	ProgramStatusDone    = crosswords.ProgramStatusDone
	ProgramStatusBlocked = crosswords.ProgramStatusBlocked
	ProgramStatusError   = crosswords.ProgramStatusError

	// The `clear` pseudo-state: never stored in a record.
	ProgramStatusClear = crosswords.ProgramStatusClear

	ProgramKindNone       = crosswords.ProgramKindNone // Blocked kinds (ProgramStatusRecord.Kind).
	ProgramKindPermission = crosswords.ProgramKindPermission
	ProgramKindQuestion   = crosswords.ProgramKindQuestion
	ProgramKindAuth       = crosswords.ProgramKindAuth
)

// The two kinds serow's host actually renders (the selection overlay); the full kind list lives in crosswords (stored and queryable, but not drawn by the renderer).
const (
	SpecialHighlightBackground = crosswords.SpecialHighlightBackground // OSC 17
	SpecialHighlightForeground = crosswords.SpecialHighlightForeground // OSC 19
)

// Side is which half of a cell a pointer event lands on — what decides whether that cell is enclosed, so a right-to-left drag can still reach column 0. Aliased from crosswords.Side.
type Side = crosswords.Side

const (
	SideLeft  = crosswords.SideLeft
	SideRight = crosswords.SideRight
)
