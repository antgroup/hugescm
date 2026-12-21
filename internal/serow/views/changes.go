package views

// changes.go — the Changes list: the live filter row, the directory
// groups, and the per-row status tile with its include checkbox. The app
// owns the status snapshots, the checkbox's stable flags and the staging
// verbs; this package owns the anatomy.

import (
	"path/filepath"
	"sort"
	"strings"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"github.com/antgroup/hugescm/internal/serow/chrome"
	"github.com/antgroup/hugescm/internal/serow/git"
	"github.com/antgroup/hugescm/internal/serow/i18n"
	"github.com/antgroup/hugescm/internal/serow/tokens"
)

// ChangesParams are the list's per-frame facts.
type ChangesParams struct {
	Rows []git.FileEntry
	// RowsOut is the list's live source: a status landing republishes it
	// and the rows move without the page remaking.
	RowsOut  func() []git.FileEntry
	Loaded   bool
	Failed   bool
	Busy     *ui.Signal[bool] // a status read is in flight; the pane offers cancel
	Selected string
	// Filter is bound by the input row; the host invalidates after a write.
	Filter *ui.Signal[string]
	// OpenDirs is the Changes tree's expanded folders (an untouched folder
	// reads open; only an explicit false folds it).
	OpenDirs map[string]bool
	// Tree nests the folders; Sort orders files inside one folder
	// (0 path, 1 name, 2 status).
	Tree bool
	Sort ChangeSort
	// IncludeFlag returns the row's stable heap bool for the checkbox.
	IncludeFlag func(path string, included bool) *ui.Signal[bool]
	// Scroll keeps the list's offset across page rebuilds and sessions.
	Scroll *ui.ScrollState
	// Chosen is the multi-row choice by path; Anchor names the row Shift
	// extends from. Both are signals: a modified click repaints the chosen
	// rows and leaves the page standing.
	Chosen *ui.Set[string]
	Anchor *ui.Signal[string]
}

// ChangesHost carries the list's verbs.
type ChangesHost struct {
	RetryStatus   func()
	CancelStatus  func()
	SetDirOpen    func(dir string, open bool)
	Invalidate    func()
	ToggleInclude func(f git.FileEntry, included bool)
	Select        func(f git.FileEntry, included bool)
	AttachMenu    func(row ui.Element, f git.FileEntry, included bool)
	// AttachDirMenu gives a directory group its folder-wide verbs.
	AttachDirMenu func(row ui.Element, dir string, files []git.FileEntry)
	// The row-hover verbs: one file's discard, a folder's stage/unstage
	// and discard.
	Discard           func(f git.FileEntry)
	SetFolderIncluded func(files []git.FileEntry, included bool)
	DiscardFolder     func(dir string, files []git.FileEntry)
}

// ChangesChrome is the app-side rendering the list rides on.
type ChangesChrome struct {
	MonoFont string
}

// ChangeSort orders files inside one folder.
type ChangeSort uint8

const (
	SortByPath ChangeSort = iota
	SortByName
	SortByStatus
)

// changesItemKind is one row kind: directory head, file, filtered-count
// row, no-match note or the breathing gap between groups.
type changesItemKind uint8

const (
	itemGap changesItemKind = iota
	itemDir
	itemFile
	itemMeta
	itemNote
)

// changesItem is one row of the flattened Changes list.
type changesItem struct {
	key   string
	kind  changesItemKind
	dir   string // the open/closed map's key
	name  string // the folder's display name
	depth int    // tree nesting level
	open  bool
	count int
	total int // the unfiltered row count, for the filtered-count row
	file  git.FileEntry
	files []git.FileEntry // a directory group's rows (the whole subtree)
}

// changesRowKey is the list key of one file row. The list's own choice
// stays off; the app keys its multi-row set by path.
func changesRowKey(path string) string { return "row:" + path }

// changesItems flattens the working set into list rows: a nested folder
// tree by default, or the older directory groups when tree is false.
func changesItems(rows []git.FileEntry, query string, openDirs map[string]bool, tree bool, sortMode ChangeSort) []changesItem {
	shown := rows
	if query != "" {
		shown = nil
		for _, f := range rows {
			if strings.Contains(strings.ToLower(f.Path), query) {
				shown = append(shown, f)
			}
		}
	}
	if query != "" && len(shown) == 0 {
		return []changesItem{{key: "note", kind: itemNote}}
	}
	var items []changesItem
	if query != "" {
		items = append(items, changesItem{key: "count", kind: itemMeta, count: len(shown), total: len(rows)})
	}
	if tree {
		return append(items, treeChangesItems(shown, query, openDirs, sortMode)...)
	}
	return append(items, flatChangesItems(shown, query, openDirs, sortMode)...)
}

