// provenanceTables.go is the COLR v1 table reader of the colrv1 paint engine, copied from go-text/typesetting.
// PROVENANCE: copied verbatim (minus local trims) from
//   github.com/go-text/typesetting @ bafa8730d77efd18e85158ce6b565a8fbda321cc
//   files: font/opentype/tables/glyphs_colr_src.go, font/opentype/tables/glyphs_colr_gen.go (COLR blocks),
//          helpers from font/opentype/tables/tables.go (GlyphID, Float1616, Fixed214/Coord, readUint24),
//          PaintColrLayersResolved from font/opentype/tables/glyphs.go
// SPDX-License-Identifier: Unlicense OR BSD-3-Clause
// The license text ships in this directory as LICENSE. Do not hand-edit structure.

// Package colrv1 is the pure-Go CPU paint engine for OpenType COLR v1 paint graphs (the glyph-protocol fmt=colrv1 payload).
// It interprets the full paint vocabulary — solids, the three gradients, the transform family, clips and all 28 composite
// modes — over caller-supplied decoded font-unit contours, filling a premultiplied RGBA8 canvas.
// DEPENDENCY RULE: imports only the standard library plus golang.org/x/image; it must never import typesetting,
// pkg/font, pkg/vt or any other module package — outlines arrive as contour values via an OutlineSource callback
// and colors via a per-palette-index resolver; `go list -deps ./pkg/graphics/colrv1` asserts the closure, and
// deps_pin_test.go fails the build when another code.alipay.com/... package or github.com/go-text/typesetting appears in it.
package colrv1

import (
	"encoding/binary"
	"fmt"
	"sort"
)

// --- helpers copied from font/opentype/tables/tables.go ---

type GlyphID = uint16

// Float1616 is a float32, represented in
// fixed 16.16 format in font files.
type Float1616 = float32

func Float1616FromUint(v uint32) Float1616 {
	// value are actually signed integers
	return Float1616(int32(v)) / (1 << 16)
}

// Fixed214 is a number stored as a fixed 2.14 integer
type Fixed214 = Coord

// Coord is a real number in [-1;1], stored as a fixed 2.14 integer
type Coord int16

func readUint24(b []byte) uint32 {
	_ = b[2] // bounds check hint to compiler; see golang.org/issue/14808
	return uint32(b[2]) | uint32(b[1])<<8 | uint32(b[0])<<16
}

// PaintColrLayersResolved is a simili PaintTable, build
// from the layer records of the COLR v0 portion of the table.
type PaintColrLayersResolved []Layer

func (PaintColrLayersResolved) isPaintTable() {}

func ParseCOLR(src []byte) (Table, error) {
	header, _, err := parseColr0(src)
	if err != nil {
		return Table{}, err
	}
	for _, rec := range header.baseGlyphRecords {
		if end := int(rec.FirstLayerIndex) + int(rec.NumLayers); end > len(header.layerRecords) {
			return Table{}, fmt.Errorf("invalid COLR base glyph record: layers [%d, %d] out of range (%d)", rec.FirstLayerIndex, end, len(header.layerRecords))
		}
	}
	switch header.Version {
	case 0:
		return Table{colr0: header}, nil
	case 1:
		out, _, err := ParseCOLR1(src)
		return out, err
	default:
		return Table{}, fmt.Errorf("unsupported version for COLR: %d", header.Version)
	}
}

// https://learn.microsoft.com/en-us/typography/opentype/spec/colr#colr-table-formats
type colr0 struct {
	Version             uint16      // Table version number
	numBaseGlyphRecords uint16      // Number of BaseGlyph records.
	baseGlyphRecords    []baseGlyph `arrayCount:"ComputedField-numBaseGlyphRecords" offsetSize:"Offset32"` // Offset to baseGlyphRecords array, from beginning of COLR table.
	layerRecords        []Layer     `arrayCount:"ComputedField-numLayerRecords" offsetSize:"Offset32"`     // Offset to layerRecords array, from beginning of COLR table.
	numLayerRecords     uint16      // Number of Layer records.
}

func (cl colr0) paintForGlyph(gi GlyphID) (PaintColrLayersResolved, bool) {
	num := len(cl.baseGlyphRecords)
	idx := sort.Search(num, func(i int) bool { return gi <= cl.baseGlyphRecords[i].GlyphID })
	if idx >= num {
		return nil, false
	}
	entry := cl.baseGlyphRecords[idx]
	if gi != entry.GlyphID {
		return nil, false
	}
	return cl.layerRecords[int(entry.FirstLayerIndex) : int(entry.FirstLayerIndex)+int(entry.NumLayers)], true
}

type Table struct {
	colr0
	baseGlyphList baseGlyphList `offsetSize:"Offset32"` // Offset to BaseGlyphList table, from beginning of COLR table.
	LayerList     LayerList     `offsetSize:"Offset32"` // Offset to LayerList table, from beginning of COLR table (may be NULL).
	ClipList      ClipList      `offsetSize:"Offset32"` // Offset to ClipList table, from beginning of COLR table (may be NULL).
}

func (cl *Table) Search(gid GlyphID) (PaintTable, bool) {
	if cl == nil {
		return nil, false
	}
	// "Applications that support COLR version 1 should give preference to the version 1 color glyph.
	// For applications that support COLR version 1, the application should search for a base glyph ID first in the BaseGlyphList.
	// Then, if not found, search in the baseGlyphRecords array, if present."
	if paint, ok := cl.baseGlyphList.paintForGlyph(gid); ok {
		return paint, true
	}
	return cl.colr0.paintForGlyph(gid)
}

// variations not carried by the protocol: VarIndexMap/ItemVariationStore offsets are read but never followed (default instance = delta 0).

type baseGlyph struct {
	GlyphID         GlyphID // Glyph ID of the base glyph.
	FirstLayerIndex uint16  // Index (base 0) into the layerRecords array.
	NumLayers       uint16  // Number of color layers associated with this glyph.
}

type Layer struct {
	GlyphID      GlyphID // Glyph ID of the glyph used for a given layer.
	PaletteIndex uint16  // Index (base 0) for a palette entry in the CPAL table.
}

type baseGlyphList struct {
	paintRecords []baseGlyphPaintRecord `arrayCount:"FirstUint32"` // numBaseGlyphPaintRecords
}

func (bl baseGlyphList) paintForGlyph(gi GlyphID) (PaintTable, bool) {
	num := len(bl.paintRecords)
	idx := sort.Search(num, func(i int) bool { return gi <= bl.paintRecords[i].GlyphID })
	if idx >= num {
		return nil, false
	}
	entry := bl.paintRecords[idx]
	if gi != entry.GlyphID {
		return nil, false
	}
	return entry.Paint, true
}

type baseGlyphPaintRecord struct {
	GlyphID GlyphID    // Glyph ID of the base glyph.
	Paint   PaintTable `offsetSize:"Offset32" offsetRelativeTo:"Parent"` // Offset to a Paint table, from beginning of BaseGlyphList table.
}

type LayerList struct {
	paintTables []PaintTable `arrayCount:"FirstUint32" offsetsArray:"Offset32"` // Offsets to Paint tables, from beginning of LayerList table.
}

// Resolve returns an error for invalid (out of bounds) indices
func (ll LayerList) Resolve(paint PaintColrLayers) ([]PaintTable, error) {
	last := paint.FirstLayerIndex + uint32(paint.NumLayers)
	if L := len(ll.paintTables); int(last) > L {
		return nil, fmt.Errorf("out of bounds PaintColrLayers: expected %d, got %d", last, L)
	}
	return ll.paintTables[paint.FirstLayerIndex:last], nil
}

type ClipList struct {
	format uint8  // Set to 1.
	clips  []Clip `arrayCount:"FirstUint32"` // Clip records. Sorted by startGlyphID.
}

func (cl ClipList) Search(g GlyphID) (ClipBox, bool) {
	// binary search
	for i, j := 0, len(cl.clips); i < j; {
		h := i + (j-i)/2
		entry := cl.clips[h]
		if g < entry.StartGlyphID {
			j = h
		} else if entry.EndGlyphID < g {
			i = h + 1
		} else {
			return entry.ClipBox, true
		}
	}
	return nil, false
}

type Clip struct {
	StartGlyphID GlyphID // First glyph ID in the range.
	EndGlyphID   GlyphID // Last glyph ID in the range.
	ClipBox      ClipBox `offsetSize:"Offset24" offsetRelativeTo:"Parent"` // Offset to a ClipBox table, from beginning of ClipList table.
}

type ClipBox interface {
	isClipBox()
}

func (ClipBoxFormat1) isClipBox() {}
func (ClipBoxFormat2) isClipBox() {}

// static clip box
type ClipBoxFormat1 struct {
	format byte  `unionTag:"1"`
	XMin   int16 //	Minimum x of clip box.
	YMin   int16 //	Minimum y of clip box.
	XMax   int16 //	Maximum x of clip box.
	YMax   int16 //	Maximum y of clip box.
}

// variable clip box
type ClipBoxFormat2 struct {
	format       byte   `unionTag:"2"`
	XMin         int16  // Minimum x of clip box. For variation, use varIndexBase + 0.
	YMin         int16  // Minimum y of clip box. For variation, use varIndexBase + 1.
	XMax         int16  // Maximum x of clip box. For variation, use varIndexBase + 2.
	YMax         int16  // Maximum y of clip box. For variation, use varIndexBase + 3.
	VarIndexBase uint32 // Base index into DeltaSetIndexMap.
}

type ColorStop struct {
	StopOffset   Fixed214 // Position on a color line.
	PaletteIndex uint16   // Index for a CPAL palette entry.
	Alpha        Fixed214 // Alpha value.
}

type VarColorStop struct {
	StopOffset   Fixed214 // Position on a color line. For variation, use varIndexBase + 0.
	PaletteIndex uint16   // Index for a CPAL palette entry.
	Alpha        Fixed214 // Alpha value. For variation, use varIndexBase + 1.
	VarIndexBase uint32   // Base index into DeltaSetIndexMap
}

type Extend uint8

const (
	ExtendPad     Extend = iota // Use nearest color stop.
	ExtendRepeat                // Repeat from farthest color stop.
	ExtendReflect               // Mirror color line from nearest end.
)

type ColorLine struct {
	Extend     Extend      // An Extend enum value.
	ColorStops []ColorStop `arrayCount:"FirstUint16"` // [numStops]
}

type VarColorLine struct {
	Extend     Extend         // An Extend enum value.
	ColorStops []VarColorStop `arrayCount:"FirstUint16"` // [numStops] Allows for variations.
}

type Affine2x3 struct {
	Xx Float1616 // x-component of transformed x-basis vector.
	Yx Float1616 // y-component of transformed x-basis vector.
	Xy Float1616 // x-component of transformed y-basis vector.
	Yy Float1616 // y-component of transformed y-basis vector.
	Dx Float1616 // Translation in x direction.
	Dy Float1616 // Translation in y direction.
}

type VarAffine2x3 struct {
	Xx           Float1616 // x-component of transformed x-basis vector. For variation, use varIndexBase + 0.
	Yx           Float1616 // y-component of transformed x-basis vector. For variation, use varIndexBase + 1.
	Xy           Float1616 // x-component of transformed y-basis vector. For variation, use varIndexBase + 2.
	Yy           Float1616 // y-component of transformed y-basis vector. For variation, use varIndexBase + 3.
	Dx           Float1616 // Translation in x direction. For variation, use varIndexBase + 4.
	Dy           Float1616 // Translation in y direction. For variation, use varIndexBase + 5.
	VarIndexBase uint32    // Base index into DeltaSetIndexMap.
}

