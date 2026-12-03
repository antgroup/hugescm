package crane

// doctorview.go implements the Doctor view: the findings panel and the
// bubble map stage.

import (
	"fmt"
	"math"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/antgroup/hugescm/internal/crane/bubble"
	"github.com/antgroup/hugescm/modules/strengthen"

	"github.com/antgroup/hugescm/internal/crane/chrome"
	"github.com/egoist/mygo/ui"
)

// Doctor view geometry, motion constants and the bubble breadcrumb.
const (
	doctorRingSize      float32 = 64                       // ring diameter
	doctorRingWidth     float32 = 6                        // the ring band's thickness (track and arc share one band)
	doctorRingSweep             = 600 * time.Millisecond   // the arc's mount sweep
	doctorLandAnim              = 180 * time.Millisecond   // map and ring crossfade on first landing
	doctorShimmerPeriod         = 1200 * time.Millisecond  // the highlight wave's period
	doctorShimmerStep           = doctorShimmerPeriod / 12 // per-bar phase: 100ms steps walk the wave down the rows

	// The breadcrumb band height and the focus crossfade duration.
	doctorCrumbH    float32 = 26
	doctorFocusAnim         = 180 * time.Millisecond

	// The panel's file cap and the two tab indices.
	doctorPanelFileCap = 100

	// The size column fits the widest FormatSize word ("787.6 KiB")
	// without wrapping the unit onto a second line.
	doctorSizeCol float32 = 68

	// The severity dot's size and the shared Detail/Advice indent.
	doctorDotSize float32 = 6
)

// Panel tab indices; -1 is the unset sentinel.
const (
	doctorTabLargest = 0 // the largest-files tab
	doctorTabCheckup = 1 // the findings tab
)

// doctorCheckTitles maps check IDs to their section titles.
var doctorCheckTitles = map[doctorCheckID]string{
	doctorLargeBlobs: "Large files in history",
	doctorBloat:      "Repository bloat",
	doctorResidue:    "Operation leftovers",
	doctorIgnoreDirs: "Untracked clusters",
	doctorIdent:      "Commit identity",
	doctorRemote:     "Remote health",
	doctorLFS:        "LFS configuration",
}

// doctorCheckTitle resolves a check's section title (see doctorCheckTitles).
func doctorCheckTitle(id doctorCheckID) string {
	if n, ok := doctorCheckTitles[id]; ok {
		return n
	}
	return string(id)
}

// doctorDotColor returns a severity's dot ink; ok draws no dot.
func doctorDotColor(s doctorStatus, tk theme) (ui.Color, bool) {
	switch s {
	case doctorWarn:
		return tk.BadgeInk, true
	case doctorInfo:
		return tk.Faint, true
	}
	return ui.Color{}, false
}

// loadDoctor runs the read-only health sweep and stores the report.
func (t *workspaceTab) loadDoctor() {
	if t.closed.Load() {
		return
	}
	t.mu.Lock()
	b := t.backend
	if b == nil || t.doctorBusy {
		t.mu.Unlock()
		return
	}
	t.doctorBusy = true
	t.mu.Unlock()
	t.invalidate()

	ctx, cancel := t.netCtx()
	rep, err := b.Doctor(ctx)
	cancel()
	t.mu.Lock()
	t.doctorBusy = false
	if err == nil {
		t.doctorReport, t.doctorLoaded, t.doctorFailed = rep, true, false
	} else {
		t.doctorFailed = true
	}
	t.mu.Unlock()
	if err != nil {
		t.repoErr("doctor", err)
	}
	t.invalidate()
}

// doctorStart flips the view's lazy once-guard; true means run.
func (t *workspaceTab) doctorStart() bool {
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.doctorRun || t.backend == nil {
		return false
	}
	t.doctorRun = true
	return true
}

// doctorBody renders the fallback findings face inside the list column.
func (a *App) doctorBody(c *ui.Context, tk theme, sz metrics) {
	t := a.tab()
	if t.doctorStart() {
		go t.loadDoctor()
	}
	// Snapshot the loader's fields under mu; widgets read only the copies.
	t.mu.Lock()
	rep := t.doctorReport
	loaded, busy, failed := t.doctorLoaded, t.doctorBusy, t.doctorFailed
	acting := t.doctorActing
	b := t.backend
	t.mu.Unlock()
	// The verb environment: abort is offered only when the backend honors it.
	env := doctorVerbEnv{Acting: acting, CanAbort: b != nil && b.CanDoctorAbort()}

	// Summary counts: warns are the handling debt, infos are hints.
	warnN, infoN := doctorCountChecks(rep)
	clean := loaded && warnN == 0 && infoN == 0

	ui.Column(c).FillWidth().Grow(1).MinHeight(0).Children(func() {
		// The pinned top row: summary on the left, rerun on the right.
		ui.Row(c).Shrink(0).FillWidth().AlignItems(ui.Center).
			Padding(sz.XS, sz.Pad).Gap(sz.XS).Children(func() {
			if loaded && !clean {
				voice := tk.Muted
				if warnN > 0 {
					voice = tk.Ink
				}
				ui.Textf(c, "%d to fix · %d notices", warnN, infoN).
					FontSize(sz.BodySize).TextColor(voice).Shrink(0)
			}
			ui.Spacer(c).Grow(1)
			// The heartbeat ring takes the top row's right end, left of the rerun.
			a.doctorRing(c, t, rep.Summary, tk, sz)
			a.doctorRerun(c, t, busy || acting, tk, sz)
		})
		a.doctorFindingsBody(c, tk, sz, rep, loaded, busy, failed, env)
	})
}

// doctorRerun is the shared re-run button, disabled while any verb runs.
func (a *App) doctorRerun(c *ui.Context, t *workspaceTab, busyAll bool, tk theme, sz metrics) {
	btn := ui.ButtonBase(c.Key("doctor-rerun")).
		Radius(sz.RadiusS).Padding(sz.XS, sz.Gap).
		Label("Re-run the health checks").Disabled(busyAll)
	// The ghost text button uses the shared hover face.
	btn.Background(chrome.HoverFace(btn, btn.Hovered(), tk))
	btn.Children(func() {
		ui.Text(c, "Re-run check").FontSize(sz.BodySize).TextColor(
			func() ui.Color {
				if busyAll {
					return tk.Faint
				}
				return tk.Muted
			}())
	})
	if btn.Clicked() {
		go t.loadDoctor()
	}
}

