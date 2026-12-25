package settings

// panes.go renders the five settings sections: appearance, terminal,
// keyboard, startup and about.

import (
	"math"
	"runtime"
	"strconv"
	"strings"

	"github.com/antgroup/hugescm/internal/config"
	"github.com/antgroup/hugescm/internal/serow/chrome"
	"github.com/antgroup/hugescm/internal/serow/i18n"
	"github.com/antgroup/hugescm/internal/serow/keymap"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// appearancePane renders the type world and the preview.
func appearancePane(ch Chrome, h *Host) {
	// UI and Code are separate modules: each owns its family and size, so
	// changing one never reads as changing the other. The UI size rides
	// Apple HIG's ladder; the code size is a free number (an editor scale
	// is not an interface scale).
	card(ch, "Interface", func() {
		uiSel := h.UIFont
		if uiSel == "" {
			uiSel = "System default"
		}
		row(ch, "UI font", func() {
			controlBox(ControlW, func() {
				selectField(ch, "UI font", fontOptionsWith(h.FontOptions(false), h.UIFont), ui.NewSignal(uiSel), func(v string) {
					h.SetUIFont(systemWord(v))
				})
			})
		})
		langSel := languageDisplay(h.Language)
		row(ch, "Language", func() {
			controlBox(ControlW, func() {
				selectField(ch, "Language", []string{"System default", "English", "简体中文"}, ui.NewSignal(langSel), func(v string) {
					h.SetLanguage(languageWord(v))
				})
			})
		})
		uiSizeRow(ch, h)
		// The global zoom: mygo scales text, icons and geometry as one.
		// A stepper (not a tier word) because the ask is a continuous
		// "make it bigger", and the 5% step keeps the pixel grid calm.
		numberRow(ch, "Zoom (%)", "UI zoom", float64(h.ZoomPct),
			float64(config.MinZoomPct), float64(config.MaxZoomPct), 5, func(v float64) { h.SetZoom(int(v)) })
		// The process readout is chrome, not a document fact: keep it
		// switchable so a quiet status bar is one click away.
		processReadout := h.ProcessReadout
		switchRow(ch, "Process readout", ui.NewSignal(processReadout), "Process readout", h.SetProcessReadout)
		glass := h.Glass
		switchRow(ch, "Glass", ui.NewSignal(glass), "Glass", h.SetGlass)
	})
	card(ch, "Code", func() {
		codeSel := h.CodeFont
		if codeSel == "" {
			codeSel = "System default"
		}
		row(ch, "Code font", func() {
			controlBox(ControlW, func() {
				selectField(ch, "Code font", fontOptionsWith(h.FontOptions(true), h.CodeFont), ui.NewSignal(codeSel), func(v string) {
					h.SetCodeFont(systemWord(v))
				})
			})
		})
		numberRow(ch, "Code size", "Code size value", float64(h.CodeSize),
			float64(config.MinCodePt), float64(config.MaxCodePt), 1, func(v float64) { h.SetCodeSize(int(v)) })
		minimap := h.Minimap
		switchRow(ch, "Minimap", ui.NewSignal(minimap), "Minimap", h.SetMinimap)
	})
	// The preview card: the two voices over the paper — the UI voice at
	// the body size, the code voice at the mono size and the code family,
	// both reading the LIVE size sheet so a tier switch lands on flush.
	// The pane's anchor card (Grow 1): the column's residue is the card's
	// own breathing, not the floor's dead air.
	card(ch, "Preview", func() {
		tk, sz := ch.Theme, ch.Metrics
		ui.Column().Style(s.Width(s.Fill), s.Background(tk.CodeBg), s.Radius(sz.SheetRadius), s.Overflow(s.Clip), s.Padding(sz.SheetInset), s.Gap(sz.Gap)).Children(func() {
			i18n.Text("The quick brown fox · 0123 · serow").Style(s.FontSize(sz.BodySize), s.TextColor(tk.Ink), s.SingleLine(true)).Label(i18n.T("Font preview"))
			i18n.Text("func main() { fmt.Println(\"serow\") } // 0123").Style(s.Font(ch.MonoFont), s.FontSize(sz.MonoSize), s.TextColor(tk.Muted), s.SingleLine(true)).Label(i18n.T("Code preview"))
		})
	})
}

// terminalPane is the shell's own face: font family/size/line
// height/ligatures, cursor, contrast and the theme catalog.
func terminalPane(ch Chrome, h *Host) {
	tk, sz := ch.Theme, ch.Metrics
	cursors := 0
	for i, w := range []string{"beam", "block", "underline"} {
		if w == h.TermCursor {
			cursors = i
		}
	}
	card(ch, "Font", func() {
		famSel := h.TermFontFamily
		if famSel == "" {
			famSel = "System default"
		}
		row(ch, "Family", func() {
			controlBox(ControlW, func() {
				selectField(ch, "Terminal font family", fontOptionsWith(h.FontOptions(true), h.TermFontFamily), ui.NewSignal(famSel), func(v string) {
					h.SetFontFamily(systemWord(v))
				})
			})
		})
		numberRow(ch, "Size (pt)", "Terminal font size", float64(h.TermFontPt),
			float64(config.MinFontPt), float64(config.MaxFontPt), 1, func(v float64) { h.SetFontPt(int(v)) })
		lineH := h.TermLineHeight
		if lineH == 0 {
			lineH = 1
		}
		numberRow(ch, "Line height", "Terminal line height", lineH, 1.0, 2.0, 0.05, h.SetLineHeight)
		lig := h.TermLigatures
		switchRow(ch, "Ligatures", ui.NewSignal(lig), "Terminal ligatures", h.SetLigatures)
		boldSel := boldColorDisplay(h.TermBoldColor.Peek())
		row(ch, "Bold color", func() {
			controlBox(ControlW, func() {
				selectField(ch, "Bold color", []string{"Auto", "bright", "Custom"}, ui.NewSignal(boldSel), func(v string) {
					h.SetBoldColor(boldColorWord(v, h.TermBoldColor.Get()))
				})
			})
		})
		if boldSel == "Custom" {
			row(ch, "Custom ink", func() {
				controlBox(ControlW, func() {
					var in ui.Element
					field(ch, func() bool { return in.Focused() }, func() {
						in = ui.TextInput(h.TermBoldColor).
							Placeholder("#RRGGBB").Style(s.Width(s.Fill), s.Height(FieldH), s.BorderWidth(0), s.Background(s.Transparent)).
							Label(i18n.T("Custom bold ink")).
							OnChange(func() { h.SetBoldColor(h.TermBoldColor.Get()) })
					})
				})
			})
		}
		row(ch, "Codepoint Map", func() {
			ui.Column().Style(s.Width(ControlW), s.NoShrink(true), s.Align(s.End)).Children(func() {
				edit := ui.ButtonBase().Key("settings-codepoint-map").
					Style(s.Width(96), s.Height(FieldH), s.NoShrink(true), s.Radius(sz.ControlRadius),
						s.Background(tk.Sunken), s.Align(s.Center), s.Justify(s.Center)).
					Role(ui.RoleButton).Label(i18n.T("Edit codepoint map"))
				edit.Style(chrome.HoverFace(tk))
				edit.Children(func() {
					i18n.Text("Edit").Style(s.FontSize(sz.BodySize), s.TextColor(tk.Ink))
				})
				edit.OnClick(func() {
					if h.CodeMap.Edit != nil {
						h.CodeMap.Edit()
					}
				})
			})
		})
	})
	card(ch, "Cursor", func() {
		row(ch, "Shape", func() {
			controlBox(ControlW, func() {
				segmented(ch, ui.NewSignal(cursors), "Cursor shape",
					[]string{"Beam", "Block", "Underline"},
					[]string{"beam", "block", "underline"}, func(v int) {
						h.SetCursor([]string{"beam", "block", "underline"}[v])
					})
			})
		})
		blink := h.TermCursorBlink
		switchRow(ch, "Blinking cursor", ui.NewSignal(blink), "Blinking cursor", h.SetBlink)
		i18n.Text("Blink and shape apply live; a running program may still set its own cursor.").Style(s.FontSize(sz.BodySize), s.TextColor(tk.Faint), s.MaxLines(2))
	})
	card(ch, "Theme", func() {
		themeSel := h.TermTheme
		if themeSel == "" {
			themeSel = "default"
		}
		row(ch, "Theme", func() {
			controlBox(ControlW, func() {
				selectField(ch, "Theme select", h.TermThemeNames, ui.NewSignal(themeSel), func(v string) {
					h.SetTheme(v)
				})
			})
		})
		follow := h.FollowSystem
		switchRow(ch, "Follow System", ui.NewSignal(follow), "Follow System", h.SetFollowSystem)
		lightOn := h.TermLightOpt
		switchRow(ch, "Light Theme Optimization", ui.NewSignal(lightOn), "Light Theme Optimization", h.SetLightOpt)
		themePreview(ch, h)
	})
}

// themePreview paints a small terminal transcript in the selected theme's
// own palette, so the pick reads before a shell re-bakes.
func themePreview(ch Chrome, h *Host) {
	tk, sz := ch.Theme, ch.Metrics
	th := h.PreviewTheme(h.TermTheme)
	th.ApplyLightOpt(h.TermLightOpt)
	type span struct {
		text string
		col  s.Color
		bold bool
	}
	lines := [][]span{
		{{"user@serow", th.ANSI[2], false}, {" ~/repo", th.ANSI[4], false}, {" (main*)", th.ANSI[5], false}, {" $ ", th.FG.Alpha(0.55), false}, {"make test", th.FG, false}},
		{{"modified:", th.ANSI[1], false}, {" view.go  ", th.FG, false}, {" ?? wip", th.ANSI[3], false}},
		{{"@@ view.go:42", th.ANSI[6], false}, {"  - stale parse", th.ANSI[1], false}, {"  + fresh path", th.ANSI[2], false}},
		{{"painted with the theme", th.ANSI[3], true}, {" ▌", th.Cursor, false}},
	}
	ui.Column().Style(s.Width(s.Fill), s.NoShrink(true), s.Background(th.BG), s.BorderWidth(sz.HairlineW),
		s.BorderColor(tk.Hairline), s.Radius(sz.ControlRadius), s.Padding(12), s.Gap(3)).Label(i18n.T("Theme preview")).
		Children(func() {
			for _, spans := range lines {
				ui.Row().Style(s.Width(s.Fill), s.NoShrink(true), s.Align(s.Center)).Children(func() {
					for _, sp := range spans {
						w := 400
						if sp.bold {
							w = 700
						}
						ui.Text(sp.text).Style(s.Font(ch.MonoFont), s.FontSize(sz.MonoSize), s.TextColor(sp.col), s.FontWeight(w), s.SingleLine(true))
					}
				})
			}
		})
}

// keyboardPane lists every configurable action grouped by the face it
// acts on. A row's chord button opens the one-line chord editor.
func keyboardPane(ch Chrome, h *Host) {
	tk, sz := ch.Theme, ch.Metrics
	// One card per group, in the cheat sheet's reading order. The catalog
	// outgrows the book, so it rides its own scroll region: a definite
	// basis with Grow keeps its height out of the page's intrinsic height
	// (as the Theme catalog does), and the explanation stays pinned at
	// the sheet's foot.
	ui.Column().Style(s.Width(s.Fill), s.Gap(CardGap)).Children(func() {
		seen := map[string]bool{}
		for _, group := range []string{keymap.GroupGlobal, keymap.GroupFiles, keymap.GroupEditor, keymap.GroupTerminal} {
			if seen[group] {
				continue
			}
			seen[group] = true
			acts := make([]keymap.Action, 0, 8)
			for _, act := range keymap.Catalog {
				if act.Group == group {
					acts = append(acts, act)
				}
			}
			if len(acts) == 0 {
				continue
			}
			card(ch, group, func() {
				for _, act := range acts {
					row(ch, act.Label, func() {
						controlBox(ControlW, func() {
							btn := ui.ButtonBase().Key("keymap-"+act.ID).
								Style(s.Width(s.Fill), s.Height(FieldH), s.NoShrink(true), s.Radius(sz.RadiusS)).Role(ui.RoleButton).
								Label(i18n.T("Shortcut for ") + i18n.T(act.Label))
							btn.Style(chrome.HoverFace(tk))
							btn.Children(func() {
								ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Padding(0, sz.Gap)).Children(func() {
									i18n.Text(h.KeyLabel(act.ID)).Style(s.FontSize(sz.BodySize), s.TextColor(tk.Ink), s.Grow(1), s.Shrink(1), s.MaxLines(1))
								})
							})
							btn.OnClick(func() {
								h.OpenKeyEditor(act.ID)
							})
						})
					})
				}
			})
		}
	})
	card(ch, "How bindings work", func() {
		i18n.Text("Click a shortcut to change it. Modifiers are Cmd (the platform's shortcut key), Ctrl, Shift and Alt; a key is a letter, digit, F1–F12, a name such as tab, space, left or comma, or its literal punctuation. An empty binding disables the action.").Style(s.FontSize(sz.BodySize), s.TextColor(tk.Muted), s.MaxLines(6))
		i18n.Text("Bindings are saved to serow.toml under [keymap]; restarting is never needed.").Style(s.FontSize(sz.BodySize), s.TextColor(tk.Faint), s.MaxLines(3))
	})
}

