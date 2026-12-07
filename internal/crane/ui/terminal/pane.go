package terminal

// pane.go draws one shell's face in the terminal panel: the lone shell's
// canvas seat and a split's paper with its identity head, plus the head
// identity the panel's merged and folded bars share. The pty canvas and
// the find bar arrive as render callbacks; this package never holds a
// TermView or a pane tree.

import (
	"strconv"

	"github.com/antgroup/hugescm/internal/crane/chrome"
	"github.com/antgroup/hugescm/internal/crane/i18n"
	"github.com/egoist/mygo/ui"
)

// Identity is one head's shell fact row: the persona glyph, the running
// name and the directory. Zero inks let the glyph fall back to DirInk.
type Identity struct {
	Icon     string
	IconInk  ui.Color
	Name     string
	NameInk  ui.Color
	Dir      string
	DirInk   ui.Color
	DirLabel bool // announce the directory as "Terminal dir"
}

// IdentityRow paints the persona glyph, name and directory the way every
// panel head leads: glyph at Icon, name at NameInk, dir at DirInk.
func IdentityRow(c *ui.Context, ch Chrome, id Identity) {
	sz := ch.Metrics
	iconInk := id.IconInk
	if iconInk.A == 0 {
		iconInk = id.DirInk
	}
	chrome.PersonaEl(c, id.Icon, sz.Icon, iconInk)
	ui.Text(c, id.Name).FontSize(sz.BodySize).TextColor(id.NameInk).Shrink(0)
	if id.Dir != "" {
		dir := ui.Text(c, id.Dir)
		if id.DirLabel {
			dir.Label(i18n.T("Terminal dir"))
		}
		dir.FontSize(sz.BodySize).FontWeight(500).TextColor(id.DirInk).
			Shrink(1).MinWidth(0).MaxLines(1).Ellipsis("…")
	}
}

// PaneHost is one frame's pane face: its display facts, the pty canvas
// and find bar render hooks, and the head's verbs. The app keeps the pane
// tree, focus state and pty lifetime.
type PaneHost struct {
	ID         uint64
	Icon       string
	IconInk    ui.Color
	Name       string
	Dir        string
	Paper      ui.Color // the shell palette's background
	Ink        ui.Color // the shell palette's foreground
	Focused    bool
	Exited     bool
	Exit       int
	CanSplit   bool
	SearchOpen func() bool

	Body         func(*ui.Context)
	Find         func(*ui.Context, ui.Element)
	SplitRight   func()
	SplitDown    func()
	ToggleSearch func()
	Close        func()
	Restart      func()
}

// SoloPane paints the lone shell: one paper with no pane head (the panel
// head above is its header) and the canvas taking the body.
func SoloPane(c *ui.Context, ch Chrome, h PaneHost) {
	ui.Box(c).Key(paneKey(h.ID)).Fill().MinWidth(0).MinHeight(0).
		Background(h.Paper).Children(func() {
		if h.Exited {
			deadFace(c, ch, h)
			return
		}
		ui.Row(c).Fill().MinWidth(0).MinHeight(0).Children(func() {
			h.Body(c)
		})
	})
}

