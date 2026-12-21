package serow

// mergeeditor.go is the merge editor: the VS Code shape of a conflict.
// The top half shows the incoming and current sides with their conflicting
// runs washed in the side colors; the bottom half is the editable result.
// The toolbar accepts a side for the focused conflict, resets the result,
// completes the file and aborts the operation.

import (
	"fmt"
	"strings"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/editor"

	"github.com/antgroup/hugescm/internal/serow/chrome"
	"github.com/antgroup/hugescm/internal/serow/git"
	"github.com/antgroup/hugescm/internal/serow/i18n"
)

// mergeSide is one side's text and reader in the merge editor.
type mergeSide struct {
	text                   string
	missing, binary, trunc bool
	ed                     *editor.State
}

// mergeViewState is one file's merge editor state. It is UI-thread only;
// the sides' loader lands through postUI.
type mergeViewState struct {
	path           string
	loading, ready bool
	err            string
	ours, theirs   mergeSide
	baseText       string
	hasBase        bool
	hunks          []git.ConflictHunk
	focus          int
	ver            uint64
	decorGen       uint64
	decorReady     bool
	decorFocus     int
	edSt           *editor.State
	scrollFocus    bool
	snap           string // the result text when the editor opened, for Reset
}

// mergeViewFor returns the tab's merge editor state for this file.
func (a *App) mergeViewFor(ft *fileTab, ed *editor.State) *mergeViewState {
	v := ft.mergeView
	if v == nil || v.path != ft.path {
		v = &mergeViewState{path: ft.path, scrollFocus: true, focus: -1}
		if ed != nil {
			v.snap = ed.Buffer.String()
		}
		ft.mergeView = v
	}
	return v
}

// wantConflictSides reads the three side texts off the frame.
func (a *App) wantConflictSides(t *workspaceTab, v *mergeViewState) {
	if v.loading || v.ready {
		return
	}
	t.mu.Lock()
	b := t.backend
	t.mu.Unlock()
	if b == nil {
		return
	}
	v.loading = true
	path := v.path
	ctx, cancel := t.readCtx()
	go func() {
		defer cancel()
		ours, theirs, base, err := b.ConflictSides(ctx, path)
		t.app.postUI(func() {
			v.loading = false
			if err != nil {
				v.err = err.Error()
				t.app.invalidate()
				return
			}
			v.ready = true
			v.err = ""
			v.ours = mergeSide{
				text: string(ours.Content), missing: ours.Missing,
				binary: ours.Binary, trunc: ours.Truncated,
			}
			v.theirs = mergeSide{
				text: string(theirs.Content), missing: theirs.Missing,
				binary: theirs.Binary, trunc: theirs.Truncated,
			}
			v.baseText = string(base.Content)
			v.hasBase = !base.Missing && !base.Binary && !base.Truncated
			v.scrollFocus = true
			t.app.invalidate()
		})
		t.app.wake()
	}()
}

// ensureMergeSideEditors builds the read-only readers once the sides land.
func (a *App) ensureMergeSideEditors(ft *fileTab, v *mergeViewState) {
	build := func(side *mergeSide) *editor.State {
		if side.missing || side.binary || side.trunc {
			side.ed = nil
			return nil
		}
		if side.ed == nil {
			buf := editor.NewBuffer(side.text)
			buf.SetLanguage(editor.LanguageFor(ft.path))
			side.ed = &editor.State{
				Buffer:         buf,
				ReadOnly:       true,
				NoFolding:      true,
				NoActiveLine:   true,
				NoAutoClose:    true,
				NoIndentGuides: true,
				NoStickyScroll: true,
			}
		}
		return side.ed
	}
	build(&v.ours)
	build(&v.theirs)
}

