package crosswords

import (
	"unicode/utf8"

	"github.com/antgroup/hugescm/modules/displaywidth"
	"github.com/antgroup/hugescm/modules/graphemes"

	"github.com/antgroup/hugescm/modules/vt/grid"
)

// widthOptions is the single width funnel; cpWidth and segmenter agree.
func (t *Crosswords) widthOptions() displaywidth.Options {
	return displaywidth.Options{}
}

// cpWidth: 0 combining, 1 narrow, 2 wide; Ambiguous lands 1.
func (t *Crosswords) cpWidth(r rune) int {
	return t.widthOptions().Rune(r)
}

// isVariationSelector: U+FE00..FE0F; legacy print gates VS15/VS16 only.
func isVariationSelector(r rune) bool {
	return r >= 0xFE00 && r <= 0xFE0F
}

// extPictographicTarget gates VS15/VS16; same target as attachCombining.
func (t *Crosswords) extPictographicTarget() bool {
	target, ok := t.zeroWidthTarget()
	if !ok {
		return false
	}
	return graphemes.ExtendedPictographic(t.grid.Cell(target).Char())
}

// graphemeEffect is the width change a cluster tail codepoint requests (ghostty's graphemeWidthEffect).
type graphemeEffect uint8

const (
	effectNone graphemeEffect = iota
	effectWide
	effectNarrow
	effectIgnore
)

// graphemeWidthEffect is ghostty's cluster tail rule: variation selectors only apply to a valid emoji
// base, a skin-tone modifier widens a modifier base, and any other visible codepoint widens the cluster.
func graphemeWidthEffect(prev, cp rune) graphemeEffect {
	if cp == 0xFE0E || cp == 0xFE0F {
		if !displaywidth.EmojiVSBase(prev) {
			return effectIgnore
		}
		if cp == 0xFE0F {
			return effectWide
		}
		return effectNarrow
	}
	if isEmojiModifier(cp) && displaywidth.EmojiModifierBase(prev) {
		return effectWide
	}
	if displaywidth.Rune(cp) > 0 {
		return effectWide
	}
	return effectNone
}

// isEmojiModifier is the UTS #51 skin tone modifier range.
func isEmojiModifier(r rune) bool { return r >= 0x1F3FB && r <= 0x1F3FF }

// clusterWidth measures one cluster with ghostty's kernel: the lead width seeds the total and every visible tail widens to 2, including after a zero-width Prepend (0x0600 + 'a' is wide).
func (t *Crosswords) clusterWidth(runes []rune) int {
	if len(runes) == 0 {
		return 0
	}
	width := t.cpWidth(runes[0])
	prev := runes[0]
	for _, c := range runes[1:] {
		switch graphemeWidthEffect(prev, c) {
		case effectWide:
			width = 2
		case effectNarrow:
			width = 1
		case effectIgnore:
			continue
		}
		prev = c
	}
	return width
}

// bufferPendingPrepend holds a zero-width Prepend cluster until its glued codepoint arrives.
func (t *Crosswords) bufferPendingPrepend(first rune, tail []rune) {
	if len(t.pendingPrepend) < maxZeroWidthPerCell {
		t.pendingPrepend = append(t.pendingPrepend, first)
	}
	for _, r := range tail {
		if len(t.pendingPrepend) >= maxZeroWidthPerCell {
			return
		}
		t.pendingPrepend = append(t.pendingPrepend, r)
	}
}

// clearPendingPrepend drops buffered Prepend codepoints on a cluster-breaking control.
func (t *Crosswords) clearPendingPrepend() {
	if len(t.pendingPrepend) != 0 {
		t.pendingPrepend = t.pendingPrepend[:0]
	}
}

// flushPrependRune joins buffered Prepend codepoints to c and prints the cluster; false when nothing is pending.
func (t *Crosswords) flushPrependRune(c rune) bool {
	if len(t.pendingPrepend) == 0 {
		return false
	}
	if len(t.pendingPrepend) > maxZeroWidthPerCell {
		t.pendingPrepend = t.pendingPrepend[:maxZeroWidthPerCell]
	}
	if !graphemes.GlueAfter(t.pendingPrepend[len(t.pendingPrepend)-1], c) {
		t.pendingPrepend = t.pendingPrepend[:0] // zero-width cluster breaks; the lead is dropped like ghostty's width-0 2027 path
		return false
	}
	var buf [maxZeroWidthPerCell + 1]rune
	n := copy(buf[:], t.pendingPrepend)
	buf[n] = c
	n++
	t.pendingPrepend = t.pendingPrepend[:0]
	t.printClusterUnits(buf[0], buf[1:n], t.clusterWidth(buf[:n]))
	return true
}