// SplitPane paints one split leaf: a paper whose head names the shell and
// its cwd, then the vt canvas. The focused pane's head and rim carry more
// ink.
func SplitPane(c *ui.Context, ch Chrome, h PaneHost) {
	sz := ch.Metrics
	rim, titleInk, dirInk := h.Ink.Alpha(0.12), h.Ink.Alpha(0.55), h.Ink.Alpha(0.38)
	if h.Focused {
		rim, titleInk, dirInk = h.Ink.Alpha(0.28), h.Ink.Alpha(0.88), h.Ink.Alpha(0.60)
	}
	pane := ui.Column(c).Key(paneKey(h.ID)).Fill().MinWidth(0).MinHeight(0).
		Background(h.Paper).BorderWidth(sz.HairlineW).BorderColor(rim).
		Radius(sz.SheetRadius).Clip()
	pane.Children(func() {
		head := ui.Row(c).Height(sz.HeadBtn).Shrink(0).FillWidth().
			AlignItems(ui.Center).Padding(0, sz.XS, 0, sz.SectionPad).Gap(sz.XS)
		if h.Focused {
			// The head is the pane's active seat: a lighter wash marks it
			// the way the file tab's raised face marks the open file.
			head.Background(h.Ink.Alpha(0.06))
		}
		head.Children(func() {
			IdentityRow(c, ch, Identity{
				Icon: h.Icon, IconInk: h.IconInk,
				Name: h.Name, NameInk: titleInk,
				Dir: h.Dir, DirInk: dirInk,
			})
			ui.Spacer(c).Grow(1)
			if h.Exited {
				i18n.Text(c, "EXITED").FontSize(sz.CapsSize).
					LetterSpacing(sz.LetterSpace).TextColor(ch.Theme.Deletion).Shrink(0)
			} else {
				// The latest nonzero command exit speaks in the same
				// deletion voice the panel head uses.
				if h.Exit > 0 {
					i18n.Textf(c, "exit %d", h.Exit).FontSize(sz.CapsSize).
						LetterSpacing(sz.LetterSpace).TextColor(ch.Theme.Deletion).Shrink(0)
				}
				searchOpen := h.SearchOpen != nil && h.SearchOpen()
				if h.CanSplit {
					// Each pane splits itself; at the cap the verbs retire.
					verbs := []struct {
						icon  string
						label string
						act   func()
					}{
						{"layout-2-column", "Split pane right", h.SplitRight},
						{"layout-2-row", "Split pane down", h.SplitDown},
					}
					for _, v := range verbs {
						b := ui.ButtonBase(c.Key("term-pane-split-"+v.icon+"-"+paneID(h.ID))).
							Size(sz.HeadBtn, sz.HeadBtn).Shrink(0).Center().
							Radius(sz.RadiusS).Label(v.label)
						if b.Hovered() {
							b.Background(h.Ink.Alpha(0.10))
						}
						b.Children(func() { chrome.IconEl(c, v.icon, sz.Icon, dirInk) })
						if b.Clicked() && v.act != nil {
							v.act()
						}
					}
				}
				// Find belongs to the pane, so the split head carries it; the
				// bar floats inside this paper instead of the window edge.
				sb := ui.ButtonBase(c.Key("term-pane-search-"+paneID(h.ID))).
					Size(sz.HeadBtn, sz.HeadBtn).Shrink(0).Center().
					Radius(sz.RadiusS).Role(ui.RoleToggleButton).
					Label(i18n.T("Find in this pane")).Checked(searchOpen)
				if sb.Hovered() {
					sb.Background(h.Ink.Alpha(0.10))
				}
				sb.Children(func() { chrome.IconEl(c, "search-01", sz.Icon, dirInk) })
				if sb.Clicked() && h.ToggleSearch != nil {
					h.ToggleSearch()
				}
			}
			// The last pane's close is the panel's own; a split's panes
			// each carry theirs.
			x := ui.ButtonBase(c.Key("term-pane-close-"+paneID(h.ID))).
				Size(sz.HeadBtn, sz.HeadBtn).Shrink(0).Center().
				Radius(sz.RadiusS).Label(i18n.T("Close terminal pane"))
			if x.Hovered() {
				x.Background(h.Ink.Alpha(0.10))
			}
			x.Children(func() { chrome.IconEl(c, "cancel-01", sz.Icon, dirInk) })
			if x.Clicked() && h.Close != nil {
				h.Close()
			}
		})
		if h.Exited {
			deadFace(c, ch, h)
			return
		}
		ui.Row(c).Fill().MinWidth(0).MinHeight(0).Children(func() {
			h.Body(c)
		})
		// The find bar stays with its paper: a split's search floats under
		// that pane's head, not at the window's far edge.
		if h.SearchOpen != nil && h.SearchOpen() && h.Find != nil {
			h.Find(c, head)
		}
	})
}

// deadFace is a dead shell's body: one note and its restart verb.
func deadFace(c *ui.Context, ch Chrome, h PaneHost) {
	sz := ch.Metrics
	chrome.ListNote(c, "No shell — restart here", ch.Theme, sz)
	again := ui.ButtonBase(c.Key("term-pane-restart-"+paneID(h.ID))).
		Shrink(0).Margin(0, sz.Pad, 0, sz.Pad).Radius(sz.RadiusS).
		Padding(sz.XS, sz.Pad).Label(i18n.T("Restart shell"))
	again.Background(chrome.HoverFace(again, again.Hovered(), ch.Theme))
	again.Children(func() {
		i18n.Text(c, "Restart shell").FontSize(sz.BodySize).TextColor(ch.Theme.Ink)
	})
	if again.Clicked() && h.Restart != nil {
		h.Restart()
	}
}

// paneKey names a leaf's box for hover tracking.
func paneKey(id uint64) string { return "term-pane-" + paneID(id) }

func paneID(id uint64) string { return strconv.FormatUint(id, 10) }