type PaintTable interface {
	isPaintTable()
}

func (PaintColrLayers) isPaintTable()                  {}
func (PaintSolid) isPaintTable()                       {}
func (PaintVarSolid) isPaintTable()                    {}
func (PaintLinearGradient) isPaintTable()              {}
func (PaintVarLinearGradient) isPaintTable()           {}
func (PaintRadialGradient) isPaintTable()              {}
func (PaintVarRadialGradient) isPaintTable()           {}
func (PaintSweepGradient) isPaintTable()               {}
func (PaintVarSweepGradient) isPaintTable()            {}
func (PaintGlyph) isPaintTable()                       {}
func (PaintColrGlyph) isPaintTable()                   {}
func (PaintTransform) isPaintTable()                   {}
func (PaintVarTransform) isPaintTable()                {}
func (PaintTranslate) isPaintTable()                   {}
func (PaintVarTranslate) isPaintTable()                {}
func (PaintScale) isPaintTable()                       {}
func (PaintVarScale) isPaintTable()                    {}
func (PaintScaleAroundCenter) isPaintTable()           {}
func (PaintVarScaleAroundCenter) isPaintTable()        {}
func (PaintScaleUniform) isPaintTable()                {}
func (PaintVarScaleUniform) isPaintTable()             {}
func (PaintScaleUniformAroundCenter) isPaintTable()    {}
func (PaintVarScaleUniformAroundCenter) isPaintTable() {}
func (PaintRotate) isPaintTable()                      {}
func (PaintVarRotate) isPaintTable()                   {}
func (PaintRotateAroundCenter) isPaintTable()          {}
func (PaintVarRotateAroundCenter) isPaintTable()       {}
func (PaintSkew) isPaintTable()                        {}
func (PaintVarSkew) isPaintTable()                     {}
func (PaintSkewAroundCenter) isPaintTable()            {}
func (PaintVarSkewAroundCenter) isPaintTable()         {}
func (PaintComposite) isPaintTable()                   {}

// (format 1)
type PaintColrLayers struct {
	format          byte   `unionTag:"1"`
	NumLayers       uint8  // Number of offsets to paint tables to read from LayerList.
	FirstLayerIndex uint32 // Index (base 0) into the LayerList.
}

// (format 2)
type PaintSolid struct {
	format       byte     `unionTag:"2"`
	PaletteIndex uint16   // Index for a CPAL palette entry.
	Alpha        Fixed214 // Alpha value.
}

// (format 3)
type PaintVarSolid struct {
	format       byte     `unionTag:"3"`
	PaletteIndex uint16   // Index for a CPAL palette entry.
	Alpha        Fixed214 // Alpha value. For variation, use varIndexBase + 0.
	VarIndexBase uint32   // Base index into DeltaSetIndexMap.
}

// (format 4)
type PaintLinearGradient struct {
	format    byte      `unionTag:"4"`
	ColorLine ColorLine `offsetSize:"Offset24"` // Offset to ColorLine table, from beginning of PaintLinearGradient table.
	X0        int16     // Start point (p₀) x coordinate.
	Y0        int16     // Start point (p₀) y coordinate.
	X1        int16     // End point (p₁) x coordinate.
	Y1        int16     // End point (p₁) y coordinate.
	X2        int16     // Rotation point (p₂) x coordinate.
	Y2        int16     // Rotation point (p₂) y coordinate.
}

// (format 5)
type PaintVarLinearGradient struct {
	format       byte         `unionTag:"5"`
	ColorLine    VarColorLine `offsetSize:"Offset24"` // Offset to VarColorLine table, from beginning of PaintVarLinearGradient table.
	X0           int16        // Start point (p₀) x coordinate. For variation, use varIndexBase + 0.
	Y0           int16        // Start point (p₀) y coordinate. For variation, use varIndexBase + 1.
	X1           int16        // End point (p₁) x coordinate. For variation, use varIndexBase + 2.
	Y1           int16        // End point (p₁) y coordinate. For variation, use varIndexBase + 3.
	X2           int16        // Rotation point (p₂) x coordinate. For variation, use varIndexBase + 4.
	Y2           int16        // Rotation point (p₂) y coordinate. For variation, use varIndexBase + 5.
	VarIndexBase uint32       // Base index into DeltaSetIndexMap.
}

// (format 6)
type PaintRadialGradient struct {
	format    byte      `unionTag:"6"`
	ColorLine ColorLine `offsetSize:"Offset24"` // Offset to ColorLine table, from beginning of PaintRadialGradient table.
	X0        int16     // Start circle center x coordinate.
	Y0        int16     // Start circle center y coordinate.
	Radius0   uint16    // Start circle radius.
	X1        int16     // End circle center x coordinate.
	Y1        int16     // End circle center y coordinate.
	Radius1   uint16    // End circle radius.
}

// (format 7)
type PaintVarRadialGradient struct {
	format       byte         `unionTag:"7"`
	ColorLine    VarColorLine `offsetSize:"Offset24"` // Offset to VarColorLine table, from beginning of PaintVarRadialGradient table.
	X0           int16        // Start circle center x coordinate. For variation, use varIndexBase + 0.
	Y0           int16        // Start circle center y coordinate. For variation, use varIndexBase + 1.
	Radius0      uint16       // Start circle radius. For variation, use varIndexBase + 2.
	X1           int16        // End circle center x coordinate. For variation, use varIndexBase + 3.
	Y1           int16        // End circle center y coordinate. For variation, use varIndexBase + 4.
	Radius1      uint16       // End circle radius. For variation, use varIndexBase + 5.
	VarIndexBase uint32       // Base index into DeltaSetIndexMap.
}

// (format 8)
type PaintSweepGradient struct {
	format     byte      `unionTag:"8"`
	ColorLine  ColorLine `offsetSize:"Offset24"` // Offset to ColorLine table, from beginning of PaintSweepGradient table.
	CenterX    int16     // Center x coordinate.
	CenterY    int16     // Center y coordinate.
	StartAngle Fixed214  // Start of the angular range of the gradient: add 1.0 and multiply by 180° to retrieve counter-clockwise degrees.
	EndAngle   Fixed214  // End of the angular range of the gradient: add 1.0 and multiply by 180° to retrieve counter-clockwise degrees.
}

// (format 9)
type PaintVarSweepGradient struct {
	format       byte         `unionTag:"9"`
	ColorLine    VarColorLine `offsetSize:"Offset24"` // Offset to VarColorLine table, from beginning of PaintVarSweepGradient table.
	CenterX      int16        // Center x coordinate. For variation, use varIndexBase + 0.
	CenterY      int16        // Center y coordinate. For variation, use varIndexBase + 1.
	StartAngle   Fixed214     // Start of the angular range of the gradient: add 1.0 and multiply by 180° to retrieve counter-clockwise degrees. For variation, use varIndexBase + 2.
	EndAngle     Fixed214     // End of the angular range of the gradient: add 1.0 and multiply by 180° to retrieve counter-clockwise degrees. For variation, use varIndexBase + 3.
	VarIndexBase uint32       // Base index into DeltaSetIndexMap.
}

// (format 10)
type PaintGlyph struct {
	format  byte       `unionTag:"10"`
	Paint   PaintTable `offsetSize:"Offset24"` // Offset to a Paint table, from beginning of PaintGlyph table.
	GlyphID uint16     // Glyph ID for the source outline.
}

// (format 11)
type PaintColrGlyph struct {
	format  byte   `unionTag:"11"`
	GlyphID uint16 // Glyph ID for a BaseGlyphList base glyph.
}

// (format 12)
type PaintTransform struct {
	format    byte       `unionTag:"12"`
	Paint     PaintTable `offsetSize:"Offset24"` // Offset to a Paint subtable, from beginning of PaintTransform table.
	Transform Affine2x3  `offsetSize:"Offset24"` // Offset to an Affine2x3 table, from beginning of PaintTransform table.
}

// (format 13)
type PaintVarTransform struct {
	format    byte         `unionTag:"13"`
	Paint     PaintTable   `offsetSize:"Offset24"` // Offset to a Paint subtable, from beginning of PaintVarTransform table.
	Transform VarAffine2x3 `offsetSize:"Offset24"` // Offset to a VarAffine2x3 table, from beginning of PaintVarTransform table.
}

// (format 14)
type PaintTranslate struct {
	format byte       `unionTag:"14"`
	Paint  PaintTable `offsetSize:"Offset24"` // Offset to a Paint subtable, from beginning of PaintTranslate table.
	Dx     int16      // Translation in x direction.
	Dy     int16      // Translation in y direction.
}

// (format 15)
type PaintVarTranslate struct {
	format       byte       `unionTag:"15"`
	Paint        PaintTable `offsetSize:"Offset24"` // Offset to a Paint subtable, from beginning of PaintVarTranslate table.
	Dx           int16      // Translation in x direction. For variation, use varIndexBase + 0.
	Dy           int16      // Translation in y direction. For variation, use varIndexBase + 1.
	VarIndexBase uint32     // Base index into DeltaSetIndexMap.
}

// (format 16)
type PaintScale struct {
	format byte       `unionTag:"16"`
	Paint  PaintTable `offsetSize:"Offset24"` // Offset to a Paint subtable, from beginning of PaintScale table.
	ScaleX Fixed214   // Scale factor in x direction.
	ScaleY Fixed214   // Scale factor in y direction.
}

// (format 17)
type PaintVarScale struct {
	format       byte       `unionTag:"17"`
	Paint        PaintTable `offsetSize:"Offset24"` // Offset to a Paint subtable, from beginning of PaintVarScale table.
	ScaleX       Fixed214   // Scale factor in x direction. For variation, use varIndexBase + 0.
	ScaleY       Fixed214   // Scale factor in y direction. For variation, use varIndexBase + 1.
	VarIndexBase uint32     // Base index into DeltaSetIndexMap.
}

// (format 18)
type PaintScaleAroundCenter struct {
	format  byte       `unionTag:"18"`
	Paint   PaintTable `offsetSize:"Offset24"` // Offset to a Paint subtable, from beginning of PaintScaleAroundCenter table.
	ScaleX  Fixed214   // Scale factor in x direction.
	ScaleY  Fixed214   // Scale factor in y direction.
	CenterX int16      // x coordinate for the center of scaling.
	CenterY int16      // y coordinate for the center of scaling.
}

// (format 19)
type PaintVarScaleAroundCenter struct {
	format       byte       `unionTag:"19"`
	Paint        PaintTable `offsetSize:"Offset24"` // Offset to a Paint subtable, from beginning of PaintVarScaleAroundCenter table.
	ScaleX       Fixed214   // Scale factor in x direction. For variation, use varIndexBase + 0.
	ScaleY       Fixed214   // Scale factor in y direction. For variation, use varIndexBase + 1.
	CenterX      int16      // x coordinate for the center of scaling. For variation, use varIndexBase + 2.
	CenterY      int16      // y coordinate for the center of scaling. For variation, use varIndexBase + 3.
	VarIndexBase uint32     // Base index into DeltaSetIndexMap.
}

// (format 20)
type PaintScaleUniform struct {
	format byte       `unionTag:"20"`
	Paint  PaintTable `offsetSize:"Offset24"` // Offset to a Paint subtable, from beginning of PaintScaleUniform table.
	Scale  Fixed214   // Scale factor in x and y directions.
}

// (format 21)
type PaintVarScaleUniform struct {
	format       byte       `unionTag:"21"`
	Paint        PaintTable `offsetSize:"Offset24"` // Offset to a Paint subtable, from beginning of PaintVarScaleUniform table.
	Scale        Fixed214   // Scale factor in x and y directions. For variation, use varIndexBase + 0.
	VarIndexBase uint32     // Base index into DeltaSetIndexMap.
}

