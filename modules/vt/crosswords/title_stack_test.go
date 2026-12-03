// CSI 22/23 XTWINOPS title stack; 0/2 push/pop the slot, 1 ignored.

package crosswords

import (
	"testing"
)

// feedTitles: OSC 2 set-title bytes, BEL-terminated.
func feedTitles(term *Crosswords, title string) {
	feed(term, "\x1b]2;"+title+"\x07")
}

// titleStackSeats reports the size of the model's title stack.
func titleStackSeats(term *Crosswords) int {
	return len(term.titleStack)
}

// TestTitleStackPushPopWindowSelector: 0 and 2 push/pop the title LIFO.
func TestTitleStackPushPopWindowSelector(t *testing.T) {
	for _, sel := range []string{"0", "2"} {
		term, spy, _ := newSpyTerm(2, 80, 0)
		feedTitles(term, "outer")
		feed(term, "\x1b[22;"+sel+"t")
		feedTitles(term, "leaf")
		if spy.title != "leaf" {
			t.Fatalf("selector %s: after push fed title = %q", sel, spy.title)
		}
		if n := titleStackSeats(term); n != 1 {
			t.Fatalf("selector %s: stack depth after push = %d want 1", sel, n)
		}
		feed(term, "\x1b[23;"+sel+"t")
		if term.title != "outer" || spy.title != "outer" {
			t.Fatalf("selector %s: pop restored term=%q spy=%q want outer", sel, term.title, spy.title)
		}
		if n := titleStackSeats(term); n != 0 {
			t.Fatalf("selector %s: stack depth after pop = %d want 0", sel, n)
		}
	}
}

// TestTitleStackStackedLIFO: pushes seat LIFO entries; underflow no-op.
func TestTitleStackStackedLIFO(t *testing.T) {
	term, spy, _ := newSpyTerm(2, 80, 0)
	feedTitles(term, "one")
	// No-selector push works too (ghostty needs 2 params; basco defaults).
	feed(term, "\x1b[22t")
	feedTitles(term, "two")
	feed(term, "\x1b[22;0t")
	feedTitles(term, "three")
	if n := titleStackSeats(term); n != 2 {
		t.Fatalf("stack depth after two pushes = %d want 2", n)
	}
	feed(term, "\x1b[23t")
	if term.title != "two" || spy.title != "two" {
		t.Fatalf("first pop = %q/%q want two", term.title, spy.title)
	}
	feed(term, "\x1b[23t")
	if term.title != "one" || spy.title != "one" {
		t.Fatalf("second pop = %q/%q want one", term.title, spy.title)
	}
	// Underflow: pops on empty stack leave title untouched, emit nothing.
	feed(term, "\x1b[23t")
	feed(term, "\x1b[23t")
	if term.title != "one" {
		t.Fatalf("underflow pop moved title to %q want one", term.title)
	}
	if n := titleStackSeats(term); n != 0 {
		t.Fatalf("stack depth after underflow = %d want 0", n)
	}
}

// TestTitleStackIconSelectorDivergence: ghostty ignores sel 1; basco acts
func TestTitleStackIconSelectorDivergence(t *testing.T) {
	term, spy, _ := newSpyTerm(2, 80, 0)
	feedTitles(term, "outer")
	feed(term, "\x1b[22;1t")
	feedTitles(term, "leaf")
	if n := titleStackSeats(term); n != 1 {
		t.Fatalf("22;1t ignored in basco: stack depth = %d want 1", n)
	}
	feed(term, "\x1b[23;1t")
	if term.title != "outer" || spy.title != "outer" {
		t.Fatalf("23;1t pop = %q/%q want outer", term.title, spy.title)
	}
	// Repeated icon pushes seat independent entries (2 in the atomic run).
	term2, _, _ := newSpyTerm(2, 80, 0)
	feed(term2, "\x1b[22;1t\x1b[22;1t")
	if n := titleStackSeats(term2); n != 2 {
		t.Fatalf("repeat 22;1t stack depth = %d want 2", n)
	}
}

// TestTitleStackIndexParamDivergence: ghostty keys by index; basco drops.
func TestTitleStackIndexParamDivergence(t *testing.T) {
	// Same-index push/pop round-trips the title on both sides.
	term, spy, _ := newSpyTerm(2, 80, 0)
	feedTitles(term, "outer")
	feed(term, "\x1b[22;0;5t")
	feedTitles(term, "leaf")
	feed(term, "\x1b[23;0;5t")
	if term.title != "outer" || spy.title != "outer" {
		t.Fatalf("named-index pop = %q/%q want outer", term.title, spy.title)
	}
	if n := titleStackSeats(term); n != 0 {
		t.Fatalf("stack depth after named pop = %d want 0", n)
	}

	// Cross-index pop: ghostty keeps "leaf" (stack 0 empty); basco pops slot.
	term2, _, _ := newSpyTerm(2, 80, 0)
	feedTitles(term2, "outer")
	feed(term2, "\x1b[22;0;5t")
	feedTitles(term2, "leaf")
	feed(term2, "\x1b[23;0t")
	if term2.title != "outer" {
		t.Fatalf("cross-index pop = %q want outer (single-slot model), ghostty diverges keeping leaf", term2.title)
	}
}

// TestTitleStack21tQuery: CSI 21t replies OSC l; ghostty gates it.
func TestTitleStack21tQuery(t *testing.T) {
	term, _, pty := newSpyTerm(2, 80, 0)
	feedTitles(term, "Snapshot")
	feed(term, "\x1b[21t")
	if got, want := pty.String(), "\x1b]lSnapshot\x1b\\"; got != want {
		t.Fatalf("21t reply = %q want %q", got, want)
	}
	// Extra parameters still answer (ghostty: warn + no report).
	pty.Reset()
	feed(term, "\x1b[21;1t")
	if got, want := pty.String(), "\x1b]lSnapshot\x1b\\"; got != want {
		t.Fatalf("21;1t reply = %q want %q", got, want)
	}
}

// TestTitleManySemicolonsIntact: title past 16-param fold joins intact.
func TestTitleManySemicolonsIntact(t *testing.T) {
	term, spy, _ := newSpyTerm(2, 80, 0)
	// 20 ';', 21 params — past the old 16-param fold.
	title := "a;b;c;d;e;f;g;h;i;j;k;l;m;n;o;p;q;r;s;t;u"
	feedTitles(term, title)
	if term.title != title || spy.title != title {
		t.Fatalf("title=%q spy=%q want %q", term.title, spy.title, title)
	}
}
