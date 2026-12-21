package diff

// stagelines.go implements the line-staging splice.

import (
	"context"
	"strings"

	"github.com/antgroup/hugescm/modules/diferenco"
)

// AlignNewToOld maps worktree lines to index lines, -1 for additions.
func AlignNewToOld(oldLines, newLines []string, changes []diferenco.Change) []int {
	align := make([]int, len(newLines))
	oi, ni := 0, 0
	for _, ch := range changes {
		for ni < ch.P2 && oi < ch.P1 {
			align[ni] = oi
			oi++
			ni++
		}
		paired := min(ch.Ins, ch.Del)
		for range paired {
			align[ni] = oi
			oi++
			ni++
		}
		oi += ch.Del - paired
		for k := paired; k < ch.Ins; k++ {
			align[ni] = -1
			ni++
		}
	}
	for ni < len(newLines) && oi < len(oldLines) {
		align[ni] = oi
		oi++
		ni++
	}
	return align
}

// AnchorLine returns the old-side anchor for a selected line.
func AnchorLine(align []int, i int) int {
	for j := i; j >= 0; j-- {
		if align[j] >= 0 {
			return align[j] + 1
		}
	}
	return 0
}

// StageSplice folds a selected range into the index-side lines.
func StageSplice(oldLines, newLines []string, newSide bool, start, end int) []string {
	if start > end {
		start, end = end, start
	}
	if newSide {
		if start < 0 {
			start = 0
		}
		if end >= len(newLines) {
			end = len(newLines) - 1
		}
		if start > end || len(newLines) == 0 {
			return oldLines
		}
		changes, err := diferenco.DiffSlices(context.Background(), oldLines, newLines, diferenco.Histogram)
		if err != nil {
			return oldLines
		}
		align := AlignNewToOld(oldLines, newLines, changes)
		// the span's ends: a mapped line anchors at its own position
		i0 := AnchorLine(align, start)
		if align[start] >= 0 {
			i0 = align[start]
		}
		i1 := AnchorLine(align, end)
		if align[end] >= 0 {
			i1 = align[end] + 1
		}
		if i0 > i1 {
			i0 = i1
		}
		out := make([]string, 0, i0+(end-start+1)+len(oldLines)-i1)
		out = append(out, oldLines[:i0]...)
		out = append(out, newLines[start:end+1]...)
		out = append(out, oldLines[i1:]...)
		return out
	}
	if start < 0 {
		start = 0
	}
	if end >= len(oldLines) {
		end = len(oldLines) - 1
	}
	if start > end || len(oldLines) == 0 {
		return oldLines
	}
	out := make([]string, 0, len(oldLines)-(end-start+1))
	out = append(out, oldLines[:start]...)
	out = append(out, oldLines[end+1:]...)
	return out
}

// RevertSplice returns newLines with the selected delta lines reverted
// to oldLines. It is StageSplice's inverse: a new-side range puts the
// old lines back in place of the selected new lines (dropping pure
// insertions), while an old-side range restores the selected old lines
// into the new side (including lines deleted outright). Lines outside
// the selected changes stay as newLines.
func RevertSplice(oldLines, newLines []string, newSide bool, start, end int) []string {
	if start > end {
		start, end = end, start
	}
	if newSide {
		if start < 0 {
			start = 0
		}
		if end >= len(newLines) {
			end = len(newLines) - 1
		}
		if start > end || len(newLines) == 0 {
			return newLines
		}
	} else {
		if start < 0 {
			start = 0
		}
		if end >= len(oldLines) {
			end = len(oldLines) - 1
		}
		if start > end || len(oldLines) == 0 {
			return newLines
		}
	}
	changes, err := diferenco.DiffSlices(context.Background(), oldLines, newLines, diferenco.Histogram)
	if err != nil || len(changes) == 0 {
		return newLines
	}
	out := make([]string, 0, len(newLines))
	ni := 0
	for _, ch := range changes {
		for ni < ch.P2 {
			out = append(out, newLines[ni])
			ni++
		}
		for k := 0; k < ch.Ins; k++ {
			newIdx := ch.P2 + k
			oldIdx := ch.P1 + k
			if newSide {
				if newIdx >= start && newIdx <= end {
					if k < ch.Del {
						out = append(out, oldLines[oldIdx])
					}
					continue // a selected pure insertion is dropped
				}
				out = append(out, newLines[newIdx])
				continue
			}
			if k < ch.Del && oldIdx >= start && oldIdx <= end {
				out = append(out, oldLines[oldIdx])
			} else {
				out = append(out, newLines[newIdx])
			}
		}
		if !newSide {
			// Old lines deleted outright by this change live beyond the
			// new block; restore the selected ones after it.
			for k := ch.Ins; k < ch.Del; k++ {
				oldIdx := ch.P1 + k
				if oldIdx >= start && oldIdx <= end {
					out = append(out, oldLines[oldIdx])
				}
			}
		}
		ni = ch.P2 + ch.Ins
	}
	for ni < len(newLines) {
		out = append(out, newLines[ni])
		ni++
	}
	return out
}

// SplitKeepNewline splits text into lines and reports a trailing newline.
func SplitKeepNewline(text string) (lines []string, endedWithNewline bool) {
	// one trailing newline is the shape marker; JoinLines restores it
	endedWithNewline = strings.HasSuffix(text, "\n")
	lines = strings.Split(strings.TrimSuffix(text, "\n"), "\n")
	if len(lines) == 1 && lines[0] == "" {
		return nil, endedWithNewline
	}
	return lines, endedWithNewline
}

// JoinLines restores the split shape.
func JoinLines(lines []string, endedWithNewline bool) string {
	if len(lines) == 0 {
		return ""
	}
	out := strings.Join(lines, "\n")
	if endedWithNewline {
		out += "\n"
	}
	return out
}
