package serow

// composerface.go renders the commit composer's face: the amend header,
// the commit-options strip and menu, the inset draft sheet and the
// commit button. The draft state lives in composerstate.go.

import (
	"strings"

	"github.com/antgroup/hugescm/internal/serow/chrome"
	"github.com/antgroup/hugescm/internal/serow/i18n"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// ---- composer face ----

// composer binds the draft and commit button as the list card's foot
// segment.
func (a *App) composer(tk theme, sz metrics) {
	c := ui.Current()
	t := a.tab()
	if a.repoRoot() == "" {
		return // no repository, no composer
	}
	if t.commitClears() {
		t.commitMsg.OwnedWrite().Set("") // the UI thread owns the TextArea binding
	}
	staged := t.stagedSnapshot()
	n := len(staged)
	busy := t.committingNow()
	amending := t.amendingNow()
	label := "Commit"
	switch {
	case busy:
		label = "Committing…"
	case amending:
		label = "Amend commit"
	case n > 0:
		label = i18n.Sprintf("Commit %d file%s", n, pluralSuffix(n))
	}
	// The segment spans the column's full width so the box, rows and washes
	// share one inset; the top margin is the segment breathing.
	ui.Column().Style(s.Height(func() float32 { return composerBoxHeight(c, t, sz, amending) }), s.NoShrink(true), s.Width(s.Fill), s.Padding(sz.Gap), s.Margin(sz.Gap, 0, 0)).
		Children(func() {
			amending := t.amendingNow()
			if amending {
				a.composerAmendHeader(tk, sz, t)
			} else {
				a.composerOptionsRow(tk, sz, t)
			}
			a.composerBox(tk, sz, t, busy, amending, n, label)
		})
}

// composerBoxHeight sizes the composer between four body lines and 40%
// of the window, with the amend row when active.
func composerBoxHeight(c *ui.Context, t *workspaceTab, sz metrics, amending bool) float32 {
	// The box rides its content between four body lines and 40% of the
	// window; the amend header adds a row. The height is a binding: a
	// resize moves the window share and typing a line grows the draft.
	winH := c.Size().Get().Height
	boxLines := 1 + strings.Count(t.commitMsg.Get(), "\n")
	h := max(sz.BodyLine*4, min(float32(boxLines+1)*sz.BodyLine+4*sz.Mid, winH*0.4)) +
		// Rent for the button, gaps and breathing.
		sz.PrimaryH + sz.XS + 2*sz.SheetInset +
		sz.RowH // the amend header or the commit-options row
	if amending {
		h += sz.Gap
	}
	return h
}

// composerAmendHeader shows the tip being reworded and its cancel verb.
func (a *App) composerAmendHeader(tk theme, sz metrics, t *workspaceTab) {
	// The amend header shows the tip being reworded, even when a
	// History filter hides it from the list.
	short := "———————"
	if tip, ok := t.tipRow(); ok && tip.Hash != "" {
		short = tip.Hash[:min(7, len(tip.Hash))]
	}
	ui.Row().Style(s.NoShrink(true), s.Width(s.Fill), s.Align(s.Center), s.Gap(sz.Gap), s.Padding(0, 0, sz.Gap, 0)).Children(func() {
		i18n.Textf("Amending %s", short).Style(s.FontSize(sz.BodySize), s.TextColor(tk.Muted), s.Shrink(1), s.MinWidth(0))
		ui.Spacer().Style(s.Grow(1))
		cancel := ui.ButtonBase().Key("amend-cancel").Style(s.Width(sz.HeadBtn), s.Height(sz.HeadBtn), s.NoShrink(true), s.Align(s.Center), s.Justify(s.Center), s.Radius(sz.RadiusS), s.Hover(s.Background(tk.Hairline))).Label(i18n.T("Amend cancel"))

		cancel.Children(func() {
			// Use the icon family's X for cancel.
			chrome.IconEl("cancel-01", sz.Icon, tk.Muted)
		})
		cancel.OnClick(func() {
			t.cancelAmend()
		})
	})
}

// composerOptionsRow is the strip above the commit box: the active
// switches on the left and the Commit options menu on the right.
func (a *App) composerOptionsRow(tk theme, sz metrics, t *workspaceTab) {
	opts := t.commitOptsNow()
	var parts []string
	if opts.AllowEmpty {
		parts = append(parts, i18n.T("Allow empty"))
	}
	if opts.Sign {
		parts = append(parts, i18n.T("Signed"))
	}
	if opts.NoVerify {
		parts = append(parts, i18n.T("No hooks"))
	}
	ui.Row().Style(s.NoShrink(true), s.Width(s.Fill), s.Height(sz.RowH), s.Align(s.Center), s.Gap(sz.Gap), s.Padding(0, 0, sz.XS, 0)).Children(func() {
		if len(parts) > 0 {
			ui.Text(strings.Join(parts, " · ")).Style(s.FontSize(sz.MonoSize), s.TextColor(tk.Muted), s.Shrink(1), s.MaxLines(1), s.MinWidth(0))
		}
		ui.Spacer().Style(s.Grow(1))
		btn := ui.ButtonBase().Key("commit-options").
			Style(s.Height(sz.RowH), s.NoShrink(true), s.Padding(0, sz.XS), s.Radius(sz.RadiusS)).
			Label(i18n.T("Commit options"))
		btn.Style(chrome.HoverFace(tk))
		btn.Children(func() {
			ui.Row().Style(s.Align(s.Center), s.Gap(sz.XS)).Children(func() {
				i18n.Text("Options").Style(s.FontSize(sz.BodySize), s.TextColor(tk.Muted))
				chrome.IconEl("chevron-down", sz.Icon, tk.Muted)
			})
		})
		btn.PopoverMenuButton(func(m *ui.Menu) { a.buildCommitOptionsMenu(t, m) })
	})
}

// commitOptionsHeaderButton is the clean-tree entrance to the same
// menu: the composer is hidden then, yet Allow empty lives there.
func (a *App) commitOptionsHeaderButton(t *workspaceTab, tk theme, sz metrics) {
	btn := ui.ButtonBase().Key("commit-options-head").
		Style(s.Width(sz.HeadBtn), s.Height(sz.HeadBtn), s.NoShrink(true), s.Align(s.Center), s.Justify(s.Center), s.Radius(sz.RadiusS)).
		Label(i18n.T("Commit options"))
	btn.Style(chrome.HoverFace(tk))
	btn.Tooltip(i18n.T("Commit options"))
	btn.Children(func() { chrome.IconEl("settings-01", sz.Icon, tk.Muted) })
	btn.PopoverMenuButton(func(m *ui.Menu) { a.buildCommitOptionsMenu(t, m) })
}

// buildCommitOptionsMenu fills the commit options menu, showing only
// the switches the backend's capability bits claim.
func (a *App) buildCommitOptionsMenu(t *workspaceTab, m *ui.Menu) {
	b := t.remoteBackend()
	if b == nil {
		return
	}
	opts := t.commitOptsNow()
	if b.CanEmptyCommit() {
		m.Item(i18n.T("Allow empty commit")).Checked(opts.AllowEmpty).OnClick(func() {
			t.setCommitAllowEmpty(!opts.AllowEmpty)
		})
	}
	if b.CanSignCommit() {
		m.Item(i18n.T("Sign commit (-S)")).Checked(opts.Sign).OnClick(func() {
			t.setCommitSign(!opts.Sign)
		})
	}
	if b.CanSkipHooks() {
		m.Item(i18n.T("Skip hooks (--no-verify)")).Checked(opts.NoVerify).OnClick(func() {
			t.setCommitNoVerify(!opts.NoVerify)
		})
	}
}

// composerBox paints the inset draft sheet and its commit button.
func (a *App) composerBox(tk theme, sz metrics, t *workspaceTab, busy, amending bool, n int, label string) {
	// The commit box is an inset sheet; focus adds the accent stroke.
	var draft ui.Element
	box := ui.Column().Style(s.Grow(1), s.MinHeight(0), s.Width(s.Fill), s.Radius(sz.SheetRadius), s.Padding(sz.SheetInset), s.Gap(sz.XS)).
		Label("commit box")
	box.Draw(func(p *ui.Painter, r ui.Rect) {
		p.FillRadii(r, chrome.UniformCorners(sz.SheetRadius), tk.CodeBg)
		if draft.Focused() {
			p.Border(r, tk.AccentBorder, sz.HairlineW, sz.SheetRadius)
		}
	})
	box.Children(func() {
		draft = ui.TextArea(t.commitMsg).
			Placeholder(i18n.T("Commit message…")).Label("Commit message")
		draft.Style(s.Width(s.Fill), s.Height(s.Fill), s.Grow(1), s.MinHeight(0), s.Radius(sz.SheetRadius), s.Background(tk.CodeBg), s.BorderWidth(0))
		if a.focusComposer {
			a.focusComposer = false
			draft.Focus()
		}
		a.composerCommitButton(tk, sz, t, busy, amending, n, label)
	})
}

// composerCommitButton paints the commit action with its disabled gate
// and the reason tooltip under the pointer.
func (a *App) composerCommitButton(tk theme, sz metrics, t *workspaceTab, busy, amending bool, n int, label string) {
	// No message, no staged change (unless Allow empty is on) or an
	// unresolved conflict disables the commit button.
	unresolved := t.mergeSnapshot().Unresolved()
	opts := t.commitOptsNow()
	canCommit := !busy && strings.TrimSpace(t.commitMsg.Peek()) != "" &&
		(amending || n != 0 || opts.AllowEmpty) && unresolved == 0
	bg, fg := tk.AccentBg, tk.OnAccent
	if !canCommit {
		bg, fg = tk.Sunken, tk.Faint
	}
	btn := ui.ButtonBase().Key("commit").
		Style(s.Width(s.Fill), s.Height(sz.PrimaryH), s.NoShrink(true), s.Align(s.Center), s.Justify(s.Center), s.Radius(sz.ControlRadius), s.Background(bg)).Disabled(!canCommit).
		Label("Commit action")
	if !canCommit {
		// A disabled button now carries its reason under the
		// pointer, where the greyed face alone would puzzle.
		reason := "Stage changes to commit"
		switch {
		case unresolved > 0:
			reason = "Resolve conflicts first"
		case busy:
			reason = "A commit is already running"
		case strings.TrimSpace(t.commitMsg.Peek()) == "":
			reason = "Write a commit message first"
		}
		btn.Tooltip(reason)
	}
	btn.Children(func() {
		i18n.Text(label).Style(s.FontSize(sz.BodySize), s.FontWeight(600), s.TextColor(fg))
	})
	btn.OnClick(func() {
		if amending {
			go t.amendLast(t.commitMsg.Peek())
		} else {
			go t.commitStaged(t.commitMsg.Peek())
		}
	})
}
