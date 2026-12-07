package overlays

// commandcenter.go renders the Command Center float: the query field,
// the recents/files rows with fuzzy highlights and the honesty lines.
// The walk, the row builder and the pick verb stay in the app.

import (
	"fmt"
	"strings"

	"github.com/antgroup/hugescm/internal/crane/chrome"
	"github.com/antgroup/hugescm/internal/crane/i18n"
	"github.com/antgroup/hugescm/internal/icons"
	"github.com/egoist/mygo/ui"
)

// CommandCenterHost is one frame's Command Center data and verbs.
type CommandCenterHost struct {
	Open  *bool
	Query *string
	Sel   *int
	// Rows, Recents and the section counts come from the app's builder.
	Rows     []Row
	NRecents int
	Done     bool
	Capped   bool
	Cap      int // the query match cap, for the note

	WantWalk   func()
	OverlayKey func(panel ui.Element) bool
	Pick       func(path string)
	Invalidate func()
}

// CommandCenter renders the Command Center overlay.
func CommandCenter(c *ui.Context, ch Chrome, h CommandCenterHost, anchor ui.Element) {
	tk, sz := ch.Theme, ch.Metrics
	h.WantWalk()
	rows := h.Rows
	sel := *h.Sel
	if sel >= len(rows) {
		sel = len(rows) - 1 // the query's narrowing moves the pick in
	}
	ui.DialogBase(c, h.Open, func(backdrop, panel ui.Element) {
		backdrop.Background(ch.Scrim)
		// the panel covers the anchor: one search box on screen
		chrome.FloatPlace(c, panel, anchor, false, 0)
		// the scrim makes the theme modal; Cmd+P toggles it closed
		if h.OverlayKey(panel) {
			*h.Open = false
			h.Invalidate()
		}
		chrome.FloatShell(c, tk, sz, "Command center").Width(chrome.FloatPanelW).
			Margin(0, 0, 0, 0).Gap(sz.Small).Children(func() {
			// the query input; typing re-aims the pick at the top row
			_, in := chrome.FloatSearch(c, tk, sz, h.Query, "Search files")
			in.OnChange(func() {
				*h.Sel = 0
				h.Invalidate()
			})
			// the pick list's keys; the frame's row count is the clamp
			n := len(rows)
			in.HandleInput(func(ev ui.InputEvent) bool {
				if ev.Kind != ui.InputKeyDown || ev.Mods != 0 {
					return false
				}
				switch ev.Key {
				case ui.KeyDown:
					if sel < n-1 {
						*h.Sel = sel + 1
					}
					h.Invalidate()
					return true
				case ui.KeyUp:
					if sel > 0 {
						*h.Sel = sel - 1
					}
					h.Invalidate()
					return true
				case ui.KeyEnter:
					if sel >= 0 && sel < n {
						h.Pick(rows[sel].Path)
					}
					return true
				}
				return false // Esc rides the backdrop, the letters ride the field
			})
			// the rows; section heads ride inside the scroll with their rows
			ui.Scroll(c).Grow(1).MaxHeight(float32(CommandCenterRows) * sz.FloatRowH).
				MinHeight(0).Children(func() {
				ui.Column(c).FillWidth().Children(func() {
					for i := range rows {
						if i == 0 && h.NRecents > 0 {
							chrome.CapsTitle(c, tk, sz, "Recents")
						}
						if i == h.NRecents {
							chrome.CapsTitle(c, tk, sz, "Files")
						}
						r := rows[i]
						pickedRow := i == sel
						row := ui.ButtonBase(c.Key(fmt.Sprintf("ccrow %d %s", i, r.Path))).
							FillWidth().Shrink(0).Height(sz.FloatRowH).
							Radius(sz.SheetRadius).Label(r.Path)
						// the pick wears the shelf and an ink mark; hover stays quieter
						row.Background(chrome.RowFace(row, pickedRow, tk))
						chrome.RowMark(row, pickedRow, tk, sz)
						row.Children(func() {
							ui.Row(c).FillWidth().PaddingX(sz.Gap).
								AlignItems(ui.Center).Gap(sz.XS).Children(func() {
								// the same file icon slot the Files tree uses
								chrome.IconEl(c, icons.Slot(r.Path), sz.Icon, tk.Muted)
								// the name is ink; the matched runes are the highlight voice
								firstRune := 0
								if r.Dir != "" {
									firstRune = len([]rune(r.Dir)) + 1
								}
								ui.Row(c).Shrink(0).AlignItems(ui.Center).Children(func() {
									textRuns(c, r.Name, firstRune, r.Hits, tk.Ink, tk.AccentText, sz.BodySize)
								})
								if r.Dir != "" {
									i18n.Text(c, r.Dir).FontSize(sz.CapsSize).
										TextColor(tk.Muted).Shrink(1).MaxLines(1).MinWidth(sz.RowMinVis)
								}
							})
						})
						if row.Clicked() {
							h.Pick(r.Path)
						}
					}
				})
			})
			// the honesty rows: indexing, the cap note, no matches
			if !h.Done {
				i18n.Text(c, "indexing…").FontSize(sz.BodySize).TextColor(tk.Faint).
					Shrink(0).MaxLines(1)
			}
			if h.Capped {
				i18n.Text(c, i18n.Sprintf("Only the first %d matches are shown", h.Cap)).
					FontSize(sz.CapsSize).TextColor(tk.Faint).Shrink(0).MaxLines(1)
			}
			if h.Done && len(rows) == 0 && strings.TrimSpace(*h.Query) != "" {
				i18n.Text(c, "No matches").FontSize(sz.BodySize).TextColor(tk.Muted).
					Shrink(0).MaxLines(1)
			}
		})
	})
}
