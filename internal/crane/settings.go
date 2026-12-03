package crane

// settings.go implements the settings window.

import (
	"math"
	"os/exec"
	"runtime"
	"runtime/debug"
	"slices"
	"strconv"
	"strings"

	"github.com/antgroup/hugescm/internal/crane/chrome"
	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
)

// The settings window's geometry: the nav column and the sheet.
const (
	settingsWinW    = 680
	settingsWinH    = 680
	settingsNavW    = 132
	settingsNavRowH = 40
)

// settingsWindow opens (or focuses) the ONE cached settings window —
// the rail's gear and the terminal panel's own title bar both land
// here. The window carries the surface the sheet carried
// (settingsWindowView); its own chrome owns the open state from there,
// and OnClosed clears the cache so the next press builds a fresh one.
func (a *App) settingsWindow() {
	a.mu.Lock()
	win := a.settingsWin
	a.mu.Unlock()
	if win != nil {
		win.Focus()
		return
	}
	a.settingsPane = 0 // the window opens on Appearance
	w := mygo.NewWindow(a.settingsWindowOptions())
	w.OnClosed(func() {
		a.mu.Lock()
		if a.settingsWin == w {
			a.settingsWin = nil
		}
		a.mu.Unlock()
	})
	a.mu.Lock()
	a.settingsWin = w
	a.mu.Unlock()
}

// settingsWindowOptions assembles the settings window's own options —
// settingsWindow opens with them and the probe reads them (the window
// itself lives on the real machine only).
func (a *App) settingsWindowOptions() mygo.WindowOptions {
	opts := mygo.WindowOptions{
		Title:  "Settings",
		Width:  settingsWinW,
		Height: settingsWindowBook(),
		// The book is the PAGE AREA's height (mygo's UseContentSize).
		// The page draws its own title band under the window controls, so
		// the chrome and the settings floor are one surface.
		UseContentSize: true,
		Parent:         a.mainWin,
		Content:        ui.View(a.settingsWindowView),
		StateKey:       "settings-v2", // the nav surface's key, not the old two-card state
	}
	if runtime.GOOS == "darwin" {
		opts.TitleBarStyle = mygo.TitleBarHiddenInset
		opts.TrafficLightPosition = &mygo.Point{X: 10, Y: 12}
	} else {
		opts.TitleBarStyle = mygo.TitleBarHidden
	}
	if runtime.GOOS == "linux" {
		// The page rounds through the window's own cut (mygo #2606): the
		// settings surface paints to the edges with no plate radius.
		opts.Transparent = true
		opts.CornerRadius = windowCornerDIP()
	}
	return opts
}

// settingsWindowBook is the window's page height. The nav and the
// panes are laid out to fit it; the content column scrolls when a
// profile list outgrows the sheet, so the book stays stable.
func settingsWindowBook() int { return settingsWinH }

// settingsSheetFloor is the cards column's floor for a page winH tall:
// the page less its two pads and the title band it houses. The live
// height keeps a resized window's sheet exact instead of trusting the
// shipped one.
func settingsSheetFloor(winH, barH float32) float32 {
	return max(winH-barH-2*sizes().Pad, 0)
}

// settingsWindowView is the settings window's surface: the nav rail and
// the active pane's cards. Full-window — the window's own chrome is the
// outer frame.
func (a *App) settingsWindowView(c *ui.Context) {
	// The window is its own ui.View, so the shell's per-frame theme
	// aiming does not reach it: without this line every look-less
	// widget falls back to mygo's stock theme (the switch track and the
	// input focus ring painted Apple blue beside the app's cyan).
	c.SetTheme(appTheme(c.Theme().Dark))
	if c.Zoom() != uiZoom {
		c.SetZoom(uiZoom)
	}
	a.settingsBody(c)
}

// settingsBody paints the nav + pane and hosts the two modal lanes
// (profile editor, restart/delete confirms).
func (a *App) settingsBody(c *ui.Context) {
	tk := tokens(c.Theme().Dark)
	sz := sizes()
	bar := c.TitleBar()
	// The title band takes its rent from the page; the column's floor
	// shrinks with it so a short pane still anchors to the bottom pad.
	_, winH := c.Size()
	sheetFloor := settingsSheetFloor(winH, bar.Height)
	ui.Column(c).Fill().Background(tk.Floor).Children(func() {
		settingsTitleBar(c, tk, sz)
		ui.Row(c).Fill().Padding(sz.Pad).Gap(sz.Gap).Label("Settings").
			AlignItems(ui.Start).Children(func() {
			settingsNav(c, tk, sz, a)
			ui.Box(c).Width(sz.HairlineW).FillHeight().Shrink(0).Background(tk.Hairline)
			ui.Scroll(c).Grow(1).FillHeight().MinHeight(0).FillWidth().
				Justify(ui.Start).AlignItems(ui.Center).Children(func() {
				// the column claims the page height as its floor, and caps
				// its width so a wide window centres the sheet instead of
				// stretching every label and control to the edges
				ui.Column(c).FillWidth().MaxWidth(settingsContentW).
					MinHeight(sheetFloor).Gap(sz.Gap).Children(func() {
					switch a.settingsPane {
					case 1:
						a.settingsTerminalPane(c, tk, sz)
					case 2:
						a.settingsStartupPane(c, tk, sz)
					case 3:
						a.settingsAboutPane(c, tk, sz)
					default:
						a.settingsAppearancePane(c, tk, sz)
					}
				})
			})
		})
	})
	a.profileEditor(c, tk, sz)
	// Spawn-only settings need a fresh surface; the confirm names the
	// cost (a running foreground process is lost).
	if ui.AlertDialog(c, &a.confirmRestart, "Restart shell",
		"The running shell is replaced. Its foreground process is lost; scrollback restarts empty.",
		"Cancel", "Restart shell") == 1 {
		a.restartTermView()
	}
	if ui.AlertDialogWith(c, &a.confirmProfileDel, "Delete profile",
		"The profile is removed from the config file. A running shell keeps its spawn.",
		ui.AlertButton{Label: "Cancel"},
		ui.AlertButton{Label: "Delete", Destructive: true}) == 1 {
		a.deleteProfile(a.profileDelIdx)
	}
}

// settingsTitleBar draws the hidden title bar's band on the page floor,
// so the window chrome and the settings surface read as one color.
func settingsTitleBar(c *ui.Context, tk theme, sz metrics) {
	bar := c.TitleBar()
	if bar.Height <= 0 {
		return
	}
	left := max(bar.Left, sz.Pad)
	if bar.Left > sz.Pad {
		left += sz.TitlePad
	}
	ui.Row(c).Height(bar.Height).Shrink(0).FillWidth().AlignItems(ui.Center).
		Background(tk.Floor).Padding(0, sz.Pad, 0, left).DragWindow().
		Children(func() {
			ui.Text(c, "Settings").FontSize(sz.TitleSize).FontWeight(600).
				TextColor(tk.Ink).Shrink(0)
		})
}

// settingsNav is the left section rail.
func settingsNav(c *ui.Context, tk theme, sz metrics, a *App) {
	titles := []string{"Appearance", "Terminal", "Startup", "About"}
	ui.Column(c).Width(settingsNavW).Shrink(0).FillHeight().Gap(sz.XS / 2).
		Label("Settings sections").Children(func() {
		for i, title := range titles {
			active := a.settingsPane == i
			b := ui.ButtonBase(c.Key("settings-nav-" + strings.ToLower(title))).
				FillWidth().Height(settingsNavRowH).Shrink(0).Radius(sz.RadiusS).
				Role(ui.RoleToggleButton).Checked(active).Label("Settings section " + title)
			b.Background(chrome.RowFace(b, active, tk))
			settingsNavMark(b, active, tk, sz)
			b.Children(func() {
				col := tk.Muted
				if active {
					col = tk.Ink
				}
				ui.Text(c, title).FontSize(sz.BodySize).TextColor(col).MaxLines(1).
					Grow(1).Shrink(1).Padding(0, sz.Gap, 0, sz.Gap+sz.XS)
			})
			if b.Clicked() {
				a.settingsPane = i
				a.invalidate()
			}
		}
	})
}