// doctorCountChecks totals the report's warn and info checks.
func doctorCountChecks(rep doctorReport) (warnN, infoN int) {
	for _, ch := range rep.Checks {
		switch ch.Status {
		case doctorWarn:
			warnN++
		case doctorInfo:
			infoN++
		}
	}
	return warnN, infoN
}

// doctorFindingsBody switches between skeleton, notes, clean and report.
func (a *App) doctorFindingsBody(c *ui.Context, tk theme, sz metrics, rep doctorReport, loaded, busy, failed bool, env doctorVerbEnv) {
	warnN, infoN := doctorCountChecks(rep)
	clean := loaded && warnN == 0 && infoN == 0
	switch {
	case busy || (!loaded && !failed):
		// The loading face: skeleton bars until the sweep lands.
		a.doctorSkeleton(c, tk, sz)
	case failed && !loaded:
		// The first sweep failed; the banner carries the reason.
		chrome.FlatNote(c, "The checks failed", ui.Transparent, tk, sz)
	case failed:
		// A re-run failed over a landed report; the report keeps its face.
		chrome.FlatNote(c, "The re-run failed", ui.Transparent, tk, sz)
	case clean:
		// The clean state: the success voice, with sections folded away.
		ui.Column(c).Fill().Grow(1).MinHeight(0).Center().
			Background(ui.Transparent).Children(func() {
			ui.Text(c, "Repository is healthy; all checks pass").FontSize(sz.BodySize).
				TextColor(tk.Success)
		})
	default:
		// The report face: sections scroll.
		ui.Scroll(c).Grow(1).MinHeight(0).Children(func() {
			ui.Column(c).FillWidth().Padding(sz.Mid, sz.Pad).Gap(sz.Mid).
				Children(func() {
					for _, ch := range rep.Checks {
						a.doctorSection(c, ch, tk, sz, env)
					}
				})
		})
	}
}

// ---- the heartbeat ring, object map and shimmer lane ----

// doctorRing draws the heartbeat ring: a conic store share, a punched
// hole and the center's size copy.
func (a *App) doctorRing(c *ui.Context, t *workspaceTab, s *doctorSummary, tk theme, sz metrics) {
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
	if t.doctorRingRatio != ratio {
		t.doctorRingRun++
		t.doctorRingRatio = ratio
	}
	center, centerCol := "—", tk.Muted
	if total > 0 {
		center, centerCol = strengthen.FormatSize(store), tk.Ink
	}
	ring := ui.ButtonBase(c.Key("doctor-ring")).
		Size(doctorRingSize, doctorRingSize).Shrink(0).
		Label("Doctor storage").
		Transition(ui.ElementTransition{
			Enter:        &ui.Motion{Opacity: 0},
			Duration:     doctorLandAnim,
			ExitDuration: -1,
		})
	// The hover swaps the center copy to the exact byte count.
	ring.Children(func() {
		if ring.Hovered() && store > 0 {
			center, centerCol = strconv.FormatInt(store, 10)+" B", tk.Muted
		}
		ui.Column(c).FillWidth().FillHeight().Center().Children(func() {
			ui.Text(c, center).FontSize(sz.MonoSize).TextColor(centerCol).
				Shrink(1).MaxLines(1).MinWidth(0)
		})
	})
	// Sweep clockwise from 12 o'clock to the store's share.
	sweep := ring.Keyframes("doctor-ring-sweep", []ui.Keyframe{
		{At: 0, Value: 0},
		{At: doctorRingSweep, Value: ratio},
	}, ui.KeyframeOptions{Run: t.doctorRingRun})
	ring.Draw(func(p *ui.Painter, r ui.Rect) {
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
			X: r.X + doctorRingWidth, Y: r.Y + doctorRingWidth,
			W: r.W - 2*doctorRingWidth, H: r.H - 2*doctorRingWidth,
		}
		p.Fill(hole, tk.Surface, hole.H/2)
	})
}

// The bubble map stage: layout takeover, one-pass rendering and pointer
// interaction.

// doctorMiddle splits the band between the stage and the doctor panel.
func (a *App) doctorMiddle(c *ui.Context, tk theme, sz metrics, t *workspaceTab, winW float32) {
	t.mu.Lock()
	hasMap := t.doctorReport.Map != nil
	t.mu.Unlock()
	if !hasMap {
		a.listColumn(c, 0) // no pane width: the fallback fills the band
		return
	}
	avail := max(320, winW-sz.Rail-sz.HairlineW)
	if t.doctorStageW <= 0 {
		t.doctorStageW = avail - sz.List
	}
	t.doctorStageW = max(200, min(avail-sz.ListMin, t.doctorStageW))
	// The split gap owns the seam; the pane wrappers carry horizontal
	// breathing and the stage seats flush at the rail.
	ui.Split(c, &t.doctorStageW,
		func() { a.doctorPane(c, sz, func() { a.doctorStage(c, tk, sz) }, false) },
		func() { a.doctorPane(c, sz, func() { a.doctorPanel(c, tk, sz) }, true) },
	).SplitGap(sz.ChromeEdge).Grow(1).MinWidth(0)
}

// doctorPane wraps a split pane and pads its horizontal breathing.
func (a *App) doctorPane(c *ui.Context, sz metrics, body func(), rightSeam bool) {
	right := float32(0)
	if rightSeam {
		right = sz.WindowRim
	}
	// The rail is a card, so its right side keeps the gutter.
	ui.Column(c).Fill().MinWidth(0).MinHeight(0).
		Padding(0, right, 0, sz.ChromeEdge).
		Children(body)
}

