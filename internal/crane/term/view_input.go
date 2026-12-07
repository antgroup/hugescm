package term

// view_input.go handles keyboard, pointer, selection, context menu and
// the scrollback search.

import (
	"fmt"
	"math"
	"runtime"
	"strings"
	"time"

	"github.com/antgroup/hugescm/internal/keys"
	"github.com/antgroup/hugescm/modules/vt"
	"github.com/egoist/mygo/ui"

	"github.com/antgroup/hugescm/internal/crane/i18n"
)

// termSearchHit is one visible search hit in viewport row coordinates.
type termSearchHit struct {
	start, end int
	active     bool
}

// searchHits buckets the open search's visible hits by viewport line, so
// the grid pass can lay their wash under the glyph ink.
func (tv *TermView) searchHits(lines, off int) [][]termSearchHit {
	tv.healSearch()
	tv.RunsMu.Lock()
	open := tv.searchOpen
	matches := append([]vt.GridMatch(nil), tv.SearchMatches...)
	idx := tv.SearchIdx
	tv.RunsMu.Unlock()
	if !open || len(matches) == 0 {
		return nil
	}
	hits := make([][]termSearchHit, lines)
	for i, m := range matches {
		v := int(m.Line) + off
		if v < 0 || v >= lines {
			continue
		}
		hits[v] = append(hits[v], termSearchHit{
			start: int(m.StartCol), end: int(m.EndCol), active: i == idx,
		})
	}
	return hits
}

// ---- input ----

// Input takes the keyboard as it comes, the way a terminal must.
func (tv *TermView) Input(ev ui.InputEvent) bool {
	if tv.Surf == nil || tv.Exited.Load() {
		return false
	}
	switch ev.Kind {
	case ui.InputKeyDown:
		debugLog("term key Down: key=%v code=%v mods=%v", ev.Key, ev.Code, ev.Mods)
		return tv.keyDown(ev)
	case ui.InputCompose:
		// The uncommitted IM buffer stays in the input method's window.
		return true
	case ui.InputText:
		debugLog("term input text: %q (runes %d)", ev.Text, len([]rune(ev.Text)))
		tv.SendText(ev.Text)
		return true
	case ui.InputPointerDown, ui.InputPointerUp:
		// The scrollbar rides first: a hit there is scroll, not selection.
		if ev.Kind == ui.InputPointerDown && ev.Button == 0 && tv.ScrollbarHit(ev.X, ev.Y) {
			x, y := 0.0, ev.Y
			_ = x
			tv.sbDragging, tv.sbGrabY = true, ev.Y
			tv.sbOff, _ = tv.Surf.ViewportStripe()
			tv.scrollbarDrag(y + (tv.sbGrabY - tv.sbGrabY))
			tv.sbDragging = true
			return true
		}
		if ev.Kind == ui.InputPointerUp && tv.sbDragging {
			tv.sbDragging = false
			return true
		}
		// Mouse-report mode owns the pointer; Shift+primary keeps local
		// selection.
		if tv.Surf.MouseReporting() && (ev.Button != 0 || ev.Mods&ui.Shift == 0) {
			vtBtn := uint8(0)
			switch ev.Button {
			case 1:
				vtBtn = 2
			case 2:
				vtBtn = 1
			}
			line, col := tv.cellAt(ev)
			mods := vt.ModEmpty
			if ev.Mods&ui.Shift != 0 {
				mods |= vt.ModShift
			}
			if ev.Mods&ui.Ctrl != 0 {
				mods |= vt.ModCtrl
			}
			if ev.Mods&ui.Alt != 0 {
				mods |= vt.ModAlt
			}
			tv.Surf.MouseButton(uint16(col), uint16(line), vtBtn, ev.Kind == ui.InputPointerDown, mods)
			return true
		}
		if ev.Button == 1 && ev.Kind == ui.InputPointerDown {
			line, col0 := tv.cellAt(ev)
			tv.RunsMu.Lock()
			tv.menuLine, tv.menuCol = line, col0
			tv.RunsMu.Unlock()
		}
		if ev.Button == 0 && ev.Kind == ui.InputPointerDown {
			return tv.pointerDown(ev)
		}
		if ev.Button == 0 && ev.Kind == ui.InputPointerUp {
			return tv.pointerUp(ev)
		}
		return false
	case ui.InputPointerMove:
		if tv.sbDragging {
			tv.scrollbarDrag(ev.Y)
			return true
		}
		dragged := tv.pointerMove(ev)
		tv.TrackHover(ev)
		return dragged
	case ui.InputCommand:
		switch ev.Text {
		case "paste", "pasteAndMatchStyle":
			tv.paste()
			return true
		case "copy", "cut":
			// A terminal has no cut: the text stays in the scrollback,
			// and the selection goes to the clipboard like Copy.
			return tv.copy()
		case "selectAll":
			if tv.Surf != nil {
				tv.Surf.SelectionAll()
				return true
			}
			return false
		}
		return false
	case ui.InputScroll:
		return tv.ScrollEvent(ev)
	}
	return false
}

