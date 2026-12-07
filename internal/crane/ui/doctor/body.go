package doctor

// body.go renders the doctor view's findings face: the fallback column,
// the check sections and their finding rows, plus the loading skeleton.

import (
	"strconv"
	"time"

	"github.com/antgroup/hugescm/internal/crane/chrome"
	"github.com/antgroup/hugescm/internal/crane/git"
	"github.com/antgroup/hugescm/internal/crane/i18n"
	"github.com/antgroup/hugescm/internal/crane/tokens"
	"github.com/egoist/mygo/ui"
)

// checkTitles maps check IDs to their section titles.
var checkTitles = map[git.DoctorCheckID]string{
	git.DoctorLargeBlobs: "Large files in history",
	git.DoctorBloat:      "Repository bloat",
	git.DoctorResidue:    "Operation leftovers",
	git.DoctorIgnoreDirs: "Untracked clusters",
	git.DoctorIdent:      "Commit identity",
	git.DoctorRemote:     "Remote health",
	git.DoctorLFS:        "LFS configuration",
}

// checkTitle resolves a check's section title (see checkTitles).
func checkTitle(id git.DoctorCheckID) string {
	if n, ok := checkTitles[id]; ok {
		return n
	}
	return string(id)
}

// dotColor returns a severity's dot ink; ok draws no dot.
func dotColor(s git.DoctorStatus, tk tokens.Theme) (ui.Color, bool) {
	switch s {
	case git.DoctorWarn:
		return tk.BadgeInk, true
	case git.DoctorInfo:
		return tk.Faint, true
	}
	return ui.Color{}, false
}

// Body renders the fallback findings face inside the list column.
func Body(c *ui.Context, ch Chrome, h *Host) {
	tk, sz := ch.Theme, ch.Metrics
	report := h.Report
	loaded, busy, failed := h.Loaded, h.Busy, h.Failed

	// Summary counts: warns are the handling debt, infos are hints.
	warnN, infoN := countChecks(report)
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
				i18n.Textf(c, "%d to fix · %d notices", warnN, infoN).
					FontSize(sz.BodySize).TextColor(voice).Shrink(0)
			}
			ui.Spacer(c).Grow(1)
			// The heartbeat ring takes the top row's right end, left of the rerun.
			ring(c, h, tk, sz)
			rerun(c, ch, h, busy || h.Acting)
		})
		findingsBody(c, ch, h, report, loaded, busy, failed)
	})
}

// rerun is the shared re-run button, disabled while any verb runs.
func rerun(c *ui.Context, ch Chrome, h *Host, busyAll bool) {
	tk, sz := ch.Theme, ch.Metrics
	btn := ui.ButtonBase(c.Key("doctor-rerun")).
		Radius(sz.RadiusS).Padding(sz.XS, sz.Gap).
		Label("Re-run the health checks").Disabled(busyAll)
	// The ghost text button uses the shared hover face.
	btn.Background(chrome.HoverFace(btn, btn.Hovered(), tk))
	btn.Children(func() {
		i18n.Text(c, "Re-run check").FontSize(sz.BodySize).TextColor(
			func() ui.Color {
				if busyAll {
					return tk.Faint
				}
				return tk.Muted
			}())
	})
	if btn.Clicked() {
		h.Rerun()
	}
}

// countChecks totals the report's warn and info checks.
func countChecks(rep git.DoctorReport) (warnN, infoN int) {
	for _, ch := range rep.Checks {
		switch ch.Status {
		case git.DoctorWarn:
			warnN++
		case git.DoctorInfo:
			infoN++
		}
	}
	return warnN, infoN
}

// findingsBody switches between skeleton, notes, clean and report.
func findingsBody(c *ui.Context, ch Chrome, h *Host, rep git.DoctorReport, loaded, busy, failed bool) {
	tk, sz := ch.Theme, ch.Metrics
	warnN, infoN := countChecks(rep)
	clean := loaded && warnN == 0 && infoN == 0
	switch {
	case busy || (!loaded && !failed):
		// The loading face: skeleton bars until the sweep lands.
		skeleton(c, ch)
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
			i18n.Text(c, "Repository is healthy; all checks pass").FontSize(sz.BodySize).
				TextColor(tk.Success)
		})
	default:
		// The report face: sections scroll.
		ui.Scroll(c).Grow(1).MinHeight(0).Children(func() {
			ui.Column(c).FillWidth().Padding(sz.Mid, sz.Pad).Gap(sz.Mid).
				Children(func() {
					for _, check := range rep.Checks {
						section(c, ch, h, check)
					}
				})
		})
	}
}

