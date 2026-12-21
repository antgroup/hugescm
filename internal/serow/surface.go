package serow

// surface.go renders the single-form windows. A form owns the whole
// plate: no rail, no file tab bar and no status bar. Diagnostics and editor
// are the first forms; terminal joins them in a later batch.

import (
	"os"
	"path/filepath"
	"strings"
	"unicode/utf8"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"github.com/antgroup/hugescm/internal/serow/chrome"
	"github.com/antgroup/hugescm/internal/serow/i18n"
)

// surfaceView paints one non-full form and the overlays it owns.
func (a *App) surfaceView(tk theme, sz metrics) {
	switch a.surface {
	case surfaceDiagnostics:
		a.diagnosticsSurface(tk, sz)
	case surfaceEditor:
		a.editorSurface(tk, sz)
	case surfaceTerminal:
		a.terminalSurface(tk, sz)
	}
	// The cheat sheet is available in every single-face window too.
	a.onKey("shortcuts", func() { a.shortcutsToggle() })
	a.shortcutsDialog()
	// The overlays a single-face window still needs: change/dirty
	// confirms, the save conflict and the app-level unsaved gate.
	a.diagnosticsConfirmDialog()
	a.saveConflictDialog()
	a.dirtyCloseDialog()
	if a.confirm.closeIdx >= 0 {
		a.pendingCloseRun()
	}
	a.unsavedDialog()
}

// anyTermMouseReporting reports whether a visible shell has mouse reporting
// on; the canvas drops its menu trigger while it does. Parked repositories'
// shells and inactive terminal-form tabs are not visible, so they do not
// count.
func (a *App) anyTermMouseReporting() bool {
	for _, p := range a.tabTermLeaves() {
		if tv := p.tv; tv != nil && tv.Surf != nil && tv.Surf.MouseReporting() {
			return true
		}
	}
	return false
}

// diagnosticsSurface is the repository diagnostics alone: a top identity band over
// the bubble map and the findings/checks panel. The form always keeps the
// map layout; before a map lands the stage stands with a placeholder.
func (a *App) diagnosticsSurface(tk theme, sz metrics) {
	c := ui.Current()
	// The split's clamp is a starting budget, not a followed value: the
	// diagnostics remounts on data landings, and a resize only re-clamps then.
	winW := c.Size().Peek().Width
	t := a.tab()
	// The diagnostics-only form has no list column to run diagnosticsBody's lazy
	// start, so the sweep begins here; diagnosticsStart is the once-guard and
	// leaves diagnosticsRun false until the backend exists.
	if t != nil && t.diagnosticsStart() {
		go t.loadDiagnostics()
	}
	a.windowPlate(tk, sz, func() {
		if t == nil {
			a.surfaceEmpty(tk, sz, "No repository to diagnose")
			return
		}
		ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill), s.MinWidth(0), s.MinHeight(0)).Children(func() {
			a.diagnosticsHeader(tk, sz)
			ui.Row().Style(s.Grow(1), s.MinHeight(0), s.Align(s.Stretch), s.Padding(sz.Pad, sz.Pad, sz.Pad, sz.Pad)).Children(func() {
				// diagnosticsMiddle budgets for the rail in the full workbench;
				// this window has none, so hand it the width the split may use.
				a.diagnosticsMiddleSurface(tk, sz, t, winW+sz.Rail)
			})
		})
	})
}

// diagnosticsHeader is the form's top band: the view's name at the title
// voice and the repository it belongs to, cleared past the window controls
// so the map never paints under the traffic lights.
func (a *App) diagnosticsHeader(tk theme, sz metrics) {
	c := ui.Current()
	bar := c.TitleBar()
	root := a.repoRoot()
	title := i18n.T("Repository Diagnostics")
	ui.Row().Style(
		s.Dynamic(func() s.Attr {
			b := bar.Get()
			left := b.Left
			if left > 0 {
				left += sz.TitlePad
			} else {
				left = sz.Pad
			}
			return s.Of(s.Height(chrome.StripRowHeight(sz, b.Height)), s.Padding(0, sz.Pad, 0, left))
		}),
		s.NoShrink(true), s.Width(s.Fill), s.Align(s.Center), s.Gap(sz.Gap),
	).DragWindow().
		Children(func() {
			// The window title style: the hidden title bar has no native
			// text, so the form names itself the way the settings window
			// does rather than as a small-caps section head.
			i18n.Text("Repository Diagnostics").Style(s.FontSize(sz.TitleSize), s.FontWeight(600), s.TextColor(tk.Ink), s.NoShrink(true))
			if root != "" {
				ui.Spacer().Style(s.Grow(1))
				ui.Row().Style(s.Align(s.Center), s.Gap(sz.XS), s.MinWidth(0)).Children(func() {
					chrome.IconEl("folder-01", sz.Icon, tk.Muted)
					ui.Text(func() string {
						b := bar.Get()
						left := max(b.Left, sz.Pad)
						if b.Left > 0 {
							left += sz.TitlePad
						}
						avail := c.Size().Get().Width - left - float32(len([]rune(title)))*sz.TitleSize*0.62 - sz.Icon - 4*sz.Gap - sz.Pad
						chars := int(avail / (sz.BodySize * 0.6))
						return shortRepoPath(root, chars)
					}).Style(s.FontSize(sz.BodySize), s.TextColor(tk.Muted), s.Shrink(1), s.MaxLines(1), s.MinWidth(0))
				})
			}
		})
}

