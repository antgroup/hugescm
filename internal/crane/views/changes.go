package views

// changes.go — the Changes list: the live filter row, the directory
// groups, and the per-row status tile with its include checkbox. The app
// owns the status snapshots, the checkbox's stable flags and the staging
// verbs; this package owns the anatomy.

import (
	"path/filepath"
	"sort"
	"strings"

	"github.com/egoist/mygo/ui"

	"github.com/antgroup/hugescm/internal/crane/chrome"
	"github.com/antgroup/hugescm/internal/crane/git"
	"github.com/antgroup/hugescm/internal/crane/tokens"
)

// ChangesParams are the list's per-frame facts.
type ChangesParams struct {
	Rows     []git.FileEntry
	Loaded   bool
	Failed   bool
	Selected string
	// Filter is bound by the input row; the host invalidates after a write.
	Filter *string
	// OpenDirs is the Changes tree's expanded folders (nil reads closed).
	OpenDirs map[string]bool
	// IncludeFlag returns the row's stable heap bool for the checkbox.
	IncludeFlag func(path string, included bool) *bool
	// List is the virtual list's place among the rows.
	List *ui.ListState
}

// ChangesHost carries the list's verbs.
type ChangesHost struct {
	RetryStatus   func()
	SetDirOpen    func(dir string, open bool)
	Invalidate    func()
	ToggleInclude func(f git.FileEntry, included bool)
	Select        func(f git.FileEntry, included bool)
	AttachMenu    func(row ui.Element, f git.FileEntry, included bool)
}

// ChangesChrome is the app-side rendering the list rides on.
type ChangesChrome struct {
	MonoFont string
}

// The list's row kinds: directory heads, files, the filtered-count row,
// the no-match note and the breathing gap between groups.
const (
	itemGap uint8 = iota
	itemDir
	itemFile
	itemMeta
	itemNote
)

// changesItem is one row of the flattened Changes list.
type changesItem struct {
	key   string
	kind  uint8
	dir   string
	open  bool
	count int
	file  git.FileEntry
}

// changesItems flattens the grouped working set into list rows.
func changesItems(rows []git.FileEntry, query string, openDirs map[string]bool) []changesItem {
	shown := rows
	if query != "" {
		shown = nil
		for _, f := range rows {
			if strings.Contains(strings.ToLower(f.Path), query) {
				shown = append(shown, f)
			}
		}
	}
	groups := map[string][]git.FileEntry{}
	var dirs []string
	for _, f := range shown {
		d := filepath.Dir(f.Path)
		if _, ok := groups[d]; !ok {
			dirs = append(dirs, d)
		}
		groups[d] = append(groups[d], f)
	}
	sort.Strings(dirs)
	var items []changesItem
	if query != "" && len(shown) == 0 {
		return append(items, changesItem{key: "note", kind: itemNote})
	}
	if query != "" {
		items = append(items, changesItem{key: "count", kind: itemMeta, count: len(shown)})
	}
	for gi, d := range dirs {
		label := d
		if label == "." {
			label = "(root)"
		}
		files := groups[d]
		// Folders stay open unless folded; a filter force-unfolds.
		open := true
		if expanded, set := openDirs[label]; set {
			open = expanded
		}
		if query != "" {
			open = true
		}
		if gi > 0 {
			items = append(items, changesItem{key: "gap:" + label, kind: itemGap})
		}
		items = append(items, changesItem{
			key: "dir:" + label, kind: itemDir, dir: label, open: open, count: len(files),
		})
		if open {
			for _, f := range files {
				items = append(items, changesItem{key: "row:" + f.Path, kind: itemFile, file: f})
			}
		}
	}
	return items
}

