package settings

// panes.go renders the five settings sections: appearance, terminal,
// keyboard, startup and about.

import (
	"math"
	"runtime"
	"strconv"

	"github.com/antgroup/hugescm/internal/config"
	"github.com/antgroup/hugescm/internal/crane/chrome"
	"github.com/antgroup/hugescm/internal/crane/i18n"
	"github.com/antgroup/hugescm/internal/crane/keymap"
	"github.com/antgroup/hugescm/internal/palette"
	"github.com/egoist/mygo/ui"
)

// appearancePane renders the type world and the preview.
func appearancePane(c *ui.Context, ch Chrome, h *Host) {
	// UI and Code are separate modules: each owns its family and size, so
	// changing one never reads as changing the other. The UI size rides
	// Apple HIG's ladder; the code size is a free number (an editor scale
	// is not an interface scale).
	card(c, ch, "Interface", func() {
		uiSel := h.UIFont
		if uiSel == "" {
			uiSel = "System default"
		}
		row(c, ch, "UI font", func() {
			controlBox(c, ControlW, func() {
				selectField(c, ch, "UI font", fontOptionsWith(h.FontOptions(false), h.UIFont), &uiSel, func() {
					h.SetUIFont(systemWord(uiSel))
				})
			})
		})
		langSel := languageDisplay(h.Language)
		row(c, ch, "Language", func() {
			controlBox(c, ControlW, func() {
				selectField(c, ch, "Language", []string{"System default", "English", "简体中文"}, &langSel, func() {
					h.SetLanguage(languageWord(langSel))
				})
			})
		})
		uiSizeRow(c, ch, h)
		// The global zoom: mygo scales text, icons and geometry as one.
		// A stepper (not a tier word) because the ask is a continuous
		// "make it bigger", and the 5% step keeps the pixel grid calm.
		zoom := float64(h.ZoomPct)
		stepperRow(c, ch, "Zoom (%)", "UI zoom",
			&zoom, float64(config.MinZoomPct), float64(config.MaxZoomPct), 5,
			func(v float64) { h.SetZoom(int(v)) }, h.ZoomText)
		// The process readout is chrome, not a document fact: keep it
		// switchable so a quiet status bar is one click away.
		processReadout := h.ProcessReadout
		switchRow(c, ch, "Process readout", &processReadout, "Process readout", h.SetProcessReadout)
	})
	card(c, ch, "Code", func() {
		codeSel := h.CodeFont
		if codeSel == "" {
			codeSel = "System default"
		}
		row(c, ch, "Code font", func() {
			controlBox(c, ControlW, func() {
				selectField(c, ch, "Code font", fontOptionsWith(h.FontOptions(true), h.CodeFont), &codeSel, func() {
					h.SetCodeFont(systemWord(codeSel))
				})
			})
		})
		codeSizeRow(c, ch, h)
	})
	// The preview card: the two voices over the paper — the UI voice at
	// the body size, the code voice at the mono size and the code family,
	// both reading the LIVE size sheet so a tier switch lands on flush.
	// The pane's anchor card (Grow 1): the column's residue is the card's
	// own breathing, not the floor's dead air.
	card(c, ch, "Preview", func() {
		tk, sz := ch.Theme, ch.Metrics
		ui.Column(c).FillWidth().Background(tk.CodeBg).
			Radius(sz.SheetRadius).Clip().
			Padding(sz.SheetInset).Gap(sz.Gap).Children(func() {
			i18n.Text(c, "The quick brown fox · 0123 · crane").FontSize(sz.BodySize).
				TextColor(tk.Ink).SingleLine().Label(i18n.T("Font preview"))
			i18n.Text(c, "func main() { fmt.Println(\"crane\") } // 0123").
				Font(ch.MonoFont).FontSize(sz.MonoSize).TextColor(tk.Muted).
				SingleLine().Label(i18n.T("Code preview"))
		})
	}).Grow(1)
}