// openDirKey is the expanded-folders key for one directory path.
func openDirKey(dir string) string {
	if dir == "." || dir == "" {
		return "(root)"
	}
	return dir
}

// changesDirOpen reads a folder's state; the untouched default is open,
// and a filter force-unfolds.
func changesDirOpen(openDirs map[string]bool, dir, query string) bool {
	if query != "" {
		return true
	}
	if openDirs != nil {
		if open, set := openDirs[openDirKey(dir)]; set {
			return open
		}
	}
	return true
}

// flatChangesItems is the directory-group form: one header per parent
// directory, file rows naming their parent beside the name.
func flatChangesItems(shown []git.FileEntry, query string, openDirs map[string]bool, sortMode ChangeSort) []changesItem {
	groups := map[string][]git.FileEntry{}
	var dirs []string
	for _, f := range shown {
		d := filepath.Dir(f.Path)
		if _, ok := groups[d]; !ok {
			dirs = append(dirs, d)
		}
		groups[d] = append(groups[d], f)
	}
	sort.Slice(dirs, func(i, j int) bool { return lessFold(dirs[i], dirs[j]) })
	var items []changesItem
	for gi, d := range dirs {
		label := d
		key := d
		if d == "." {
			label, key = "(root)", "(root)"
		}
		files := append([]git.FileEntry(nil), groups[d]...)
		sortChangesFiles(files, sortMode)
		open := changesDirOpen(openDirs, d, query)
		if gi > 0 {
			items = append(items, changesItem{key: "gap:" + label, kind: itemGap})
		}
		items = append(items, changesItem{
			key: "dir:" + label, kind: itemDir, dir: key, name: label, open: open, count: len(files), files: files,
		})
		if open {
			for _, f := range files {
				items = append(items, changesItem{key: changesRowKey(f.Path), kind: itemFile, file: f})
			}
		}
	}
	return items
}

// changesDirNode is one directory of the nested tree.
type changesDirNode struct {
	name     string
	path     string
	children map[string]*changesDirNode
	files    []git.FileEntry
	all      []git.FileEntry // every file under this directory
}

// treeChangesItems is the nested form: folders nest by path depth, a
// single-child chain stays as separate levels, and a root group holds
// the repository's top-level files.
func treeChangesItems(shown []git.FileEntry, query string, openDirs map[string]bool, sortMode ChangeSort) []changesItem {
	root := &changesDirNode{path: ".", children: map[string]*changesDirNode{}}
	for _, f := range shown {
		parts := strings.Split(f.Path, "/")
		node := root
		for _, seg := range parts[:max(0, len(parts)-1)] {
			child := node.children[seg]
			if child == nil {
				path := seg
				if node.path != "." {
					path = node.path + "/" + seg
				}
				child = &changesDirNode{name: seg, path: path, children: map[string]*changesDirNode{}}
				node.children[seg] = child
			}
			node = child
		}
		node.files = append(node.files, f)
	}
	var collect func(*changesDirNode) []git.FileEntry
	collect = func(n *changesDirNode) []git.FileEntry {
		all := append([]git.FileEntry(nil), n.files...)
		for _, child := range n.children {
			all = append(all, collect(child)...)
		}
		n.all = all
		return all
	}
	collect(root)

	var items []changesItem
	sortChangesFiles(root.files, sortMode)
	if len(root.files) > 0 {
		open := changesDirOpen(openDirs, ".", query)
		items = append(items, changesItem{
			key: "dir:(root)", kind: itemDir, dir: "(root)", name: "(root)", open: open,
			count: len(root.files), files: root.files,
		})
		if open {
			for _, f := range root.files {
				items = append(items, changesItem{key: changesRowKey(f.Path), kind: itemFile, file: f})
			}
		}
	}

	var walk func(n *changesDirNode, depth int)
	walk = func(n *changesDirNode, depth int) {
		names := make([]string, 0, len(n.children))
		for name := range n.children {
			names = append(names, name)
		}
		sort.Slice(names, func(i, j int) bool { return lessFold(names[i], names[j]) })
		for _, name := range names {
			child := n.children[name]
			open := changesDirOpen(openDirs, child.path, query)
			if depth == 0 && len(items) > 0 {
				items = append(items, changesItem{key: "gap:" + child.path, kind: itemGap})
			}
			items = append(items, changesItem{
				key: "dir:" + child.path, kind: itemDir, dir: child.path, name: child.name,
				depth: depth, open: open, count: len(child.all), files: child.all,
			})
			if open {
				// Folder rows lead their files at each level, as an
				// explorer tree does.
				walk(child, depth+1)
				files := append([]git.FileEntry(nil), child.files...)
				sortChangesFiles(files, sortMode)
				for _, f := range files {
					items = append(items, changesItem{key: changesRowKey(f.Path), kind: itemFile, depth: depth + 1, file: f})
				}
			}
		}
	}
	walk(root, 0)
	return items
}

