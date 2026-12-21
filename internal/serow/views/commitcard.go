package views

// commitcard.go — the shared commit detail card: subject, author, body and
// the changeset rows. History, stashes and the file-history lane all ride
// it; the app supplies the card chrome and the open-file verb.

import (
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"github.com/antgroup/hugescm/internal/serow/chrome"
	"github.com/antgroup/hugescm/internal/serow/git"
	"github.com/antgroup/hugescm/internal/serow/i18n"
	"github.com/antgroup/hugescm/internal/serow/tokens"
)

// CardBack is a detail card's back verb.
type CardBack struct {
	Label string
	Fn    func()
}

// CommitCardChrome is the app-side card chrome the commit card rides on.
type CommitCardChrome struct {
	MonoFont     string
	MainTabStrip func()
	Copy         func(text string)
	// Scroll keeps the card where the user left it across page rebuilds.
	Scroll *ui.ScrollState
}

// CommitCard renders the picked card: subject, author, body and
// changeset.
func CommitCard(cm git.CommitRow, files []git.CommitFile, watched, pickedPath string, openFile func(path string), ch CommitCardChrome, tk tokens.Theme, sz tokens.Metrics, back *CardBack) {
	// The card is a block shell; the caller's wrapper bares the floor seam.
	chrome.BlockShell(tk, sz, "commit card").Style(s.Width(s.Fill), s.Grow(1), s.MinWidth(0), s.MinHeight(0)).Children(func() {
		// The file-history lane's card consumes the tab row; History has none.
		ch.MainTabStrip()
		// The head holds the identity outside the scroll.
		short := cm.Hash[:min(7, len(cm.Hash))]
		chrome.CardHead(tk, sz, ch.MonoFont, "Commit", short, func(ui.Element) {
			chrome.GhostIconBtn(tk, sz, "copy-hash", "Copy hash", "clipboard-copy",
				func() { ch.Copy(cm.Hash) })
			if back != nil {
				chrome.GhostIconBtn(tk, sz, "detail-back", back.Label, "chevron-left", back.Fn)
			}
		})
		// The whole face scrolls; the radius rounds rows leaving the card.
		ui.ScrollView().Style(s.Width(s.Fill), s.Height(s.Fill), s.Grow(1), s.MinHeight(0), s.Radius(sz.BlockRadius)).TrackScroll(ch.Scroll).Children(func() {
			// The card's horizontal inset is the main area's shared content line.
			ui.Column().Style(s.Width(s.Fill), s.Padding(sz.ContentPad, sz.Pad), s.Gap(sz.ContentGap)).Children(func() {
				ui.Text(cm.Message).Style(s.FontSize(sz.TitleSize), s.FontWeight(600), s.TextColor(tk.Ink), s.Shrink(1), s.MaxLines(2), s.MinWidth(0))
				ui.Row().Style(s.NoShrink(true), s.Width(s.Fill), s.Align(s.Center), s.Gap(sz.XS)).
					Children(func() {
						// The avatar takes the author's first rune.
						initial := " "
						if r := []rune(cm.Author); len(r) > 0 {
							initial = string(r[:1])
						}
						ui.Box().Style(s.Width(sz.TabAvatar), s.Height(sz.TabAvatar), s.Radius(sz.RadiusS), s.NoShrink(true), s.Background(tk.Sunken2)).
							Children(func() {
								ui.Text(initial).Style(s.FontSize(sz.BodySize), s.TextColor(tk.Muted), s.TextAlign(s.Center))
							})
						ui.Text(cm.Author).Style(s.FontSize(sz.BodySize), s.TextColor(tk.Ink), s.NoShrink(true))
						i18n.Textf("%s · %s", ShortAgo(cm.When),
							cm.When.Format("Jan 2, 2006 15:04")).Style(s.FontSize(sz.BodySize), s.TextColor(tk.Muted), s.Shrink(1), s.MaxLines(1), s.MinWidth(0))
					})
				if cm.Body != "" {
					ui.Text(cm.Body).Style(s.FontSize(sz.BodySize), s.TextColor(tk.Muted), s.Shrink(1), s.MinWidth(0))
				}
				if len(files) > 0 {
					adds, dels := 0, 0
					for _, f := range files {
						adds, dels = adds+f.Adds, dels+f.Dels
					}
					ui.Row().Style(s.NoShrink(true), s.Width(s.Fill), s.Gap(sz.Gap), s.Align(s.Center)).Children(func() {
						// The count row: the changeset tally, plus the watched note.
						i18n.Textf("%d file%s changed%s",
							len(files), map[bool]string{true: "", false: i18n.T("s")}[len(files) == 1],
							map[bool]string{true: " in this commit", false: ""}[watched != ""]).Style(s.FontSize(sz.BodySize), s.TextColor(tk.Muted), s.NoShrink(true))
						if watched == "" {
							if adds > 0 {
								i18n.Textf("+%d", adds).Style(s.Font(ch.MonoFont), s.FontSize(sz.MonoSize), s.TextColor(tk.Success), s.NoShrink(true))
							}
							if dels > 0 {
								i18n.Textf("−%d", dels).Style(s.Font(ch.MonoFont), s.FontSize(sz.MonoSize), s.TextColor(tk.DeleText), s.NoShrink(true))
							}
						}
					})
					// The changeset rides an inset sheet; the watched lane shows one row.
					commitInsetSheet(tk, sz, func() {
						for i := range files {
							if watched != "" && files[i].Path != watched {
								continue
							}
							commitFileRow(files[i], files[i].Path == pickedPath, openFile, ch, tk, sz)
						}
					})
				}
			})
		})
	})
}

