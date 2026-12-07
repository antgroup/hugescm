package views

// tree.go — the Files view's tree column: the flattened-row list, the
// empty/loading voices and the per-row anatomy. The app owns the lazy
// listings and the selection side effects; the rows arrive pre-flattened
// and the host carries the verbs.

import (
	"github.com/antgroup/hugescm/internal/crane/chrome"
	"github.com/antgroup/hugescm/internal/crane/i18n"
	"github.com/antgroup/hugescm/internal/crane/tokens"
	"github.com/antgroup/hugescm/internal/icons"

	"github.com/egoist/mygo/ui"
)

// TreeRow is one flattened tree row.
type TreeRow struct {
	Path, Name string
	Dir        bool
	Sparse     bool
	Level      int
	Busy       bool
	// Mark is the git status decoration: a letter on a file (A/M/D/R/C,
	// U for untracked) or the dot on a directory holding changes.
	Mark string
}

// TreeHost carries the tree's verbs and the selected path.
type TreeHost struct {
	Selected string
	// Cursor is the keyboard cursor's row: arrow keys move it, and it
	// shows the selection shelf even before the row is opened.
	Cursor  string
	Open    func(path string) bool
	SetOpen func(path string, open bool)
	WantDir func(path string)
	Select  func(path string)
	// Pin opens path as a pinned tab (the double click).
	Pin        func(path string)
	AttachMenu func(row ui.Element, path string, dir bool)
	// Chosen is the multi-row choice by path; Anchor names the row Shift
	// ranges extend from. SetChoice receives each click's folded set.
	Chosen    map[string]bool
	Anchor    string
	SetChoice func(chosen map[string]bool, anchor string)
	// Row wires one row's keyboard handling and, when the app asks for
	// it, moves the focus there. Nil leaves the row pointer-only.
	Row func(row ui.Element, path string, dir bool)
}

// TreeChrome is the app-side rendering the tree rides on.
type TreeChrome struct {
	MonoFont string
}

// TreeBody renders the lazy HEAD tree: the loading/empty voices or the
// virtual list of flattened rows.
func TreeBody(c *ui.Context, rows []TreeRow, loaded, busy bool, list *ui.ListState, h TreeHost, ch TreeChrome, tk tokens.Theme, sz tokens.Metrics) {
	// The duplicate microhead retired; the list header already names the view.
	ui.Column(c).Grow(1).MinHeight(0).FillWidth().Children(func() {
		switch {
		case busy:
			prompt(c, tk, sz, "Reading files…")
		case loaded && len(rows) == 0:
			// An unborn HEAD reads the first-commit invitation.
			prompt(c, tk, sz, "No commits yet")
		default:
			// A path is stable across expansions, so the list keeps the
			// row under the viewport where it was when a directory above
			// it opens or closes.
			list.Key = func(i int) any { return rows[i].Path }
			// Shift ranges follow the visible rows in order; the frame's
			// slice is read, not copied.
			ui.List(c, list, len(rows), func(i int) {
				treeRow(c, rows[i], rows, h, ch, tk, sz)
			}).Grow(1).MinHeight(0)
		}
	})
}

// prompt is the tree's centered empty/loading voice.
func prompt(c *ui.Context, tk tokens.Theme, sz tokens.Metrics, text string) {
	ui.Column(c).Fill().Grow(1).MinHeight(0).Center().
		Padding(sz.Mid, sz.Pad).Gap(sz.Gap).Children(func() {
		i18n.Text(c, text).FontSize(sz.BodySize).TextColor(tk.Muted).
			TextAlign(ui.Center)
	})
}

// treeMarkColor colors a status decoration: additions and untracked in
// the success voice, modifications in the text-safe accent, deletions
// and conflicts in the deletion voice, the directory dot muted.
func treeMarkColor(mark string, tk tokens.Theme) ui.Color {
	switch mark {
	case "A", "U":
		return tk.Success
	case "M", "R", "T":
		return tk.AccentText
	case "D", "C":
		return tk.Deletion
	}
	return tk.Muted
}