// (format 22)
type PaintScaleUniformAroundCenter struct {
	format  byte       `unionTag:"22"`
	Paint   PaintTable `offsetSize:"Offset24"` // Offset to a Paint subtable, from beginning of PaintScaleUniformAroundCenter table.
	Scale   Fixed214   // Scale factor in x and y directions.
	CenterX int16      // x coordinate for the center of scaling.
	CenterY int16      // y coordinate for the center of scaling.
}

// (format 23)
type PaintVarScaleUniformAroundCenter struct {
	format       byte       `unionTag:"23"`
	Paint        PaintTable `offsetSize:"Offset24"` // Offset to a Paint subtable, from beginning of PaintVarScaleUniformAroundCenter table.
	Scale        Fixed214   // Scale factor in x and y directions. For variation, use varIndexBase + 0.
	CenterX      int16      // x coordinate for the center of scaling. For variation, use varIndexBase + 1.
	CenterY      int16      // y coordinate for the center of scaling. For variation, use varIndexBase + 2.
	VarIndexBase uint32     // Base index into DeltaSetIndexMap.
}

// (format 24)
type PaintRotate struct {
	format byte       `unionTag:"24"`
	Paint  PaintTable `offsetSize:"Offset24"` // Offset to a Paint subtable, from beginning of PaintRotate table.
	Angle  Fixed214   // Rotation angle, 180° in counter-clockwise degrees per 1.0 of value.
}

// (format 25)
type PaintVarRotate struct {
	format       byte       `unionTag:"25"`
	Paint        PaintTable `offsetSize:"Offset24"` // Offset to a Paint subtable, from beginning of PaintVarRotate table.
	Angle        Fixed214   // Rotation angle, 180° in counter-clockwise degrees per 1.0 of value. For variation, use varIndexBase + 0.
	VarIndexBase uint32     // Base index into DeltaSetIndexMap.
}

// (format 26)
type PaintRotateAroundCenter struct {
	format  byte       `unionTag:"26"`
	Paint   PaintTable `offsetSize:"Offset24"` // Offset to a Paint subtable, from beginning of PaintRotateAroundCenter table.
	Angle   Fixed214   // Rotation angle, 180° in counter-clockwise degrees per 1.0 of value.
	CenterX int16      // x coordinate for the center of rotation.
	CenterY int16      // y coordinate for the center of rotation.
}

// (format 27)
type PaintVarRotateAroundCenter struct {
	format       byte       `unionTag:"27"`
	Paint        PaintTable `offsetSize:"Offset24"` // Offset to a Paint subtable, from beginning of PaintVarRotateAroundCenter table.
	Angle        Fixed214   // Rotation angle, 180° in counter-clockwise degrees per 1.0 of value. For variation, use varIndexBase + 0.
	CenterX      int16      // x coordinate for the center of rotation. For variation, use varIndexBase + 1.
	CenterY      int16      // y coordinate for the center of rotation. For variation, use varIndexBase + 2.
	VarIndexBase uint32     // Base index into DeltaSetIndexMap.
}

// (format 28)
type PaintSkew struct {
	format     byte       `unionTag:"28"`
	Paint      PaintTable `offsetSize:"Offset24"` // Offset to a Paint subtable, from beginning of PaintSkew table.
	XSkewAngle Fixed214   // Angle of skew in the direction of the x-axis, 180° in counter-clockwise degrees per 1.0 of value.
	YSkewAngle Fixed214   // Angle of skew in the direction of the y-axis, 180° in counter-clockwise degrees per 1.0 of value.
}

// (format 29)
type PaintVarSkew struct {
	format       byte       `unionTag:"29"`
	Paint        PaintTable `offsetSize:"Offset24"` // Offset to a Paint subtable, from beginning of PaintVarSkew table.
	XSkewAngle   Fixed214   // Angle of skew in the direction of the x-axis, 180° in counter-clockwise degrees per 1.0 of value. For variation, use varIndexBase + 0.
	YSkewAngle   Fixed214   // Angle of skew in the direction of the y-axis, 180° in counter-clockwise degrees per 1.0 of value. For variation, use varIndexBase + 1.
	VarIndexBase uint32     // Base index into DeltaSetIndexMap.
}

// (format 30)
type PaintSkewAroundCenter struct {
	format     byte       `unionTag:"30"`
	Paint      PaintTable `offsetSize:"Offset24"` // Offset to a Paint subtable, from beginning of PaintSkewAroundCenter table.
	XSkewAngle Fixed214   // Angle of skew in the direction of the x-axis, 180° in counter-clockwise degrees per 1.0 of value.
	YSkewAngle Fixed214   // Angle of skew in the direction of the y-axis, 180° in counter-clockwise degrees per 1.0 of value.
	CenterX    int16      // x coordinate for the center of rotation.
	CenterY    int16      // y coordinate for the center of rotation.
}

// (format 31)
type PaintVarSkewAroundCenter struct {
	format       byte       `unionTag:"31"`
	Paint        PaintTable `offsetSize:"Offset24"` // Offset to a Paint subtable, from beginning of PaintVarSkewAroundCenter table.
	XSkewAngle   Fixed214   // Angle of skew in the direction of the x-axis, 180° in counter-clockwise degrees per 1.0 of value. For variation, use varIndexBase + 0.
	YSkewAngle   Fixed214   // Angle of skew in the direction of the y-axis, 180° in counter-clockwise degrees per 1.0 of value. For variation, use varIndexBase + 1.
	CenterX      int16      // x coordinate for the center of rotation. For variation, use varIndexBase + 2.
	CenterY      int16      // y coordinate for the center of rotation. For variation, use varIndexBase + 3.
	VarIndexBase uint32     // Base index into DeltaSetIndexMap.
}

// (format 32)
type PaintComposite struct {
	format        byte          `unionTag:"32"`
	SourcePaint   PaintTable    `offsetSize:"Offset24"` // Offset to a source Paint table, from beginning of PaintComposite table.
	CompositeMode CompositeMode // A CompositeMode enumeration value.
	BackdropPaint PaintTable    `offsetSize:"Offset24"` // Offset to a backdrop Paint table, from beginning of PaintComposite table.
}

type CompositeMode uint8

const (
	//	Porter-Duff modes
	CompositeClear    CompositeMode = iota // Clear
	CompositeSrc                           // Source (“Copy” in Composition & Blending Level 1)
	CompositeDest                          // Destination
	CompositeSrcOver                       // Source Over
	CompositeDestOver                      // Destination Over
	CompositeSrcIn                         // Source In
	CompositeDestIn                        // Destination In
	CompositeSrcOut                        // Source Out
	CompositeDestOut                       // Destination Out
	CompositeSrcAtop                       // Source Atop
	CompositeDestAtop                      // Destination Atop
	CompositeXor                           // XOR
	CompositePlus                          // Plus (“Lighter” in Composition & Blending Level 1)
	//  Separable color blend modes:
	CompositeScreen     // screen
	CompositeOverlay    // overlay
	CompositeDarken     // darken
	CompositeLighten    // lighten
	CompositeColorDodge // color-dodge
	CompositeColorBurn  // color-burn
	CompositeHardLight  // hard-light
	CompositeSoftLight  // soft-light
	CompositeDifference // difference
	CompositeExclusion  // exclusion
	CompositeMultiply   // multiply
	// Non-separable color blend modes:
	CompositeHslHue        // hue
	CompositeHslSaturation // saturation
	CompositeHslColor      // color
	CompositeHslLuminosity // luminosity
)

// Code generated by binarygen from glyphs_colr_src.go. DO NOT EDIT

//lint:file-ignore SA4006 The code generator is not smart enough to remove unused variables.

func (item *Affine2x3) mustParse(src []byte) {
	_ = src[23] // early bound checking
	item.Xx = Float1616FromUint(binary.BigEndian.Uint32(src[0:]))
	item.Yx = Float1616FromUint(binary.BigEndian.Uint32(src[4:]))
	item.Xy = Float1616FromUint(binary.BigEndian.Uint32(src[8:]))
	item.Yy = Float1616FromUint(binary.BigEndian.Uint32(src[12:]))
	item.Dx = Float1616FromUint(binary.BigEndian.Uint32(src[16:]))
	item.Dy = Float1616FromUint(binary.BigEndian.Uint32(src[20:]))
}

func (item *ClipBoxFormat1) mustParse(src []byte) {
	_ = src[8] // early bound checking
	item.format = src[0]
	item.XMin = int16(binary.BigEndian.Uint16(src[1:]))
	item.YMin = int16(binary.BigEndian.Uint16(src[3:]))
	item.XMax = int16(binary.BigEndian.Uint16(src[5:]))
	item.YMax = int16(binary.BigEndian.Uint16(src[7:]))
}

func (item *ClipBoxFormat2) mustParse(src []byte) {
	_ = src[12] // early bound checking
	item.format = src[0]
	item.XMin = int16(binary.BigEndian.Uint16(src[1:]))
	item.YMin = int16(binary.BigEndian.Uint16(src[3:]))
	item.XMax = int16(binary.BigEndian.Uint16(src[5:]))
	item.YMax = int16(binary.BigEndian.Uint16(src[7:]))
	item.VarIndexBase = binary.BigEndian.Uint32(src[9:])
}

func (item *ColorStop) mustParse(src []byte) {
	_ = src[5] // early bound checking
	item.StopOffset = Coord(binary.BigEndian.Uint16(src[0:]))
	item.PaletteIndex = binary.BigEndian.Uint16(src[2:])
	item.Alpha = Coord(binary.BigEndian.Uint16(src[4:]))
}

func (item *Layer) mustParse(src []byte) {
	_ = src[3] // early bound checking
	item.GlyphID = binary.BigEndian.Uint16(src[0:])
	item.PaletteIndex = binary.BigEndian.Uint16(src[2:])
}

func (item *PaintColrGlyph) mustParse(src []byte) {
	_ = src[2] // early bound checking
	item.format = src[0]
	item.GlyphID = binary.BigEndian.Uint16(src[1:])
}

func (item *PaintColrLayers) mustParse(src []byte) {
	_ = src[5] // early bound checking
	item.format = src[0]
	item.NumLayers = src[1]
	item.FirstLayerIndex = binary.BigEndian.Uint32(src[2:])
}

func (item *PaintSolid) mustParse(src []byte) {
	_ = src[4] // early bound checking
	item.format = src[0]
	item.PaletteIndex = binary.BigEndian.Uint16(src[1:])
	item.Alpha = Coord(binary.BigEndian.Uint16(src[3:]))
}

func (item *PaintVarSolid) mustParse(src []byte) {
	_ = src[8] // early bound checking
	item.format = src[0]
	item.PaletteIndex = binary.BigEndian.Uint16(src[1:])
	item.Alpha = Coord(binary.BigEndian.Uint16(src[3:]))
	item.VarIndexBase = binary.BigEndian.Uint32(src[5:])
}

func ParseAffine2x3(src []byte) (Affine2x3, int, error) {
	var item Affine2x3
	n := 0
	if L := len(src); L < 24 {
		return item, 0, fmt.Errorf("reading Affine2x3: "+"EOF: expected length: 24, got %d", L)
	}
	item.mustParse(src)
	n += 24
	return item, n, nil
}

