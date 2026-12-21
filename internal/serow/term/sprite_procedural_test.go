package term

// sprite_procedural_test.go pins the procedural sprite cache ledger and
// the budget covering the whitelist sweep.

import "testing"

// TestProcSpriteBitmapLedger — the unit side of the cache: same key →
// same bitmap, a new physical size → a new bitmap, and the whitelist's
// unimplemented cps answer ok=false (font). The budget covers the
// whitelist's full sweep (428 claimed cps) at a 2x cell.
func TestProcSpriteBitmapLedger(t *testing.T) {
	a, ok := ProcSpriteBitmap('─', 20, 32, 0)
	if !ok {
		t.Fatal("─ did not draw")
	}
	if b, _ := ProcSpriteBitmap('─', 20, 32, 0); b != a {
		t.Fatal("same key answered two different bitmaps — the cache never hits")
	}
	if c, _ := ProcSpriteBitmap('─', 24, 32, 0); c == a {
		t.Fatal("a new physical width answered the old bitmap")
	}
	if _, ok := ProcSpriteBitmap(0xE0B4, 20, 32, 0); ok {
		t.Fatal("an unimplemented powerline cp drew — the whitelist and the table disagree")
	}
	if _, ok := ProcSpriteBitmap('a', 20, 32, 0); ok {
		t.Fatal("a non-proc cp drew")
	}
	sweep := int64(428) * int64(16*32) * 4 // every claimed cp at a 2x cell
	if sweep > ProcSpriteBudget {
		t.Fatalf("the full-family sweep (%d B) busts the %d B budget", sweep, ProcSpriteBudget)
	}
}