// lessFold orders names case-insensitively, with the raw spelling as the
// tie-break so two names that differ only in case keep a stable order.
func lessFold(a, b string) bool {
	la, lb := strings.ToLower(a), strings.ToLower(b)
	if la != lb {
		return la < lb
	}
	return a < b
}

// sortChangesFiles applies the list's order inside one folder.
func sortChangesFiles(files []git.FileEntry, mode ChangeSort) {
	sort.SliceStable(files, func(i, j int) bool {
		a, b := files[i], files[j]
		switch mode {
		case SortByName:
			if c := strings.Compare(strings.ToLower(filepath.Base(a.Path)), strings.ToLower(filepath.Base(b.Path))); c != 0 {
				return c < 0
			}
		case SortByStatus:
			if c := strings.Compare(statusLetter(a), statusLetter(b)); c != 0 {
				return c < 0
			}
		default: // SortByPath
			if c := strings.Compare(strings.ToLower(a.Path), strings.ToLower(b.Path)); c != 0 {
				return c < 0
			}
		}
		return a.Path < b.Path
	})
}

// statusLetter is a row's first non-blank status mark for sorting.
func statusLetter(f git.FileEntry) string {
	for _, c := range f.Marks {
		if c != ' ' {
			return string(c)
		}
	}
	return " "
}

// ChangesBody lists the working set as directory groups with checkboxes.
func ChangesBody(p ChangesParams, h ChangesHost, ch ChangesChrome, tk tokens.Theme, sz tokens.Metrics) {
	if !p.Loaded {
		if p.Failed {
			// The banner names the error; the pane keeps the retry here.
			chrome.RetryPrompt(tk, sz, "Could not read the working status", "status-retry", h.RetryStatus)
			return
		}
		var cancel func()
		if p.Busy.Peek() && h.CancelStatus != nil {
			cancel = func() { statusCancelButton(tk, sz, h.CancelStatus) }
		}
		chrome.EmptyPrompt(tk, sz, "Reading status…", cancel)
		return
	}
	if len(p.Rows) == 0 {
		chrome.EmptyPrompt(tk, sz, "No changes", nil)
		return
	}
	changesFilterRow(p, h, tk, sz)
	// Directory groups; a filter matches paths and unfolds every group while
	// checkbox semantics stay on the unfiltered rows. The list follows the
	// live row source, so a status refresh regroups in place.
	itemsOf := func() []changesItem {
		q := strings.ToLower(strings.TrimSpace(p.Filter.Get()))
		return changesItems(p.RowsOut(), q, p.OpenDirs, p.Tree, p.Sort)
	}
	// The visible file rows in order: Shift ranges follow the list's
	// current rows, read at click time so a refresh is never stale there.
	order := func() []string {
		items := itemsOf()
		out := make([]string, 0, len(items))
		for _, it := range items {
			if it.kind == itemFile {
				out = append(out, it.file.Path)
			}
		}
		return out
	}
	lst := ui.List(itemsOf, func(it changesItem) string { return it.key }, func(it changesItem, lr ui.ListRow) {
		changesItemRow(it, order, p, h, ch, tk, sz)
	})
	// Directory heads are section headers: the group pins while its files
	// scroll under it. Everything that is not a file is excluded.
	lst.Header(func(it changesItem) bool { return it.kind != itemFile })
	lst.TrackScroll(p.Scroll).Style(s.Grow(1), s.MinHeight(0))
}