func ParseCOLR1(src []byte) (Table, int, error) {
	var item Table
	n := 0
	{
		var (
			err  error
			read int
		)
		item.colr0, read, err = parseColr0(src[0:])
		if err != nil {
			return item, 0, fmt.Errorf("reading COLR1: %s", err)
		}
		n += read
	}
	if L := len(src); L < n+20 {
		return item, 0, fmt.Errorf("reading COLR1: "+"EOF: expected length: n + 20, got %d", L)
	}
	_ = src[n+19] // early bound checking
	offsetBaseGlyphList := int(binary.BigEndian.Uint32(src[n:]))
	offsetLayerList := int(binary.BigEndian.Uint32(src[n+4:]))
	offsetClipList := int(binary.BigEndian.Uint32(src[n+8:]))
	offsetVarIndexMap := int(binary.BigEndian.Uint32(src[n+12:]))
	offsetItemVariationStore := int(binary.BigEndian.Uint32(src[n+16:]))
	n += 20

	{
		if offsetBaseGlyphList != 0 { // ignore null offset
			if L := len(src); L < offsetBaseGlyphList {
				return item, 0, fmt.Errorf("reading COLR1: "+"EOF: expected length: %d, got %d", offsetBaseGlyphList, L)
			}

			var err error
			item.baseGlyphList, _, err = parseBaseGlyphList(src[offsetBaseGlyphList:])
			if err != nil {
				return item, 0, fmt.Errorf("reading COLR1: %s", err)
			}

		}
	}
	{
		if offsetLayerList != 0 { // ignore null offset
			if L := len(src); L < offsetLayerList {
				return item, 0, fmt.Errorf("reading COLR1: "+"EOF: expected length: %d, got %d", offsetLayerList, L)
			}

			var err error
			item.LayerList, _, err = ParseLayerList(src[offsetLayerList:])
			if err != nil {
				return item, 0, fmt.Errorf("reading COLR1: %s", err)
			}

		}
	}
	{
		if offsetClipList != 0 { // ignore null offset
			if L := len(src); L < offsetClipList {
				return item, 0, fmt.Errorf("reading COLR1: "+"EOF: expected length: %d, got %d", offsetClipList, L)
			}

			var err error
			item.ClipList, _, err = ParseClipList(src[offsetClipList:])
			if err != nil {
				return item, 0, fmt.Errorf("reading COLR1: %s", err)
			}

		}
	}
	_ = offsetVarIndexMap        // variations not carried by the protocol; resolved at the default instance
	_ = offsetItemVariationStore // variations not carried by the protocol; resolved at the default instance
	return item, n, nil
}

func ParseClip(src []byte, parentSrc []byte) (Clip, int, error) {
	var item Clip
	n := 0
	if L := len(src); L < 7 {
		return item, 0, fmt.Errorf("reading Clip: "+"EOF: expected length: 7, got %d", L)
	}
	_ = src[6] // early bound checking
	item.StartGlyphID = binary.BigEndian.Uint16(src[0:])
	item.EndGlyphID = binary.BigEndian.Uint16(src[2:])
	offsetClipBox := int(readUint24(src[4:]))
	n += 7

	{
		if offsetClipBox != 0 { // ignore null offset
			if L := len(parentSrc); L < offsetClipBox {
				return item, 0, fmt.Errorf("reading Clip: "+"EOF: expected length: %d, got %d", offsetClipBox, L)
			}

			var (
				err  error
				read int
			)
			item.ClipBox, read, err = ParseClipBox(parentSrc[offsetClipBox:])
			if err != nil {
				return item, 0, fmt.Errorf("reading Clip: %s", err)
			}
			offsetClipBox += read
		}
	}
	return item, n, nil
}

func ParseClipBox(src []byte) (ClipBox, int, error) {
	var item ClipBox

	if L := len(src); L < 1 {
		return item, 0, fmt.Errorf("reading ClipBox: "+"EOF: expected length: 1, got %d", L)
	}
	format := byte(src[0])
	var (
		read int
		err  error
	)
	switch format {
	case 1:
		item, read, err = ParseClipBoxFormat1(src[0:])
	case 2:
		item, read, err = ParseClipBoxFormat2(src[0:])
	default:
		err = fmt.Errorf("unsupported ClipBox format %d", format)
	}
	if err != nil {
		return item, 0, fmt.Errorf("reading ClipBox: %s", err)
	}

	return item, read, nil
}

func ParseClipBoxFormat1(src []byte) (ClipBoxFormat1, int, error) {
	var item ClipBoxFormat1
	n := 0
	if L := len(src); L < 9 {
		return item, 0, fmt.Errorf("reading ClipBoxFormat1: "+"EOF: expected length: 9, got %d", L)
	}
	item.mustParse(src)
	n += 9
	return item, n, nil
}

func ParseClipBoxFormat2(src []byte) (ClipBoxFormat2, int, error) {
	var item ClipBoxFormat2
	n := 0
	if L := len(src); L < 13 {
		return item, 0, fmt.Errorf("reading ClipBoxFormat2: "+"EOF: expected length: 13, got %d", L)
	}
	item.mustParse(src)
	n += 13
	return item, n, nil
}

func ParseClipList(src []byte) (ClipList, int, error) {
	var item ClipList
	n := 0
	if L := len(src); L < 5 {
		return item, 0, fmt.Errorf("reading ClipList: "+"EOF: expected length: 5, got %d", L)
	}
	_ = src[4] // early bound checking
	item.format = src[0]
	arrayLengthClips := int(binary.BigEndian.Uint32(src[1:]))
	n += 5

	{

		offset := 5
		for range arrayLengthClips {
			elem, read, err := ParseClip(src[offset:], src)
			if err != nil {
				return item, 0, fmt.Errorf("reading ClipList: %s", err)
			}
			item.clips = append(item.clips, elem)
			offset += read
		}
		n = offset
	}
	return item, n, nil
}

func ParseColorLine(src []byte) (ColorLine, int, error) {
	var item ColorLine
	n := 0
	if L := len(src); L < 3 {
		return item, 0, fmt.Errorf("reading ColorLine: "+"EOF: expected length: 3, got %d", L)
	}
	_ = src[2] // early bound checking
	item.Extend = Extend(src[0])
	arrayLengthColorStops := int(binary.BigEndian.Uint16(src[1:]))
	n += 3

	{

		if L := len(src); L < 3+arrayLengthColorStops*6 {
			return item, 0, fmt.Errorf("reading ColorLine: "+"EOF: expected length: %d, got %d", 3+arrayLengthColorStops*6, L)
		}

		item.ColorStops = make([]ColorStop, arrayLengthColorStops) // allocation guarded by the previous check
		for i := range item.ColorStops {
			item.ColorStops[i].mustParse(src[3+i*6:])
		}
		n += arrayLengthColorStops * 6
	}
	return item, n, nil
}

func ParseLayerList(src []byte) (LayerList, int, error) {
	var item LayerList
	n := 0
	if L := len(src); L < 4 {
		return item, 0, fmt.Errorf("reading LayerList: "+"EOF: expected length: 4, got %d", L)
	}
	arrayLengthPaintTables := int(binary.BigEndian.Uint32(src[0:]))
	n += 4

	{

		if L := len(src); L < 4+arrayLengthPaintTables*4 {
			return item, 0, fmt.Errorf("reading LayerList: "+"EOF: expected length: %d, got %d", 4+arrayLengthPaintTables*4, L)
		}

		item.paintTables = make([]PaintTable, arrayLengthPaintTables) // allocation guarded by the previous check
		for i := range item.paintTables {
			offset := int(binary.BigEndian.Uint32(src[4+i*4:]))
			// ignore null offsets
			if offset == 0 {
				continue
			}

			if L := len(src); L < offset {
				return item, 0, fmt.Errorf("reading LayerList: "+"EOF: expected length: %d, got %d", offset, L)
			}

			var err error
			item.paintTables[i], _, err = parsePaintTableN(src[offset:], 0)
			if err != nil {
				return item, 0, fmt.Errorf("reading LayerList: %s", err)
			}
		}
		n += arrayLengthPaintTables * 4
	}
	return item, n, nil
}

func ParsePaintColrGlyph(src []byte) (PaintColrGlyph, int, error) {
	var item PaintColrGlyph
	n := 0
	if L := len(src); L < 3 {
		return item, 0, fmt.Errorf("reading PaintColrGlyph: "+"EOF: expected length: 3, got %d", L)
	}
	item.mustParse(src)
	n += 3
	return item, n, nil
}

func ParsePaintColrLayers(src []byte) (PaintColrLayers, int, error) {
	var item PaintColrLayers
	n := 0
	if L := len(src); L < 6 {
		return item, 0, fmt.Errorf("reading PaintColrLayers: "+"EOF: expected length: 6, got %d", L)
	}
	item.mustParse(src)
	n += 6
	return item, n, nil
}

func ParsePaintComposite(src []byte, depth int) (PaintComposite, int, error) {
	var item PaintComposite
	n := 0
	if L := len(src); L < 8 {
		return item, 0, fmt.Errorf("reading PaintComposite: "+"EOF: expected length: 8, got %d", L)
	}
	_ = src[7] // early bound checking
	item.format = src[0]
	offsetSourcePaint := int(readUint24(src[1:]))
	item.CompositeMode = CompositeMode(src[4])
	offsetBackdropPaint := int(readUint24(src[5:]))
	n += 8

	{
		if offsetSourcePaint != 0 { // ignore null offset
			if L := len(src); L < offsetSourcePaint {
				return item, 0, fmt.Errorf("reading PaintComposite: "+"EOF: expected length: %d, got %d", offsetSourcePaint, L)
			}

			var (
				err  error
				read int
			)
			item.SourcePaint, read, err = parsePaintTableN(src[offsetSourcePaint:], depth+1)
			if err != nil {
				return item, 0, fmt.Errorf("reading PaintComposite: %s", err)
			}
			offsetSourcePaint += read
		}
	}
	{
		if offsetBackdropPaint != 0 { // ignore null offset
			if L := len(src); L < offsetBackdropPaint {
				return item, 0, fmt.Errorf("reading PaintComposite: "+"EOF: expected length: %d, got %d", offsetBackdropPaint, L)
			}

			var (
				err  error
				read int
			)
			item.BackdropPaint, read, err = parsePaintTableN(src[offsetBackdropPaint:], depth+1)
			if err != nil {
				return item, 0, fmt.Errorf("reading PaintComposite: %s", err)
			}
			offsetBackdropPaint += read
		}
	}
	return item, n, nil
}

func ParsePaintGlyph(src []byte, depth int) (PaintGlyph, int, error) {
	var item PaintGlyph
	n := 0
	if L := len(src); L < 6 {
		return item, 0, fmt.Errorf("reading PaintGlyph: "+"EOF: expected length: 6, got %d", L)
	}
	_ = src[5] // early bound checking
	item.format = src[0]
	offsetPaint := int(readUint24(src[1:]))
	item.GlyphID = binary.BigEndian.Uint16(src[4:])
	n += 6

	{
		if offsetPaint != 0 { // ignore null offset
			if L := len(src); L < offsetPaint {
				return item, 0, fmt.Errorf("reading PaintGlyph: "+"EOF: expected length: %d, got %d", offsetPaint, L)
			}

			var (
				err  error
				read int
			)
			item.Paint, read, err = parsePaintTableN(src[offsetPaint:], depth+1)
			if err != nil {
				return item, 0, fmt.Errorf("reading PaintGlyph: %s", err)
			}
			offsetPaint += read
		}
	}
	return item, n, nil
}