// shortRepoPath renders a repository root for the header band: the user's
// home reads as ~ and an overlong path keeps its tail, where the repository
// directory itself sits.
func shortRepoPath(root string, maxChars int) string {
	home, _ := os.UserHomeDir()
	return shortenRepoPath(root, home, string(filepath.Separator), maxChars)
}

// shortenRepoPath is shortRepoPath's platform-neutral core, parameterized
// by separator and home so both Unix and Windows forms are testable on
// every host.
func shortenRepoPath(root, home, sep string, maxChars int) string {
	if root == "" {
		return ""
	}
	if home != "" {
		switch {
		case root == home:
			root = "~"
		case strings.HasPrefix(root, home+sep):
			root = "~" + root[len(home):]
		}
	}
	if maxChars <= 0 || utf8.RuneCountInString(root) <= maxChars {
		return root
	}
	prefix := ""
	rest := root
	switch {
	case strings.HasPrefix(root, "~"+sep):
		prefix, rest = "~"+sep, root[len("~"+sep):]
	case len(root) >= 3 && root[1] == ':' && root[2:3] == sep:
		prefix, rest = root[:3], root[3:]
	case strings.HasPrefix(root, sep):
		prefix, rest = sep, root[len(sep):]
	}
	var segs []string
	for seg := range strings.SplitSeq(strings.TrimSuffix(rest, sep), sep) {
		if seg != "" {
			segs = append(segs, seg)
		}
	}
	if len(segs) == 0 {
		return root
	}
	ell := "…" + sep
	tail := segs[len(segs)-1]
	for i := len(segs) - 2; i >= 0; i-- {
		next := segs[i] + sep + tail
		if utf8.RuneCountInString(prefix)+utf8.RuneCountInString(ell)+utf8.RuneCountInString(next) > maxChars {
			break
		}
		tail = next
	}
	return prefix + ell + tail
}

// editorTabBar puts the file tab strip in the editor form's top band:
// the workbench's file chips, past the traffic lights, with the active
// file lifted on the window plane above the editor.
func (a *App) editorTabBar(t *workspaceTab, tk theme, sz metrics) {
	a.editorTabBand(t, tk, sz)
}

// editorSurface is one file's editor alone. The file came either from a
// repository (LSP, diff and blame stay) or from outside one (the simple
// face), and the surface renders whichever its tab holds.
func (a *App) editorSurface(tk theme, sz metrics) {
	t := a.tab()
	a.windowPlate(tk, sz, func() {
		if t == nil || t.activeFileTab() == nil {
			a.surfaceEmpty(tk, sz, "No file to edit")
			return
		}
		ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill), s.MinWidth(0), s.MinHeight(0)).Children(func() {
			a.editorTabBar(t, tk, sz)
			if a.errMsg() != "" {
				a.errorBanner(tk, sz)
			}
			a.mainTabContent(t)
		})
	})
	// The editor's own keymap owns find, goto and completion; the window
	// registers only the verbs that belong to the tab as a whole.
	a.onKey("save", func() { a.saveFace() })
	a.onKey("format_document", func() { a.formatActiveCode() })
	a.onKey("code_actions", func() { a.openCodeActions() })
	a.onKey("rename_symbol", func() { a.renameActiveCode() })
	a.onKey("toggle_preview", func() { a.togglePreviewFace() })
	a.onKey("close_tab", func() {
		if a.mainWin != nil {
			a.mainWin.Close() // the unsaved gate holds a dirty close
		}
	})
}

