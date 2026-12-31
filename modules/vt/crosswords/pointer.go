package crosswords

import (
	"strings"

	"github.com/antgroup/hugescm/modules/vt/grid"
)

// PointerShape is an OSC 22 mouse pointer shape named after CSS cursor values.
type PointerShape uint8

const (
	PointerShapeDefault PointerShape = iota
	PointerShapeText
	PointerShapePointer
	PointerShapeHelp
	PointerShapeWait
	PointerShapeProgress
	PointerShapeCrosshair
	PointerShapeCell
	PointerShapeVerticalText
	PointerShapeMove
	PointerShapeEResize
	PointerShapeNEResize
	PointerShapeNWResize
	PointerShapeNResize
	PointerShapeSEResize
	PointerShapeSWResize
	PointerShapeSResize
	PointerShapeWResize
	PointerShapeEWResize
	PointerShapeNSResize
	PointerShapeNESWResize
	PointerShapeNWSEResize
	PointerShapeZoomIn
	PointerShapeZoomOut
	PointerShapeAlias
	PointerShapeCopy
	PointerShapeNotAllowed
	PointerShapeNoDrop
	PointerShapeGrab
	PointerShapeGrabbing
)

type pointerShapeInfo struct {
	shape PointerShape
	name  string
}

var pointerShapeTable = [...]pointerShapeInfo{
	{PointerShapeDefault, "default"},
	{PointerShapeText, "text"},
	{PointerShapePointer, "pointer"},
	{PointerShapeHelp, "help"},
	{PointerShapeWait, "wait"},
	{PointerShapeProgress, "progress"},
	{PointerShapeCrosshair, "crosshair"},
	{PointerShapeCell, "cell"},
	{PointerShapeVerticalText, "vertical-text"},
	{PointerShapeMove, "move"},
	{PointerShapeEResize, "e-resize"},
	{PointerShapeNEResize, "ne-resize"},
	{PointerShapeNWResize, "nw-resize"},
	{PointerShapeNResize, "n-resize"},
	{PointerShapeSEResize, "se-resize"},
	{PointerShapeSWResize, "sw-resize"},
	{PointerShapeSResize, "s-resize"},
	{PointerShapeWResize, "w-resize"},
	{PointerShapeEWResize, "ew-resize"},
	{PointerShapeNSResize, "ns-resize"},
	{PointerShapeNESWResize, "nesw-resize"},
	{PointerShapeNWSEResize, "nwse-resize"},
	{PointerShapeZoomIn, "zoom-in"},
	{PointerShapeZoomOut, "zoom-out"},
	{PointerShapeAlias, "alias"},
	{PointerShapeCopy, "copy"},
	{PointerShapeNotAllowed, "not-allowed"},
	{PointerShapeNoDrop, "no-drop"},
	{PointerShapeGrab, "grab"},
	{PointerShapeGrabbing, "grabbing"},
}

// CSSName returns the protocol name of the shape.
func (p PointerShape) CSSName() string {
	if int(p) < len(pointerShapeTable) && pointerShapeTable[p].shape == p {
		return pointerShapeTable[p].name
	}
	return pointerShapeTable[0].name
}

var pointerShapeAliases = map[string]PointerShape{
	"default": PointerShapeDefault, "left_ptr": PointerShapeDefault, "arrow": PointerShapeDefault,
	"text": PointerShapeText, "xterm": PointerShapeText, "ibeam": PointerShapeText, "beam": PointerShapeText,
	"pointer": PointerShapePointer, "pointing_hand": PointerShapePointer, "hand2": PointerShapePointer, "hand": PointerShapePointer,
	"help": PointerShapeHelp, "question_arrow": PointerShapeHelp, "whats_this": PointerShapeHelp,
	"wait": PointerShapeWait, "clock": PointerShapeWait, "watch": PointerShapeWait,
	"progress": PointerShapeProgress, "half-busy": PointerShapeProgress, "left_ptr_watch": PointerShapeProgress,
	"crosshair": PointerShapeCrosshair, "tcross": PointerShapeCrosshair,
	"cell": PointerShapeCell, "plus": PointerShapeCell, "cross": PointerShapeCell,
	"vertical-text": PointerShapeVerticalText,
	"move":          PointerShapeMove, "fleur": PointerShapeMove, "pointer-move": PointerShapeMove,
	"e-resize": PointerShapeEResize, "right_side": PointerShapeEResize,
	"ne-resize": PointerShapeNEResize, "top_right_corner": PointerShapeNEResize,
	"nw-resize": PointerShapeNWResize, "top_left_corner": PointerShapeNWResize,
	"n-resize": PointerShapeNResize, "top_side": PointerShapeNResize,
	"se-resize": PointerShapeSEResize, "bottom_right_corner": PointerShapeSEResize,
	"sw-resize": PointerShapeSWResize, "bottom_left_corner": PointerShapeSWResize,
	"s-resize": PointerShapeSResize, "bottom_side": PointerShapeSResize,
	"w-resize": PointerShapeWResize, "left_side": PointerShapeWResize,
	"ew-resize": PointerShapeEWResize, "sb_h_double_arrow": PointerShapeEWResize, "split_h": PointerShapeEWResize,
	"ns-resize": PointerShapeNSResize, "sb_v_double_arrow": PointerShapeNSResize, "split_v": PointerShapeNSResize,
	"nesw-resize": PointerShapeNESWResize, "size_bdiag": PointerShapeNESWResize, "size-bdiag": PointerShapeNESWResize,
	"nwse-resize": PointerShapeNWSEResize, "size_fdiag": PointerShapeNWSEResize, "size-fdiag": PointerShapeNWSEResize,
	"zoom-in": PointerShapeZoomIn, "zoom_in": PointerShapeZoomIn,
	"zoom-out": PointerShapeZoomOut, "zoom_out": PointerShapeZoomOut,
	"alias": PointerShapeAlias, "dnd-link": PointerShapeAlias,
	"copy": PointerShapeCopy, "dnd-copy": PointerShapeCopy,
	"not-allowed": PointerShapeNotAllowed, "forbidden": PointerShapeNotAllowed, "crossed_circle": PointerShapeNotAllowed,
	"no-drop": PointerShapeNoDrop, "dnd-no-drop": PointerShapeNoDrop,
	"grab": PointerShapeGrab, "openhand": PointerShapeGrab, "hand1": PointerShapeGrab,
	"grabbing": PointerShapeGrabbing, "closedhand": PointerShapeGrabbing, "dnd-none": PointerShapeGrabbing,
}

