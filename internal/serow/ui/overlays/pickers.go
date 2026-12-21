package overlays

// pickers.go renders the branch picker and the recent-repositories menu.
// The branch list, the repo history and the verbs stay in the app.

import (
	"fmt"
	"strings"

	"github.com/antgroup/hugescm/internal/serow/chrome"
	"github.com/antgroup/hugescm/internal/serow/i18n"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// RemoteRef is one remote-tracking branch row.
type RemoteRef struct {
	Remote string
	Name   string
}

// RefChoice is one recent-commit row offered by the compare picker.
type RefChoice struct {
	Rev   string
	Label string
}

// BranchPickerHost is one frame's branch picker data and verbs.
type BranchPickerHost struct {
	Open     *ui.Signal[bool]
	Query    *ui.Signal[string]
	Sel      *ui.Signal[int]
	Revealed *ui.Signal[int]
	Scroll   *ui.ScrollState

	// Rows, Current, CanCreate and Sync are getters, not snapshots: the
	// app publishes a listing on a signal, so the panel re-reads it in
	// place and an open picker follows a landing without remaking the page.
	Rows func() []string // already filtered by the query
	// Current and CurrentPlaceholder describe HEAD; an unborn/detached
	// sentinel is not a branch and cannot be switched to.
	Current            func() string
	CurrentPlaceholder func() bool
	CanCreate          func() bool
	Sync               func() Sync

	// Mode is "", "tag" or "rename": the filter edits a ref name instead
	// of filtering branches, and Enter submits PromptLabel + the text.
	Mode        func() string
	PromptLabel func() string
	Placeholder func() string
	// PlaceholderSig, when set, is the placeholder's signal: a changed
	// hint remounts the filter field so its placeholder follows.
	PlaceholderSig *ui.Signal[string]

	Remotes func() []RemoteRef
	Tags    func() []string

	// CompareMode reports the picker is choosing a comparison base:
	// rows pick a target instead of switching or managing refs.
	CompareMode func() bool
	// Compare runs one compare verb for a ref row: how is "ref",
	// "worktree" or "mergebase".
	Compare func(name string, how string)
	// PickCompare picks one row as a comparison base with its label.
	PickCompare func(rev, label string)
	// Commits lists the recent commits the compare picker offers.
	Commits func() []RefChoice

	Create       func(query string)
	Pick         func(name string)
	SubmitPrompt func(text string)
	PickRemote   func(remote, name string)
	RenameBranch func(name string)
	DeleteBranch func(name string)
	NewTag       func()
	DeleteTag    func(name string)
	// SetUpstream points the local branch at a remote branch; nil hides
	// the verb (a backend without per-branch tracking).
	SetUpstream func(branch, remote, remoteBranch string)
	// MergeBranch / RebaseBranch start a history operation with this row
	// as the incoming/upstream side; nil hides the verbs.
	MergeBranch  func(name string)
	RebaseBranch func(name string)
	Copy         func(text string)
	Invalidate   func()
}

// pickerCompare reports compare mode from an optional host hook.
func pickerCompare(h BranchPickerHost) bool {
	return h.CompareMode != nil && h.CompareMode()
}

// BranchPicker is the branch widget's popover: filter, create row and
// the local branch list. The filter stays mounted; the rows and the
// upstream line follow their signals inside a Dynamic, so a listing that
// lands under an open picker paints in place.
func BranchPicker(ch Chrome, h BranchPickerHost, anchor ui.Rect) {
	tk, sz := ch.Theme, ch.Metrics
	// The panel grows upward from the status bar item, one xs step clear.
	ui.DialogBase(h.Open, func(backdrop, panel ui.Element) {
		backdrop.Style(s.Background(ch.Scrim))
		chrome.FloatPlace(panel, anchor, true, sz.XS)
		// The filter names both verbs; a change resets the pick and reveal.
		chrome.FloatShell(tk, sz, "Branch picker").Style(s.Width(chrome.FloatPanelW), s.Gap(sz.Small)).Children(func() {
			mountSearch := func() {
				_, in := chrome.FloatSearch(tk, sz, h.Query, h.Placeholder())
				in.OnChange(func() {
					h.Sel.Set(0)
					h.Revealed.Set(-1)
					h.Invalidate()
				})
				// Arrows and Enter arrive through the filter input. The rows
				// are read at key time, so a landing under the field is never
				// acted on from a stale row.
				branchPickerKeys(in, h)
			}
			if h.PlaceholderSig != nil {
				ui.DynamicOn(h.PlaceholderSig.Get, func(string) { mountSearch() })
			} else {
				mountSearch()
			}
			ui.Dynamic(func() {
				if h.Mode() != "" {
					branchPromptRow(ch, h)
					return
				}
				branchPickerBody(ch, h)
			})
		})
	})
}

// branchPickerKeys routes the filter's keys: the prompt mode submits its
// text, the list mode moves and picks or creates.
func branchPickerKeys(in ui.Element, h BranchPickerHost) {
	in.OnKey(func(ev ui.KeyEvent) bool {
		if h.Mode() != "" {
			return branchPromptKey(ev, h)
		}
		return branchListKey(ev, h)
	})
}

func branchPromptKey(ev ui.KeyEvent, h BranchPickerHost) bool {
	if ev.Key == ui.KeyEnter && ev.Mods == 0 {
		if q := strings.TrimSpace(h.Query.Get()); q != "" {
			h.Open.Set(false)
			h.SubmitPrompt(q)
		}
		return true
	}
	return false
}

func branchListKey(ev ui.KeyEvent, h BranchPickerHost) bool {
	query := strings.TrimSpace(h.Query.Get())
	canCreate := h.CanCreate()
	// Ctrl+Enter creates even when branches match; Enter switches.
	if ev.Key == ui.KeyEnter && ev.Mods&(ui.Ctrl|ui.Super) != 0 && canCreate {
		h.Open.Set(false)
		h.Create(query)
		return true
	}
	if ev.Mods != 0 {
		return false
	}
	switch ev.Key {
	case ui.KeyDown:
		if sel, n := h.Sel.Get(), len(h.Rows()); sel < n-1 {
			h.Sel.Set(sel + 1)
		}
		h.Invalidate()
		return true
	case ui.KeyUp:
		if sel := h.Sel.Get(); sel > 0 {
			h.Sel.Set(sel - 1)
		}
		h.Invalidate()
		return true
	case ui.KeyEnter:
		rows := h.Rows()
		if sel := h.Sel.Get(); sel >= 0 && sel < len(rows) {
			name := rows[sel]
			h.Open.Set(false)
			h.Pick(name) // the dirty gate
		} else if canCreate {
			// A no-match query: the create row is the
			// only answer, so Enter takes it.
			h.Open.Set(false)
			h.Create(query)
		}
		return true
	}
	return false
}

// branchPromptRow draws the filter's text as the pending ref name in
// prompt mode (creating, tagging or renaming).
func branchPromptRow(ch Chrome, h BranchPickerHost) {
	tk, sz := ch.Theme, ch.Metrics
	q := strings.TrimSpace(h.Query.Get())
	label := h.PromptLabel()
	row := ui.ButtonBase().Key("ref-prompt").
		Style(s.Width(s.Fill), s.NoShrink(true), s.Height(sz.FloatRowH), s.Radius(sz.SheetRadius), chrome.RowFace(tk, true)).
		Label(label + " " + q)
	row.Children(func() {
		ui.Row().Style(s.Width(s.Fill), s.Padding(0, sz.Gap, 0, sz.Gap), s.Align(s.Center), s.Gap(sz.XS)).Children(func() {
			chrome.IconEl("git-branch", sz.Icon, tk.Muted)
			i18n.Text(label).Style(s.FontSize(sz.BodySize), s.TextColor(tk.Ink), s.NoShrink(true))
			ui.Text(q).Style(s.FontSize(sz.BodySize), s.TextColor(tk.AccentText), s.Shrink(1), s.MaxLines(1), s.MinWidth(0))
		})
	})
	row.OnClick(func() {
		if q != "" {
			h.Open.Set(false)
			h.SubmitPrompt(q)
		}
	})
}

// branchPickerBody draws the sync line, the create row and the refs list.
func branchPickerBody(ch Chrome, h BranchPickerHost) {
	sz := ch.Metrics
	rows := h.Rows()
	current := h.Current()
	compareMode := pickerCompare(h)
	canCreate := h.CanCreate() && !compareMode
	sync := h.Sync()
	// Keep the painted pick within the narrowed list. The value is read
	// (tracked) so a pick change repaints and reveals without remaking
	// the page.
	sel := h.Sel.Get()
	if sel >= len(rows) {
		sel = len(rows) - 1
	}
	if sel < 0 {
		sel = 0
	}
	if !compareMode {
		branchSyncRow(ch, sync)
	}
	if canCreate {
		branchCreateRow(ch, h)
	}
	// A no-match query's create row is the whole answer.
	if len(rows) == 0 && canCreate {
		return
	}
	// The local branches under a scroll capped at the Command Center's
	// row budget; the picked row is revealed once per pick change.
	ui.ScrollView().Style(s.Grow(1), s.MaxHeight(float32(CommandCenterRows)*sz.FloatRowH), s.MinHeight(0)).TrackScroll(h.Scroll).
		Label("Branch list").Children(func() {
		ui.Column().Style(s.Width(s.Fill)).Children(func() {
			branchRefs(ch, h, rows, current, sel)
		})
	})
}

// branchSyncRow draws the upstream drift line when the status knows it.
func branchSyncRow(ch Chrome, sync Sync) {
	if !sync.OK {
		return
	}
	tk, sz := ch.Theme, ch.Metrics
	upstream, ahead, behind := sync.Upstream, sync.Ahead, sync.Behind
	ui.Row().Style(s.NoShrink(true), s.Width(s.Fill), s.Padding(sz.XS, sz.Gap), s.Align(s.Center), s.Gap(sz.XS)).
		Label(fmt.Sprintf("%d ahead, %d behind %s", ahead, behind, upstream)).
		Children(func() {
			ui.Text(upstream).Style(s.FontSize(sz.BodySize), s.TextColor(tk.Muted), s.Shrink(1), s.MaxLines(1), s.MinWidth(0))
			if ahead == 0 && behind == 0 {
				i18n.Text("up to date").Style(s.FontSize(sz.BodySize), s.TextColor(tk.Faint), s.NoShrink(true))
				return
			}
			if ahead > 0 {
				i18n.Text(fmt.Sprintf("↑%d", ahead)).Style(s.Font(ch.MonoFont), s.FontSize(sz.MonoSize), s.TextColor(tk.Muted), s.NoShrink(true))
			}
			if behind > 0 {
				i18n.Text(fmt.Sprintf("↓%d", behind)).Style(s.Font(ch.MonoFont), s.FontSize(sz.MonoSize), s.TextColor(tk.Muted), s.NoShrink(true))
			}
		})
}

// branchCreateRow draws the create row above the list.
func branchCreateRow(ch Chrome, h BranchPickerHost) {
	tk, sz := ch.Theme, ch.Metrics
	query := strings.TrimSpace(h.Query.Get())
	create := ui.ButtonBase().Key("branch-create").Style(s.Width(s.Fill), s.NoShrink(true), s.Height(sz.FloatRowH), s.Radius(sz.SheetRadius), chrome.RowFace(tk, false)).
		Label(i18n.T("Create branch ") + query)
	create.Children(func() {
		ui.Row().Style(s.Width(s.Fill), s.Padding(0, sz.Gap, 0, sz.Gap), s.Align(s.Center), s.Gap(sz.XS)).Children(func() {
			chrome.IconEl("git-branch", sz.Icon, tk.Muted)
			i18n.Text("Create branch").Style(s.FontSize(sz.BodySize), s.TextColor(tk.Ink), s.NoShrink(true))
			ui.Text(query).Style(s.FontSize(sz.BodySize), s.TextColor(tk.AccentText), s.Shrink(1), s.MaxLines(1), s.MinWidth(0))
		})
	})
	create.OnClick(func() {
		h.Open.Set(false)
		h.Create(query)
	})
}

// branchRefs draws the local branches, remote branches and tags.
func branchRefs(ch Chrome, h BranchPickerHost, rows []string, current string, sel int) {
	tk, sz := ch.Theme, ch.Metrics
	// Remote branches wait for a listing verb; both backends list locals only.
	chrome.CapsTitle(tk, sz, "Local Branches")
	// One xs step under the section head; the rows themselves
	// keep the CC's exact 36 pitch (no inter-row gap).
	ui.Box().Style(s.Height(sz.XS), s.NoShrink(true))
	// The honest empty-result line; the empty query is covered above.
	if len(rows) == 0 {
		note := "No branches match"
		if current != "" && h.CurrentPlaceholder() {
			// Detached or unborn HEAD: name the state instead of
			// pretending a branch row is missing.
			note = "No branch — " + current
		}
		i18n.Text(note).Style(s.FontSize(sz.BodySize), s.TextColor(tk.Muted), s.NoShrink(true), s.MaxLines(1), s.Margin(0, 0, 0, sz.Gap))
	}
	for i, row := range rows {
		branchRow(ch, h, row, row == current, i == sel, i)
	}
	if pickerCompare(h) {
		branchCommitRefs(ch, h)
	}
	branchRemoteRefs(ch, h)
	branchTags(ch, h)
}

// branchRow draws one local branch: current check, pick reveal, verbs.
func branchRow(ch Chrome, h BranchPickerHost, row string, isCurrent, picked bool, i int) {
	tk, sz := ch.Theme, ch.Metrics
	// The row leads with the branch icon and checks the current branch;
	// the current branch is never Disabled, whose dim would lie.
	btn := ui.ButtonBase().Key("branch "+row).
		Style(s.Width(s.Fill), s.NoShrink(true), s.Height(sz.FloatRowH), s.Radius(sz.SheetRadius), chrome.RowFace(tk, isCurrent || picked))

	chrome.RowMark(btn, isCurrent || picked, tk, sz)
	// A pick change reveals its row once; manual scrolling is never hijacked.
	if picked && h.Revealed.Peek() != i {
		// Drive the tracked ScrollState, not ScrollIntoView: the page
		// remounts each frame, and only the state carries the offset
		// across.
		h.Scroll.ScrollTo(ui.Untrack(h.Scroll.X), float32(i)*sz.FloatRowH)
		h.Revealed.OwnedWrite().Set(i)
	}
	btn.Children(func() {
		ui.Row().Style(s.Width(s.Fill), s.Padding(0, sz.Gap, 0, sz.Gap), s.Align(s.Center), s.Gap(sz.XS)).Children(func() {
			chrome.IconEl("git-branch", sz.Icon, tk.Muted)
			// The current branch keeps ink; accent is not a list-row voice.
			ui.Text(row).Style(s.FontSize(sz.BodySize), s.TextColor(tk.Ink), s.Shrink(1), s.MaxLines(1), s.MinWidth(0))
			if isCurrent {
				i18n.Text("✓").Style(s.FontSize(sz.BodySize), s.TextColor(tk.Ink), s.NoShrink(true))
			}
		})
	})
	btn.OnClick(func() {
		h.Open.Set(false)
		if pickerCompare(h) && h.PickCompare != nil {
			h.PickCompare(row, row)
			return
		}
		h.Pick(row)
	})
	if !pickerCompare(h) {
		btn.PopoverMenu(func(m *ui.Menu) {
			m.Item(i18n.T("Rename branch")).OnClick(func() {
				h.Open.Set(false)
				h.RenameBranch(row)
			})
			m.Item(i18n.T("Delete branch")).OnClick(func() {
				h.Open.Set(false)
				h.DeleteBranch(row)
			})
			if !isCurrent && h.MergeBranch != nil && h.RebaseBranch != nil {
				m.Separator()
				m.Item(i18n.T("Merge into Current Branch")).OnClick(func() {
					h.Open.Set(false)
					h.MergeBranch(row)
				})
				m.Item(i18n.T("Rebase Current Branch onto This")).OnClick(func() {
					h.Open.Set(false)
					h.RebaseBranch(row)
				})
			}
			if h.Copy != nil {
				m.Item(i18n.T("Copy branch name")).OnClick(func() { h.Copy(row) })
			}
			if h.SetUpstream != nil {
				remotes := h.Remotes()
				m.Separator()
				m.Submenu(i18n.T("Set Upstream…"), func(sub *ui.Menu) {
					if len(remotes) == 0 {
						sub.Item(i18n.T("No remote branches")).Disabled(true)
						return
					}
					for _, rr := range remotes {
						sub.Item(rr.Remote + "/" + rr.Name).OnClick(func() {
							h.Open.Set(false)
							h.SetUpstream(row, rr.Remote, rr.Name)
						})
					}
				})
			}
			if h.Compare != nil {
				m.Separator()
				branchCompareMenu(m, h, row)
			}
		})
	}
}

// branchCompareMenu appends the compare verbs for one ref row.
func branchCompareMenu(m *ui.Menu, h BranchPickerHost, name string) {
	m.Item(i18n.T("Compare with…")).OnClick(func() {
		h.Open.Set(false)
		h.Compare(name, "ref")
	})
	m.Item(i18n.T("Compare with Working Tree")).OnClick(func() {
		h.Open.Set(false)
		h.Compare(name, "worktree")
	})
	m.Item(i18n.T("Compare with merge base")).OnClick(func() {
		h.Open.Set(false)
		h.Compare(name, "mergebase")
	})
}

// branchCommitRefs draws the compare picker's recent-commit rows.
func branchCommitRefs(ch Chrome, h BranchPickerHost) {
	if h.Commits == nil {
		return
	}
	commits := h.Commits()
	if len(commits) == 0 {
		return
	}
	tk, sz := ch.Theme, ch.Metrics
	ui.Box().Style(s.Height(sz.XS), s.NoShrink(true))
	chrome.CapsTitle(tk, sz, "Commits")
	ui.Box().Style(s.Height(sz.XS), s.NoShrink(true))
	for _, c := range commits {
		btn := ui.ButtonBase().Key("compare-commit "+c.Rev).
			Style(s.Width(s.Fill), s.NoShrink(true), s.Height(sz.FloatRowH), s.Radius(sz.SheetRadius), chrome.RowFace(tk, false)).
			Label(c.Label)
		btn.Children(func() {
			ui.Row().Style(s.Width(s.Fill), s.Padding(0, sz.Gap, 0, sz.Gap), s.Align(s.Center), s.Gap(sz.XS)).Children(func() {
				chrome.IconEl("clock-05", sz.Icon, tk.Muted)
				ui.Text(c.Label).Style(s.FontSize(sz.BodySize), s.TextColor(tk.Ink), s.Shrink(1), s.MaxLines(1), s.MinWidth(0))
			})
		})
		btn.OnClick(func() {
			h.Open.Set(false)
			if h.PickCompare != nil {
				h.PickCompare(c.Rev, c.Label)
			}
		})
	}
}

// branchRemoteRefs draws remote-tracking branches; a click checks out the
// local tracking branch (the app owns the dirty gate).
func branchRemoteRefs(ch Chrome, h BranchPickerHost) {
	remotes := h.Remotes()
	if len(remotes) == 0 {
		return
	}
	tk, sz := ch.Theme, ch.Metrics
	compareMode := pickerCompare(h)
	ui.Box().Style(s.Height(sz.XS), s.NoShrink(true))
	chrome.CapsTitle(tk, sz, "Remote Branches")
	ui.Box().Style(s.Height(sz.XS), s.NoShrink(true))
	for _, rr := range remotes {
		short := rr.Remote + "/" + rr.Name
		remote := rr
		label := i18n.T("Check out remote branch ") + short
		if compareMode {
			label = i18n.Sprintf("Compare with %s", short)
		}
		btn := ui.ButtonBase().Key("remote "+short).
			Style(s.Width(s.Fill), s.NoShrink(true), s.Height(sz.FloatRowH), s.Radius(sz.SheetRadius), chrome.RowFace(tk, false)).
			Label(label)
		btn.Children(func() {
			ui.Row().Style(s.Width(s.Fill), s.Padding(0, sz.Gap, 0, sz.Gap), s.Align(s.Center), s.Gap(sz.XS)).Children(func() {
				chrome.IconEl("git-branch", sz.Icon, tk.Muted)
				ui.Text(short).Style(s.FontSize(sz.BodySize), s.TextColor(tk.Muted), s.Shrink(1), s.MaxLines(1), s.MinWidth(0))
			})
		})
		btn.OnClick(func() {
			h.Open.Set(false)
			h.PickRemote(remote.Remote, remote.Name)
		})
	}
}

// branchTags draws the tag management rows: new tag plus one delete row
// per tag; the delete verb is the control, the name a fact.
func branchTags(ch Chrome, h BranchPickerHost) {
	tk, sz := ch.Theme, ch.Metrics
	compareMode := pickerCompare(h)
	ui.Box().Style(s.Height(sz.XS), s.NoShrink(true))
	chrome.CapsTitle(tk, sz, "Tags")
	ui.Box().Style(s.Height(sz.XS), s.NoShrink(true))
	if !compareMode {
		newTag := ui.ButtonBase().Key("tag-new").
			Style(s.Width(s.Fill), s.NoShrink(true), s.Height(sz.FloatRowH), s.Radius(sz.SheetRadius), chrome.RowFace(tk, false)).
			Label(i18n.T("New tag"))
		newTag.Children(func() {
			ui.Row().Style(s.Width(s.Fill), s.Padding(0, sz.Gap, 0, sz.Gap), s.Align(s.Center), s.Gap(sz.XS)).Children(func() {
				chrome.IconEl("plus-sign", sz.Icon, tk.Muted)
				i18n.Text("New tag").Style(s.FontSize(sz.BodySize), s.TextColor(tk.Ink), s.NoShrink(true))
			})
		})
		newTag.OnClick(func() { h.NewTag() })
	}
	for _, tag := range h.Tags() {
		row := ui.ButtonBase().Key("tag "+tag).
			Style(s.Width(s.Fill), s.NoShrink(true), s.Height(sz.FloatRowH), s.Radius(sz.SheetRadius), chrome.RowFace(tk, false))
		row.Children(func() {
			ui.Row().Style(s.Width(s.Fill), s.Padding(0, sz.Gap, 0, sz.Gap), s.Align(s.Center), s.Gap(sz.XS)).Children(func() {
				chrome.IconEl("archive-02", sz.Icon, tk.Muted)
				ui.Text(tag).Style(s.FontSize(sz.BodySize), s.TextColor(tk.Muted), s.Shrink(1), s.MaxLines(1), s.MinWidth(0))
				ui.Spacer().Style(s.Grow(1))
				if compareMode {
					return
				}
				del := ui.ButtonBase().Key("tag-delete "+tag).
					Style(s.Width(sz.Check), s.Height(sz.Check), s.NoShrink(true), s.Radius(sz.RadiusS), s.Align(s.Center), s.Justify(s.Center)).
					Label(i18n.T("Delete tag ") + tag)
				del.Style(chrome.HoverFace(tk))
				del.Children(func() { chrome.IconEl("delete-put-back", sz.Icon, tk.Faint) })
				del.OnClick(func() {
					h.Open.Set(false)
					h.DeleteTag(tag)
				})
			})
		})
		if compareMode {
			row.OnClick(func() {
				h.Open.Set(false)
				h.Pick(tag)
			})
			continue
		}
		row.PopoverMenu(func(m *ui.Menu) {
			if h.Copy != nil {
				m.Item(i18n.T("Copy tag name")).OnClick(func() { h.Copy(tag) })
			}
			if h.Compare != nil {
				if h.Copy != nil {
					m.Separator()
				}
				branchCompareMenu(m, h, tag)
			}
		})
	}
}

// RecentsHost is one frame's recent-repositories menu data and verbs.
type RecentsHost struct {
	Open     *ui.Signal[bool]
	Query    *ui.Signal[string]
	Sel      *ui.Signal[int]
	Revealed *ui.Signal[int]
	Scroll   *ui.ScrollState

	Roots   []Recent // already filtered by the query
	Current string
	Visible int

	Pick       func(root string)
	Choose     func()
	Initialize func() // nil hides the entry (no kind can initialize)
	Clone      func() // nil hides the entry (no kind can clone)
	OpenWindow func() // opens Current in a fresh workbench window
	Invalidate func()
}

// Recents draws the recents menu: filter, rows, divider and the
// directory chooser footer. Rows use the selector family's one-line
// grammar — icon slot, name, then the parent directory as meta — so the
// full path's tail never repeats the name.
func Recents(ch Chrome, h RecentsHost, anchor ui.Rect) {
	tk, sz := ch.Theme, ch.Metrics
	ui.DialogBase(h.Open, func(backdrop, panel ui.Element) {
		backdrop.Style(s.Background(ch.Scrim))
		// The item sits at the window's bottom edge, so the panel grows
		// upward, one xs step clear of the trigger.
		chrome.FloatPlace(panel, anchor, true, sz.XS)
		roots := h.Roots
		current := h.Current
		// Keep the pick inside the narrowed list; the clamp is a derived
		// write of this build.
		if h.Sel.Peek() >= len(roots) {
			h.Sel.OwnedWrite().Set(len(roots) - 1)
		}
		if h.Sel.Peek() < 0 {
			h.Sel.OwnedWrite().Set(0)
		}
		// The shared float width; one gap step separates search, list and
		// footer, the branch picker's own rhythm.
		chrome.FloatShell(tk, sz, "Recent repositories").Style(s.Width(chrome.FloatPanelW), s.Gap(sz.Small)).Children(func() {
			_, in := chrome.FloatSearch(tk, sz, h.Query, "Filter repositories")
			in.OnChange(func() {
				h.Sel.Set(0)
				h.Revealed.Set(-1)
				h.Invalidate()
			})
			// Arrows and Enter arrive through the filter input, the same
			// contract the branch picker and the Command Center share.
			recentsKeys(in, h, roots)
			shown, shownEarly := recentsList(ch, h, roots, current)
			recentsNotes(ch, h, shown, shownEarly)
			if shown > 0 {
				ui.Divider()
			}
			if h.OpenWindow != nil && current != "" {
				recentsOpenWindow(ch, h)
			}
			recentsChooser(ch, h)
			if h.Initialize != nil {
				recentsActionRow(ch, h, "recents-init", "plus-sign", "Initialize repository…", h.Initialize)
			}
			if h.Clone != nil {
				recentsActionRow(ch, h, "recents-clone", "git-branch", "Clone repository…", h.Clone)
			}
		})
	})
}

// recentsKeys routes the filter's arrow and Enter keys over the rows.
func recentsKeys(in ui.Element, h RecentsHost, roots []Recent) {
	sel := h.Sel.Peek()
	n := len(roots)
	in.OnKey(func(ev ui.KeyEvent) bool {
		if ev.Mods != 0 {
			return false
		}
		switch ev.Key {
		case ui.KeyDown:
			if sel < n-1 {
				sel++
			}
			h.Sel.Set(sel)
			h.Invalidate()
			return true
		case ui.KeyUp:
			if sel > 0 {
				sel--
			}
			h.Sel.Set(sel)
			h.Invalidate()
			return true
		case ui.KeyEnter:
			if sel >= 0 && sel < n {
				h.Open.Set(false)
				h.Pick(roots[sel].Root)
			}
			return true
		}
		return false
	})
}

// recentsList draws the visible rows and returns how many were shown and
// how many the filter matched.
func recentsList(ch Chrome, h RecentsHost, roots []Recent, current string) (int, int) {
	sz := ch.Metrics
	sel := h.Sel.Peek()
	shown := 0
	shownEarly := len(roots)
	if shownEarly > 0 {
		// Eight rows are the menu's budget; the list scrolls past
		// them and the picked row is revealed once per pick change.
		ui.ScrollView().Style(s.Grow(1), s.MaxHeight(float32(h.Visible)*sz.FloatRowH), s.MinHeight(0)).TrackScroll(h.Scroll).
			Label("Recent repositories list").Children(func() {
			ui.Column().Style(s.Width(s.Fill)).Children(func() {
				for i, rec := range roots {
					if i >= h.Visible {
						break
					}
					shown++
					recentRow(ch, h, rec, rec.Root == current, i == sel, i)
				}
			})
		})
	}
	return shown, shownEarly
}

// recentRow draws one recent repository: name, parent directory meta and
// the current mark.
func recentRow(ch Chrome, h RecentsHost, rec Recent, isCurrent, picked bool, i int) {
	tk, sz := ch.Theme, ch.Metrics
	row := ui.ButtonBase().Key("recent-"+rec.Root).
		Style(s.Width(s.Fill), s.NoShrink(true), s.Height(sz.FloatRowH), s.Radius(sz.SheetRadius), chrome.RowFace(tk, isCurrent || picked)).
		Label(i18n.T("Recent ") + rec.Root)

	chrome.RowMark(row, isCurrent || picked, tk, sz)
	if picked && h.Revealed.Peek() != i {
		row.ScrollIntoView(ui.ScrollIntoViewOptions{})
		h.Revealed.OwnedWrite().Set(i)
	}
	row.Children(func() {
		ui.Row().Style(s.Width(s.Fill), s.Padding(0, sz.Gap, 0, sz.Gap), s.Align(s.Center), s.Gap(sz.XS)).Children(func() {
			chrome.IconEl("folder-01", sz.Icon, tk.Muted)
			ui.Text(rec.Name).Style(s.FontSize(sz.BodySize), s.TextColor(tk.Ink), s.Shrink(1), s.MaxLines(1), s.MinWidth(0), s.Ellipsis("…"))
			ui.Spacer().Style(s.Grow(1))
			// The parent directory distinguishes two
			// same-named repositories; the name already
			// carries the path's tail.
			ui.Text(rec.Parent).Style(s.Font(ch.MonoFont), s.FontSize(sz.MonoSize), s.TextColor(tk.Muted), s.Shrink(1), s.MaxLines(1), s.MinWidth(0)).
				TruncateMiddle()
			// The current mark owns a fixed trailing slot so
			// every row's meta column stays flush.
			mark := ""
			if isCurrent {
				mark = "✓"
			}
			ui.Text(mark).Style(s.FontSize(sz.BodySize), s.TextColor(tk.Ink), s.Width(sz.Icon), s.TextAlign(s.Center), s.NoShrink(true))
		})
	})
	row.OnClick(func() {
		h.Open.Set(false)
		h.Pick(rec.Root)
	})
}

// recentsNotes draws the honest empty states and the older-rows line.
func recentsNotes(ch Chrome, h RecentsHost, shown, shownEarly int) {
	tk, sz := ch.Theme, ch.Metrics
	// The honest empty states: a filter with no answer, and a
	// history that never had one.
	if shown == 0 {
		note := "No recent repositories"
		if strings.TrimSpace(h.Query.Peek()) != "" {
			note = "No repositories match"
		}
		i18n.Text(note).Style(s.FontSize(sz.BodySize), s.TextColor(tk.Muted), s.NoShrink(true), s.MaxLines(1), s.Margin(0, 0, 0, sz.Gap))
	}
	if shown > 0 && shown < shownEarly {
		i18n.Textf("… %d older", shownEarly-shown).Style(s.FontSize(sz.BodySize), s.TextColor(tk.Faint), s.Margin(sz.Gap/2, 0, 0, sz.Gap))
	}
}

// recentsOpenWindow draws the footer row that opens the current
// repository in a fresh workbench window.
func recentsOpenWindow(ch Chrome, h RecentsHost) {
	tk, sz := ch.Theme, ch.Metrics
	row := ui.ButtonBase().Key("recents-open-window").
		Style(s.Width(s.Fill), s.NoShrink(true), s.Height(sz.FloatRowH), s.Radius(sz.SheetRadius), chrome.RowFace(tk, false))
	row.Children(func() {
		ui.Row().Style(s.Width(s.Fill), s.Padding(0, sz.Gap, 0, sz.Gap), s.Align(s.Center), s.Gap(sz.XS)).Children(func() {
			chrome.IconEl("arrow-expand-02", sz.Icon, tk.Muted)
			i18n.Text("Open current repository in new window").Style(s.FontSize(sz.BodySize), s.TextColor(tk.Ink), s.NoShrink(true), s.MaxLines(1))
		})
	})
	row.OnClick(func() {
		h.Open.Set(false)
		h.OpenWindow()
	})
}

// recentsChooser draws the menu's directory-chooser footer row.
func recentsChooser(ch Chrome, h RecentsHost) {
	recentsActionRow(ch, h, "choose-directory", "folder-01", "Choose directory…", h.Choose)
}

// recentsActionRow draws one footer action row (icon, label) that runs
// onClick after closing the menu.
func recentsActionRow(ch Chrome, h RecentsHost, key, icon, label string, onClick func()) {
	tk, sz := ch.Theme, ch.Metrics
	row := ui.ButtonBase().Key(key).
		Style(s.Width(s.Fill), s.NoShrink(true), s.Height(sz.FloatRowH), s.Radius(sz.SheetRadius), chrome.RowFace(tk, false))
	row.Children(func() {
		ui.Row().Style(s.Width(s.Fill), s.Padding(0, sz.Gap, 0, sz.Gap), s.Align(s.Center), s.Gap(sz.XS)).Children(func() {
			chrome.IconEl(icon, sz.Icon, tk.Muted)
			i18n.Text(label).Style(s.FontSize(sz.BodySize), s.TextColor(tk.Ink), s.NoShrink(true), s.MaxLines(1))
		})
	})
	row.OnClick(func() {
		h.Open.Set(false)
		onClick()
	})
}