// ChangesBody lists the working set as directory groups with checkboxes.
func ChangesBody(c *ui.Context, p ChangesParams, h ChangesHost, ch ChangesChrome, tk tokens.Theme, sz tokens.Metrics) {
	if !p.Loaded {
		if p.Failed {
			// The banner names the error; the pane keeps the retry here.
			chrome.RetryPrompt(c, tk, sz, "Could not read the working status", "status-retry", h.RetryStatus)
			return
		}
		chrome.EmptyPrompt(c, tk, sz, "Reading status…", nil)
		return
	}
	if len(p.Rows) == 0 {
		chrome.EmptyPrompt(c, tk, sz, "No changes", nil)
		return
	}
	// The filter row: a live substring over paths; Esc clears the field.
	ui.Row(c).Shrink(0).FillWidth().Padding(sz.XS, sz.Pad, 0, sz.Pad).Children(func() {
		var in ui.Element
		chrome.InputFace(c, func() bool { return in.Focused() }, tk, sz).
			Height(sz.InputH).Shrink(0).
			Children(func() {
				in = ui.TextInput(c, p.Filter).
					Label("Filter files").Placeholder("Filter files").Fill().
					Radius(sz.RadiusS).Background(tk.Sunken).BorderWidth(0)
			})
		in.HandleInput(func(ev ui.InputEvent) bool {
			if ev.Kind == ui.InputKeyDown && ev.Key == ui.KeyEscape {
				*p.Filter = ""
				h.Invalidate()
				return true
			}
			return false
		})
	})
	// Directory groups; a filter matches paths and unfolds every group while
	// checkbox semantics stay on the unfiltered rows.
	query := strings.ToLower(strings.TrimSpace(*p.Filter))
	items := changesItems(p.Rows, query, p.OpenDirs)
	p.List.Key = func(i int) any { return items[i].key }
	ui.List(c, p.List, len(items), func(i int) {
		it := items[i]
		switch it.kind {
		case itemGap:
			ui.Spacer(c).Height(sz.Mid).Shrink(0)
		case itemNote:
			ui.Textf(c, `No file matches %q.`, strings.TrimSpace(*p.Filter)).
				FontSize(sz.BodySize).TextColor(tk.Muted).Padding(sz.Mid, sz.Pad)
		case itemMeta:
			ui.Row(c).Shrink(0).FillWidth().Padding(sz.XS, sz.Pad).Gap(sz.Gap).
				AlignItems(ui.Center).Children(func() {
				ui.Textf(c, "%d of %d files", it.count, len(p.Rows)).
					FontSize(sz.BodySize).TextColor(tk.Faint).Shrink(0)
				ui.Spacer(c).Grow(1)
				clearBtn := ui.ButtonBase(c.Key("filter-clear")).Radius(sz.RadiusS).
					Padding(sz.XS, sz.Gap).Label("Clear file filter")
				clearBtn.Children(func() {
					ui.Text(c, "Clear").FontSize(sz.BodySize).TextColor(tk.Muted)
				})
				if clearBtn.Clicked() {
					*p.Filter = ""
					h.Invalidate()
				}
			})
		case itemDir:
			// Group head: small caps with the count in the meta voice.
			tile := ui.ButtonBase(c.Key("dir " + it.dir)).
				Height(sz.RowH).FillWidth().Shrink(0).
				Radius(sz.RadiusS).Gap(sz.Gap)
			tile.Background(chrome.HoverFace(tile, tile.Hovered(), tk))
			// A FillWidth row keeps the trio on the shared content inset.
			tile.Children(func() {
				ui.Row(c).FillWidth().PaddingX(sz.Gap).Gap(sz.Gap).Children(func() {
					// Use the icon family's chevron for disclosure.
					slot := "chevron-right"
					if it.open {
						slot = "chevron-down"
					}
					chrome.IconEl(c, slot, sz.Icon, tk.Muted)
					ui.Text(c, strings.ToUpper(it.dir)).FontSize(sz.CardCaps).
						FontWeight(600).LetterSpacing(0.10 * sz.CardCaps).
						TextColor(tk.Faint).Shrink(1).MaxLines(1).MinWidth(0)
					ui.Textf(c, "%d", it.count).Font(ch.MonoFont).
						FontSize(sz.MonoSize).TextColor(tk.Faint).Shrink(0)
				})
			})
			if tile.Clicked() {
				h.SetDirOpen(it.dir, !it.open)
			}
		case itemFile:
			changeRow(c, it.file, p, h, ch, tk, sz)
		}
	}).Grow(1).MinHeight(0)
}

