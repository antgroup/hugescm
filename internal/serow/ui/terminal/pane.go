package terminal

// pane.go draws one shell's face in the terminal panel: the lone shell's
// canvas seat and a split's paper with its identity head, plus the head
// identity the panel's merged and folded bars share. The pty canvas and
// the find bar arrive as render callbacks; this package never holds a
// term.View or a pane tree.

import (
	"strconv"

	"github.com/antgroup/hugescm/internal/serow/chrome"
	"github.com/antgroup/hugescm/internal/serow/i18n"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// Identity is one head's shell fact row: the persona glyph, the running
// name and the directory. Zero inks let the glyph fall back to DirInk.
type Identity struct {
	Icon     string
	IconInk  s.Color
	Name     string
	NameInk  s.Color
	Dir      string
	DirInk   s.Color
	DirLabel bool // announce the directory as "Terminal dir"
}

// IdentityRow paints the persona glyph, name and directory the way every
// panel head leads: glyph at Icon, name at NameInk, dir at DirInk.
func IdentityRow(ch Chrome, id Identity) {
	sz := ch.Metrics
	iconInk := id.IconInk
	if iconInk.A == 0 {
		iconInk = id.DirInk
	}
	chrome.PersonaEl(id.Icon, sz.Icon, iconInk)
	ui.Text(id.Name).Style(s.FontSize(sz.BodySize), s.TextColor(id.NameInk), s.NoShrink(true))
	if id.Dir != "" {
		dir := ui.Text(id.Dir)
		if id.DirLabel {
			dir.Label(i18n.T("Terminal dir"))
		}
		dir.Style(s.FontSize(sz.BodySize), s.FontWeight(500), s.TextColor(id.DirInk),
			s.Shrink(1), s.MinWidth(0), s.MaxLines(1), s.Ellipsis("…"))
	}
}

// PaneKeys carries the chord text the head verbs show beside their names
// in tooltips; the app resolves them from the keymap.
type PaneKeys struct {
	SplitRight, SplitDown, Float, Zoom, Search, Close string
}

// PaneHost is one frame's pane face: its display facts, the pty canvas
// and find bar render hooks, and the head's verbs. The app keeps the pane
// tree, focus state and pty lifetime.
type PaneHost struct {
	ID      uint64
	Icon    string
	IconInk s.Color
	Name    string
	Dir     string
	Paper   s.Color // the shell palette's background
	Ink     s.Color // the shell palette's foreground
	Focused bool
	Exited  bool
	Exit    int
	// KeepOutput keeps a finished task's canvas visible under its exit
	// mark instead of replacing it with the dead-shell note.
	KeepOutput bool
	CanSplit   bool
	SearchOpen func() bool
	// The terminal form's float group: floated panes carry their verbs
	// on the head, drag the card by the identity area and paint flush
	// inside the float shell.
	Floated        bool
	Flush          bool
	Maximized      bool
	DragHeader     func(ui.Element) ui.Element
	ToggleFloat    func()
	ToggleMaximize func()
	// The float card's minimize verb: Folded collapses the pane to its
	// head bar (no canvas), and Minimized flips the verb to restore.
	Folded         bool
	Minimized      bool
	ToggleMinimize func()

	// Keys holds the pane verbs' current chords for their tooltips; an
	// empty entry leaves the tooltip to the verb's name.
	Keys PaneKeys

	Body         func()
	Find         func(ui.Element)
	SplitRight   func()
	SplitDown    func()
	ToggleSearch func()
	Close        func()
	Restart      func()
	RestartLabel string
}

// SoloPane paints the lone shell: one paper with no pane head (the panel
// head above is its header) and the canvas taking the body.
func SoloPane(ch Chrome, h PaneHost) {
	sz := ch.Metrics
	ui.Box().Key(paneKey(h.ID)).Style(s.Width(s.Fill), s.Height(s.Fill), s.MinWidth(0), s.MinHeight(0), s.Background(h.Paper)).Children(func() {
		if h.Exited && !h.KeepOutput {
			deadFace(ch, h)
			return
		}
		ui.Row().Style(s.Width(s.Fill), s.Height(s.Fill), s.MinWidth(0), s.MinHeight(0), s.PaddingBottom(sz.Pad)).Children(func() {
			h.Body()
		})
	})
}

// SplitPane paints one split leaf: a paper whose head names the shell and
// its cwd, then the vt canvas. The focused pane's head and rim carry more
// ink; the head's action verbs reveal on the pane's focus or hover.
func SplitPane(ch Chrome, h PaneHost) {
	sz := ch.Metrics
	rim, titleInk, dirInk := h.Ink.Alpha(0.12), h.Ink.Alpha(0.55), h.Ink.Alpha(0.38)
	if h.Focused {
		rim, titleInk, dirInk = h.Ink.Alpha(0.28), h.Ink.Alpha(0.88), h.Ink.Alpha(0.60)
	}
	paneAttrs := []s.Attr{s.Width(s.Fill), s.Height(s.Fill), s.MinWidth(0), s.MinHeight(0), s.Background(h.Paper), s.Overflow(s.Clip)}
	if !h.Flush {
		paneAttrs = append(paneAttrs, s.BorderWidth(sz.HairlineW), s.BorderColor(rim), s.Radius(sz.SheetRadius))
	}
	hover, verbFocus := ui.NewSignal(false), ui.NewSignal(false)
	pane := ui.Column().Key(paneKey(h.ID)).Style(paneAttrs...)
	pane.OnHover(hover.Set)
	pane.Children(func() {
		head := splitPaneHead(ch, h, hover, verbFocus, titleInk, dirInk)
		if h.Folded {
			// A folded float card is its head bar: no canvas under it.
			return
		}
		if h.Exited && !h.KeepOutput {
			deadFace(ch, h)
			return
		}
		splitPaneCanvas(ch, h)
		// The find bar stays with its paper: a split's search floats under
		// that pane's head, not at the window's far edge.
		if h.SearchOpen != nil && h.SearchOpen() && h.Find != nil {
			h.Find(head)
		}
	})
}

// splitPaneHead builds one leaf's head: the identity row, the status and
// action verbs, and the gestures that belong to the head itself.
func splitPaneHead(ch Chrome, h PaneHost, hover, verbFocus *ui.Signal[bool], titleInk, dirInk s.Color) ui.Element {
	sz := ch.Metrics
	headAttrs := []s.Attr{s.Height(sz.HeadBtn), s.NoShrink(true), s.Width(s.Fill), s.Align(s.Center),
		s.Padding(0, sz.XS, 0, sz.SectionPad), s.Gap(sz.XS)}
	if h.Focused {
		// The head is the pane's active seat: a lighter wash marks it
		// the way the file tab's raised face marks the open file.
		headAttrs = append(headAttrs, s.Background(h.Ink.Alpha(0.06)))
	}
	head := ui.Row().Style(headAttrs...)
	head.Children(func() {
		IdentityRow(ch, Identity{
			Icon: h.Icon, IconInk: h.IconInk,
			Name: h.Name, NameInk: titleInk,
			Dir: h.Dir, DirInk: dirInk,
		})
		ui.Spacer().Style(s.Grow(1))
		splitPaneVerbs(ch, h, dirInk, hover, verbFocus)
	})
	if h.DragHeader != nil {
		head = h.DragHeader(head)
	}
	if !h.Floated && h.ToggleMaximize != nil {
		// A docked split head's blank area toggles its zoom on a
		// double-click; a press on a head button hits the button.
		head = head.OnPointer(func(ev ui.PointerEvent) {
			if ev.Kind == ui.PointerPress && ev.Button == 0 && ev.Clicks >= 2 {
				h.ToggleMaximize()
			}
		})
	}
	return head
}

// splitPaneVerbs paints the head's right rail: the exit voice, the verbs
// and the close, or the exited mark when the shell died.
func splitPaneVerbs(ch Chrome, h PaneHost, dirInk s.Color, hover, verbFocus *ui.Signal[bool]) {
	if h.Exited {
		i18n.Text("EXITED").Style(s.FontSize(ch.Metrics.CapsSize),
			s.LetterSpacing(ch.Metrics.LetterSpace), s.TextColor(ch.Theme.Deletion), s.NoShrink(true))
		splitPaneRestartVerb(ch, h, dirInk, hover, verbFocus)
		splitPaneCloseVerb(ch, h, dirInk, hover, verbFocus)
		return
	}
	// The latest nonzero command exit speaks in the same deletion voice
	// the panel head uses.
	if h.Exit > 0 {
		i18n.Textf("exit %d", h.Exit).Style(s.FontSize(ch.Metrics.CapsSize),
			s.LetterSpacing(ch.Metrics.LetterSpace), s.TextColor(ch.Theme.Deletion), s.NoShrink(true))
	}
	splitPaneSplitVerbs(ch, h, dirInk, hover, verbFocus)
	splitPaneFloatVerb(ch, h, dirInk, hover, verbFocus)
	splitPaneMaximizeVerb(ch, h, dirInk, hover, verbFocus)
	splitPaneMinimizeVerb(ch, h, dirInk, hover, verbFocus)
	splitPaneSearchVerb(ch, h, dirInk, hover, verbFocus)
	splitPaneRestartVerb(ch, h, dirInk, hover, verbFocus)
	splitPaneCloseVerb(ch, h, dirInk, hover, verbFocus)
}

// splitPaneRestartVerb offers a task pane's restart on its head.
func splitPaneRestartVerb(ch Chrome, h PaneHost, dirInk s.Color, hover, verbFocus *ui.Signal[bool]) {
	if !h.KeepOutput || h.Restart == nil {
		return
	}
	label := h.RestartLabel
	if label == "" {
		label = "Restart Task"
	}
	label = i18n.T(label)
	b := paneVerb(ch, h, dirInk, hover, verbFocus, "term-pane-restart-"+paneID(h.ID), "arrow-reload-horizontal", label, label, false)
	b.OnClick(h.Restart)
}

// splitPaneSplitVerbs offers the two split verbs while the tab has room.
func splitPaneSplitVerbs(ch Chrome, h PaneHost, dirInk s.Color, hover, verbFocus *ui.Signal[bool]) {
	if !h.CanSplit {
		return
	}
	// Each pane splits itself; at the cap the verbs retire.
	verbs := []struct {
		icon  string
		label string
		key   string
		chord string
		act   func()
	}{
		{"layout-2-column", "Split pane right", "term-pane-split-layout-2-column-", h.Keys.SplitRight, h.SplitRight},
		{"layout-2-row", "Split pane down", "term-pane-split-layout-2-row-", h.Keys.SplitDown, h.SplitDown},
	}
	for _, v := range verbs {
		label := i18n.T(v.label)
		b := paneVerb(ch, h, dirInk, hover, verbFocus, v.key+paneID(h.ID), v.icon, label, verbTip(label, v.chord), false)
		if v.act != nil {
			b.OnClick(v.act)
		}
	}
}

// splitPaneFloatVerb toggles the leaf between the tiled tree and a float card.
func splitPaneFloatVerb(ch Chrome, h PaneHost, dirInk s.Color, hover, verbFocus *ui.Signal[bool]) {
	if h.ToggleFloat == nil || (h.Floated && h.Maximized) {
		return
	}
	label := i18n.T("Float Pane")
	if h.Floated {
		label = i18n.T("Dock Pane")
	}
	b := paneVerb(ch, h, dirInk, hover, verbFocus, "term-pane-float-"+paneID(h.ID), "float-pane", label, verbTip(label, h.Keys.Float), h.Floated)
	b.Role(ui.RoleToggleButton).Checked(h.Floated)
	b.OnClick(h.ToggleFloat)
}

// splitPaneMaximizeVerb toggles the leaf's zoom or the card's maximize.
func splitPaneMaximizeVerb(ch Chrome, h PaneHost, dirInk s.Color, hover, verbFocus *ui.Signal[bool]) {
	if h.ToggleMaximize == nil {
		return
	}
	label, icon := i18n.T("Maximize Pane"), "arrow-expand-02"
	if h.Maximized {
		label, icon = i18n.T("Restore Pane"), "arrow-shrink-01"
	}
	b := paneVerb(ch, h, dirInk, hover, verbFocus, "term-pane-max-"+paneID(h.ID), icon, label, verbTip(label, h.Keys.Zoom), h.Maximized)
	b.Role(ui.RoleToggleButton).Checked(h.Maximized)
	b.OnClick(h.ToggleMaximize)
}

// splitPaneMinimizeVerb folds a float card down to its head bar.
func splitPaneMinimizeVerb(ch Chrome, h PaneHost, dirInk s.Color, hover, verbFocus *ui.Signal[bool]) {
	if h.ToggleMinimize == nil {
		return
	}
	label, icon := i18n.T("Minimize Pane"), "minus-sign"
	if h.Minimized {
		label, icon = i18n.T("Restore Pane"), "chevron-up"
	}
	b := paneVerb(ch, h, dirInk, hover, verbFocus, "term-pane-min-"+paneID(h.ID), icon, label, label, false)
	b.Role(ui.RoleToggleButton).Checked(h.Minimized)
	b.OnClick(h.ToggleMinimize)
}

// splitPaneSearchVerb toggles the pane's find bar; the bar floats inside
// this paper instead of the window edge.
func splitPaneSearchVerb(ch Chrome, h PaneHost, dirInk s.Color, hover, verbFocus *ui.Signal[bool]) {
	searchOpen := h.SearchOpen != nil && h.SearchOpen()
	searchLabel := i18n.T("Find in this pane")
	sb := paneVerb(ch, h, dirInk, hover, verbFocus, "term-pane-search-"+paneID(h.ID), "search-01", searchLabel, verbTip(searchLabel, h.Keys.Search), searchOpen)
	sb.Role(ui.RoleToggleButton).Checked(searchOpen)
	if h.ToggleSearch != nil {
		sb.OnClick(h.ToggleSearch)
	}
}

// splitPaneCloseVerb closes this split's pane.
func splitPaneCloseVerb(ch Chrome, h PaneHost, dirInk s.Color, hover, verbFocus *ui.Signal[bool]) {
	// The last pane's close is the panel's own; a split's panes each
	// carry theirs.
	closeLabel := i18n.T("Close terminal pane")
	x := paneVerb(ch, h, dirInk, hover, verbFocus, "term-pane-close-"+paneID(h.ID), "cancel-01", closeLabel, verbTip(closeLabel, h.Keys.Close), false)
	if h.Close != nil {
		x.OnClick(h.Close)
	}
}

// splitPaneCanvas seats the shell body under the head, leaving the card's
// breathing lines.
func splitPaneCanvas(ch Chrome, h PaneHost) {
	// The grid leaves the card's bottom breathing line; a restored float
	// also breathes off both sides and twice off the bottom (its inset plus
	// the docked line) inside its card.
	sz := ch.Metrics
	side, bottom := float32(0), sz.Pad
	if h.Floated && !h.Maximized {
		side, bottom = sz.Pad, 2*sz.Pad
	}
	ui.Row().Style(s.Width(s.Fill), s.Height(s.Fill), s.MinWidth(0), s.MinHeight(0), s.Padding(0, side, bottom, side)).Children(func() {
		h.Body()
	})
}

// paneVerb paints one pane-head action: a round hit seat that stays quiet
// at rest, takes a soft gray disc under the pointer and, when latched,
// keeps the accent glyph on a tinted accent disc. The verb reveals on its
// pane's focus or hover; the hidden glyph keeps its keyboard seat.
func paneVerb(ch Chrome, h PaneHost, ink s.Color, hover, verbFocus *ui.Signal[bool], key, icon, label, tip string, active bool) ui.Element {
	sz := ch.Metrics
	bg, wash := s.Transparent, h.Ink.Alpha(0.10)
	glyph := ink
	if active {
		glyph = ch.Theme.AccentText
		bg = ch.Theme.AccentText.Alpha(0.16)
		wash = ch.Theme.AccentText.Alpha(0.26)
	}
	b := ui.ButtonBase().Key(key).
		Style(s.Width(sz.HeadBtn), s.Height(sz.HeadBtn), s.NoShrink(true), s.Align(s.Center), s.Justify(s.Center),
			s.Radius(sz.HeadBtn/2), s.Background(bg), s.Hover(s.Background(wash))).
		Label(label)
	b.Tooltip(tip)
	b.Style(ui.LiveOpacity(func() float32 {
		if h.Focused || hover.Get() || verbFocus.Get() {
			return 1
		}
		return 0
	}))
	b.OnFocus(verbFocus.Set)
	b.Children(func() { chrome.IconEl(icon, sz.Icon, glyph) })
	return b
}

// verbTip closes a verb's name with its current chord, when bound.
func verbTip(label, key string) string {
	if key == "" {
		return label
	}
	return label + " " + key
}

// deadFace is a dead shell's body: one note and its restart verb.
func deadFace(ch Chrome, h PaneHost) {
	sz := ch.Metrics
	chrome.ListNote(ch.Theme, sz, "No shell — restart here")
	again := ui.ButtonBase().Key("term-pane-restart-"+paneID(h.ID)).
		Style(s.NoShrink(true), s.Margin(0, sz.Pad, 0, sz.Pad), s.Radius(sz.RadiusS), s.Padding(sz.XS, sz.Pad), chrome.HoverFace(ch.Theme)).Label(i18n.T("Restart shell"))
	again.Children(func() {
		i18n.Text("Restart shell").Style(s.FontSize(sz.BodySize), s.TextColor(ch.Theme.Ink))
	})
	if h.Restart != nil {
		again.OnClick(h.Restart)
	}
}

// paneKey names a leaf's box for hover tracking.
func paneKey(id uint64) string { return "term-pane-" + paneID(id) }

func paneID(id uint64) string { return strconv.FormatUint(id, 10) }
