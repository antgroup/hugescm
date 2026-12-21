package diagnostics

// stage.go renders the diagnostics map's stage: the split card, panel,
// breadcrumb, file rows and the ring header.

import (
	"strconv"
	"strings"
	"time"

	"github.com/antgroup/hugescm/modules/strengthen"

	"github.com/antgroup/hugescm/internal/serow/chrome"
	"github.com/antgroup/hugescm/internal/serow/git"
	"github.com/antgroup/hugescm/internal/serow/i18n"
	"github.com/antgroup/hugescm/internal/serow/tokens"
	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// ---- the heartbeat ring, object map and shimmer lane ----

// ring draws the heartbeat ring: a conic store share, a punched hole
// and the center's size copy.
func ring(h *Host, tk tokens.Theme, sz tokens.Metrics) {
	st := h.State
	s := h.Report.Summary
	store, worktree := int64(0), int64(0)
	if s != nil {
		store, worktree = s.StoreBytes, s.WorktreeBytes
	}
	total := store + worktree
	ratio := float32(0)
	if total > 0 {
		ratio = float32(store) / float32(total)
	}
	// A changed ratio restarts the sweep from this frame's clock; an
	// unchanged one keeps it at rest (or carries on) across page
	// rebuilds, so an unrelated invalidate does not replay the animation.
	if st.RingRatio != ratio {
		st.RingRatio = ratio
		st.RingAt = time.Now()
	}
	center, centerCol := "—", tk.Muted
	if total > 0 {
		center, centerCol = strengthen.FormatSize(store), tk.Ink
	}
	hover := ui.NewSignal(false)
	el := ui.ButtonBase().Key("diagnostics-ring").
		Style(style.Width(ringSize), style.Height(ringSize), style.NoShrink(true)).
		Label("Storage map")
	el.OnHover(hover.Set)
	// The hover swaps the center copy to the exact byte count.
	el.Children(func() {
		ui.Column().Style(style.Width(style.Fill), style.Height(style.Fill), style.Align(style.Center), style.Justify(style.Center)).Children(func() {
			ui.Text(func() string {
				if hover.Get() && store > 0 {
					return strconv.FormatInt(store, 10) + " B"
				}
				return center
			}).Style(style.FontSize(sz.MonoSize), style.Dynamic(func() style.Attr {
				if hover.Get() && store > 0 {
					return style.TextColor(tk.Muted)
				}
				return style.TextColor(centerCol)
			}), style.Shrink(1), style.MaxLines(1), style.MinWidth(0))
		})
	})
	// Sweep clockwise from 12 o'clock to the store's share.
	el.Draw(func(p *ui.Painter, r ui.Rect) {
		// The track is the full disc under the arc.
		p.Fill(r, tk.Sunken2, r.H/2)
		v := ratio
		if !st.RingAt.IsZero() {
			if f := float32(time.Since(st.RingAt)) / float32(ringSweep); f < 1 {
				v = ratio * max(f, 0)
				p.AnimationFrame()
			}
		}
		if v > 0.0005 {
			p.FillConicGradient(r, ui.ConicGradient{
				// Conic angle 0 starts at 12 o'clock.
				Angle: 0,
				Stops: []ui.GradientStop{
					{Color: tk.AccentText, At: 0},
					{Color: tk.AccentText, At: v},
					{Color: style.Transparent, At: v},
				},
			}, r.H/2)
		}
		// Punch the disc back to the band's inner edge with the plate's fill.
		hole := ui.Rect{
			X: r.X + ringWidth, Y: r.Y + ringWidth,
			W: r.W - 2*ringWidth, H: r.H - 2*ringWidth,
		}
		p.Fill(hole, tk.Surface, hole.H/2)
	})
}

// The bubble map stage: layout takeover, one-pass rendering and pointer
// interaction.

// WorkbenchMiddle splits the band between the stage and the diagnostics
// panel. The workbench falls back to the findings column while a report
// has no map; the diagnostics-only form always keeps the split (see
// SurfaceMiddle).
func WorkbenchMiddle(ch Chrome, h *Host, winW float32, fallback func()) {
	if h.Report.Map == nil {
		fallback() // no pane width: the fallback fills the band
		return
	}
	split(ch, h, winW, func() { stage(ch, h, fallback) })
}

// SurfaceMiddle is the diagnostics-only form's split: the stage stays, even
// before (or without) a map, so the form has one layout.
func SurfaceMiddle(ch Chrome, h *Host, winW float32) {
	split(ch, h, winW, func() { stageSurface(ch, h) })
}

// CollapsedStage is the workbench's collapsed-sidebar stage: the stage
// keeps the split's right seam without a panel beside it.
func CollapsedStage(ch Chrome, h *Host, fallback func()) {
	pane(ch, func() { stage(ch, h, fallback) }, true)
}

// split lays the stage and the panel side by side.
func split(ch Chrome, h *Host, winW float32, stageBody func()) {
	sz := ch.Metrics
	st := h.State
	avail := max(320, winW-sz.Rail-sz.HairlineW)
	if st.W <= 0 {
		st.W = avail - sz.List
	}
	st.W = max(200, min(avail-sz.ListMin, st.W))
	// The split gap owns the seam; the pane wrappers carry horizontal
	// breathing and the stage seats flush at the rail.
	w := ui.NewSignal(st.W)
	chrome.WatchChange(w, func(v float32) { st.W = v })
	ui.Split(w,
		func() { pane(ch, stageBody, false) },
		func() { pane(ch, func() { panel(ch, h) }, true) },
	).Gap(sz.ChromeEdge).Style(style.Grow(1), style.MinWidth(0))
}

// pane wraps a split pane and pads its horizontal breathing.
func pane(ch Chrome, body func(), rightSeam bool) {
	sz := ch.Metrics
	right := float32(0)
	if rightSeam {
		right = sz.WindowRim
	}
	// The rail is a card, so its right side keeps the gutter.
	ui.Column().Style(style.Width(style.Fill), style.Height(style.Fill), style.MinWidth(0), style.MinHeight(0), style.Padding(0, right, 0, sz.ChromeEdge)).
		Children(body)
}

// panel renders the compact header, figures and tabs of the diagnostics
// panel.
func panel(ch Chrome, h *Host) {
	tk, sz := ch.Theme, ch.Metrics
	st := h.State
	report := h.Report
	root := report.Map
	loaded, busy, failed := h.Loaded, h.Busy, h.Failed
	acting := h.Acting
	focus := h.Focus
	tab := st.PanelTab
	if tab != TabLargest && tab != TabCheckup {
		// Default the tab by the map face and persist the pick.
		if root == nil {
			tab = TabCheckup
		} else {
			tab = TabLargest
		}
		st.PanelTab = tab
	}

	// Figures: file count and largest at the focus, hot share at the root.
	var filesText, largestText, hotText = "0", "—", "0%"
	if root != nil {
		hotText = hotShareText(hotShare(root))
	}
	if node := mapNodeAt(root, focus); node != nil {
		filesText = strconv.Itoa(mapCountFiles(node))
		if largest := mapLargestFile(node); largest != nil {
			largestText = strengthen.FormatSize(largest.Size)
		}
	}

	// The summary line's warn count takes full ink.
	warnN, infoN := countChecks(report)
	clean := loaded && warnN == 0 && infoN == 0
	voice := tk.Muted
	if warnN > 0 {
		voice = tk.Ink
	}

	// The panel face is one card; the split wrapper carries horizontal
	// breathing and this margin the vertical pair.
	chrome.BlockShell(tk, sz, "Diagnostics panel card").Style(style.Width(style.Fill), style.Height(style.Fill), style.MinWidth(0), style.MinHeight(0), style.Margin(sz.SeamTop, 0, sz.WindowRim, 0)).
		Children(func() {
			// The failure banner lane.
			if h.Banner != nil {
				h.Banner()
			}
			// The repo line with the rerun at its right end.
			ui.Row().Style(style.NoShrink(true), style.Width(style.Fill), style.Align(style.Center), style.Padding(sz.Gap, sz.Pad, sz.XS, sz.Pad), style.Gap(sz.XS)).Children(func() {
				ui.Text(panelRootName(root)).Style(style.FontSize(sz.BodySize), style.FontWeight(600), style.TextColor(tk.Ink), style.Shrink(1), style.MaxLines(1), style.MinWidth(0))
				ui.Spacer().Style(style.Grow(1))
				if h.OpenWindow != nil {
					openWindow(ch, h)
				}
				rerun(ch, h, busy || acting)
			})
			// The ring row with the summary counts beside it.
			ui.Row().Style(style.NoShrink(true), style.Width(style.Fill), style.Align(style.Center), style.Padding(sz.XS, sz.Pad), style.Gap(sz.Gap)).Children(func() {
				ring(h, tk, sz)
				if loaded && !clean {
					i18n.Textf("%d to fix · %d notices", warnN, infoN).Style(
						style.FontSize(sz.BodySize), style.TextColor(voice),
						style.Shrink(1), style.MaxLines(1), style.MinWidth(0))
				}
			})
			// Three equal mono figures that hold their shape.
			ui.Row().Style(style.NoShrink(true), style.Width(style.Fill), style.Align(style.Baseline), style.Padding(0, sz.Pad, sz.Gap, sz.Pad), style.Gap(sz.Gap)).Children(func() {
				figure(ch, filesText, "Files", tk)
				figure(ch, largestText, "Largest file", tk)
				figure(ch, hotText, "≥1MB share", tk)
			})
			// The segmented tab row; the pick persists on the state.
			tabSig := ui.NewSignal(tab)
			chrome.WatchChange(tabSig, func(v int) {
				st.PanelTab = v
				h.Invalidate()
			})
			ui.Row().Style(style.NoShrink(true), style.Width(style.Fill), style.Padding(0, sz.Pad, sz.Gap, sz.Pad)).Children(func() {
				ui.Segmented(tabSig, "Largest", "Checks").FillEqually().
					Style(style.Height(sz.InputH)).Label(i18n.T("Diagnostics panel tab"))
			})
			// The panel owns the busy skeleton; otherwise the tab's list.
			ui.Dynamic(func() {
				switch {
				case busy:
					skeleton(ch)
				case tabSig.Get() == TabCheckup:
					findingsBody(ch, h, report, loaded, busy, failed)
				default:
					largestBody(ch, h, root, focus)
				}
			})
		})
}

// openWindow seats the separate-window verb in the panel's repo line.
func openWindow(ch Chrome, h *Host) {
	tk, sz := ch.Theme, ch.Metrics
	label := i18n.T("Open diagnostics in new window")
	btn := ui.ButtonBase().Key("diagnostics-new-window").
		Style(style.Width(sz.HeadBtn), style.Height(sz.HeadBtn), style.NoShrink(true),
			style.Align(style.Center), style.Justify(style.Center), style.Radius(sz.RadiusS), chrome.HoverFace(tk)).
		Label(label)
	btn.Tooltip(label)
	btn.Children(func() { chrome.IconEl("arrow-expand-02", sz.Icon, tk.Muted) })
	btn.OnClick(func() {
		h.OpenWindow()
	})
}

// panelRootName returns the root's name, or "repo".
func panelRootName(root *git.DiagnosticMapNode) string {
	if root != nil && root.Name != "" {
		return root.Name
	}
	return "repo"
}

// figure renders one mono figure over its small label.
func figure(ch Chrome, value, label string, tk tokens.Theme) {
	sz := ch.Metrics
	ui.Column().Style(style.Grow(1), style.MinWidth(0), style.Gap(sz.XS)).Children(func() {
		ui.Text(value).Style(style.Font(ch.MonoFont), style.FontSize(sz.MonoSize), style.TextColor(tk.Ink), style.Shrink(1), style.MaxLines(1), style.MinWidth(0))
		// The label drops a tier under the value.
		i18n.Text(label).Style(style.Font(ch.MonoFont), style.FontSize(sz.CardCaps),
			style.TextColor(tk.Faint), style.Shrink(1), style.MaxLines(1), style.MinWidth(0))
	})
}

// largestBody lists the focus folder's files, largest first.
func largestBody(ch Chrome, h *Host, root *git.DiagnosticMapNode, focus string) {
	sz := ch.Metrics
	ui.ScrollView().Style(style.Grow(1), style.MinHeight(0)).TrackScroll(&h.State.LargestScroll).Children(func() {
		ui.Column().Style(style.Width(style.Fill), style.Padding(sz.Gap, sz.Pad), style.Gap(1)).
			Children(func() {
				node := mapNodeAt(root, focus)
				switch {
				case node == nil:
					i18n.Text("This directory is not on the map").Style(style.FontSize(sz.MonoSize),
						style.TextColor(ch.Theme.Faint))
				case len(node.Files) == 0:
					i18n.Text("No direct files in this directory").Style(style.FontSize(sz.MonoSize),
						style.TextColor(ch.Theme.Faint))
				default:
					for i, f := range node.Files {
						if i >= panelFileCap {
							break
						}
						fileRow(ch, h, root, f)
					}
					if len(node.Files) > panelFileCap {
						// The cap's honest footnote.
						i18n.Textf("Only the %d largest files are shown", panelFileCap).Style(
							style.FontSize(sz.MonoSize), style.TextColor(ch.Theme.Faint), style.Shrink(1))
					}
				}
			})
	})
}

// fileRow renders one largest-file row with its family chip, name and
// right-aligned size.
func fileRow(ch Chrome, h *Host, root *git.DiagnosticMapNode, f *git.DiagnosticMapFile) {
	tk, sz := ch.Theme, ch.Metrics
	row := ui.ButtonBase().Key("diagnostics-file "+f.Path).Style(style.Width(style.Fill), style.NoShrink(true), style.Height(sz.RowH), style.Radius(sz.RadiusS), chrome.HoverFace(tk))
	hover := ui.NewSignal(false)
	row.OnHover(hover.Set)
	row.Children(func() {
		ui.Row().Style(style.Width(style.Fill), style.Padding(sz.Gap/2, 0), style.Align(style.Center), style.Gap(sz.Gap)).Children(func() {
			// The family chip repeats the map's slot color; no slot means no chip.
			if slot, ok := familyIndex(root, f.Path); ok {
				ui.Box().Style(style.Width(10), style.Height(10), style.Radius(3), style.Background(familyColor(tk, slot)), style.NoShrink(true))
			}
			ui.Text(f.Name).Style(style.Font(ch.MonoFont), style.FontSize(sz.MonoSize), style.TextColor(tk.Ink), style.Shrink(1), style.MaxLines(1), style.MinWidth(0), style.Ellipsis("…"))
			ui.Spacer().Style(style.Grow(1))
			if f.Ignored {
				ui.Box().Style(style.Width(6), style.Height(6), style.Radius(3), style.Background(tk.Faint), style.NoShrink(true))
			}
			sizeInk := func() style.Color {
				if hover.Get() {
					return tk.Ink
				}
				return tk.Muted
			}
			ui.Text(strengthen.FormatSize(f.Size)).Style(style.Font(ch.MonoFont), style.FontSize(sz.MonoSize), style.TextColor(sizeInk), style.Width(sizeCol), style.TextAlign(style.End), style.MaxLines(1), style.NoShrink(true))
		})
	})
	row.OnClick(func() {
		// The row opens the file in the editor, same as the map's file cell.
		h.OpenFile(f.Path)
		h.Invalidate()
	})
}

// stage renders the breadcrumb band over the bubble canvas.
func stage(ch Chrome, h *Host, fallback func()) {
	root := h.Report.Map
	if root == nil {
		// Without a map the fallback face takes the stage.
		fallback()
		return
	}
	stageCard(ch, h, root, h.Focus)
}

// stageSurface is the diagnostics-only form's stage: the map when it has
// landed, else a standing placeholder. It never falls back to the
// findings column — that face lives in the panel's Checks tab.
func stageSurface(ch Chrome, h *Host) {
	tk, sz := ch.Theme, ch.Metrics
	root := h.Report.Map
	if root == nil {
		note := "Mapping the repository…"
		switch {
		case h.Failed:
			note = "The repository map could not be loaded"
		case h.Loaded:
			note = "No repository map"
		}
		chrome.BlockShell(tk, sz, "Diagnostics stage card").Style(style.Width(style.Fill), style.Height(style.Fill), style.MinWidth(0), style.MinHeight(0), style.Margin(sz.SeamTop, 0, sz.WindowRim, 0)).
			Children(func() { chrome.FlatNote(tk, sz, note, style.Transparent) })
		return
	}
	stageCard(ch, h, root, h.Focus)
}

// stageCard is the stage's shared card: breadcrumb over the canvas.
func stageCard(ch Chrome, h *Host, root *git.DiagnosticMapNode, focus string) {
	tk, sz := ch.Theme, ch.Metrics
	// The stage face is one card; the split wrapper carries horizontal
	// breathing and the canvas keeps its radius and sunken plate.
	chrome.BlockShell(tk, sz, "Diagnostics stage card").Style(style.Width(style.Fill), style.Height(style.Fill), style.MinWidth(0), style.MinHeight(0), style.Margin(sz.SeamTop, 0, sz.WindowRim, 0)).
		Children(func() {
			crumb(ch, h, root, focus)
			bubbleMap(ch, h, root, focus)
		})
}

// crumb renders clickable focus segments under a hairline; at the root
// it stays hidden.
func crumb(ch Chrome, h *Host, root *git.DiagnosticMapNode, focus string) {
	if focus == "" {
		return
	}
	tk, sz := ch.Theme, ch.Metrics
	rootName := "repo"
	if root != nil && root.Name != "" {
		rootName = root.Name
	}
	ui.Row().Style(style.NoShrink(true), style.Width(style.Fill), style.Align(style.Center), style.Height(crumbH), style.Padding(0, sz.Pad), style.Gap(sz.XS)).
		Children(func() {
			crumbSeg(ch, h, focus, "", rootName, focus == "")
			segs := strings.Split(focus, "/")
			for i, seg := range segs {
				if seg == "" {
					continue
				}
				prefix := strings.Join(segs[:i+1], "/")
				crumbSeg(ch, h, focus, prefix, seg, prefix == focus)
				if i < len(segs)-1 {
					i18n.Text("/").Style(style.FontSize(sz.MonoSize), style.TextColor(tk.Faint), style.NoShrink(true))
				}
			}
		})
	// The band's floor hairline is an in-block separator.
	ui.Box().Style(style.Height(sz.HairlineW), style.NoShrink(true), style.Width(style.Fill), style.Background(tk.Hairline))
}

// crumbSeg is one clickable breadcrumb segment.
func crumbSeg(ch Chrome, h *Host, focus, prefix, label string, current bool) {
	tk, sz := ch.Theme, ch.Metrics
	btn := ui.ButtonBase().Key("diagnostics-crumb "+prefix).
		Style(style.Padding(0, sz.XS), style.Radius(sz.RadiusS), style.NoShrink(true), chrome.HoverFace(tk)).
		Label(i18n.T("Map focus ") + prefix)
	btn.Children(func() {
		ink := tk.Muted
		if current {
			ink = tk.Ink
		}
		ui.Text(label).Style(style.FontSize(sz.MonoSize), style.TextColor(ink), style.NoShrink(true))
	})
	if prefix != focus {
		btn.OnClick(func() {
			h.State.FocusAt = time.Now()
			h.SetFocus(prefix)
			h.Invalidate()
		})
	}
}
