package views

// filehist.go — the Files view's file-history lane: the list card, the
// commit rows and the narrowed patch card. The app owns the walk/loaders,
// the lane binding and the shared commit card; this package owns the lane's
// own faces.

import (
	"time"

	"github.com/egoist/mygo/ui"

	"github.com/antgroup/hugescm/internal/crane/chrome"
	"github.com/antgroup/hugescm/internal/crane/git"
	"github.com/antgroup/hugescm/internal/crane/i18n"
	"github.com/antgroup/hugescm/internal/crane/tokens"
	"github.com/antgroup/hugescm/internal/diff"
	"github.com/antgroup/hugescm/internal/icons"
)

// FileHistParams is the lane's per-frame data.
type FileHistParams struct {
	DisplayPath string // the head's fitted path (the host measures the width)
	Rows        []git.CommitRow
	Landed      bool // the walk for this binding landed (rows may be empty)
	Failed      bool
	Selected    string
	// Patch is the narrowed diff's landed pair; nil means the skeleton.
	Patch *diff.Pair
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
	Skeleton     func(c *ui.Context)
	MainTabStrip func(c *ui.Context)
	RefChips     func(c *ui.Context, refs []git.Ref)
	ChangeLane   func(c *ui.Context, key string, focused bool)
	DiffViewer   func(c *ui.Context, d *diff.Pair, key string)
}

// FileHistListPane renders the lane's list card.
func FileHistListPane(c *ui.Context, p FileHistParams, h FileHistHost, ch FileHistChrome, tk tokens.Theme, sz tokens.Metrics) {
	ui.Column(c).Grow(1).MinWidth(0).MinHeight(0).
		Margin(p.Margins[0], p.Margins[1], p.Margins[2], p.Margins[3]).Children(func() {
		// the lane's list rides one resident card; the floor is the window mat
		chrome.BlockShell(c, tk, sz, "filehist list card").Fill().Grow(1).MinWidth(0).MinHeight(0).
			Children(func() {
				// the tab strip stays so the seat remains reachable mid-binding
				ch.MainTabStrip(c)
				fileHistHead(c, p.DisplayPath, "Back to file", "Back to file reader", h.BackToReader, ch, tk, sz)
				ui.Column(c).Fill().Grow(1).MinHeight(0).Children(func() {
					switch {
					case p.Landed && len(p.Rows) == 0:
						// the walk landed empty; say so once
						chrome.FlatNote(c, "No commits touch this file yet", ui.Transparent, tk, sz)
					case p.Landed:
						FileHistRows(c, p.Rows, p.Selected, h, ch, tk, sz)
					case p.Failed:
						// the failed walk keeps its note; re-entering retries
						chrome.FlatNote(c, "Could not load this file's history", ui.Transparent, tk, sz)
					default:
						ch.Skeleton(c)
					}
				})
			})
	})
}

// fileHistHead is the lane's head row.
func fileHistHead(c *ui.Context, path, backText, backLabel string, back func(), ch FileHistChrome, tk tokens.Theme, sz tokens.Metrics) {
	ui.Row(c).Shrink(0).FillWidth().Height(sz.FileHeadH).AlignItems(ui.Center).
		PaddingX(sz.Pad).Gap(sz.Gap).Label(i18n.T("The history of ") + path).
		Children(func() {
			chrome.IconEl(c, icons.Slot(path), sz.Icon, tk.Muted)
			i18n.Text(c, path).Font(ch.MonoFont).
				FontSize(sz.BodySize).TextColor(tk.Ink).
				Shrink(1).MaxLines(1).MinWidth(0)
			ui.Spacer(c).Grow(1)
			btn := ui.ButtonBase(c.Key("filehist-back-"+backLabel)).
				Radius(sz.RadiusS).Padding(sz.XS, sz.Gap).Label(backLabel)
			btn.Children(func() {
				ui.Row(c).AlignItems(ui.Center).Gap(sz.XS).Children(func() {
					// the back verb uses the icon family's chevron
					chrome.IconEl(c, "chevron-left", sz.Icon, tk.Muted)
					i18n.Text(c, backText).FontSize(sz.BodySize).TextColor(tk.Muted)
				})
			})
			if btn.Clicked() {
				back()
			}
		})
}