// terminalPane is the shell's own face: font family/size/line
// height/ligatures, cursor, contrast and the theme catalog.
func terminalPane(c *ui.Context, ch Chrome, h *Host) {
	tk, sz := ch.Theme, ch.Metrics
	cursors := 0
	for i, w := range []string{"beam", "block", "underline"} {
		if w == h.TermCursor {
			cursors = i
		}
	}
	card(c, ch, "Font", func() {
		famSel := h.TermFontFamily
		if famSel == "" {
			famSel = "System default"
		}
		row(c, ch, "Family", func() {
			controlBox(c, ControlW, func() {
				selectField(c, ch, "Terminal font family", fontOptionsWith(h.FontOptions(true), h.TermFontFamily), &famSel, func() {
					h.SetFontFamily(systemWord(famSel))
				})
			})
		})
		fontPt := float64(h.TermFontPt)
		stepperRow(c, ch, "Size (pt)", "Terminal font size",
			&fontPt, float64(config.MinFontPt), float64(config.MaxFontPt), 1,
			func(v float64) { h.SetFontPt(int(v)) }, h.PtText)
		lineH := h.TermLineHeight
		if lineH == 0 {
			lineH = 1
		}
		stepperRow(c, ch, "Line height", "Terminal line height",
			&lineH, 1.0, 2.0, 0.05,
			h.SetLineHeight, h.LhText)
		lig := h.TermLigatures
		switchRow(c, ch, "Ligatures", &lig, "Terminal ligatures", h.SetLigatures)
		boldSel := boldColorDisplay(*h.TermBoldColor)
		row(c, ch, "Bold color", func() {
			controlBox(c, ControlW, func() {
				selectField(c, ch, "Bold color", []string{"Auto", "bright", "Custom"}, &boldSel, func() {
					h.SetBoldColor(boldColorWord(boldSel, *h.TermBoldColor))
				})
			})
		})
		if boldSel == "Custom" {
			row(c, ch, "Custom ink", func() {
				controlBox(c, ControlW, func() {
					var in ui.Element
					field(c, ch, func() bool { return in.Focused() }, func() {
						in = ui.TextInput(c, h.TermBoldColor).Fill().Height(sz.InputH).
							BorderWidth(0).Background(ui.Transparent).
							Placeholder("#RRGGBB").Label(i18n.T("Custom bold ink")).
							OnChange(func() { h.SetBoldColor(*h.TermBoldColor) })
					})
				})
			})
		}
	})
	card(c, ch, "Cursor", func() {
		row(c, ch, "Shape", func() {
			controlBox(c, ControlW, func() {
				segmented(c, ch, &cursors, "Cursor shape",
					[]string{"Beam", "Block", "Underline"},
					[]string{"beam", "block", "underline"}, func() {
						h.SetCursor([]string{"beam", "block", "underline"}[cursors])
					})
			})
		})
		blink := h.TermCursorBlink
		switchRow(c, ch, "Blinking cursor", &blink, "Blinking cursor", h.SetBlink)
		i18n.Text(c, "Blink and shape apply live; a running program may still set its own cursor.").
			FontSize(sz.BodySize).TextColor(tk.Faint).MaxLines(2)
	})
	card(c, ch, "Theme", func() {
		// the light-theme contrast switch
		lightOn := h.TermLightOpt
		ui.Row(c).FillWidth().Shrink(0).Gap(sz.Gap).AlignItems(ui.Center).
			MinHeight(sz.RowH).Label(i18n.T("Light-theme contrast row")).Children(func() {
			i18n.Text(c, "Light-theme contrast").FontSize(sz.BodySize).TextColor(tk.Ink).Grow(1)
			if lt := ui.Switch(c, &lightOn).Label(i18n.T("Light-theme contrast")); lt.Changed() {
				h.SetLightOpt(lightOn)
			}
		})
		// the catalog fills the card; each row carries a theme chip
		// A definite 5-row basis, not a minimum: a min-height leaves the
		// list's content in the page's intrinsic height, which pushed the
		// whole sheet 8px past the window and cut the card at its edge.
		// Grow(1) still fills the card once the page's floor is known.
		ui.Scroll(c).Height(5 * sz.RowH).Grow(1).Shrink(0).FillWidth().
			Children(func() {
				ui.Column(c).FillWidth().Gap(sz.Gap / 4).Children(func() {
					for _, name := range h.TermThemeNames {
						nameN := name
						active := h.TermTheme == nameN
						th := h.PreviewTheme(nameN)
						// The row's NAME is the catalog entry's ("Default"
						// stays Default); the CHIP shows the theme that
						// entry paints now — the default theme resolves to
						// the appearance's own (zeta dark/light).
						label := palette.ByName(nameN).Label
						if label == "" {
							label = nameN
						}
						btn := ui.ButtonBase(c.Key("theme-" + nameN)).
							FillWidth().Height(sz.RowH).Shrink(0).Radius(sz.ControlRadius).
							Role(ui.RoleToggleButton).Checked(active).Label(i18n.T("Theme ") + nameN)
						btn.Background(chrome.RowFace(btn, active, tk))
						chrome.RowMark(btn, active, tk, sz)
						ink := tk.Ink
						btn.Children(func() {
							ui.Row(c).FillWidth().AlignItems(ui.Center).Gap(sz.Gap).
								Padding(sz.Gap/4, sz.Gap, sz.Gap/4, sz.Gap).Children(func() {
								i18n.Text(c, label).FontSize(sz.BodySize).TextColor(ink).
									Grow(1).Shrink(1).MaxLines(1)
								themeChip(c, th, ch)
							})
						})
						if btn.Clicked() {
							h.SetTheme(nameN)
						}
					}
				})
			})
	}).Grow(1)
}

