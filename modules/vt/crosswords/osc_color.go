// The xterm special (OSC 5, reset 105) + dynamic (OSC 10..19, reset 113..119) color families, plus the OSC 4 256..260 special aliases and OSC 21 kitty names: set stores, queries reply mirroring the request, reset clears; one RGB grammar (X11 names refused for xterm OSCs), strict decimal indices, a bad token ends set/query keeping the valid prefix, reset lists skip bad tokens, an empty reset body resets the whole family. Deliberately above ghostty's parse-and-drop: every kind kept, queries answered, resets applied.

package crosswords

import (
	"bytes"

	"github.com/antgroup/hugescm/modules/vt/grid"
)

// specialColorSlots is the width of the special/dynamic override table — one slot per [SpecialColor]; a nil slot defers to the host theme, and the array lives by value on [Crosswords] so nothing allocates lazily.
const specialColorSlots = int(SpecialSecondTransparentBackground) + 1

// SpecialColor is the xterm special + dynamic color family — the program-settable colors OUTSIDE the 256-color palette. 10/11/12 stay in the per-grid palette (the three colors the grid resolves); the host decides what the pointer/tektronix/kitty-only colors mean and maps the highlight pair onto the selection overlay.
type SpecialColor uint8

const (
	// xterm's special attribute colors (OSC 5;0..4, reset via OSC 105).
	SpecialBold      SpecialColor = iota // the bold-attribute foreground
	SpecialUnderline                     // the underline-attribute foreground
	SpecialBlink
	SpecialReverse
	SpecialItalic
)

const (
	// The three dynamic colors the grid resolves already live in the per-grid palette (OSC 10/11/12), so their set/query/reset keeps riding setColor/dynamicColorSequence — the kinds here keep the OSC code arithmetic one contiguous family.
	SpecialForeground SpecialColor = 5 // OSC 10
	SpecialBackground SpecialColor = 6 // OSC 11
	SpecialCursor     SpecialColor = 7 // OSC 12

	// Stored + read back here; the host decides what a mouse/tektronix/highlight color means.
	SpecialMouseForeground     SpecialColor = 8  // OSC 13 — mouse/pointer FG
	SpecialMouseBackground     SpecialColor = 9  // OSC 14 — mouse/pointer BG
	SpecialTekForeground       SpecialColor = 10 // OSC 15 — Tektronix FG
	SpecialTekBackground       SpecialColor = 11 // OSC 16 — Tektronix BG
	SpecialHighlightBackground SpecialColor = 12 // OSC 17 — selection BG
	SpecialTekCursor           SpecialColor = 13 // OSC 18 — Tektronix cursor
	SpecialHighlightForeground SpecialColor = 14 // OSC 19 — selection FG

	// Kitty OSC 21-only keys; stored and answered here, the host decides rendering.
	SpecialCursorText                  SpecialColor = 15 // OSC 21 cursor_text
	SpecialVisualBell                  SpecialColor = 16 // OSC 21 visual_bell
	SpecialSecondTransparentBackground SpecialColor = 17 // OSC 21 second_transparent_background
)

// oscSetCode is the OSC number a set/query of this color arrives on: the special attribute colors share OSC 5 (the index digit discriminates), the dynamic colors carry 10..19.
func (k SpecialColor) oscSetCode() uint16 {
	if k <= SpecialItalic {
		return 5
	}
	return uint16(k) + 5
}

// oscResetCode is the OSC number that resets this color: one reset OSC per dynamic color (110..119), the specials share OSC 105 with the kind as the list entry.
func (k SpecialColor) oscResetCode() uint16 {
	if k <= SpecialItalic {
		return 105
	}
	return uint16(k) + 105
}

// queryPrefix is the OSC prefix a `?` entry echoes in its reply ("5;N" for the specials, "10..19" for the dynamic ones).
func (k SpecialColor) queryPrefix() string {
	if k <= SpecialItalic {
		return "5;" + itoaU16(uint16(k))
	}
	return itoaU16(uint16(k) + 5)
}

// specialColorEntry is one set/query entry parsed from OSC 5 or OSC 10..19.
type specialColorEntry struct {
	kind SpecialColor
	// prefix is the OSC prefix a query entry echoes ("5;0" / "13".."19").
	prefix string
	spec   colorSpec
	rgb    ColorRGB // valid when spec == colorSet
}

// oscColorTokens flattens the dispatcher's ';'-split params[1:] with empty segments skipped: "10;;red" is a one-request sequence, not malformed, and a wholly empty body means "no spec at all" rather than a parse failure.
func oscColorTokens(params [][]byte) [][]byte {
	toks := make([][]byte, 0, len(params))
	for _, p := range params[1:] {
		if len(p) > 0 {
			toks = append(toks, p)
		}
	}
	return toks
}