// changeRow renders one working-set row with its included checkbox.
func changeRow(c *ui.Context, f git.FileEntry, p ChangesParams, h ChangesHost, ch ChangesChrome, tk tokens.Theme, sz tokens.Metrics) {
	included := f.Marks != "" && f.Marks[0] != ' ' && f.Marks[0] != '?'
	selected := p.Selected == f.Path
	row := ui.ButtonBase(c.Key("row " + f.Path)).
		Height(sz.RowH).FillWidth().Shrink(0).
		Radius(sz.RadiusS).PaddingX(sz.Gap).Gap(sz.Gap).
		Label("Change " + f.Path)
	row.Background(chrome.RowFace(row, selected, tk))
	chrome.RowMark(row, selected, tk, sz)
	row.Children(func() {
		MarkTile(c, f, tk, sz)
		name, dir := f.Path, ""
		if i := strings.LastIndexByte(f.Path, '/'); i >= 0 {
			name, dir = f.Path[i+1:], f.Path[:i]
		}
		ui.Text(c, name).FontSize(sz.BodySize).
			TextColor(tk.Ink).Shrink(1).MaxLines(1).
			MinWidth(sz.RowMinVis)
		if dir != "" {
			ui.Text(c, dir).FontSize(sz.BodySize).
				TextColor(tk.Muted).Shrink(1).MaxLines(1).MinWidth(0)
		}
		ui.Spacer(c).Grow(1)
		// Bind the tab's stable flag pointer; a stack bool would alias.
		flag := p.IncludeFlag(f.Path, included)
		cb := ui.CheckboxBase(c.Key("inc "+f.Path), flag).
			Label("Include " + f.Path)
		cb.Children(func() {
			face := ui.CheckOff
			if included {
				face = ui.CheckOn
			}
			CheckFace(c, face, tk, sz)
		})
		if cb.Changed() {
			h.ToggleInclude(f, *flag)
		}
	})
	if row.Clicked() {
		h.Select(f, included)
	}
	h.AttachMenu(row, f, included)
}

// CheckFace draws the checkbox: outline off, ink plate and mark on.
func CheckFace(c *ui.Context, state ui.CheckState, tk tokens.Theme, sz tokens.Metrics) {
	face := ui.Row(c).Size(sz.Check, sz.Check).Shrink(0).Radius(sz.RadiusS).Center()
	if state == ui.CheckOff {
		face.Border(sz.HairlineW, tk.HairlineStrong)
		return
	}
	// The checked box uses ink, not accent; the glyph takes the surface.
	face.Background(tk.Ink)
	mark := "✓"
	if state == ui.CheckMixed {
		mark = "−"
	}
	face.Children(func() {
		ui.Text(c, mark).FontSize(sz.BodySize).TextColor(tk.Surface)
	})
}

// MarkTile renders the status letter on a code tile.
func MarkTile(c *ui.Context, f git.FileEntry, tk tokens.Theme, sz tokens.Metrics) {
	letter := byte(' ')
	if len(f.Marks) > 0 && f.Marks[0] != ' ' {
		letter = f.Marks[0]
	} else if len(f.Marks) > 1 && f.Marks[1] != ' ' {
		letter = f.Marks[1]
	}
	if letter == ' ' {
		ui.Spacer(c).Size(sz.Check, sz.Check).Shrink(0)
		return
	}
	color := tk.Muted
	switch letter {
	case 'A', 'C':
		color = tk.Success
	case 'D', 'T':
		color = tk.DeleText
	case 'M', 'R':
		// The accentText voice clears contrast on code tiles.
		color = tk.AccentText
	case '?':
		color = tk.Faint
	}
	ui.Row(c).Size(sz.Check, sz.Check).Shrink(0).Center().
		Background(tk.CodeBg).Radius(sz.RadiusS).
		Children(func() {
			ui.Text(c, string(letter)).FontSize(sz.BodySize).TextColor(color)
		})
}
