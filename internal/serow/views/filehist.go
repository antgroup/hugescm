package views

// filehist.go — the Files view's file-history lane: the list card, the
// commit rows and the narrowed patch card. The app owns the walk/loaders,
// the lane binding and the shared commit card; this package owns the lane's
// own faces.

import (
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"github.com/antgroup/hugescm/internal/diff"
	"github.com/antgroup/hugescm/internal/serow/chrome"
	"github.com/antgroup/hugescm/internal/serow/git"
	"github.com/antgroup/hugescm/internal/serow/i18n"
	"github.com/antgroup/hugescm/internal/serow/tokens"
)

// FileHistWalk is one landed FileCommits walk: the binding key it answers
// for and the rows, or the failure. The lane reads it as an async value
// the app's walk cache resolves into the source it binds on mount.
type FileHistWalk struct {
	Key    string
	Rows   []git.CommitRow
	Landed bool
	Failed bool
}

// FileHistParams is the lane's per-frame data.
type FileHistParams struct {
	DisplayPath string // the head's fitted path (the host measures the width)
	Selected    string
	// BindWalk registers the lane's async walk with the app's cache: the
	// cache resolves a hit before the first read so a landed walk paints
	// without a skeleton, then resolves each landing on the UI thread.
	// The returned function releases the binding on unmount.
	BindWalk func(*ui.AsyncSource[FileHistWalk]) func()
	// Patch is the narrowed diff's landed pair; nil means the skeleton.
	Patch *diff.Pair
	// Scroll keeps the lane list where the user left it across page
	// rebuilds.
	Scroll *ui.ScrollState
	// Margins are the pane's floor seams (top, right, bottom, left).
	Margins [4]float32
}

// FileHistHost carries the lane's verbs.
type FileHistHost struct {
	WantPatch    func()
	BackToReader func()
	SelectHash   func(hash string)
	BackToList   func()
	OpenPatch    func(path string)
	BackToCard   func()
}

// FileHistChrome is the app-side card chrome the lane rides on.
type FileHistChrome struct {
	MonoFont     string
	Skeleton     func()
	MainTabStrip func()
	RefChips     func(refs []git.Ref)
	ChangeLane   func(key string, focused bool)
	DiffViewer   func(d *diff.Pair, key string)
}

// FileHistListPane renders the lane's list card.
func FileHistListPane(p FileHistParams, h FileHistHost, ch FileHistChrome, tk tokens.Theme, sz tokens.Metrics) {
	ui.Column().Style(s.Grow(1), s.MinWidth(0), s.MinHeight(0), s.Margin(p.Margins[0], p.Margins[1], p.Margins[2], p.Margins[3])).Children(func() {
		// the lane's list rides one resident card; the floor is the window mat
		chrome.BlockShell(tk, sz, "filehist list card").Style(s.Width(s.Fill), s.Grow(1), s.MinWidth(0), s.MinHeight(0)).
			Children(func() {
				// the tab strip stays so the seat remains reachable mid-binding
				ch.MainTabStrip()
				fileHistHead(p.DisplayPath, "Back to file", "Back to file reader", h.BackToReader, ch, tk, sz)
				ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill), s.Grow(1), s.MinHeight(0)).Children(func() {
					ui.Dynamic(func() {
						walk, src := ui.NewAsyncSource[FileHistWalk]()
						if p.BindWalk != nil {
							if release := p.BindWalk(src); release != nil {
								ui.OnCleanup(release)
							}
						}
						ui.Loading(func() {
							ch.Skeleton()
						}, func() {
							ui.Dynamic(func() {
								w := walk.Get()
								switch {
								case w.Landed && len(w.Rows) == 0:
									// the walk landed empty; say so once
									chrome.FlatNote(tk, sz, "No commits touch this file yet", s.Transparent)
								case w.Landed:
									FileHistRows(w.Rows, p.Selected, p.Scroll, h, ch, tk, sz)
								case w.Failed:
									// the failed walk keeps its note; re-entering retries
									chrome.FlatNote(tk, sz, "Could not load this file's history", s.Transparent)
								}
							})
						})
					})
				})
			})
	})
}

// fileHistHead is the lane's head row.
func fileHistHead(path, backText, backLabel string, back func(), ch FileHistChrome, tk tokens.Theme, sz tokens.Metrics) {
	ui.Row().Style(s.NoShrink(true), s.Width(s.Fill), s.Height(sz.FileHeadH), s.Align(s.Center), s.Padding(0, sz.Pad, 0, sz.Pad), s.Gap(sz.Gap)).Label(i18n.T("The history of ") + path).
		Children(func() {
			chrome.FileIconEl(path, tk.Dark, sz.Icon, tk.Muted)
			ui.Text(path).Style(s.Font(ch.MonoFont), s.FontSize(sz.BodySize), s.TextColor(tk.Ink), s.Shrink(1), s.MaxLines(1), s.MinWidth(0))
			ui.Spacer().Style(s.Grow(1))
			btn := ui.ButtonBase().Key("filehist-back-"+backLabel).
				Style(s.Radius(sz.RadiusS), s.Padding(sz.XS, sz.Gap)).Label(backLabel)
			btn.Children(func() {
				ui.Row().Style(s.Align(s.Center), s.Gap(sz.XS)).Children(func() {
					// the back verb uses the icon family's chevron
					chrome.IconEl("chevron-left", sz.Icon, tk.Muted)
					i18n.Text(backText).Style(s.FontSize(sz.BodySize), s.TextColor(tk.Muted))
				})
			})
			btn.OnClick(func() {
				back()
			})
		})
}

