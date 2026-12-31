package crosswords

import (
	"github.com/antgroup/hugescm/modules/vt/grid"
	"github.com/antgroup/hugescm/modules/vt/parser"
)

type attrKind uint8

const (
	attrReset attrKind = iota
	attrBold
	attrDim
	attrItalic
	attrUnderline
	attrDoubleUnderline
	attrUndercurl
	attrDottedUnderline
	attrDashedUnderline
	attrBlinkSlow
	attrBlinkFast
	attrReverse
	attrHidden
	attrStrike
	attrCancelBold
	attrCancelBoldDim
	attrCancelItalic
	attrCancelUnderline
	attrCancelBlink
	attrCancelReverse
	attrCancelHidden
	attrCancelStrike
)

// applySGR decodes a CSI m parameter list in place over the params ITERATOR (each Next = one ';'-group): the 38/48/58 color streams lazily consume the FOLLOWING groups, and the loop resumes exactly where the color stopped — the re-entry contract pinned in parseSGRColor. Bold→bright color replacement is renderer-side.
func (t *Crosswords) applySGR(it *parser.ParamsIter) {
	if plain, ok := it.Flat(); ok {
		if len(plain) == 0 {
			t.sgrReset()
			return
		}
		if len(plain) == 1 && plain[0] == 0 {
			st := t.grid.PenStyleForUpdate()
			if *st != (grid.Style{}) {
				sgrClear(st)
				t.grid.MarkPenDirty()
			}
			return
		}
		st := t.grid.PenStyleForUpdate()
		applySGRFlat(st, plain)
		t.grid.MarkPenDirty()
		return
	}
	if it.Remaining() == 0 {
		t.sgrReset()
		return
	}
	st := t.grid.PenStyleForUpdate()
	applySGRParams(st, it)
	t.grid.MarkPenDirty()
}

// applySGRParams folds the whole parameter list into st; the 38/48/58 streams consume following groups.
func applySGRParams(st *grid.Style, it *parser.ParamsIter) {
	for {
		g, ok := it.Next()
		if !ok {
			return
		}
		if len(g) == 0 {
			continue
		}
		first := g[0]
		// Dispatch on first; the extended underline (4) and color (38/48/58) forms do their own len checks, so a 1-element [4] still maps to Underline.
		switch first {
		case 0:
			if len(g) == 1 {
				sgrClear(st)
			}
		case 1:
			sgrApplyAttr(st, attrBold)
		case 2:
			sgrApplyAttr(st, attrDim)
		case 3:
			sgrApplyAttr(st, attrItalic)
		case 4:
			switch {
			case len(g) >= 2 && g[1] == 0:
				sgrApplyAttr(st, attrCancelUnderline)
			case len(g) >= 2 && g[1] == 2:
				sgrApplyAttr(st, attrDoubleUnderline)
			case len(g) >= 2 && g[1] == 3:
				sgrApplyAttr(st, attrUndercurl)
			case len(g) >= 2 && g[1] == 4:
				sgrApplyAttr(st, attrDottedUnderline)
			case len(g) >= 2 && g[1] == 5:
				sgrApplyAttr(st, attrDashedUnderline)
			default:
				// [4] alone, or [4, other] → plain underline.
				sgrApplyAttr(st, attrUnderline)
			}
		case 5:
			sgrApplyAttr(st, attrBlinkSlow)
		case 6:
			sgrApplyAttr(st, attrBlinkFast)
		case 7:
			sgrApplyAttr(st, attrReverse)
		case 8:
			sgrApplyAttr(st, attrHidden)
		case 9:
			sgrApplyAttr(st, attrStrike)
		case 21:
			sgrApplyAttr(st, attrCancelBold)
		case 22:
			sgrApplyAttr(st, attrCancelBoldDim)
		case 23:
			sgrApplyAttr(st, attrCancelItalic)
		case 24:
			sgrApplyAttr(st, attrCancelUnderline)
		case 25:
			sgrApplyAttr(st, attrCancelBlink)
		case 27:
			sgrApplyAttr(st, attrCancelReverse)
		case 28:
			sgrApplyAttr(st, attrCancelHidden)
		case 29:
			sgrApplyAttr(st, attrCancelStrike)
		case 38:
			if len(g) == 1 {
				if c, ok := parseSGRColor(it); ok {
					st.FG = c
				}
			} else if c, ok := handleColonRGB(g[1:]); ok {
				st.FG = c
			}
		case 39:
			st.FG = grid.Color(0) // default foreground
		case 48:
			if len(g) == 1 {
				if c, ok := parseSGRColor(it); ok {
					st.BG = c
				}
			} else if c, ok := handleColonRGB(g[1:]); ok {
				st.BG = c
			}
		case 49:
			st.BG = grid.Color(0) // default background
		case 58:
			if len(g) == 1 {
				if c, ok := parseSGRColor(it); ok {
					st.UnderlineColor = c
				}
			} else if c, ok := handleColonRGB(g[1:]); ok {
				st.UnderlineColor = c
			}
		case 59:
			st.UnderlineColor = grid.Color(0) // clear underline color
		default:
			switch {
			case first >= 30 && first <= 37:
				st.FG = namedColorSGR(first - 30)
			case first >= 40 && first <= 47:
				st.BG = namedColorSGR(first - 40)
			case first >= 90 && first <= 97:
				st.FG = namedColorSGRLight(first - 90)
			case first >= 100 && first <= 107:
				st.BG = namedColorSGRLight(first - 100)
			}
		}
	}
}