// changesFilterRow draws the live path filter and the refreshing note.
func changesFilterRow(p ChangesParams, h ChangesHost, tk tokens.Theme, sz tokens.Metrics) {
	// The filter row: a live substring over paths; Esc clears the field.
	ui.Row().Style(s.NoShrink(true), s.Width(s.Fill), s.Padding(sz.XS, sz.Pad, 0, sz.Pad)).Children(func() {
		var in ui.Element
		chrome.InputFace(tk, sz, func() bool { return in.Focused() }).
			Style(s.Height(sz.InputH), s.Grow(1), s.MinWidth(0)).
			Children(func() {
				in = ui.TextInput(p.Filter).
					Placeholder(i18n.T("Filter files")).Label("Filter files").Style(s.Width(s.Fill), s.Height(s.Fill), s.Radius(sz.RadiusS), s.Background(tk.Sunken), s.BorderWidth(0))
			})
		in.OnKey(func(ev ui.KeyEvent) bool {
			if ev.Key == ui.KeyEscape {
				p.Filter.Set("")
				h.Invalidate()
				return true
			}
			return false
		})
		ui.Dynamic(func() {
			if !p.Busy.Get() || h.CancelStatus == nil {
				return
			}
			i18n.Text("REFRESHING").Style(s.FontSize(sz.CapsSize), s.LetterSpacing(sz.LetterSpace), s.TextColor(tk.Faint), s.NoShrink(true))
			ui.Box().Style(s.Width(sz.XS), s.NoShrink(true))
			statusCancelButton(tk, sz, h.CancelStatus)
		})
	})
}

// changesItemRow renders one Changes list item: gap, note, count line,
// directory group head or file row.
func changesItemRow(it changesItem, order func() []string, p ChangesParams, h ChangesHost, ch ChangesChrome, tk tokens.Theme, sz tokens.Metrics) {
	switch it.kind {
	case itemGap:
		ui.Spacer().Style(s.Height(sz.Mid), s.NoShrink(true))
	case itemNote:
		i18n.Textf(`No file matches %q.`, strings.TrimSpace(p.Filter.Peek())).Style(s.FontSize(sz.BodySize), s.TextColor(tk.Muted), s.Padding(sz.Mid, sz.Pad))
	case itemMeta:
		ui.Row().Style(s.NoShrink(true), s.Width(s.Fill), s.Padding(sz.XS, sz.Pad), s.Gap(sz.Gap), s.Align(s.Center)).Children(func() {
			i18n.Textf("%d of %d files", it.count, it.total).Style(s.FontSize(sz.BodySize), s.TextColor(tk.Faint), s.NoShrink(true))
			ui.Spacer().Style(s.Grow(1))
			clearBtn := ui.ButtonBase().Key("filter-clear").Style(s.Radius(sz.RadiusS), s.Padding(sz.XS, sz.Gap)).Label(i18n.T("Clear file filter"))
			clearBtn.Children(func() {
				i18n.Text("Clear").Style(s.FontSize(sz.BodySize), s.TextColor(tk.Muted))
			})
			clearBtn.OnClick(func() {
				p.Filter.Set("")
				h.Invalidate()
			})
		})
	case itemDir:
		// Group head: small caps with the count in the meta voice. The
		// face is opaque: a pinned head must cover the rows under it.
		tile := ui.ButtonBase().Key("dir "+it.dir).
			Style(s.Height(sz.RowH), s.Width(s.Fill), s.NoShrink(true), s.Radius(sz.RadiusS), s.Gap(sz.Gap))
		tile.Style(s.Background(tk.Surface), s.Hover(s.Background(tk.Sunken2)))
		if it.depth > 0 {
			// One hairline per ancestor level, so the nesting reads
			// without a second colour.
			tile.DrawOver(func(p *ui.Painter, rect ui.Rect) {
				for level := range it.depth {
					x := rect.X + sz.Gap + float32(level)*2*sz.Gap + sz.Icon/2
					p.Fill(ui.Rect{X: x, Y: rect.Y, W: sz.HairlineW, H: rect.H},
						tk.HairlineStrong, sz.HairlineW)
				}
			})
		}
		// A FillWidth row keeps the trio on the shared content inset.
		tile.Children(func() {
			ui.Row().Style(s.Width(s.Fill), s.Padding(0, sz.Gap, 0, sz.Gap), s.Gap(sz.Gap)).Children(func() {
				if it.depth > 0 {
					ui.Box().Style(s.Width(float32(it.depth)*2*sz.Gap), s.Height(sz.RowH), s.NoShrink(true))
				}
				// Use the icon family's chevron for disclosure.
				slot := "chevron-right"
				if it.open {
					slot = "chevron-down"
				}
				chrome.IconEl(slot, sz.Icon, tk.Muted)
				i18n.Text(strings.ToUpper(i18n.T(it.name))).Style(s.FontSize(sz.CardCaps), s.FontWeight(600), s.LetterSpacing(0.10*sz.CardCaps), s.TextColor(tk.Faint), s.Shrink(1), s.MaxLines(1), s.MinWidth(0))
				ui.Spacer().Style(s.Grow(1))
				tileHover := ui.NewSignal(false)
				tile.OnHover(tileHover.Set)
				ui.Show(tileHover.Get, func() {
					folderHoverActions(it, h, tk, sz)
				})
				i18n.Textf("%d", it.count).Style(s.Font(ch.MonoFont), s.FontSize(sz.MonoSize), s.TextColor(tk.Faint), s.NoShrink(true))
			})
		})
		tile.OnClick(func() {
			h.SetDirOpen(it.dir, !it.open)
		})
		if h.AttachDirMenu != nil {
			h.AttachDirMenu(tile, it.dir, it.files)
		}
	case itemFile:
		changeRow(it.file, it.depth, order, p, h, ch, tk, sz)
	}
}