// settingsNavMark paints the nav's selected ink mark.
func settingsNavMark(row ui.Element, selected bool, tk theme, sz metrics) {
	if !selected {
		return
	}
	row.DrawOver(func(p *ui.Painter, r ui.Rect) {
		p.Fill(ui.Rect{
			X: r.X + sz.HairlineW, Y: r.Y + sz.XS,
			W: 3 * sz.HairlineW, H: r.H - 2*sz.XS,
		}, tk.Ink, sz.HairlineW)
	})
}

// settingsCard is one settings card.
func settingsCard(c *ui.Context, tk theme, sz metrics, title string, body func()) ui.Element {
	card := ui.Column(c).FillWidth().Shrink(0).
		Background(tk.Surface).
		BorderWidth(sz.HairlineW).BorderColor(tk.BlockEdge).
		Radius(sz.CardRadius).Clip().Label(title + " card")
	card.Children(func() {
		ui.Row(c).Height(sz.CardHead).Shrink(0).FillWidth().
			AlignItems(ui.Center).Padding(0, sz.CardHeadRight, 0, sz.CardHeadLeft).Children(func() {
			ui.Text(c, strings.ToUpper(title)).FontSize(sz.CardCaps).FontWeight(600).
				LetterSpacing(0.10 * sz.CardCaps).TextColor(tk.Muted).Shrink(1).MaxLines(1)
		})
		ui.Column(c).FillWidth().Grow(1).MinHeight(0).Shrink(0).Padding(sz.SheetInset).
			Gap(sz.XS).Children(body)
	})
	return card
}

// fontOptionsWith adds the config's current family when the platform
// list no longer carries it (an uninstalled or renamed face): the
// select must show the stored value, not a blank that silently rewrites
// it on the next click.
func fontOptionsWith(current string, monoOnly bool) []string {
	opts := uiFontOptions(monoOnly)
	if current != "" && !containsString(opts, current) {
		opts = append(opts, current)
	}
	return opts
}

// settingsControlW is the settings rows' control column.
const settingsControlW float32 = 280

// settingsContentW caps the cards column: the shipped window is narrower
// than this, so nothing moves there; a wider window centres the sheet
// instead of pulling labels and controls to opposite edges.
const settingsContentW float32 = 560

// settingsControlBox pins a control's column: mygo's Segmented with
// FillEqually takes its PARENT's width, so a bare Width on the control
// is ignored — the parent box is what makes the instruction true.
func settingsControlBox(c *ui.Context, w float32, body func()) {
	ui.Column(c).Width(w).Shrink(0).Children(body)
}

// settingsRow is one setting line: the label takes the free width, the
// control keeps its own 280px column at the row's right edge.
func settingsRow(c *ui.Context, tk theme, sz metrics, label string, control func()) {
	ui.Row(c).FillWidth().Shrink(0).MinHeight(sz.InputH).
		AlignItems(ui.Center).Gap(sz.Gap).Children(func() {
		ui.Text(c, label).FontSize(sz.BodySize).TextColor(tk.Ink).
			Grow(1).Shrink(1).MaxLines(1)
		control()
	})
}

// settingsField is the settings input face.
func settingsField(c *ui.Context, tk theme, sz metrics, focused func() bool, body func()) {
	settingsFieldH(c, tk, sz, sz.InputH, focused, body)
}

// settingsFieldH is settingsField at a caller's height.
func settingsFieldH(c *ui.Context, tk theme, sz metrics, h float32, focused func() bool, body func()) {
	chrome.InputFace(c, focused, tk, sz).Height(h).Shrink(0).Children(body)
}

// settingsSelectRows caps the scrolling popup at eight rows.
const settingsSelectRows = 8

// settingsSelect is the settings drop-down.
func settingsSelect(c *ui.Context, tk theme, sz metrics, label string, options []string, cur *string, changed func()) {
	parts := ui.SelectBase(c, cur)
	tr := parts.Trigger.Height(sz.InputH).FillWidth().Shrink(0).
		Radius(sz.RadiusS).Padding(0, sz.Gap).Label(label)
	tr.Draw(func(p *ui.Painter, r ui.Rect) {
		// the field face: fill at rest, raise on hover, accent on focus
		face := tk.Sunken
		if tr.Hovered() || tr.Pressed() {
			face = tk.Sunken2
		}
		p.FillRadii(r, uniCorners(sz.RadiusS), face)
		if tr.Focused() {
			p.Stroke(r, tk.AccentBorder, sz.RadiusS, sz.HairlineW)
		}
	})
	tr.Children(func() {
		ui.Text(c, *cur).FontSize(sz.BodySize).TextColor(tk.Ink).
			Grow(1).Shrink(1).MaxLines(1).MinWidth(0)
		chrome.IconEl(c, "chevron-down", sz.Icon, tk.Muted)
	})
	parts.Popup(func(panel ui.Element) {
		// the float anatomy: plate, two casts, hairline and clip
		panel.Background(tk.Surface).
			BorderWidth(sz.HairlineW).BorderColor(tk.HairlineStrong).
			Radius(sz.FloatRadius).Padding(sz.XS).
			Margin(sz.XS, 0, 0, 0).Clip()
		chrome.FloatShadow(panel, c.Theme().Dark)
		rows := min(len(options), settingsSelectRows)
		ui.Scroll(c).FillWidth().Height(float32(rows) * sz.RowH).Shrink(0).
			Children(func() {
				for _, opt := range options {
					it := parts.Item(opt).Height(sz.RowH).FillWidth().Shrink(0).
						Radius(sz.RadiusS).Padding(0, sz.Gap)
					switch {
					case it.Highlighted():
						it.Background(tk.Sunken2)
					case opt == *cur:
						it.Background(tk.Sunken)
					}
					it.Children(func() {
						ui.Text(c, opt).FontSize(sz.BodySize).TextColor(tk.Ink).
							MaxLines(1)
					})
				}
			})
	})
	if tr.Changed() {
		changed()
	}
}

// settingsSwitchRow is a boolean line: the visible name rides a sibling
// Text (mygo's Switch paints no label of its own).
func settingsSwitchRow(c *ui.Context, tk theme, sz metrics, label string, on *bool, tag string, fn func(bool)) {
	ui.Row(c).FillWidth().Shrink(0).Gap(sz.Gap).AlignItems(ui.Center).
		MinHeight(sz.RowH).Children(func() {
		ui.Text(c, label).FontSize(sz.BodySize).TextColor(tk.Ink).Grow(1)
		if sw := ui.Switch(c, on).Label(tag); sw.Changed() {
			fn(*on)
		}
	})
}

