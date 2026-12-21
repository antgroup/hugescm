package views

// tree.go — the Files view's tree column: the flattened-row list, the
// empty/loading voices and the per-row anatomy. The app owns the lazy
// listings and the selection side effects; the rows arrive pre-flattened
// and the host carries the verbs.

import (
	"github.com/antgroup/hugescm/internal/serow/chrome"
	"github.com/antgroup/hugescm/internal/serow/i18n"
	"github.com/antgroup/hugescm/internal/serow/tokens"

	s "github.com/egoist/mygo/style"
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
	Pin func(path string)
	// Focus says a click landed on the row: the tab keeps the keyboard
	// cursor there, so the frame the click rebuilds puts the focus back.
	Focus func(path string)
	// FocusChanged hears the focus enter and leave the row: the tab
	// remembers which row holds the keyboard, so a remade view gives it
	// back.
	FocusChanged func(path string, on bool)
	AttachMenu   func(row ui.Element, path string, dir bool)
	// Chosen is the multi-row choice by path; Anchor names the row Shift
	// ranges extend from. Both are signals: choosing rows repaints them
	// and leaves the page standing.
	Chosen    *ui.Set[string]
	Anchor    *ui.Signal[string]
	SetChoice func(chosen map[string]bool, anchor string)
	// Mark returns a row's status decoration (a letter on a file, a dot on
	// a directory holding a change). It reads a signal, so a landing
	// repaints the mark in place instead of remaking the row.
	Mark func(path string, dir bool) string
	// SetMenuChoice is SetChoice for a right-click outside the choice:
	// the set changes without remaking the view, whose rebuild would take
	// the drawn menu down as it opens.
	SetMenuChoice func(chosen map[string]bool, anchor string)
	// Row wires one row's keyboard handling and, when the app asks for
	// it, moves the focus there. Nil leaves the row pointer-only.
	Row func(row ui.Element, path string, dir bool)
	// Scroll keeps the list's offset across page rebuilds and sessions.
	Scroll *ui.ScrollState
}

// TreeChrome is the app-side rendering the tree rides on.
type TreeChrome struct {
	MonoFont string
}

// TreeBody renders the lazy HEAD tree: the loading/empty voices or the
// virtual list of flattened rows.
func TreeBody(rows []TreeRow, loaded, busy bool, h TreeHost, ch TreeChrome, tk tokens.Theme, sz tokens.Metrics) {
	// The duplicate microhead retired; the list header already names the view.
	ui.Column().Style(s.Grow(1), s.MinHeight(0), s.Width(s.Fill)).Children(func() {
		switch {
		case busy:
			prompt(tk, sz, "Reading files…")
		case loaded && len(rows) == 0:
			// An unborn HEAD reads the first-commit invitation.
			prompt(tk, sz, "No commits yet")
		default:
			// A path is stable across expansions, so the list keeps the
			// row under the viewport where it was when a directory above
			// it opens or closes.
			// Shift ranges follow the visible rows in order; the frame's
			// slice is read, not copied.
			ui.List(rows, func(r TreeRow) string { return r.Path }, func(r TreeRow, lr ui.ListRow) {
				treeRow(r, rows, h, ch, tk, sz)
			}).RowHeight(sz.RowH).KeepOffset(true).TrackScroll(h.Scroll).Style(s.Grow(1), s.MinHeight(0))
		}
	})
}

// prompt is the tree's centered empty/loading voice.
func prompt(tk tokens.Theme, sz tokens.Metrics, text string) {
	ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill), s.Grow(1), s.MinHeight(0), s.Align(s.Center), s.Justify(s.Center), s.Padding(sz.Mid, sz.Pad), s.Gap(sz.Gap)).Children(func() {
		i18n.Text(text).Style(s.FontSize(sz.BodySize), s.TextColor(tk.Muted), s.TextAlign(s.Center))
	})
}