// doctorPanel renders the compact header, figures and tabs of the doctor
// panel.
func (a *App) doctorPanel(c *ui.Context, tk theme, sz metrics) {
	t := a.tab()
	if t == nil {
		return
	}
	// Snapshot the loader's fields and focus under mu.
	t.mu.Lock()
	rep := t.doctorReport
	root := rep.Map
	loaded, busy, failed := t.doctorLoaded, t.doctorBusy, t.doctorFailed
	acting := t.doctorActing
	b := t.backend
	focus := t.doctorFocusPath
	tab := t.doctorPanelTab
	if tab != doctorTabLargest && tab != doctorTabCheckup {
		// Default the tab by the map face and persist the pick.
		if root == nil {
			tab = doctorTabCheckup
		} else {
			tab = doctorTabLargest
		}
		t.doctorPanelTab = tab
	}
	t.mu.Unlock()
	// The verb environment; see doctorBody.
	env := doctorVerbEnv{Acting: acting, CanAbort: b != nil && b.CanDoctorAbort()}

	// Figures: file count and largest at the focus, hot share at the root.
	var filesText, largestText, hotText = "0", "—", "0%"
	if root != nil {
		hotText = doctorHotShareText(doctorHotShare(root))
	}
	if node := doctorMapNodeAt(root, focus); node != nil {
		filesText = strconv.Itoa(doctorMapCountFiles(node))
		if largest := doctorMapLargestFile(node); largest != nil {
			largestText = strengthen.FormatSize(largest.Size)
		}
	}

	// The summary line's warn count takes full ink.
	warnN, infoN := doctorCountChecks(rep)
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
			if a.errMsg() != "" {
				a.errorBanner(c, tk, sz)
			}
			// The repo line with the rerun at its right end.
			ui.Row(c).Shrink(0).FillWidth().AlignItems(ui.Center).
				Padding(sz.Gap, sz.Pad, sz.XS, sz.Pad).Gap(sz.XS).Children(func() {
				ui.Text(c, doctorPanelRootName(root)).FontSize(sz.BodySize).
					FontWeight(600).TextColor(tk.Ink).Shrink(1).MaxLines(1).MinWidth(0)
				ui.Spacer(c).Grow(1)
				a.doctorRerun(c, t, busy || acting, tk, sz)
			})
			// The ring row with the summary counts beside it.
			ui.Row(c).Shrink(0).FillWidth().AlignItems(ui.Center).
				Padding(sz.XS, sz.Pad).Gap(sz.Gap).Children(func() {
				a.doctorRing(c, t, rep.Summary, tk, sz)
				if loaded && !clean {
					ui.Textf(c, "%d to fix · %d notices", warnN, infoN).
						FontSize(sz.BodySize).TextColor(voice).
						Shrink(1).MaxLines(1).MinWidth(0)
				}
			})
			// Three equal mono figures that hold their shape.
			ui.Row(c).Shrink(0).FillWidth().AlignItems(ui.Baseline).
				Padding(0, sz.Pad, sz.Gap, sz.Pad).Gap(sz.Gap).Children(func() {
				a.doctorFigure(c, filesText, "Files", tk, sz)
				a.doctorFigure(c, largestText, "Largest file", tk, sz)
				a.doctorFigure(c, hotText, "≥1MB share", tk, sz)
			})
			// The segmented tab row; the pick persists under mu.
			ui.Row(c).Shrink(0).FillWidth().
				Padding(0, sz.Pad, sz.Gap, sz.Pad).Children(func() {
				if seg := ui.Segmented(c, &tab, "Largest", "Checks").FillEqually().
					Height(sz.InputH).Label("Doctor panel tab"); seg.Changed() {
					t.mu.Lock()
					t.doctorPanelTab = tab
					t.mu.Unlock()
					a.invalidate()
				}
			})
			// The panel owns the busy skeleton; otherwise the tab's list.
			if busy {
				a.doctorSkeleton(c, tk, sz)
				return
			}
			if tab == doctorTabCheckup {
				a.doctorFindingsBody(c, tk, sz, rep, loaded, busy, failed, env)
				return
			}
			a.doctorLargestBody(c, t, root, focus, tk, sz)
		})
}

// doctorPanelRootName returns the root's name, or "repo".
func doctorPanelRootName(root *doctorMapNode) string {
	if root != nil && root.Name != "" {
		return root.Name
	}
	return "repo"
}

// doctorFigure renders one mono figure over its small label.
func (a *App) doctorFigure(c *ui.Context, value, label string, tk theme, sz metrics) {
	ui.Column(c).Grow(1).MinWidth(0).Gap(sz.XS).Children(func() {
		ui.Text(c, value).Font(diffFont).FontSize(sz.MonoSize).
			TextColor(tk.Ink).Shrink(1).MaxLines(1).MinWidth(0)
		// The label drops a tier under the value.
		ui.Text(c, label).Font(diffFont).FontSize(sz.CardCaps).
			TextColor(tk.Faint).Shrink(1).MaxLines(1).MinWidth(0)
	})
}

// doctorLargestBody lists the focus folder's files, largest first.
func (a *App) doctorLargestBody(c *ui.Context, t *workspaceTab, root *doctorMapNode, focus string, tk theme, sz metrics) {
	ui.Scroll(c).Grow(1).MinHeight(0).Children(func() {
		ui.Column(c).FillWidth().Padding(sz.Gap, sz.Pad).Gap(1).
			Children(func() {
				node := doctorMapNodeAt(root, focus)
				switch {
				case node == nil:
					ui.Text(c, "This directory is not on the map").FontSize(sz.MonoSize).
						TextColor(tk.Faint)
				case len(node.Files) == 0:
					ui.Text(c, "No direct files in this directory").FontSize(sz.MonoSize).
						TextColor(tk.Faint)
				default:
					for i, f := range node.Files {
						if i >= doctorPanelFileCap {
							break
						}
						a.doctorFileRow(c, t, root, f, tk, sz)
					}
					if len(node.Files) > doctorPanelFileCap {
						// The cap's honest footnote.
						ui.Textf(c, "Only the %d largest files are shown", doctorPanelFileCap).
							FontSize(sz.MonoSize).TextColor(tk.Faint).Shrink(1)
					}
				}
			})
	})
}