// parseSGRColor parses the 38/48/58 semicolon-form color stream: 2 → Spec(r,g,b) (3 more), 5 → Indexed(idx) (1 more), else None.
func parseSGRColor(it *parser.ParamsIter) (grid.Color, bool) {
	kind, ok := nextSGRParam(it)
	if !ok {
		return grid.Color(0), false
	}
	switch kind {
	case 2:
		// Spec(r,g,b): fetch+convert each component in turn, returning at the first absent/over-255 WITHOUT fetching the rest — unfetched components must stay in the stream so the SGR loop resumes mid-stream (e.g. `38;2;300;1m` drops the color and parses `;1` as Bold).
		r, ok := nextSGRParam(it)
		if !ok || r > 0xFF {
			return grid.Color(0), false
		}
		gv, ok := nextSGRParam(it)
		if !ok || gv > 0xFF {
			return grid.Color(0), false
		}
		b, ok := nextSGRParam(it)
		if !ok || b > 0xFF {
			return grid.Color(0), false
		}
		return grid.RGBColor(byte(r), byte(gv), byte(b)), true
	case 5:
		// Indexed(idx): the index is consumed even when >255 (so trailing params re-enter the SGR loop) but the color is dropped — fg/bg/underline-color unchanged, NOT mod-256.
		idx, ok := nextSGRParam(it)
		if !ok || idx > 0xFF {
			return grid.Color(0), false
		}
		return grid.IndexedColor(byte(idx)), true
	}
	return grid.Color(0), false
}

// nextSGRParam consumes one ';'-group and returns its first subparam.
func nextSGRParam(it *parser.ParamsIter) (uint16, bool) {
	g, ok := it.Next()
	if !ok || len(g) == 0 {
		return 0, false
	}
	return g[0], true
}

// handleColonRGB parses a 38:2:… / 38:5:… colon-form subparameter list; the slice holds the subparams after the 38/48/58 lead (e.g. [2,255,0,255], [2,0,255,0,255] with a colorspace id, or [5,42]).
func handleColonRGB(subs []uint16) (grid.Color, bool) {
	if len(subs) == 0 {
		return grid.Color(0), false
	}
	rgbStart := 1
	if len(subs) > 4 {
		rgbStart = 2 // a colorspace id sits at [1]; skip it
	}
	switch subs[0] {
	case 2:
		if len(subs)-rgbStart < 3 {
			return grid.Color(0), false
		}
		r, g, b := subs[rgbStart], subs[rgbStart+1], subs[rgbStart+2]
		if r > 0xFF || g > 0xFF || b > 0xFF {
			return grid.Color(0), false
		}
		return grid.RGBColor(byte(r), byte(g), byte(b)), true
	case 5:
		if len(subs)-rgbStart < 1 {
			return grid.Color(0), false
		}
		idx := subs[rgbStart]
		if idx > 0xFF {
			return grid.Color(0), false
		}
		return grid.IndexedColor(byte(idx)), true
	}
	return grid.Color(0), false
}