// settingsSegmented is the settings segmented control: a sunken track,
// one plate that slides between the seats, and a shape glyph on each
// seat. labels are the accessible names (and the tests' handles), never
// painted. Painting the plate and the glyphs in one DrawOver keeps the
// stacking right on the way: the plate rides above the hover washes and
// the glyphs stay above the plate as it passes under them.
func settingsSegmented(c *ui.Context, tk theme, sz metrics, sel *int, tag string, labels, glyphs []string, fn func()) {
	parts := ui.SegmentedBase(c, sel, len(labels))
	in := sz.XS / 2
	track := parts.Track.
		Height(sz.InputH).Shrink(0).
		Padding(in).Gap(in).
		Radius(sz.ControlRadius).Background(tk.Sunken).
		Label(tag)
	// The seat index is what animates; pixels are derived in the painter
	// from the track's own box, so the first frame and a resize both land
	// on the right seat without measuring the segments.
	pos := track.AnimateTo("segThumb", float32(*sel), segThumbAnim)
	// The glyph's ink rides the same motion as the plate: the leaving seat
	// fades down while the arriving one brightens.
	inks := make([]ui.Color, len(labels))
	track.Children(func() {
		for i := range labels {
			seg := parts.Segment(i).
				FillHeight().
				Radius(sz.ControlRadius - in).
				Label(tag + " " + labels[i])
			chosen := i == *sel
			if !chosen && seg.Hovered() {
				seg.Background(tk.Sunken.Mix(tk.Ink, 0.05))
			}
			ink := tk.Muted
			if chosen || seg.Hovered() {
				ink = tk.Ink
			}
			inks[i] = seg.AnimateColor("segInk", ink, segThumbAnim)
		}
	}).FillEqually() // segments' Grow lands after they exist
	track.DrawOver(func(p *ui.Painter, r ui.Rect) {
		n := float32(len(labels))
		if n == 0 {
			return
		}
		seatW := (r.W - 2*in - (n-1)*in) / n
		seat := func(i int) ui.Rect {
			return ui.Rect{
				X: r.X + in + float32(i)*(seatW+in),
				Y: r.Y + in,
				W: seatW,
				H: r.H - 2*in,
			}
		}
		radius := sz.ControlRadius - in
		thumb := seat(0)
		thumb.X = r.X + in + pos*(seatW+in)
		p.Fill(thumb, segPlate(tk), radius)
		p.Stroke(thumb, tk.HairlineStrong, radius, sz.HairlineW)
		for i, g := range glyphs {
			if i < len(labels) && g != "" {
				cursorGlyph(p, seat(i), g, inks[i], sz)
			}
		}
	})
	if track.Changed() {
		fn()
	}
}

// segPlate is the selected segment's raised thumb.
func segPlate(tk theme) ui.Color {
	if tk.Dark {
		return tk.Sunken2
	}
	return tk.Surface
}

// cursorGlyph paints a cursor shape sample in a seat: a rod, a block, or
// a baseline dash — geometry only, so the face needs no font fallback.
func cursorGlyph(p *ui.Painter, r ui.Rect, kind string, ink ui.Color, sz metrics) {
	cx, cy := r.X+r.W/2, r.Y+r.H/2
	h := float32(math.Round(float64(r.H) * 0.5))
	w := 2 * sz.HairlineW
	switch kind {
	case "block":
		w = 8 * sz.HairlineW
		p.Fill(ui.Rect{X: cx - w/2, Y: cy - h/2, W: w, H: h}, ink, sz.HairlineW)
	case "underline":
		w = 12 * sz.HairlineW
		h = 2 * sz.HairlineW
		p.Fill(ui.Rect{X: cx - w/2, Y: cy + r.H*0.14, W: w, H: h}, ink, h/2)
	default: // beam
		p.Fill(ui.Rect{X: cx - w/2, Y: cy - h/2, W: w, H: h}, ink, w/2)
	}
}

// stepperEdit is the settings stepper's display state: the pill edits
// its own text, the value lands only on an accepted parse — coreNumber
// input's semantics moved into the pill (the steppers' one state per
// control, stable on the App).
type stepperEdit struct{ text string }

// stepperModel is one numeric pill's arithmetic: the arrows ask step, a
// typed value asks accept, and format drives the display.
type stepperModel struct {
	format func(float64) string
	step   func(v float64, dir float64) float64
	accept func(v float64) (float64, bool)
}

// settingsStepperPill is the numeric pill both the free rows and the
// HIG ladder row sit on: a value input between − and +, each side
// answering the model. A landed change is formatted and applied once.
func (a *App) settingsStepperPill(c *ui.Context, tk theme, sz metrics, label, tag string,
	value *float64, ed *stepperEdit, m stepperModel, apply func(float64)) {
	settingsRow(c, tk, sz, label, func() {
		settingsControlBox(c, settingsControlW, func() {
			v0 := *value
			// The display starts on the current value, not a blank pill.
			if ed.text == "" {
				ed.text = m.format(v0)
			}
			pill := ui.Row(c).Height(sz.InputH).FillWidth().Shrink(0).
				Radius(sz.ControlRadius).Border(sz.HairlineW, tk.Hairline).Clip().
				Background(tk.Sunken).AlignItems(ui.Center)
			var in ui.Element
			pill.Children(func() {
				in = ui.TextInputBase(c, &ed.text).Grow(1).Shrink(1).MinWidth(0).
					FillHeight().Padding(0, sz.Gap).Label(tag)
				if in.Shortcut(0, ui.KeyUp) {
					*value = m.step(*value, 1)
				}
				if in.Shortcut(0, ui.KeyDown) {
					*value = m.step(*value, -1)
				}
				if in.Changed() {
					if v, err := strconv.ParseFloat(strings.TrimSpace(ed.text), 64); err == nil {
						if next, ok := m.accept(v); ok {
							*value = next
						}
					}
				}
				if !in.Focused() {
					ed.text = m.format(*value)
				}
				divider := func() {
					ui.Box(c).Width(sz.HairlineW).FillHeight().Shrink(0).Background(tk.Hairline)
				}
				arrow := func(sym, name string, dir float64) {
					next := m.step(*value, dir)
					atBound := next == *value
					// At a bound the arrow is inert: no focus, no click, no
					// hover wash. The faint ink is the stepper's own voice.
					b := ui.ButtonBase(c.Key("stepper " + tag + " " + name)).
						Width(30).FillHeight().Shrink(0).Center().
						Label(name + " " + tag).Disabled(atBound).DimDisabled(false)
					if atBound {
						b.Background(ui.Transparent)
					} else {
						b.Background(chrome.HoverFace(b, b.Hovered(), tk))
					}
					b.Children(func() {
						ink := tk.Muted
						if b.Hovered() {
							ink = tk.Ink
						}
						if atBound {
							ink = tk.Faint
						}
						ui.Text(c, sym).FontSize(sz.BodySize).TextColor(ink)
					})
					if b.Clicked() {
						*value = next
					}
				}
				divider()
				arrow("−", "Decrease", -1)
				divider()
				arrow("+", "Increase", 1)
			})
			if *value != v0 {
				ed.text = m.format(*value)
				apply(*value)
			}
			focus := tk.Sunken // the resting border is the fill
			if in.Focused() {
				focus = tk.Accent // the focus ring is accent's job
			}
			pill.BorderColor(focus)
		})
	})
}

// settingsStepDecimals answers the printf precision a step implies.
func settingsStepDecimals(step float64) int {
	if s := strconv.FormatFloat(step, 'f', -1, 64); strings.Contains(s, ".") {
		return len(s) - strings.IndexByte(s, '.') - 1
	}
	return 0
}

// settingsStepperRow is one free numeric row: the arrows add step and
// the typed value must land inside [lo, hi].
func (a *App) settingsStepperRow(c *ui.Context, tk theme, sz metrics, label, tag string,
	value *float64, lo, hi, step float64, apply func(float64), ed *stepperEdit) {
	clamp := func(v float64) float64 { return math.Max(lo, math.Min(hi, v)) }
	decimals := settingsStepDecimals(step)
	format := func(v float64) string { return strconv.FormatFloat(v, 'f', decimals, 64) }
	a.settingsStepperPill(c, tk, sz, label, tag, value, ed, stepperModel{
		format: format,
		step: func(v float64, dir float64) float64 {
			return clamp(v + dir*step)
		},
		accept: func(v float64) (float64, bool) {
			if v < lo || v > hi {
				return 0, false
			}
			return v, true
		},
	}, apply)
}