// doctorFileRow renders one largest-file row with its family chip, name
// and right-aligned size.
func (a *App) doctorFileRow(c *ui.Context, t *workspaceTab, root *doctorMapNode, f *doctorMapFile, tk theme, sz metrics) {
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
			if slot, ok := doctorFamilyIndex(root, f.Path); ok {
				ui.Box(c).Size(10, 10).Radius(3).
					Background(doctorFamilyColor(tk, slot)).Shrink(0)
			}
			ui.Text(c, f.Name).Font(diffFont).FontSize(sz.MonoSize).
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
			ui.Text(c, strengthen.FormatSize(f.Size)).Font(diffFont).
				FontSize(sz.MonoSize).TextColor(sizeInk).
				Width(doctorSizeCol).TextAlign(ui.End).
				MaxLines(1).Shrink(0)
		})
	})
	if row.Clicked() {
		// The row opens the file in the editor, same as the map's file cell.
		a.openCodeTab(t, f.Path)
		a.invalidate()
	}
}

// doctorStage renders the breadcrumb band over the bubble canvas.
func (a *App) doctorStage(c *ui.Context, tk theme, sz metrics) {
	t := a.tab()
	if t == nil {
		return
	}
	t.mu.Lock()
	root := t.doctorReport.Map
	focus := t.doctorFocusPath
	t.mu.Unlock()
	if root == nil {
		// Without a map the fallback face takes the stage.
		a.listColumn(c, 0) // no pane width: the fallback fills the band
		return
	}
	// The stage face is one card; the split wrapper carries horizontal
	// breathing and the canvas keeps its radius and sunken plate.
	chrome.BlockShell(c, tk, sz, "Doctor stage card").Fill().MinWidth(0).MinHeight(0).
		Margin(sz.SeamTop, 0, sz.WindowRim, 0).
		Children(func() {
			a.doctorCrumb(c, t, focus, tk, sz)
			a.doctorBubble(c, t, root, focus, tk, sz)
		})
}

// doctorCrumb renders clickable focus segments under a hairline; at the
// root it stays hidden.
func (a *App) doctorCrumb(c *ui.Context, t *workspaceTab, focus string, tk theme, sz metrics) {
	if focus == "" {
		return
	}
	t.mu.Lock()
	root := t.doctorReport.Map
	t.mu.Unlock()
	rootName := "repo"
	if root != nil && root.Name != "" {
		rootName = root.Name
	}
	ui.Row(c).Shrink(0).FillWidth().AlignItems(ui.Center).
		Height(doctorCrumbH).Padding(0, sz.Pad).Gap(sz.XS).
		Children(func() {
			a.crumbSeg(c, t, focus, "", rootName, focus == "", tk, sz)
			segs := strings.Split(focus, "/")
			for i, seg := range segs {
				if seg == "" {
					continue
				}
				prefix := strings.Join(segs[:i+1], "/")
				a.crumbSeg(c, t, focus, prefix, seg, prefix == focus, tk, sz)
				if i < len(segs)-1 {
					ui.Text(c, "/").FontSize(sz.MonoSize).TextColor(tk.Faint).Shrink(0)
				}
			}
		})
	// The band's floor hairline is an in-block separator.
	ui.Box(c).Height(sz.HairlineW).Shrink(0).FillWidth().Background(tk.Hairline)
}

// crumbSeg is one clickable breadcrumb segment.
func (a *App) crumbSeg(c *ui.Context, t *workspaceTab, focus, prefix, label string, current bool, tk theme, sz metrics) {
	btn := ui.ButtonBase(c.Key("doctor-crumb "+prefix)).
		Padding(0, sz.XS).Radius(sz.RadiusS).Shrink(0).
		Label("Doctor focus " + prefix)
	// The segment uses the shared hover face.
	btn.Background(chrome.HoverFace(btn, btn.Hovered(), tk))
	btn.Children(func() {
		ui.Text(c, label).FontSize(sz.MonoSize).TextColor(
			func() ui.Color {
				if current {
					return tk.Ink
				}
				return tk.Muted
			}()).Shrink(0)
	})
	if btn.Clicked() && prefix != focus {
		t.mu.Lock()
		t.doctorFocusPath = prefix
		t.doctorFocusAt = time.Now()
		t.mu.Unlock()
		a.invalidate()
	}
}

// doctorBubble paints the cached scene and runs hover and click verbs.
func (a *App) doctorBubble(c *ui.Context, t *workspaceTab, root *doctorMapNode, focus string, tk theme, sz metrics) {
	// The scene rides the last draw's cache; the first frame seeds it.
	scene, hot := doctorSceneHot(t, root, focus)
	// The crossfade runs on the paint's wall clock, not a Transition.
	fade := doctorFade(t)
	stage := ui.ButtonBase(c.Key("doctor-bubble")).
		Fill().Grow(1).MinWidth(0).MinHeight(0).
		Radius(sz.RadiusL).Background(tk.Sunken).Clip().
		Label("Doctor map")
	// Sample the pointer through the scene's hit chain each frame.
	hovered := -1
	if hot {
		if x, y, over := stage.PointerPosition(); over {
			if chain := scene.Hit(bubble.Point{X: float64(x), Y: float64(y)}); len(chain) > 0 {
				hovered = chain[len(chain)-1]
			}
		}
	}
	t.mu.Lock()
	if hovered >= 0 {
		t.doctorHoverPath = scene.Cells[hovered].Path
	} else {
		t.doctorHoverPath = ""
	}
	t.mu.Unlock()

	// A dir click zooms the focus; a file click opens the code tab.
	if stage.Clicked() {
		if hot {
			if x, y, over := stage.PointerPosition(); over {
				if chain := scene.Hit(bubble.Point{X: float64(x), Y: float64(y)}); len(chain) > 0 {
					idx := chain[len(chain)-1]
					cell := &scene.Cells[idx]
					if cell.Path != "" && !bubble.CellHidden(scene, idx) {
						if cell.Node != nil {
							t.mu.Lock()
							t.doctorFocusPath = cell.Path
							t.doctorFocusAt = time.Now()
							t.mu.Unlock()
						} else if cell.File != nil {
							a.openCodeTab(t, cell.Path)
						}
					}
				}
			}
		}
		a.invalidate()
	}

	stage.Draw(func(p *ui.Painter, r ui.Rect) {
		sc := doctorSceneFor(t, root, focus, r)
		if sc == nil {
			return
		}
		doctorScenePaint(t, p, r, sc, hovered, fade, tk, sz, c.Theme().Dark)
	})
}