// treeMarkColor colors a status decoration: additions and untracked in
// the success voice, modifications in the text-safe accent, deletions
// and conflicts in the deletion voice, the directory dot muted.
func treeMarkColor(mark string, tk tokens.Theme) s.Color {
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

// markOf returns one row's status-mark reader, bound to the tab's signal.
func markOf(h TreeHost, r TreeRow) func() string {
	return func() string {
		if h.Mark == nil {
			return ""
		}
		return h.Mark(r.Path, r.Dir)
	}
}

// treeRow renders one tree row; the folder glyph carries its open state
// and directory rows only expand.
func treeRow(r TreeRow, rows []TreeRow, h TreeHost, ch TreeChrome, tk tokens.Theme, sz tokens.Metrics) {
	// Indent one icon width per level so the glyphs share a column.
	indent := float32(r.Level) * 2 * sz.Gap
	nameVoice := tk.Ink
	if r.Sparse {
		nameVoice = tk.Muted
	}
	// Hover raises the row; the cursor, the aimed file and every chosen
	// row keep the 2px mark, so a multi-row set reads in both themes.
	sel := h.Cursor == r.Path || (!r.Dir && h.Selected == r.Path)
	chosen := h.Chosen.PeekHas(r.Path)
	// The choice is a signal: a modified click repaints this row's face and
	// mark while the tree stands, so a menu opening over it is not torn down.
	choice := ui.NewMemo(func() bool { return h.Chosen.Has(r.Path) })
	row := ui.ButtonBase().Key("trow "+r.Path).
		Style(s.Height(sz.RowH), s.Width(s.Fill), s.NoShrink(true), s.Radius(sz.RadiusS), s.Padding(0, sz.Gap, 0, sz.Gap), s.Gap(sz.Gap)).
		Label(r.Name)
	row.Style(s.Dynamic(func() s.Attr { return chrome.RowFace(tk, sel || choice.Get()) }))
	chrome.RowMarkBound(row, func() bool { return sel || choice.Peek() }, tk, sz)
	if r.Level > 0 {
		treeRowDepthLines(row, r.Level, tk, sz)
	}
	if r.Dir {
		row.Role(ui.RoleToggleButton).Checked(h.Open(r.Path))
	}
	row.Children(func() { treeRowContent(r, h, ch, tk, sz, indent, nameVoice) })
	if h.Row != nil {
		h.Row(row, r.Path, r.Dir)
	}
	treeRowBind(row, r, rows, h, chosen)
}

// treeRowDepthLines draws one hairline per ancestor level, under that
// ancestor's icon, so the depth reads without a second colour.
func treeRowDepthLines(row ui.Element, level int, tk tokens.Theme, sz tokens.Metrics) {
	row.DrawOver(func(p *ui.Painter, rect ui.Rect) {
		for l := range level {
			x := rect.X + sz.Gap + float32(l)*2*sz.Gap + sz.Icon/2
			p.Fill(ui.Rect{X: x, Y: rect.Y, W: sz.HairlineW, H: rect.H},
				tk.HairlineStrong, sz.HairlineW)
		}
	})
}

// treeRowContent is the row's inline face: indent, glyph, name and the
// status decoration bound to the mark signal.
func treeRowContent(r TreeRow, h TreeHost, ch TreeChrome, tk tokens.Theme, sz tokens.Metrics, indent float32, nameVoice s.Color) {
	ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(sz.Gap)).Children(func() {
		ui.Box().Style(s.Width(indent), s.Height(sz.RowH), s.NoShrink(true))
		// Dirs keep the hugeicons pair; files take their colored type
		// glyph (falling back to the mono slot).
		if r.Dir {
			slot := "folder-01"
			if h.Open(r.Path) {
				slot = "folder-open"
			}
			chrome.IconEl(slot, sz.Icon, tk.Muted)
		} else {
			chrome.FileIconEl(r.Path, tk.Dark, sz.Icon, nameVoice)
		}
		ui.Text(r.Name).Style(s.FontSize(sz.BodySize), s.TextColor(nameVoice), s.Shrink(1), s.MaxLines(1), s.MinWidth(sz.RowMinVis))
		if r.Sparse {
			// The sparse mark is data in the meta voice, not a second name.
			i18n.Text("sparse").Style(s.Font(ch.MonoFont), s.FontSize(sz.MonoSize), s.TextColor(tk.Faint), s.NoShrink(true))
		}
		if r.Busy {
			i18n.Text("···").Style(s.FontSize(sz.BodySize), s.TextColor(tk.Faint), s.NoShrink(true))
		}
		ui.Spacer().Style(s.Grow(1))
		// The status decoration rides the row's far edge in the meta
		// voice: a letter for files, a dot for directories. It reads the
		// tab's mark signal, so a status landing repaints it in place
		// rather than remaking the row under the pointer.
		mark := markOf(h, r)
		ui.Text(mark).Style(s.Font(ch.MonoFont), s.FontSize(sz.MonoSize),
			s.TextColor(func() s.Color { return treeMarkColor(mark(), tk) }), s.NoShrink(true))
	})
}

// treeRowBind attaches the row's pointer, menu and click verbs.
func treeRowBind(row ui.Element, r TreeRow, rows []TreeRow, h TreeHost, chosen bool) {
	row.OnPointer(func(ev ui.PointerEvent) {
		set := h.SetMenuChoice
		if set == nil {
			set = h.SetChoice
		}
		if ev.Kind == ui.PointerPress && ev.Button == 1 && set != nil && !chosen {
			// A context menu outside the choice acts on the row clicked alone,
			// as Finder does; the menu reads the choice after this reset.
			set(map[string]bool{r.Path: true}, r.Path)
		}
	})
	// The menu attaches after the choice settles, so its verbs read the
	// set the click just built.
	h.AttachMenu(row, r.Path, r.Dir)
	if !r.Dir && h.Pin != nil {
		row.OnPointer(func(ev ui.PointerEvent) {
			if ev.Kind == ui.PointerPress && ev.Clicks == 2 {
				// The double click re-activates the file's tab (the first click
				// already opened it, so the second need not select again).
				h.Pin(r.Path)
			}
		})
	}
	if h.FocusChanged != nil {
		row.OnFocus(func(on bool) { h.FocusChanged(r.Path, on) })
	}
	row.OnClick(func() { treeRowClick(r, rows, h) })
}

// treeRowClick handles a row click: modified clicks shape the choice,
// plain clicks toggle directories or select files.
func treeRowClick(r TreeRow, rows []TreeRow, h TreeHost) {
	if h.Focus != nil {
		h.Focus(r.Path)
	}
	mods := ui.Current().Modifiers()
	switch {
	case mods&(ui.Ctrl|ui.Super) != 0 && h.SetChoice != nil:
		// Toggle the row; keep choices a collapsed directory hides.
		next := map[string]bool{}
		for _, path := range h.Chosen.PeekKeys() {
			next[path] = true
		}
		if next[r.Path] {
			delete(next, r.Path)
		} else {
			next[r.Path] = true
		}
		h.SetChoice(next, r.Path)
		// VS Code's open: a modified click still opens (or re-activates)
		// the file's tab; the choice set is what the batch verbs read.
		if !r.Dir && h.Select != nil {
			h.Select(r.Path)
		}
	case mods&ui.Shift != 0 && h.Anchor != nil && h.Anchor.Peek() != "" && h.SetChoice != nil:
		h.SetChoice(treeRange(rows, h.Anchor.Peek(), r.Path), h.Anchor.Peek())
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