// treeRow renders one tree row; the folder glyph carries its open state
// and directory rows only expand.
func treeRow(c *ui.Context, r TreeRow, rows []TreeRow, h TreeHost, ch TreeChrome, tk tokens.Theme, sz tokens.Metrics) {
	// Indent one icon width per level so the glyphs share a column.
	indent := float32(r.Level) * 2 * sz.Gap
	nameVoice, icon := tk.Ink, icons.Slot(r.Path)
	if r.Sparse {
		nameVoice = tk.Muted
	}
	// Hover raises the row; the cursor, the aimed file and every chosen
	// row keep the 2px mark, so a multi-row set reads in both themes.
	sel := h.Cursor == r.Path || (!r.Dir && h.Selected == r.Path)
	chosen := h.Chosen[r.Path]
	selected := sel || chosen
	row := ui.ButtonBase(c.Key("trow " + r.Path)).
		Height(sz.RowH).FillWidth().Shrink(0).
		Radius(sz.RadiusS).PaddingX(sz.Gap).Gap(sz.Gap).
		Label(r.Name)
	row.Background(chrome.RowFace(row, selected, tk))
	chrome.RowMark(row, selected, tk, sz)
	if r.Level > 0 {
		// One hairline per ancestor level, under that ancestor's icon, so
		// the depth reads without a second colour.
		row.DrawOver(func(p *ui.Painter, rect ui.Rect) {
			for level := range r.Level {
				x := rect.X + sz.Gap + float32(level)*2*sz.Gap + sz.Icon/2
				p.Fill(ui.Rect{X: x, Y: rect.Y, W: sz.HairlineW, H: rect.H},
					tk.HairlineStrong, sz.HairlineW)
			}
		})
	}
	if r.Dir {
		row.Role(ui.RoleToggleButton).Checked(h.Open(r.Path))
	}
	row.Children(func() {
		ui.Row(c).FillWidth().AlignItems(ui.Center).Gap(sz.Gap).Children(func() {
			ui.Box(c).Width(indent).Height(sz.RowH).Shrink(0)
			// One icon slot per row kind: folder pair for dirs, type icon for files.
			slot := icon
			voice := nameVoice
			if r.Dir {
				slot = "folder-01"
				voice = tk.Muted
				if h.Open(r.Path) {
					slot = "folder-open"
				}
			}
			chrome.IconEl(c, slot, sz.Icon, voice)
			i18n.Text(c, r.Name).FontSize(sz.BodySize).
				TextColor(nameVoice).Shrink(1).MaxLines(1).MinWidth(sz.RowMinVis)
			if r.Sparse {
				// The sparse mark is data in the meta voice, not a second name.
				i18n.Text(c, "sparse").Font(ch.MonoFont).FontSize(sz.MonoSize).
					TextColor(tk.Faint).Shrink(0)
			}
			if r.Busy {
				i18n.Text(c, "···").FontSize(sz.BodySize).TextColor(tk.Faint).Shrink(0)
			}
			ui.Spacer(c).Grow(1)
			if r.Mark != "" {
				// The status decoration rides the row's far edge in the
				// meta voice: a letter for files, a dot for directories.
				i18n.Text(c, r.Mark).Font(ch.MonoFont).FontSize(sz.MonoSize).
					TextColor(treeMarkColor(r.Mark, tk)).Shrink(0)
			}
		})
	})
	if h.Row != nil {
		h.Row(row, r.Path, r.Dir)
	}
	if row.RightClicked() && h.SetChoice != nil && !chosen {
		// A context menu outside the choice acts on the row clicked alone,
		// as Finder does; the menu reads the choice after this reset.
		h.SetChoice(map[string]bool{r.Path: true}, r.Path)
	}
	// The menu attaches after the choice settles, so its verbs read the
	// set the click just built.
	h.AttachMenu(row, r.Path, r.Dir)
	if !r.Dir && row.DoubleClicked() && h.Pin != nil {
		// The double click re-activates the file's tab (the first click
		// already opened it, so the second need not select again).
		h.Pin(r.Path)
		return
	}
	if row.Clicked() {
		mods := row.ClickModifiers()
		switch {
		case mods&(ui.Ctrl|ui.Super) != 0 && h.SetChoice != nil:
			// Toggle the row; keep choices a collapsed directory hides.
			next := map[string]bool{}
			for path, on := range h.Chosen {
				if on {
					next[path] = true
				}
			}
			if next[r.Path] {
				delete(next, r.Path)
			} else {
				next[r.Path] = true
			}
			h.SetChoice(next, r.Path)
		case mods&ui.Shift != 0 && h.Anchor != "" && h.SetChoice != nil:
			h.SetChoice(treeRange(rows, h.Anchor, r.Path), h.Anchor)
		default:
			if h.SetChoice != nil {
				h.SetChoice(map[string]bool{r.Path: true}, r.Path)
			}
			if r.Dir {
				open := !h.Open(r.Path)
				h.SetOpen(r.Path, open)
				if open {
					h.WantDir(r.Path) // first expansion asks for the listing
				}
			} else {
				h.Select(r.Path)
			}
		}
	}
}

// treeRange folds a Shift click into the choice: every visible row from
// the anchor to the clicked row, inclusive. A stale anchor falls back to
// the clicked row alone.
func treeRange(rows []TreeRow, anchor, path string) map[string]bool {
	lo, hi := -1, -1
	for i := range rows {
		if rows[i].Path == anchor {
			lo = i
		}
		if rows[i].Path == path {
			hi = i
		}
	}
	if lo < 0 || hi < 0 {
		return map[string]bool{path: true}
	}
	if lo > hi {
		lo, hi = hi, lo
	}
	next := make(map[string]bool, hi-lo+1)
	for _, r := range rows[lo : hi+1] {
		next[r.Path] = true
	}
	return next
}
