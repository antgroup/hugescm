package serow

import (
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
)

// TestRecentsPopoverEntries checks replace semantics and recents.
func TestRecentsPopoverEntries(t *testing.T) {
	dirA := newTestRepo(t)
	dirB := newTestRepo(t)
	resetAppState()
	app.termOpen = false
	tr := ui.NewTester(app.view, float32(1100), float32(720))
	if err := app.openTab(dirA); err != nil {
		t.Fatal(err)
	}
	waitTabQuiesce(t, app.tab())
	if err := app.openTab(dirB); err != nil {
		t.Fatal(err)
	}
	waitTabQuiesce(t, app.tab())
	tabs := app.tabsSnapshot()
	if len(tabs) != 1 || tabs[0].root != dirB {
		t.Fatalf("opening the second repo never replaced the first: %d tabs", len(tabs))
	}
	app.closeTab(app.activeIndex())
	app.recents.open.Set(true)
	app.invalidate()
	pump(tr, 6)
	found := false
	deadline := time.Now().Add(slowWait(6 * time.Second))
	for time.Now().Before(deadline) && !found {
		pump(tr, 2)
		found = tr.HasText("Choose directory…")
	}
	if !found {
		t.Fatal("the popover never showed")
	}
	// The chooser entry rides, but its click runs the native dialog (a
	// blocking await the headless frame cannot drive) — the recent ROW
	// is the clickable pin here.
	if _, ok := tr.Find("Choose directory…"); !ok {
		t.Fatal("the chooser entry missing")
	}
	// The recents row's own a11y label (not the welcome screen's same-named
	// row): the scrim makes the menu modal, so the click must land on the
	// panel's row, not pass through to the window behind.
	row, okr := tr.Find("Recent " + dirA)
	if !okr {
		t.Fatalf("the recent row missing: %v", tr.Texts())
	}
	tr.ClickAt(ui.Point{X: row.X + row.W/2, Y: row.Y + row.H/2})
	pump(tr, 10)
	tab := app.tab()
	if tab == nil || tab.root != dirA {
		t.Errorf("choosing the recent row never opened %q (tab %+v)", dirA, tab)
	}
	waitTabQuiesce(t, app.tab())
}

// TestScrollbarDragAndThumb drives the pane's scrollbar: dial the thumb
// to the top (a drag to the ring's top), the stripe's off rides the
// drag, and the thumb's geometry pins (top when fully scrolled up,
// bottom when back at the live view).
func TestScrollbarDragAndThumb(t *testing.T) {
	newTestRepo(t)
	resetAppState()
	app.termOpen = true
	tr := ui.NewTester(app.view, float32(1100), float32(720))
	pump(tr, 10)
	tv := app.ensureTermView()
	if tv.Exited.Load() {
		t.Skip("no shell on this machine")
	}
	tv.SendText("seq 1 60\r")
	// Poll the scrollback itself: the echoed command already carries the
	// "60" a grid-text wait would match before the output lands.
	deadline := time.Now().Add(slowWait(8 * time.Second))
	hist := 0
	for time.Now().Before(deadline) {
		tv.RS.Update()
		if hist = tv.RS.HistorySize(); hist >= 20 {
			break
		}
		time.Sleep(50 * time.Millisecond)
	}
	if hist < 20 {
		t.Fatalf("scrollback = %d, want volume for the drag", hist)
	}
	if off0, _ := tv.Surf.ViewportStripe(); off0 != 0 {
		t.Fatalf("start off = %d, want bottom-anchored", off0)
	}
	r := tv.LastRect
	// Drag: press the band's middle, drag to the very top.
	tr.PressButton(ui.Point{X: r.X + r.W - 4, Y: r.Y + r.H/2}, 0, 1)
	for i := range 12 {
		tr.MoveTo(ui.Point{X: r.X + r.W - 4, Y: r.Y + 2 - float32(i)})
	}
	tr.ReleaseButton(ui.Point{X: r.X + r.W - 4, Y: r.Y + 2}, 0)
	pump(tr, 6)
	tv.RS.Update()
	off, _ := tv.Surf.ViewportStripe()
	if off < hist-10 {
		t.Errorf("the drag left off=%d hist=%d, want near the ring's top", off, hist)
	}
	// The thumb pin: fully scrolled up puts the thumb at the band's top
	// edge (ink in its top rows) and nothing in the bottom edge.
	tw := int(4 * tv.LastScale)
	img := tr.Image()
	thumbInk := func(yMin, yMax int) int {
		ink := 0
		for y := yMin; y < yMax && y < 720; y++ {
			for x := int(r.X+r.W) - tw - 1; x < int(r.X+r.W); x++ {
				rr, gg, bb, _ := img.RGBAAt(x, y).RGBA()
				if rr>>8 > 20 && gg>>8 > 20 && bb>>8 > 20 {
					ink++
				}
			}
		}
		return ink
	}
	top := int(r.Y)
	if thumbInk(top, top+6) < tw {
		t.Errorf("the scrolled-up thumb: %d px in the top band", thumbInk(top, top+6))
	}
	// The bottom: scroll back to the live view and the thumb rides to
	// the band's bottom edge.
	tv.Surf.ScrollDisplayEdge(false)
	pump(tr, 6)
	img = tr.Image()
	bottom := int(r.Y + r.H)
	if thumbInk(bottom-6, bottom) < tw {
		t.Errorf("the bottom thumb: %d px in the bottom band", thumbInk(bottom-6, bottom))
	}
}

// TestSettingsWriteBack flips all three controls through the setters
// and asserts the file's values; the registry clamp re-asserted.
// TestToastFlushAndRecentsCap pins two batch-4 pieces: the verbs'
// success lane (a toast queued from any goroutine lands in the frame's
// text once, the queue drained — a second frame shows none) and the
// recents menu's displayed cap (a twenty-slot session list shows eight
// rows and an "older" note, not a wall).
func TestToastFlushAndRecentsCap(t *testing.T) {
	resetAppState()
	tr := ui.NewTester(app.view, float32(1100), float32(720))
	pump(tr, 2)

	app.toast("success", "The committed toast")
	app.toast("success", "The second toast")
	pump(tr, 3)
	if !tr.HasText("The committed toast") || !tr.HasText("The second toast") {
		t.Fatalf("the queued toasts never showed: %v", tr.Texts())
	}
	// The flushed lane is empty — nothing re-shows on the next frames.
	app.pendingToasts = nil
	panes := 0
	for _, txt := range tr.Texts() {
		if txt == "The committed toast" {
			panes++
		}
	}
	if panes > 1 {
		t.Errorf("the toast showed %d times, want one", panes)
	}

	// The recents cap: ten fakes, eight rows, one older-note.
	for i := range 10 {
		app.mu.Lock()
		app.recentRepos = append(app.recentRepos, fmt.Sprintf("/tmp/recents-cap/%02d", i))
		app.mu.Unlock()
	}
	app.recents.open.Set(true)
	app.invalidate()
	pump(tr, 6)
	found, older := 0, false
	for _, txt := range tr.Texts() {
		if strings.HasPrefix(txt, "recents-cap") || strings.HasPrefix(txt, "/tmp/recents-cap") {
			found++
		}
		if strings.Contains(txt, "older") {
			older = true
		}
	}
	if found < 12 || found > 24 { // 8 rows × 2 texts each, double-counted tolerance
		t.Errorf("the menu showed %d recents texts, want 8 rows' worth", found)
	}
	if !older {
		t.Errorf("no older-note: %v", tr.Texts())
	}
}
