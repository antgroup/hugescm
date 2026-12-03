// surface_notification_test.go — the Surface OSC 99 close-report seam: a host-dismissed notification replays the kitty close report through delegate.Output after the lock.
package vt

import "testing"

func TestSurfaceNotificationClosedReport(t *testing.T) {
	d := &captureDelegate{}
	s := newTestSurfaceWith(t, d, 40, 5, 1000)
	s.Inject([]byte("\x1b]99;i=r1:c=1:d=1:p=title;Hi\x1b\\"))
	s.NotificationClosed("unknown") // never asked: silence
	if d.out.Len() != 0 {
		t.Fatalf("unrequested close report leaked: %q", d.out.String())
	}
	s.NotificationClosed("r1")
	if got := d.out.String(); got != "\x1b]99;i=r1:p=close;\x1b\\" {
		t.Fatalf("close report %q", got)
	}
	d.out.Reset()
	s.NotificationClosed("r1") // consumed: silence
	if d.out.Len() != 0 {
		t.Fatalf("duplicate close report: %q", d.out.String())
	}
}
