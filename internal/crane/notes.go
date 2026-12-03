package crane

import (
	"fmt"
	"time"

	"github.com/egoist/mygo/ui"

	"github.com/antgroup/hugescm/internal/crane/chrome"
	"github.com/antgroup/hugescm/internal/crane/views"
)

// ---- empty states, notes and formatters ----

// emptyOpenChanges is the unborn screen's one verb.
func (a *App) emptyOpenChanges(c *ui.Context, t *workspaceTab, tk theme, sz metrics) {
	if t == nil {
		return
	}
	btn := ui.ButtonBase(c.Key("empty-open-changes")).Radius(sz.RadiusS).
		Padding(sz.XS, sz.Gap).Label("Open Changes")
	btn.Background(chrome.HoverFace(btn, btn.Hovered(), tk))
	btn.Children(func() {
		ui.Text(c, "Open Changes").FontSize(sz.BodySize).TextColor(tk.Muted)
	})
	if btn.Clicked() {
		t.viewSel = viewChanges
		a.invalidate()
	}
}

// relTime folds a timestamp into a strip label, 1git's cadence.
func relTime(t time.Time) string {
	d := time.Since(t)
	switch {
	case d < time.Minute:
		return "just now"
	case d < time.Hour:
		if m := int(d.Minutes()); m == 1 {
			return "a minute ago"
		}
		return fmt.Sprintf("%d minutes ago", int(d.Minutes()))
	case d < 24*time.Hour:
		if h := int(d.Hours()); h == 1 {
			return "an hour ago"
		}
		return fmt.Sprintf("%d hours ago", int(d.Hours()))
	}
	return t.Format("Jan 2")
}

// midEllipsize cuts a long label in its middle, keeping both ends.
func midEllipsize(s string, maxRunes int) string {
	r := []rune(s)
	if maxRunes < 4 {
		maxRunes = 4
	}
	if len(r) <= maxRunes {
		return s
	}
	head := (maxRunes - 1) / 2
	tail := maxRunes - 1 - head
	return string(r[:head]) + "…" + string(r[len(r)-tail:])
}

// shortAgo is the list rows' terse relative time.
func shortAgo(t time.Time) string { return views.ShortAgo(t) }

// plural keeps the commit count honest: one file, many files.
func plural(n int) string {
	if n == 1 {
		return ""
	}
	return "s"
}
