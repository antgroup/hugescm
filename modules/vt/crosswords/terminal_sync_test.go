package crosswords

import (
	"strings"
	"testing"
	"time"
)

// advance feeds raw bytes through the sync-aware [Crosswords.Advance] entry term by term — the path the host Surface uses, which honors DECSET ?2026. (feed/parser.New.Advance bypasses sync; fine for tests that never BSU.)
func advance(term *Crosswords, s string) {
	term.Advance([]byte(s))
}

func TestSyncArmsBuffersFlushes(t *testing.T) {
	term := newTerm(2, 8, 0)
	advance(term, "\x1b[?2026h") // BSU → adds the deadline (sync armed).
	if deadline, pending := term.SyncTimeout(); !pending || deadline.IsZero() {
		t.Fatalf("BSU did not arm: deadline=%v pending=%v", deadline, pending)
	}
	advance(term, "AB") // armed → buffered, not parsed.
	body := string(rowRunes(term, 0))
	if strings.TrimSpace(body) != "" {
		t.Fatalf("buffered bytes leaked to the screen before ESU: %q", body)
	}
	advance(term, "\x1b[?2026l") // ESU → flush the buffered frame.
	assertRow(t, term, 0, "AB", "post-ESU flush")
	if _, pending := term.SyncTimeout(); pending {
		t.Fatal("ESU did not disarm the sync")
	}
}

func TestSyncBuffersAcrossChunks(t *testing.T) {
	term := newTerm(2, 8, 0)
	advance(term, "\x1b[?2026h")
	advance(term, "AB")
	advance(term, "CD")
	if got := strings.TrimSpace(string(rowRunes(term, 0))); got != "" {
		t.Fatalf("buffered too early: %q", got)
	}
	advance(term, "\x1b[?2026l")
	assertRow(t, term, 0, "ABCD", "multi-chunk flush")
}

func TestSyncBsuExtend(t *testing.T) {
	// A second BSU inside the buffered region extends the update: the deadline refreshes, the buffer keeps growing, and nothing is flushed. The retained frame flushes in a later cycle (StopSync here; in production the next chunk's advanceSyncCsi or the expiry fallback).
	term := newTerm(2, 12, 0)
	advance(term, "\x1b[?2026h")
	advance(term, "AB")
	deadline1, _ := term.SyncTimeout()
	advance(term, "\x1b[?2026hCD") // second BSU → extend
	deadline2, pending := term.SyncTimeout()
	if !pending {
		t.Fatal("extend disarmed instead of refreshing")
	}
	if deadline2.Before(deadline1) {
		t.Fatalf("extend did not refresh deadline: %v -> %v", deadline1, deadline2)
	}
	if got := strings.TrimSpace(string(rowRunes(term, 0))); got != "" {
		t.Fatalf("extend leaked to the screen: %q", got)
	}
	// StopSync flushes the whole retained frame (incl. the inline BSU, whose mid-parse re-arm clearSync tears down — the None-branch contract).
	term.StopSync()
	assertRow(t, term, 0, "ABCD", "extend flush via StopSync")
	if _, pending := term.SyncTimeout(); pending {
		t.Fatal("StopSync left sync armed after extend flush")
	}
}

func TestSyncDegenerateOneChunk(t *testing.T) {
	// A BSU…ESU pair in a single Advance chunk arms-then-disarms within one parser.Advance pass; the content is parsed immediately (no buffering, since sync only redirects SUBSEQUENT chunks).
	term := newTerm(2, 8, 0)
	advance(term, "\x1b[?2026hAB\x1b[?2026l")
	assertRow(t, term, 0, "AB", "single-chunk BSU…ESU")
	if _, pending := term.SyncTimeout(); pending {
		t.Fatal("single-chunk pair left sync armed")
	}
}

func TestSyncStrayESU(t *testing.T) {
	term := newTerm(2, 8, 0)
	advance(term, "A")
	advance(term, "\x1b[?2026l") // stray ESU, no prior BSU → disarm no-op.
	assertRow(t, term, 0, "A", "stray ESU")
	if _, pending := term.SyncTimeout(); pending {
		t.Fatal("stray ESU armed sync")
	}
}

func TestSyncStopExternal(t *testing.T) {
	// A host event loop can flush at the deadline via StopSync.
	term := newTerm(2, 8, 0)
	advance(term, "\x1b[?2026h")
	advance(term, "AB")
	if got := strings.TrimSpace(string(rowRunes(term, 0))); got != "" {
		t.Fatalf("buffered before Stop: %q", got)
	}
	term.StopSync()
	assertRow(t, term, 0, "AB", "StopSync flush")
	if _, pending := term.SyncTimeout(); pending {
		t.Fatal("StopSync left sync armed")
	}
	// The poison pill: the buffer/scratch re-init cleanly for a second update.
	advance(term, "\x1b[?2026h")
	advance(term, "C\x1b[?2026l")
	assertRow(t, term, 0, "ABC", "second update after StopSync")
}