// filterVariationSelectors drops selectors whose preceding cluster codepoint is not a valid emoji
// VS base (ghostty .ignore: neither width nor the stored grapheme sees them).
func (t *Crosswords) filterVariationSelectors(first rune, tail []rune) []rune {
	if len(tail) == 0 {
		return tail
	}
	prev := first
	hasDropped := false
	for _, c := range tail {
		if (c == 0xFE0E || c == 0xFE0F) && !displaywidth.EmojiVSBase(prev) {
			hasDropped = true
			break
		}
		prev = c
	}
	if !hasDropped {
		return tail
	}
	kept := t.variationScratch[:0]
	prev = first
	for _, c := range tail {
		if (c == 0xFE0E || c == 0xFE0F) && !displaywidth.EmojiVSBase(prev) {
			continue
		}
		kept = append(kept, c)
		prev = c
	}
	t.variationScratch = kept
	return kept
}

// splitOrphanModifiers splits a cluster at a skin tone whose base is not a modifier base: ghostty breaks
// there, so the tone takes its own wide cell instead of widening a quote/letter. Nil means one part.
func splitOrphanModifiers(runes []rune) [][]rune {
	if len(runes) < 2 {
		return nil
	}
	var segments [][]rune
	segmentStart := 0
	for i := 1; i < len(runes); i++ {
		if isEmojiModifier(runes[i]) && !displaywidth.EmojiModifierBase(runes[i-1]) {
			if segments == nil {
				segments = make([][]rune, 0, 2)
			}
			segments = append(segments, runes[segmentStart:i])
			segmentStart = i
		}
	}
	if segments == nil {
		return nil
	}
	return append(segments, runes[segmentStart:])
}

// printClusterRun prints one segmented cluster, splitting orphan modifiers the way ghostty's
// Emoji_Modifier break rule does.
func (t *Crosswords) printClusterRun(runes []rune) {
	segments := splitOrphanModifiers(runes)
	if len(segments) == 0 {
		if len(runes) == 0 {
			return
		}
		prev := t.suppressJoin
		t.printClusterUnits(runes[0], runes[1:], t.clusterWidth(runes))
		t.suppressJoin = prev
		return
	}
	for i, segment := range segments {
		prev := t.suppressJoin
		if i > 0 && isEmojiModifier(segment[0]) {
			t.suppressJoin = true
		}
		t.printClusterUnits(segment[0], segment[1:], t.clusterWidth(segment))
		t.suppressJoin = prev
	}
}

// printClusterUnits writes one cluster; width-0 cancels pending SS2/SS3.
func (t *Crosswords) printClusterUnits(first rune, tail []rune, width int) {
	if width == 0 && graphemes.IsPrepend(first) {
		t.bufferPendingPrepend(first, tail)
		return
	}
	tail = t.filterVariationSelectors(first, tail)
	if width == 0 {
		t.printCharset() // canceled: non-graphic cluster ignores the shift
		// Pure combining cluster (lone marks): attach all to preceding glyph.
		t.attachCombining(first)
		for _, c := range tail {
			t.attachCombining(c)
		}
		return
	}
	// Single codepoint with matching width: route through Print for fast path.
	if len(tail) == 0 && t.cpWidth(first) == width {
		t.Print(first)
		return
	}
	// Multi-codepoint or mismatch: first rune visible, tail = ZeroWidth.
	cs := t.printCharset()
	t.printWideCluster(cs, first, tail, width)
}

