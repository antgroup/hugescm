package git

// conflict.go parses the conflict markers a merge driver leaves in the
// worktree. The editor's inline resolver runs on these blocks: a take
// replaces one whole block with its chosen side's text, so the offsets
// are byte ranges into the buffer as it stands.

import "strings"

// LineRange is a run of 0-based lines, End exclusive.
type LineRange struct {
	Start, End int
}

// Empty reports a range with no lines.
func (r LineRange) Empty() bool { return r.Start >= r.End }

// ConflictHunk pairs one marker block with the line range its two sides
// occupy in the whole ours and theirs texts, for the merge editor's
// tinted panes. HasOurs/HasTheirs are false when the side does not hold
// the block's text (a delete/modify side).
type ConflictHunk struct {
	// Index is the block's position in the parsed marker list.
	Index              int
	Ours, Theirs       LineRange
	HasOurs, HasTheirs bool
}

// MatchConflictHunks finds each block's side text in the whole side
// texts. The merge driver takes the sides as contiguous runs, so an
// exact line-sequence search in file order is faithful; a side missing
// the run (deleted, reordered away) stays unmatched instead of guessed.
func MatchConflictHunks(oursText, theirsText string, blocks []ConflictBlock) []ConflictHunk {
	oursLines, theirsLines := splitSideLines(oursText), splitSideLines(theirsText)
	hunks := make([]ConflictHunk, 0, len(blocks))
	oursAt, theirsAt := 0, 0
	for i, block := range blocks {
		h := ConflictHunk{Index: i}
		h.Ours, h.HasOurs = findLineRun(oursLines, splitSideLines(block.Ours), oursAt)
		if h.HasOurs {
			oursAt = h.Ours.End
		}
		h.Theirs, h.HasTheirs = findLineRun(theirsLines, splitSideLines(block.Theirs), theirsAt)
		if h.HasTheirs {
			theirsAt = h.Theirs.End
		}
		hunks = append(hunks, h)
	}
	return hunks
}

// splitSideLines cuts text into lines that keep their breaks, with no
// trailing empty line for a final newline.
func splitSideLines(text string) []string {
	if text == "" {
		return nil
	}
	lines := strings.SplitAfter(text, "\n")
	if lines[len(lines)-1] == "" {
		lines = lines[:len(lines)-1]
	}
	return lines
}

// findLineRun finds needle in hay from position from, returning its
// range. An empty needle is a zero-width run at from, so an empty side
// still pairs with its block. A miss reports ok=false and leaves from
// alone.
func findLineRun(hay, needle []string, from int) (LineRange, bool) {
	if len(needle) == 0 {
		at := min(from, len(hay))
		return LineRange{Start: at, End: at}, true
	}
	if from < 0 || from > len(hay) {
		from = 0
	}
	for start := from; start+len(needle) <= len(hay); start++ {
		match := true
		for j := range needle {
			if hay[start+j] != needle[j] {
				match = false
				break
			}
		}
		if match {
			return LineRange{Start: start, End: start + len(needle)}, true
		}
	}
	return LineRange{}, false
}

// UnmergedMarks reports a porcelain unmerged pair (UU, AA, DU, ...):
// the index holds stages, not a version to stage.
func UnmergedMarks(marks string) bool {
	_, ok := conflictCode(marks)
	return ok
}

// ConflictSide names the text a take keeps from one conflict block.
type ConflictSide uint8

const (
	// ConflictSideOurs keeps the current side.
	ConflictSideOurs ConflictSide = iota
	// ConflictSideTheirs keeps the incoming side.
	ConflictSideTheirs
	// ConflictSideBoth keeps ours then theirs.
	ConflictSideBoth
	// ConflictSideBase keeps the merge base (diff3 style only).
	ConflictSideBase
)

// ConflictBlock is one marker-delimited conflict in a text.
type ConflictBlock struct {
	// Start and End are byte offsets of the whole block, marker lines
	// included; End is past the closing marker's line break.
	Start, End int
	// StartLine is the 0-based line the opening marker sits on.
	StartLine int
	// Ours, Base and Theirs are the sides' texts, line breaks included.
	Ours, Base, Theirs string
	// OursStart/OursEnd, BaseStart/BaseEnd and TheirsStart/TheirsEnd
	// bracket each side's text in the buffer, for decorations.
	OursStart, OursEnd     int
	BaseStart, BaseEnd     int
	TheirsStart, TheirsEnd int
	// OursLabel, BaseLabel and TheirsLabel are the marker lines' labels
	// (the branch names git writes after the marker).
	OursLabel, BaseLabel, TheirsLabel string
	// HasBase reports a ||||||| section (merge.conflictStyle diff3).
	HasBase bool
}