// FileHistRows renders the lane's commit rows.
func FileHistRows(c *ui.Context, rows []git.CommitRow, sel string, h FileHistHost, ch FileHistChrome, tk tokens.Theme, sz tokens.Metrics) {
	ui.Scroll(c).Grow(1).MinHeight(0).Radius(sz.BlockRadius).Children(func() {
		ui.Column(c).FillWidth().Children(func() {
			for _, cm := range rows {
				picked := sel != "" && sel == cm.Hash
				row := ui.ButtonBase(c.Key("fhist " + cm.Hash)).
					Height(sz.RowH).FillWidth().Shrink(0).
					Radius(sz.RadiusS).PaddingX(sz.Gap).Gap(sz.Gap).
					AlignItems(ui.Center).Label(cm.Message)
				row.Background(chrome.RowFace(row, picked, tk))
				chrome.RowMark(row, picked, tk, sz)
				row.Children(func() {
					ch.RefChips(c, cm.Refs)
					ui.Text(c, cm.Message).FontSize(sz.BodySize).
						TextColor(tk.Ink).Shrink(1).MaxLines(1).
						MinWidth(120)
					ui.Spacer(c).Grow(1)
					ui.Text(c, cm.Hash[:min(7, len(cm.Hash))]).
						Font(ch.MonoFont).FontSize(sz.MonoSize).
						TextColor(tk.Faint).Shrink(0)
					i18n.Text(c, ShortAgo(cm.When)).
						Font(ch.MonoFont).FontSize(sz.MonoSize).
						TextColor(tk.Faint).SingleLine().
						Width(sz.TimeCol).TextAlign(ui.End).Shrink(0)
				})
				if row.Clicked() {
					h.SelectHash(cm.Hash)
				}
			}
			// the cap's footnote: the walk ends at the page size
			if len(rows) == 200 {
				ui.Row(c).FillWidth().PaddingY(sz.Gap).PaddingX(sz.Gap).
					Children(func() {
						i18n.Text(c, "Only the 200 most recent commits touching this file are shown").
							FontSize(sz.BodySize).TextColor(tk.Faint).Shrink(1).MinWidth(0)
					})
			}
		})
	})
}

// FileHistPatchPane renders the watched file's narrowed diff.
func FileHistPatchPane(c *ui.Context, path, hash string, p FileHistParams, h FileHistHost, ch FileHistChrome, tk tokens.Theme, sz tokens.Metrics) {
	// the patch rides one resident card on the window mat
	ui.Column(c).Grow(1).MinWidth(0).MinHeight(0).
		Margin(p.Margins[0], p.Margins[1], p.Margins[2], p.Margins[3]).Children(func() {
		chrome.BlockShell(c, tk, sz, "filehist patch card").Fill().Grow(1).MinWidth(0).MinHeight(0).
			Children(func() {
				// the tab strip stays, as on the list card
				ch.MainTabStrip(c)
				// the card's own head: a 7-char hash and the path
				short := hash
				if len(short) > 7 {
					short = short[:7]
				}
				id := short
				if path != "" {
					id = short + " · " + path
				}
				chrome.CardHead(c, ch.MonoFont, tk, sz, "Patch", id, func(head ui.Element) {
					// the diff control lane; its chevrons wait for intent
					ch.ChangeLane(c, "fh"+hash+"\x00"+path, head.Hovered() || head.FocusWithin())
					if d := p.Patch; d != nil && !d.Binary {
						if d.Adds > 0 {
							i18n.Textf(c, "+%d", d.Adds).Font(ch.MonoFont).FontSize(sz.MonoSize).
								TextColor(tk.Success).Shrink(0)
						}
						if d.Dels > 0 {
							i18n.Textf(c, "−%d", d.Dels).Font(ch.MonoFont).FontSize(sz.MonoSize).
								TextColor(tk.DeleText).Shrink(0)
						}
					}
					chrome.GhostIconBtn(c, tk, sz, "filehist-patch-back", "Back to commit details", "chevron-left", h.BackToCard)
				})
				ui.Column(c).Fill().Grow(1).MinHeight(0).Children(func() {
					switch d := p.Patch; {
					case d == nil:
						ch.Skeleton(c)
					case d.Truncated:
						chrome.FlatNote(c, "This file is too large to display as a diff", ui.Transparent, tk, sz)
					case d.Binary:
						chrome.FlatNote(c, "Binary file", ui.Transparent, tk, sz)
					case d.NoDifferences():
						chrome.FlatNote(c, "No differences", ui.Transparent, tk, sz)
					default:
						ch.DiffViewer(c, d, "fh"+hash+"\x00"+path)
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
