package doctor

// stage.go renders the doctor map's stage: the split card, panel,
// breadcrumb, file rows and the ring header.

import (
	"strconv"
	"strings"
	"time"

	"github.com/antgroup/hugescm/modules/strengthen"

	"github.com/antgroup/hugescm/internal/crane/chrome"
	"github.com/antgroup/hugescm/internal/crane/git"
	"github.com/antgroup/hugescm/internal/crane/i18n"
	"github.com/antgroup/hugescm/internal/crane/tokens"
	"github.com/egoist/mygo/ui"
)

// ---- the heartbeat ring, object map and shimmer lane ----

// ring draws the heartbeat ring: a conic store share, a punched hole
// and the center's size copy.
func ring(c *ui.Context, h *Host, tk tokens.Theme, sz tokens.Metrics) {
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
	// A changed ratio replays the sweep; an unchanged one rests.
	if st.RingRatio != ratio {
		st.RingRun++
		st.RingRatio = ratio
	}
	center, centerCol := "—", tk.Muted
	if total > 0 {
		center, centerCol = strengthen.FormatSize(store), tk.Ink
	}
	el := ui.ButtonBase(c.Key("doctor-ring")).
		Size(ringSize, ringSize).Shrink(0).
		Label("Doctor storage").
		Transition(ui.ElementTransition{
			Enter:        &ui.Motion{Opacity: 0},
			Duration:     landAnim,
			ExitDuration: -1,
		})
	// The hover swaps the center copy to the exact byte count.
	el.Children(func() {
		if el.Hovered() && store > 0 {
			center, centerCol = strconv.FormatInt(store, 10)+" B", tk.Muted
		}
		ui.Column(c).FillWidth().FillHeight().Center().Children(func() {
			ui.Text(c, center).FontSize(sz.MonoSize).TextColor(centerCol).
				Shrink(1).MaxLines(1).MinWidth(0)
		})
	})
	// Sweep clockwise from 12 o'clock to the store's share.
	sweep := el.Keyframes("doctor-ring-sweep", []ui.Keyframe{
		{At: 0, Value: 0},
		{At: ringSweep, Value: ratio},
	}, ui.KeyframeOptions{Run: st.RingRun})
	el.Draw(func(p *ui.Painter, r ui.Rect) {
		// The track is the full disc under the arc.
		p.Fill(r, tk.Sunken2, r.H/2)
		if sweep > 0.0005 {
			p.FillConicGradient(r, ui.ConicGradient{
				// Conic angle 0 starts at 12 o'clock.
				Angle: 0,
				Stops: []ui.GradientStop{
					{Color: tk.AccentText, At: 0},
					{Color: tk.AccentText, At: sweep},
					{Color: ui.Transparent, At: sweep},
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

// WorkbenchMiddle splits the band between the stage and the doctor
// panel. The workbench falls back to the findings column while a report
// has no map; the doctor-only form always keeps the split (see
// SurfaceMiddle).
func WorkbenchMiddle(c *ui.Context, ch Chrome, h *Host, winW float32, fallback func()) {
	if h.Report.Map == nil {
		fallback() // no pane width: the fallback fills the band
		return
	}
	split(c, ch, h, winW, func() { stage(c, ch, h, fallback) })
}

// SurfaceMiddle is the doctor-only form's split: the stage stays, even
// before (or without) a map, so the form has one layout.
func SurfaceMiddle(c *ui.Context, ch Chrome, h *Host, winW float32) {
	split(c, ch, h, winW, func() { stageSurface(c, ch, h) })
}

// CollapsedStage is the workbench's collapsed-sidebar stage: the stage
// keeps the split's right seam without a panel beside it.
func CollapsedStage(c *ui.Context, ch Chrome, h *Host, fallback func()) {
	pane(c, ch, func() { stage(c, ch, h, fallback) }, true)
}

// split lays the stage and the panel side by side.
func split(c *ui.Context, ch Chrome, h *Host, winW float32, stageBody func()) {
	sz := ch.Metrics
	st := h.State
	avail := max(320, winW-sz.Rail-sz.HairlineW)
	if st.W <= 0 {
		st.W = avail - sz.List
	}
	st.W = max(200, min(avail-sz.ListMin, st.W))
	// The split gap owns the seam; the pane wrappers carry horizontal
	// breathing and the stage seats flush at the rail.
	ui.Split(c, &st.W,
		func() { pane(c, ch, stageBody, false) },
		func() { pane(c, ch, func() { panel(c, ch, h) }, true) },
	).SplitGap(sz.ChromeEdge).Grow(1).MinWidth(0)
}

// pane wraps a split pane and pads its horizontal breathing.
func pane(c *ui.Context, ch Chrome, body func(), rightSeam bool) {
	sz := ch.Metrics
	right := float32(0)
	if rightSeam {
		right = sz.WindowRim
	}
	// The rail is a card, so its right side keeps the gutter.
	ui.Column(c).Fill().MinWidth(0).MinHeight(0).
		Padding(0, right, 0, sz.ChromeEdge).
		Children(body)
}

// panel renders the compact header, figures and tabs of the doctor
// panel.
func panel(c *ui.Context, ch Chrome, h *Host) {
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
	chrome.BlockShell(c, tk, sz, "Doctor panel card").Fill().MinWidth(0).
		Margin(sz.SeamTop, 0, sz.WindowRim, 0).
		Children(func() {
			// The failure banner lane.
			if h.Banner != nil {
				h.Banner(c)
			}
			// The repo line with the rerun at its right end.
			ui.Row(c).Shrink(0).FillWidth().AlignItems(ui.Center).
				Padding(sz.Gap, sz.Pad, sz.XS, sz.Pad).Gap(sz.XS).Children(func() {
				ui.Text(c, panelRootName(root)).FontSize(sz.BodySize).
					FontWeight(600).TextColor(tk.Ink).Shrink(1).MaxLines(1).MinWidth(0)
				ui.Spacer(c).Grow(1)
				rerun(c, ch, h, busy || acting)
			})
			// The ring row with the summary counts beside it.
			ui.Row(c).Shrink(0).FillWidth().AlignItems(ui.Center).
				Padding(sz.XS, sz.Pad).Gap(sz.Gap).Children(func() {
				ring(c, h, tk, sz)
				if loaded && !clean {
					i18n.Textf(c, "%d to fix · %d notices", warnN, infoN).
						FontSize(sz.BodySize).TextColor(voice).
						Shrink(1).MaxLines(1).MinWidth(0)
				}
			})
			// Three equal mono figures that hold their shape.
			ui.Row(c).Shrink(0).FillWidth().AlignItems(ui.Baseline).
				Padding(0, sz.Pad, sz.Gap, sz.Pad).Gap(sz.Gap).Children(func() {
				figure(c, ch, filesText, "Files", tk)
				figure(c, ch, largestText, "Largest file", tk)
				figure(c, ch, hotText, "≥1MB share", tk)
			})
			// The segmented tab row; the pick persists on the state.
			ui.Row(c).Shrink(0).FillWidth().
				Padding(0, sz.Pad, sz.Gap, sz.Pad).Children(func() {
				if seg := ui.Segmented(c, &tab, "Largest", "Checks").FillEqually().
					Height(sz.InputH).Label(i18n.T("Doctor panel tab")); seg.Changed() {
					st.PanelTab = tab
					h.Invalidate()
				}
			})
			// The panel owns the busy skeleton; otherwise the tab's list.
			if busy {
				skeleton(c, ch)
				return
			}
			if tab == TabCheckup {
				findingsBody(c, ch, h, report, loaded, busy, failed)
				return
			}
			largestBody(c, ch, h, root, focus)
		})
}

// panelRootName returns the root's name, or "repo".
func panelRootName(root *git.DoctorMapNode) string {
	if root != nil && root.Name != "" {
		return root.Name
	}
	return "repo"
}

// figure renders one mono figure over its small label.
func figure(c *ui.Context, ch Chrome, value, label string, tk tokens.Theme) {
	sz := ch.Metrics
	ui.Column(c).Grow(1).MinWidth(0).Gap(sz.XS).Children(func() {
		ui.Text(c, value).Font(ch.MonoFont).FontSize(sz.MonoSize).
			TextColor(tk.Ink).Shrink(1).MaxLines(1).MinWidth(0)
		// The label drops a tier under the value.
		i18n.Text(c, label).Font(ch.MonoFont).FontSize(sz.CardCaps).
			TextColor(tk.Faint).Shrink(1).MaxLines(1).MinWidth(0)
	})
}

// largestBody lists the focus folder's files, largest first.
func largestBody(c *ui.Context, ch Chrome, h *Host, root *git.DoctorMapNode, focus string) {
	sz := ch.Metrics
	ui.Scroll(c).Grow(1).MinHeight(0).Children(func() {
		ui.Column(c).FillWidth().Padding(sz.Gap, sz.Pad).Gap(1).
			Children(func() {
				node := mapNodeAt(root, focus)
				switch {
				case node == nil:
					i18n.Text(c, "This directory is not on the map").FontSize(sz.MonoSize).
						TextColor(ch.Theme.Faint)
				case len(node.Files) == 0:
					i18n.Text(c, "No direct files in this directory").FontSize(sz.MonoSize).
						TextColor(ch.Theme.Faint)
				default:
					for i, f := range node.Files {
						if i >= panelFileCap {
							break
						}
						fileRow(c, ch, h, root, f)
					}
					if len(node.Files) > panelFileCap {
						// The cap's honest footnote.
						i18n.Textf(c, "Only the %d largest files are shown", panelFileCap).
							FontSize(sz.MonoSize).TextColor(ch.Theme.Faint).Shrink(1)
					}
				}
			})
	})
}

// fileRow renders one largest-file row with its family chip, name and
// right-aligned size.
func fileRow(c *ui.Context, ch Chrome, h *Host, root *git.DoctorMapNode, f *git.DoctorMapFile) {
	tk, sz := ch.Theme, ch.Metrics
	row := ui.ButtonBase(c.Key("doctor-file " + f.Path)).FillWidth().Shrink(0).
		Height(sz.RowH).Radius(sz.RadiusS)
	row.Background(func() ui.Color {
		return chrome.HoverFace(row, row.Hovered(), tk)
	}())
	row.Children(func() {
		hovered := row.Hovered()
		ui.Row(c).FillWidth().Padding(sz.Gap/2, 0).AlignItems(ui.Center).
			Gap(sz.Gap).Children(func() {
			// The family chip repeats the map's slot color; no slot means no chip.
			if slot, ok := familyIndex(root, f.Path); ok {
				ui.Box(c).Size(10, 10).Radius(3).
					Background(familyColor(tk, slot)).Shrink(0)
			}
			ui.Text(c, f.Name).Font(ch.MonoFont).FontSize(sz.MonoSize).
				TextColor(tk.Ink).Shrink(1).MaxLines(1).MinWidth(0).
				Ellipsis("…")
			ui.Spacer(c).Grow(1)
			if f.Ignored {
				ui.Box(c).Size(6, 6).Radius(3).Background(tk.Faint).Shrink(0)
			}
			sizeInk := tk.Muted
			if hovered {
				sizeInk = tk.Ink
			}
			ui.Text(c, strengthen.FormatSize(f.Size)).Font(ch.MonoFont).
				FontSize(sz.MonoSize).TextColor(sizeInk).
				Width(sizeCol).TextAlign(ui.End).
				MaxLines(1).Shrink(0)
		})
	})
	if row.Clicked() {
		// The row opens the file in the editor, same as the map's file cell.
		h.OpenFile(f.Path)
		h.Invalidate()
	}
}

// stage renders the breadcrumb band over the bubble canvas.
func stage(c *ui.Context, ch Chrome, h *Host, fallback func()) {
	root := h.Report.Map
	if root == nil {
		// Without a map the fallback face takes the stage.
		fallback()
		return
	}
	stageCard(c, ch, h, root, h.Focus)
}

// stageSurface is the doctor-only form's stage: the map when it has
// landed, else a standing placeholder. It never falls back to the
// findings column — that face lives in the panel's Checks tab.
func stageSurface(c *ui.Context, ch Chrome, h *Host) {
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
		chrome.BlockShell(c, tk, sz, "Doctor stage card").Fill().MinWidth(0).MinHeight(0).
			Margin(sz.SeamTop, 0, sz.WindowRim, 0).
			Children(func() { chrome.FlatNote(c, note, ui.Transparent, tk, sz) })
		return
	}
	stageCard(c, ch, h, root, h.Focus)
}

// stageCard is the stage's shared card: breadcrumb over the canvas.
func stageCard(c *ui.Context, ch Chrome, h *Host, root *git.DoctorMapNode, focus string) {
	tk, sz := ch.Theme, ch.Metrics
	// The stage face is one card; the split wrapper carries horizontal
	// breathing and the canvas keeps its radius and sunken plate.
	chrome.BlockShell(c, tk, sz, "Doctor stage card").Fill().MinWidth(0).MinHeight(0).
		Margin(sz.SeamTop, 0, sz.WindowRim, 0).
		Children(func() {
			crumb(c, ch, h, root, focus)
			bubbleMap(c, ch, h, root, focus)
		})
}

// crumb renders clickable focus segments under a hairline; at the root
// it stays hidden.
func crumb(c *ui.Context, ch Chrome, h *Host, root *git.DoctorMapNode, focus string) {
	if focus == "" {
		return
	}
	tk, sz := ch.Theme, ch.Metrics
	rootName := "repo"
	if root != nil && root.Name != "" {
		rootName = root.Name
	}
	ui.Row(c).Shrink(0).FillWidth().AlignItems(ui.Center).
		Height(crumbH).Padding(0, sz.Pad).Gap(sz.XS).
		Children(func() {
			crumbSeg(c, ch, h, focus, "", rootName, focus == "")
			segs := strings.Split(focus, "/")
			for i, seg := range segs {
				if seg == "" {
					continue
				}
				prefix := strings.Join(segs[:i+1], "/")
				crumbSeg(c, ch, h, focus, prefix, seg, prefix == focus)
				if i < len(segs)-1 {
					i18n.Text(c, "/").FontSize(sz.MonoSize).TextColor(tk.Faint).Shrink(0)
				}
			}
		})
	// The band's floor hairline is an in-block separator.
	ui.Box(c).Height(sz.HairlineW).Shrink(0).FillWidth().Background(tk.Hairline)
}

// crumbSeg is one clickable breadcrumb segment.
func crumbSeg(c *ui.Context, ch Chrome, h *Host, focus, prefix, label string, current bool) {
	tk, sz := ch.Theme, ch.Metrics
	btn := ui.ButtonBase(c.Key("doctor-crumb "+prefix)).
		Padding(0, sz.XS).Radius(sz.RadiusS).Shrink(0).
		Label(i18n.T("Doctor focus ") + prefix)
	// The segment uses the shared hover face.
	btn.Background(chrome.HoverFace(btn, btn.Hovered(), tk))
	btn.Children(func() {
		i18n.Text(c, label).FontSize(sz.MonoSize).TextColor(
			func() ui.Color {
				if current {
					return tk.Ink
				}
				return tk.Muted
			}()).Shrink(0)
	})
	if btn.Clicked() && prefix != focus {
		h.State.FocusAt = time.Now()
		h.SetFocus(prefix)
		h.Invalidate()
	}
}