// startupPane is the spawn policy: shell, directory, scrollback and the
// named profiles.
func startupPane(ch Chrome, h *Host) {
	tk, sz := ch.Theme, ch.Metrics
	card(ch, "Startup", func() {
		shellSel := shellDisplay(h.TermShell)
		row(ch, "Shell", func() {
			controlBox(ControlW, func() {
				selectField(ch, "Startup shell", h.ShellOptions(h.TermShell), ui.NewSignal(shellSel), func(v string) {
					h.SetShell(shellWord(v))
				})
			})
		})
		cwdSel := cwdDisplay(h.TermCWD)
		row(ch, "Startup dir", func() {
			controlBox(ControlW, func() {
				selectField(ch, "Startup directory", cwdOptions(h.TermCWD), ui.NewSignal(cwdSel), func(v string) {
					h.SetCWD(cwdWord(v))
				})
			})
		})
		splitSel := splitCWDDisplay(h.TermSplitCWD)
		row(ch, "Split opens in", func() {
			controlBox(ControlW, func() {
				selectField(ch, "Split terminal directory", splitCWDOptions(), ui.NewSignal(splitSel), func(v string) {
					h.SetSplitCWD(splitCWDWord(v))
				})
			})
		})
		sbSel := scrollbackDisplay(h.TermScrollback)
		row(ch, "Scrollback", func() {
			controlBox(ControlW, func() {
				selectField(ch, "Scrollback lines", scrollbackOptions(h.TermScrollback), ui.NewSignal(sbSel), func(v string) {
					h.SetScrollback(scrollbackWord(v))
				})
			})
		})
		clipSel := clipboardDisplay(h.TermClipboardOSC52)
		row(ch, "Clipboard (OSC 52)", func() {
			controlBox(ControlW, func() {
				selectField(ch, "Clipboard (OSC 52)", clipboardOptions(), ui.NewSignal(clipSel), func(v string) {
					h.SetClipboardPolicy(clipboardWord(v))
				})
			})
		})
		remember := h.TermRememberSessions
		switchRow(ch, "Remember terminal sessions", ui.NewSignal(remember), "Remember terminal sessions", h.SetRememberSessions)
		resume := h.TermProgramResume
		switchRow(ch, "Program Resume", ui.NewSignal(resume), "Program Resume", h.SetProgramResume)
		if h.HasShells {
			// a running shell keeps the old spawn until it restarts
			ui.Row().Style(s.Width(s.Fill), s.NoShrink(true), s.Align(s.Center), s.Gap(sz.Gap)).
				Children(func() {
					i18n.Text("Applies to the next shell.").Style(s.FontSize(sz.BodySize), s.TextColor(tk.Faint), s.Grow(1), s.Shrink(1), s.MaxLines(1))
					restart := ui.ButtonBase().Key("settings-restart").
						Style(s.Height(FieldH), s.NoShrink(true), s.Radius(sz.ControlRadius)).
						Role(ui.RoleButton).Label(i18n.T("Restart shell"))
					restart.Style(chrome.HoverFace(tk))
					restart.Children(func() {
						i18n.Text("Restart shell").Style(s.FontSize(sz.BodySize), s.TextColor(tk.Ink))
					})
					restart.OnClick(func() {
						h.RestartShell()
					})
				})
		}
		if len(h.Profiles) > 0 {
			i18n.Text("The default profile overrides this shell, args and start dir.").Style(s.FontSize(sz.BodySize), s.TextColor(tk.Faint), s.MaxLines(2))
		}
	})
	card(ch, "Window", func() {
		numberRow(ch, "Columns", "Window columns", float64(h.WindowCols),
			float64(config.MinWindowCols), float64(config.MaxWindowCols), 1, func(v float64) { h.SetWindowCols(int(v)) })
		numberRow(ch, "Rows", "Window rows", float64(h.WindowRows),
			float64(config.MinWindowRows), float64(config.MaxWindowRows), 1, func(v float64) { h.SetWindowRows(int(v)) })
	})
	profilesCard(ch, h)
}