func ParsePaintLinearGradient(src []byte) (PaintLinearGradient, int, error) {
	var item PaintLinearGradient
	n := 0
	if L := len(src); L < 16 {
		return item, 0, fmt.Errorf("reading PaintLinearGradient: "+"EOF: expected length: 16, got %d", L)
	}
	_ = src[15] // early bound checking
	item.format = src[0]
	offsetColorLine := int(readUint24(src[1:]))
	item.X0 = int16(binary.BigEndian.Uint16(src[4:]))
	item.Y0 = int16(binary.BigEndian.Uint16(src[6:]))
	item.X1 = int16(binary.BigEndian.Uint16(src[8:]))
	item.Y1 = int16(binary.BigEndian.Uint16(src[10:]))
	item.X2 = int16(binary.BigEndian.Uint16(src[12:]))
	item.Y2 = int16(binary.BigEndian.Uint16(src[14:]))
	n += 16

	{
		if offsetColorLine != 0 { // ignore null offset
			if L := len(src); L < offsetColorLine {
				return item, 0, fmt.Errorf("reading PaintLinearGradient: "+"EOF: expected length: %d, got %d", offsetColorLine, L)
			}

			var err error
			item.ColorLine, _, err = ParseColorLine(src[offsetColorLine:])
			if err != nil {
				return item, 0, fmt.Errorf("reading PaintLinearGradient: %s", err)
			}

		}
	}
	return item, n, nil
}

func ParsePaintRadialGradient(src []byte) (PaintRadialGradient, int, error) {
	var item PaintRadialGradient
	n := 0
	if L := len(src); L < 16 {
		return item, 0, fmt.Errorf("reading PaintRadialGradient: "+"EOF: expected length: 16, got %d", L)
	}
	_ = src[15] // early bound checking
	item.format = src[0]
	offsetColorLine := int(readUint24(src[1:]))
	item.X0 = int16(binary.BigEndian.Uint16(src[4:]))
	item.Y0 = int16(binary.BigEndian.Uint16(src[6:]))
	item.Radius0 = binary.BigEndian.Uint16(src[8:])
	item.X1 = int16(binary.BigEndian.Uint16(src[10:]))
	item.Y1 = int16(binary.BigEndian.Uint16(src[12:]))
	item.Radius1 = binary.BigEndian.Uint16(src[14:])
	n += 16

	{
		if offsetColorLine != 0 { // ignore null offset
			if L := len(src); L < offsetColorLine {
				return item, 0, fmt.Errorf("reading PaintRadialGradient: "+"EOF: expected length: %d, got %d", offsetColorLine, L)
			}

			var err error
			item.ColorLine, _, err = ParseColorLine(src[offsetColorLine:])
			if err != nil {
				return item, 0, fmt.Errorf("reading PaintRadialGradient: %s", err)
			}

		}
	}
	return item, n, nil
}

func ParsePaintRotate(src []byte, depth int) (PaintRotate, int, error) {
	var item PaintRotate
	n := 0
	if L := len(src); L < 6 {
		return item, 0, fmt.Errorf("reading PaintRotate: "+"EOF: expected length: 6, got %d", L)
	}
	_ = src[5] // early bound checking
	item.format = src[0]
	offsetPaint := int(readUint24(src[1:]))
	item.Angle = Coord(binary.BigEndian.Uint16(src[4:]))
	n += 6

	{
		if offsetPaint != 0 { // ignore null offset
			if L := len(src); L < offsetPaint {
				return item, 0, fmt.Errorf("reading PaintRotate: "+"EOF: expected length: %d, got %d", offsetPaint, L)
			}

			var (
				err  error
				read int
			)
			item.Paint, read, err = parsePaintTableN(src[offsetPaint:], depth+1)
			if err != nil {
				return item, 0, fmt.Errorf("reading PaintRotate: %s", err)
			}
			offsetPaint += read
		}
	}
	return item, n, nil
}

func ParsePaintRotateAroundCenter(src []byte, depth int) (PaintRotateAroundCenter, int, error) {
	var item PaintRotateAroundCenter
	n := 0
	if L := len(src); L < 10 {
		return item, 0, fmt.Errorf("reading PaintRotateAroundCenter: "+"EOF: expected length: 10, got %d", L)
	}
	_ = src[9] // early bound checking
	item.format = src[0]
	offsetPaint := int(readUint24(src[1:]))
	item.Angle = Coord(binary.BigEndian.Uint16(src[4:]))
	item.CenterX = int16(binary.BigEndian.Uint16(src[6:]))
	item.CenterY = int16(binary.BigEndian.Uint16(src[8:]))
	n += 10

	{
		if offsetPaint != 0 { // ignore null offset
			if L := len(src); L < offsetPaint {
				return item, 0, fmt.Errorf("reading PaintRotateAroundCenter: "+"EOF: expected length: %d, got %d", offsetPaint, L)
			}

			var (
				err  error
				read int
			)
			item.Paint, read, err = parsePaintTableN(src[offsetPaint:], depth+1)
			if err != nil {
				return item, 0, fmt.Errorf("reading PaintRotateAroundCenter: %s", err)
			}
			offsetPaint += read
		}
	}
	return item, n, nil
}

func ParsePaintScale(src []byte, depth int) (PaintScale, int, error) {
	var item PaintScale
	n := 0
	if L := len(src); L < 8 {
		return item, 0, fmt.Errorf("reading PaintScale: "+"EOF: expected length: 8, got %d", L)
	}
	_ = src[7] // early bound checking
	item.format = src[0]
	offsetPaint := int(readUint24(src[1:]))
	item.ScaleX = Coord(binary.BigEndian.Uint16(src[4:]))
	item.ScaleY = Coord(binary.BigEndian.Uint16(src[6:]))
	n += 8

	{
		if offsetPaint != 0 { // ignore null offset
			if L := len(src); L < offsetPaint {
				return item, 0, fmt.Errorf("reading PaintScale: "+"EOF: expected length: %d, got %d", offsetPaint, L)
			}

			var (
				err  error
				read int
			)
			item.Paint, read, err = parsePaintTableN(src[offsetPaint:], depth+1)
			if err != nil {
				return item, 0, fmt.Errorf("reading PaintScale: %s", err)
			}
			offsetPaint += read
		}
	}
	return item, n, nil
}

func ParsePaintScaleAroundCenter(src []byte, depth int) (PaintScaleAroundCenter, int, error) {
	var item PaintScaleAroundCenter
	n := 0
	if L := len(src); L < 12 {
		return item, 0, fmt.Errorf("reading PaintScaleAroundCenter: "+"EOF: expected length: 12, got %d", L)
	}
	_ = src[11] // early bound checking
	item.format = src[0]
	offsetPaint := int(readUint24(src[1:]))
	item.ScaleX = Coord(binary.BigEndian.Uint16(src[4:]))
	item.ScaleY = Coord(binary.BigEndian.Uint16(src[6:]))
	item.CenterX = int16(binary.BigEndian.Uint16(src[8:]))
	item.CenterY = int16(binary.BigEndian.Uint16(src[10:]))
	n += 12

	{
		if offsetPaint != 0 { // ignore null offset
			if L := len(src); L < offsetPaint {
				return item, 0, fmt.Errorf("reading PaintScaleAroundCenter: "+"EOF: expected length: %d, got %d", offsetPaint, L)
			}

			var (
				err  error
				read int
			)
			item.Paint, read, err = parsePaintTableN(src[offsetPaint:], depth+1)
			if err != nil {
				return item, 0, fmt.Errorf("reading PaintScaleAroundCenter: %s", err)
			}
			offsetPaint += read
		}
	}
	return item, n, nil
}

func ParsePaintScaleUniform(src []byte, depth int) (PaintScaleUniform, int, error) {
	var item PaintScaleUniform
	n := 0
	if L := len(src); L < 6 {
		return item, 0, fmt.Errorf("reading PaintScaleUniform: "+"EOF: expected length: 6, got %d", L)
	}
	_ = src[5] // early bound checking
	item.format = src[0]
	offsetPaint := int(readUint24(src[1:]))
	item.Scale = Coord(binary.BigEndian.Uint16(src[4:]))
	n += 6

	{
		if offsetPaint != 0 { // ignore null offset
			if L := len(src); L < offsetPaint {
				return item, 0, fmt.Errorf("reading PaintScaleUniform: "+"EOF: expected length: %d, got %d", offsetPaint, L)
			}

			var (
				err  error
				read int
			)
			item.Paint, read, err = parsePaintTableN(src[offsetPaint:], depth+1)
			if err != nil {
				return item, 0, fmt.Errorf("reading PaintScaleUniform: %s", err)
			}
			offsetPaint += read
		}
	}
	return item, n, nil
}

func ParsePaintScaleUniformAroundCenter(src []byte, depth int) (PaintScaleUniformAroundCenter, int, error) {
	var item PaintScaleUniformAroundCenter
	n := 0
	if L := len(src); L < 10 {
		return item, 0, fmt.Errorf("reading PaintScaleUniformAroundCenter: "+"EOF: expected length: 10, got %d", L)
	}
	_ = src[9] // early bound checking
	item.format = src[0]
	offsetPaint := int(readUint24(src[1:]))
	item.Scale = Coord(binary.BigEndian.Uint16(src[4:]))
	item.CenterX = int16(binary.BigEndian.Uint16(src[6:]))
	item.CenterY = int16(binary.BigEndian.Uint16(src[8:]))
	n += 10

	{
		if offsetPaint != 0 { // ignore null offset
			if L := len(src); L < offsetPaint {
				return item, 0, fmt.Errorf("reading PaintScaleUniformAroundCenter: "+"EOF: expected length: %d, got %d", offsetPaint, L)
			}

			var (
				err  error
				read int
			)
			item.Paint, read, err = parsePaintTableN(src[offsetPaint:], depth+1)
			if err != nil {
				return item, 0, fmt.Errorf("reading PaintScaleUniformAroundCenter: %s", err)
			}
			offsetPaint += read
		}
	}
	return item, n, nil
}

func ParsePaintSkew(src []byte, depth int) (PaintSkew, int, error) {
	var item PaintSkew
	n := 0
	if L := len(src); L < 8 {
		return item, 0, fmt.Errorf("reading PaintSkew: "+"EOF: expected length: 8, got %d", L)
	}
	_ = src[7] // early bound checking
	item.format = src[0]
	offsetPaint := int(readUint24(src[1:]))
	item.XSkewAngle = Coord(binary.BigEndian.Uint16(src[4:]))
	item.YSkewAngle = Coord(binary.BigEndian.Uint16(src[6:]))
	n += 8

	{
		if offsetPaint != 0 { // ignore null offset
			if L := len(src); L < offsetPaint {
				return item, 0, fmt.Errorf("reading PaintSkew: "+"EOF: expected length: %d, got %d", offsetPaint, L)
			}

			var (
				err  error
				read int
			)
			item.Paint, read, err = parsePaintTableN(src[offsetPaint:], depth+1)
			if err != nil {
				return item, 0, fmt.Errorf("reading PaintSkew: %s", err)
			}
			offsetPaint += read
		}
	}
	return item, n, nil
}

func ParsePaintSkewAroundCenter(src []byte, depth int) (PaintSkewAroundCenter, int, error) {
	var item PaintSkewAroundCenter
	n := 0
	if L := len(src); L < 12 {
		return item, 0, fmt.Errorf("reading PaintSkewAroundCenter: "+"EOF: expected length: 12, got %d", L)
	}
	_ = src[11] // early bound checking
	item.format = src[0]
	offsetPaint := int(readUint24(src[1:]))
	item.XSkewAngle = Coord(binary.BigEndian.Uint16(src[4:]))
	item.YSkewAngle = Coord(binary.BigEndian.Uint16(src[6:]))
	item.CenterX = int16(binary.BigEndian.Uint16(src[8:]))
	item.CenterY = int16(binary.BigEndian.Uint16(src[10:]))
	n += 12

	{
		if offsetPaint != 0 { // ignore null offset
			if L := len(src); L < offsetPaint {
				return item, 0, fmt.Errorf("reading PaintSkewAroundCenter: "+"EOF: expected length: %d, got %d", offsetPaint, L)
			}

			var (
				err  error
				read int
			)
			item.Paint, read, err = parsePaintTableN(src[offsetPaint:], depth+1)
			if err != nil {
				return item, 0, fmt.Errorf("reading PaintSkewAroundCenter: %s", err)
			}
			offsetPaint += read
		}
	}
	return item, n, nil
}

