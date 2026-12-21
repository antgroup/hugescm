package term

// prompt_marks.go consumes the vt row metadata: command navigation over
// the prompt-start rows and the guide/sticky header painting the canvas
// overlays from it. The grid cells are never changed.

import (
	"slices"
	"strconv"

	"github.com/antgroup/hugescm/modules/vt"
	"github.com/antgroup/hugescm/modules/vt/grid"
	"github.com/egoist/mygo/ui"
)

// ScrollToPrevCommand scrolls the viewport so the previous command's
// prompt row sits at the top, or reports false when none is above.
func (tv *View) ScrollToPrevCommand() bool { return tv.scrollToCommand(-1) }

// ScrollToNextCommand scrolls to the next command's prompt row, or to
// the live bottom once no prompt row remains below the top row.
func (tv *View) ScrollToNextCommand() bool { return tv.scrollToCommand(1) }

func (tv *View) scrollToCommand(dir int) bool {
	if tv == nil || tv.Surf == nil {
		return false
	}
	marks := tv.Surf.CommandMarks()
	if len(marks) == 0 {
		return false
	}
	off, _ := tv.Surf.ViewportStripe()
	top := int32(-off)
	idx := -1
	if dir < 0 {
		for i, mark := range slices.Backward(marks) {
			if mark.Line < top {
				idx = i
				break
			}
		}
	} else {
		for i := range marks {
			if marks[i].Line > top {
				idx = i
				break
			}
		}
		if idx < 0 {
			// Past the last prompt, next returns to the live bottom.
			if off == 0 {
				return false
			}
			tv.Surf.ScrollToOffset(0)
			return true
		}
	}
	if idx < 0 {
		return false
	}
	want := max(-int(marks[idx].Line), 0)
	if hist := tv.Surf.HistorySize(); want > hist {
		want = hist
	}
	if want == off {
		return false
	}
	tv.Surf.ScrollToOffset(want)
	return true
}

// paintPromptGuides paints a small rail on the canvas's left edge for
// every visible prompt row; a failed command turns its rail red.
func (tv *View) paintPromptGuides(p *ui.Painter, r ui.Rect, rs *vt.RenderState, lines int) {
	if rs.AltScreen() {
		return
	}
	for line := range lines {
		meta := rs.RowMeta(line)
		if meta.Prompt != grid.SemanticPromptPrompt {
			continue
		}
		c, w := tv.Theme.FG.Alpha(0.25), float32(2)
		if meta.ExitCode != 0 {
			c, w = tv.Theme.ANSI[1], 3
		}
		y := r.Y + float32(line)*tv.CellDipH
		p.Fill(ui.Rect{X: r.X, Y: y, W: w, H: tv.CellDipH}, c, 0)
	}
}

// drawStickyCommand pins the command owning the visible region to the
// top of the canvas while its prompt row has scrolled off.
func (tv *View) drawStickyCommand(p *ui.Painter, r ui.Rect, rs *vt.RenderState) {
	meta, ok := rs.CommandAbove()
	if !ok || meta.CommandLine == "" || rs.AltScreen() {
		return
	}
	h := tv.CellDipH
	p.Fill(ui.Rect{X: r.X, Y: r.Y, W: r.W, H: h}, tv.Theme.BG, 0)
	p.Fill(ui.Rect{X: r.X, Y: r.Y + h - 1, W: r.W, H: 1}, tv.Theme.FG.Alpha(0.14), 0)
	rail := tv.chrome.Accent
	if meta.ExitCode != 0 {
		rail = tv.Theme.ANSI[1]
	}
	p.Fill(ui.Rect{X: r.X, Y: r.Y, W: 3, H: h}, rail, 0)
	pad := float32(10)
	baseline := r.Y + tv.Ascent
	exitText := ""
	reserve := float32(0)
	if meta.ExitCode != 0 {
		exitText = "exit " + strconv.Itoa(meta.ExitCode)
		reserve = glyphWidth(ShapeText(exitText, tv.FontPx)) + pad
	}
	if maxW := r.W - pad*2 - reserve; maxW > 0 {
		gs := truncateGlyphs(ShapeText("❯ "+meta.CommandLine, tv.FontPx), maxW)
		if len(gs) > 0 {
			p.Glyphs(gs, r.X+pad, baseline, tv.Theme.FG.Alpha(0.88))
		}
	}
	if exitText != "" {
		eg := truncateGlyphs(ShapeText(exitText, tv.FontPx), r.W-pad*2)
		if len(eg) > 0 {
			p.Glyphs(eg, r.X+r.W-pad-glyphWidth(eg), baseline, tv.Theme.ANSI[1])
		}
	}
}

func glyphWidth(gs []ui.Glyph) float32 {
	if len(gs) == 0 {
		return 0
	}
	return gs[len(gs)-1].X + gs[len(gs)-1].Advance
}

func truncateGlyphs(gs []ui.Glyph, maxW float32) []ui.Glyph {
	if len(gs) == 0 || maxW <= 0 {
		return nil
	}
	if glyphWidth(gs) <= maxW {
		return gs
	}
	n := 0
	for n < len(gs) && gs[n].X+gs[n].Advance <= maxW {
		n++
	}
	if n == 0 {
		return nil
	}
	return gs[:n]
}