// changeRow renders one working-set row with its included checkbox.
func changeRow(f git.FileEntry, depth int, order func() []string, p ChangesParams, h ChangesHost, ch ChangesChrome, tk tokens.Theme, sz tokens.Metrics) {
	// An unmerged path has no index version to include; its resolver
	// stages it.
	included := f.Marks != "" && f.Marks[0] != ' ' && f.Marks[0] != '?' && !git.UnmergedMarks(f.Marks)
	chosen := p.Chosen.PeekHas(f.Path)
	selected := chosen || p.Selected == f.Path
	// The choice is a signal: a modified click repaints this row's face and
	// mark without remaking the page.
	choice := ui.NewMemo(func() bool { return p.Chosen.Has(f.Path) || p.Selected == f.Path })
	row := ui.ButtonBase().Key("row "+f.Path).
		Style(s.Height(sz.RowH), s.Width(s.Fill), s.NoShrink(true), s.Radius(sz.RadiusS), s.Padding(0, sz.Gap, 0, sz.Gap), s.Gap(sz.Gap)).
		Label(i18n.T("Change ") + f.Path)
	row.Style(s.Dynamic(func() s.Attr { return chrome.RowFace(tk, choice.Get()) }))
	chrome.RowMarkBound(row, choice.Peek, tk, sz)
	row.Children(func() {
		if depth > 0 {
			ui.Box().Style(s.Width(float32(depth)*2*sz.Gap), s.Height(sz.RowH), s.NoShrink(true))
		}
		MarkTile(f, tk, sz)
		name, dir := f.Path, ""
		if i := strings.LastIndexByte(f.Path, '/'); i >= 0 {
			name, dir = f.Path[i+1:], f.Path[:i]
		}
		ui.Text(name).Style(s.FontSize(sz.BodySize), s.TextColor(tk.Ink), s.Shrink(1), s.MaxLines(1), s.MinWidth(sz.RowMinVis))
		// The flat form names the parent beside the file; the tree's
		// indentation already says where the file sits.
		if !p.Tree && dir != "" {
			ui.Text(dir).Style(s.FontSize(sz.BodySize), s.TextColor(tk.Muted), s.Shrink(1), s.MaxLines(1), s.MinWidth(0))
		}
		ui.Spacer().Style(s.Grow(1))
		rowHover := ui.NewSignal(selected)
		row.OnHover(func(in bool) { rowHover.Set(in || selected || p.Chosen.PeekHas(f.Path)) })
		ui.Show(rowHover.Get, func() {
			fileHoverActions(f, included, h, tk, sz)
		})
		// Bind the tab's stable flag pointer; a stack bool would alias.
		flag := p.IncludeFlag(f.Path, included)
		cb := ui.CheckboxBase(flag).Key("inc " + f.Path).
			Label(i18n.T("Include ") + f.Path)
		cb.Children(func() {
			face := ui.CheckOff
			if included {
				face = ui.CheckOn
			}
			CheckFace(face, tk, sz)
		})
		cb.OnChange(func() {
			h.ToggleInclude(f, flag.Get())
		})
	})
	row.OnPointer(func(ev ui.PointerEvent) {
		if p.Chosen == nil || p.Anchor == nil {
			return
		}
		if ev.Kind == ui.PointerPress && ev.Button == 1 && !chosen {
			// A context menu outside the choice acts on the row clicked alone,
			// as Finder does. The set and anchor are signals: no rebuild tears
			// the drawn menu down as it opens.
			p.Chosen.Replace(f.Path)
			p.Anchor.Set(f.Path)
		}
	})
	row.OnClick(func() {
		mods := ui.Current().Modifiers()
		applyChangeChoice(p, f, mods, order())
		// Only a plain click aims the diff; a modified click builds the set.
		if mods&(ui.Ctrl|ui.Super|ui.Shift) == 0 {
			h.Select(f, included)
		}
	})
	h.AttachMenu(row, f, included)
}