// syncMergeView rebuilds the markers, hunks and washes when the result
// buffer, the merge state or the focused conflict moved. Only paint-time
// fields (line backgrounds) are used here: editor element decorations are
// not reliable across both backends' first mounts.
func (a *App) syncMergeView(t *workspaceTab, ft *fileTab, v *mergeViewState, ed *editor.State, tk theme, sz metrics) {
	if !v.loading && !v.ready {
		a.wantConflictSides(t, v)
	}
	if v.ready {
		a.ensureMergeSideEditors(ft, v)
	}
	ver, gen := uint64(0), t.mergeVersion()
	if ed != nil {
		ver = ed.Buffer.Version()
	}
	if ed == nil && !v.ready {
		return
	}
	if ed == v.edSt && ver == v.ver && gen == v.decorGen && v.decorReady == v.ready && v.decorFocus == v.focus {
		return
	}
	v.ver, v.decorGen, v.decorReady, v.decorFocus, v.edSt = ver, gen, v.ready, v.focus, ed
	var text string
	if ed != nil {
		text = ed.Buffer.String()
	}
	blocks := git.ParseConflictBlocks(text)
	ft.conflictBlocks = blocks
	clampMergeFocus(v, blocks)
	var hunks []git.ConflictHunk
	if v.ready && v.ours.ed != nil && v.theirs.ed != nil {
		hunks = git.MatchConflictHunks(v.ours.text, v.theirs.text, blocks)
	}
	v.hunks = hunks
	applyMergeBackgrounds(ed, v, text, blocks, hunks, tk)
}

// clampMergeFocus keeps the focused conflict inside the marker blocks.
func clampMergeFocus(v *mergeViewState, blocks []git.ConflictBlock) {
	if v.focus < 0 && len(blocks) > 0 {
		v.focus = 0
	}
	if v.focus >= len(blocks) {
		v.focus = max(0, len(blocks)-1)
	}
}

// applyMergeBackgrounds paints the result and side editor washes.
func applyMergeBackgrounds(ed *editor.State, v *mergeViewState, text string, blocks []git.ConflictBlock, hunks []git.ConflictHunk, tk theme) {
	if ed != nil {
		ed.LineBackgrounds = mergeResultBackgrounds(text, blocks, v.focus, tk)
	}
	if v.ours.ed != nil {
		v.ours.ed.LineBackgrounds = mergeSideBackgrounds(hunks, true, v.focus, tk)
	}
	if v.theirs.ed != nil {
		v.theirs.ed.LineBackgrounds = mergeSideBackgrounds(hunks, false, v.focus, tk)
	}
}

// mergeResultBackgrounds washes the two sides inside each marker block;
// the focused conflict takes the stronger wash.
func mergeResultBackgrounds(text string, blocks []git.ConflictBlock, focus int, tk theme) []editor.LineBackground {
	var out []editor.LineBackground
	add := func(start, end int, color s.Color) {
		if end <= start || start < 0 || end > len(text) {
			return
		}
		first := strings.Count(text[:start], "\n")
		last := strings.Count(text[:end-1], "\n")
		if last < first {
			return
		}
		out = append(out, editor.LineBackground{First: first, Last: last, Color: color})
	}
	lineOf := func(off int) int {
		if off < 0 || off > len(text) {
			return -1
		}
		return strings.Count(text[:off], "\n")
	}
	addLine := func(line int) {
		if line >= 0 {
			out = append(out, editor.LineBackground{First: line, Last: line, Color: tk.Sunken2})
		}
	}
	for i, block := range blocks {
		ours, theirs := tk.MergeCurrentBg, tk.MergeIncomingBg
		if i == focus {
			ours, theirs = tk.MergeCurrentHot, tk.MergeIncomingHot
		}
		add(block.OursStart, block.OursEnd, ours)
		add(block.TheirsStart, block.TheirsEnd, theirs)
		// The marker lines keep a neutral band of their own.
		addLine(block.StartLine)
		addLine(lineOf(block.TheirsStart) - 1)
		addLine(lineOf(block.TheirsEnd))
		if block.HasBase {
			add(block.BaseStart, block.BaseEnd, tk.Sunken2)
			addLine(lineOf(block.BaseStart) - 1)
		}
	}
	return out
}

// mergeSideBackgrounds washes one side's conflicting runs.
func mergeSideBackgrounds(hunks []git.ConflictHunk, ours bool, focus int, tk theme) []editor.LineBackground {
	bg, hot := tk.MergeIncomingBg, tk.MergeIncomingHot
	if ours {
		bg, hot = tk.MergeCurrentBg, tk.MergeCurrentHot
	}
	var out []editor.LineBackground
	for _, hunk := range hunks {
		r, has := hunk.Theirs, hunk.HasTheirs
		if ours {
			r, has = hunk.Ours, hunk.HasOurs
		}
		if !has || r.Empty() {
			continue
		}
		color := bg
		if hunk.Index == focus {
			color = hot
		}
		out = append(out, editor.LineBackground{First: r.Start, Last: r.End - 1, Color: color})
	}
	return out
}