// doctorFade returns the focus crossfade value.
func doctorFade(t *workspaceTab) float32 {
	t.mu.Lock()
	at := t.doctorFocusAt
	t.mu.Unlock()
	if at.IsZero() {
		return 1
	}
	v := float32(time.Since(at)) / float32(doctorFocusAnim)
	return min(v, 1)
}

// doctorFadeColor dims a paint voice toward transparent.
func doctorFadeColor(c ui.Color, fade float32) ui.Color {
	if fade >= 1 {
		return c
	}
	c.A = uint8(float32(c.A) * max(fade, 0))
	return c
}

// doctorSceneFor returns the cached scene for (map, focus, box).
func doctorSceneFor(t *workspaceTab, root *doctorMapNode, focus string, r ui.Rect) *bubble.Scene {
	t.mu.Lock()
	defer t.mu.Unlock()
	k := doctorSceneKey{root: root, focus: focus,
		w: float32(math.Round(float64(r.W))), h: float32(math.Round(float64(r.H)))}
	if s, ok := t.doctorSceneCache[k]; ok {
		return s
	}
	if t.doctorSceneCache == nil {
		t.doctorSceneCache = make(map[doctorSceneKey]*bubble.Scene)
	}
	scene := bubble.BuildScene(root, focus, bubble.Rect{W: float64(r.W), H: float64(r.H)})
	// Retire predecessors: old boxes and a dead root's scenes.
	for key := range t.doctorSceneCache {
		if key.root != root || (key.focus == focus && (key.w != k.w || key.h != k.h)) {
			delete(t.doctorSceneCache, key)
		}
	}
	t.doctorSceneCache[k] = scene
	return scene
}

// doctorSceneHot returns the cached scene for the build pass's pointer
// lane.
func doctorSceneHot(ta *workspaceTab, root *doctorMapNode, focus string) (*bubble.Scene, bool) {
	ta.mu.Lock()
	defer ta.mu.Unlock()
	for k, s := range ta.doctorSceneCache {
		if k.root == root && k.focus == focus {
			return s, true
		}
	}
	return nil, false
}

// doctorCellShape returns a cell's inset and softened paint path.
func doctorCellShape(cell *bubble.Cell, ox, oy float32) *ui.Path {
	return doctorCellPath(bubble.CellPolygon(cell), ox, oy)
}

func doctorScenePaint(t *workspaceTab, p *ui.Painter, r ui.Rect, scene *bubble.Scene, hovered int, fade float32, tk theme, sz metrics, dark bool) {
	th := doctorBubbleTheme(dark)
	fills := make([]ui.Color, len(scene.Cells))
	// The static layer is one baked bitmap.
	if bmp := doctorRasterFor(t, scene, r.W, r.H, p.Scale(), tk, sz.HairlineW, dark); bmp != nil {
		p.Image(bmp, r, ui.FillBox)
	}
	// The hovered leaf lifts and takes an accent ring.
	if hovered >= 0 && hovered < len(scene.Cells) {
		cell := &scene.Cells[hovered]
		if len(cell.Children) == 0 {
			hidden := bubble.CellHidden(scene, hovered)
			tone := cell.Tone
			if hidden {
				tone = bubble.MakeTone(bubble.RoleHidden, 0)
			}
			path := doctorCellShape(cell, r.X, r.Y)
			p.FillPath(path, doctorFadeColor(doctorCellFill(&th, cell, tone, true), fade))
			if hidden {
				p.StrokePath(path, sz.HairlineW, doctorFadeColor(tk.HairlineStrong, fade))
			} else {
				p.StrokePath(path, sz.HairlineW, doctorFadeColor(tk.AccentBorder, fade))
			}
		}
	}
	// The crossfade dims the whole map toward the stage's face.
	if fade < 1 {
		bg := tk.Sunken
		bg.A = uint8(float32(bg.A) * (1 - max(fade, 0)))
		p.Fill(r, bg, 0)
	}
	// Compute label fills here; labels themselves paint later.
	for idx := range scene.Cells {
		cell := &scene.Cells[idx]
		if len(cell.Raw) < 3 {
			continue
		}
		tone := cell.Tone
		if bubble.CellHidden(scene, idx) {
			tone = bubble.MakeTone(bubble.RoleHidden, 0)
		}
		if len(cell.Children) > 0 {
			fills[idx] = doctorCellWall(doctorFadeColor(doctorCellFill(&th, cell, tone, false), fade))
		} else {
			fills[idx] = doctorFadeColor(doctorCellFill(&th, cell, tone, idx == hovered), fade)
		}
	}
	// Labels paint largest first; a label that would collide is skipped.
	type labelAt struct {
		idx  int
		area float64
	}
	order := make([]labelAt, 0, len(scene.Cells))
	for idx := range scene.Cells {
		cell := &scene.Cells[idx]
		if cell.Label == nil {
			continue
		}
		order = append(order, labelAt{idx, bubble.Area(cell.Raw)})
	}
	sort.Slice(order, func(i, j int) bool { return order[i].area > order[j].area })
	var taken []ui.Rect
	for _, at := range order {
		cell := &scene.Cells[at.idx]
		// Measure in the hovered weight so the rect matches the paint.
		rect := doctorCellLabelRect(p, r, cell, at.idx == hovered, tk)
		if rect.W <= 0 {
			continue
		}
		if doctorRectsOverlap(rect, taken) {
			continue
		}
		taken = append(taken, rect)
		doctorCellLabel(p, r, at.idx, cell, fills[at.idx], at.idx == hovered, fade, tk)
	}
}