func TestSyncOverflowFlushes(t *testing.T) {
	// Shrinking the cap turns a modest fixture into an overflow close to the 2 MiB cap. The overflow branch ends the update and parses bytes normally.
	save := syncBufferSize
	syncBufferSize = 10 // keep one slot for `>= SIZE-1` overflow math
	t.Cleanup(func() { syncBufferSize = save })

	term := newTerm(2, 12, 0)
	advance(term, "\x1b[?2026h")
	// `len(buffer)+len(b) >= 9` crosses the cap → flush buffer + parse b.
	advance(term, "ABCDEFGHIJ")
	assertRow(t, term, 0, "ABCDEFGHIJ", "overflow flush")
	if _, pending := term.SyncTimeout(); pending {
		t.Fatal("overflow left sync armed")
	}
}

func TestSyncExpiryFallback(t *testing.T) {
	// Hosts that don't poll SyncTimeout still get bounded latency: Advance's expired branch flushes the buffered frame before parsing the new chunk.
	save := syncUpdateTimeout
	syncUpdateTimeout = time.Millisecond
	t.Cleanup(func() { syncUpdateTimeout = save })

	term := newTerm(2, 8, 0)
	advance(term, "\x1b[?2026h")
	advance(term, "XY") // buffered at ~0 ms after arming (not yet expired).
	if got := strings.TrimSpace(string(rowRunes(term, 0))); got != "" {
		t.Fatalf("buffered before expiry: %q", got)
	}
	time.Sleep(20 * time.Millisecond)
	// Now beyond the deadline: Advance flushes "XY" then parses "Z".
	advance(term, "Z")
	assertRow(t, term, 0, "XYZ", "expired flush + fresh parse")
	if _, pending := term.SyncTimeout(); pending {
		t.Fatal("expired flush left sync armed")
	}
}

func TestSyncNotArmedWhenIdle(t *testing.T) {
	// A Crosswords that never BSUs must stay disarmed (Advance == parser.Advance).
	term := newTerm(2, 12, 0)
	advance(term, "plain text")
	if _, pending := term.SyncTimeout(); pending {
		t.Fatal("sync armed without a BSU")
	}
	assertRow(t, term, 0, "plain text", "plain parse still works")
}

func TestSyncDECRQMReportsTrueState(t *testing.T) {
	// ?2026;$q must answer the REAL mode (1 while a BSU window is buffered, 2 while idle) so a program can probe synchronized-output support. The query rides `feed` (the bypass parser) so the armed window doesn't buffer the probe itself; the armed state is what's under test.
	term, buf := newTermW(2, 8, 0)
	feed(term, "\x1b[?2026$p")
	if got := buf.String(); got != "\x1b[?2026;2$y" {
		t.Fatalf("DECRQM idle = %q, want '\\x1b[?2026;2$y'", got)
	}

	advance(term, "\x1b[?2026h") // BSU arms the window.
	if _, pending := term.SyncTimeout(); !pending {
		t.Fatal("BSU did not arm")
	}
	buf.Reset()
	feed(term, "\x1b[?2026$p")
	if got := buf.String(); got != "\x1b[?2026;1$y" {
		t.Fatalf("DECRQM armed = %q, want '\\x1b[?2026;1$y'", got)
	}

	advance(term, "\x1b[?2026l") // ESU closes it.
	buf.Reset()
	feed(term, "\x1b[?2026$p")
	if got := buf.String(); got != "\x1b[?2026;2$y" {
		t.Fatalf("DECRQM after ESU = %q, want '\\x1b[?2026;2$y'", got)
	}
}

// --- Legacy DCS form (`DCS = 1 s ST` / `DCS = 2 s ST`) ----------------------- The form terminfo `Sync` capabilities in the wild advertise; tmux brackets redraws with whatever its Sync cap says, so both forms must gate the same window. Note the byte shapes: 7 bytes with the trailing ST — an unterminated marker must never match.

func TestSyncDCSBsuBuffersFlushes(t *testing.T) {
	term := newTerm(2, 12, 0)
	advance(term, "\x1bP=1s\x1b\\") // DCS BSU
	if _, pending := term.SyncTimeout(); !pending {
		t.Fatal("DCS BSU did not arm")
	}
	advance(term, "AB") // buffered, not parsed.
	if got := strings.TrimSpace(string(rowRunes(term, 0))); got != "" {
		t.Fatalf("DCS frame leaked to the screen before its ESU: %q", got)
	}
	advance(term, "\x1bP=2s\x1b\\") // DCS ESU → flush.
	assertRow(t, term, 0, "AB", "DCS post-ESU flush")
	if _, pending := term.SyncTimeout(); pending {
		t.Fatal("DCS ESU did not disarm")
	}
}

