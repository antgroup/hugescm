package crosswords

import (
	"testing"
)

// fuzz_test.go: the crosswords fuzz seam. Seeds run as plain regression tests under every `go test`; long runs: go test ./modules/vt/crosswords/ -fuzz=FuzzDamageSoundness -fuzztime=60s (recorded in docs/serow-vt-roadmap.md).

// damageOps is the FuzzDamageSoundness chunk menu — the same surfaces the deterministic damage harness sweeps: text, wide, combining (incl. the lone-0301 target class), moves, erases, insert/delete, scroll region, alt screen.
var damageOps = []string{
	"abAB12", "中", "a中b", "́", "abc中",
	"\n", "\r", "\r\n", "\t", "\x1bD", "\x1bM", "\x08",
	"\x1b[H", "\x1b[1;1H", "\x1b[2;2H", "\x1b[3;5H",
	"\x1b[K", "\x1b[0K", "\x1b[1K", "\x1b[2K",
	"\x1b[J", "\x1b[0J", "\x1b[1J", "\x1b[2J",
	"\x1b[X", "\x1b[3X", "\x1b[P", "\x1b[2P", "\x1b[@", "\x1b[2@",
	"\x1b[L", "\x1b[2L", "\x1b[M", "\x1b[2M",
	"\x1b[2;8r", "\x1b[1;9r", "\x1b[r",
	"\x1b[?1049h", "\x1b[?1049l",
}

// FuzzDamageSoundness fuzzifies the deterministic damage-soundness harness: after every chunk, any row whose visible snapshot changed must be covered by the reported damage (per-row Dirty OR fullDamage). Under-reporting is the bug class the property targets; over-reporting is allowed.  Every 7th step also hammers a width change + a following print — the reflow-aliasing write class that shipped (the FuzzRenderStateIncremental stale-row bug could reproduce through THIS differential, not just the renderstate oracle; the deterministic harness's menu has no resize op).
func FuzzDamageSoundness(f *testing.F) {
	for _, seed := range [][]byte{
		[]byte("\x02\x1a\x20\x22"),
		[]byte("\x04\x0a\x0f\x19\x00"),
		[]byte("\x21\x22\x23\x08"),
		[]byte("\x37\x38\x09\x1b\x1c"),
	} {
		f.Add(seed)
	}
	f.Fuzz(func(t *testing.T, data []byte) {
		const rows = 12
		term := newTerm(rows, 40, rows) // scrollback so scrolls land in history
		cols := term.grid.Columns()
		prev := snapshotRows(term, rows, cols)
		for i, b := range data {
			chunk := damageOps[int(b)%len(damageOps)]
			resetDamage(term)
			feed(term, chunk)
			if i%7 == 3 {
				// width change + a following print (the aliasing write class)
				resetDamage(term)
				w := 20 + int(b)%60
				if w == 20 {
					w = 22
				}
				term.SetSize(rows, w)
				feed(term, "ab")
			}
			cols = term.grid.Columns()
			cur := snapshotRows(term, rows, cols)
			changed := rowsChanged(prev, cur)
			if !term.fullDamage {
				for _, r := range changed {
					if !rowDirty(term, r) {
						t.Fatalf("chunk %q (byte %02x, iter %d): row %d content changed but was not reported dirty (under-reporting — stale-glyphs/aliasing class)", chunk, b, i, r)
					}
				}
			}
			prev = cur
		}
	})
}

// FuzzResizeStorm drives arbitrary SetSize storms over arbitrary content — the crash/OOM guard. Reflow SEMANTICS stay pinned by the differential resize tables; this only proves the model survives.
func FuzzResizeStorm(f *testing.F) {
	for _, seed := range [][]byte{
		[]byte("hello world"),
		[]byte("世 wide\r\né marks\r\n\x1b[2J plain"),
		[]byte("\x1b[?1049hms\x1b[?1049l after"),
	} {
		f.Add(seed)
	}
	f.Fuzz(func(t *testing.T, data []byte) {
		term := newTerm(6, 20, 20)
		feed(term, string(data))
		for _, b := range data {
			term.SetSize(2+int(b)%10, 2+int(b)%30) // rows, cols
		}
		_ = term.ContentsFormatted()
	})
}

// NB: a text round-trip property (content idempotent under grow⇄shrink⇄ restore) is deliberately NOT fuzzed — shrink-merge legitimately moves the top lines into history (invisible to ContentsFormatted) and the reflow semantics themselves are pinned by the differential resize tables; a visible-screen idempotence claim is false as stated.