// settingsUISizeRow is the Interface size: Apple HIG's ladder. The
// arrows walk the rungs and a typed number snaps to the nearest one, so
// the size sheet never sees an off-ladder body.
func (a *App) settingsUISizeRow(c *ui.Context, tk theme, sz metrics) {
	value := float64(a.uiSize)
	a.settingsStepperPill(c, tk, sz, "UI size", "UI size value", &value, &a.stepUISizeText, stepperModel{
		format: func(v float64) string { return strconv.Itoa(int(v)) },
		step: func(v float64, dir float64) float64 {
			return float64(stepUIPt(UIPt(v), int(dir)))
		},
		accept: func(v float64) (float64, bool) {
			if v < float64(MinUIPt) || v > float64(MaxUIPt) {
				return 0, false
			}
			return float64(clampUIPt(UIPt(math.Round(v)))), true
		},
	}, func(v float64) { a.setSettingUISize(int(v)) })
}

// settingsCodeSizeRow is the Code size: a free number in the terminal's
// own 8–32 range — an editor scale is not an interface scale.
func (a *App) settingsCodeSizeRow(c *ui.Context, tk theme, sz metrics) {
	value := float64(a.codeSize)
	a.settingsStepperPill(c, tk, sz, "Code size", "Code size value", &value, &a.stepCodeSizeText, stepperModel{
		format: func(v float64) string { return strconv.Itoa(int(v)) },
		step: func(v float64, dir float64) float64 {
			return float64(clampCodePt(CodePt(math.Round(v)) + CodePt(dir)))
		},
		accept: func(v float64) (float64, bool) {
			v = math.Round(v)
			if v < float64(MinCodePt) || v > float64(MaxCodePt) {
				return 0, false
			}
			return v, true
		},
	}, func(v float64) { a.setSettingCodeSize(int(v)) })
}

// settingsAppearancePane renders the type world and the preview.
func (a *App) settingsAppearancePane(c *ui.Context, tk theme, sz metrics) {
	// UI and Code are separate modules: each owns its family and size, so
	// changing one never reads as changing the other. The UI size rides
	// Apple HIG's ladder; the code size is a free number (an editor scale
	// is not an interface scale).
	settingsCard(c, tk, sz, "Interface", func() {
		uiSel := a.uiFont
		if uiSel == "" {
			uiSel = "System default"
		}
		settingsRow(c, tk, sz, "UI font", func() {
			settingsControlBox(c, settingsControlW, func() {
				settingsSelect(c, tk, sz, "UI font", fontOptionsWith(a.uiFont, false), &uiSel, func() {
					a.setSettingUIFont(systemWord(uiSel))
				})
			})
		})
		a.settingsUISizeRow(c, tk, sz)
		// The global zoom: mygo scales text, icons and geometry as one.
		// A stepper (not a tier word) because the ask is a continuous
		// "make it bigger", and the 5% step keeps the pixel grid calm.
		zoom := float64(a.zoomPct)
		a.settingsStepperRow(c, tk, sz, "Zoom (%)", "UI zoom",
			&zoom, float64(MinZoomPct), float64(MaxZoomPct), 5,
			func(v float64) { a.setSettingZoom(int(v)) }, &a.stepZoomText)
	})
	settingsCard(c, tk, sz, "Code", func() {
		codeSel := a.codeFont
		if codeSel == "" {
			codeSel = "System default"
		}
		settingsRow(c, tk, sz, "Code font", func() {
			settingsControlBox(c, settingsControlW, func() {
				settingsSelect(c, tk, sz, "Code font", fontOptionsWith(a.codeFont, true), &codeSel, func() {
					a.setSettingCodeFont(systemWord(codeSel))
				})
			})
		})
		a.settingsCodeSizeRow(c, tk, sz)
	})
	// The preview card: the two voices over the paper — the UI voice at
	// the body size, the code voice at the mono size and the code family,
	// both reading the LIVE size sheet so a tier switch lands on flush.
	// The pane's anchor card (Grow 1): the column's residue is the
	// card's own breathing, not the floor's dead air.
	settingsCard(c, tk, sz, "Preview", func() {
		ui.Column(c).FillWidth().Background(tk.CodeBg).
			Radius(sz.SheetRadius).Clip().
			Padding(sz.SheetInset).Gap(sz.Gap).Children(func() {
			ui.Text(c, "The quick brown fox · 0123 · zeta").FontSize(sz.BodySize).
				TextColor(tk.Ink).SingleLine().Label("Font preview")
			ui.Text(c, "func main() { fmt.Println(\"zeta\") } // 0123").
				Font(diffFont).FontSize(sz.MonoSize).TextColor(tk.Muted).
				SingleLine().Label("Code preview")
		})
	}).Grow(1)
}

// settingsTerminalPane is the shell's own face: font family/size/line
// height/ligatures, cursor, contrast and the theme catalog.
func (a *App) settingsTerminalPane(c *ui.Context, tk theme, sz metrics) {
	cursors := 0
	for i, w := range []string{"beam", "block", "underline"} {
		if w == a.termCursor {
			cursors = i
		}
	}
	settingsCard(c, tk, sz, "Font", func() {
		famSel := a.termFontFamily
		if famSel == "" {
			famSel = "System default"
		}
		settingsRow(c, tk, sz, "Family", func() {
			settingsControlBox(c, settingsControlW, func() {
				settingsSelect(c, tk, sz, "Terminal font family", fontOptionsWith(a.termFontFamily, true), &famSel, func() {
					a.setSettingFontFamily(systemWord(famSel))
				})
			})
		})
		fontPt := float64(a.termFontPt)
		a.settingsStepperRow(c, tk, sz, "Size (pt)", "Terminal font size",
			&fontPt, float64(MinFontPt), float64(MaxFontPt), 1,
			func(v float64) { a.setSettingFontPt(int(v)) }, &a.stepPtText)
		lineH := a.termLineHeight
		if lineH == 0 {
			lineH = 1
		}
		a.settingsStepperRow(c, tk, sz, "Line height", "Terminal line height",
			&lineH, 1.0, 2.0, 0.05,
			func(v float64) { a.setSettingLineHeight(v) }, &a.stepLhText)
		lig := a.termLigatures
		settingsSwitchRow(c, tk, sz, "Ligatures", &lig, "Terminal ligatures", func(on bool) {
			a.setSettingLigatures(on)
		})
		boldSel := boldColorDisplay(a.termBoldColor)
		settingsRow(c, tk, sz, "Bold color", func() {
			settingsControlBox(c, settingsControlW, func() {
				settingsSelect(c, tk, sz, "Bold color", []string{"Auto", "bright", "Custom"}, &boldSel, func() {
					a.setSettingBoldColor(boldColorWord(boldSel, a.termBoldColor))
				})
			})
		})
		if boldSel == "Custom" {
			settingsRow(c, tk, sz, "Custom ink", func() {
				settingsControlBox(c, settingsControlW, func() {
					var in ui.Element
					settingsField(c, tk, sz, func() bool { return in.Focused() }, func() {
						in = ui.TextInput(c, &a.termBoldColor).Fill().Height(sz.InputH).
							BorderWidth(0).Background(ui.Transparent).
							Placeholder("#RRGGBB").Label("Custom bold ink").
							OnChange(func() { a.setSettingBoldColor(a.termBoldColor) })
					})
				})
			})
		}
	})
	settingsCard(c, tk, sz, "Cursor", func() {
		settingsRow(c, tk, sz, "Shape", func() {
			settingsControlBox(c, settingsControlW, func() {
				settingsSegmented(c, tk, sz, &cursors, "Cursor shape",
					[]string{"Beam", "Block", "Underline"},
					[]string{"beam", "block", "underline"}, func() {
						a.setSettingCursor([]string{"beam", "block", "underline"}[cursors])
					})
			})
		})
		blink := a.termCursorBlink
		settingsSwitchRow(c, tk, sz, "Blinking cursor", &blink, "Blinking cursor", func(on bool) {
			a.setSettingBlink(on)
		})
		ui.Text(c, "Blink and shape apply live; a running program may still set its own cursor.").
			FontSize(sz.BodySize).TextColor(tk.Faint).MaxLines(2)
	})
	settingsCard(c, tk, sz, "Theme", func() {
		// the light-theme contrast switch
		lightOn := a.termLightOptOn()
		ui.Row(c).FillWidth().Shrink(0).Gap(sz.Gap).AlignItems(ui.Center).
			MinHeight(sz.RowH).Label("Light-theme contrast row").Children(func() {
			ui.Text(c, "Light-theme contrast").FontSize(sz.BodySize).TextColor(tk.Ink).Grow(1)
			if lt := ui.Switch(c, &lightOn).Label("Light-theme contrast"); lt.Changed() {
				a.setSettingLightOpt(lightOn)
			}
		})
		// the catalog fills the card; each row carries a theme chip
		names := ThemeNames()
		// A definite 5-row basis, not a minimum: a min-height leaves the
		// list's content in the page's intrinsic height, which pushed the
		// whole sheet 8px past the window and cut the card at its edge.
		// Grow(1) still fills the card once the page's floor is known.
		ui.Scroll(c).Height(5 * sz.RowH).Grow(1).Shrink(0).FillWidth().
			Children(func() {
				ui.Column(c).FillWidth().Gap(sz.Gap / 4).Children(func() {
					for _, name := range names {
						nameN := name
						active := a.termTheme == nameN
						th := a.terminalPreviewTheme(nameN)
						// The row's NAME is the catalog entry's ("Default"
						// stays Default); the CHIP shows the theme that
						// entry paints now — the default theme resolves to
						// the appearance's own (zeta dark/light).
						label := ThemeByName(nameN).Label
						if label == "" {
							label = nameN
						}
						btn := ui.ButtonBase(c.Key("theme-" + nameN)).
							FillWidth().Height(sz.RowH).Shrink(0).Radius(sz.ControlRadius).
							Role(ui.RoleToggleButton).Checked(active).Label("Theme " + nameN)
						btn.Background(chrome.RowFace(btn, active, tk))
						chrome.RowMark(btn, active, tk, sz)
						ink := tk.Ink
						btn.Children(func() {
							ui.Row(c).FillWidth().AlignItems(ui.Center).Gap(sz.Gap).
								Padding(sz.Gap/4, sz.Gap, sz.Gap/4, sz.Gap).Children(func() {
								ui.Text(c, label).FontSize(sz.BodySize).TextColor(ink).
									Grow(1).Shrink(1).MaxLines(1)
								themeChip(c, th, tk, sz)
							})
						})
						if btn.Clicked() {
							a.setSettingTheme(nameN)
						}
					}
				})
			})
	}).Grow(1)
}

