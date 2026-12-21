package serow

// termmenu.go owns the terminal's dropdown menu (New terminal tab/window,
// splits, profile picks, default profile and settings), the separate
// terminal window launch, and the split-pane capability checks.

import (
	"os"
	"path/filepath"
	"strings"

	"github.com/egoist/mygo/ui"

	"github.com/antgroup/hugescm/internal/serow/i18n"
	"github.com/antgroup/hugescm/internal/serow/term"
)

// terminalWindowDir picks the directory a new terminal window starts in:
// the focused pane's live cwd, its start dir, the repository, the
// terminal form's launch dir, then the process cwd.
func (a *App) terminalWindowDir() string {
	if p := a.focusedTermPane(); p != nil && p.tv != nil {
		if d := p.tv.CWD(); d != "" {
			return d
		}
		if d := p.tv.StartDir(); d != "" {
			return d
		}
	}
	if root := a.repoRoot(); root != "" {
		return root
	}
	if a.surface == surfaceTerminal && a.surfaceDir != "" {
		return a.surfaceDir
	}
	if wd, err := os.Getwd(); err == nil {
		return wd
	}
	return ""
}

// newTerminalWindow opens a new top-level terminal window in the current
// terminal's directory, optionally pinned to a named profile.
func (a *App) newTerminalWindow(profile string) {
	a.newTerminalWindowAt(profile, "")
}

// newTerminalWindowAt opens a new top-level terminal window in dir, or
// the current terminal's directory when dir is empty.
func (a *App) newTerminalWindowAt(profile, dir string) {
	if dir == "" {
		dir = a.terminalWindowDir()
	}
	if _, err := a.openWindow(bootPlan{form: surfaceTerminal, path: dir, profile: profile, newWindow: true}); err != nil {
		a.toastDesc("error", i18n.T("Could not open terminal window"), err.Error())
	}
}

// termMenuCanSplit reports whether the focused pane can split: a live
// shell with room left in the pane tree.
func (a *App) termMenuCanSplit() bool {
	p := a.focusedTermPane()
	return p != nil && p.tv != nil && !p.tv.Exited.Load() && len(a.tabTermLeaves()) < termMaxPanes
}

// termMenu fills the terminal dropdown. The same menu serves the panel
// head and the terminal form's tab-strip chevron.
func (a *App) termMenu(m *ui.Menu) {
	profiles := a.termProfiles()
	def := effectiveDefaultProfileName(profiles, a.termDefaultProfile)
	inForm := a.surface == surfaceTerminal
	if inForm {
		m.Item(i18n.T("New terminal tab")).OnClick(func() { a.newTermTab() })
		if len(profiles) > 0 {
			m.Submenu(i18n.T("New terminal with profile"), func(sub *ui.Menu) {
				for _, p := range profiles {
					sub.Item(profileMenuLabel(p, p.Name == def)).OnClick(func() {
						a.newTermTabWithProfile(p.Name)
					})
				}
			})
		}
	}
	m.Item(i18n.T("New terminal window")).OnClick(func() {
		a.newTerminalWindow("")
	})
	m.Separator()
	canSplit := a.termMenuCanSplit()
	m.Item(i18n.T("Split pane right")).Disabled(!canSplit).OnClick(func() {
		a.splitFocusedPaneWithProfile(termAxisCols, "")
	})
	m.Item(i18n.T("Split pane down")).Disabled(!canSplit).OnClick(func() {
		a.splitFocusedPaneWithProfile(termAxisRows, "")
	})
	if len(profiles) > 0 {
		m.Submenu(i18n.T("Split with profile"), func(sub *ui.Menu) {
			for _, p := range profiles {
				sub.Item(profileMenuLabel(p, p.Name == def)).Disabled(!canSplit).OnClick(func() {
					a.splitFocusedPaneWithProfile(termAxisCols, p.Name)
				})
			}
		}).Disabled(!canSplit)
	}
	m.Separator()
	// Passive shell-integration verbs: read the observed markers; copying
	// and rerunning only happen on an explicit click.
	if p := a.focusedTermPane(); p != nil && p.tv != nil {
		a.termShellHistoryMenu(m, p)
	}
	if len(profiles) == 0 {
		m.Item(i18n.T("No profiles")).Disabled(true)
	} else {
		m.Submenu(i18n.T("Select default profile"), func(sub *ui.Menu) {
			for _, p := range profiles {
				sub.Item(p.Name).Radio(p.Name == def).OnClick(func() {
					a.setSettingDefaultProfile(p.Name)
				})
			}
		})
	}
	a.taskTerminalMenu(m)
	m.Item(i18n.T("Configure terminal settings")).OnClick(func() {
		a.openTerminalSettings()
	})
}

// openTerminalSettings opens (or focuses) Settings on the Terminal pane.
func (a *App) openTerminalSettings() {
	a.settingsWindowPane(1)
}

// termMenuRecentMax caps each shell-history submenu.
const termMenuRecentMax = 12

