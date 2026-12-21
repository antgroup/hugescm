package diagnostics

// body.go renders the diagnostics view's findings face: the fallback column,
// the check sections and their finding rows, plus the loading skeleton.

import (
	"strconv"
	"time"

	"github.com/antgroup/hugescm/internal/serow/chrome"
	"github.com/antgroup/hugescm/internal/serow/git"
	"github.com/antgroup/hugescm/internal/serow/i18n"
	"github.com/antgroup/hugescm/internal/serow/tokens"
	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// checkTitles maps check IDs to their section titles.
var checkTitles = map[git.DiagnosticCheckID]string{
	git.DiagnosticLargeBlobs: "Large files in history",
	git.DiagnosticBloat:      "Repository bloat",
	git.DiagnosticResidue:    "Operation leftovers",
	git.DiagnosticIgnoreDirs: "Untracked clusters",
	git.DiagnosticIdent:      "Commit identity",
	git.DiagnosticRemote:     "Remote health",
	git.DiagnosticLFS:        "LFS configuration",
}

// checkTitle resolves a check's section title (see checkTitles).
func checkTitle(id git.DiagnosticCheckID) string {
	if n, ok := checkTitles[id]; ok {
		return n
	}
	return string(id)
}

// dotColor returns a severity's dot ink; ok draws no dot.
func dotColor(s git.DiagnosticStatus, tk tokens.Theme) (style.Color, bool) {
	switch s {
	case git.DiagnosticWarn:
		return tk.BadgeInk, true
	case git.DiagnosticInfo:
		return tk.Faint, true
	}
	return style.Color{}, false
}

// Body renders the fallback findings face inside the list column.
func Body(ch Chrome, h *Host) {
	tk, sz := ch.Theme, ch.Metrics
	report := h.Report
	loaded, busy, failed := h.Loaded, h.Busy, h.Failed

	// Summary counts: warns are the handling debt, infos are hints.
	warnN, infoN := countChecks(report)
	clean := loaded && warnN == 0 && infoN == 0

	ui.Column().Style(style.Width(style.Fill), style.Grow(1), style.MinHeight(0)).Children(func() {
		// The pinned top row: summary on the left, rerun on the right.
		ui.Row().Style(style.NoShrink(true), style.Width(style.Fill), style.Align(style.Center), style.Padding(sz.XS, sz.Pad), style.Gap(sz.XS)).Children(func() {
			if loaded && !clean {
				voice := tk.Muted
				if warnN > 0 {
					voice = tk.Ink
				}
				i18n.Textf("%d to fix · %d notices", warnN, infoN).Style(
					style.FontSize(sz.BodySize), style.TextColor(voice), style.NoShrink(true))
			}
			ui.Spacer().Style(style.Grow(1))
			// The heartbeat ring takes the top row's right end, left of the rerun.
			ring(h, tk, sz)
			rerun(ch, h, busy || h.Acting)
		})
		findingsBody(ch, h, report, loaded, busy, failed)
	})
}

// rerun is the shared re-run button, disabled while any verb runs.
func rerun(ch Chrome, h *Host, busyAll bool) {
	tk, sz := ch.Theme, ch.Metrics
	btn := ui.ButtonBase().Key("diagnostics-rerun").
		Style(style.Radius(sz.RadiusS), style.Padding(sz.XS, sz.Gap), chrome.HoverFace(tk)).
		Label("Re-run the health checks").Disabled(busyAll)
	btn.Children(func() {
		voice := tk.Muted
		if busyAll {
			voice = tk.Faint
		}
		i18n.Text("Re-run check").Style(style.FontSize(sz.BodySize), style.TextColor(voice))
	})
	btn.OnClick(func() {
		h.Rerun()
	})
}

// countChecks totals the report's warn and info checks.
func countChecks(rep git.DiagnosticReport) (warnN, infoN int) {
	for _, ch := range rep.Checks {
		switch ch.Status {
		case git.DiagnosticWarn:
			warnN++
		case git.DiagnosticInfo:
			infoN++
		}
	}
	return warnN, infoN
}

// findingsBody switches between skeleton, notes, clean and report.
func findingsBody(ch Chrome, h *Host, rep git.DiagnosticReport, loaded, busy, failed bool) {
	tk, sz := ch.Theme, ch.Metrics
	warnN, infoN := countChecks(rep)
	clean := loaded && warnN == 0 && infoN == 0
	switch {
	case busy || (!loaded && !failed):
		// The loading face: skeleton bars until the sweep lands.
		skeleton(ch)
	case failed && !loaded:
		// The first sweep failed; the banner carries the reason.
		chrome.FlatNote(tk, sz, "The checks failed", style.Transparent)
	case failed:
		// A re-run failed over a landed report; the report keeps its face.
		chrome.FlatNote(tk, sz, "The re-run failed", style.Transparent)
	case clean:
		// The clean state: the success voice, with sections folded away.
		ui.Column().Style(style.Width(style.Fill), style.Height(style.Fill), style.Grow(1), style.MinHeight(0), style.Align(style.Center), style.Justify(style.Center), style.Background(style.Transparent)).Children(func() {
			i18n.Text("Repository is healthy; all checks pass").Style(
				style.FontSize(sz.BodySize), style.TextColor(tk.Success))
		})
	default:
		// The report face: sections scroll.
		ui.ScrollView().Style(style.Grow(1), style.MinHeight(0)).TrackScroll(&h.State.FindingsScroll).Children(func() {
			ui.Column().Style(style.Width(style.Fill), style.Padding(sz.Mid, sz.Pad), style.Gap(sz.Mid)).
				Children(func() {
					for _, check := range rep.Checks {
						section(ch, h, check)
					}
				})
		})
	}
}

// skeleton is the busy face: shimmering bars.
func skeleton(ch Chrome) {
	tk, sz := ch.Theme, ch.Metrics
	ui.Column().Style(style.Width(style.Fill), style.Height(style.Fill), style.Grow(1), style.Padding(sz.Mid, sz.Pad), style.Gap(sz.XS)).Children(func() {
		for i := range 6 {
			w := float32(0.5 + 0.4*float32((i*37)%11)/10)
			bar := ui.Box().Style(style.Height(sz.MonoLine), style.Width(style.Fill), style.NoShrink(true), style.MaxWidth(style.Percent(
				w*100)), style.Radius(sz.RadiusS))
			v := shimmer(i)
			bar.Style(style.Background(func() style.Color { return tk.Hairline.Mix(tk.HairlineStrong, v.Get()) }))
		}
	})
}

// shimmer runs the travelling highlight as a looping keyframe.
func shimmer(phase int) *ui.Animated {
	return ui.Keyframes([]ui.Keyframe{
		{At: 0, Value: 0},
		{At: shimmerPeriod / 2, Value: 1},
		{At: shimmerPeriod, Value: 0},
	}, ui.KeyframeOptions{
		Repeat: ui.RepeatForever,
		Delay:  time.Duration(phase) * shimmerStep,
	})
}

// section renders one check title and its findings.
func section(ch Chrome, h *Host, check git.DiagnosticCheck) {
	tk, sz := ch.Theme, ch.Metrics
	ui.Column().Style(style.Width(style.Fill), style.Gap(sz.XS)).Children(func() {
		ui.Row().Style(style.Width(style.Fill), style.Align(style.Center), style.Gap(sz.XS)).Children(func() {
			i18n.Text(checkTitle(check.ID)).Style(style.FontSize(sz.BodySize), style.FontWeight(600), style.TextColor(tk.Ink), style.NoShrink(true))
			// The rolled-up dot leads the section's verdict.
			if col, ok := dotColor(check.Status, tk); ok {
				ui.Box().Style(style.Width(dotSize), style.Height(dotSize), style.Radius(dotSize/2), style.Background(col), style.NoShrink(true))
			} else {
				i18n.Text("Clean").Style(style.FontSize(sz.BodySize), style.TextColor(tk.Faint), style.NoShrink(true))
			}
		})
		for i, finding := range check.Findings {
			findingRow(ch, h, check.ID, i, finding)
		}
	})
}

// findingRow renders a finding's dot, title, verb, detail and advice.
func findingRow(ch Chrome, h *Host, id git.DiagnosticCheckID, idx int, f git.DiagnosticFinding) {
	tk, sz := ch.Theme, ch.Metrics
	// A 2px gap keeps the finding's voices one block.
	ui.Column().Style(style.Width(style.Fill), style.Gap(2)).Children(func() {
		// The title row: severity dot, one-line fact and the verb.
		ui.Row().Style(style.Width(style.Fill), style.Align(style.Center), style.Gap(sz.XS), style.Padding(0, 0, 0, sz.Small)).Children(func() {
			if col, ok := dotColor(f.Severity, tk); ok {
				ui.Box().Style(style.Width(dotSize), style.Height(dotSize), style.Radius(dotSize/2), style.Background(col), style.NoShrink(true))
			}
			ui.Text(f.Title).Style(style.FontSize(sz.BodySize), style.TextColor(tk.Ink), style.Shrink(1), style.MaxLines(1), style.MinWidth(0))
			// Abort renders only when the backend honors it; no dead controls.
			if f.Action == nil || (f.Action.Kind == git.DiagnosticActionAbort && !h.CanAbort) {
				return
			}
			word := verbWord(f.Action.Kind)
			verb := ui.ButtonBase().Key("diagnostics-act "+string(id)+" "+string(f.Action.Kind)+" "+f.Action.Target+" "+strconv.Itoa(idx)).
				Style(style.Radius(sz.RadiusS), style.Padding(sz.XS, sz.Gap), style.NoShrink(true), chrome.HoverFace(tk)).
				Label(i18n.T("Diagnostics: ") + word).Disabled(h.Acting)
			verb.Children(func() {
				voice := tk.Muted
				if h.Acting {
					voice = tk.Faint
				}
				ui.Text(word).Style(style.FontSize(sz.BodySize), style.TextColor(voice))
			})
			// The click stages the confirm; the dialog owns the run.
			verb.OnClick(func() {
				h.AskAction(*f.Action)
			})
		})
		// Detail folds at two lines; advice stays free and wraps.
		if f.Detail != "" {
			ui.Text(f.Detail).Style(style.FontSize(sz.MonoSize), style.TextColor(tk.Muted), style.MaxLines(2), style.Padding(0, 0, 0, sz.Small+dotSize+sz.XS))
		}
		if f.Advice != "" {
			ui.Text(f.Advice).Style(style.FontSize(sz.MonoSize), style.TextColor(tk.Faint), style.Padding(0, 0, 0, sz.Small+dotSize+sz.XS))
		}
	})
}

// verbWord returns a verb's row label.
func verbWord(k git.DiagnosticActionKind) string {
	switch k {
	case git.DiagnosticActionGC:
		return "Clean up"
	case git.DiagnosticActionIgnore:
		return "Add to ignore"
	case git.DiagnosticActionAbort:
		return "Abort"
	case git.DiagnosticActionFetch:
		return "Fetch"
	}
	return string(k)
}