// themeChip is one theme's theme at a glance: the theme's OWN
// background as the chip's fill (hairline-edged, so a light theme reads
// on the light card), with its six ANSI hues as a strip inside. The
// old four dots showed inks without the plane — a dark theme and a
// light theme could wear near-identical dots, and the swatch said
// nothing about the surface the terminal would paint.
func themeChip(c *ui.Context, th terminalTheme, tk theme, sz metrics) {
	ui.Box(c).Width(48).Height(sz.Check).Shrink(0).Radius(sz.RadiusS).
		Draw(func(p *ui.Painter, r ui.Rect) {
			p.FillRadii(r, uniCorners(sz.RadiusS), th.BG)
			p.Stroke(r, tk.Hairline, sz.RadiusS, sz.HairlineW)
			x := r.X + 4
			for _, col := range th.ANSI[1:7] { // red, green, yellow, blue, magenta, cyan
				p.Fill(ui.Rect{X: x, Y: r.Y + 3, W: 5, H: r.H - 6}, col, 1)
				x += 5 + 2
			}
		})
}

// settingsStartupPane is the spawn policy: shell, directory, scrollback
// and the named profiles.
func (a *App) settingsStartupPane(c *ui.Context, tk theme, sz metrics) {
	settingsCard(c, tk, sz, "Startup", func() {
		shellSel := shellDisplay(a.termShell)
		settingsRow(c, tk, sz, "Shell", func() {
			settingsControlBox(c, settingsControlW, func() {
				settingsSelect(c, tk, sz, "Startup shell", shellOptions(a.termShell), &shellSel, func() {
					a.setSettingShell(shellWord(shellSel))
				})
			})
		})
		cwdSel := cwdDisplay(a.termCwd)
		settingsRow(c, tk, sz, "Startup dir", func() {
			settingsControlBox(c, settingsControlW, func() {
				settingsSelect(c, tk, sz, "Startup directory", cwdOptions(a.termCwd), &cwdSel, func() {
					a.setSettingCwd(cwdWord(cwdSel))
				})
			})
		})
		sbSel := scrollbackDisplay(a.termScrollback)
		settingsRow(c, tk, sz, "Scrollback", func() {
			settingsControlBox(c, settingsControlW, func() {
				settingsSelect(c, tk, sz, "Scrollback lines", scrollbackOptions(a.termScrollback), &sbSel, func() {
					a.setSettingScrollback(scrollbackWord(sbSel))
				})
			})
		})
		if hasShell := a.termView != nil; hasShell {
			// a running shell keeps the old spawn until it restarts
			ui.Row(c).FillWidth().Shrink(0).AlignItems(ui.Center).Gap(sz.Gap).
				Children(func() {
					ui.Text(c, "Applies to the next shell.").
						FontSize(sz.BodySize).TextColor(tk.Faint).Grow(1).Shrink(1).MaxLines(1)
					restart := ui.ButtonBase(c.Key("settings-restart")).
						Height(sz.InputH).Shrink(0).Radius(sz.ControlRadius).
						Role(ui.RoleButton).Label("Restart shell")
					restart.Background(chrome.HoverFace(restart, restart.Hovered(), tk))
					restart.Children(func() {
						ui.Text(c, "Restart shell").FontSize(sz.BodySize).TextColor(tk.Ink)
					})
					if restart.Clicked() {
						a.confirmRestart = true
					}
				})
		}
		a.mu.Lock()
		nProfiles := len(a.cfg.Terminal.Profiles)
		a.mu.Unlock()
		if nProfiles > 0 {
			ui.Text(c, "The default profile overrides this shell, args and start dir.").
				FontSize(sz.BodySize).TextColor(tk.Faint).MaxLines(2)
		}
	})
	a.settingsProfilesCard(c, tk, sz).Grow(1)
}