// aboutPane is the build/identity card. The single card is also the
// pane's anchor (Grow 1): one row stack in a 680-tall page read as
// orphaned content, the anchored card reads as a surface with breathing.
func aboutPane(ch Chrome, h *Host) {
	tk, sz := ch.Theme, ch.Metrics
	version, commit, built := h.BuildInfo()
	card(ch, "About", func() {
		for _, rowVals := range [][2]string{
			{"Version", version},
			{"Channel", "Experimental"},
			{"Commit", commit},
			{"Built", built},
			{"Go runtime", runtime.Version()},
		} {
			ui.Row().Style(s.Width(s.Fill), s.NoShrink(true), s.MinHeight(FieldH), s.Align(s.Center), s.Gap(sz.Gap)).Children(func() {
				i18n.Text(rowVals[0]).Style(s.FontSize(sz.BodySize), s.TextColor(tk.Muted), s.Width(110))
				ui.Text(rowVals[1]).Style(s.FontSize(sz.BodySize), s.Font(ch.MonoFont), s.TextColor(tk.Ink), s.Grow(1), s.Shrink(1), s.MaxLines(1))
			})
		}
		// Packaged builds write panics and fatal errors to crash.log here
		// (mygo's crash hook); the row names the folder for a bug report.
		if dir := h.LogsDir(); dir != "" {
			ui.Row().Style(s.Width(s.Fill), s.NoShrink(true), s.MinHeight(FieldH), s.Align(s.Center), s.Gap(sz.Gap)).Children(func() {
				i18n.Text("Logs").Style(s.FontSize(sz.BodySize), s.TextColor(tk.Muted), s.Width(110))
				ui.Text(dir).Style(s.FontSize(sz.BodySize), s.Font(ch.MonoFont), s.TextColor(tk.Ink), s.Grow(1), s.Shrink(1), s.MaxLines(1))
				chip(ch, "settings-open-logs", "Open logs folder", false, true, h.OpenLogs)
			})
		}
	})
}

