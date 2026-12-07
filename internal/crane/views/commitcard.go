package views

// commitcard.go — the shared commit detail card: subject, author, body and
// the changeset rows. History, stashes and the file-history lane all ride
// it; the app supplies the card chrome and the open-file verb.

import (
	"github.com/egoist/mygo/ui"

	"github.com/antgroup/hugescm/internal/crane/chrome"
	"github.com/antgroup/hugescm/internal/crane/git"
	"github.com/antgroup/hugescm/internal/crane/i18n"
	"github.com/antgroup/hugescm/internal/crane/tokens"
)

// CardBack is a detail card's back verb.
type CardBack struct {
	Label string
	Fn    func()
}

// CommitCardChrome is the app-side card chrome the commit card rides on.
type CommitCardChrome struct {
	MonoFont     string
	MainTabStrip func(c *ui.Context)
	Copy         func(text string)
}

// CommitCard renders the picked card: subject, author, body and
// changeset.
func CommitCard(c *ui.Context, cm git.CommitRow, files []git.CommitFile, watched, pickedPath string, openFile func(path string), ch CommitCardChrome, tk tokens.Theme, sz tokens.Metrics, back *CardBack) {
	// The card is a block shell; the caller's wrapper bares the floor seam.
	chrome.BlockShell(c, tk, sz, "commit card").Fill().Grow(1).MinWidth(0).MinHeight(0).Children(func() {
		// The file-history lane's card consumes the tab row; History has none.
		ch.MainTabStrip(c)
		// The head holds the identity outside the scroll.
		short := cm.Hash[:min(7, len(cm.Hash))]
		chrome.CardHead(c, ch.MonoFont, tk, sz, "Commit", short, func(ui.Element) {
			chrome.GhostIconBtn(c, tk, sz, "copy-hash", "Copy hash", "clipboard-copy",
				func() { ch.Copy(cm.Hash) })
			if back != nil {
				chrome.GhostIconBtn(c, tk, sz, "detail-back", back.Label, "chevron-left", back.Fn)
			}
		})
		// The whole face scrolls; the radius rounds rows leaving the card.
		ui.Scroll(c).Fill().Grow(1).MinHeight(0).Radius(sz.BlockRadius).Children(func() {
			// The card's horizontal inset is the main area's shared content line.
			ui.Column(c).FillWidth().Padding(sz.ContentPad, sz.Pad).Gap(sz.ContentGap).Children(func() {
				ui.Text(c, cm.Message).FontSize(sz.TitleSize).FontWeight(600).
					TextColor(tk.Ink).Shrink(1).MaxLines(2).MinWidth(0)
				ui.Row(c).Shrink(0).FillWidth().AlignItems(ui.Center).Gap(sz.XS).
					Children(func() {
						// The avatar takes the author's first rune.
						initial := " "
						if r := []rune(cm.Author); len(r) > 0 {
							initial = string(r[:1])
						}
						ui.Box(c).Width(sz.TabAvatar).Height(sz.TabAvatar).
							Radius(sz.RadiusS).Shrink(0).Background(tk.Sunken2).
							Children(func() {
								ui.Text(c, initial).FontSize(sz.BodySize).
									TextColor(tk.Muted).TextAlign(ui.Center)
							})
						ui.Text(c, cm.Author).FontSize(sz.BodySize).
							TextColor(tk.Ink).Shrink(0)
						i18n.Textf(c, "%s · %s", ShortAgo(cm.When),
							cm.When.Format("Jan 2, 2006 15:04")).FontSize(sz.BodySize).
							TextColor(tk.Muted).Shrink(1).MaxLines(1).MinWidth(0)
					})
				if cm.Body != "" {
					ui.Text(c, cm.Body).FontSize(sz.BodySize).
						TextColor(tk.Muted).Shrink(1).MinWidth(0)
				}
				if len(files) > 0 {
					adds, dels := 0, 0
					for _, f := range files {
						adds, dels = adds+f.Adds, dels+f.Dels
					}
					ui.Row(c).Shrink(0).FillWidth().Gap(sz.Gap).
						AlignItems(ui.Center).Children(func() {
						// The count row: the changeset tally, plus the watched note.
						i18n.Textf(c, "%d file%s changed%s",
							len(files), map[bool]string{true: "", false: i18n.T("s")}[len(files) == 1],
							map[bool]string{true: " in this commit", false: ""}[watched != ""]).
							FontSize(sz.BodySize).TextColor(tk.Muted).Shrink(0)
						if watched == "" {
							if adds > 0 {
								i18n.Textf(c, "+%d", adds).Font(ch.MonoFont).FontSize(sz.MonoSize).
									TextColor(tk.Success).Shrink(0)
							}
							if dels > 0 {
								i18n.Textf(c, "−%d", dels).Font(ch.MonoFont).FontSize(sz.MonoSize).
									TextColor(tk.DeleText).Shrink(0)
							}
						}
					})
					// The changeset rides an inset sheet; the watched lane shows one row.
					commitInsetSheet(c, tk, sz, func() {
						for i := range files {
							if watched != "" && files[i].Path != watched {
								continue
							}
							commitFileRow(c, files[i], files[i].Path == pickedPath, openFile, ch, tk, sz)
						}
					})
				}
			})
		})
	})
}