// Take returns the text one side contributes for the block.
func (b ConflictBlock) Take(side ConflictSide) string {
	switch side {
	case ConflictSideTheirs:
		return b.Theirs
	case ConflictSideBoth:
		return b.Ours + b.Theirs
	case ConflictSideBase:
		return b.Base
	}
	return b.Ours
}

// conflictLine is one line's span: start/end bracket the line including
// its break; text is the content without the break.
type conflictLine struct {
	start, end int
	text       string
}

// splitConflictLines cuts text into lines without copying the content.
func splitConflictLines(text string) []conflictLine {
	lines := make([]conflictLine, 0, strings.Count(text, "\n")+1)
	for pos := 0; pos < len(text); {
		next := strings.IndexByte(text[pos:], '\n')
		end := len(text)
		if next >= 0 {
			end = pos + next + 1
		}
		raw := text[pos:end]
		content := strings.TrimSuffix(strings.TrimSuffix(raw, "\n"), "\r")
		lines = append(lines, conflictLine{start: pos, end: end, text: content})
		pos = end
	}
	return lines
}

// conflictMarker reports the marker's line form: seven characters then a
// space (a label) or the end of the line. A line of equal signs inside a
// side is only a separator while the parser is inside a block anyway.
func conflictMarker(line, marker string) bool {
	return len(line) >= len(marker) && line[:len(marker)] == marker &&
		(len(line) == len(marker) || line[len(marker)] == ' ')
}

// markerLabel reads the branch label a marker line carries.
func markerLabel(line, marker string) string {
	return strings.TrimSpace(strings.TrimPrefix(line, marker))
}

// ParseConflictBlocks returns the well-formed marker blocks in text, in
// order. A malformed block (an opening marker without its separators) is
// left alone: the resolver must never splice text it cannot see whole.
func ParseConflictBlocks(text string) []ConflictBlock {
	lines := splitConflictLines(text)
	var blocks []ConflictBlock
	for i := 0; i < len(lines); i++ {
		if !conflictMarker(lines[i].text, "<<<<<<<") {
			continue
		}
		open := i
		oursEnd, baseStart, baseEnd := -1, -1, -1
		baseMarker := -1
		sep := -1
		hasBase := false
		j := i + 1
		for ; j < len(lines); j++ {
			switch {
			case !hasBase && conflictMarker(lines[j].text, "|||||||"):
				oursEnd = lines[j].start
				baseStart = lines[j].end
				baseMarker = j
				hasBase = true
			case conflictMarker(lines[j].text, "======="):
				if !hasBase {
					oursEnd = lines[j].start
				} else {
					baseEnd = lines[j].start
				}
				sep = j
			}
			if sep >= 0 {
				break
			}
		}
		if sep < 0 {
			continue // no separator: not a block this parser can act on
		}
		closeIdx := -1
		for k := j + 1; k < len(lines); k++ {
			if conflictMarker(lines[k].text, ">>>>>>>") {
				closeIdx = k
				break
			}
		}
		if closeIdx < 0 {
			continue // no closing marker: leave the text untouched
		}
		block := ConflictBlock{
			Start:     lines[open].start,
			End:       lines[closeIdx].end,
			StartLine: open,
			Ours:      text[lines[open].end:oursEnd],
			Theirs:    text[lines[sep].end:lines[closeIdx].start],
			HasBase:   hasBase,
		}
		block.OursStart, block.OursEnd = lines[open].end, oursEnd
		block.TheirsStart, block.TheirsEnd = lines[sep].end, lines[closeIdx].start
		block.OursLabel = markerLabel(lines[open].text, "<<<<<<<")
		block.TheirsLabel = markerLabel(lines[closeIdx].text, ">>>>>>>")
		if hasBase && baseEnd >= 0 {
			block.Base = text[baseStart:baseEnd]
			block.BaseStart, block.BaseEnd = baseStart, baseEnd
			if baseMarker >= 0 {
				block.BaseLabel = markerLabel(lines[baseMarker].text, "|||||||")
			}
		}
		blocks = append(blocks, block)
		i = closeIdx
	}
	return blocks
}

// HasConflictMarkers reports whether text carries at least one
// well-formed conflict block. Backends use it to find zeta conflicts,
// whose index keeps no unmerged stages.
func HasConflictMarkers(text string) bool {
	return len(ParseConflictBlocks(text)) > 0
}