// skeleton is the busy face: shimmering bars.
func skeleton(c *ui.Context, ch Chrome) {
	tk, sz := ch.Theme, ch.Metrics
	ui.Column(c).Fill().Grow(1).Padding(sz.Mid, sz.Pad).Gap(sz.XS).Children(func() {
		for i := range 6 {
			w := float32(0.5 + 0.4*float32((i*37)%11)/10)
			bar := ui.Box(c).Height(sz.MonoLine).FillWidth().Shrink(0).
				MaxWidthPercent(w * 100).Radius(sz.RadiusS)
			v := shimmer(bar, i)
			bar.Background(tk.Hairline.Mix(tk.HairlineStrong, v))
		}
	})
}

// shimmer runs the travelling highlight as a looping keyframe.
func shimmer(bar ui.Element, phase int) float32 {
	return bar.Keyframes("doctor-shimmer", []ui.Keyframe{
		{At: 0, Value: 0},
		{At: shimmerPeriod / 2, Value: 1},
		{At: shimmerPeriod, Value: 0},
	}, ui.KeyframeOptions{
		Repeat: ui.RepeatForever,
		Delay:  time.Duration(phase) * shimmerStep,
	})
}

// section renders one check title and its findings.
func section(c *ui.Context, ch Chrome, h *Host, check git.DoctorCheck) {
	tk, sz := ch.Theme, ch.Metrics
	ui.Column(c).FillWidth().Gap(sz.XS).Children(func() {
		ui.Row(c).FillWidth().AlignItems(ui.Center).Gap(sz.XS).Children(func() {
			i18n.Text(c, checkTitle(check.ID)).FontSize(sz.BodySize).
				FontWeight(600).TextColor(tk.Ink).Shrink(0)
			// The rolled-up dot leads the section's verdict.
			if col, ok := dotColor(check.Status, tk); ok {
				ui.Box(c).Size(dotSize, dotSize).Radius(dotSize / 2).Background(col).Shrink(0)
			} else {
				i18n.Text(c, "Clean").FontSize(sz.BodySize).
					TextColor(tk.Faint).Shrink(0)
			}
		})
		for i, finding := range check.Findings {
			findingRow(c, ch, h, check.ID, i, finding)
		}
	})
}

// findingRow renders a finding's dot, title, verb, detail and advice.
func findingRow(c *ui.Context, ch Chrome, h *Host, id git.DoctorCheckID, idx int, f git.DoctorFinding) {
	tk, sz := ch.Theme, ch.Metrics
	// A 2px gap keeps the finding's voices one block.
	ui.Column(c).FillWidth().Gap(2).Children(func() {
		// The title row: severity dot, one-line fact and the verb.
		ui.Row(c).FillWidth().AlignItems(ui.Center).Gap(sz.XS).
			Padding(0, 0, 0, sz.Small).Children(func() {
			if col, ok := dotColor(f.Severity, tk); ok {
				ui.Box(c).Size(dotSize, dotSize).Radius(dotSize / 2).Background(col).Shrink(0)
			}
			ui.Text(c, f.Title).FontSize(sz.BodySize).TextColor(tk.Ink).
				Shrink(1).MaxLines(1).MinWidth(0)
			// Abort renders only when the backend honors it; no dead controls.
			if f.Action == nil || (f.Action.Kind == git.DoctorActionAbort && !h.CanAbort) {
				return
			}
			word := verbWord(f.Action.Kind)
			verb := ui.ButtonBase(c.Key("doctor-act "+string(id)+" "+string(f.Action.Kind)+" "+f.Action.Target+" "+strconv.Itoa(idx))).
				Radius(sz.RadiusS).Padding(sz.XS, sz.Gap).Shrink(0).
				Label(i18n.T("Doctor ") + word).Disabled(h.Acting)
			// The verb uses the shared hover face.
			verb.Background(chrome.HoverFace(verb, verb.Hovered(), tk))
			verb.Children(func() {
				ui.Text(c, word).FontSize(sz.BodySize).TextColor(
					func() ui.Color {
						if h.Acting {
							return tk.Faint
						}
						return tk.Muted
					}())
			})
			// The click stages the confirm; the dialog owns the run.
			if verb.Clicked() {
				h.AskAction(*f.Action)
			}
		})
		// Detail folds at two lines; advice stays free and wraps.
		if f.Detail != "" {
			ui.Text(c, f.Detail).FontSize(sz.MonoSize).TextColor(tk.Muted).
				MaxLines(2).
				Padding(0, 0, 0, sz.Small+dotSize+sz.XS)
		}
		if f.Advice != "" {
			ui.Text(c, f.Advice).FontSize(sz.MonoSize).TextColor(tk.Faint).
				Padding(0, 0, 0, sz.Small+dotSize+sz.XS)
		}
	})
}

// verbWord returns a verb's row label.
func verbWord(k git.DoctorActionKind) string {
	switch k {
	case git.DoctorActionGC:
		return "Clean up"
	case git.DoctorActionIgnore:
		return "Add to ignore"
	case git.DoctorActionAbort:
		return "Abort"
	case git.DoctorActionFetch:
		return "Fetch"
	}
	return string(k)
}