// mergePane renders the whole merge editor for one conflicted tab.
func (a *App) mergePane(t *workspaceTab, ft *fileTab, ed *editor.State, tk theme, sz metrics) {
	v := a.mergeViewFor(ft, ed)
	a.workPane(tk, sz, "merge editor", func() {
		a.syncMergeView(t, ft, v, ed, tk, sz)
		blocks := ft.conflictBlocks
		if v.scrollFocus {
			a.revealMergeFocus(t, ft, v, ed)
		}
		ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill), s.Grow(1), s.MinWidth(0), s.MinHeight(0)).Children(func() {
			a.mergeToolbar(t, ft, v, blocks, tk, sz)
			if v.loading {
				chrome.EmptyPrompt(tk, sz, "Reading the merge sides…", nil)
				return
			}
			if v.err != "" {
				ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(sz.Gap), s.Padding(sz.Mid, sz.Pad)).Children(func() {
					i18n.Text(v.err).Style(s.FontSize(sz.BodySize), s.TextColor(tk.DeleText), s.Grow(1), s.MinWidth(0))
					retry := a.mergeToolbarButton("merge-retry", i18n.T("Retry"), tk.AccentText, tk, sz)
					retry.OnClick(func() {
						v.ready, v.err, v.loading = false, "", false
						a.invalidate()
					})
				})
			}
			ui.Row().Style(s.Width(s.Fill), s.Grow(44), s.MinHeight(0), s.Gap(sz.Gap), s.Padding(sz.XS, sz.Pad, 0, sz.Pad)).Children(func() {
				a.mergeSidePane(t, ft, v, false, tk, sz) // incoming, left as VS Code
				a.mergeSidePane(t, ft, v, true, tk, sz)  // current, right
			})
			a.mergeResultPane(t, ft, v, ed, blocks, tk, sz)
		})
	})
}

// mergeToolbar is the editor's verb strip.
func (a *App) mergeToolbar(t *workspaceTab, ft *fileTab, v *mergeViewState, blocks []git.ConflictBlock, tk theme, sz metrics) {
	st := t.mergeSnapshot()
	keepFile := len(blocks) == 0
	ui.Row().Style(s.Width(s.Fill), s.NoShrink(true), s.Height(sz.Strip), s.Align(s.Center), s.Gap(sz.XS), s.Padding(0, sz.Pad), s.Background(tk.Surface)).
		Draw(func(p *ui.Painter, r ui.Rect) {
			p.Fill(ui.Rect{X: r.X, Y: r.Y + r.H - sz.HairlineW, W: r.W, H: sz.HairlineW}, tk.Hairline, sz.HairlineW)
		}).Children(func() {
		i18n.Text(strings.ToUpper(i18n.Sprintf("%s editor", mergeKindLabel(st.Kind)))).
			Style(s.FontSize(sz.CapsSize), s.LetterSpacing(sz.LetterSpace), s.TextColor(tk.DeleText), s.NoShrink(true))
		if len(blocks) > 0 {
			i18n.Textf("%d / %d", v.focus+1, len(blocks)).Style(s.FontSize(sz.StatusText), s.TextColor(tk.Muted), s.NoShrink(true))
		} else {
			i18n.Text(i18n.T("No conflicts")).Style(s.FontSize(sz.StatusText), s.TextColor(tk.Muted), s.NoShrink(true))
		}
		prev := a.mergeIconButton("merge-prev", "arrow-left-01", i18n.T("Previous conflict"), tk, sz, len(blocks) > 1)
		prev.OnClick(func() { a.stepMergeFocus(t, ft, v, -1) })
		next := a.mergeIconButton("merge-next", "arrow-right-01", i18n.T("Next conflict"), tk, sz, len(blocks) > 1)
		next.OnClick(func() { a.stepMergeFocus(t, ft, v, 1) })

		cur := a.mergeToolbarButton("merge-accept-current", i18n.T("Accept current"), tk.Success, tk, sz)
		cur.OnClick(func() { a.acceptMergeSide(t, ft, v, git.ConflictSideOurs) })
		inc := a.mergeToolbarButton("merge-accept-incoming", i18n.T("Accept incoming"), tk.AccentText, tk, sz)
		inc.OnClick(func() { a.acceptMergeSide(t, ft, v, git.ConflictSideTheirs) })
		both := a.mergeToolbarButton("merge-accept-both", i18n.T("Accept both"), tk.Muted, tk, sz).Disabled(keepFile)
		both.OnClick(func() { a.acceptMergeSide(t, ft, v, git.ConflictSideBoth) })

		ui.Spacer().Style(s.Grow(1))

		reset := a.mergeIconButton("merge-reset", "arrow-turn-backward", i18n.T("Reset result"), tk, sz, true)
		reset.OnClick(func() { a.resetMergeResult(t, ft, v) })
		complete := a.mergeCompleteButton(i18n.T("Complete merge"), keepFile, tk, sz)
		if !keepFile {
			complete.Tooltip(i18n.T("Resolve every conflict block first"))
		}
		complete.OnClick(func() { a.markConflictResolved(t, ft) })
	})
}