func ParsePaintSolid(src []byte) (PaintSolid, int, error) {
	var item PaintSolid
	n := 0
	if L := len(src); L < 5 {
		return item, 0, fmt.Errorf("reading PaintSolid: "+"EOF: expected length: 5, got %d", L)
	}
	item.mustParse(src)
	n += 5
	return item, n, nil
}

func ParsePaintSweepGradient(src []byte) (PaintSweepGradient, int, error) {
	var item PaintSweepGradient
	n := 0
	if L := len(src); L < 12 {
		return item, 0, fmt.Errorf("reading PaintSweepGradient: "+"EOF: expected length: 12, got %d", L)
	}
	_ = src[11] // early bound checking
	item.format = src[0]
	offsetColorLine := int(readUint24(src[1:]))
	item.CenterX = int16(binary.BigEndian.Uint16(src[4:]))
	item.CenterY = int16(binary.BigEndian.Uint16(src[6:]))
	item.StartAngle = Coord(binary.BigEndian.Uint16(src[8:]))
	item.EndAngle = Coord(binary.BigEndian.Uint16(src[10:]))
	n += 12

	{
		if offsetColorLine != 0 { // ignore null offset
			if L := len(src); L < offsetColorLine {
				return item, 0, fmt.Errorf("reading PaintSweepGradient: "+"EOF: expected length: %d, got %d", offsetColorLine, L)
			}

			var err error
			item.ColorLine, _, err = ParseColorLine(src[offsetColorLine:])
			if err != nil {
				return item, 0, fmt.Errorf("reading PaintSweepGradient: %s", err)
			}

		}
	}
	return item, n, nil
}

func ParsePaintTable(src []byte) (PaintTable, int, error) {
	return parsePaintTableN(src, 0)
}

// parsePaintTableN carries the recursion depth for the fail-closed nesting cap (RFC 0036 M1).
func parsePaintTableN(src []byte, depth int) (PaintTable, int, error) {
	var item PaintTable

	if depth > MaxPaintParseDepth {
		return item, 0, fmt.Errorf("reading PaintTable: nested paint depth %d exceeds cap %d", depth, MaxPaintParseDepth)
	}
	if L := len(src); L < 1 {
		return item, 0, fmt.Errorf("reading PaintTable: "+"EOF: expected length: 1, got %d", L)
	}
	format := byte(src[0])
	var (
		read int
		err  error
	)
	switch format {
	case 11:
		item, read, err = ParsePaintColrGlyph(src[0:])
	case 1:
		item, read, err = ParsePaintColrLayers(src[0:])
	case 32:
		item, read, err = ParsePaintComposite(src[0:], depth)
	case 10:
		item, read, err = ParsePaintGlyph(src[0:], depth)
	case 4:
		item, read, err = ParsePaintLinearGradient(src[0:])
	case 6:
		item, read, err = ParsePaintRadialGradient(src[0:])
	case 24:
		item, read, err = ParsePaintRotate(src[0:], depth)
	case 26:
		item, read, err = ParsePaintRotateAroundCenter(src[0:], depth)
	case 16:
		item, read, err = ParsePaintScale(src[0:], depth)
	case 18:
		item, read, err = ParsePaintScaleAroundCenter(src[0:], depth)
	case 20:
		item, read, err = ParsePaintScaleUniform(src[0:], depth)
	case 22:
		item, read, err = ParsePaintScaleUniformAroundCenter(src[0:], depth)
	case 28:
		item, read, err = ParsePaintSkew(src[0:], depth)
	case 30:
		item, read, err = ParsePaintSkewAroundCenter(src[0:], depth)
	case 2:
		item, read, err = ParsePaintSolid(src[0:])
	case 8:
		item, read, err = ParsePaintSweepGradient(src[0:])
	case 12:
		item, read, err = ParsePaintTransform(src[0:], depth)
	case 14:
		item, read, err = ParsePaintTranslate(src[0:], depth)
	case 5:
		item, read, err = ParsePaintVarLinearGradient(src[0:])
	case 7:
		item, read, err = ParsePaintVarRadialGradient(src[0:])
	case 25:
		item, read, err = ParsePaintVarRotate(src[0:], depth)
	case 27:
		item, read, err = ParsePaintVarRotateAroundCenter(src[0:], depth)
	case 17:
		item, read, err = ParsePaintVarScale(src[0:], depth)
	case 19:
		item, read, err = ParsePaintVarScaleAroundCenter(src[0:], depth)
	case 21:
		item, read, err = ParsePaintVarScaleUniform(src[0:], depth)
	case 23:
		item, read, err = ParsePaintVarScaleUniformAroundCenter(src[0:], depth)
	case 29:
		item, read, err = ParsePaintVarSkew(src[0:], depth)
	case 31:
		item, read, err = ParsePaintVarSkewAroundCenter(src[0:], depth)
	case 3:
		item, read, err = ParsePaintVarSolid(src[0:])
	case 9:
		item, read, err = ParsePaintVarSweepGradient(src[0:])
	case 13:
		item, read, err = ParsePaintVarTransform(src[0:], depth)
	case 15:
		item, read, err = ParsePaintVarTranslate(src[0:], depth)
	default:
		err = fmt.Errorf("unsupported PaintTable format %d", format)
	}
	if err != nil {
		return item, 0, fmt.Errorf("reading PaintTable: %s", err)
	}

	return item, read, nil
}

func ParsePaintTransform(src []byte, depth int) (PaintTransform, int, error) {
	var item PaintTransform
	n := 0
	if L := len(src); L < 7 {
		return item, 0, fmt.Errorf("reading PaintTransform: "+"EOF: expected length: 7, got %d", L)
	}
	_ = src[6] // early bound checking
	item.format = src[0]
	offsetPaint := int(readUint24(src[1:]))
	offsetTransform := int(readUint24(src[4:]))
	n += 7

	{
		if offsetPaint != 0 { // ignore null offset
			if L := len(src); L < offsetPaint {
				return item, 0, fmt.Errorf("reading PaintTransform: "+"EOF: expected length: %d, got %d", offsetPaint, L)
			}

			var (
				err  error
				read int
			)
			item.Paint, read, err = parsePaintTableN(src[offsetPaint:], depth+1)
			if err != nil {
				return item, 0, fmt.Errorf("reading PaintTransform: %s", err)
			}
			offsetPaint += read
		}
	}
	{
		if offsetTransform != 0 { // ignore null offset
			if L := len(src); L < offsetTransform {
				return item, 0, fmt.Errorf("reading PaintTransform: "+"EOF: expected length: %d, got %d", offsetTransform, L)
			}

			var err error
			item.Transform, _, err = ParseAffine2x3(src[offsetTransform:])
			if err != nil {
				return item, 0, fmt.Errorf("reading PaintTransform: %s", err)
			}

		}
	}
	return item, n, nil
}

func ParsePaintTranslate(src []byte, depth int) (PaintTranslate, int, error) {
	var item PaintTranslate
	n := 0
	if L := len(src); L < 8 {
		return item, 0, fmt.Errorf("reading PaintTranslate: "+"EOF: expected length: 8, got %d", L)
	}
	_ = src[7] // early bound checking
	item.format = src[0]
	offsetPaint := int(readUint24(src[1:]))
	item.Dx = int16(binary.BigEndian.Uint16(src[4:]))
	item.Dy = int16(binary.BigEndian.Uint16(src[6:]))
	n += 8

	{
		if offsetPaint != 0 { // ignore null offset
			if L := len(src); L < offsetPaint {
				return item, 0, fmt.Errorf("reading PaintTranslate: "+"EOF: expected length: %d, got %d", offsetPaint, L)
			}

			var (
				err  error
				read int
			)
			item.Paint, read, err = parsePaintTableN(src[offsetPaint:], depth+1)
			if err != nil {
				return item, 0, fmt.Errorf("reading PaintTranslate: %s", err)
			}
			offsetPaint += read
		}
	}
	return item, n, nil
}

func ParsePaintVarLinearGradient(src []byte) (PaintVarLinearGradient, int, error) {
	var item PaintVarLinearGradient
	n := 0
	if L := len(src); L < 20 {
		return item, 0, fmt.Errorf("reading PaintVarLinearGradient: "+"EOF: expected length: 20, got %d", L)
	}
	_ = src[19] // early bound checking
	item.format = src[0]
	offsetColorLine := int(readUint24(src[1:]))
	item.X0 = int16(binary.BigEndian.Uint16(src[4:]))
	item.Y0 = int16(binary.BigEndian.Uint16(src[6:]))
	item.X1 = int16(binary.BigEndian.Uint16(src[8:]))
	item.Y1 = int16(binary.BigEndian.Uint16(src[10:]))
	item.X2 = int16(binary.BigEndian.Uint16(src[12:]))
	item.Y2 = int16(binary.BigEndian.Uint16(src[14:]))
	item.VarIndexBase = binary.BigEndian.Uint32(src[16:])
	n += 20

	{
		if offsetColorLine != 0 { // ignore null offset
			if L := len(src); L < offsetColorLine {
				return item, 0, fmt.Errorf("reading PaintVarLinearGradient: "+"EOF: expected length: %d, got %d", offsetColorLine, L)
			}

			var err error
			item.ColorLine, _, err = ParseVarColorLine(src[offsetColorLine:])
			if err != nil {
				return item, 0, fmt.Errorf("reading PaintVarLinearGradient: %s", err)
			}

		}
	}
	return item, n, nil
}

func ParsePaintVarRadialGradient(src []byte) (PaintVarRadialGradient, int, error) {
	var item PaintVarRadialGradient
	n := 0
	if L := len(src); L < 20 {
		return item, 0, fmt.Errorf("reading PaintVarRadialGradient: "+"EOF: expected length: 20, got %d", L)
	}
	_ = src[19] // early bound checking
	item.format = src[0]
	offsetColorLine := int(readUint24(src[1:]))
	item.X0 = int16(binary.BigEndian.Uint16(src[4:]))
	item.Y0 = int16(binary.BigEndian.Uint16(src[6:]))
	item.Radius0 = binary.BigEndian.Uint16(src[8:])
	item.X1 = int16(binary.BigEndian.Uint16(src[10:]))
	item.Y1 = int16(binary.BigEndian.Uint16(src[12:]))
	item.Radius1 = binary.BigEndian.Uint16(src[14:])
	item.VarIndexBase = binary.BigEndian.Uint32(src[16:])
	n += 20

	{
		if offsetColorLine != 0 { // ignore null offset
			if L := len(src); L < offsetColorLine {
				return item, 0, fmt.Errorf("reading PaintVarRadialGradient: "+"EOF: expected length: %d, got %d", offsetColorLine, L)
			}

			var err error
			item.ColorLine, _, err = ParseVarColorLine(src[offsetColorLine:])
			if err != nil {
				return item, 0, fmt.Errorf("reading PaintVarRadialGradient: %s", err)
			}

		}
	}
	return item, n, nil
}

