package overlays

// repodialog.go renders the repository lifecycle dialog: initialize a
// repository (kind toggle when several kinds qualify) or clone one from
// a URL into a folder.

import (
	"github.com/antgroup/hugescm/internal/serow/chrome"
	"github.com/antgroup/hugescm/internal/serow/i18n"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// RepoDialogHost is one frame's repository lifecycle dialog data and
// verbs.
type RepoDialogHost struct {
	Open       *ui.Signal[bool]
	Mode       string // "init" | "clone"
	URL        *ui.Signal[string]
	Path       *ui.Signal[string]
	Kind       *ui.Signal[int]
	Kinds      []string
	Err        string
	Busy       bool
	Submit     func()
	Browse     func()
	ClearError func()
	Invalidate func()
}

// kindTitle is the repository kind's display word.
func kindTitle(kind string) string {
	switch kind {
	case "git":
		return "Git"
	case "zeta":
		return "zeta"
	}
	return kind
}

// RepoDialog draws the Initialize / Clone repository dialog. Enter in
// the focused field submits; a failure stays inline once the app sets
// Err and rebuilds.
func RepoDialog(ch Chrome, h RepoDialogHost) {
	if h.Open == nil {
		return
	}
	tk, sz := ch.Theme, ch.Metrics
	initMode := h.Mode == "init"
	title, hint, pathPlaceholder, submitLabel := "Clone repository", "Clone a repository from a URL into a folder.", "Destination folder…", "Clone"
	if initMode {
		title, hint, pathPlaceholder, submitLabel = "Initialize repository", "Create a new repository in a folder.", "Repository folder…", "Initialize"
	}
	clearErr := func() {
		if h.Err != "" {
			h.ClearError()
			h.Invalidate()
		}
	}
	onEnter := func(ev ui.KeyEvent) bool {
		if ev.Mods != 0 || ev.Key != ui.KeyEnter {
			return false
		}
		h.Submit()
		return true
	}
	ui.DialogBase(h.Open, func(backdrop, panel ui.Element) {
		backdrop.Style(s.Background(ch.Scrim))
		chrome.FloatShell(tk, sz, title).Style(s.Width(chrome.FloatPanelW), s.Gap(sz.Small)).Children(func() {
			chrome.CapsTitle(tk, sz, title)
			i18n.Text(hint).Style(s.FontSize(sz.BodySize), s.TextColor(tk.Muted),
				s.NoShrink(true), s.MaxLines(2))
			if !initMode {
				_, in := chrome.FloatSearch(tk, sz, h.URL, "Repository URL…")
				in.OnChange(clearErr)
				in.OnKey(onEnter)
			}
			ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(sz.XS)).Children(func() {
				var in ui.Element
				if initMode {
					_, in = chrome.FloatFocusField(tk, sz, h.Path, pathPlaceholder, true)
				} else {
					_, in = chrome.FloatField(tk, sz, h.Path, pathPlaceholder, true)
				}
				in.OnChange(clearErr)
				in.OnKey(onEnter)
				browse := ui.ButtonBase().Key("repo-dialog-browse").
					Style(s.Height(sz.InputH), s.NoShrink(true), s.Padding(0, sz.Gap),
						s.Radius(sz.ControlRadius), chrome.HoverFace(tk)).
					Role(ui.RoleButton).Label(i18n.T("Browse…"))
				browse.Children(func() {
					i18n.Text("Browse…").Style(s.FontSize(sz.BodySize), s.TextColor(tk.Muted))
				})
				browse.OnClick(func() {
					if !h.Busy {
						h.Browse()
					}
				})
			})
			if len(h.Kinds) > 1 {
				ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(sz.XS)).Children(func() {
					i18n.Text("Repository type").Style(s.FontSize(sz.BodySize), s.TextColor(tk.Muted), s.NoShrink(true))
					for i, kind := range h.Kinds {
						sel := h.Kind.Peek() == i
						lbl := kindTitle(kind)
						btn := ui.ButtonBase().Key("repo-kind-"+kind).
							Style(s.Height(sz.InputH), s.NoShrink(true), s.Padding(0, sz.Gap), s.Radius(sz.ControlRadius)).
							Role(ui.RoleButton).Label(i18n.Sprintf("Repository type %s", lbl))
						if sel {
							btn.Style(s.Background(tk.Accent))
						} else {
							btn.Style(chrome.HoverFace(tk))
						}
						btn.Children(func() {
							ink := tk.Muted
							if sel {
								ink = tk.OnAccent
							}
							i18n.Text(lbl).Style(s.FontSize(sz.BodySize), s.TextColor(ink))
						})
						btn.OnClick(func() {
							if h.Busy {
								return
							}
							h.Kind.Set(i)
							h.Invalidate()
						})
					}
				})
			}
			if h.Err != "" {
				i18n.Text(h.Err).Style(s.FontSize(sz.BodySize), s.TextColor(tk.DeleText), s.MaxLines(3))
			}
			ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(sz.Gap)).Children(func() {
				ui.Spacer().Style(s.Grow(1))
				cancel := ui.ButtonBase().Key("repo-dialog-cancel").
					Style(s.Height(sz.InputH), s.NoShrink(true), s.Padding(0, sz.Gap),
						s.Radius(sz.ControlRadius), chrome.HoverFace(tk)).
					Role(ui.RoleButton).Label(i18n.T("Cancel")).Disabled(h.Busy)
				cancel.Children(func() {
					i18n.Text("Cancel").Style(s.FontSize(sz.BodySize), s.TextColor(tk.Muted))
				})
				cancel.OnClick(func() { h.Open.Set(false) })
				label := submitLabel
				if h.Busy {
					label = "Working…"
				}
				commit := ui.ButtonBase().Key("repo-dialog-submit").
					Style(s.Height(sz.InputH), s.NoShrink(true), s.Padding(0, sz.Gap),
						s.Radius(sz.ControlRadius), s.Background(tk.Accent)).
					Role(ui.RoleButton).Label(i18n.T(label)).Disabled(h.Busy)
				commit.Children(func() {
					i18n.Text(label).Style(s.FontSize(sz.BodySize), s.TextColor(tk.OnAccent))
				})
				commit.OnClick(func() { h.Submit() })
			})
		})
	})
}