// commitFileRow renders one changeset row.
func commitFileRow(f git.CommitFile, picked bool, openFile func(path string), ch CommitCardChrome, tk tokens.Theme, sz tokens.Metrics) {
	// The row is the button; no Label, whose layout line drew a phantom
	// band.
	row := ui.ButtonBase().Key("cfile "+f.Path).Style(s.Width(s.Fill), s.NoShrink(true), s.Radius(sz.RadiusS))
	// The picked file keeps the shelf and 2px mark; others answer hover.
	row.Style(chrome.RowFace(tk, picked))
	chrome.RowMark(row, picked, tk, sz)
	row.Children(func() {
		ui.Row().Style(s.Width(s.Fill), s.Padding(sz.Gap/2, 0), s.Align(s.Center), s.Gap(sz.Gap)).Children(func() {
			if f.Mark != "" {
				ui.Text(f.Mark).Style(s.Font(ch.MonoFont), s.FontSize(sz.MonoSize), s.TextColor(tk.Muted), s.NoShrink(true))
			}
			if f.Old != "" {
				i18n.Textf("%s →", f.Old).Style(s.FontSize(sz.BodySize), s.TextColor(tk.Faint), s.Shrink(1), s.MaxLines(1), s.MinWidth(0))
			}
			ui.Text(f.Path).Style(s.Font(ch.MonoFont), s.FontSize(sz.MonoSize), s.TextColor(tk.Ink), s.Shrink(1), s.MaxLines(1), s.MinWidth(40))
			// The counts are the row's trailing cluster.
			ui.Spacer().Style(s.Grow(1))
			if f.Adds > 0 {
				i18n.Textf("+%d", f.Adds).Style(s.Font(ch.MonoFont), s.FontSize(sz.MonoSize), s.TextColor(tk.Success), s.NoShrink(true))
			}
			if f.Dels > 0 {
				i18n.Textf("−%d", f.Dels).Style(s.Font(ch.MonoFont), s.FontSize(sz.MonoSize), s.TextColor(tk.Deletion), s.NoShrink(true))
			}
		})
	})
	row.OnClick(func() {
		// The loader copies its aim under the lock; the click only writes.
		openFile(f.Path)
	})
}

// commitInsetSheet is the card's inner paper.
func commitInsetSheet(tk tokens.Theme, sz tokens.Metrics, body func()) {
	el := ui.Column().Style(s.Width(s.Fill), s.NoShrink(true), s.Radius(sz.SheetRadius), s.Padding(sz.ReadingInset), s.Gap(sz.XS/2))
	el.Draw(func(p *ui.Painter, r ui.Rect) {
		rr := sz.SheetRadius
		p.FillRadii(r, [4]float32{rr, rr, rr, rr}, tk.CodeBg)
	})
	el.Children(body)
}
