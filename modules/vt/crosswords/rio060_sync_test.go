package crosswords

import (
	"testing"
)

// rio060_sync_test.go — rio 0.6.0 behaviors: cursor-style damage, unclaimed APC hook, sixel ?1070 private palette.

func TestCursorStyleChangesDamageCursorRow(t *testing.T) {
	term := newTerm(4, 20, 0)
	feed(term, "hello")
	resetDamage(term)
	feed(term, "\x1b[6 q") // beam steady: shape change
	if !rowDirty(term, 0) {
		t.Fatal("DECSCUSR shape change did not damage the cursor row")
	}
	resetDamage(term)
	feed(term, "\x1b[6 q") // same style: no damage
	if rowDirty(term, 0) {
		t.Fatal("repeating the current DECSCUSR style damaged the row")
	}
	feed(term, "\x1b[?12h") // blink on
	if !rowDirty(term, 0) {
		t.Fatal("?12h blink change did not damage the cursor row")
	}
	resetDamage(term)
	feed(term, "\x1b]50;CursorShape=0\x07") // OSC 50 block
	if !rowDirty(term, 0) {
		t.Fatal("OSC 50 shape change did not damage the cursor row")
	}
	resetDamage(term)
	feed(term, "\x1b[?25l") // hide cursor
	if !rowDirty(term, 0) {
		t.Fatal("DECTCEM hide did not damage the cursor row")
	}
}

func TestUnclaimedAPCHook(t *testing.T) {
	term := newTerm(3, 20, 0)
	var bodies []string
	var truncs []bool
	term.SetUnclaimedAPC(4, func(data []byte, truncated bool) {
		bodies = append(bodies, string(data))
		truncs = append(truncs, truncated)
	})
	feed(term, "\x1b_hello world\x1b\\") // cut to 4 bytes
	feed(term, "\x1b_abc\x1b\\")         // whole
	feed(term, "\x1b_\x1b\\")            // empty: not delivered
	feed(term, "\x1b_Ga=q\x1b\\")        // kitty: claimed
	feed(term, "\x1b_25a1;s\x1b\\")      // glyc: claimed
	feed(term, "\x1b_25a1\x1b\\")        // ends inside 25a1;: unclaimed
	if len(bodies) != 3 || bodies[0] != "hell" || !truncs[0] || bodies[1] != "abc" || truncs[1] || bodies[2] != "25a1" {
		t.Fatalf("unclaimed bodies=%q truncs=%v", bodies, truncs)
	}
	term.SetUnclaimedAPC(0, func([]byte, bool) { t.Fatal("hook fired with maxBytes=0") })
	feed(term, "\x1b_ignored\x1b\\")
}

func TestSixel1070PrivatePaletteLeavesSharedIntact(t *testing.T) {
	term, _, _ := newSpyTerm(5, 20, 0)
	// Shared palette gets register 1 = red.
	feedSixel(t, term, "\"1;1;1;6#1;2;100;0;0~")
	// Private palette raster redefines register 1 = green and draws; shared must stay red.
	feed(term, "\x1b[?1070h")
	feedSixel(t, term, "\"1;1;1;6#1;2;0;100;0~")
	feed(term, "\x1b[?1070l")
	// The shared palette raster draws register 1 without defining it: must be red, not green.
	feedSixel(t, term, "\"1;1;1;6#1~")
	images := term.ReadGraphics()
	if len(images) != 3 {
		t.Fatalf("graphics=%d want 3", len(images))
	}
	pix := images[2].Data.Pixels
	if len(pix) < 4 || pix[0] != 255 || pix[1] != 0 || pix[2] != 0 || pix[3] != 255 {
		t.Fatalf("post-private shared register 1=(%v) want red", pix[:min(len(pix), 4)])
	}
}