func ParsePaintVarRotate(src []byte, depth int) (PaintVarRotate, int, error) {
	var item PaintVarRotate
	n := 0
	if L := len(src); L < 10 {
		return item, 0, fmt.Errorf("reading PaintVarRotate: "+"EOF: expected length: 10, got %d", L)
	}
	_ = src[9] // early bound checking
	item.format = src[0]
	offsetPaint := int(readUint24(src[1:]))
	item.Angle = Coord(binary.BigEndian.Uint16(src[4:]))
	item.VarIndexBase = binary.BigEndian.Uint32(src[6:])
	n += 10

	{
		if offsetPaint != 0 { // ignore null offset
			if L := len(src); L < offsetPaint {
				return item, 0, fmt.Errorf("reading PaintVarRotate: "+"EOF: expected length: %d, got %d", offsetPaint, L)
			}

			var (
				err  error
				read int
			)
			item.Paint, read, err = parsePaintTableN(src[offsetPaint:], depth+1)
			if err != nil {
				return item, 0, fmt.Errorf("reading PaintVarRotate: %s", err)
			}
			offsetPaint += read
		}
	}
	return item, n, nil
}

func ParsePaintVarRotateAroundCenter(src []byte, depth int) (PaintVarRotateAroundCenter, int, error) {
	var item PaintVarRotateAroundCenter
	n := 0
	if L := len(src); L < 14 {
		return item, 0, fmt.Errorf("reading PaintVarRotateAroundCenter: "+"EOF: expected length: 14, got %d", L)
	}
	_ = src[13] // early bound checking
	item.format = src[0]
	offsetPaint := int(readUint24(src[1:]))
	item.Angle = Coord(binary.BigEndian.Uint16(src[4:]))
	item.CenterX = int16(binary.BigEndian.Uint16(src[6:]))
	item.CenterY = int16(binary.BigEndian.Uint16(src[8:]))
	item.VarIndexBase = binary.BigEndian.Uint32(src[10:])
	n += 14

	{
		if offsetPaint != 0 { // ignore null offset
			if L := len(src); L < offsetPaint {
				return item, 0, fmt.Errorf("reading PaintVarRotateAroundCenter: "+"EOF: expected length: %d, got %d", offsetPaint, L)
			}

			var (
				err  error
				read int
			)
			item.Paint, read, err = parsePaintTableN(src[offsetPaint:], depth+1)
			if err != nil {
				return item, 0, fmt.Errorf("reading PaintVarRotateAroundCenter: %s", err)
			}
			offsetPaint += read
		}
	}
	return item, n, nil
}

func ParsePaintVarScale(src []byte, depth int) (PaintVarScale, int, error) {
	var item PaintVarScale
	n := 0
	if L := len(src); L < 12 {
		return item, 0, fmt.Errorf("reading PaintVarScale: "+"EOF: expected length: 12, got %d", L)
	}
	_ = src[11] // early bound checking
	item.format = src[0]
	offsetPaint := int(readUint24(src[1:]))
	item.ScaleX = Coord(binary.BigEndian.Uint16(src[4:]))
	item.ScaleY = Coord(binary.BigEndian.Uint16(src[6:]))
	item.VarIndexBase = binary.BigEndian.Uint32(src[8:])
	n += 12

	{
		if offsetPaint != 0 { // ignore null offset
			if L := len(src); L < offsetPaint {
				return item, 0, fmt.Errorf("reading PaintVarScale: "+"EOF: expected length: %d, got %d", offsetPaint, L)
			}

			var (
				err  error
				read int
			)
			item.Paint, read, err = parsePaintTableN(src[offsetPaint:], depth+1)
			if err != nil {
				return item, 0, fmt.Errorf("reading PaintVarScale: %s", err)
			}
			offsetPaint += read
		}
	}
	return item, n, nil
}

func ParsePaintVarScaleAroundCenter(src []byte, depth int) (PaintVarScaleAroundCenter, int, error) {
	var item PaintVarScaleAroundCenter
	n := 0
	if L := len(src); L < 16 {
		return item, 0, fmt.Errorf("reading PaintVarScaleAroundCenter: "+"EOF: expected length: 16, got %d", L)
	}
	_ = src[15] // early bound checking
	item.format = src[0]
	offsetPaint := int(readUint24(src[1:]))
	item.ScaleX = Coord(binary.BigEndian.Uint16(src[4:]))
	item.ScaleY = Coord(binary.BigEndian.Uint16(src[6:]))
	item.CenterX = int16(binary.BigEndian.Uint16(src[8:]))
	item.CenterY = int16(binary.BigEndian.Uint16(src[10:]))
	item.VarIndexBase = binary.BigEndian.Uint32(src[12:])
	n += 16

	{
		if offsetPaint != 0 { // ignore null offset
			if L := len(src); L < offsetPaint {
				return item, 0, fmt.Errorf("reading PaintVarScaleAroundCenter: "+"EOF: expected length: %d, got %d", offsetPaint, L)
			}

			var (
				err  error
				read int
			)
			item.Paint, read, err = parsePaintTableN(src[offsetPaint:], depth+1)
			if err != nil {
				return item, 0, fmt.Errorf("reading PaintVarScaleAroundCenter: %s", err)
			}
			offsetPaint += read
		}
	}
	return item, n, nil
}

func ParsePaintVarScaleUniform(src []byte, depth int) (PaintVarScaleUniform, int, error) {
	var item PaintVarScaleUniform
	n := 0
	if L := len(src); L < 10 {
		return item, 0, fmt.Errorf("reading PaintVarScaleUniform: "+"EOF: expected length: 10, got %d", L)
	}
	_ = src[9] // early bound checking
	item.format = src[0]
	offsetPaint := int(readUint24(src[1:]))
	item.Scale = Coord(binary.BigEndian.Uint16(src[4:]))
	item.VarIndexBase = binary.BigEndian.Uint32(src[6:])
	n += 10

	{
		if offsetPaint != 0 { // ignore null offset
			if L := len(src); L < offsetPaint {
				return item, 0, fmt.Errorf("reading PaintVarScaleUniform: "+"EOF: expected length: %d, got %d", offsetPaint, L)
			}

			var (
				err  error
				read int
			)
			item.Paint, read, err = parsePaintTableN(src[offsetPaint:], depth+1)
			if err != nil {
				return item, 0, fmt.Errorf("reading PaintVarScaleUniform: %s", err)
			}
			offsetPaint += read
		}
	}
	return item, n, nil
}

func ParsePaintVarScaleUniformAroundCenter(src []byte, depth int) (PaintVarScaleUniformAroundCenter, int, error) {
	var item PaintVarScaleUniformAroundCenter
	n := 0
	if L := len(src); L < 14 {
		return item, 0, fmt.Errorf("reading PaintVarScaleUniformAroundCenter: "+"EOF: expected length: 14, got %d", L)
	}
	_ = src[13] // early bound checking
	item.format = src[0]
	offsetPaint := int(readUint24(src[1:]))
	item.Scale = Coord(binary.BigEndian.Uint16(src[4:]))
	item.CenterX = int16(binary.BigEndian.Uint16(src[6:]))
	item.CenterY = int16(binary.BigEndian.Uint16(src[8:]))
	item.VarIndexBase = binary.BigEndian.Uint32(src[10:])
	n += 14

	{
		if offsetPaint != 0 { // ignore null offset
			if L := len(src); L < offsetPaint {
				return item, 0, fmt.Errorf("reading PaintVarScaleUniformAroundCenter: "+"EOF: expected length: %d, got %d", offsetPaint, L)
			}

			var (
				err  error
				read int
			)
			item.Paint, read, err = parsePaintTableN(src[offsetPaint:], depth+1)
			if err != nil {
				return item, 0, fmt.Errorf("reading PaintVarScaleUniformAroundCenter: %s", err)
			}
			offsetPaint += read
		}
	}
	return item, n, nil
}

func ParsePaintVarSkew(src []byte, depth int) (PaintVarSkew, int, error) {
	var item PaintVarSkew
	n := 0
	if L := len(src); L < 12 {
		return item, 0, fmt.Errorf("reading PaintVarSkew: "+"EOF: expected length: 12, got %d", L)
	}
	_ = src[11] // early bound checking
	item.format = src[0]
	offsetPaint := int(readUint24(src[1:]))
	item.XSkewAngle = Coord(binary.BigEndian.Uint16(src[4:]))
	item.YSkewAngle = Coord(binary.BigEndian.Uint16(src[6:]))
	item.VarIndexBase = binary.BigEndian.Uint32(src[8:])
	n += 12

	{
		if offsetPaint != 0 { // ignore null offset
			if L := len(src); L < offsetPaint {
				return item, 0, fmt.Errorf("reading PaintVarSkew: "+"EOF: expected length: %d, got %d", offsetPaint, L)
			}

			var (
				err  error
				read int
			)
			item.Paint, read, err = parsePaintTableN(src[offsetPaint:], depth+1)
			if err != nil {
				return item, 0, fmt.Errorf("reading PaintVarSkew: %s", err)
			}
			offsetPaint += read
		}
	}
	return item, n, nil
}

func ParsePaintVarSkewAroundCenter(src []byte, depth int) (PaintVarSkewAroundCenter, int, error) {
	var item PaintVarSkewAroundCenter
	n := 0
	if L := len(src); L < 16 {
		return item, 0, fmt.Errorf("reading PaintVarSkewAroundCenter: "+"EOF: expected length: 16, got %d", L)
	}
	_ = src[15] // early bound checking
	item.format = src[0]
	offsetPaint := int(readUint24(src[1:]))
	item.XSkewAngle = Coord(binary.BigEndian.Uint16(src[4:]))
	item.YSkewAngle = Coord(binary.BigEndian.Uint16(src[6:]))
	item.CenterX = int16(binary.BigEndian.Uint16(src[8:]))
	item.CenterY = int16(binary.BigEndian.Uint16(src[10:]))
	item.VarIndexBase = binary.BigEndian.Uint32(src[12:])
	n += 16

	{
		if offsetPaint != 0 { // ignore null offset
			if L := len(src); L < offsetPaint {
				return item, 0, fmt.Errorf("reading PaintVarSkewAroundCenter: "+"EOF: expected length: %d, got %d", offsetPaint, L)
			}

			var (
				err  error
				read int
			)
			item.Paint, read, err = parsePaintTableN(src[offsetPaint:], depth+1)
			if err != nil {
				return item, 0, fmt.Errorf("reading PaintVarSkewAroundCenter: %s", err)
			}
			offsetPaint += read
		}
	}
	return item, n, nil
}

func ParsePaintVarSolid(src []byte) (PaintVarSolid, int, error) {
	var item PaintVarSolid
	n := 0
	if L := len(src); L < 9 {
		return item, 0, fmt.Errorf("reading PaintVarSolid: "+"EOF: expected length: 9, got %d", L)
	}
	item.mustParse(src)
	n += 9
	return item, n, nil
}

func ParsePaintVarSweepGradient(src []byte) (PaintVarSweepGradient, int, error) {
	var item PaintVarSweepGradient
	n := 0
	if L := len(src); L < 16 {
		return item, 0, fmt.Errorf("reading PaintVarSweepGradient: "+"EOF: expected length: 16, got %d", L)
	}
	_ = src[15] // early bound checking
	item.format = src[0]
	offsetColorLine := int(readUint24(src[1:]))
	item.CenterX = int16(binary.BigEndian.Uint16(src[4:]))
	item.CenterY = int16(binary.BigEndian.Uint16(src[6:]))
	item.StartAngle = Coord(binary.BigEndian.Uint16(src[8:]))
	item.EndAngle = Coord(binary.BigEndian.Uint16(src[10:]))
	item.VarIndexBase = binary.BigEndian.Uint32(src[12:])
	n += 16

	{
		if offsetColorLine != 0 { // ignore null offset
			if L := len(src); L < offsetColorLine {
				return item, 0, fmt.Errorf("reading PaintVarSweepGradient: "+"EOF: expected length: %d, got %d", offsetColorLine, L)
			}

			var err error
			item.ColorLine, _, err = ParseVarColorLine(src[offsetColorLine:])
			if err != nil {
				return item, 0, fmt.Errorf("reading PaintVarSweepGradient: %s", err)
			}

		}
	}
	return item, n, nil
}

