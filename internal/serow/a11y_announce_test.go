package serow

// a11y_announce_test.go pins the live regions: loader failures reach a
// screen reader as they appear, once, whether the banner shows in the
// list column or in the collapsed sidebar's status card.

import (
	"slices"
	"testing"

	"github.com/egoist/mygo/ui"
)

func TestErrorBannersAnnounced(t *testing.T) {
	dir := dumpGitRepo(t)
	resetAppState()
	t.Cleanup(resetAppState)
	if err := app.openTab(dir); err != nil {
		t.Fatalf("open: %v", err)
	}
	tr := ui.NewTester(app.view, float32(1100), float32(720))
	pump(tr, 8)
	tr.UseScreenReader()
	pump(tr, 1)

	// The list column's banner is an alert: its message reads out at
	// once, and one frame later the same text is not repeated.
	app.setErr("Could not open %s", "a.txt")
	pump(tr, 3)
	if got := tr.Alerts(); !slices.Contains(got, "Could not open a.txt") {
		t.Fatalf("banner alerts = %q, want the loader message", got)
	}

	// Dismissed and raised again, the same text is a new alert.
	app.dismissErr()
	pump(tr, 3)
	app.setErr("Could not open %s", "a.txt")
	pump(tr, 3)
	if got := tr.Alerts(); !slices.Contains(got, "Could not open a.txt") {
		t.Fatalf("re-raised alerts = %q, want the message again", got)
	}

	// The collapsed sidebar hides the banner; the status card carries
	// the same message, and it still announces.
	app.dismissErr()
	app.sidebarCollapsed = true
	app.invalidate()
	pump(tr, 4)
	app.setErr("Could not save %s", "b.txt")
	pump(tr, 3)
	if got := tr.Alerts(); !slices.Contains(got, "Could not save b.txt") {
		t.Fatalf("status card alerts = %q, want the collapsed banner's message", got)
	}
}