// settingsProfilesCard lists the named profiles; the row body pins the
// default, Edit opens the modal, Delete asks once. The element comes
// back for the Startup pane's anchor-card stretch.
func (a *App) settingsProfilesCard(c *ui.Context, tk theme, sz metrics) ui.Element {
	a.mu.Lock()
	profiles := append([]ProfileConfig(nil), a.cfg.Terminal.Profiles...)
	def := a.termDefaultProfile
	a.mu.Unlock()
	defIdx := 0
	for i := range profiles {
		if profiles[i].Name == def {
			defIdx = i
		}
	}
	card := settingsCard(c, tk, sz, "Profiles", func() {
		if len(profiles) == 0 {
			ui.Text(c, "No profiles").
				FontSize(sz.BodySize).TextColor(tk.Faint).MaxLines(2)
		} else {
			visible := min(len(profiles), 5)
			h := float32(visible)*sz.InputH + float32(max(visible-1, 0))*sz.XS
			ui.Scroll(c).Height(h).FillWidth().Children(func() {
				ui.Column(c).FillWidth().Gap(sz.XS).Children(func() {
					for i, p := range profiles {
						isDefault := i == defIdx
						profRow := ui.Row(c).FillWidth().Height(sz.InputH).AlignItems(ui.Center).
							Gap(sz.XS).Label("Profile " + p.Name)
						// secondary row verbs wait for hover or focus
						rowReveal := profRow.Hovered() || profRow.FocusWithin()
						profRow.Children(func() {
							body := ui.ButtonBase(c.Key("profile-" + p.Name)).
								Height(sz.InputH).Grow(1).Shrink(1).Radius(sz.ControlRadius).
								Role(ui.RoleToggleButton).Checked(isDefault).Label("Use profile " + p.Name)
							body.Background(chrome.RowFace(body, isDefault, tk))
							chrome.RowMark(body, isDefault, tk, sz)
							body.Children(func() {
								ui.Row(c).FillWidth().AlignItems(ui.Center).Gap(sz.Gap).
									Padding(0, sz.Gap, 0, sz.Gap).Children(func() {
									ui.Text(c, p.Name).FontSize(sz.BodySize).TextColor(tk.Ink).
										Shrink(1).MaxLines(1)
									hint := p.Shell
									if hint == "" {
										hint = "default shell"
									}
									ui.Text(c, hint).FontSize(sz.CardMeta).Font(diffFont).
										TextColor(tk.Faint).Grow(1).Shrink(1).MaxLines(1)
									if isDefault {
										ui.Text(c, "default").FontSize(sz.CardMeta).Font(diffFont).
											TextColor(tk.Muted).Shrink(0)
									}
								})
							})
							if body.Clicked() {
								a.setSettingDefaultProfile(p.Name)
							}
							settingsChip(c, tk, sz, "profile-edit-"+p.Name, "Edit", false, rowReveal, func() {
								a.openProfileEditor(i)
							})
							settingsChip(c, tk, sz, "profile-del-"+p.Name, "Delete", true, rowReveal, func() {
								a.profileDelIdx = i
								a.confirmProfileDel = true
							})
						})
					}
				})
			})
		}
		add := ui.ButtonBase(c.Key("profile-add")).FillWidth().Height(sz.InputH).
			Shrink(0).Radius(sz.ControlRadius).Role(ui.RoleButton).Label("New profile").
			Justify(ui.Start).Padding(0, sz.Gap, 0, sz.Gap)
		add.Background(chrome.HoverFace(add, add.Hovered(), tk))
		add.Children(func() {
			ui.Text(c, "+ New Profile").FontSize(sz.BodySize).TextColor(tk.Muted)
		})
		if add.Clicked() {
			a.openProfileEditor(-1)
		}
	})
	return card
}

// settingsChip is a small inline row verb.
func settingsChip(c *ui.Context, tk theme, sz metrics, key, label string, danger, reveal bool, fn func()) {
	b := ui.ButtonBase(c.Key(key)).Height(sz.InputH).Shrink(0).
		Radius(sz.ControlRadius).Role(ui.RoleButton).Label(label).
		Padding(0, sz.Gap, 0, sz.Gap)
	b.Background(chrome.HoverFace(b, b.Hovered(), tk))
	b.Children(func() {
		col := tk.Muted
		if danger {
			col = tk.DeleText
		}
		ui.Text(c, label).FontSize(sz.BodySize).TextColor(col)
	})
	intentReveal(b, reveal)
	if b.Clicked() {
		fn()
	}
}

// settingsAboutPane is the build/identity card. The single card is also
// the pane's anchor (Grow 1): one row stack in a 680-tall page read as
// orphaned content, the anchored card reads as a surface with breathing.
func (a *App) settingsAboutPane(c *ui.Context, tk theme, sz metrics) {
	version, commit, built := buildInfo()
	settingsCard(c, tk, sz, "About", func() {
		for _, row := range [][2]string{
			{"Version", version},
			{"Channel", "Experimental"},
			{"Commit", commit},
			{"Built", built},
			{"Go runtime", runtime.Version()},
		} {
			ui.Row(c).FillWidth().Shrink(0).MinHeight(sz.InputH).
				AlignItems(ui.Center).Gap(sz.Gap).Children(func() {
				ui.Text(c, row[0]).FontSize(sz.BodySize).TextColor(tk.Muted).Width(110)
				ui.Text(c, row[1]).FontSize(sz.BodySize).Font(diffFont).
					TextColor(tk.Ink).Grow(1).Shrink(1).MaxLines(1)
			})
		}
	}).Grow(1)
}

// buildInfo reads the Go build's stamp: the module version and the VCS
// settings the toolchain embeds; a plain `go run` answers devel.
func buildInfo() (version, commit, built string) {
	version, commit, built = "devel", "—", "—"
	if bi, ok := debug.ReadBuildInfo(); ok {
		if bi.Main.Version != "" && bi.Main.Version != "(devel)" {
			version = bi.Main.Version
		}
		for _, s := range bi.Settings {
			switch s.Key {
			case "vcs.revision":
				if len(s.Value) > 12 {
					commit = s.Value[:12]
				} else if s.Value != "" {
					commit = s.Value
				}
			case "vcs.time":
				if s.Value != "" {
					built = s.Value
				}
			}
		}
	}
	return version, commit, built
}

// ---- profile editor ----

// openProfileEditor stages a profile (idx -1 = new) and opens the modal.
func (a *App) openProfileEditor(idx int) {
	a.mu.Lock()
	var d ProfileConfig
	if idx >= 0 && idx < len(a.cfg.Terminal.Profiles) {
		d = a.cfg.Terminal.Profiles[idx]
		d.Args = append([]string(nil), d.Args...)
		d.Env = append([]string(nil), d.Env...)
	}
	a.profileDraft = d
	a.profileEditIdx = idx
	a.profileArgsText = strings.Join(d.Args, " ")
	a.profileEnvText = strings.Join(d.Env, "\n")
	a.profileErr = ""
	a.profileEditOpen = true
	a.mu.Unlock()
	a.invalidate()
}

// profileEditor paints the edit modal: Name, Shell, Args, Startup dir
// and the Env lines, with Save/Cancel/Delete.
func (a *App) profileEditor(c *ui.Context, tk theme, sz metrics) {
	if !a.profileEditOpen {
		return
	}
	ui.DialogBase(c, &a.profileEditOpen, func(backdrop, panel ui.Element) {
		backdrop.Background(scrimInk)
		_ = panel
		floatShell(c, tk, sz, "Profile editor").Width(500).Gap(sz.Gap).Children(func() {
			ui.Text(c, "Edit profile").FontSize(sz.TitleSize).FontWeight(600).TextColor(tk.Ink)
			profileDialogRow(c, tk, sz, "Name", func() {
				var in ui.Element
				settingsField(c, tk, sz, func() bool { return in.Focused() }, func() {
					in = ui.TextInput(c, &a.profileDraft.Name).Fill().Height(sz.InputH).
						BorderWidth(0).Background(ui.Transparent).
						Placeholder("Profile name").Label("Profile name")
				})
			})
			profileDialogRow(c, tk, sz, "Shell", func() {
				var in ui.Element
				settingsField(c, tk, sz, func() bool { return in.Focused() }, func() {
					in = ui.TextInput(c, &a.profileDraft.Shell).Fill().Height(sz.InputH).
						BorderWidth(0).Background(ui.Transparent).
						Placeholder("default shell").Label("Profile shell")
				})
			})
			profileDialogRow(c, tk, sz, "Args", func() {
				var in ui.Element
				settingsField(c, tk, sz, func() bool { return in.Focused() }, func() {
					in = ui.TextInput(c, a.profileDraftArgsText()).Fill().Height(sz.InputH).
						BorderWidth(0).Background(ui.Transparent).
						Placeholder("-l -i").Label("Profile args")
				})
			})
			profileDialogRow(c, tk, sz, "Startup dir", func() {
				cwd := cwdDisplay(a.profileDraft.Cwd)
				settingsSelect(c, tk, sz, "Profile startup dir", cwdOptions(a.profileDraft.Cwd), &cwd, func() {
					a.profileDraft.Cwd = cwdWord(cwd)
				})
			})
			ui.Text(c, "Environment (KEY=VALUE, one per line)").FontSize(sz.BodySize).
				TextColor(tk.Muted)
			var env ui.Element
			settingsFieldH(c, tk, sz, 84, func() bool { return env.Focused() }, func() {
				env = ui.TextArea(c, &a.profileEnvText).Fill().
					BorderWidth(0).Background(ui.Transparent).
					Label("Profile environment")
			})
			if a.profileErr != "" {
				ui.Text(c, a.profileErr).FontSize(sz.BodySize).TextColor(tk.DeleText).MaxLines(2)
			}
			ui.Row(c).FillWidth().AlignItems(ui.Center).Gap(sz.Gap).Children(func() {
				if a.profileEditIdx >= 0 {
					del := ui.ButtonBase(c.Key("profile-editor-delete")).Height(sz.InputH).
						Shrink(0).Radius(sz.ControlRadius).Role(ui.RoleButton).Label("Delete profile")
					del.Background(chrome.HoverFace(del, del.Hovered(), tk))
					del.Children(func() {
						ui.Text(c, "Delete").FontSize(sz.BodySize).TextColor(tk.DeleText)
					})
					if del.Clicked() {
						a.profileDelIdx = a.profileEditIdx
						a.profileEditOpen = false
						a.confirmProfileDel = true
					}
				}
				ui.Spacer(c).Grow(1)
				cancel := ui.ButtonBase(c.Key("profile-editor-cancel")).Height(sz.InputH).
					Shrink(0).Radius(sz.ControlRadius).Role(ui.RoleButton).Label("Cancel profile edit")
				cancel.Background(chrome.HoverFace(cancel, cancel.Hovered(), tk))
				cancel.Children(func() {
					ui.Text(c, "Cancel").FontSize(sz.BodySize).TextColor(tk.Muted)
				})
				if cancel.Clicked() {
					a.profileEditOpen = false
				}
				save := ui.ButtonBase(c.Key("profile-editor-save")).Height(sz.InputH).
					Shrink(0).Radius(sz.ControlRadius).Role(ui.RoleButton).Label("Save profile")
				save.Background(tk.Accent)
				save.Children(func() {
					ui.Text(c, "Save").FontSize(sz.BodySize).TextColor(tk.OnAccent)
				})
				if save.Clicked() {
					a.saveProfileEditor()
				}
			})
		})
	})
}