// paste writes the clipboard into the shell.
func (tv *TermView) paste() {
	if tv.Clipboard != nil {
		tv.PasteText(tv.Clipboard())
	}
}

// hasSelection reports whether the terminal holds a text selection.
func (tv *TermView) hasSelection() bool {
	return tv.Surf != nil && tv.Surf.SelectionText() != ""
}

// copy takes the selection out to the clipboard, clearing it.
func (tv *TermView) copy() bool {
	if tv.Surf == nil {
		return false
	}
	text := tv.Surf.SelectionText()
	if text == "" {
		return false
	}
	if tv.SetClipboard != nil {
		tv.SetClipboard(text)
	}
	tv.Surf.SelectionClear()
	return true
}

// cellAt maps pointer DIPs to viewport cells, clamped into the grid.
func (tv *TermView) cellAt(ev ui.InputEvent) (line, col int) {
	line = int(ev.Y / max(tv.CellDipH, 1))
	col = int(ev.X / max(tv.CellDipW, 1))
	if tv.RS != nil {
		if line > tv.RS.Lines()-1 {
			line = tv.RS.Lines() - 1
		}
		if col > tv.RS.Columns()-1 {
			col = tv.RS.Columns() - 1
		}
	}
	if line < 0 {
		line = 0
	}
	if col < 0 {
		col = 0
	}
	return line, col
}

// pointerDown starts a selection on the primary button.
func (tv *TermView) pointerDown(ev ui.InputEvent) bool {
	if tv.Surf == nil || ev.Button != 0 {
		return false
	}
	// Ctrl or Cmd over a link opens it; a matched path copies instead.
	if ev.Mods&(ui.Ctrl|ui.Super) != 0 {
		if line, col := tv.cellAt(ev); line >= 0 && col >= 0 {
			if uri, ok := HyperlinkAt(tv.RS, line, col); ok {
				if LinkOpenable(uri) {
					tv.RunsMu.Lock()
					tv.PendingLink = uri
					tv.RunsMu.Unlock()
					tv.wakeup()
					return true
				}
				if tx := tv.SetClipboard; tx != nil {
					tx(uri)
					tv.Surf.SelectionClear()
					return true
				}
			}
		}
	}
	line, col := tv.cellAt(ev)
	same := time.Since(tv.lastClick) < 300*time.Millisecond && line == tv.lastLine && col == tv.lastCol
	count := 1
	if same {
		count = tv.clickCount + 1
		if count > 3 {
			count = 1
		}
	}
	tv.lastClick, tv.clickCount, tv.lastLine, tv.lastCol = time.Now(), count, line, col
	kind := vt.SelectionSimple
	switch count {
	case 2:
		kind = vt.SelectionWord
	case 3:
		kind = vt.SelectionLine
	}
	side := vt.SideLeft
	if math.Mod(float64(ev.X), float64(max(tv.CellDipW, 1))) > float64(tv.CellDipW)/2 {
		side = vt.SideRight
	}
	tv.dragging = true
	tv.Surf.SelectionBegin(line, col, kind, side)
	return true
}