// parseSpecialEntries parses OSC 5 — `5;N;spec` pairs over the special attribute colors (N 0..4): the index is strict decimal and in-family, the spec is `?` or an XParseColor, and any bad token stops the parse returning the valid prefix. OSC 5 is always this family, so the entries slice is the whole answer.
func parseSpecialEntries(params [][]byte) []specialColorEntry {
	toks := oscColorTokens(params)
	var out []specialColorEntry
	for i := 0; i+1 < len(toks); i += 2 {
		n, ok := parseNumber(toks[i])
		if !ok || n > uint8(SpecialItalic) {
			break
		}
		e := specialColorEntry{kind: SpecialColor(n), prefix: SpecialColor(n).queryPrefix()}
		if bytes.Equal(toks[i+1], []byte("?")) {
			e.spec = colorQuery
		} else {
			rgb, ok := xparseColor(toks[i+1])
			if !ok {
				break
			}
			e.spec, e.rgb = colorSet, rgb
		}
		out = append(out, e)
	}
	return out
}

// parseDynamicEntries parses OSC 10..19: params[0] is the start code and each trailing spec applies to the color at the running code, stepping one kind forward per spec and stopping at 19. Non-10..19 base → false; a bad spec stops and keeps the valid prefix.
func parseDynamicEntries(params [][]byte) ([]specialColorEntry, bool) {
	if len(params) < 2 {
		return nil, false
	}
	base, ok := parseNumber(params[0])
	if !ok || base < 10 || base > 19 {
		return nil, false
	}
	var out []specialColorEntry
	kind := SpecialColor(base - 5) // 10..19 → 5..14
	for _, tok := range oscColorTokens(params) {
		if kind > SpecialHighlightForeground {
			break // 19 is the chain's end (ghostty DynamicColor.next() == null)
		}
		e := specialColorEntry{kind: kind, prefix: itoaU16(uint16(kind + 5))}
		if bytes.Equal(tok, []byte("?")) {
			e.spec = colorQuery
		} else {
			rgb, ok := xparseColor(tok)
			if !ok {
				break // stop at the bad spec, keeping the accumulated prefix
			}
			e.spec, e.rgb = colorSet, rgb
		}
		out = append(out, e)
		kind = (kind + 1)
	}
	return out, true
}

// parseSpecialReset parses OSC 105: the reset LIST skips bad tokens, and when nothing valid accumulated (an empty body or all-skipped tokens) the whole family resets.
func parseSpecialReset(params [][]byte) (all bool, kinds []SpecialColor) {
	toks := oscColorTokens(params)
	for _, tok := range toks {
		if n, ok := parseNumber(tok); ok && n <= uint8(SpecialItalic) {
			kinds = append(kinds, SpecialColor(n))
		}
	}
	return len(kinds) == 0, kinds
}

// specialColorGet returns the OSC 5/13..19 override for a kind, or nil when the kind defers to the host (the special-table side of paletteGet).
func (t *Crosswords) specialColorGet(kind SpecialColor) *ColorRGB {
	if kind >= SpecialColor(specialColorSlots) {
		return nil
	}
	return t.specialColors[kind]
}

// setSpecialColor stores an override and fans it out; no markFullyDamaged (no cell resolves these kinds — a host repaints from the fan-out itself).
func (t *Crosswords) setSpecialColor(kind SpecialColor, c ColorRGB) {
	if kind >= SpecialColor(specialColorSlots) {
		return
	}
	t.specialColors[kind] = &c
	t.delegate.OnSpecialColorChange(kind, &c)
}

// resetSpecialColor clears an override and fans the reset out (nil = the host's default/theme value wins again).
func (t *Crosswords) resetSpecialColor(kind SpecialColor) {
	if kind >= SpecialColor(specialColorSlots) {
		return
	}
	t.specialColors[kind] = nil
	t.delegate.OnSpecialColorChange(kind, nil)
}

// applySpecialColorEntry runs one parsed OSC 5/10..19 entry: the three grid-resolved dynamic colors keep their palette paths (damage + OnColorChange + the theme fallback), the rest use the special table and its fan-out.
func (t *Crosswords) applySpecialColorEntry(e specialColorEntry, terminator string) {
	if slot, ok := paletteSlotOfSpecialColor(e.kind); ok {
		switch e.spec {
		case colorSet:
			t.setColor(slot, e.rgb)
		case colorQuery:
			t.dynamicColorSequence(e.prefix, slot, terminator)
		}
		return
	}
	switch e.spec {
	case colorSet:
		t.setSpecialColor(e.kind, e.rgb)
	case colorQuery:
		c := t.specialColorGet(e.kind)
		if c == nil {
			c = t.delegate.OnSpecialColorQuery(e.kind)
		}
		if c == nil {
			return // no override and no host default: spec silence
		}
		t.writeColorReply(e.prefix, *c, terminator)
	}
}

// paletteSlotOfSpecialColor maps the dynamic colors the grid resolves onto their per-grid palette slots; ok=false → the kind lives in the special table.
func paletteSlotOfSpecialColor(k SpecialColor) (int, bool) {
	switch k {
	case SpecialForeground:
		return int(grid.NamedForeground), true
	case SpecialBackground:
		return int(grid.NamedBackground), true
	case SpecialCursor:
		return int(grid.NamedCursor), true
	}
	return 0, false
}