// profileDialogRow is one label/control line inside the profile modal.
func profileDialogRow(c *ui.Context, tk theme, sz metrics, label string, control func()) {
	ui.Row(c).FillWidth().Shrink(0).MinHeight(sz.InputH).
		AlignItems(ui.Center).Gap(sz.Gap).Children(func() {
		ui.Text(c, label).FontSize(sz.BodySize).TextColor(tk.Muted).Width(96)
		ui.Column(c).Grow(1).Shrink(1).Children(control)
	})
}

// profileDraftArgsText is the Args field's stable binding: TextInput
// edits a string, the draft keeps the slice — the field parses on Save.
// The pointer rides the draft's own text field (a package-level scratch
// would cross-edit two dialogs; only one profile editor exists at a
// time, so the app holds it).
func (a *App) profileDraftArgsText() *string { return &a.profileArgsText }

// saveProfileEditor validates and commits the draft into cfg.
func (a *App) saveProfileEditor() {
	name := strings.TrimSpace(a.profileDraft.Name)
	if name == "" {
		a.profileErr = "A profile needs a name."
		return
	}
	a.mu.Lock()
	for i, p := range a.cfg.Terminal.Profiles {
		if i != a.profileEditIdx && p.Name == name {
			a.mu.Unlock()
			a.profileErr = "That name is already taken."
			return
		}
	}
	d := a.profileDraft
	d.Name = name
	d.Shell = strings.TrimSpace(d.Shell)
	d.Cwd = normalizeCwdWord(d.Cwd)
	d.Args = strings.Fields(a.profileArgsText)
	d.Env = parseEnvLines(a.profileEnvText)
	oldDefault := a.termDefaultProfile
	if a.profileEditIdx >= 0 && a.profileEditIdx < len(a.cfg.Terminal.Profiles) {
		oldName := a.cfg.Terminal.Profiles[a.profileEditIdx].Name
		a.cfg.Terminal.Profiles[a.profileEditIdx] = d
		if oldDefault == oldName {
			oldDefault = d.Name
		}
	} else {
		a.cfg.Terminal.Profiles = append(a.cfg.Terminal.Profiles, d)
		if oldDefault == "" {
			oldDefault = d.Name
		}
	}
	a.termDefaultProfile = oldDefault
	a.cfg.Terminal.DefaultProfile = oldDefault
	a.mu.Unlock()
	a.profileEditOpen = false
	a.profileErr = ""
	a.saveSettings()
	a.invalidate()
}

// deleteProfile removes idx and repairs the default pointer.
func (a *App) deleteProfile(idx int) {
	a.mu.Lock()
	if idx < 0 || idx >= len(a.cfg.Terminal.Profiles) {
		a.mu.Unlock()
		return
	}
	removed := a.cfg.Terminal.Profiles[idx].Name
	a.cfg.Terminal.Profiles = append(a.cfg.Terminal.Profiles[:idx], a.cfg.Terminal.Profiles[idx+1:]...)
	if a.termDefaultProfile == removed {
		a.termDefaultProfile = ""
		if len(a.cfg.Terminal.Profiles) > 0 {
			a.termDefaultProfile = a.cfg.Terminal.Profiles[0].Name
		}
	}
	a.cfg.Terminal.DefaultProfile = a.termDefaultProfile
	a.mu.Unlock()
	a.saveSettings()
	a.invalidate()
}

// parseEnvLines trims and drops blank lines from the modal's text area.
func parseEnvLines(text string) []string {
	var out []string
	for line := range strings.SplitSeq(text, "\n") {
		line = strings.TrimSpace(line)
		if line != "" {
			out = append(out, line)
		}
	}
	if len(out) == 0 {
		return nil
	}
	return out
}

// ---- option vocabularies ----

// shellDisplay maps the config's empty shell to its "Default" handle.
func shellDisplay(shell string) string {
	if strings.TrimSpace(shell) == "" {
		return "Default ($SHELL)"
	}
	return strings.TrimSpace(shell)
}

// shellWord maps the handle back to the config's empty shell.
func shellWord(display string) string {
	if display == "Default ($SHELL)" {
		return ""
	}
	return strings.TrimSpace(display)
}

// shellOptions lists the default handle, the platform's common shells
// that exist, and whatever literal the config already names.
func shellOptions(current string) []string {
	out := []string{"Default ($SHELL)"}
	seen := map[string]bool{"Default ($SHELL)": true}
	for _, name := range []string{"bash", "zsh", "fish", "nu", "elvish", "sh", "pwsh", "powershell"} {
		if p, err := exec.LookPath(name); err == nil && !seen[p] {
			seen[p] = true
			out = append(out, p)
		}
	}
	cur := strings.TrimSpace(current)
	if cur != "" && !seen[cur] {
		out = append(out, cur)
	}
	return out
}

// cwdDisplay/cwdWord map the startup-dir vocabulary; a literal stays a
// config-file value the list carries when it is the current choice.
func cwdDisplay(word string) string {
	switch normalizeCwdWord(word) {
	case "":
		return "Repository root"
	case "home":
		return "Home directory"
	case "inherit":
		return "Inherit launch dir"
	}
	return strings.TrimSpace(word)
}

func cwdWord(display string) string {
	switch display {
	case "Repository root":
		return ""
	case "Home directory":
		return "home"
	case "Inherit launch dir":
		return "inherit"
	}
	return strings.TrimSpace(display)
}

// cwdOptions is the two enum handles (plus the current literal, if any).
func cwdOptions(current string) []string {
	out := []string{"Repository root", "Home directory", "Inherit launch dir"}
	if d := cwdDisplay(current); d != "" && !containsString(out, d) {
		out = append(out, d)
	}
	return out
}

func containsString(list []string, want string) bool {
	return slices.Contains(list, want)
}