func ParsePaintVarTransform(src []byte, depth int) (PaintVarTransform, int, error) {
	var item PaintVarTransform
	n := 0
	if L := len(src); L < 7 {
		return item, 0, fmt.Errorf("reading PaintVarTransform: "+"EOF: expected length: 7, got %d", L)
	}
	_ = src[6] // early bound checking
	item.format = src[0]
	offsetPaint := int(readUint24(src[1:]))
	offsetTransform := int(readUint24(src[4:]))
	n += 7

	{
		if offsetPaint != 0 { // ignore null offset
			if L := len(src); L < offsetPaint {
				return item, 0, fmt.Errorf("reading PaintVarTransform: "+"EOF: expected length: %d, got %d", offsetPaint, L)
			}

			var (
				err  error
				read int
			)
			item.Paint, read, err = parsePaintTableN(src[offsetPaint:], depth+1)
			if err != nil {
				return item, 0, fmt.Errorf("reading PaintVarTransform: %s", err)
			}
			offsetPaint += read
		}
	}
	{
		if offsetTransform != 0 { // ignore null offset
			if L := len(src); L < offsetTransform {
				return item, 0, fmt.Errorf("reading PaintVarTransform: "+"EOF: expected length: %d, got %d", offsetTransform, L)
			}

			var err error
			item.Transform, _, err = ParseVarAffine2x3(src[offsetTransform:])
			if err != nil {
				return item, 0, fmt.Errorf("reading PaintVarTransform: %s", err)
			}

		}
	}
	return item, n, nil
}

func ParsePaintVarTranslate(src []byte, depth int) (PaintVarTranslate, int, error) {
	var item PaintVarTranslate
	n := 0
	if L := len(src); L < 12 {
		return item, 0, fmt.Errorf("reading PaintVarTranslate: "+"EOF: expected length: 12, got %d", L)
	}
	_ = src[11] // early bound checking
	item.format = src[0]
	offsetPaint := int(readUint24(src[1:]))
	item.Dx = int16(binary.BigEndian.Uint16(src[4:]))
	item.Dy = int16(binary.BigEndian.Uint16(src[6:]))
	item.VarIndexBase = binary.BigEndian.Uint32(src[8:])
	n += 12

	{
		if offsetPaint != 0 { // ignore null offset
			if L := len(src); L < offsetPaint {
				return item, 0, fmt.Errorf("reading PaintVarTranslate: "+"EOF: expected length: %d, got %d", offsetPaint, L)
			}

			var (
				err  error
				read int
			)
			item.Paint, read, err = parsePaintTableN(src[offsetPaint:], depth+1)
			if err != nil {
				return item, 0, fmt.Errorf("reading PaintVarTranslate: %s", err)
			}
			offsetPaint += read
		}
	}
	return item, n, nil
}

func ParseVarAffine2x3(src []byte) (VarAffine2x3, int, error) {
	var item VarAffine2x3
	n := 0
	if L := len(src); L < 28 {
		return item, 0, fmt.Errorf("reading VarAffine2x3: "+"EOF: expected length: 28, got %d", L)
	}
	item.mustParse(src)
	n += 28
	return item, n, nil
}

func ParseVarColorLine(src []byte) (VarColorLine, int, error) {
	var item VarColorLine
	n := 0
	if L := len(src); L < 3 {
		return item, 0, fmt.Errorf("reading VarColorLine: "+"EOF: expected length: 3, got %d", L)
	}
	_ = src[2] // early bound checking
	item.Extend = Extend(src[0])
	arrayLengthColorStops := int(binary.BigEndian.Uint16(src[1:]))
	n += 3

	{

		if L := len(src); L < 3+arrayLengthColorStops*10 {
			return item, 0, fmt.Errorf("reading VarColorLine: "+"EOF: expected length: %d, got %d", 3+arrayLengthColorStops*10, L)
		}

		item.ColorStops = make([]VarColorStop, arrayLengthColorStops) // allocation guarded by the previous check
		for i := range item.ColorStops {
			item.ColorStops[i].mustParse(src[3+i*10:])
		}
		n += arrayLengthColorStops * 10
	}
	return item, n, nil
}

func (item *VarAffine2x3) mustParse(src []byte) {
	_ = src[27] // early bound checking
	item.Xx = Float1616FromUint(binary.BigEndian.Uint32(src[0:]))
	item.Yx = Float1616FromUint(binary.BigEndian.Uint32(src[4:]))
	item.Xy = Float1616FromUint(binary.BigEndian.Uint32(src[8:]))
	item.Yy = Float1616FromUint(binary.BigEndian.Uint32(src[12:]))
	item.Dx = Float1616FromUint(binary.BigEndian.Uint32(src[16:]))
	item.Dy = Float1616FromUint(binary.BigEndian.Uint32(src[20:]))
	item.VarIndexBase = binary.BigEndian.Uint32(src[24:])
}

func (item *VarColorStop) mustParse(src []byte) {
	_ = src[9] // early bound checking
	item.StopOffset = Coord(binary.BigEndian.Uint16(src[0:]))
	item.PaletteIndex = binary.BigEndian.Uint16(src[2:])
	item.Alpha = Coord(binary.BigEndian.Uint16(src[4:]))
	item.VarIndexBase = binary.BigEndian.Uint32(src[6:])
}

func (item *baseGlyph) mustParse(src []byte) {
	_ = src[5] // early bound checking
	item.GlyphID = binary.BigEndian.Uint16(src[0:])
	item.FirstLayerIndex = binary.BigEndian.Uint16(src[2:])
	item.NumLayers = binary.BigEndian.Uint16(src[4:])
}

func parseBaseGlyphList(src []byte) (baseGlyphList, int, error) {
	var item baseGlyphList
	n := 0
	if L := len(src); L < 4 {
		return item, 0, fmt.Errorf("reading baseGlyphList: "+"EOF: expected length: 4, got %d", L)
	}
	arrayLengthPaintRecords := int(binary.BigEndian.Uint32(src[0:]))
	n += 4

	{

		offset := 4
		for range arrayLengthPaintRecords {
			elem, read, err := parseBaseGlyphPaintRecord(src[offset:], src)
			if err != nil {
				return item, 0, fmt.Errorf("reading baseGlyphList: %s", err)
			}
			item.paintRecords = append(item.paintRecords, elem)
			offset += read
		}
		n = offset
	}
	return item, n, nil
}

func parseBaseGlyphPaintRecord(src []byte, parentSrc []byte) (baseGlyphPaintRecord, int, error) {
	var item baseGlyphPaintRecord
	n := 0
	if L := len(src); L < 6 {
		return item, 0, fmt.Errorf("reading baseGlyphPaintRecord: "+"EOF: expected length: 6, got %d", L)
	}
	_ = src[5] // early bound checking
	item.GlyphID = binary.BigEndian.Uint16(src[0:])
	offsetPaint := int(binary.BigEndian.Uint32(src[2:]))
	n += 6

	{
		if offsetPaint != 0 { // ignore null offset
			if L := len(parentSrc); L < offsetPaint {
				return item, 0, fmt.Errorf("reading baseGlyphPaintRecord: "+"EOF: expected length: %d, got %d", offsetPaint, L)
			}

			var (
				err  error
				read int
			)
			item.Paint, read, err = parsePaintTableN(parentSrc[offsetPaint:], 0)
			if err != nil {
				return item, 0, fmt.Errorf("reading baseGlyphPaintRecord: %s", err)
			}
			offsetPaint += read
		}
	}
	return item, n, nil
}

func parseColr0(src []byte) (colr0, int, error) {
	var item colr0
	n := 0
	if L := len(src); L < 14 {
		return item, 0, fmt.Errorf("reading colr0: "+"EOF: expected length: 14, got %d", L)
	}
	_ = src[13] // early bound checking
	item.Version = binary.BigEndian.Uint16(src[0:])
	item.numBaseGlyphRecords = binary.BigEndian.Uint16(src[2:])
	offsetBaseGlyphRecords := int(binary.BigEndian.Uint32(src[4:]))
	offsetLayerRecords := int(binary.BigEndian.Uint32(src[8:]))
	item.numLayerRecords = binary.BigEndian.Uint16(src[12:])
	n += 14

	{
		if offsetBaseGlyphRecords != 0 { // ignore null offset
			if L := len(src); L < offsetBaseGlyphRecords {
				return item, 0, fmt.Errorf("reading colr0: "+"EOF: expected length: %d, got %d", offsetBaseGlyphRecords, L)
			}

			arrayLength := int(item.numBaseGlyphRecords)

			if L := len(src); L < offsetBaseGlyphRecords+arrayLength*6 {
				return item, 0, fmt.Errorf("reading colr0: "+"EOF: expected length: %d, got %d", offsetBaseGlyphRecords+arrayLength*6, L)
			}

			item.baseGlyphRecords = make([]baseGlyph, arrayLength) // allocation guarded by the previous check
			for i := range item.baseGlyphRecords {
				item.baseGlyphRecords[i].mustParse(src[offsetBaseGlyphRecords+i*6:])
			}
			offsetBaseGlyphRecords += arrayLength * 6
		}
	}
	{
		if offsetLayerRecords != 0 { // ignore null offset
			if L := len(src); L < offsetLayerRecords {
				return item, 0, fmt.Errorf("reading colr0: "+"EOF: expected length: %d, got %d", offsetLayerRecords, L)
			}

			arrayLength := int(item.numLayerRecords)

			if L := len(src); L < offsetLayerRecords+arrayLength*4 {
				return item, 0, fmt.Errorf("reading colr0: "+"EOF: expected length: %d, got %d", offsetLayerRecords+arrayLength*4, L)
			}

			item.layerRecords = make([]Layer, arrayLength) // allocation guarded by the previous check
			for i := range item.layerRecords {
				item.layerRecords[i].mustParse(src[offsetLayerRecords+i*4:])
			}
			offsetLayerRecords += arrayLength * 4
		}
	}
	return item, n, nil
}

// --- leaf owns the seam below: the RFC 0036 §3 surface over the copied reader ---

// ClipBoxFor is the y-up arrow over ClipList.Search: the base glyph's clip rectangle in font units.
func (cl *Table) ClipBoxFor(gid uint16) (xMin, yMin, xMax, yMax float64, ok bool) {
	if cl == nil {
		return 0, 0, 0, 0, false
	}
	box, found := cl.ClipList.Search(gid)
	if !found {
		return 0, 0, 0, 0, false
	}
	switch b := box.(type) {
	case ClipBoxFormat1:
		return float64(b.XMin), float64(b.YMin), float64(b.XMax), float64(b.YMax), true
	case ClipBoxFormat2:
		return float64(b.XMin), float64(b.YMin), float64(b.XMax), float64(b.YMax), true
	}
	return 0, 0, 0, 0, false
}

// LayerPaints resolves a PaintColrLayers window into its child paint tables (error on out-of-bounds).
func (cl *Table) LayerPaints(p PaintColrLayers) ([]PaintTable, error) {
	return cl.LayerList.Resolve(p)
}
