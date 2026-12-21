package vtinput

import "testing"

// textOf renders the down-key characters a feed produced.
func textOf(events []Event) string {
	out := make([]rune, 0, len(events))
	for _, ev := range events {
		if ev.Kind == EventKey && ev.KeyEvent.Down && ev.KeyEvent.Char != 0 {
			out = append(out, rune(ev.KeyEvent.Char))
		}
	}
	return string(out)
}

// TestChineseRawText pins the IME commit lane: raw UTF-8 becomes one key event per code point.
func TestChineseRawText(t *testing.T) {
	p := New()
	if got := textOf(p.FeedEvents([]byte("你哈"))); got != "你哈" {
		t.Fatalf("text = %q, want 你哈", got)
	}
}

// TestChineseWin32Record pins the win32-input lane: Uc carries the full UTF-16 unit.
func TestChineseWin32Record(t *testing.T) {
	p := New()
	events := p.FeedEvents([]byte("\x1b[0;0;20320;1;0;1_"))
	if got := textOf(events); got != "你" {
		t.Fatalf("text = %q, want 你", got)
	}
}

// TestTerminalReplyIsForwardedAsText pins the fallback that lets a raw-read app see terminal
// replies: an unrecognized CSI is typed into the console as its literal bytes.
func TestTerminalReplyIsForwardedAsText(t *testing.T) {
	p := New()
	if got := textOf(p.FeedEvents([]byte("\x1b[?9001;1$y"))); got != "\x1b[?9001;1$y" {
		t.Fatalf("reply forwarded as %q", got)
	}
}