// boldColorDisplay maps the config's bold color to the select's words.
func boldColorDisplay(word string) string {
	switch strings.ToLower(strings.TrimSpace(word)) {
	case "":
		return "Auto"
	case "bright":
		return "bright"
	}
	return "Custom"
}

// boldColorWord maps the select back to a config value; choosing Custom
// seeds a usable hex when the stored value is still Auto/bright.
func boldColorWord(display, current string) string {
	switch display {
	case "Auto":
		return ""
	case "bright":
		return "bright"
	}
	if isHexColor(strings.TrimSpace(current)) {
		return strings.TrimSpace(current)
	}
	return "#FFCC00"
}

// scrollbackDisplay maps the config's cap to the preset list's words.
func scrollbackDisplay(n int) string {
	if n == 0 {
		return "Unlimited"
	}
	return strconv.Itoa(n)
}

// scrollbackWord maps the preset word back to the config value.
func scrollbackWord(display string) int {
	if display == "Unlimited" {
		return 0
	}
	n, err := strconv.Atoi(display)
	if err != nil {
		return DefaultScrollback
	}
	return clampScrollback(n)
}

// scrollbackOptions lists the presets plus any custom value.
func scrollbackOptions(current int) []string {
	out := []string{"1000", "5000", "10000", "50000", "Unlimited"}
	if d := scrollbackDisplay(current); !containsString(out, d) {
		out = append(out, d)
	}
	return out
}

// ---- setters ----

// setSettingCursor/Blink/Theme write one [terminal] preference back to
// the config file immediately and apply to the shells that are already
// running: a pref that only took effect at the next opened shell, with
// no word of it, read to every user as "the setting is broken".
func (a *App) setSettingCursor(word string) {
	a.mu.Lock()
	a.termCursor = word
	a.mu.Unlock()
	a.applyTerminalPrefs()
	a.saveSettings()
}

func (a *App) setSettingBlink(on bool) {
	a.mu.Lock()
	a.termCursorBlink = on
	a.mu.Unlock()
	a.applyTerminalPrefs()
	a.saveSettings()
}

func (a *App) setSettingTheme(word string) {
	a.mu.Lock()
	a.termTheme = word
	a.mu.Unlock()
	a.applyTerminalPrefs()
	a.saveSettings()
}

func (a *App) setSettingFontPt(pt int) {
	if pt < int(MinFontPt) {
		pt = int(MinFontPt)
	}
	if pt > int(MaxFontPt) {
		pt = int(MaxFontPt)
	}
	a.mu.Lock()
	a.termFontPt = pt
	a.mu.Unlock()
	a.applyTerminalPrefs()
	a.saveSettings()
}

// setSettingFontFamily switches the shell face; an empty family is the
// platform's monospace stack.
func (a *App) setSettingFontFamily(family string) {
	a.mu.Lock()
	a.termFontFamily = strings.TrimSpace(family)
	a.mu.Unlock()
	a.applyTerminalPrefs()
	a.saveSettings()
}

func (a *App) setSettingLineHeight(v float64) {
	v = clampLineHeight(v)
	a.mu.Lock()
	a.termLineHeight = v
	a.mu.Unlock()
	a.applyTerminalPrefs()
	a.saveSettings()
}

func (a *App) setSettingLigatures(on bool) {
	a.mu.Lock()
	a.termLigatures = on
	a.mu.Unlock()
	a.applyTerminalPrefs()
	a.saveSettings()
}

// setSettingBoldColor stores the raw bold-color word.
func (a *App) setSettingBoldColor(word string) {
	a.mu.Lock()
	a.termBoldColor = strings.TrimSpace(word)
	a.mu.Unlock()
	a.applyTerminalPrefs()
	a.saveSettings()
}

// the appearance setters land the value and write the config
func (a *App) setSettingUIFont(family string) {
	a.mu.Lock()
	a.uiFont = family
	a.mu.Unlock()
	a.applyAppearance()
	a.saveSettings()
	a.invalidate()
}

func (a *App) setSettingCodeFont(family string) {
	a.mu.Lock()
	a.codeFont = family
	a.mu.Unlock()
	a.applyAppearance()
	a.saveSettings()
	a.invalidate()
}

func (a *App) setSettingUISize(pt int) {
	a.mu.Lock()
	a.uiSize = clampUIPt(UIPt(pt))
	a.mu.Unlock()
	a.applyAppearance()
	a.saveSettings()
	a.invalidate()
}

func (a *App) setSettingCodeSize(pt int) {
	a.mu.Lock()
	a.codeSize = clampCodePt(CodePt(pt))
	a.mu.Unlock()
	a.applyAppearance()
	a.saveSettings()
	a.invalidate()
}

// setSettingZoom writes the global UI zoom: the next frame's views push
// mygo's SetZoom, which rebuilds at the new size before it shows.
func (a *App) setSettingZoom(pct int) {
	a.mu.Lock()
	a.zoomPct = clampZoom(pct)
	a.mu.Unlock()
	a.applyAppearance()
	a.saveSettings()
	a.invalidate()
}

// setSettingLightOpt flips the optimizer switch: the pointer is the
// truth (nil read means "on"), the shells re-bake live, the file
// writes whole.
func (a *App) setSettingLightOpt(on bool) {
	a.mu.Lock()
	a.cfg.Terminal.LightOpt = &on
	a.mu.Unlock()
	a.applyTerminalPrefs()
	a.saveSettings()
}

// The spawn-policy setters save only: the running PTY keeps its process,
// directory and ring; Start → Restart shell applies them now.
func (a *App) setSettingShell(shell string) {
	a.mu.Lock()
	a.termShell = strings.TrimSpace(shell)
	a.mu.Unlock()
	a.saveSettings()
	a.invalidate()
}

func (a *App) setSettingCwd(word string) {
	a.mu.Lock()
	a.termCwd = normalizeCwdWord(word)
	a.mu.Unlock()
	a.saveSettings()
	a.invalidate()
}

func (a *App) setSettingScrollback(n int) {
	a.mu.Lock()
	a.termScrollback = clampScrollback(n)
	a.mu.Unlock()
	a.saveSettings()
	a.invalidate()
}

func (a *App) setSettingDefaultProfile(name string) {
	a.mu.Lock()
	a.termDefaultProfile = strings.TrimSpace(name)
	a.cfg.Terminal.DefaultProfile = a.termDefaultProfile
	a.mu.Unlock()
	a.saveSettings()
	a.invalidate()
}

// applyTerminalPrefs pushes the live look onto every shell — liveApply
// is safe on the dead ones too (a nil surface just skips the ride).
func (a *App) applyTerminalPrefs() {
	look := a.termLook()
	for _, tv := range a.termTabs {
		tv.LiveApply(look)
	}
	a.invalidate()
}

// termLightOptOn reads the light_opt switch; nil means on.
func (a *App) termLightOptOn() bool {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.cfg.Terminal.LightOpt == nil || *a.cfg.Terminal.LightOpt
}

func (a *App) saveSettings() {
	a.mu.Lock()
	t := &a.cfg.Terminal
	t.Cursor, t.Blink, t.Theme = a.termCursor, a.termCursorBlink, a.termTheme
	t.FontSize = FontPt(a.termFontPt)
	t.FontFamily, t.LineHeight, t.Ligatures = a.termFontFamily, a.termLineHeight, a.termLigatures
	t.BoldColor = a.termBoldColor
	t.Scrollback, t.Shell, t.Cwd = a.termScrollback, a.termShell, a.termCwd
	t.DefaultProfile = a.termDefaultProfile
	a.cfg.Appearance.UIFont, a.cfg.Appearance.CodeFont = a.uiFont, a.codeFont
	a.cfg.Appearance.UISize, a.cfg.Appearance.CodeSize = a.uiSize, a.codeSize
	a.cfg.Appearance.Zoom = a.zoomPct
	cfg := a.cfg
	a.mu.Unlock()
	if err := saveConfig(cfg); err != nil {
		a.setErr("settings: %v", err)
	}
}