// mergeToolbarButton is one text verb in the toolbar.
func (a *App) mergeToolbarButton(key, label string, ink s.Color, tk theme, sz metrics) ui.Element {
	return a.mergeTextButton(key, label, label, ink, tk, sz)
}

// mergeTextButton is a toolbar verb whose face may be shorter than its
// accessible name.
func (a *App) mergeTextButton(key, label, text string, ink s.Color, tk theme, sz metrics) ui.Element {
	btn := ui.ButtonBase().Key(key).Label(label).
		Style(s.Height(sz.RowH), s.NoShrink(true), s.Radius(sz.RadiusS), s.Padding(0, sz.XS), s.Align(s.Center), s.Justify(s.Center))
	btn.Style(chrome.HoverFace(tk))
	btn.Children(func() {
		i18n.Text(text).Style(s.FontSize(sz.StatusText), s.TextColor(ink), s.NoShrink(true), s.MaxLines(1))
	})
	return btn
}

// mergeCompleteButton is the primary finish verb; a disabled one wears
// the commit button's muted face and takes no click.
func (a *App) mergeCompleteButton(label string, enabled bool, tk theme, sz metrics) ui.Element {
	bg, fg := tk.AccentBg, tk.OnAccent
	if !enabled {
		bg, fg = tk.Sunken, tk.Faint
	}
	btn := ui.ButtonBase().Key("merge-complete").Label(label).
		Style(s.Height(sz.RowH), s.NoShrink(true), s.Radius(sz.RadiusS), s.Padding(0, sz.Gap), s.Align(s.Center), s.Justify(s.Center), s.Background(bg)).
		Disabled(!enabled)
	btn.Children(func() {
		i18n.Text(label).Style(s.FontSize(sz.StatusText), s.FontWeight(600), s.TextColor(fg), s.NoShrink(true))
	})
	return btn
}

// mergeIconButton is one ghost icon verb.
func (a *App) mergeIconButton(key, icon, label string, tk theme, sz metrics, enabled bool) ui.Element {
	btn := ui.ButtonBase().Key(key).Label(label).
		Style(s.Width(sz.HeadBtn), s.Height(sz.HeadBtn), s.NoShrink(true), s.Radius(sz.RadiusS), s.Align(s.Center), s.Justify(s.Center)).
		Disabled(!enabled)
	btn.Style(chrome.HoverFace(tk))
	btn.Children(func() { chrome.IconEl(icon, sz.Icon, tk.Muted) })
	return btn
}