// terminalSurface is the terminal alone: a session strip over the zoomed
// panel. The panel's zoom and close controls are hidden; the strip owns
// tabs and the window chrome owns closing.
func (a *App) terminalSurface(tk theme, sz metrics) {
	if len(a.termTabSet) == 0 {
		a.windowPlate(tk, sz, func() {
			a.surfaceEmpty(tk, sz, "No terminal session")
		})
		return
	}
	a.windowPlate(tk, sz, func() {
		c := ui.Current()
		win := c.Size().Peek()
		bar := c.TitleBar().Peek()
		a.mu.Lock()
		a.termWinW, a.termWinH = win.Width, win.Height
		a.termBandH = chrome.TabBandHeight(sz, bar.Height)
		a.mu.Unlock()
		ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill), s.MinWidth(0), s.MinHeight(0)).Children(func() {
			a.terminalTabBar(tk, sz)
			a.terminalPanel(tk, sz, true)
			a.terminalFloats(tk, sz)
		})
	})
	// Only the terminal's own verbs: tabs, splits, pane focus and find.
	// Save, the Command Center and workspace search belong to other forms.
	a.onKey("new_terminal_tab", func() { a.newTermTab() })
	a.onKey("term_next_tab", func() { a.cycleTermTab(1) })
	a.onKey("term_prev_tab", func() { a.cycleTermTab(-1) })
	a.onKey("split_right", func() {
		if a.termPaneHasKeys() {
			a.splitFocusedPane(termAxisCols)
		}
	})
	a.onKey("split_down", func() {
		if a.termPaneHasKeys() {
			a.splitFocusedPane(termAxisRows)
		}
	})
	a.onKey("close_pane", func() {
		if a.termPaneHasKeys() {
			a.closeFocusedPane()
		}
	})
	a.onKey("float_pane", func() {
		if a.termPaneHasKeys() {
			a.floatFocusedPane()
		}
	})
	a.onKey("zoom_pane", func() {
		if a.termPaneHasKeys() {
			a.zoomFocusedPane()
		}
	})
	for _, nav := range []struct {
		id string
		dx int
		dy int
	}{
		{"focus_left", -1, 0}, {"focus_right", 1, 0},
		{"focus_up", 0, -1}, {"focus_down", 0, 1},
	} {
		a.onKey(nav.id, func() {
			if a.termPaneHasKeys() {
				a.moveTermFocus(nav.dx, nav.dy)
			}
		})
	}
	a.onKey("terminal_search", func() {
		if a.termSearchOwnsKeys() {
			a.toggleTermSearch()
		}
	})
	a.onKey("term_prev_command", func() {
		if a.termPaneHasKeys() {
			a.scrollTermCommand(-1)
		}
	})
	a.onKey("term_next_command", func() {
		if a.termPaneHasKeys() {
			a.scrollTermCommand(1)
		}
	})
}

// surfaceEmpty is a single-face window's no-content state.
func (a *App) surfaceEmpty(tk theme, sz metrics, note string) {
	ui.Row().Style(s.Width(s.Fill), s.Height(s.Fill), s.Justify(s.Center), s.Align(s.Center)).Children(func() {
		i18n.Text(note).Style(s.FontSize(sz.BodySize), s.TextColor(tk.Muted))
	})
}

// diagnosticsConfirmDialog is the diagnostics verbs' one confirm; both the full
// workbench and the diagnostics-only form render it.
func (a *App) diagnosticsConfirmDialog() {
	if !a.confirm.diagnostics.Peek() {
		return
	}
	kind, target := a.confirm.diagnosticsKind, a.confirm.diagnosticsTgt
	title, msg, verb := diagnosticsConfirmCopy(kind, target)
	ui.AlertDialog(a.confirm.diagnostics, i18n.T(title), msg,
		ui.AlertButton{Label: i18n.T("Cancel")},
		ui.AlertButton{Label: i18n.T(verb), OnClick: func() {
			if t := a.tab(); t != nil {
				go t.runDiagnosticsAction(kind, target)
			}
		}})
}

// dirtyCloseDialog is the file tab's own three-way close confirm.
func (a *App) dirtyCloseDialog() {
	if !a.confirm.dirty.Peek() {
		return
	}
	t := a.tab()
	idx, key := a.confirm.dirtyIdx, a.confirm.dirtyKey
	if t == nil || idx >= len(t.openFiles) || fileTabIdent(&t.openFiles[idx]) != key {
		a.confirm.dirty.Set(false)
		return
	}
	msg := i18n.Sprintf("%v has unsaved edits. Save them to the worktree before the tab closes, or leave them.",
		t.openFiles[idx].path)
	ui.AlertDialog(a.confirm.dirty, i18n.T("Unsaved edits"), msg,
		ui.AlertButton{Label: i18n.T("Cancel")},
		ui.AlertButton{Label: i18n.T("Discard"), Destructive: true, OnClick: func() { a.dirtyCloseConfirmed(1) }},
		ui.AlertButton{Label: i18n.T("Save & close"), OnClick: func() { a.dirtyCloseConfirmed(2) }})
}

// unsavedDialog is the app-level gate for a dirty window close or a
// repository switch.
func (a *App) unsavedDialog() {
	if !a.unsavedConfirm.Peek() {
		return
	}
	verb, place := "Save & quit", "closing"
	if a.unsavedAction == unsavedOpen {
		verb, place = "Save & switch", "switching repositories"
	}
	msg := i18n.Sprintf("%d files have unsaved edits. Save them before %s, or leave them.", a.unsavedN, place)
	if a.unsavedN == 1 {
		msg = i18n.Sprintf("1 file has unsaved edits. Save it before %s, or leave it.", place)
	}
	ui.AlertDialog(a.unsavedConfirm, i18n.T("Unsaved edits"), msg,
		ui.AlertButton{Label: i18n.T("Cancel"), OnClick: a.unsavedCancel},
		ui.AlertButton{Label: i18n.T("Discard"), Destructive: true, OnClick: func() { a.unsavedAnswered(1) }},
		ui.AlertButton{Label: i18n.T(verb), OnClick: func() { a.unsavedAnswered(2) }})
}
