package serow

import (
	"strings"
	"testing"
	"time"

	"github.com/antgroup/hugescm/internal/serow/views"
)

// TestShortAgo pins the list-row relative time voice.
func TestShortAgo(t *testing.T) {
	cases := []struct {
		off  time.Duration
		want string
	}{
		{30 * time.Second, "now"},
		{5 * time.Minute, "5m"},
		{59 * time.Minute, "59m"},
		{2 * time.Hour, "2h"},
		{23 * time.Hour, "23h"},
		{3 * 24 * time.Hour, "3d"},
		{6 * 24 * time.Hour, "6d"},
	}
	for _, tc := range cases {
		if got := views.ShortAgo(time.Now().Add(-tc.off)); got != tc.want {
			t.Errorf("views.ShortAgo(-%v) = %q, want %q", tc.off, got, tc.want)
		}
	}
	// Calendar dates drop the weekday and year inside 44 DIP.
	now := time.Now()
	if got := views.ShortAgo(now.Add(-30 * 24 * time.Hour)); got != now.Add(-30*24*time.Hour).Format("Jan 2") {
		t.Errorf("a month-old stamp reads a date, got %q", got)
	}
	old := now.AddDate(-1, 0, 0)
	if got := views.ShortAgo(old); got != old.Format("'06") {
		t.Errorf("a year-old stamp drops to '06, got %q", got)
	}
	if relTime(time.Now().Add(-2*time.Hour)) == "2h" {
		t.Errorf("the prose voice lost its words")
	}
}

// TestMidEllipsize keeps both ends of a host@path label.
func TestMidEllipsize(t *testing.T) {
	long := "admin@egumomng-0-006000070141:/tmp/TestDumpShell3887777286/001"
	got := midEllipsize(long, 30)
	r := []rune(got)
	if len(r) != 30 || !strings.HasPrefix(got, "admin@e") || !strings.HasSuffix(got, "/001") || !strings.Contains(got, "…") {
		t.Errorf("midEllipsize kept the wrong halves: %q", got)
	}
	if s := midEllipsize("short title", 30); s != "short title" {
		t.Errorf("a fitting label was touched: %q", s)
	}
	if s := midEllipsize(long, 2); s == "" {
		t.Errorf("the degenerate budget produced nothing")
	}
}
