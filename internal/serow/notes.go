package serow

import (
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"github.com/antgroup/hugescm/internal/serow/chrome"
	"github.com/antgroup/hugescm/internal/serow/i18n"
)

// ---- empty states, notes and formatters ----

// emptyOpenChanges is the unborn screen's one verb.
func (a *App) emptyOpenChanges(t *workspaceTab, tk theme, sz metrics) {
	if t == nil {
		return
	}
	btn := ui.ButtonBase().Key("empty-open-changes").Style(s.Radius(sz.RadiusS), s.Padding(sz.XS, sz.Gap)).Label(i18n.T("Open Changes"))
	btn.Style(chrome.HoverFace(tk))
	btn.Children(func() {
		i18n.Text("Open Changes").Style(s.FontSize(sz.BodySize), s.TextColor(tk.Muted))
	})
	btn.OnClick(func() {
		t.viewSel = viewChanges
		a.invalidate()
	})
}

// relTime folds a timestamp into a strip label, 1git's cadence.
func relTime(t time.Time) string {
	d := time.Since(t)
	switch {
	case d < time.Minute:
		return i18n.T("just now")
	case d < time.Hour:
		if m := int(d.Minutes()); m == 1 {
			return i18n.T("a minute ago")
		}
		return i18n.Sprintf("%d minutes ago", int(d.Minutes()))
	case d < 24*time.Hour:
		if h := int(d.Hours()); h == 1 {
			return i18n.T("an hour ago")
		}
		return i18n.Sprintf("%d hours ago", int(d.Hours()))
	}
	if i18n.Language() == "zh-CN" {
		return t.Format("1月2日")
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

// pluralSuffix is the English plural suffix: one file, many files.
func pluralSuffix(n int) string {
	if n == 1 {
		return ""
	}
	return i18n.T("s")
}