// pointerMove extends the drag.
func (tv *TermView) pointerMove(ev ui.InputEvent) bool {
	// The held primary button rides the move event; extend the drag.
	if !tv.dragging || tv.Surf == nil || ev.Button != 0 {
		return false
	}
	line, col := tv.cellAt(ev)
	side := vt.SideLeft
	if math.Mod(float64(ev.X), float64(max(tv.CellDipW, 1))) > float64(tv.CellDipW)/2 {
		side = vt.SideRight
	}
	tv.Surf.SelectionUpdate(line, col, side)
	return true
}

// pointerUp ends the drag, keeping the selection for a copy.
func (tv *TermView) pointerUp(ev ui.InputEvent) bool {
	if !tv.dragging {
		return false
	}
	tv.dragging = false
	return true
}

// TrackHover handles the plain-text hover face under Ctrl or Cmd.
func (tv *TermView) TrackHover(ev ui.InputEvent) bool {
	idle := func() bool {
		if tv.HoverLine >= 0 || tv.HoverC1 > tv.HoverC0 {
			tv.HoverLine, tv.HoverC0, tv.HoverC1 = -1, -1, -1
			tv.scheduleRepaint()
		}
		return false
	}
	if tv.dragging || tv.Surf == nil || tv.Surf.MouseReporting() || ev.Mods&(ui.Ctrl|ui.Super) == 0 {
		return idle()
	}
	line, col := tv.cellAt(ev)
	if line < 0 || line >= tv.RS.Lines() || col < 0 || col >= tv.RS.Columns() {
		return idle()
	}
	if cell := tv.RS.Cell(line, col); cell.HasHyperlink() {
		return idle() // the accent hairline already paints the link
	}
	_, c0, c1, ok := PlainLinkSpanAt(tv.RS, line, col)
	if !ok {
		return idle()
	}
	if tv.HoverLine != line || tv.HoverC0 != c0 || tv.HoverC1 != c1 {
		tv.HoverLine, tv.HoverC0, tv.HoverC1 = line, c0, c1
		tv.scheduleRepaint()
	}
	return true
}

// keyDown maps a key press to a VT event.
func (tv *TermView) keyDown(ev ui.InputEvent) bool {
	// The clipboard chords are element shortcuts (see view). Windows'
	// plain Ctrl+C is the exception: it copies a selection and without
	// one falls through to the shell's interrupt.
	if runtime.GOOS == "windows" && ev.Mods == ui.Ctrl && ev.Key == ui.KeyC && tv.hasSelection() {
		tv.copy()
		return true
	}
	if ev.Key == ui.KeyUnknown {
		return false // a modifier on its own
	}
	if runtime.GOOS == "darwin" && (ev.Mods&ui.Super != 0) && ev.Key != ui.KeyC && ev.Key != ui.KeyV && ev.Key != ui.KeyA {
		return false // the app's shortcuts
	}
	mods := keys.Mods(ev.Mods)
	if k, ok := keys.SpecialKey(ev.Key); ok {
		tv.sendKey(vt.KeyEvent{Action: actionOf(ev.Repeat), Key: k, Mods: mods})
		return true
	}
	if ev.Key >= ui.KeyF1 && ev.Key <= ui.KeyF12 {
		tv.sendKey(vt.KeyEvent{Action: actionOf(ev.Repeat), Key: vt.FuncKey(uint8(ev.Key-ui.KeyF1) + 1), Mods: mods})
		return true
	}
	if ev.Mods&ui.Ctrl != 0 {
		if ch, ok := keys.CharKey(ev.Key); ok {
			// Ctrl+P passes through for the Command Center; other control keys stay.
			if ch == 'p' && ev.Mods == ui.Ctrl {
				return false
			}
			tv.sendKey(vt.KeyEvent{Action: actionOf(ev.Repeat), Key: vt.CharKey(ch), Mods: mods &^ vt.ModAlt})
			return true
		}
	}
	return false
}

