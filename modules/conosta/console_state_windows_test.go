//go:build windows

package conosta

import "testing"

// TestHistoryBrowseUpDown pins corehost's browse semantics: Up walks from the newest entry, Down restores the saved in-progress input at the end.
func TestHistoryBrowseUpDown(t *testing.T) {
	s := newConsoleState()
	s.addCommand("one")
	s.addCommand("two")
	s.ResetHistoryBrowse()

	line, ok := s.BrowseUp([]byte("draft"))
	if !ok || string(line) != "two" {
		t.Fatalf("first Up = %q,%v want two,true", line, ok)
	}
	line, ok = s.BrowseUp(nil)
	if !ok || string(line) != "one" {
		t.Fatalf("second Up = %q,%v want one,true", line, ok)
	}
	line, ok = s.BrowseDown()
	if !ok || string(line) != "two" {
		t.Fatalf("Down = %q,%v want two,true", line, ok)
	}
	line, ok = s.BrowseDown()
	if !ok || string(line) != "draft" {
		t.Fatalf("final Down = %q,%v want the saved draft,true", line, ok)
	}
	if _, ok = s.BrowseDown(); ok {
		t.Fatal("Down past the saved input should not browse")
	}
}

// TestHistoryBreakBrowseRestarts pins that an edit detaches from history.
func TestHistoryBreakBrowseRestarts(t *testing.T) {
	s := newConsoleState()
	s.addCommand("one")
	s.ResetHistoryBrowse()
	if line, _ := s.BrowseUp(nil); string(line) != "one" {
		t.Fatalf("Up = %q want one", line)
	}
	s.BreakBrowse()
	if line, _ := s.BrowseUp([]byte("new")); string(line) != "one" {
		t.Fatalf("Up after break = %q want one", line)
	}
	line, ok := s.BrowseDown()
	if !ok || string(line) != "new" {
		t.Fatalf("Down after break = %q,%v want new,true", line, ok)
	}
}

// TestDefaultCodePageUTF8 pins the corehost v0.1 default: both directions start UTF-8.
func TestDefaultCodePageUTF8(t *testing.T) {
	s := newConsoleState()
	if s.inputCodePage != 65001 || s.outputCodePage != 65001 {
		t.Fatalf("default code pages = %d/%d, want 65001/65001", s.inputCodePage, s.outputCodePage)
	}
}