func TestSyncDCSInlineSingleChunk(t *testing.T) {
	// A full 'a BSU b ESU c' in ONE advance chunk parses inline (sync only redirects SUBSEQUENT chunks).
	term := newTerm(2, 12, 0)
	advance(term, "a\x1bP=1s\x1b\\b\x1bP=2s\x1b\\c")
	assertRow(t, term, 0, "abc", "inline DCS pair parses live")
	if _, pending := term.SyncTimeout(); pending {
		t.Fatal("inline DCS pair left sync armed")
	}
}

func TestSyncDCSStrayEsu(t *testing.T) {
	// A DCS ESU with no prior BSU just disarms (no buffer to flush).
	term := newTerm(2, 12, 0)
	advance(term, "A")
	advance(term, "\x1bP=2s\x1b\\")
	assertRow(t, term, 0, "A", "stray DCS ESU")
	if _, pending := term.SyncTimeout(); pending {
		t.Fatal("stray DCS ESU armed sync")
	}
}

func TestSyncDCSOddParamNoop(t *testing.T) {
	// Only param 1/2 mark the window; anything else is ignored, so a random `DCS = N s` cannot arm the gate.
	term := newTerm(2, 12, 0)
	advance(term, "\x1bP=3s\x1b\\")
	if _, pending := term.SyncTimeout(); pending {
		t.Fatal("param 3 armed the sync")
	}
}

func TestSyncDCSExtendRefreshesDeadline(t *testing.T) {
	// A second DCS BSU inside the buffered region extends the frame: deadline refreshes, nothing flushes (the armed-extend contract, DCS flavor).
	term := newTerm(2, 12, 0)
	advance(term, "\x1bP=1s\x1b\\")
	advance(term, "AB")
	deadline1, _ := term.SyncTimeout()
	advance(term, "\x1bP=1s\x1b\\CD")
	deadline2, pending := term.SyncTimeout()
	if !pending || deadline2.Before(deadline1) {
		t.Fatalf("DCS extend did not refresh: %v -> %v", deadline1, deadline2)
	}
	if got := strings.TrimSpace(string(rowRunes(term, 0))); got != "" {
		t.Fatalf("DCS extend leaked: %q", got)
	}
	term.StopSync()
	assertRow(t, term, 0, "ABCD", "DCS extend flush via StopSync")
}

func TestSyncFormsInteroperate(t *testing.T) {
	// A DCS end may terminate a CSI-started update and the other way around: both name the same mode.
	term := newTerm(2, 12, 0)
	advance(term, "\x1b[?2026h")
	advance(term, "one")
	advance(term, "\x1bP=2s\x1b\\") // DCS ESU closes the CSI BSU.
	assertRow(t, term, 0, "one", "DCS ESU closed a CSI frame")
	advance(term, "\x1bP=1s\x1b\\")
	advance(term, "two")
	if got := strings.TrimSpace(string(rowRunes(term, 0))); got != "one" {
		t.Fatalf("DCS BSU leaked: %q", got)
	}
	advance(term, "\x1b[?2026l") // CSI ESU closes the DCS BSU.
	assertRow(t, term, 0, "onetwo", "CSI ESU closed a DCS frame")
	if _, pending := term.SyncTimeout(); pending {
		t.Fatal("interoperated pair left sync armed")
	}
}

func TestSyncDCSSplitAcrossChunks(t *testing.T) {
	// A DCS ESU split across reads must still be recognized once complete — the scanner re-examines the lookback window and the ST-less tail never matched (so no content was eaten in the meantime).
	term := newTerm(2, 20, 0)
	advance(term, "\x1bP=1s\x1b\\")
	advance(term, "hidden\x1bP=2") // ESU tail: incomplete → never matched.
	if got := strings.TrimSpace(string(rowRunes(term, 0))); got != "" {
		t.Fatalf("split ESU tail matched early: %q", got)
	}
	advance(term, "s\x1b\\after") // completes `\x1bP=2s\x1b\\`, "after" parses.
	assertRow(t, term, 0, "hiddenafter", "split DCS ESU flush")
	if _, pending := term.SyncTimeout(); pending {
		t.Fatal("split DCS ESU left sync armed")
	}
}

func TestSyncDCSOverflowFlushes(t *testing.T) {
	// The DCS-buffered frame obeys the same 2 MiB cap: overflow ends the update and parses the chunk normally.
	save := syncBufferSize
	syncBufferSize = 10
	t.Cleanup(func() { syncBufferSize = save })

	term := newTerm(2, 20, 0)
	advance(term, "\x1bP=1s\x1b\\")
	advance(term, "ABCDEFGHIJ") // crosses the shrunken cap → flush + parse.
	assertRow(t, term, 0, "ABCDEFGHIJ", "DCS overflow flush")
	if _, pending := term.SyncTimeout(); pending {
		t.Fatal("overflow left sync armed")
	}
}