// namedColorSGR maps SGR 30..37 / 40..47 base offset 0..7 → the named ANSI color (Black..White).
func namedColorSGR(base uint16) grid.Color {
	var n grid.NamedColor
	switch base {
	case 0:
		n = grid.NamedBlack
	case 1:
		n = grid.NamedRed
	case 2:
		n = grid.NamedGreen
	case 3:
		n = grid.NamedYellow
	case 4:
		n = grid.NamedBlue
	case 5:
		n = grid.NamedMagenta
	case 6:
		n = grid.NamedCyan
	case 7:
		n = grid.NamedWhite
	}
	return grid.NamedColorOf(n)
}

// namedColorSGRLight maps SGR 90..97 / 100..107 (the bright set) → the bright named color.
func namedColorSGRLight(base uint16) grid.Color {
	c := namedColorSGR(base)
	return grid.NamedColorOf(c.Named().ToLight())
}

// penStyle reads the live SGR pen value (lazy-pen schema: field reads, no table traffic — the template's id may lag until the next writes sync it).
func (t *Crosswords) penStyle() grid.Style {
	return t.grid.PenStyle()
}

// sgrReset clears the pen's SGR state to defaults via a masked clear (Style carries no markers — hyperlink lives on the template Cell — so masked and full replace are equivalent).
func (t *Crosswords) sgrReset() {
	st := t.grid.PenStyleForUpdate()
	if *st == (grid.Style{}) {
		return
	}
	sgrClear(st)
	t.grid.MarkPenDirty()
}

// sgrClear resets the SGR-owned fields of st; other Style bits survive.
func sgrClear(st *grid.Style) {
	st.FG = grid.Color(0)
	st.BG = grid.Color(0)
	st.UnderlineColor = grid.Color(0)
	st.Flags &^= grid.SgrFlagsMask()
}

// sgrAttrOps maps each non-color SGR attribute to its flag clear/set masks.
var sgrAttrOps = [...]struct{ set, clear grid.CellFlags }{
	attrBold:            {set: grid.FlagBold},
	attrDim:             {set: grid.FlagDim},
	attrItalic:          {set: grid.FlagItalic},
	attrUnderline:       {set: grid.FlagUnderline, clear: grid.AllUnderlinesMask()},
	attrDoubleUnderline: {set: grid.FlagDoubleUnderline, clear: grid.AllUnderlinesMask()},
	attrUndercurl:       {set: grid.FlagUndercurl, clear: grid.AllUnderlinesMask()},
	attrDottedUnderline: {set: grid.FlagDottedUnderline, clear: grid.AllUnderlinesMask()},
	attrDashedUnderline: {set: grid.FlagDashedUnderline, clear: grid.AllUnderlinesMask()},
	attrReverse:         {set: grid.FlagInverse},
	attrHidden:          {set: grid.FlagHide},
	attrStrike:          {set: grid.FlagStrikeout},
	attrCancelBold:      {clear: grid.FlagBold},
	attrCancelBoldDim:   {clear: grid.FlagBold | grid.FlagDim},
	attrCancelItalic:    {clear: grid.FlagItalic},
	attrCancelUnderline: {clear: grid.AllUnderlinesMask()},
	attrCancelReverse:   {clear: grid.FlagInverse},
	attrCancelHidden:    {clear: grid.FlagHide},
	attrCancelStrike:    {clear: grid.FlagStrikeout},
}

// sgrApplyAttr applies a non-color SGR attribute to st.
func sgrApplyAttr(st *grid.Style, kind attrKind) {
	op := sgrAttrOps[kind]
	st.Flags = (st.Flags &^ op.clear) | op.set
}