// uiSizeRow is the Interface size: Apple HIG's ladder. The arrows walk
// the rungs and a typed number snaps to the nearest one, so the size
// sheet never sees an off-ladder body.
func uiSizeRow(ch Chrome, h *Host) {
	tk, sz := ch.Theme, ch.Metrics
	ed := h.UISizeText
	if ed.Text == nil {
		ed.Text = ui.NewSignal("").OwnedWrite()
	}
	val := ui.NewSignal(float64(h.UISize))
	row(ch, "UI size", func() {
		controlBox(ControlW, func() {
			if ed.Text.Peek() == "" {
				ed.Text.Set(strconv.Itoa(int(val.Peek())))
			}
			apply := func(pt config.UIPt) {
				val.Set(float64(pt))
				ed.Text.Set(strconv.Itoa(int(pt)))
				h.SetUISize(int(pt))
			}
			step := func(dir int) config.UIPt {
				return config.StepUIPt(config.UIPt(val.Peek()), dir)
			}
			pill := ui.Row().Style(s.Height(FieldH), s.Width(s.Fill), s.NoShrink(true),
				s.Radius(sz.ControlRadius), s.BorderWidth(sz.HairlineW), s.BorderColor(tk.Hairline),
				s.Overflow(s.Clip), s.Background(tk.Sunken), s.Align(s.Center),
				s.FocusWithin(s.BorderColor(tk.AccentBorder)))
			pill.Children(func() {
				in := ui.TextInputBase(ed.Text).
					Style(s.Grow(1), s.Shrink(1), s.MinWidth(0), s.Height(s.Fill), s.Padding(0, sz.Gap)).
					Label("UI size value")
				in.OnKey(func(ev ui.KeyEvent) bool {
					switch ev.Key {
					case ui.KeyUp:
						apply(step(1))
						return true
					case ui.KeyDown:
						apply(step(-1))
						return true
					}
					return false
				})
				in.OnChange(func() {
					if v, err := strconv.ParseFloat(strings.TrimSpace(ed.Text.Get()), 64); err == nil &&
						v >= float64(config.MinUIPt) && v <= float64(config.MaxUIPt) {
						next := config.ClampUIPt(config.UIPt(math.Round(v)))
						val.Set(float64(next))
						h.SetUISize(int(next))
					}
				})
				in.OnFocus(func(f bool) {
					if !f {
						ed.Text.Set(strconv.Itoa(int(val.Peek())))
					}
				})
				divider := func() {
					ui.Box().Style(s.Width(sz.HairlineW), s.Height(s.Fill), s.NoShrink(true), s.Background(tk.Hairline))
				}
				arrow := func(sym, name string, dir int) {
					atBound := func() bool {
						cur := config.UIPt(val.Get())
						return config.StepUIPt(cur, dir) == cur
					}
					b := ui.ButtonBase().Key("stepper UI size value "+name).
						Style(s.Width(30), s.Height(s.Fill), s.NoShrink(true), s.Align(s.Center), s.Justify(s.Center),
							chrome.HoverFace(tk), s.Disabled(s.Background(s.Transparent))).
						Label(name + " UI size value").Disabled(atBound).DimDisabled(false)
					b.Children(func() {
						i18n.Text(sym).Style(s.FontSize(sz.BodySize), s.TextColor(func() s.Color {
							if atBound() {
								return tk.Faint
							}
							return tk.Muted
						}))
					})
					b.OnClick(func() {
						apply(step(dir))
					})
				}
				divider()
				arrow("−", "Decrease", -1)
				divider()
				arrow("+", "Increase", 1)
			})
		})
	})
}
