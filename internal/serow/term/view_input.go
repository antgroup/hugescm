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

	"github.com/antgroup/hugescm/internal/serow/i18n"
)

// The canvas is a TextClient, and takes mygo's optional TextClient hooks
// by method set: Command for the Edit menu, PrimarySelectionText for the
// system's PRIMARY selection.
var (
	_ ui.TextClient                              = (*View)(nil)
	_ interface{ PrimarySelectionText() string } = (*View)(nil)
)

// termSearchHit is one visible search hit in viewport row coordinates.
type termSearchHit struct {
	start, end int
	active     bool
}

// searchHits buckets the open search's visible hits by viewport line, so
// the grid pass can lay their wash under the glyph ink.
func (tv *View) searchHits(lines, off int) [][]termSearchHit {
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

// InsertText puts committed input-method text into the shell.
func (tv *View) InsertText(s string, replace bool, from, to int) {
	if tv.Surf == nil || tv.Exited.Load() || s == "" {
		return
	}
	debugLog("term input text: %q (runes %d)", s, len([]rune(s)))
	tv.SendText(s)
}

// Compose leaves the uncommitted input method buffer in its own window.
func (tv *View) Compose(string, int, bool, int, int) {}

// EndComposition drops what an input method composed.
func (tv *View) EndComposition() {}

// TextInputState anchors the input method's window to the cursor cell.
func (tv *View) TextInputState() ui.TextInputState {
	return ui.TextInputState{Caret: tv.caretRect(), Multiline: true}
}

// PrimarySelectionText offers the canvas selection to the system's
// PRIMARY selection, as a TextClient (mygo 1.0's hooks): on Linux another
// app's middle click pastes what was selected here, as in GTK terminals.
// The text is read on the UI thread when a pointer event may have moved
// the selection; an unchanged selection is not read again.
func (tv *View) PrimarySelectionText() string {
	if tv.Surf == nil {
		return ""
	}
	return tv.Surf.SelectionText()
}

// Command takes the Edit menu's commands for the canvas, as a TextClient:
// the platform menu and a Tester reach select-all, copy, cut and paste
// here.
func (tv *View) Command(name string, run bool) bool {
	if tv.Surf == nil || (tv.Exited.Load() && !tv.KeepOutput) {
		return false
	}
	switch name {
	case "selectAll":
		if run {
			tv.Surf.SelectionAll()
			tv.scheduleRepaint()
		}
		return true
	case "copy", "cut":
		if !tv.hasSelection() {
			return false
		}
		if run {
			tv.copy() // a terminal's cut is its copy
		}
		return true
	case "paste":
		if tv.Exited.Load() {
			return false
		}
		if run {
			tv.paste()
		}
		return true
	}
	return false
}

// pointer handles a press, release or cancel on the canvas.
func (tv *View) pointer(ev ui.PointerEvent) {
	if tv.Surf == nil || (tv.Exited.Load() && !tv.KeepOutput) {
		return
	}
	switch ev.Kind {
	case ui.PointerMove:
		// Pressed moves arrive here (onMove hears only hovered moves); the
		// drag lanes live in pointerMoved.
		tv.pointerMoved(ev.X, ev.Y, ev.Mods, true)
		return
	case ui.PointerPress:
		// The scrollbar rides first: a hit there is scroll, not selection.
		if ev.Button == 0 && tv.ScrollbarHit(ev.X, ev.Y) {
			tv.sbDragging, tv.sbGrabY = true, ev.Y
			tv.sbOff, _ = tv.Surf.ViewportStripe()
			tv.scrollbarDrag(ev.Y)
			return
		}
		// Mouse-report mode owns the pointer; Shift+primary keeps local
		// selection.
		if tv.Surf.MouseReporting() && (ev.Button != 0 || ev.Mods&ui.Shift == 0) {
			tv.mouseButton(ev, true)
			return
		}
		if ev.Button == 1 {
			line, col := tv.cellAt(ev.X, ev.Y)
			tv.RunsMu.Lock()
			tv.menuLine, tv.menuCol = line, col
			tv.RunsMu.Unlock()
		}
		if ev.Button == 0 {
			tv.pointerDown(ev.X, ev.Y, ev.Button, ev.Mods)
		}
	case ui.PointerRelease:
		if tv.sbDragging {
			tv.sbDragging = false
			return
		}
		// A local drag ends on the primary release even when a program
		// armed mouse reporting mid-drag; otherwise it would wait for a
		// release already past.
		if ev.Button == 0 {
			tv.pointerUp()
		}
		if tv.Surf.MouseReporting() && (ev.Button != 0 || ev.Mods&ui.Shift == 0) {
			tv.mouseButton(ev, false)
			return
		}
	case ui.PointerCancel:
		tv.sbDragging, tv.dragging = false, false
	}
}

// pointerMoved extends a drag and tracks the link hover. held is true for
// a press's moves and false for hover moves, which arrive only while no
// button is down.
func (tv *View) pointerMoved(x, y float32, mods ui.Modifiers, held bool) {
	if tv.Surf == nil || (tv.Exited.Load() && !tv.KeepOutput) {
		return
	}
	if !held && (tv.dragging || tv.sbDragging) {
		// A hover move proves the release was lost (the pressed canvas
		// remounted, or mouse reporting took the pointer): end the stale
		// drag instead of selecting text as the pointer crosses the grid.
		tv.dragging, tv.sbDragging = false, false
	}
	// The context menu opens before the press reaches OnPointer; the cell
	// under the pointer is tracked on the hover moves that precede it.
	if line, col := tv.cellAt(x, y); line >= 0 {
		tv.RunsMu.Lock()
		tv.menuLine, tv.menuCol = line, col
		tv.RunsMu.Unlock()
	}
	if tv.sbDragging {
		tv.scrollbarDrag(y)
		return
	}
	tv.pointerMove(x, y)
	tv.TrackHover(x, y, mods)
}

// mouseButton hands one button event to a mouse-reporting program.
func (tv *View) mouseButton(ev ui.PointerEvent, down bool) {
	vtBtn := uint8(0)
	switch ev.Button {
	case 1:
		vtBtn = 2
	case 2:
		vtBtn = 1
	}
	line, col := tv.cellAt(ev.X, ev.Y)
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
	tv.Surf.MouseButton(uint16(col), uint16(line), vtBtn, down, mods)
}

// scrollWheel surfaces the wheel to the emulator: a mouse-reporting
// program gets the wheel as button reports, an alt-screen pager its
// arrow fan, and only an unclaimed wheel scrolls the local scrollback.
func (tv *View) scrollWheel(ev ui.ScrollEvent) bool {
	if tv.Surf == nil || ev.DY == 0 {
		return false
	}
	line, col := tv.cellAt(ev.X, ev.Y)
	tv.Surf.ScrollWheel(int32(-ev.DY*3), uint16(col), uint16(line), keys.Mods(ev.Mods))
	return true
}

// paste writes the clipboard into the shell.
func (tv *View) paste() {
	if tv.Clipboard != nil {
		tv.PasteText(tv.Clipboard())
	}
}

// hasSelection reports whether the terminal holds a text selection.
func (tv *View) hasSelection() bool {
	return tv.Surf != nil && tv.Surf.SelectionText() != ""
}

// copy takes the selection out to the clipboard, clearing it.
func (tv *View) copy() bool {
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
	// The canvas paints only on a repaint request now; the drag and its
	// clear each ask for one.
	tv.scheduleRepaint()
	return true
}

// cellAt maps pointer DIPs to viewport cells, clamped into the grid.
func (tv *View) cellAt(x, y float32) (line, col int) {
	line = int(y / max(tv.CellDipH, 1))
	col = int(x / max(tv.CellDipW, 1))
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
func (tv *View) pointerDown(x, y float32, button int, mods ui.Modifiers) bool {
	if tv.Surf == nil || button != 0 {
		return false
	}
	// Ctrl or Cmd over a link opens it; a matched path copies instead.
	if mods&(ui.Ctrl|ui.Super) != 0 {
		if line, col := tv.cellAt(x, y); line >= 0 && col >= 0 {
			if uri, ok := HyperlinkAt(tv.RS, line, col); ok {
				if LinkOpenable(uri) {
					if tv.chrome.OpenURL != nil {
						tv.chrome.OpenURL(uri)
					}
					return true
				}
				if tx := tv.SetClipboard; tx != nil {
					tx(uri)
					tv.Surf.SelectionClear()
					tv.scheduleRepaint()
					return true
				}
			}
		}
	}
	line, col := tv.cellAt(x, y)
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
	if math.Mod(float64(x), float64(max(tv.CellDipW, 1))) > float64(tv.CellDipW)/2 {
		side = vt.SideRight
	}
	tv.dragging = true
	tv.Surf.SelectionBegin(line, col, kind, side)
	tv.scheduleRepaint()
	return true
}

// pointerMove extends the drag.
func (tv *View) pointerMove(x, y float32) bool {
	// The held primary button rides the move event; extend the drag.
	if !tv.dragging || tv.Surf == nil {
		return false
	}
	line, col := tv.cellAt(x, y)
	side := vt.SideLeft
	if math.Mod(float64(x), float64(max(tv.CellDipW, 1))) > float64(tv.CellDipW)/2 {
		side = vt.SideRight
	}
	tv.Surf.SelectionUpdate(line, col, side)
	tv.scheduleRepaint()
	return true
}

// pointerUp ends the drag, keeping the selection for a copy.
func (tv *View) pointerUp() bool {
	if !tv.dragging {
		return false
	}
	tv.dragging = false
	return true
}

// TrackHover handles the plain-text hover face under Ctrl or Cmd.
func (tv *View) TrackHover(x, y float32, mods ui.Modifiers) bool {
	idle := func() bool {
		if tv.HoverLine >= 0 || tv.HoverC1 > tv.HoverC0 {
			tv.HoverLine, tv.HoverC0, tv.HoverC1 = -1, -1, -1
			tv.scheduleRepaint()
		}
		return false
	}
	if tv.dragging || tv.Surf == nil || tv.Surf.MouseReporting() || mods&(ui.Ctrl|ui.Super) == 0 {
		return idle()
	}
	line, col := tv.cellAt(x, y)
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
func (tv *View) keyDown(ev ui.KeyEvent) bool {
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
	if tv.keyReserved(ev) {
		return false // the app's shortcuts
	}
	mods := keys.Mods(ev.Mods)
	if tv.sendSpecialKey(ev, mods) {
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

// keyReserved reports chords the app owns: macOS Super shortcuts, Ctrl+
// Shift/Ctrl+Alt app chords and the PC float-pane Ctrl+Enter.
func (tv *View) keyReserved(ev ui.KeyEvent) bool {
	if runtime.GOOS == "darwin" && ev.Mods&ui.Super != 0 && ev.Key != ui.KeyC && ev.Key != ui.KeyV && ev.Key != ui.KeyA {
		return true // the app's shortcuts
	}
	// Ctrl+Shift chords belong to the app too (find, the clipboard on a PC),
	// and Ctrl+Alt chords are its pane focus moves. A shell's control keys
	// never take them. This must run before the special keys: the focus
	// moves are chords on the arrows.
	if ev.Mods&ui.Ctrl != 0 && ev.Mods&(ui.Shift|ui.Alt) != 0 {
		return true
	}
	// Ctrl+Enter is the app's float-pane chord on a PC (Cmd+Ctrl+Enter
	// there); the shell never takes it.
	return ev.Mods == ui.Ctrl && ev.Key == ui.KeyEnter
}

// sendSpecialKey sends the named and function keys the shell maps.
func (tv *View) sendSpecialKey(ev ui.KeyEvent, mods vt.Modifiers) bool {
	if k, ok := keys.SpecialKey(ev.Key); ok {
		tv.sendKey(vt.KeyEvent{Action: actionOf(ev.Repeat), Key: k, Mods: mods})
		return true
	}
	if ev.Key >= ui.KeyF1 && ev.Key <= ui.KeyF12 {
		tv.sendKey(vt.KeyEvent{Action: actionOf(ev.Repeat), Key: vt.FuncKey(uint8(ev.Key-ui.KeyF1) + 1), Mods: mods})
		return true
	}
	return false
}

func actionOf(repeat bool) vt.KeyAction {
	if repeat {
		return vt.KeyRepeat
	}
	return vt.KeyPress
}

// contextMenu builds the canvas's secondary menu for the current state.
func (tv *View) contextMenu(m *ui.Menu) {
	if tv.Surf != nil && tv.Surf.MouseReporting() {
		// The program owns the pointer: no menu items, and the press
		// forwards as a report once the next build drops the trigger.
		return
	}
	alive := tv.Surf != nil && (!tv.Exited.Load() || tv.KeepOutput)
	if !alive {
		if tv.Restart != nil {
			m.Item(i18n.T("Restart shell")).OnClick(tv.Restart)
		}
		return
	}
	if tv.Exited.Load() {
		// A finished task keeps its output readable: restart plus the
		// read-only selection verbs.
		if tv.Restart != nil {
			label := tv.RestartLabel
			if label == "" {
				label = "Restart shell"
			}
			m.Item(i18n.T(label)).OnClick(tv.Restart)
		}
		sel := tv.Surf.SelectionText()
		m.Item(i18n.T("Copy")).Disabled(sel == "").OnClick(func() { tv.copy() })
		m.Item(i18n.T("Select all")).OnClick(func() {
			tv.Surf.SelectionAll()
			tv.scheduleRepaint()
		})
		return
	}
	// Link items appear only when the pressed cell carries a link. Opening
	// obeys the same admission gate as the ctrl-click lane; copying does
	// not need one.
	if uri := tv.hyperlinkAt(tv.menuLine, tv.menuCol); uri != "" {
		if LinkOpenable(uri) {
			m.Item(i18n.T("Open link")).OnClick(func() {
				if tv.chrome.OpenURL != nil {
					tv.chrome.OpenURL(uri)
				}
			})
		}
		m.Item(i18n.T("Copy link address")).OnClick(func() {
			if tv.SetClipboard != nil {
				tv.SetClipboard(uri)
			}
		})
	}
	// The title's escape route: copy the full cwd when known.
	tv.oscMu.Lock()
	cwd := tv.cwd
	tv.oscMu.Unlock()
	if cwd != "" {
		m.Item(i18n.T("Copy path")).OnClick(func() {
			if tv.SetClipboard != nil {
				tv.SetClipboard(cwd)
			}
		})
	}
	sel := tv.Surf.SelectionText()
	m.Item(i18n.T("Copy")).Disabled(sel == "").OnClick(func() { tv.copy() })
	pasteReady := tv.Clipboard != nil && tv.Clipboard() != ""
	m.Item(i18n.T("Paste")).Disabled(!pasteReady).OnClick(func() { tv.paste() })
	m.Item(i18n.T("Select all")).OnClick(func() {
		if tv.Surf != nil {
			tv.Surf.SelectionAll()
			tv.scheduleRepaint()
		}
	})
	// Clear rides the shell's own clear: Ctrl+L, which readline and zle
	// bind to ED 2 plus home and then redraw the prompt. The bytes go
	// down the input lane as a keystroke — the child decides, so a
	// running program redraws itself instead of losing its screen — and
	// the scrollback ring stays untouched.
	m.Item(i18n.T("Clear")).OnClick(func() {
		tv.sendKey(vt.KeyEvent{Action: vt.KeyPress, Key: vt.CharKey('l'), Mods: vt.ModCtrl})
	})
}

// ---- Terminal search: state lives on this view and dies with Close ----

// OpenSearch raises the bar and focuses its input.
func (tv *View) OpenSearch() {
	tv.RunsMu.Lock()
	tv.searchOpen = true
	tv.RunsMu.Unlock()
	tv.wakeup()
	tv.searchFocusNow = true
	if tv.OnWake != nil {
		tv.OnWake()
	}
}

// CloseSearch takes the bar down and drops the matches.
func (tv *View) CloseSearch() {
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
	if tv.searchEdit != nil {
		tv.searchEdit.Set("")
	}
	tv.Self.Focus()
	tv.wakeup()
	if tv.OnWake != nil {
		tv.OnWake()
	}
}

// SearchRecalculate scans the whole grid for the current query.
func (tv *View) SearchRecalculate() {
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
func (tv *View) healSearch() {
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
func (tv *View) searchSchedule() {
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
func (tv *View) SearchNavigate(dir int) {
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
func (tv *View) SearchCountText() string {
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

// HandlePointer feeds a pointer event to the canvas, moving the drag and
// link hover included.
func (tv *View) HandlePointer(ev ui.PointerEvent) bool {
	if tv.Surf == nil {
		return false
	}
	if ev.Kind == ui.PointerMove {
		tv.pointerMoved(ev.X, ev.Y, ev.Mods, true)
		return true
	}
	tv.pointer(ev)
	return true
}

// HandlePointerMove feeds a hover pointer move with the keys held.
func (tv *View) HandlePointerMove(x, y float32, mods ui.Modifiers) {
	tv.pointerMoved(x, y, mods, false)
}

// HandleKey feeds one key press.
func (tv *View) HandleKey(ev ui.KeyEvent) bool { return tv.keyDown(ev) }

// HandleScroll feeds the wheel.
func (tv *View) HandleScroll(ev ui.ScrollEvent) bool { return tv.scrollWheel(ev) }