// keyboardPane lists every configurable action grouped by the face it
// acts on. A row's chord button opens the one-line chord editor.
func keyboardPane(c *ui.Context, ch Chrome, h *Host) {
	tk, sz := ch.Theme, ch.Metrics
	// One card per group, in the cheat sheet's reading order.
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
		card(c, ch, group, func() {
			for _, act := range acts {
				row(c, ch, act.Label, func() {
					controlBox(c, ControlW, func() {
						btn := ui.ButtonBase(c.Key("keymap-" + act.ID)).
							FillWidth().Height(sz.InputH).Shrink(0).
							Radius(sz.RadiusS).Role(ui.RoleButton).
							Label(i18n.T("Shortcut for ") + i18n.T(act.Label))
						btn.Background(chrome.HoverFace(btn, btn.Hovered(), tk))
						btn.Children(func() {
							ui.Row(c).FillWidth().AlignItems(ui.Center).
								Padding(0, sz.Gap).Children(func() {
								i18n.Text(c, h.KeyLabel(act.ID)).FontSize(sz.BodySize).
									TextColor(tk.Ink).Grow(1).Shrink(1).MaxLines(1)
							})
						})
						if btn.Clicked() {
							h.OpenKeyEditor(act.ID)
						}
					})
				})
			}
		})
	}
	card(c, ch, "How bindings work", func() {
		i18n.Text(c, "Click a shortcut to change it. Modifiers are Cmd (the platform's shortcut key), Ctrl, Shift and Alt; a key is a letter, digit, F1–F12, a name such as tab, space, left or comma, or its literal punctuation. An empty binding disables the action.").
			FontSize(sz.BodySize).TextColor(tk.Muted).MaxLines(6)
		i18n.Text(c, "Bindings are saved to crane.toml under [keymap]; restarting is never needed.").
			FontSize(sz.BodySize).TextColor(tk.Faint).MaxLines(3)
	}).Grow(1)
}

// startupPane is the spawn policy: shell, directory, scrollback and the
// named profiles.
func startupPane(c *ui.Context, ch Chrome, h *Host) {
	tk, sz := ch.Theme, ch.Metrics
	card(c, ch, "Startup", func() {
		shellSel := shellDisplay(h.TermShell)
		row(c, ch, "Shell", func() {
			controlBox(c, ControlW, func() {
				selectField(c, ch, "Startup shell", h.ShellOptions(h.TermShell), &shellSel, func() {
					h.SetShell(shellWord(shellSel))
				})
			})
		})
		cwdSel := cwdDisplay(h.TermCwd)
		row(c, ch, "Startup dir", func() {
			controlBox(c, ControlW, func() {
				selectField(c, ch, "Startup directory", cwdOptions(h.TermCwd), &cwdSel, func() {
					h.SetCwd(cwdWord(cwdSel))
				})
			})
		})
		sbSel := scrollbackDisplay(h.TermScrollback)
		row(c, ch, "Scrollback", func() {
			controlBox(c, ControlW, func() {
				selectField(c, ch, "Scrollback lines", scrollbackOptions(h.TermScrollback), &sbSel, func() {
					h.SetScrollback(scrollbackWord(sbSel))
				})
			})
		})
		if h.HasShells {
			// a running shell keeps the old spawn until it restarts
			ui.Row(c).FillWidth().Shrink(0).AlignItems(ui.Center).Gap(sz.Gap).
				Children(func() {
					i18n.Text(c, "Applies to the next shell.").
						FontSize(sz.BodySize).TextColor(tk.Faint).Grow(1).Shrink(1).MaxLines(1)
					restart := ui.ButtonBase(c.Key("settings-restart")).
						Height(sz.InputH).Shrink(0).Radius(sz.ControlRadius).
						Role(ui.RoleButton).Label(i18n.T("Restart shell"))
					restart.Background(chrome.HoverFace(restart, restart.Hovered(), tk))
					restart.Children(func() {
						i18n.Text(c, "Restart shell").FontSize(sz.BodySize).TextColor(tk.Ink)
					})
					if restart.Clicked() {
						h.RestartShell()
					}
				})
		}
		if len(h.Profiles) > 0 {
			i18n.Text(c, "The default profile overrides this shell, args and start dir.").
				FontSize(sz.BodySize).TextColor(tk.Faint).MaxLines(2)
		}
	})
	profilesCard(c, ch, h).Grow(1)
}