func actionOf(repeat bool) vt.KeyAction {
	if repeat {
		return vt.KeyRepeat
	}
	return vt.KeyPress
}

// ScrollEvent surfaces the wheel to the emulator: a mouse-reporting
// program gets the wheel as button reports, an alt-screen pager its
// arrow fan, and only an unclaimed wheel scrolls the local scrollback.
func (tv *TermView) ScrollEvent(ev ui.InputEvent) bool {
	if ev.DY == 0 {
		return false
	}
	line, col := tv.cellAt(ev)
	tv.Surf.ScrollWheel(int32(-ev.DY*3), uint16(col), uint16(line), keys.Mods(ev.Mods))
	return true
}

// contextMenu builds the canvas's secondary menu for the current state.
func (tv *TermView) contextMenu(m *ui.Menu) {
	alive := tv.Surf != nil && !tv.Exited.Load()
	if !alive {
		if tv.Restart != nil {
			if m.Item(i18n.T("Restart shell")).Chosen() {
				tv.Restart()
			}
		}
		return
	}
	// Link items appear only when the pressed cell carries a link. Opening
	// obeys the same admission gate as the ctrl-click lane; copying does
	// not need one.
	if uri := tv.hyperlinkAt(tv.menuLine, tv.menuCol); uri != "" {
		if LinkOpenable(uri) {
			if it := m.Item(i18n.T("Open link")); it != nil {
				it.Chosen()
				if it.Chosen() {
					tv.RunsMu.Lock()
					tv.PendingLink = uri
					tv.RunsMu.Unlock()
					tv.wakeup()
				}
			}
		}
		if it := m.Item(i18n.T("Copy link address")); it != nil {
			it.Chosen()
			if it.Chosen() {
				if tv.SetClipboard != nil {
					tv.SetClipboard(uri)
				}
			}
		}
	}
	// The title's escape route: copy the full cwd when known.
	tv.oscMu.Lock()
	cwd := tv.cwd
	tv.oscMu.Unlock()
	if cwd != "" {
		if it := m.Item(i18n.T("Copy path")); it != nil {
			if it.Chosen() {
				if tv.SetClipboard != nil {
					tv.SetClipboard(cwd)
				}
			}
		}
	}
	sel := tv.Surf.SelectionText()
	if it := m.Item(i18n.T("Copy")); it != nil {
		it.Disabled(sel == "").Chosen()
		if sel != "" && it.Chosen() {
			tv.copy()
		}
	}
	pasteReady := tv.Clipboard != nil && tv.Clipboard() != ""
	if it := m.Item(i18n.T("Paste")); it != nil {
		it.Disabled(!pasteReady).Chosen()
		if pasteReady && it.Chosen() {
			tv.paste()
		}
	}
	if it := m.Item(i18n.T("Select all")); it != nil {
		it.Chosen()
		if it.Chosen() {
			tv.Surf.SelectionAll()
		}
	}
	// Clear rides the shell's own clear: Ctrl+L, which readline and zle
	// bind to ED 2 plus home and then redraw the prompt. The bytes go
	// down the input lane as a keystroke — the child decides, so a
	// running program redraws itself instead of losing its screen — and
	// the scrollback ring stays untouched.
	if it := m.Item(i18n.T("Clear")); it != nil {
		it.Chosen()
		if it.Chosen() {
			tv.sendKey(vt.KeyEvent{Action: vt.KeyPress, Key: vt.CharKey('l'), Mods: vt.ModCtrl})
		}
	}
}

// ---- Terminal search: state lives on this view and dies with Close ----

// OpenSearch raises the bar and focuses its input.
func (tv *TermView) OpenSearch() {
	tv.RunsMu.Lock()
	tv.searchOpen = true
	tv.RunsMu.Unlock()
	tv.wakeup()
	tv.searchFocusNow = true
}