// mergeSidePane renders one read-only side with its washes.
func (a *App) mergeSidePane(t *workspaceTab, ft *fileTab, v *mergeViewState, ours bool, tk theme, sz metrics) {
	side := &v.theirs
	title, ink := i18n.T("INCOMING"), tk.AccentText
	if ours {
		side, title, ink = &v.ours, i18n.T("CURRENT"), tk.Success
	}
	ui.Column().Style(s.Grow(1), s.Height(s.Fill), s.MinWidth(0), s.MinHeight(0), s.Background(tk.Surface),
		s.BorderWidth(sz.HairlineW), s.BorderColor(tk.Hairline), s.Radius(sz.RadiusS), s.Overflow(s.Clip)).Children(func() {
		ui.Row().Style(s.Width(s.Fill), s.NoShrink(true), s.Height(sz.RowH), s.Align(s.Center), s.Gap(sz.XS),
			s.Padding(0, sz.Gap), s.Background(tk.Sunken2)).Children(func() {
			ui.Box().Style(s.Width(sz.XS), s.Height(sz.XS), s.Radius(sz.RadiusS), s.Background(ink), s.NoShrink(true))
			i18n.Text(strings.ToUpper(title)).Style(s.FontSize(sz.CapsSize), s.LetterSpacing(sz.LetterSpace), s.TextColor(ink), s.NoShrink(true))
			ui.Spacer().Style(s.Grow(1))
			if n := countSideHunks(v.hunks, ours); n > 0 {
				i18n.Textf("%d", n).Style(s.FontSize(sz.StatusText), s.TextColor(tk.Muted), s.NoShrink(true))
				label, key := i18n.T("Accept incoming side"), "side-accept-incoming"
				if ours {
					label, key = i18n.T("Accept current side"), "side-accept-current"
				}
				accept := a.mergeTextButton(key, label, i18n.T("Accept"), ink, tk, sz)
				accept.OnClick(func() {
					side := git.ConflictSideTheirs
					if ours {
						side = git.ConflictSideOurs
					}
					a.acceptMergeSide(t, ft, v, side)
				})
			}
		})
		switch {
		case side.missing:
			chrome.FlatNote(tk, sz, "Deleted on this side", s.Transparent)
		case side.binary:
			chrome.FlatNote(tk, sz, "Binary file on this side", s.Transparent)
		case side.trunc:
			chrome.FlatNote(tk, sz, "Too large to show this side", s.Transparent)
		case side.ed != nil:
			a.mergeSideEditor(side.ed, tk, sz)
		}
	})
}

// mergeSideEditor mounts one side's read-only reader with the code theme.
func (a *App) mergeSideEditor(st *editor.State, tk theme, sz metrics) {
	st.Theme = a.codeTheme(tk)
	st.Font = editor.Font{Family: diffFont, Size: sz.MonoSize}
	st.LineHeight = sz.MonoLine / sz.MonoSize
	ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill), s.Grow(1), s.MinWidth(0), s.MinHeight(0), s.Overflow(s.Clip)).Children(func() {
		editor.View(st).Style(s.Width(s.Fill), s.Height(s.Fill), s.Grow(1), s.MinHeight(0))
	})
}

// mergeResultPane renders the editable result under the sides, with a
// chip per conflict for direct focus.
func (a *App) mergeResultPane(t *workspaceTab, ft *fileTab, v *mergeViewState, ed *editor.State, blocks []git.ConflictBlock, tk theme, sz metrics) {
	ui.Column().Style(s.Width(s.Fill), s.Grow(56), s.MinHeight(0), s.Padding(0, sz.Pad, sz.XS, sz.Pad)).Children(func() {
		ui.Row().Style(s.Width(s.Fill), s.NoShrink(true), s.Height(sz.RowH), s.Align(s.Center), s.Gap(sz.XS), s.Padding(0, sz.Gap)).Children(func() {
			i18n.Text(i18n.T("RESULT")).Style(s.FontSize(sz.CapsSize), s.LetterSpacing(sz.LetterSpace), s.TextColor(tk.Ink), s.NoShrink(true))
			const maxChips = 12
			for i := range blocks {
				if i == maxChips {
					i18n.Textf("+%d", len(blocks)-maxChips).Style(s.FontSize(sz.StatusText), s.TextColor(tk.Muted), s.NoShrink(true))
					break
				}
				a.mergeConflictChip(t, ft, v, i, tk, sz)
			}
			ui.Spacer().Style(s.Grow(1))
			note := i18n.T("Edit freely or accept a side")
			if len(blocks) > 0 {
				note = i18n.Sprintf("%d unresolved block%s", len(blocks), pluralSuffix(len(blocks)))
			}
			i18n.Text(note).Style(s.FontSize(sz.StatusText), s.TextColor(tk.Muted), s.NoShrink(true))
		})
		if ed == nil {
			chrome.FlatNote(tk, sz, "This file has no text result — accept a side from the toolbar", s.Transparent)
			return
		}
		ed.Theme = a.codeTheme(tk)
		ed.Font = editor.Font{Family: diffFont, Size: sz.MonoSize}
		ed.LineHeight = sz.MonoLine / sz.MonoSize
		ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill), s.Grow(1), s.MinWidth(0), s.MinHeight(0), s.Overflow(s.Clip)).Children(func() {
			view := editor.View(ed).Style(s.Width(s.Fill), s.Height(s.Fill), s.Grow(1), s.MinHeight(0))
			if ft.focusEd {
				ft.focusEd = false
				view.Focus()
			} else if ed.Focused() {
				view.Focus()
			}
		})
	})
}