// aboutPane is the build/identity card. The single card is also the
// pane's anchor (Grow 1): one row stack in a 680-tall page read as
// orphaned content, the anchored card reads as a surface with breathing.
func aboutPane(c *ui.Context, ch Chrome, h *Host) {
	tk, sz := ch.Theme, ch.Metrics
	version, commit, built := h.BuildInfo()
	card(c, ch, "About", func() {
		for _, rowVals := range [][2]string{
			{"Version", version},
			{"Channel", "Experimental"},
			{"Commit", commit},
			{"Built", built},
			{"Go runtime", runtime.Version()},
		} {
			ui.Row(c).FillWidth().Shrink(0).MinHeight(sz.InputH).
				AlignItems(ui.Center).Gap(sz.Gap).Children(func() {
				i18n.Text(c, rowVals[0]).FontSize(sz.BodySize).TextColor(tk.Muted).Width(110)
				i18n.Text(c, rowVals[1]).FontSize(sz.BodySize).Font(ch.MonoFont).
					TextColor(tk.Ink).Grow(1).Shrink(1).MaxLines(1)
			})
		}
		// Packaged builds write panics and fatal errors to crash.log here
		// (mygo's crash hook); the row names the folder for a bug report.
		if dir := h.LogsDir(); dir != "" {
			ui.Row(c).FillWidth().Shrink(0).MinHeight(sz.InputH).
				AlignItems(ui.Center).Gap(sz.Gap).Children(func() {
				i18n.Text(c, "Logs").FontSize(sz.BodySize).TextColor(tk.Muted).Width(110)
				ui.Text(c, dir).FontSize(sz.BodySize).Font(ch.MonoFont).
					TextColor(tk.Ink).Grow(1).Shrink(1).MaxLines(1)
				chip(c, ch, "settings-open-logs", "Open logs folder", false, true, h.OpenLogs)
			})
		}
	}).Grow(1)
}

// uiSizeRow is the Interface size: Apple HIG's ladder. The arrows walk
// the rungs and a typed number snaps to the nearest one, so the size
// sheet never sees an off-ladder body.
func uiSizeRow(c *ui.Context, ch Chrome, h *Host) {
	value := float64(h.UISize)
	stepperPill(c, ch, "UI size", "UI size value", &value, h.UISizeText, stepperModel{
		format: func(v float64) string { return strconv.Itoa(int(v)) },
		step: func(v float64, dir float64) float64 {
			return float64(config.StepUIPt(config.UIPt(v), int(dir)))
		},
		accept: func(v float64) (float64, bool) {
			if v < float64(config.MinUIPt) || v > float64(config.MaxUIPt) {
				return 0, false
			}
			return float64(config.ClampUIPt(config.UIPt(math.Round(v)))), true
		},
	}, func(v float64) { h.SetUISize(int(v)) })
}

// codeSizeRow is the Code size: a free number in the terminal's own
// 8–32 range — an editor scale is not an interface scale.
func codeSizeRow(c *ui.Context, ch Chrome, h *Host) {
	value := float64(h.CodeSize)
	stepperPill(c, ch, "Code size", "Code size value", &value, h.CodeSizeText, stepperModel{
		format: func(v float64) string { return strconv.Itoa(int(v)) },
		step: func(v float64, dir float64) float64 {
			return float64(config.ClampCodePt(config.CodePt(math.Round(v)) + config.CodePt(dir)))
		},
		accept: func(v float64) (float64, bool) {
			v = math.Round(v)
			if v < float64(config.MinCodePt) || v > float64(config.MaxCodePt) {
				return 0, false
			}
			return v, true
		},
	}, func(v float64) { h.SetCodeSize(int(v)) })
}