// termShellHistoryMenu adds the passive shell-integration verbs from the
// focused pane's observed markers: copy last command/output, the recent
// command picker, explicit rerun and the recent-directory picker.
func (a *App) termShellHistoryMenu(m *ui.Menu, p *termPane) {
	tv := p.tv
	caps := tv.ShellCapabilities()
	added := false
	if cmd, ok := caps.LastCommand(); ok && cmd.Line != "" && !cmd.Truncated {
		m.Item(i18n.T("Copy last command")).OnClick(func() {
			a.setClipboardFn(cmd.Line)
		})
		added = true
		if safeRerunLine(cmd.Line) && !tv.Exited.Load() {
			m.Item(i18n.T("Run last command")).OnClick(func() {
				a.rerunTermCommand(tv, cmd.Line)
			})
		}
	}
	if out, ok := tv.LastOutput(); ok && strings.TrimSpace(out.Text) != "" && !out.Truncated {
		m.Item(i18n.T("Copy last output")).OnClick(func() {
			a.setClipboardFn(out.Text)
		})
		added = true
	}
	if cmds := recentMenuCommands(caps.RecentCommands); len(cmds) > 0 {
		m.Submenu(i18n.T("Recent commands"), func(sub *ui.Menu) {
			for _, cmd := range cmds {
				item := sub.Item(menuCommandLabel(cmd.Line)).OnClick(func() {
					a.setClipboardFn(cmd.Line)
				})
				if cmd.HasExit && cmd.ExitCode != 0 {
					item.Subtitle(i18n.Sprintf("exit %d", cmd.ExitCode))
				}
			}
		})
		added = true
	}
	if dirs := recentMenuDirs(caps.RecentDirs); len(dirs) > 0 {
		m.Submenu(i18n.T("Recent directories"), func(sub *ui.Menu) {
			for _, dir := range dirs {
				item := sub.Item(compactHomePath(dir)).OnClick(func() {
					a.openTerminalInDir(dir)
				})
				item.Tooltip(i18n.T("Open a terminal in this directory"))
			}
		})
		added = true
	}
	if added {
		m.Separator()
	}
}

// recentMenuCommands lists unique completed commands newest first.
func recentMenuCommands(cmds []term.ShellCommand) []term.ShellCommand {
	out := make([]term.ShellCommand, 0, min(len(cmds), termMenuRecentMax))
	seen := make(map[string]bool, termMenuRecentMax)
	for i := len(cmds) - 1; i >= 0 && len(out) < termMenuRecentMax; i-- {
		c := cmds[i]
		if c.Line == "" || c.Truncated || seen[c.Line] {
			continue
		}
		seen[c.Line] = true
		out = append(out, c)
	}
	return out
}

// recentMenuDirs lists the observed directories newest first.
func recentMenuDirs(dirs []string) []string {
	out := make([]string, 0, min(len(dirs), termMenuRecentMax))
	for i := len(dirs) - 1; i >= 0 && len(out) < termMenuRecentMax; i-- {
		if d := strings.TrimSpace(dirs[i]); d != "" {
			out = append(out, d)
		}
	}
	return out
}

// menuCommandLabel bounds one command's menu label so a long pipeline
// cannot widen the menu off the window.
func menuCommandLabel(line string) string {
	const maxRunes = 80
	runes := []rune(line)
	if len(runes) <= maxRunes {
		return line
	}
	return string(runes[:maxRunes-1]) + "…"
}

// compactHomePath shortens a directory under the user's home to "~".
func compactHomePath(p string) string {
	home, err := os.UserHomeDir()
	if err != nil || home == "" {
		return p
	}
	if p == home {
		return "~"
	}
	sep := string(filepath.Separator)
	if strings.HasPrefix(p, home+sep) {
		return "~" + p[len(home):]
	}
	return p
}

// safeRerunLine reports a one-line command safe to submit as input.
func safeRerunLine(line string) bool {
	return line != "" && !strings.ContainsAny(line, "\r\n")
}

// rerunTermCommand submits one recent command line to the shell; it runs
// only from an explicit menu click.
func (a *App) rerunTermCommand(tv *term.View, line string) {
	if tv == nil || tv.Exited.Load() || !safeRerunLine(line) {
		return
	}
	tv.SendText(line + "\r")
}

// scrollTermCommand moves the focused shell to the previous or next
// command start row.
func (a *App) scrollTermCommand(dir int) {
	tv := a.termView
	if tv == nil {
		return
	}
	if dir < 0 {
		tv.ScrollToPrevCommand()
	} else {
		tv.ScrollToNextCommand()
	}
	a.invalidate()
}

// openTerminalInDir opens a terminal at dir: a new tab in the terminal
// form, a right split in an open workbench panel that still has room,
// else a new terminal window.
func (a *App) openTerminalInDir(dir string) {
	if dir == "" {
		return
	}
	if a.surface == surfaceTerminal {
		a.newTermTabAtDir(dir)
		return
	}
	if a.surface == surfaceFull && a.termOpen && !a.termCollapsed && a.termMenuCanSplit() {
		a.splitTermPaneAtDir(a.focusedTermPane(), termAxisCols, "", dir)
		return
	}
	a.newTerminalWindowAt("", dir)
}