// commitFileRow renders one changeset row.
func commitFileRow(c *ui.Context, f git.CommitFile, picked bool, openFile func(path string), ch CommitCardChrome, tk tokens.Theme, sz tokens.Metrics) {
	// The row is the button; no Label, whose layout line drew a phantom
	// band.
	row := ui.ButtonBase(c.Key("cfile " + f.Path)).FillWidth().Shrink(0).
		Radius(sz.RadiusS)
	// The picked file keeps the shelf and 2px mark; others answer hover.
	row.Background(chrome.RowFace(row, picked, tk))
	chrome.RowMark(row, picked, tk, sz)
	row.Children(func() {
		ui.Row(c).FillWidth().Padding(sz.Gap/2, 0).AlignItems(ui.Center).
			Gap(sz.Gap).Children(func() {
			if f.Mark != "" {
				ui.Text(c, f.Mark).Font(ch.MonoFont).FontSize(sz.MonoSize).
					TextColor(tk.Muted).Shrink(0)
			}
			if f.Old != "" {
				i18n.Textf(c, "%s →", f.Old).FontSize(sz.BodySize).
					TextColor(tk.Faint).Shrink(1).MaxLines(1).MinWidth(0)
			}
			ui.Text(c, f.Path).Font(ch.MonoFont).FontSize(sz.MonoSize).
				TextColor(tk.Ink).Shrink(1).MaxLines(1).MinWidth(40)
			// The counts are the row's trailing cluster.
			ui.Spacer(c).Grow(1)
			if f.Adds > 0 {
				i18n.Textf(c, "+%d", f.Adds).Font(ch.MonoFont).FontSize(sz.MonoSize).
					TextColor(tk.Success).Shrink(0)
			}
			if f.Dels > 0 {
				i18n.Textf(c, "−%d", f.Dels).Font(ch.MonoFont).FontSize(sz.MonoSize).
					TextColor(tk.Deletion).Shrink(0)
			}
		})
	})
	if row.Clicked() {
		// The loader copies its aim under the lock; the click only writes.
		openFile(f.Path)
	}
}

// commitInsetSheet is the card's inner paper.
func commitInsetSheet(c *ui.Context, tk tokens.Theme, sz tokens.Metrics, body func()) {
	el := ui.Column(c).FillWidth().Shrink(0).Radius(sz.SheetRadius).
		Padding(sz.ReadingInset).Gap(sz.XS / 2)
	el.Draw(func(p *ui.Painter, r ui.Rect) {
		rr := sz.SheetRadius
		p.FillRadii(r, [4]float32{rr, rr, rr, rr}, tk.CodeBg)
	})
	el.Children(body)
}
