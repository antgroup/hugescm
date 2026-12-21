package serow

// conflictface.go is the merge conflict surface around the merge
// editor: the list column's in-progress banner, the continue/abort
// confirms, and the block edits the merge editor's verbs run.

import (
	"strings"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/editor"

	"github.com/antgroup/hugescm/internal/serow/chrome"
	"github.com/antgroup/hugescm/internal/serow/git"
	"github.com/antgroup/hugescm/internal/serow/i18n"
)

// mergeBanner is the sidebar's in-progress operation card: the count,
// Review, Continue and Abort. It stands above the view body in every
// view, so a conflict left by a pull is never invisible.
func (a *App) mergeBanner(t *workspaceTab, tk theme, sz metrics) {
	if t == nil {
		return
	}
	st := t.mergeSnapshot()
	if !st.Active() {
		return
	}
	kind := mergeKindLabel(st.Kind)
	n := st.Unresolved()
	ui.Column().Style(s.NoShrink(true), s.Width(s.Fill), s.Padding(sz.XS, sz.Gap), s.Gap(sz.XS),
		s.Background(tk.Sunken2), s.Radius(sz.RadiusS)).Children(func() {
		ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(sz.XS)).Children(func() {
			chrome.IconEl("git-compare", sz.Icon, tk.DeleText)
			i18n.Text(strings.ToUpper(i18n.Sprintf("%s in progress", kind))).
				Style(s.FontSize(sz.CapsSize), s.LetterSpacing(sz.LetterSpace), s.TextColor(tk.DeleText), s.Grow(1), s.MaxLines(1), s.MinWidth(0))
			note := i18n.T("All conflicts resolved")
			if n > 0 {
				note = i18n.Sprintf("%d file%s unresolved", n, pluralSuffix(n))
			}
			i18n.Text(note).Style(s.FontSize(sz.BodySize), s.TextColor(tk.Muted), s.NoShrink(true), s.MaxLines(1))
		})
		ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(sz.XS)).Children(func() {
			ui.Spacer().Style(s.Grow(1))
			if n > 0 {
				btn := a.mergeBannerButton("conflict-review", i18n.T("Review conflicts"), i18n.T("Review"), tk, sz)
				btn.OnClick(func() { a.reviewConflicts(t) })
			}
			cont := a.mergeBannerButton("conflict-continue", i18n.Sprintf("Continue %s", kind), i18n.T("Continue"), tk, sz).
				Disabled(n > 0 || t.conflictsDirty() || !st.CanContinue())
			if !st.CanContinue() {
				cont.Tooltip(i18n.T("Continue this operation in a terminal"))
			}
			cont.OnClick(func() { a.promptMergeOp("continue") })
			abort := a.mergeBannerButton("conflict-abort", i18n.Sprintf("Abort %s", kind), i18n.T("Abort"), tk, sz)
			abort.OnClick(func() { a.promptMergeOp("abort") })
		})
	})
}

// mergeBannerButton builds one compact action in the sidebar banner:
// the accessible label is the full verb, the face the short word.
func (a *App) mergeBannerButton(key, label, text string, tk theme, sz metrics) ui.Element {
	btn := ui.ButtonBase().Key(key).Label(label).
		Style(s.Height(sz.RowH), s.NoShrink(true), s.Radius(sz.RadiusS), s.Padding(0, sz.XS), s.Align(s.Center), s.Justify(s.Center))
	btn.Style(chrome.HoverFace(tk))
	btn.Children(func() {
		i18n.Text(text).Style(s.FontSize(sz.StatusText), s.TextColor(tk.AccentText), s.NoShrink(true), s.MaxLines(1))
	})
	return btn
}

// reviewConflicts opens the first unresolved file's editor.
func (a *App) reviewConflicts(t *workspaceTab) {
	st := t.mergeSnapshot()
	if len(st.Files) == 0 {
		return
	}
	a.openCodeTab(t, st.Files[0].Path)
}

// promptMergeOp opens the continue/abort confirm.
func (a *App) promptMergeOp(action string) {
	a.mu.Lock()
	if a.confirm.mergeOp.Peek() {
		a.mu.Unlock()
		return
	}
	a.confirm.mergeOpAction = action
	a.confirm.mergeOp.Set(true)
	a.mu.Unlock()
	a.invalidate()
}

// mergeOpDialog draws the operation confirm.
func (a *App) mergeOpDialog() {
	if !a.confirm.mergeOp.Peek() {
		return
	}
	t := a.tab()
	if t == nil {
		a.confirm.mergeOp.Set(false)
		return
	}
	kind := mergeKindLabel(t.mergeSnapshot().Kind)
	action := a.confirm.mergeOpAction
	if action == "abort" {
		msg := i18n.Sprintf("Abort this %s? The conflict resolutions and worktree changes are discarded.", strings.ToLower(kind))
		ui.AlertDialog(a.confirm.mergeOp, i18n.Sprintf("Abort %s", kind), msg,
			ui.AlertButton{Label: i18n.T("Cancel")},
			ui.AlertButton{Label: i18n.T("Yes, abort"), Destructive: true, OnClick: func() { t.abortOperation() }})
		return
	}
	msg := i18n.Sprintf("Continue this %s? The resolved result is committed now.", strings.ToLower(kind))
	ui.AlertDialog(a.confirm.mergeOp, i18n.Sprintf("Continue %s", kind), msg,
		ui.AlertButton{Label: i18n.T("Cancel")},
		ui.AlertButton{Label: i18n.T("Yes, continue"), OnClick: func() { t.continueOperation() }})
}

// takeConflictSide replaces one marker block with the chosen text, in
// one undoable edit.
func (a *App) takeConflictSide(t *workspaceTab, ft *fileTab, block git.ConflictBlock, side git.ConflictSide) {
	if ft.ed == nil {
		return
	}
	if block.Start < 0 || block.End > ft.ed.Buffer.Len() || block.Start > block.End {
		return // a stale block: the next frame re-parses
	}
	ft.ed.Buffer.Edit(editor.Edit{Start: block.Start, End: block.End, Text: block.Take(side)})
	ft.ed.GoTo(editor.Pos{Line: block.StartLine, Col: 0})
	// The next frame re-parses the markers and lays the decorations again.
	a.invalidate()
}

// markConflictResolved stages the file once no marker block remains.
func (a *App) markConflictResolved(t *workspaceTab, ft *fileTab) {
	if ft.ed == nil {
		return
	}
	blocks := git.ParseConflictBlocks(ft.ed.Buffer.String())
	if len(blocks) > 0 {
		a.toast("error", "Resolve every conflict block first")
		return
	}
	snap := ft.ed.Buffer.Snapshot()
	dirty := snap.Version() != ft.savedAt()
	t.markResolved(ft.path, bufferBytes(snap), dirty, snap.Version())
}