var pointerQuerySupported = map[string]bool{
	"default": true, "arrow": true, "beam": true, "text": true, "pointer": true, "hand": true,
	"help": true, "wait": true, "progress": true, "crosshair": true, "cell": true,
	"vertical-text": true, "move": true, "e-resize": true, "ne-resize": true, "nw-resize": true,
	"n-resize": true, "se-resize": true, "sw-resize": true, "s-resize": true, "w-resize": true,
	"ew-resize": true, "ns-resize": true, "nesw-resize": true, "nwse-resize": true,
	"zoom-in": true, "zoom-out": true, "alias": true, "copy": true, "not-allowed": true,
	"no-drop": true, "grab": true, "grabbing": true,
}

// PointerShapeFromName parses a CSS or X11/toolkit alias name.
func PointerShapeFromName(name string) (PointerShape, bool) {
	shape, ok := pointerShapeAliases[name]
	return shape, ok
}

type pointerDefaults struct {
	defaultShape PointerShape
	grabbedShape PointerShape
}

type pointerEntry struct {
	shape PointerShape
	set   bool
}

type pointerStack struct {
	stack []pointerEntry
}

const pointerStackMaxDepth = 15

func (s *pointerStack) current() (PointerShape, bool) {
	if len(s.stack) == 0 {
		return 0, false
	}
	top := s.stack[len(s.stack)-1]
	return top.shape, top.set
}

func (s *pointerStack) change(op byte, name string) {
	shape, ok := PointerShapeFromName(name)
	if !ok && name != "" {
		return
	}
	entry := pointerEntry{shape: shape, set: ok}
	if op == '=' {
		if len(s.stack) == 0 {
			s.stack = append(s.stack, entry)
			return
		}
		s.stack[len(s.stack)-1] = entry
		return
	}
	if len(s.stack) >= pointerStackMaxDepth {
		copy(s.stack, s.stack[1:])
		s.stack = s.stack[:len(s.stack)-1]
	}
	s.stack = append(s.stack, entry)
}

func (s *pointerStack) query(rest string, defaults pointerDefaults) string {
	names := strings.Split(rest, ",")
	answers := make([]string, len(names))
	for i, name := range names {
		switch {
		case pointerQuerySupported[name]:
			answers[i] = "1"
		case name == "__default__":
			answers[i] = defaults.defaultShape.CSSName()
		case name == "__grabbed__":
			answers[i] = defaults.grabbedShape.CSSName()
		case name == "__current__":
			if shape, ok := s.current(); ok {
				answers[i] = shape.CSSName()
			} else {
				answers[i] = "0"
			}
		default:
			answers[i] = "0"
		}
	}
	return strings.Join(answers, ",")
}

func (t *Crosswords) pointerStackForActive() *pointerStack {
	if t.pointers == nil {
		t.pointers = make(map[grid.Page]*pointerStack)
	}
	page := t.activePage
	if page != grid.PageAlt {
		page = grid.PageMain
	}
	s := t.pointers[page]
	if s == nil {
		s = &pointerStack{}
		t.pointers[page] = s
	}
	return s
}

func (t *Crosswords) pointerDefaultsForQuery() pointerDefaults {
	d := pointerDefaults{defaultShape: PointerShapeText, grabbedShape: PointerShapeDefault}
	if t.pointerConfigured {
		d.defaultShape = t.pointerDefaultShape
		d.grabbedShape = t.pointerGrabbedShape
	}
	return d
}

// SetPointerDefaults sets the shapes a query reports for __default__ and __grabbed__.
func (t *Crosswords) SetPointerDefaults(defaultShape, grabbedShape PointerShape) {
	t.pointerConfigured = true
	t.pointerDefaultShape = defaultShape
	t.pointerGrabbedShape = grabbedShape
}

// PointerShape returns the active screen's current shape or the configured default.
func (t *Crosswords) PointerShape() PointerShape {
	if shape, ok := t.pointerStackForActive().current(); ok {
		return shape
	}
	return t.pointerDefaultsForQuery().defaultShape
}

func (t *Crosswords) handlePointerOSC(payload []byte, terminator string) {
	text := lossyString(payload)
	op := byte('=')
	rest := text
	if len(text) > 0 {
		switch text[0] {
		case '=', '>', '<', '?':
			op, rest = text[0], text[1:]
		}
	}
	stack := t.pointerStackForActive()
	switch op {
	case '=', '>':
		for name := range strings.SplitSeq(rest, ",") {
			if name == "" && op == '>' {
				continue
			}
			stack.change(op, name)
		}
		shape := t.PointerShape()
		t.delegate.OnPointerShape(shape)
	case '<':
		if len(stack.stack) > 0 {
			stack.stack = stack.stack[:len(stack.stack)-1]
		}
		t.delegate.OnPointerShape(t.PointerShape())
	default:
		list := stack.query(rest, t.pointerDefaultsForQuery())
		t.writePTY([]byte("\x1b]22;" + list + terminator))
	}
}