// CloseSearch takes the bar down and drops the matches.
func (tv *TermView) CloseSearch() {
	tv.RunsMu.Lock()
	tv.searchOpen, tv.SearchIdx = false, -1
	tv.SearchMatches, tv.SearchEdit = nil, ""
	// The input leaves the tree with the bar, so its focus goes nowhere;
	// the canvas must take the keyboard back on the next build.
	tv.canvasFocusNow = true
	if tv.searchTimer != nil {
		tv.searchTimer.Stop()
		tv.searchTimer = nil
	}
	tv.RunsMu.Unlock()
	tv.wakeup()
}

// SearchRecalculate scans the whole grid for the current query.
func (tv *TermView) SearchRecalculate() {
	tv.RunsMu.Lock()
	q := tv.SearchEdit
	tv.RunsMu.Unlock()
	if tv.Surf == nil || q == "" {
		tv.RunsMu.Lock()
		tv.SearchMatches, tv.SearchIdx, tv.SearchEpoch = nil, -1, 0
		tv.RunsMu.Unlock()
		tv.wakeup()
		return
	}
	matches, epoch := tv.Surf.SearchGridStamped(q, vt.SearchOptions{})
	tv.RunsMu.Lock()
	tv.SearchMatches, tv.SearchEpoch = matches, epoch
	if len(matches) > 0 {
		if tv.SearchIdx < 0 || tv.SearchIdx >= len(matches) {
			tv.SearchIdx = 0
		}
	} else {
		tv.SearchIdx = -1
	}
	tv.RunsMu.Unlock()
	tv.wakeup()
}

// healSearch rescans when the grid's epoch moved, throttled to 100ms.
func (tv *TermView) healSearch() {
	if tv.Surf == nil {
		return
	}
	tv.RunsMu.Lock()
	open, q, stamped, at := tv.searchOpen, tv.SearchEdit, tv.SearchEpoch, tv.searchHealAt
	tv.RunsMu.Unlock()
	if !open || q == "" {
		return
	}
	if stamped != 0 && stamped == tv.Surf.SearchEpoch() {
		return
	}
	if !at.IsZero() && time.Since(at) < 100*time.Millisecond {
		return
	}
	tv.RunsMu.Lock()
	tv.searchHealAt = time.Now()
	tv.RunsMu.Unlock()
	tv.SearchRecalculate()
}

// searchSchedule debounces live typing to one 150ms rescan.
func (tv *TermView) searchSchedule() {
	tv.RunsMu.Lock()
	defer tv.RunsMu.Unlock()
	if tv.searchTimer != nil {
		tv.searchTimer.Stop()
	}
	tv.searchTimer = time.AfterFunc(150*time.Millisecond, func() {
		tv.SearchRecalculate()
	})
}

// SearchNavigate walks the matches and scrolls the hit into view.
func (tv *TermView) SearchNavigate(dir int) {
	tv.RunsMu.Lock()
	n := len(tv.SearchMatches)
	tv.RunsMu.Unlock()
	if n == 0 || tv.Surf == nil {
		return
	}
	tv.RunsMu.Lock()
	next := (tv.SearchIdx + dir + n) % n
	tv.SearchIdx = next
	m := tv.SearchMatches[next]
	tv.SearchEpoch = 0 // resealed below if the epoch still matches
	tv.RunsMu.Unlock()
	tv.Surf.ScrollToLine(m.Line)
	tv.wakeup()
}

// SearchCountText renders the panel's counter.
func (tv *TermView) SearchCountText() string {
	tv.RunsMu.Lock()
	defer tv.RunsMu.Unlock()
	q := strings.TrimSpace(tv.SearchEdit)
	if q == "" {
		return ""
	}
	if len(tv.SearchMatches) == 0 {
		return "no matches"
	}
	idx := tv.SearchIdx + 1
	if idx <= 0 {
		idx = 1
	}
	return fmt.Sprintf("%d/%d", idx, len(tv.SearchMatches))
}