// printWideCluster lays Print's wide path for a cluster; lead is visible.
func (t *Crosswords) printWideCluster(cs StandardCharset, first rune, tail []rune, width int) {
	if t.grid.CursorShouldWrap() {
		t.wrapline()
	}
	cols := t.grid.Columns()
	// DECSLRM: cluster print shares Print's margin limit and narrow degrade.
	rightEx := cols
	if int(t.grid.CursorPos().Col) < int(t.marginRightEx) {
		rightEx = int(t.marginRightEx)
	}
	marginWidth := int(t.marginRightEx) - int(t.marginLeft)
	if width == 2 && (cols < 2 || marginWidth < 2) {
		first, width = ' ', 1
	}
	if width == 2 {
		pos := t.grid.CursorPos()
		if int(pos.Col)+1 >= rightEx {
			if t.mode.Has(ModeLineWrap) {
				t.writeCursorCharWith(StdAscii, ' ')
				// Spacer head only at real screen edge; margin-edge wrap = plain blank.
				if rightEx >= cols {
					cc := t.grid.CursorCell()
					*cc = cc.WithWide(grid.WideLeadingSpacer)
				}
				t.wrapline()
			} else if t.cpWidth(first) == 1 {
				// No room to widen and autowrap off: the base stays at its own
				// width; continuations that would widen it are dropped.
				if t.mode.Has(ModeInsert) {
					t.shiftRowRight(t.grid.CursorPos(), 1)
				}
				t.writeCursorCharWith(cs, first)
				t.attachClusterTail(squeezeWidenTail(t, first, tail))
				t.grid.SetCursorShouldWrap(true)
				t.precedingChar = first
				t.damageCursor()
				return
			} else {
				t.grid.SetCursorShouldWrap(true)
				t.precedingChar = first
				return
			}
		}
		if t.mode.Has(ModeInsert) {
			t.shiftRowRight(t.grid.CursorPos(), 2)
		}
		// Clear the pair window whole first, or the spacer-half gate would skip and tear the pair.
		t.gateBlocksForPrint(2)
		t.writeCursorCharWith(cs, first)
		cc2 := t.grid.CursorCell()
		*cc2 = cc2.WithWide(grid.WideWide)
		t.attachClusterTail(tail)
		t.grid.SetCursorPos(grid.NewPos(t.grid.CursorPos().Row, t.grid.CursorPos().Col+1))
		t.writeCursorCharWith(StdAscii, ' ')
		cc3 := t.grid.CursorCell()
		*cc3 = cc3.WithWide(grid.WideSpacer)
	} else {
		if t.mode.Has(ModeInsert) {
			t.shiftRowRight(t.grid.CursorPos(), 1)
		}
		t.writeCursorCharWith(cs, first)
		t.attachClusterTail(tail)
	}
	t.precedingChar = first
	pos := t.grid.CursorPos()
	if int(pos.Col)+1 < rightEx {
		t.grid.SetCursorPos(grid.NewPos(pos.Row, pos.Col+1))
	} else {
		t.grid.SetCursorShouldWrap(true)
	}
	t.damageCursor()
}

// attachClusterTail appends cluster tail to lead cell; drops past cap.
func (t *Crosswords) attachClusterTail(tail []rune) {
	if len(tail) == 0 {
		return
	}
	cell := t.grid.CursorCell()
	room := maxZeroWidthPerCell
	if old := t.grid.ExtrasContent(cell.ExtrasID()); old != nil {
		room -= utf8.RuneCountInString(old.ZeroWidth)
	}
	if room <= 0 {
		return
	}
	if len(tail) > room {
		tail = tail[:room]
	}
	*cell = cell.WithExtrasID(t.grid.ExtrasAllocAppend(cell.ExtrasID(), tail))
	*cell = cell.AddMarks(grid.FlagGrapheme)
	t.grid.NoteExtras(t.grid.CursorPos().Row)
}

// squeezeWidenTail keeps the markings a squeezed narrow cluster can still hold: zero-width
// runes that do not widen it; a valid VS15 narrows (kept), VS16 and width-bearing tails drop.
func squeezeWidenTail(t *Crosswords, first rune, tail []rune) []rune {
	if len(tail) == 0 {
		return nil
	}
	kept := tail[:0]
	last := first
	for _, c := range tail {
		switch {
		case c == 0xFE0E:
			if displaywidth.EmojiVSBase(last) {
				kept = append(kept, c)
				last = c
			}
		case c == 0xFE0F:
			// A valid VS16 would widen; no room, dropped. Invalid: ignored.
		case t.cpWidth(c) == 0:
			kept = append(kept, c)
			last = c
		}
	}
	return kept
}