// applyChangeChoice folds one click into the multi-row choice: plain
// picks the row, Ctrl/Cmd toggles it, Shift extends from the anchor over
// the visible file order. The set is a signal, so the rows it changed
// repaint while the page stands still.
func applyChangeChoice(p ChangesParams, f git.FileEntry, mods ui.Modifiers, order []string) {
	if p.Chosen == nil || p.Anchor == nil {
		return
	}
	switch {
	case mods&(ui.Ctrl|ui.Super) != 0:
		// Keep choices a filter hides: only the clicked row toggles.
		p.Chosen.Toggle(f.Path)
		p.Anchor.Set(f.Path)
	case mods&ui.Shift != 0 && p.Anchor.Peek() != "":
		anchor := p.Anchor.Peek()
		lo, hi := -1, -1
		for i, path := range order {
			if path == anchor {
				lo = i
			}
			if path == f.Path {
				hi = i
			}
		}
		if lo < 0 || hi < 0 {
			p.Chosen.Replace(f.Path)
			p.Anchor.Set(f.Path)
			return
		}
		if lo > hi {
			lo, hi = hi, lo
		}
		p.Chosen.Replace(order[lo : hi+1]...)
	default:
		p.Chosen.Replace(f.Path)
		p.Anchor.Set(f.Path)
	}
}

// rowHoverButton is one 22px ghost verb shown on a row's hover.
func rowHoverButton(key, label, icon string, disabled bool, tk tokens.Theme, sz tokens.Metrics) ui.Element {
	b := ui.ButtonBase().Key(key).Style(s.Width(sz.HeadBtn), s.Height(sz.HeadBtn), s.NoShrink(true), s.Align(s.Center), s.Justify(s.Center), s.Radius(sz.RadiusS)).Label(label).Disabled(disabled)
	b.Style(chrome.HoverFace(tk))
	ink := tk.Muted
	if disabled {
		ink = tk.Faint
	}
	b.Children(func() { chrome.IconEl(icon, sz.Icon, ink) })
	return b
}

// fileHoverActions lands a file row's stage and discard verbs beside the
// checkbox, without widening the row when it is not hovered.
func fileHoverActions(f git.FileEntry, included bool, h ChangesHost, tk tokens.Theme, sz tokens.Metrics) {
	if git.UnmergedMarks(f.Marks) {
		return // the row's click opens the resolver; stage/unstage would lie
	}
	verb, icon := "Stage", "plus-sign"
	if included {
		verb, icon = "Unstage", "minus-sign"
	}
	rowHoverButton("row-stage "+f.Path, verb+" "+f.Path, icon, false, tk, sz).OnClick(func() {
		h.ToggleInclude(f, !included)
	})
	if h.Discard != nil {
		rowHoverButton("row-discard "+f.Path, "Discard changes to "+f.Path, "delete-put-back", false, tk, sz).OnClick(func() {
			h.Discard(f)
		})
	}
}