// FileHistRows renders the lane's commit rows.
func FileHistRows(rows []git.CommitRow, sel string, sc *ui.ScrollState, h FileHistHost, ch FileHistChrome, tk tokens.Theme, sz tokens.Metrics) {
	ui.ScrollView().Style(s.Grow(1), s.MinHeight(0), s.Radius(sz.BlockRadius)).TrackScroll(sc).
		Label(i18n.T("File history list")).Children(func() {
		ui.Column().Style(s.Width(s.Fill)).Children(func() {
			for _, cm := range rows {
				picked := sel != "" && sel == cm.Hash
				row := ui.ButtonBase().Key("fhist "+cm.Hash).
					Style(s.Height(sz.RowH), s.Width(s.Fill), s.NoShrink(true), s.Radius(sz.RadiusS), s.Padding(0, sz.Gap, 0, sz.Gap), s.Gap(sz.Gap), s.Align(s.Center)).Label(cm.Message)
				row.Style(chrome.RowFace(tk, picked))
				chrome.RowMark(row, picked, tk, sz)
				row.Children(func() {
					ch.RefChips(cm.Refs)
					ui.Text(cm.Message).Style(s.FontSize(sz.BodySize), s.TextColor(tk.Ink), s.Shrink(1), s.MaxLines(1), s.MinWidth(120))
					ui.Spacer().Style(s.Grow(1))
					ui.Text(cm.Hash[:min(7, len(cm.Hash))]).
						Style(s.Font(ch.MonoFont), s.FontSize(sz.MonoSize), s.TextColor(tk.Faint), s.NoShrink(true))
					i18n.Text(ShortAgo(cm.When)).Style(s.Font(ch.MonoFont), s.FontSize(sz.MonoSize), s.TextColor(tk.Faint), s.SingleLine(true), s.Width(sz.TimeCol), s.TextAlign(s.End), s.NoShrink(true))
				})
				row.OnClick(func() {
					h.SelectHash(cm.Hash)
				})
			}
			// the cap's footnote: the walk ends at the page size
			if len(rows) == 200 {
				ui.Row().Style(s.Width(s.Fill), s.Padding(sz.Gap, sz.Gap, sz.Gap, sz.Gap)).
					Children(func() {
						i18n.Text("Only the 200 most recent commits touching this file are shown").Style(s.FontSize(sz.BodySize), s.TextColor(tk.Faint), s.Shrink(1), s.MinWidth(0))
					})
			}
		})
	})
}

// FileHistPatchPane renders the watched file's narrowed diff.
func FileHistPatchPane(path, hash string, p FileHistParams, h FileHistHost, ch FileHistChrome, tk tokens.Theme, sz tokens.Metrics) {
	// the patch rides one resident card on the window mat
	ui.Column().Style(s.Grow(1), s.MinWidth(0), s.MinHeight(0), s.Margin(p.Margins[0], p.Margins[1], p.Margins[2], p.Margins[3])).Children(func() {
		chrome.BlockShell(tk, sz, "filehist patch card").Style(s.Width(s.Fill), s.Grow(1), s.MinWidth(0), s.MinHeight(0)).
			Children(func() {
				// the tab strip stays, as on the list card
				ch.MainTabStrip()
				// the card's own head: a 7-char hash and the path
				short := hash
				if len(short) > 7 {
					short = short[:7]
				}
				id := short
				if path != "" {
					id = short + " · " + path
				}
				headHover := ui.NewSignal(false)
				chrome.CardHead(tk, sz, ch.MonoFont, "Patch", id, func(head ui.Element) {
					// the diff control lane; its chevrons wait for intent
					head.OnHover(headHover.Set)
					ui.Dynamic(func() {
						ch.ChangeLane("fh"+hash+"\x00"+path, headHover.Get() || head.FocusWithin())
					})
					if d := p.Patch; d != nil && !d.Binary {
						if d.Adds > 0 {
							i18n.Textf("+%d", d.Adds).Style(s.Font(ch.MonoFont), s.FontSize(sz.MonoSize), s.TextColor(tk.Success), s.NoShrink(true))
						}
						if d.Dels > 0 {
							i18n.Textf("−%d", d.Dels).Style(s.Font(ch.MonoFont), s.FontSize(sz.MonoSize), s.TextColor(tk.DeleText), s.NoShrink(true))
						}
					}
					chrome.GhostIconBtn(tk, sz, "filehist-patch-back", "Back to commit details", "chevron-left", h.BackToCard)
				})
				ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill), s.Grow(1), s.MinHeight(0)).Children(func() {
					switch d := p.Patch; {
					case d == nil:
						ch.Skeleton()
					case d.Truncated:
						chrome.FlatNote(tk, sz, "This file is too large to display as a diff", s.Transparent)
					case d.Binary:
						chrome.FlatNote(tk, sz, "Binary file", s.Transparent)
					case d.NoDifferences():
						chrome.FlatNote(tk, sz, "No differences", s.Transparent)
					default:
						ch.DiffViewer(d, "fh"+hash+"\x00"+path)
					}
				})
			})
	})
}

// ShortAgo is the list rows' terse relative time.
func ShortAgo(t time.Time) string {
	d := time.Since(t)
	switch {
	case d < time.Minute:
		return i18n.T("now")
	case d < time.Hour:
		return i18n.Sprintf("%dm", int(d.Minutes()))
	case d < 24*time.Hour:
		return i18n.Sprintf("%dh", int(d.Hours()))
	case d < 7*24*time.Hour:
		return i18n.Sprintf("%dd", int(d.Hours()/24))
	}
	if i18n.Language() == "zh-CN" {
		if t.Year() == time.Now().Year() {
			return t.Format("1月2日")
		}
		return t.Format("2006年")
	}
	if t.Year() == time.Now().Year() {
		return t.Format("Jan 2")
	}
	return t.Format("'06")
}
