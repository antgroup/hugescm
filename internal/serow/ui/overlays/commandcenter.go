package overlays

// commandcenter.go renders the Command Center float: the query field,
// the recents/files rows with fuzzy highlights and the honesty lines.
// The walk, the row builder and the pick verb stay in the app.

import (
	"fmt"
	"strings"

	"github.com/antgroup/hugescm/internal/serow/chrome"
	"github.com/antgroup/hugescm/internal/serow/i18n"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// CommandCenterData is what the list shows, rebuilt by the app's effect
// as the query, the pick and the walk change.
type CommandCenterData struct {
	Rows        []Row
	NRecents    int
	Capped      bool
	CommandMode bool // the query opened with '>': rows are commands
}

// CommandCenterHost is one mount's Command Center data and verbs.
type CommandCenterHost struct {
	Open       *ui.Signal[bool]
	Query      *ui.Signal[string]
	Sel        *ui.Signal[int]
	Revealed   *ui.Signal[int]
	Scroll     *ui.ScrollState
	Data       ui.Reader[CommandCenterData]
	Cap        int // the query match cap, for the note
	OverlayKey func(panel ui.Element) bool
	Pick       func(path string)
}

// CommandCenter renders the Command Center overlay.
func CommandCenter(ch Chrome, h CommandCenterHost, anchor ui.Rect) {
	tk, sz := ch.Theme, ch.Metrics
	ui.DialogBase(h.Open, func(backdrop, panel ui.Element) {
		backdrop.Style(s.Background(ch.Scrim))
		// the panel covers the anchor: one search box on screen
		chrome.FloatPlace(panel, anchor, false, 0)
		// the scrim makes the theme modal; Cmd+P toggles it closed
		if h.OverlayKey(panel) {
			h.Open.OwnedWrite().Set(false)
		}
		chrome.FloatShell(tk, sz, "Command center").
			Style(s.Width(chrome.FloatPanelW), s.Margin(0, 0, 0, 0), s.Gap(sz.Small)).
			Children(func() {
				// The query input stays mounted: typing and the pick move
				// signals, and only the list below remakes itself.
				_, in := chrome.FloatSearch(tk, sz, h.Query, "Search files")
				in.OnChange(func() {
					h.Sel.Set(0)
					if h.Revealed != nil {
						h.Revealed.Set(-1)
					}
				})
				in.OnKey(func(ev ui.KeyEvent) bool {
					if ev.Mods != 0 {
						return false
					}
					d := h.Data.Peek()
					n := len(d.Rows)
					sel := h.Sel.Get()
					switch ev.Key {
					case ui.KeyDown:
						if sel < n-1 {
							h.Sel.Set(sel + 1)
						}
						return true
					case ui.KeyUp:
						if sel > 0 {
							h.Sel.Set(sel - 1)
						}
						return true
					case ui.KeyEnter:
						if sel >= 0 && sel < n {
							key := d.Rows[sel].Path
							if d.Rows[sel].ID != "" {
								key = d.Rows[sel].ID
							}
							h.Pick(key)
						}
						return true
					}
					return false // Esc rides the backdrop, the letters ride the field
				})
				// The list and its honest lines follow the data signal: a
				// small Dynamic, so the field above keeps the keyboard. The
				// Loading and Errored boundaries own the first walk's wait
				// and a failed one, leaving the field mounted.
				ui.Errored(func(err error, reset func()) {
					ui.Row().Style(s.Gap(sz.Gap), s.Padding(sz.XS, 0), s.Align(s.Center)).Children(func() {
						i18n.Text("Could not index files").Style(s.FontSize(sz.BodySize), s.TextColor(tk.Muted), s.NoShrink(true), s.MaxLines(1))
						ui.Button(i18n.T("Retry")).OnClick(reset)
					})
				}, func() {
					ui.Loading(func() {
						i18n.Text("indexing…").Style(s.FontSize(sz.BodySize), s.TextColor(tk.Faint), s.NoShrink(true), s.MaxLines(1))
					}, func() {
						ui.Dynamic(func() {
							d := h.Data.Get()
							rows := d.Rows
							sel := h.Sel.Get()
							if sel >= len(rows) {
								sel = len(rows) - 1 // the query's narrowing moves the pick in
							}
							ui.ScrollView().Style(s.Grow(1), s.MaxHeight(float32(CommandCenterRows)*sz.FloatRowH), s.MinHeight(0)).
								TrackScroll(h.Scroll).Label("Command center list").Children(func() {
								ui.Column().Style(s.Width(s.Fill)).Children(func() {
									for i := range rows {
										if d.CommandMode {
											if i == 0 || rows[i].Group != rows[i-1].Group {
												chrome.CapsTitle(tk, sz, rows[i].Group)
											}
										} else {
											if i == 0 && d.NRecents > 0 {
												chrome.CapsTitle(tk, sz, "Recents")
											}
											if i == d.NRecents {
												chrome.CapsTitle(tk, sz, "Files")
											}
										}
										r := rows[i]
										pickedRow := i == sel
										key, label := r.Path, r.Path
										if d.CommandMode {
											key, label = r.ID, r.Name
										}
										row := ui.ButtonBase().Key(fmt.Sprintf("ccrow %d %s", i, key)).
											Style(s.Width(s.Fill), s.NoShrink(true), s.Height(sz.FloatRowH), s.Radius(sz.SheetRadius), chrome.RowFace(tk, pickedRow)).
											Label(label)
										chrome.RowMark(row, pickedRow, tk, sz)
										if pickedRow && h.Revealed != nil && h.Revealed.Peek() != i {
											row.ScrollIntoView(ui.ScrollIntoViewOptions{})
											h.Revealed.OwnedWrite().Set(i)
										}
										if d.CommandMode {
											row.Children(func() {
												ui.Row().Style(s.Width(s.Fill), s.Padding(0, sz.Gap, 0, sz.Gap), s.Align(s.Center), s.Gap(sz.Gap)).Children(func() {
													ui.Row().Style(s.Grow(1), s.MinWidth(0), s.Align(s.Center)).Children(func() {
														textRuns(r.Name, 0, r.Hits, tk.Ink, tk.AccentText, sz.BodySize)
													})
													if r.Key != "" {
														ui.Text(r.Key).Style(s.FontSize(sz.CapsSize), s.TextColor(tk.Muted), s.NoShrink(true))
													}
												})
											})
										} else {
											row.Children(func() {
												ui.Row().Style(s.Width(s.Fill), s.Padding(0, sz.Gap, 0, sz.Gap), s.Align(s.Center), s.Gap(sz.XS)).Children(func() {
													chrome.FileIconEl(r.Path, tk.Dark, sz.Icon, tk.Muted)
													// the name is ink; the matched runes are the highlight voice
													firstRune := 0
													if r.Dir != "" {
														firstRune = len([]rune(r.Dir)) + 1
													}
													ui.Row().Style(s.NoShrink(true), s.Align(s.Center)).Children(func() {
														textRuns(r.Name, firstRune, r.Hits, tk.Ink, tk.AccentText, sz.BodySize)
													})
													if r.Dir != "" {
														ui.Text(r.Dir).Style(s.FontSize(sz.CapsSize),
															s.TextColor(tk.Muted), s.Shrink(1), s.MaxLines(1), s.MinWidth(sz.RowMinVis))
													}
												})
											})
										}
										row.OnClick(func() {
											h.Pick(key)
										})
									}
								})
							})
							// the honesty rows: the cap note and no matches
							if d.Capped {
								i18n.Text(i18n.Sprintf("Only the first %d matches are shown", h.Cap)).
									Style(s.FontSize(sz.CapsSize), s.TextColor(tk.Faint), s.NoShrink(true), s.MaxLines(1))
							}
							if len(rows) == 0 && strings.TrimSpace(h.Query.Get()) != "" {
								i18n.Text("No matches").Style(s.FontSize(sz.BodySize), s.TextColor(tk.Muted),
									s.NoShrink(true), s.MaxLines(1))
							}
						})
					})
				})
			})
	})
}
