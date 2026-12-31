// Chunked-transmission accumulator: the kitty m=1/m=0 payload split — `kitten icat` splits every payload that does not fit one APC escape into m=1 chunks whose FIRST chunk carries the f=/s=/v=/i= metadata; continuation chunks may carry nothing but m=. Stashes charge the unified graphics pool (graphic_ledger.go), so concurrent in-flight transmissions are bounded by the 256MB pool's oldest-first LRU instead of a separate concurrency cap.

package crosswords

import (
	"log/slog"
	"time"
)

// kittyChunkStaleTimeout evicts an in-progress upload that sat idle (an abandoned client's stash would otherwise sit in memory unbounded); scanned lazily on every chunk.
const kittyChunkStaleTimeout = 10 * time.Second

// kittyChunkEntryBytes charges one stash entry's own map/struct overhead against the pool.
const kittyChunkEntryBytes = 64

// kittyChunkedMaxEntries bounds concurrent in-flight transmissions, including zero-byte chunks.
const kittyChunkedMaxEntries = 4096

// kittyChunkedTransmission is one stashed m=1 transmission: the first chunk's parsed command (the transmission's metadata the final chunk sews onto) + the accumulated payload + the idle clock.
type kittyChunkedTransmission struct {
	cmd         kittyCommand
	lastTouched time.Time
}

// kittyAccumulateChunk runs before the action dispatch on every APC G command: m=1 stashes, the m=0 final stitches a stashed transmission's payload onto *cmd (first-chunk metadata wins) or — when the block is an ORPHAN continuation (no id, no pin, no stash, no metadata of its own) — is dropped outright; handled=true means the caller must stop dispatching (stash, oversize drop, stale eviction, orphan), and a non-empty response is the reply the handled chunk sends (ghostty 1.1: a chunk pushing the load past the storage limit drops it with an ENOMEM reply instead of accepting silently).
func (t *Crosswords) kittyAccumulateChunk(cmd *kittyCommand) (bool, string) {
	// Only transmit-family actions join a chunked transmission (kitty dispatches on action before the continuation logic) — a=d/a=p/a=q fall through untouched, so a mid-chunk a=d reaches the delete arm and abandons the load instead of being swallowed as its terminus.
	switch cmd.action {
	case kittyTransmit, kittyTransmitAndDisplay, kittyFrame:
	default:
		t.evictStaleKittyChunks()
		return false, ""
	}
	// The chunk's key: explicit image id/number, else the pinned in-progress transmission; NO implicit allocation for the no-key case — the key is only needed to stash or stitch, and the non-chunked arms allocate their own implicit ids (an unconditional allocation scribbled a fresh id onto id-less a=d commands, misfiring the d-less demote).
	var key uint32
	switch {
	case cmd.imageID > 0:
		key = cmd.imageID
	case cmd.imageNumber > 0:
		key = cmd.imageNumber
	case t.kittyCurrentChunkKey != 0:
		key = t.kittyCurrentChunkKey
	case cmd.more:
		// An id-less m=1 chunk is a NEW transmission: allocate + pin here (the one place the implicit id must exist before dispatch).
		key = nextKittyImageID()
		cmd.imageID = key
		cmd.implicitID = true
	}

	t.evictStaleKittyChunks()

	// A non-direct medium (t=f/t=t/t=s) cannot join a stash — kitty: file/shm commands abandon the load and are handled as brand new transmissions; bare continuations declare no medium and keep joining. Per-key, not abandon-all: basco lets concurrent chunked transmissions coexist (upstream's abandon-everything is a single-loading-slot artifact), the direct-vs-file medium mismatch is the only real join barrier.
	if !cmd.chunkOnly && cmd.medium != kittyDirect {
		t.abandonKittyChunked(key)
	}

	if cmd.more {
		// Pin the key for continuation chunks — only a chunked command pins, so a plain command never leaks state into the next one.
		t.kittyCurrentChunkKey = key
		if stored, ok := t.kittyChunked[key]; ok {
			if len(stored.cmd.payload)+len(cmd.payload) > kittyDecodeLimit() {
				// The chunk crosses the transmission cap mid-flight: the load dies with an ENOMEM reply (ghostty 1.1
				// abandonLoad+checkLoadLimit does the same on every arrival; both delete the replaced image). The cap
				// here is basco's per-transmission decode limit where upstream probes its per-screen store total, and
				// basco's concurrent-stash coexistence (their single loading slot) stays the divergence it always was.
				t.abandonKittyChunked(key)
				return true, encodeKittyResponse(cmd.imageID, cmd.imageNumber, cmd.placementID, "ENOMEM: chunked transmission exceeds the graphics storage limit", cmd.quiet, true)
			}
			stored.cmd.payload = append(stored.cmd.payload, cmd.payload...)
			stored.lastTouched = time.Now()
			t.chargeKittyStash(key, len(stored.cmd.payload))
			t.evictKittyPool(kittyStashKey(key), kittyStoreCapBytes)
			t.reapAnonymousKittyImages()
			return true, ""
		}
		if len(cmd.payload) > kittyDecodeLimit() {
			// A first chunk past the cap is a transmission that never started — an explicit i= reuse still asked for the replaced image's pixels to go away; the first chunk reports the same ENOMEM as a mid-flight one (ghostty 1.1 checks the limit at load start too).
			if id := kittyReplacedImageID(cmd); id != 0 {
				t.deleteKittyImages(id)
			}
			t.kittyCurrentChunkKey = 0
			return true, encodeKittyResponse(cmd.imageID, cmd.imageNumber, cmd.placementID, "ENOMEM: chunked transmission exceeds the graphics storage limit", cmd.quiet, true)
		}
		stash := *cmd // decoded payload is a fresh slice; the first chunk owns it
		if t.kittyChunked == nil {
			t.kittyChunked = make(map[uint32]*kittyChunkedTransmission)
		}
		if len(t.kittyChunked) >= kittyChunkedMaxEntries {
			for victim := range t.kittyChunked {
				t.abandonKittyChunked(victim)
				break
			}
		}
		t.kittyChunked[key] = &kittyChunkedTransmission{cmd: stash, lastTouched: time.Now()}
		t.chargeKittyStash(key, len(cmd.payload))
		t.evictKittyPool(kittyStashKey(key), kittyStoreCapBytes)
		t.reapAnonymousKittyImages()
		return true, ""
	}

	// The stash held the transmission this final chunk belongs to: stitch — first-chunk metadata wins, the final bytes append.
	if stored, ok := t.kittyChunked[key]; ok {
		if len(stored.cmd.payload)+len(cmd.payload) > kittyDecodeLimit() {
			// Same crossing on the final stitch: drop with the ENOMEM reply (ghostty 1.1).
			t.abandonKittyChunked(key)
			return true, encodeKittyResponse(cmd.imageID, cmd.imageNumber, cmd.placementID, "ENOMEM: chunked transmission exceeds the graphics storage limit", cmd.quiet, true)
		}
		stored.cmd.payload = append(stored.cmd.payload, cmd.payload...)
		*cmd = stored.cmd
		t.dropKittyChunk(key)
		return false, ""
	}
	// Orphan continuation (kitty: a missing middle chunk kills the whole image) — a drop, never a fresh id-less transmission.
	if key == 0 && cmd.chunkOnly {
		t.kittyCurrentChunkKey = 0
		slog.Debug("kitty: dropping orphan final chunk", "bytes", len(cmd.payload))
		return true, ""
	}
	t.kittyCurrentChunkKey = 0
	return false, ""
}