// mergeConflictChip is one conflict's number in the result header; a
// click focuses it and scrolls every pane.
func (a *App) mergeConflictChip(t *workspaceTab, ft *fileTab, v *mergeViewState, index int, tk theme, sz metrics) {
	bg, fg := tk.Sunken2, tk.Muted
	if index == v.focus {
		bg, fg = tk.AccentBg, tk.OnAccent
	}
	btn := ui.ButtonBase().Key(fmt.Sprintf("merge-conflict-%d", index)).
		Label(i18n.Sprintf("Conflict %d", index+1)).
		Style(s.Width(sz.RowH), s.Height(sz.RowH), s.NoShrink(true), s.Radius(sz.RadiusS), s.Align(s.Center), s.Justify(s.Center), s.Background(bg))
	btn.Children(func() {
		i18n.Textf("%d", index+1).Style(s.FontSize(sz.StatusText), s.TextColor(fg))
	})
	btn.OnClick(func() {
		v.focus = index
		v.scrollFocus = true
		a.invalidate()
	})
}

// countSideHunks counts a side's conflicting runs.
func countSideHunks(hunks []git.ConflictHunk, ours bool) int {
	n := 0
	for _, h := range hunks {
		has, r := h.HasTheirs, h.Theirs
		if ours {
			has, r = h.HasOurs, h.Ours
		}
		if has && !r.Empty() {
			n++
		}
	}
	return n
}

// acceptMergeSide accepts a side for the focused conflict; with no
// marker blocks left it resolves the whole file.
func (a *App) acceptMergeSide(t *workspaceTab, ft *fileTab, v *mergeViewState, side git.ConflictSide) {
	blocks := ft.conflictBlocks
	if len(blocks) == 0 {
		choice := git.ConflictOurs
		if side == git.ConflictSideTheirs {
			choice = git.ConflictTheirs
		}
		t.resolveConflictFile(ft.path, choice)
		return
	}
	idx := max(0, min(v.focus, len(blocks)-1))
	a.takeConflictSide(t, ft, blocks[idx], side)
	v.scrollFocus = true
}

// stepMergeFocus moves the focused conflict and reveals it everywhere.
func (a *App) stepMergeFocus(t *workspaceTab, ft *fileTab, v *mergeViewState, dir int) {
	n := len(ft.conflictBlocks)
	if n == 0 {
		return
	}
	v.focus = (v.focus + dir + n) % n
	v.scrollFocus = true
	a.invalidate()
}

// resetMergeResult puts the worktree's marker text back, undoably.
func (a *App) resetMergeResult(t *workspaceTab, ft *fileTab, v *mergeViewState) {
	if ft.ed == nil || v.snap == "" || ft.ed.Buffer.String() == v.snap {
		return
	}
	ft.ed.Buffer.Edit(editor.Edit{Start: 0, End: ft.ed.Buffer.Len(), Text: v.snap})
	ft.ed.GoTo(editor.Pos{})
	v.focus, v.scrollFocus = 0, true
	a.invalidate()
}

// revealMergeFocus scrolls the result and the two sides to the focused
// conflict once.
func (a *App) revealMergeFocus(t *workspaceTab, ft *fileTab, v *mergeViewState, ed *editor.State) {
	v.scrollFocus = false
	blocks := ft.conflictBlocks
	if len(blocks) == 0 {
		return
	}
	idx := max(0, min(v.focus, len(blocks)-1))
	if ed != nil {
		ed.GoTo(editor.Pos{Line: blocks[idx].StartLine, Col: 0})
	}
	if v.ready && idx < len(v.hunks) {
		h := v.hunks[idx]
		if v.ours.ed != nil && h.HasOurs && !h.Ours.Empty() {
			v.ours.ed.ScrollTo(max(0, h.Ours.Start-2))
		}
		if v.theirs.ed != nil && h.HasTheirs && !h.Theirs.Empty() {
			v.theirs.ed.ScrollTo(max(0, h.Theirs.Start-2))
		}
	}
}

// clearMergeDecorations drops the editor decorations when the file
// leaves the conflict state.
func (a *App) clearMergeDecorations(ft *fileTab) {
	if ft.mergeView == nil {
		return
	}
	if ft.ed != nil {
		ft.ed.LineBackgrounds = nil
	}
	ft.mergeView = nil
	ft.conflictBlocks = nil
}