// anyIndexSide reports whether a folder's rows include one the index
// holds, which is when an unstage verb has work to do.
func anyIndexSide(files []git.FileEntry) bool {
	for _, f := range files {
		if len(f.Marks) > 0 && f.Marks[0] != ' ' && f.Marks[0] != '?' && f.Marks[0] != '!' {
			return true
		}
	}
	return false
}

// folderHoverActions lands a directory group's folder-wide verbs.
func folderHoverActions(it changesItem, h ChangesHost, tk tokens.Theme, sz tokens.Metrics) {
	if h.SetFolderIncluded != nil {
		rowHoverButton("dir-stage "+it.dir, "Stage all in "+it.name, "plus-sign", false, tk, sz).OnClick(func() {
			h.SetFolderIncluded(it.files, true)
		})
		rowHoverButton("dir-unstage "+it.dir, "Unstage all in "+it.name, "minus-sign", !anyIndexSide(it.files), tk, sz).OnClick(func() {
			h.SetFolderIncluded(it.files, false)
		})
	}
	if h.DiscardFolder != nil {
		rowHoverButton("dir-discard "+it.dir, "Discard all in "+it.name, "delete-put-back", false, tk, sz).OnClick(func() {
			h.DiscardFolder(it.dir, it.files)
		})
	}
}

// CheckFace draws the checkbox: outline off, ink plate and mark on.
func CheckFace(state ui.CheckState, tk tokens.Theme, sz tokens.Metrics) {
	face := ui.Row().Style(s.Width(sz.Check), s.Height(sz.Check), s.NoShrink(true), s.Radius(sz.RadiusS), s.Align(s.Center), s.Justify(s.Center))
	if state == ui.CheckOff {
		face.Style(s.BorderWidth(sz.HairlineW), s.BorderColor(tk.HairlineStrong))
		return
	}
	// The checked box uses ink, not accent; the glyph takes the surface.
	face.Style(s.Background(tk.Ink))
	mark := "✓"
	if state == ui.CheckMixed {
		mark = "−"
	}
	face.Children(func() {
		ui.Text(mark).Style(s.FontSize(sz.BodySize), s.TextColor(tk.Surface))
	})
}

// MarkTile renders the status letter on a code tile.
func MarkTile(f git.FileEntry, tk tokens.Theme, sz tokens.Metrics) {
	letter := byte(' ')
	if git.UnmergedMarks(f.Marks) {
		letter = 'C' // the conflict badge the Files tree uses
	} else if len(f.Marks) > 0 && f.Marks[0] != ' ' {
		letter = f.Marks[0]
	} else if len(f.Marks) > 1 && f.Marks[1] != ' ' {
		letter = f.Marks[1]
	}
	if letter == ' ' {
		ui.Spacer().Style(s.Width(sz.Check), s.Height(sz.Check), s.NoShrink(true))
		return
	}
	color := tk.Muted
	switch letter {
	case 'A':
		color = tk.Success
	case 'D', 'T', 'C':
		color = tk.DeleText
	case 'M', 'R':
		// The accentText voice clears contrast on code tiles.
		color = tk.AccentText
	case '?':
		color = tk.Faint
	}
	ui.Row().Style(s.Width(sz.Check), s.Height(sz.Check), s.NoShrink(true), s.Align(s.Center), s.Justify(s.Center), s.Background(tk.CodeBg), s.Radius(sz.RadiusS)).
		Children(func() {
			ui.Text(string(letter)).Style(s.FontSize(sz.BodySize), s.TextColor(color))
		})
}

// statusCancelButton is the in-place cancel for a status read: a ghost
// text button that leaves the last snapshot standing.
func statusCancelButton(tk tokens.Theme, sz tokens.Metrics, cancel func()) {
	btn := ui.ButtonBase().Key("status-cancel").Style(s.Height(sz.InputH), s.NoShrink(true), s.Radius(sz.RadiusS), s.Padding(0, sz.Small)).Label(i18n.T("Cancel status refresh"))
	btn.Style(chrome.HoverFace(tk))
	btn.Children(func() {
		i18n.Text("Cancel").Style(s.FontSize(sz.BodySize), s.TextColor(tk.Muted))
	})
	btn.OnClick(func() {
		cancel()
	})
}