// doctorRectsOverlap reports a hit against any taken label rect.
func doctorRectsOverlap(rect ui.Rect, taken []ui.Rect) bool {
	for _, tr := range taken {
		if rect.X < tr.X+tr.W+2 && rect.X+rect.W+2 > tr.X &&
			rect.Y < tr.Y+tr.H+2 && rect.Y+rect.H+2 > tr.Y {
			return true
		}
	}
	return false
}

// doctorCellFill resolves a cell's fill, lifted only under the pointer.
func doctorCellFill(th *bubble.Theme, cell *bubble.Cell, tone bubble.Tone, hovered bool) ui.Color {
	col := th.Fill(tone)
	lift := 0.0
	if hovered {
		lift = 0.05
	}
	return oklchColor(bubble.OKColor{
		L: math.Min(col.L+lift, 0.96),
		C: col.C,
		H: col.H,
	})
}

// doctorCellWall darkens a fill one step toward the floor.
func doctorCellWall(fill ui.Color) ui.Color {
	ok := oklchFromColor(fill)
	return oklchColor(bubble.OKColor{L: math.Max(ok.L*0.925, 0.04), C: ok.C, H: ok.H})
}

// doctorCellPath builds a cell polygon's painter path.
func doctorCellPath(poly bubble.Polygon, ox, oy float32) *ui.Path {
	path := &ui.Path{}
	for i, pt := range poly {
		x, y := ox+float32(pt.X), oy+float32(pt.Y)
		if i == 0 {
			path.MoveTo(x, y)
		} else {
			path.LineTo(x, y)
		}
	}
	return path.Close()
}

// doctorLabelInk picks a label's ink from its fill's lightness.
func doctorLabelInk(fill ui.Color, tk theme) ui.Color {
	L := oklchFromColor(fill).L
	if L >= 0.55 {
		// pale fill: dark-anchor ink
		if tk.Dark {
			return tk.Sunken
		}
		return tk.Ink
	}
	// deep fill: light-anchor ink
	if tk.Dark {
		return tk.Ink
	}
	return tk.Sunken
}

// doctorCellLabel paints one cell's label block; doctorLabelGeometry
// measures it for both paint and collision.
type doctorLabelBlock struct {
	nameSpan ui.Span // trimmed, steady ink; draw adds nothing on top
	name     string
	nameW    float32
	nameH    float32
	sizeSpan ui.Span // valid when hasSize; unfaded ink (fading is paint-side)
	sizeW    float32
	hasSize  bool
	w, h     float32 // block bounds: the two lines' union box
}

func doctorLabelGeometry(p *ui.Painter, cell *bubble.Cell, fill ui.Color, tk theme, hovered bool) doctorLabelBlock {
	spSize := float32(cell.Label.FontSize)
	nameInk := doctorLabelInk(fill, tk)
	nameSpan := ui.Span{Text: cell.Label.Name, Size: spSize, Color: nameInk}
	if hovered {
		nameSpan.Weight = 600
	}
	name := doctorTrimText(p, cell.Label.Name, nameSpan, float64(cell.Label.MaxWidth))
	if name == "" {
		return doctorLabelBlock{}
	}
	nameSpan.Text = name
	nw, nh := p.MeasureText(0, nameSpan)
	block := doctorLabelBlock{nameSpan: nameSpan, name: name, nameW: nw, nameH: nh, w: nw, h: nh}
	if cell.Label.Size != "" {
		sizeSize := float32(math.Max(float64(spSize-2), 9))
		sizeInk := fill.Mix(nameInk, 0.6)
		sizeSpan := ui.Span{Text: cell.Label.Size, Size: sizeSize, Color: sizeInk}
		sw, _ := p.MeasureText(0, sizeSpan)
		block.sizeSpan, block.sizeW, block.hasSize = sizeSpan, sw, true
		if sw > block.w {
			block.w = sw
		}
		block.h = nh + 2 + sizeSize
	}
	return block
}

// doctorCellLabelRect returns the block's rect, anchored on the name.
func doctorCellLabelRect(p *ui.Painter, r ui.Rect, cell *bubble.Cell, hovered bool, tk theme) ui.Rect {
	b := doctorLabelGeometry(p, cell, tk.Muted, tk, hovered)
	if b.name == "" {
		return ui.Rect{}
	}
	cx, cy := r.X+float32(cell.Center.X), r.Y+float32(cell.Center.Y)
	return ui.Rect{X: cx - b.w/2, Y: cy - b.nameH/2, W: b.w, H: b.h}
}

func doctorCellLabel(p *ui.Painter, r ui.Rect, idx int, cell *bubble.Cell, fill ui.Color, hovered bool, fade float32, tk theme) {
	// The fill's fade carries the label; no second fade pass.
	b := doctorLabelGeometry(p, cell, fill, tk, hovered)
	if b.name == "" {
		return
	}
	nameInk := b.nameSpan.Color
	cx, cy := r.X+float32(cell.Center.X), r.Y+float32(cell.Center.Y)
	y := cy - b.nameH/2
	p.Text(cx-b.nameW/2, y, b.name, b.nameSpan.Size, nameInk)
	// The size line rides under the name, recessed but readable.
	if b.hasSize {
		p.Text(cx-b.sizeW/2, y+b.nameH+2, b.sizeSpan.Text, b.sizeSpan.Size, doctorFadeColor(b.sizeSpan.Color, fade))
	}
}

// doctorTrimText clips a label to maxW with an ellipsis.
func doctorTrimText(p *ui.Painter, s string, span ui.Span, maxW float64) string {
	if maxW <= 0 {
		return ""
	}
	w, _ := p.MeasureText(0, span)
	if w <= float32(maxW) {
		return s
	}
	runes := []rune(s)
	for i := len(runes) - 1; i > 0; i-- {
		span.Text = string(runes[:i]) + "…"
		w, _ = p.MeasureText(0, span)
		if w <= float32(maxW) {
			return span.Text
		}
	}
	return ""
}