// dropKittyChunk discards a stashed transmission (the success stitch and the pool's pressure eviction; the client-visible abandons route through abandonKittyChunked); the pin only unsets when it pointed here, so a live transmission never loses its key to an unrelated drop.
func (t *Crosswords) dropKittyChunk(key uint32) {
	if t.kittyChunked != nil {
		delete(t.kittyChunked, key)
	}
	t.gfxLedger.drop(kittyStashKey(key))
	if t.kittyCurrentChunkKey == key {
		t.kittyCurrentChunkKey = 0
	}
}

// kittyReplacedImageID returns the id of the stored image this command would replace — only an explicit i= reuse replaces anything; an image-number transmission, an implicit id, or an animation frame replaces nothing — 0 when none.
func kittyReplacedImageID(cmd *kittyCommand) uint32 {
	if cmd.action == kittyFrame || cmd.imageNumber > 0 || cmd.implicitID {
		return 0
	}
	return cmd.imageID
}

// replacedKittyImageID returns the id of the stored image this transmission would replace, 0 when none.
func (k *kittyChunkedTransmission) replacedKittyImageID() uint32 {
	return kittyReplacedImageID(&k.cmd)
}

// abandonKittyChunked discards a stashed transmission mid-chunk (a=d abort, oversize drop, stale idle) and, when it reused an existing image's explicit id, deletes that image too — re-sending the id already asked for the old pixels to go away, so abandoning never brings them back (upstream keeps the old image only until the transmission ends, success or failure).
func (t *Crosswords) abandonKittyChunked(key uint32) {
	stash, ok := t.kittyChunked[key]
	id := uint32(0)
	if ok {
		id = stash.replacedKittyImageID()
	}
	t.dropKittyChunk(key)
	if id != 0 {
		t.deleteKittyImages(id)
	}
}

// abandonAllKittyChunked aborts every in-flight chunked transmission (a delete command kills incomplete chunked uploads), each with the replaced-image deletion.
func (t *Crosswords) abandonAllKittyChunked() {
	for key := range t.kittyChunked {
		t.abandonKittyChunked(key)
	}
}

// chargeKittyStash re-charges one stashed transmission's payload plus its entry overhead (the stash half of the pool).
func (t *Crosswords) chargeKittyStash(key uint32, n int) {
	t.gfxLedger.charge(kittyStashKey(key), n+kittyChunkEntryBytes)
}

// evictStaleKittyChunks drops transmissions idle past the timeout (an abandoned client); O(n) per chunk event, bounded by pool pressure + the timeout.
func (t *Crosswords) evictStaleKittyChunks() {
	if len(t.kittyChunked) == 0 {
		return
	}
	for k := range t.kittyChunked {
		if time.Since(t.kittyChunked[k].lastTouched) > kittyChunkStaleTimeout {
			t.abandonKittyChunked(k)
		}
	}
}

// clearKittyChunked is ClearGraphicsStore's RIS-side sweep: the hard reset abandons any in-progress transmission mid-chunk.
func (t *Crosswords) clearKittyChunked() {
	t.kittyChunked = nil
	t.kittyCurrentChunkKey = 0
}