// applySGRFlat folds a semicolon-only parameter list; the 38/48/58 streams consume following values in place.
func applySGRFlat(st *grid.Style, vals []uint16) {
	for i := 0; i < len(vals); i++ {
		first := vals[i]
		switch first {
		case 0:
			sgrClear(st)
		case 1:
			sgrApplyAttr(st, attrBold)
		case 2:
			sgrApplyAttr(st, attrDim)
		case 3:
			sgrApplyAttr(st, attrItalic)
		case 4:
			sgrApplyAttr(st, attrUnderline)
		case 5:
			sgrApplyAttr(st, attrBlinkSlow)
		case 6:
			sgrApplyAttr(st, attrBlinkFast)
		case 7:
			sgrApplyAttr(st, attrReverse)
		case 8:
			sgrApplyAttr(st, attrHidden)
		case 9:
			sgrApplyAttr(st, attrStrike)
		case 21:
			sgrApplyAttr(st, attrCancelBold)
		case 22:
			sgrApplyAttr(st, attrCancelBoldDim)
		case 23:
			sgrApplyAttr(st, attrCancelItalic)
		case 24:
			sgrApplyAttr(st, attrCancelUnderline)
		case 25:
			sgrApplyAttr(st, attrCancelBlink)
		case 27:
			sgrApplyAttr(st, attrCancelReverse)
		case 28:
			sgrApplyAttr(st, attrCancelHidden)
		case 29:
			sgrApplyAttr(st, attrCancelStrike)
		case 38:
			c, n, ok := parseSGRColorFlat(vals[i+1:])
			i += n
			if ok {
				st.FG = c
			}
		case 39:
			st.FG = grid.Color(0)
		case 48:
			c, n, ok := parseSGRColorFlat(vals[i+1:])
			i += n
			if ok {
				st.BG = c
			}
		case 49:
			st.BG = grid.Color(0)
		case 58:
			c, n, ok := parseSGRColorFlat(vals[i+1:])
			i += n
			if ok {
				st.UnderlineColor = c
			}
		case 59:
			st.UnderlineColor = grid.Color(0)
		default:
			switch {
			case first >= 30 && first <= 37:
				st.FG = namedColorSGR(first - 30)
			case first >= 40 && first <= 47:
				st.BG = namedColorSGR(first - 40)
			case first >= 90 && first <= 97:
				st.FG = namedColorSGRLight(first - 90)
			case first >= 100 && first <= 107:
				st.BG = namedColorSGRLight(first - 100)
			}
		}
	}
}

// parseSGRColorFlat mirrors parseSGRColor over flat values; n is how many values after the lead were consumed.
func parseSGRColorFlat(vals []uint16) (grid.Color, int, bool) {
	if len(vals) == 0 {
		return grid.Color(0), 0, false
	}
	switch vals[0] {
	case 2:
		if len(vals) >= 4 {
			r, g, b := vals[1], vals[2], vals[3]
			if r|g|b <= 0xFF {
				return grid.RGBColor(byte(r), byte(g), byte(b)), 4, true
			}
		}
		return parseSGRColorFlatEdge(vals)
	case 5:
		if len(vals) >= 2 && vals[1] <= 0xFF {
			return grid.IndexedColor(byte(vals[1])), 2, true
		}
		return parseSGRColorFlatEdge(vals)
	}
	return grid.Color(0), 1, false
}

func parseSGRColorFlatEdge(vals []uint16) (grid.Color, int, bool) {
	switch vals[0] {
	case 2:
		if len(vals) < 2 {
			return grid.Color(0), 1, false
		}
		r := vals[1]
		if r > 0xFF {
			return grid.Color(0), 2, false
		}
		if len(vals) < 3 {
			return grid.Color(0), 2, false
		}
		g := vals[2]
		if g > 0xFF {
			return grid.Color(0), 3, false
		}
		if len(vals) < 4 {
			return grid.Color(0), 3, false
		}
		b := vals[3]
		if b > 0xFF {
			return grid.Color(0), 4, false
		}
		return grid.RGBColor(byte(r), byte(g), byte(b)), 4, true
	case 5:
		if len(vals) < 2 {
			return grid.Color(0), 1, false
		}
		idx := vals[1]
		if idx > 0xFF {
			return grid.Color(0), 2, false
		}
		return grid.IndexedColor(byte(idx)), 2, true
	}
	return grid.Color(0), 1, false
}