// doctorSkeleton is the busy face: shimmering bars.
func (a *App) doctorSkeleton(c *ui.Context, tk theme, sz metrics) {
	ui.Column(c).Fill().Grow(1).Padding(sz.Mid, sz.Pad).Gap(sz.XS).Children(func() {
		for i := range 6 {
			w := float32(0.5 + 0.4*float32((i*37)%11)/10)
			bar := ui.Box(c).Height(sz.MonoLine).FillWidth().Shrink(0).
				MaxWidthPercent(w * 100).Radius(sz.RadiusS)
			v := doctorShimmer(bar, i)
			bar.Background(tk.Hairline.Mix(tk.HairlineStrong, v))
		}
	})
}

// doctorShimmer runs the travelling highlight as a looping keyframe.
func doctorShimmer(bar ui.Element, phase int) float32 {
	return bar.Keyframes("doctor-shimmer", []ui.Keyframe{
		{At: 0, Value: 0},
		{At: doctorShimmerPeriod / 2, Value: 1},
		{At: doctorShimmerPeriod, Value: 0},
	}, ui.KeyframeOptions{
		Repeat: ui.RepeatForever,
		Delay:  time.Duration(phase) * doctorShimmerStep,
	})
}

// doctorSection renders one check title and its findings.
func (a *App) doctorSection(c *ui.Context, ch doctorCheck, tk theme, sz metrics, env doctorVerbEnv) {
	ui.Column(c).FillWidth().Gap(sz.XS).Children(func() {
		ui.Row(c).FillWidth().AlignItems(ui.Center).Gap(sz.XS).Children(func() {
			ui.Text(c, doctorCheckTitle(ch.ID)).FontSize(sz.BodySize).
				FontWeight(600).TextColor(tk.Ink).Shrink(0)
			// The rolled-up dot leads the section's verdict.
			if col, ok := doctorDotColor(ch.Status, tk); ok {
				ui.Box(c).Size(doctorDotSize, doctorDotSize).Radius(doctorDotSize / 2).Background(col).Shrink(0)
			} else {
				ui.Text(c, "Clean").FontSize(sz.BodySize).
					TextColor(tk.Faint).Shrink(0)
			}
		})
		for i, f := range ch.Findings {
			a.doctorFinding(c, ch.ID, i, f, tk, sz, env)
		}
	})
}

// doctorFinding renders a finding's dot, title, verb, detail and advice.
func (a *App) doctorFinding(c *ui.Context, id doctorCheckID, idx int, f doctorFinding, tk theme, sz metrics, env doctorVerbEnv) {
	// A 2px gap keeps the finding's voices one block.
	ui.Column(c).FillWidth().Gap(2).Children(func() {
		// The title row: severity dot, one-line fact and the verb.
		ui.Row(c).FillWidth().AlignItems(ui.Center).Gap(sz.XS).
			Padding(0, 0, 0, sz.Small).Children(func() {
			if col, ok := doctorDotColor(f.Severity, tk); ok {
				ui.Box(c).Size(doctorDotSize, doctorDotSize).Radius(doctorDotSize / 2).Background(col).Shrink(0)
			}
			ui.Text(c, f.Title).FontSize(sz.BodySize).TextColor(tk.Ink).
				Shrink(1).MaxLines(1).MinWidth(0)
			// Abort renders only when the backend honors it; no dead controls.
			if f.Action == nil || (f.Action.Kind == doctorActionAbort && !env.CanAbort) {
				return
			}
			word := doctorVerbWord(f.Action.Kind)
			verb := ui.ButtonBase(c.Key("doctor-act "+string(id)+" "+string(f.Action.Kind)+" "+f.Action.Target+" "+strconv.Itoa(idx))).
				Radius(sz.RadiusS).Padding(sz.XS, sz.Gap).Shrink(0).
				Label("Doctor " + word).Disabled(env.Acting)
			// The verb uses the shared hover face.
			verb.Background(chrome.HoverFace(verb, verb.Hovered(), tk))
			verb.Children(func() {
				ui.Text(c, word).FontSize(sz.BodySize).TextColor(
					func() ui.Color {
						if env.Acting {
							return tk.Faint
						}
						return tk.Muted
					}())
			})
			// The click stages the confirm; the dialog owns the run.
			if verb.Clicked() {
				a.askDoctorConfirm(*f.Action)
			}
		})
		// Detail folds at two lines; advice stays free and wraps.
		if f.Detail != "" {
			ui.Text(c, f.Detail).FontSize(sz.MonoSize).TextColor(tk.Muted).
				MaxLines(2).
				Padding(0, 0, 0, sz.Small+doctorDotSize+sz.XS)
		}
		if f.Advice != "" {
			ui.Text(c, f.Advice).FontSize(sz.MonoSize).TextColor(tk.Faint).
				Padding(0, 0, 0, sz.Small+doctorDotSize+sz.XS)
		}
	})
}

// doctorVerbWord returns a verb's row label.
func doctorVerbWord(k doctorActionKind) string {
	switch k {
	case doctorActionGC:
		return "Clean up"
	case doctorActionIgnore:
		return "Add to ignore"
	case doctorActionAbort:
		return "Abort"
	case doctorActionFetch:
		return "Fetch"
	}
	return string(k)
}

// doctorToastWord returns a verb's success toast.
func doctorToastWord(k doctorActionKind) string {
	switch k {
	case doctorActionGC:
		return "Garbage collection finished"
	case doctorActionIgnore:
		return "Added to .gitignore"
	case doctorActionFetch:
		return "Remote fetched"
	case doctorActionAbort:
		return "Leftover state aborted"
	}
	return string(k)
}

// doctorConfirmCopy returns a verb's confirm title, message and button.
func doctorConfirmCopy(k doctorActionKind, target string) (title, msg, verb string) {
	switch k {
	case doctorActionGC:
		return "Garbage collection", "Run garbage collection? It packs loose objects and drops unreferenced ones; this can take seconds to minutes.", "Clean up"
	case doctorActionIgnore:
		// The pinned ask writes the target with its trailing slash.
		return "Ignore directory", fmt.Sprintf("Add `%v/` to the root .gitignore? Untracked files under it will leave the changes list.", target), "Ignore"
	case doctorActionFetch:
		return "Fetch", "Fetch from the remote once? This updates the remote-tracking refs.", "Fetch"
	case doctorActionAbort:
		return "Abort leftover", "Abort the rebase/merge in progress? Its progress is discarded and the worktree returns to the aborted state.", "Abort"
	}
	return "Action", "Run this action?", "Run"
}

// askDoctorConfirm stages a verb's confirm; a new ask replaces the open
// one.
func (a *App) askDoctorConfirm(act doctorAction) {
	a.mu.Lock()
	a.confirmDoctor, a.confirmDoctorKind, a.confirmDoctorTgt = true, act.Kind, act.Target
	a.mu.Unlock()
	a.invalidate()
}

// runDoctorAction runs one verb, toasts on success and re-runs the sweep.
func (t *workspaceTab) runDoctorAction(kind doctorActionKind, target string) {
	if t.closed.Load() {
		return
	}
	t.mu.Lock()
	b := t.backend
	if b == nil || t.doctorActing || t.doctorBusy {
		t.mu.Unlock()
		return
	}
	t.doctorActing = true
	t.mu.Unlock()
	t.invalidate()

	ctx, cancel := t.netCtx()
	var err error
	switch kind {
	case doctorActionGC:
		err = b.DoctorGC(ctx)
	case doctorActionIgnore:
		err = b.DoctorIgnore(ctx, []string{target})
	case doctorActionFetch:
		err = b.DoctorFetch(ctx)
	case doctorActionAbort:
		err = b.DoctorAbort(ctx)
	}
	cancel()
	t.mu.Lock()
	t.doctorActing = false
	t.mu.Unlock()
	if err != nil {
		t.repoErr("doctor action", err)
	} else {
		t.app.toast("success", doctorToastWord(kind))
		// A success re-runs the sweep so the report refreshes itself.
		t.loadDoctor()
	}
	t.invalidate()
}

// Pure helpers for the panel's map-tree figures.

// doctorFamilyIndex mirrors the scene's family slot for a path's root
// ancestor.
func doctorFamilyIndex(root *doctorMapNode, path string) (int, bool) {
	if root == nil || path == "" {
		return 0, false
	}
	// The top-level ancestor is the first path segment.
	seg := path
	if before, _, ok := strings.Cut(path, "/"); ok {
		seg = before
	}
	var dir *doctorMapNode
	var file *doctorMapFile
	for _, ch := range root.Children {
		if ch.Name == seg {
			dir = ch
			break
		}
	}
	if dir == nil && !strings.Contains(path, "/") {
		for _, f := range root.Files {
			if f.Name == seg || f.Path == seg {
				file = f
				break
			}
		}
	}
	if dir == nil && file == nil {
		return 0, false
	}
	// Replay the scene's root pass; ignored and folded entries take no slot.
	var standIn int
	kept := bubble.Condensed(bubble.EntriesOf(root), 0.004, 22, &standIn)
	slot := 0
	for _, item := range kept {
		if item.Ignored || item.Small {
			continue
		}
		if (dir != nil && item.Node == dir) || (file != nil && item.File == file) {
			return slot, true
		}
		slot++
	}
	// A folded ancestor has no slot.
	return 0, false
}

// doctorFamilyColor maps a slot onto the theme's family colors.
func doctorFamilyColor(tk theme, slot int) ui.Color {
	switch slot % 5 {
	case 0:
		return tk.FamilyA
	case 1:
		return tk.FamilyB
	case 2:
		return tk.FamilyC
	case 3:
		return tk.FamilyD
	default:
		return tk.FamilyE
	}
}

// doctorMapNodeAt walks the map to the focus folder, or nil.
func doctorMapNodeAt(root *doctorMapNode, focus string) *doctorMapNode {
	if root == nil {
		return nil
	}
	node := root
	if focus == "" {
		return node
	}
	for seg := range strings.SplitSeq(focus, "/") {
		var next *doctorMapNode
		for _, ch := range node.Children {
			if ch.Name == seg {
				next = ch
				break
			}
		}
		if next == nil {
			return nil
		}
		node = next
	}
	return node
}

// doctorMapCountFiles counts the folder's real files recursively.
func doctorMapCountFiles(n *doctorMapNode) int {
	if n == nil {
		return 0
	}
	count := 0
	for _, f := range n.Files {
		if f.Name != doctorMapFoldName {
			count++
		}
	}
	for _, ch := range n.Children {
		count += doctorMapCountFiles(ch)
	}
	return count
}

// doctorMapLargestFile returns the subtree's biggest real file.
func doctorMapLargestFile(n *doctorMapNode) *doctorMapFile {
	if n == nil {
		return nil
	}
	var best *doctorMapFile
	for _, f := range n.Files {
		if f.Name != doctorMapFoldName {
			if best == nil || f.Size > best.Size {
				best = f
			}
		}
	}
	for _, ch := range n.Children {
		if sub := doctorMapLargestFile(ch); sub != nil && (best == nil || sub.Size > best.Size) {
			best = sub
		}
	}
	return best
}

// doctorHotShare returns the share of bytes at or above the hot floor.
func doctorHotShare(root *doctorMapNode) float32 {
	if root == nil || root.Bytes <= 0 {
		return 0
	}
	var hot int64
	var down func(n *doctorMapNode)
	down = func(n *doctorMapNode) {
		for _, f := range n.Files {
			if f.Name != doctorMapFoldName && f.Size >= doctorMapLimitBytes {
				hot += f.Size
			}
		}
		for _, ch := range n.Children {
			down(ch)
		}
	}
	down(root)
	return float32(hot) / float32(root.Bytes)
}

// doctorHotShareText formats the share; zero stays a bare zero.
func doctorHotShareText(share float32) string {
	if share <= 0 {
		return "0%"
	}
	return fmt.Sprintf("%.1f%%", float64(share)*100)
}
